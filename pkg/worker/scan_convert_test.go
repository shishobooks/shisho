package worker

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These tests drive input converters the way an admin does: real plugins in
// a plugin directory, scanned through the worker. The qa-wrap and
// qa-normalize plugins in testdata/plugins are the ones the manual QA steps
// copy into {plugin_dir}/local/. Each plugin writes a line per call to
// calls.log in its data directory, which is how the tests count calls.

const convertTestScope = "local"

type convertEnv struct {
	*testContext
	pluginDir string
	dataDir   string
	library   string
}

func newConvertEnv(t *testing.T) *convertEnv {
	t.Helper()
	return newConvertEnvWithOptions(t, false)
}

// newOrganizedConvertEnv is newConvertEnv with Organize file structure on.
func newOrganizedConvertEnv(t *testing.T) *convertEnv {
	t.Helper()
	return newConvertEnvWithOptions(t, true)
}

func newConvertEnvWithOptions(t *testing.T, organize bool) *convertEnv {
	t.Helper()
	tc := newTestContext(t)
	pluginDir := t.TempDir()
	dataDir := t.TempDir()
	pluginService := plugins.NewService(tc.db)
	tc.worker.pluginService = pluginService
	tc.worker.pluginManager = plugins.NewManager(pluginService, pluginDir, dataDir)

	library := testgen.TempLibraryDir(t)
	tc.createLibraryWithOptions([]string{library}, organize)
	return &convertEnv{testContext: tc, pluginDir: pluginDir, dataDir: dataDir, library: library}
}

// installQAPlugin copies a plugin from testdata/plugins into the local scope,
// as the manual QA steps do, and enables it.
func (e *convertEnv) installQAPlugin(id string) {
	e.t.Helper()
	src := filepath.Join("testdata", "plugins", id)
	manifest, err := os.ReadFile(filepath.Join(src, "manifest.json"))
	require.NoError(e.t, err)
	mainJS, err := os.ReadFile(filepath.Join(src, "main.js"))
	require.NoError(e.t, err)
	e.installPlugin(id, string(manifest), string(mainJS))
}

// installPlugin writes a plugin into the local scope, registers it, puts it
// at the end of the input converter order, and loads it.
func (e *convertEnv) installPlugin(id, manifest, mainJS string) {
	e.t.Helper()
	dir := filepath.Join(e.pluginDir, convertTestScope, id)
	require.NoError(e.t, os.MkdirAll(dir, 0755))
	require.NoError(e.t, os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0644))
	require.NoError(e.t, os.WriteFile(filepath.Join(dir, "main.js"), []byte(mainJS), 0644))

	ctx := context.Background()
	svc := e.worker.pluginService
	require.NoError(e.t, svc.InstallPlugin(ctx, &models.Plugin{
		Scope:       convertTestScope,
		ID:          id,
		Name:        id,
		Version:     "1.0.0",
		Status:      models.PluginStatusActive,
		InstalledAt: time.Now(),
	}))
	require.NoError(e.t, svc.AppendToOrder(ctx, models.PluginHookInputConverter, convertTestScope, id))
	require.NoError(e.t, e.worker.pluginManager.LoadPlugin(ctx, convertTestScope, id))
}

// uninstallPlugin removes a plugin as an uninstall does: its row and its
// runtime.
func (e *convertEnv) uninstallPlugin(id string) {
	e.t.Helper()
	e.worker.pluginManager.UnloadPlugin(convertTestScope, id)
	require.NoError(e.t, e.worker.pluginService.UninstallPlugin(context.Background(), convertTestScope, id))
}

// installChainPlugin installs a converter from one extension to another that
// keeps the source's base name, for chains of made-up types.
func (e *convertEnv) installChainPlugin(id, from, to string) {
	e.t.Helper()
	manifest := fmt.Sprintf(`{
  "manifestVersion": 1,
  "id": %q,
  "name": %q,
  "version": "1.0.0",
  "capabilities": {
    "inputConverter": {"sourceTypes": [%q], "targetTypes": [%q]}
  }
}`, id, id, from, to)
	e.installPlugin(id, manifest, countingConverterJS(fmt.Sprintf(`baseName(ctx.sourcePath) + ".%s"`, to)))
}

// countingConverterJS returns a converter that logs each call to calls.log
// and copies the source to the name outName evaluates to.
func countingConverterJS(outName string) string {
	return `var plugin = (function() {
  function baseName(path) {
    var name = path.substring(path.lastIndexOf("/") + 1);
    var dot = name.lastIndexOf(".");
    return dot > 0 ? name.substring(0, dot) : name;
  }
  return {
    inputConverter: {
      convert: function(ctx) {
        var logPath = shisho.dataDir + "/calls.log";
        var previous = shisho.fs.exists(logPath) ? shisho.fs.readTextFile(logPath) : "";
        shisho.fs.writeTextFile(logPath, previous + ctx.sourcePath + "\n");
        var targetPath = ctx.targetDir + "/" + ` + outName + `;
        shisho.fs.writeFile(targetPath, shisho.fs.readFile(ctx.sourcePath));
        return { success: true, targetPath: targetPath };
      }
    }
  };
})();`
}

// calls returns the source paths a plugin was called with, in order.
func (e *convertEnv) calls(id string) []string {
	e.t.Helper()
	data, err := os.ReadFile(filepath.Join(e.dataDir, convertTestScope, id, "calls.log"))
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(e.t, err)
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

// callCount returns how many times a plugin was called with path.
func (e *convertEnv) callCount(id, path string) int {
	e.t.Helper()
	count := 0
	for _, c := range e.calls(id) {
		if c == path {
			count++
		}
	}
	return count
}

func (e *convertEnv) writeFile(name, content string) string {
	e.t.Helper()
	path := filepath.Join(e.library, name)
	require.NoError(e.t, os.MkdirAll(filepath.Dir(path), 0755))
	require.NoError(e.t, os.WriteFile(path, []byte(content), 0644))
	return path
}

// importedPaths returns the paths of the main files in the library. A
// converter's source beside its output is kept as a supplement.
func (e *convertEnv) importedPaths() []string {
	e.t.Helper()
	var paths []string
	for _, f := range e.listFiles() {
		if f.FileRole == models.FileRoleMain {
			paths = append(paths, f.Filepath)
		}
	}
	return paths
}

func (e *convertEnv) conversionCount() int {
	e.t.Helper()
	count, err := e.db.NewSelect().Model((*models.PluginConversion)(nil)).Count(e.ctx)
	require.NoError(e.t, err)
	return int(count)
}

// logsWith returns the job log entries at level ("" for any) from plugin
// ("" for any) whose message contains msg and whose data contains every one
// of the given strings.
func logsWith(logs []*models.JobLog, level, plugin, msg string, data ...string) []*models.JobLog {
	var result []*models.JobLog
	for _, l := range logs {
		if (level != "" && l.Level != level) || !strings.Contains(l.Message, msg) {
			continue
		}
		if plugin != "" && (l.Plugin == nil || *l.Plugin != plugin) {
			continue
		}
		matches := true
		for _, d := range data {
			if l.Data == nil || !strings.Contains(*l.Data, d) {
				matches = false
				break
			}
		}
		if matches {
			result = append(result, l)
		}
	}
	return result
}

func assertExists(t *testing.T, path string) {
	t.Helper()
	_, err := os.Stat(path)
	assert.NoError(t, err, "%s should exist", path)
}

func assertNotExists(t *testing.T, path string) {
	t.Helper()
	_, err := os.Stat(path)
	assert.True(t, os.IsNotExist(err), "%s should not exist", path)
}

func TestScanConvert_ConvertsOnceAcrossScans(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-wrap")
	source := e.writeFile("Book/book.qaw", "some text")
	output := filepath.Join(e.library, "Book", "book.epub")

	logs := e.runScanWithJob()
	assertExists(t, output)
	assert.Contains(t, e.importedPaths(), output)
	assert.Len(t, logsWith(logs, models.LogLevelInfo, "qa-wrap", "converter produced file", source, output), 1)

	logs = e.runScanWithJob()
	assert.Equal(t, 1, e.callCount("qa-wrap", source))
	assert.Empty(t, logsWith(logs, "", "", "", source), "a remembered source adds no job log lines")
}

func TestScanConvert_DeclinedSourceAddsNoJobLogLines(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-wrap")
	skip := e.writeFile("Skip/skip.qaw", "skip this one")

	require.NoError(t, e.runScan())
	logs := e.runScanWithJob()
	assert.Equal(t, 1, e.callCount("qa-wrap", skip))
	assert.Empty(t, logsWith(logs, "", "", "", skip), "a remembered source adds no job log lines")
}

func TestScanConvert_DeclineAndThePluginsReasonAreInTheJobLog(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-wrap")
	skip := e.writeFile("Skip/skip.qaw", "skip this one")

	logs := e.runScanWithJob()
	reason := logsWith(logs, models.LogLevelInfo, "qa-wrap", "qa-wrap declines "+skip+": the file starts with skip")
	require.Len(t, reason, 1, "the plugin's shisho.log line is in the job log")
	assert.Contains(t, *reason[0].Data, `"plugin_scope":"local"`, "the scope tells same-ID plugins apart")
	declined := logsWith(logs, models.LogLevelInfo, "qa-wrap", "converter declined file", skip)
	require.Len(t, declined, 1)
	assert.Less(t, reason[0].ID, declined[0].ID, "the plugin's reason comes before the decline line")
}

func TestScanConvert_MIMETypeDeclineIsInTheJobLog(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installPlugin("epub-only", `{
  "manifestVersion": 1,
  "id": "epub-only",
  "name": "epub-only",
  "version": "1.0.0",
  "capabilities": {
    "inputConverter": {"sourceTypes": ["qaw"], "mimeTypes": ["application/epub+zip"], "targetType": "epub"}
  }
}`, countingConverterJS(`baseName(ctx.sourcePath) + ".epub"`))
	text := e.writeFile("Text/text.qaw", "plain text")

	logs := e.runScanWithJob()
	assert.Empty(t, e.calls("epub-only"))
	assert.Len(t, logsWith(logs, models.LogLevelInfo, "epub-only", "converter declined file", text, "text/plain"), 1)
}

func TestScanConvert_ChangedSourceRunsAgain(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-wrap")
	source := e.writeFile("Book/book.qaw", "some text")
	output := filepath.Join(e.library, "Book", "book.epub")

	require.NoError(t, e.runScan())
	later := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(source, later, later))

	logs := e.runScanWithJob()
	assert.Equal(t, 2, e.callCount("qa-wrap", source))
	assert.Len(t, logsWith(logs, models.LogLevelInfo, "qa-wrap", "converter output already exists, skipping", output), 1)

	// The existing output is recorded as the conversion's output.
	require.NoError(t, e.runScan())
	assert.Equal(t, 2, e.callCount("qa-wrap", source))
}

func TestScanConvert_DeclinedRunsAgainAfterSettingsChange(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-wrap")
	skip := e.writeFile("Skip/skip.qaw", "skip this one")
	book := e.writeFile("Book/book.qaw", "some text")

	require.NoError(t, e.runScan())
	require.NoError(t, e.runScan())
	assert.Equal(t, 1, e.callCount("qa-wrap", skip))
	assert.Equal(t, 1, e.callCount("qa-wrap", book))

	require.NoError(t, e.worker.pluginService.SetConfig(e.ctx, convertTestScope, "qa-wrap", "note", "changed"))
	require.NoError(t, e.runScan())
	assert.Equal(t, 2, e.callCount("qa-wrap", skip), "a declined file runs again after a settings change")
	assert.Equal(t, 1, e.callCount("qa-wrap", book), "a converted file doesn't")

	require.NoError(t, e.runScan())
	assert.Equal(t, 2, e.callCount("qa-wrap", skip))
}

func TestScanConvert_DeclinedRunsAgainAfterPluginUpdate(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-wrap")
	skip := e.writeFile("Skip/skip.qaw", "skip this one")
	book := e.writeFile("Book/book.qaw", "some text")

	require.NoError(t, e.runScan())

	manifestPath := filepath.Join(e.pluginDir, convertTestScope, "qa-wrap", "manifest.json")
	manifest, err := os.ReadFile(manifestPath)
	require.NoError(t, err)
	updated := strings.Replace(string(manifest), `"version": "1.0.0"`, `"version": "1.0.1"`, 1)
	require.NotEqual(t, string(manifest), updated)
	require.NoError(t, os.WriteFile(manifestPath, []byte(updated), 0644))
	require.NoError(t, e.worker.pluginManager.ReloadPlugin(e.ctx, convertTestScope, "qa-wrap"))

	require.NoError(t, e.runScan())
	assert.Equal(t, 2, e.callCount("qa-wrap", skip), "a declined file runs again after a plugin update")
	assert.Equal(t, 1, e.callCount("qa-wrap", book), "a converted file doesn't")
}

func TestScanConvert_ErrorIsRetried(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-wrap")
	fail := e.writeFile("Fail/fail.qaw", "fail this one")

	logs := e.runScanWithJob()
	assert.Len(t, logsWith(logs, models.LogLevelWarn, "qa-wrap", "converter failed", fail), 1)
	logs = e.runScanWithJob()
	assert.Len(t, logsWith(logs, models.LogLevelWarn, "qa-wrap", "converter failed", fail), 1)
	assert.Equal(t, 2, e.callCount("qa-wrap", fail))
}

func TestScanConvert_DeletedOutputStaysDeleted(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-wrap")
	source := e.writeFile("Book/book.qaw", "some text")
	output := filepath.Join(e.library, "Book", "book.epub")

	require.NoError(t, e.runScan())
	require.NoError(t, os.Remove(output))
	require.NoError(t, e.runScan())

	assertNotExists(t, output)
	assert.Equal(t, 1, e.callCount("qa-wrap", source))
}

func TestScanConvert_MovedSourceIsConvertedAgain(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-wrap")
	source := e.writeFile("Book/book.qaw", "some text")

	require.NoError(t, e.runScan())
	moved := filepath.Join(e.library, "Moved", "book.qaw")
	require.NoError(t, os.MkdirAll(filepath.Dir(moved), 0755))
	require.NoError(t, os.Rename(source, moved))
	require.NoError(t, e.runScan())

	assert.Equal(t, 1, e.callCount("qa-wrap", moved))
	assertExists(t, filepath.Join(e.library, "Moved", "book.epub"))
}

func TestScanConvert_RecordsRemovedWhenSourceGoes(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-wrap")
	source := e.writeFile("Book/book.qaw", "some text")
	skip := e.writeFile("Skip/skip.qaw", "skip this one")

	require.NoError(t, e.runScan())
	assert.Equal(t, 2, e.conversionCount())

	// The record stays while its output is there.
	require.NoError(t, os.Remove(source))
	require.NoError(t, e.runScan())
	assert.Equal(t, 2, e.conversionCount())

	require.NoError(t, os.Remove(filepath.Join(e.library, "Book", "book.epub")))
	require.NoError(t, e.runScan())
	assert.Equal(t, 1, e.conversionCount(), "only the record for the remaining source is kept")

	require.NoError(t, os.Remove(skip))
	require.NoError(t, e.runScan())
	assert.Equal(t, 0, e.conversionCount())
}

func TestScanConvert_RecordsRemovedWithPlugin(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-wrap")
	skip := e.writeFile("Skip/skip.qaw", "skip this one")

	require.NoError(t, e.runScan())
	require.Equal(t, 1, e.conversionCount())

	e.uninstallPlugin("qa-wrap")
	assert.Equal(t, 0, e.conversionCount())

	e.installQAPlugin("qa-wrap")
	require.NoError(t, e.runScan())
	assert.Equal(t, 2, e.callCount("qa-wrap", skip), "a reinstalled plugin starts fresh")
}

func TestScanConvert_ChainFinishesInOneScan(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-wrap")
	e.installQAPlugin("qa-normalize")
	source := e.writeFile("Book/book.qaw", "some text")
	wrapped := filepath.Join(e.library, "Book", "book.epub")
	normalized := filepath.Join(e.library, "Book", "book (normalized).epub")

	logs := e.runScanWithJob()
	assert.ElementsMatch(t, []string{wrapped, normalized}, e.importedPaths())
	assert.Len(t, logsWith(logs, models.LogLevelInfo, "qa-wrap", "converter produced file", source, wrapped), 1)
	assert.Len(t, logsWith(logs, models.LogLevelInfo, "qa-normalize", "converter produced file", wrapped, normalized), 1)

	require.NoError(t, e.runScan())
	require.NoError(t, e.runScan())
	assert.Equal(t, 1, e.callCount("qa-wrap", source))
	assert.Equal(t, 1, e.callCount("qa-normalize", wrapped))
	assert.Zero(t, e.callCount("qa-normalize", normalized), "qa-normalize is never offered its own output")
	assertNotExists(t, filepath.Join(e.library, "Book", "book (normalized) (normalized).epub"))
}

func TestScanConvert_ChainStopsAfterThreeMoreRounds(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	for i := 1; i <= 5; i++ {
		e.installChainPlugin(fmt.Sprintf("step%d", i), fmt.Sprintf("qx%d", i-1), fmt.Sprintf("qx%d", i))
	}
	e.writeFile("Chain/f.qx0", "content")
	path := func(i int) string { return filepath.Join(e.library, "Chain", fmt.Sprintf("f.qx%d", i)) }

	require.NoError(t, e.runScan())
	for i := 1; i <= 4; i++ {
		assertExists(t, path(i))
	}
	assertNotExists(t, path(5))

	// The next scan picks up where the cap stopped, without redoing the
	// steps already remembered.
	require.NoError(t, e.runScan())
	assertExists(t, path(5))
	for i := 1; i <= 5; i++ {
		assert.Equal(t, 1, e.callCount(fmt.Sprintf("step%d", i), path(i-1)))
	}
}

func TestScanConvert_KeepTypeConverterNeverGetsItsOwnOutput(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installPlugin("copier", `{
  "manifestVersion": 1,
  "id": "copier",
  "name": "copier",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["epub"], "targetType": "epub"}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + "-copy.epub"`))
	bookDir := testgen.CreateSubDir(t, e.library, "Book")
	source := testgen.GenerateEPUB(t, bookDir, "book.epub", testgen.EPUBOptions{Title: "Book"})

	for range 3 {
		require.NoError(t, e.runScan())
	}
	assertExists(t, filepath.Join(bookDir, "book-copy.epub"))
	assertNotExists(t, filepath.Join(bookDir, "book-copy-copy.epub"))
	assert.Equal(t, []string{source}, e.calls("copier"))
}

func TestScanConvert_PluginsAreNotOfferedFilesTheyProducedUpTheChain(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	for _, id := range []string{"copy-a", "copy-b"} {
		e.installPlugin(id, fmt.Sprintf(`{
  "manifestVersion": 1,
  "id": %q,
  "name": %q,
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["epub"], "targetTypes": ["epub"]}}
}`, id, id), countingConverterJS(fmt.Sprintf(`baseName(ctx.sourcePath) + "-%s.epub"`, id[len(id)-1:])))
	}
	bookDir := testgen.CreateSubDir(t, e.library, "Book")
	testgen.GenerateEPUB(t, bookDir, "book.epub", testgen.EPUBOptions{Title: "Book"})

	for range 3 {
		require.NoError(t, e.runScan())
	}
	entries, err := os.ReadDir(bookDir)
	require.NoError(t, err)
	var names []string
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".epub") {
			names = append(names, entry.Name())
		}
	}
	// copy-b isn't offered book.epub once copy-a has converted it to the
	// same type, so it gets copy-a's output instead, and neither is offered
	// book-a-b.epub, which they both produced a step of.
	assert.ElementsMatch(t, []string{"book.epub", "book-a.epub", "book-a-b.epub"}, names)
}

// A converter that declares several types is still offered a file once one
// of them has been made from it, but an output of a type already made from
// the file is dropped, like the call a single-type converter is spared.
func TestScanConvert_OutputOfATypeAlreadyMadeIsDropped(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installPlugin("copy-a", `{
  "manifestVersion": 1,
  "id": "copy-a",
  "name": "copy-a",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["epub"], "targetTypes": ["epub"]}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + "-a.epub"`))
	e.installPlugin("copy-m", `{
  "manifestVersion": 1,
  "id": "copy-m",
  "name": "copy-m",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["epub"], "targetTypes": ["epub", "pdf"]}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + "-m.epub"`))
	bookDir := testgen.CreateSubDir(t, e.library, "Book")
	testgen.GenerateEPUB(t, bookDir, "book.epub", testgen.EPUBOptions{Title: "Book"})
	source := filepath.Join(bookDir, "book.epub")

	logs := e.runScanWithJob()
	assert.Equal(t, 1, e.callCount("copy-m", source), "copy-m could still make a PDF from it")
	assert.Len(t, logsWith(logs, models.LogLevelInfo, "copy-m", "already made", source, "book-m.epub"), 1)
	record := e.conversionFor("copy-m", source)
	assert.Equal(t, models.PluginConversionDuplicate, record.Outcome)
	require.NotNil(t, record.Reason)
	assert.Contains(t, *record.Reason, "book-m.epub")
	require.NoError(t, e.runScan())
	assert.Equal(t, 1, e.callCount("copy-m", source), "the dropped output is remembered while copy-a's EPUB stands")

	entries, err := os.ReadDir(bookDir)
	require.NoError(t, err)
	var names []string
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".epub") {
			names = append(names, entry.Name())
		}
	}
	// copy-m still converts copy-a's output, which nothing has made an EPUB
	// from yet.
	assert.ElementsMatch(t, []string{"book.epub", "book-a.epub", "book-a-m.epub"}, names)

	// Once nothing has made an EPUB from it, copy-m is called again, as a
	// converter that only makes EPUBs would be.
	e.uninstallPlugin("copy-a")
	require.NoError(t, e.runScan())
	assert.Equal(t, 2, e.callCount("copy-m", source))
	assertExists(t, filepath.Join(bookDir, "book-m.epub"))
}

// A converter's remembered output counts toward what has been made from a
// file even when a converter ahead of it now makes one of its declared
// types, so a converter after it doesn't make the same type again.
func TestScanConvert_RememberedOutputStillCountsAfterAnEarlierConverter(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	// copy-k declares epub and makes a KePub, which "epub" allows.
	e.installPlugin("copy-k", `{
  "manifestVersion": 1,
  "id": "copy-k",
  "name": "copy-k",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["epub"], "targetTypes": ["epub"]}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + "-k.kepub.epub"`))
	bookDir := testgen.CreateSubDir(t, e.library, "Book")
	testgen.GenerateEPUB(t, bookDir, "book.epub", testgen.EPUBOptions{Title: "Book"})
	source := filepath.Join(bookDir, "book.epub")
	require.NoError(t, e.runScan())
	assertExists(t, filepath.Join(bookDir, "book-k.kepub.epub"))

	e.installPlugin("copy-a", `{
  "manifestVersion": 1,
  "id": "copy-a",
  "name": "copy-a",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["epub"], "targetTypes": ["epub"]}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + "-a.epub"`))
	e.installPlugin("copy-c", `{
  "manifestVersion": 1,
  "id": "copy-c",
  "name": "copy-c",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["epub"], "targetTypes": ["kepub"]}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + "-c.kepub.epub"`))
	require.NoError(t, e.worker.pluginService.SetOrder(e.ctx, models.PluginHookInputConverter, []models.PluginHookConfig{
		{Scope: convertTestScope, PluginID: "copy-a"},
		{Scope: convertTestScope, PluginID: "copy-k"},
		{Scope: convertTestScope, PluginID: "copy-c"},
	}))

	require.NoError(t, e.runScan())
	assertExists(t, filepath.Join(bookDir, "book-a.epub"))
	assert.Zero(t, e.callCount("copy-c", source), "copy-k already made a KePub from book.epub")
	assertNotExists(t, filepath.Join(bookDir, "book-c.kepub.epub"))
}

func TestScanConvert_UndeclaredOutputExtensionIsDropped(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-wrap")
	require.NoError(t, e.worker.pluginService.SetConfig(e.ctx, convertTestScope, "qa-wrap", "outputExtension", "pdf"))
	e.writeFile("Other/other.qaw", "some text")

	logs := e.runScanWithJob()
	assertNotExists(t, filepath.Join(e.library, "Other", "other.pdf"))
	assert.Len(t, logsWith(logs, models.LogLevelWarn, "qa-wrap", "", "pdf"), 1)
	assert.Empty(t, e.importedPaths())

	// It's remembered like a declined file: not tried again until the
	// plugin or its settings change.
	logs = e.runScanWithJob()
	assert.Empty(t, logsWith(logs, models.LogLevelWarn, "qa-wrap", "", "pdf"))
	require.NoError(t, e.worker.pluginService.SetConfig(e.ctx, convertTestScope, "qa-wrap", "outputExtension", "epub"))
	require.NoError(t, e.runScan())
	assertExists(t, filepath.Join(e.library, "Other", "other.epub"))
}

func TestScanConvert_ATakenOutputNameGetsConvertedInstead(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-wrap")
	bookDir := testgen.CreateSubDir(t, e.library, "Book")
	existing := testgen.GenerateEPUB(t, bookDir, "book.epub", testgen.EPUBOptions{Title: "Already Here"})
	before, err := os.ReadFile(existing)
	require.NoError(t, err)
	source := e.writeFile("Book/book.qaw", "some text")

	logs := e.runScanWithJob()
	copied := filepath.Join(bookDir, "book (converted).epub")
	assert.Len(t, logsWith(logs, models.LogLevelInfo, "qa-wrap", "converter produced file", copied), 1)
	assertExists(t, copied)
	after, err := os.ReadFile(existing)
	require.NoError(t, err)
	assert.Equal(t, before, after)

	require.NoError(t, e.runScan())
	assert.Equal(t, 1, e.callCount("qa-wrap", source))
	assertExists(t, copied)
	assertNotExists(t, filepath.Join(bookDir, "book (converted) (converted).epub"))
}

func TestScanConvert_ATakenConvertedNameIsNumbered(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-wrap")
	bookDir := testgen.CreateSubDir(t, e.library, "Book")
	existing := testgen.GenerateEPUB(t, bookDir, "book.epub", testgen.EPUBOptions{Title: "Already Here"})
	taken := testgen.GenerateEPUB(t, bookDir, "book (converted).epub", testgen.EPUBOptions{Title: "Also Here"})
	before, err := os.ReadFile(taken)
	require.NoError(t, err)
	source := e.writeFile("Book/book.qaw", "some text")

	require.NoError(t, e.runScan())
	assertExists(t, existing)
	after, err := os.ReadFile(taken)
	require.NoError(t, err)
	assert.Equal(t, before, after)
	assertExists(t, filepath.Join(bookDir, "book (converted 2).epub"))

	require.NoError(t, e.runScan())
	assert.Equal(t, 1, e.callCount("qa-wrap", source))
}

func TestConvertedOutputName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		path string
		n    int
		want string
	}{
		{"/l/Saga.cbz", 1, "/l/Saga (converted).cbz"},
		{"/l/Saga.cbz", 2, "/l/Saga (converted 2).cbz"},
		{"/l/Saga (converted).cbz", 1, "/l/Saga (converted).cbz"},
		{"/l/Saga (converted).cbz", 2, "/l/Saga (converted 2).cbz"},
		{"/l/Saga (converted 2).cbz", 3, "/l/Saga (converted 3).cbz"},
		{"/l/Book.kepub.epub", 1, "/l/Book (converted).kepub.epub"},
		{"/l/notes", 1, "/l/notes (converted)"},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, convertedOutputName(tt.path, tt.n), "%s, %d", tt.path, tt.n)
	}
}

func TestMonitor_ConvertsNewFileWithoutAScan(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-wrap")
	e.installQAPlugin("qa-normalize")
	libraryID := e.listLibraryIDs()[0]

	m := newMonitor(e.worker)
	m.pathToLibrary[e.library] = libraryID
	source := e.writeFile("watched.qaw", "some text")
	wrapped := filepath.Join(e.library, "watched.epub")
	normalized := filepath.Join(e.library, "watched (normalized).epub")

	m.pending[source] = pendingEvent{Op: fsnotify.Create, LibraryID: libraryID}
	m.processPendingEvents()

	assert.ElementsMatch(t, []string{wrapped, normalized}, e.importedPaths())
	assert.True(t, m.isIgnored(wrapped), "the converter's output landing doesn't set off another event")
	assert.True(t, m.isIgnored(normalized))

	// A touch that changes nothing is remembered.
	m.pending[source] = pendingEvent{Op: fsnotify.Write, LibraryID: libraryID}
	m.processPendingEvents()
	assert.Equal(t, 1, e.callCount("qa-wrap", source))
	assert.Equal(t, 1, e.callCount("qa-normalize", wrapped))
	assert.Zero(t, e.callCount("qa-normalize", normalized))
}

// installTextConverter installs a converter that keeps the type of a made-up
// text format, copying name.qt to name-c.qt and declining a file whose text
// starts with skip.
func (e *convertEnv) installTextConverter(id string) {
	e.t.Helper()
	e.installPlugin(id, fmt.Sprintf(`{
  "manifestVersion": 1,
  "id": %q,
  "name": %q,
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["qt"], "targetTypes": ["qt"]}}
}`, id, id), `var plugin = (function() {
  return {
    inputConverter: {
      convert: function(ctx) {
        var logPath = shisho.dataDir + "/calls.log";
        var previous = shisho.fs.exists(logPath) ? shisho.fs.readTextFile(logPath) : "";
        shisho.fs.writeTextFile(logPath, previous + ctx.sourcePath + "\n");
        var text = shisho.fs.readTextFile(ctx.sourcePath);
        if (text.indexOf("skip") === 0) {
          return { success: false };
        }
        var name = ctx.sourcePath.substring(ctx.sourcePath.lastIndexOf("/") + 1).replace(/\.qt$/, "");
        var targetPath = ctx.targetDir + "/" + name + "-c.qt";
        shisho.fs.writeTextFile(targetPath, text);
        return { success: true, targetPath: targetPath };
      }
    }
  };
})();`)
}

func TestScanConvert_OutputKeepsItsProducerAfterTheSourceIsDeleted(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installTextConverter("text-copier")
	source := e.writeFile("Book/a.qt", "hello")
	output := filepath.Join(e.library, "Book", "a-c.qt")

	require.NoError(t, e.runScan())
	assertExists(t, output)
	require.NoError(t, os.Remove(source))
	require.NoError(t, e.runScan())
	require.NoError(t, e.runScan())

	assert.Zero(t, e.callCount("text-copier", output), "the output is never offered to the plugin that made it")
	assertNotExists(t, filepath.Join(e.library, "Book", "a-c-c.qt"))

	// Once the output is gone too, nothing is left to remember.
	require.NoError(t, os.Remove(output))
	require.NoError(t, e.runScan())
	assert.Equal(t, 0, e.conversionCount())
}

func TestScanConvert_OutputKeepsItsProducerAfterTheSourceIsDeclined(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installTextConverter("text-copier")
	source := e.writeFile("Book/a.qt", "hello")
	output := filepath.Join(e.library, "Book", "a-c.qt")

	require.NoError(t, e.runScan())
	require.NoError(t, os.WriteFile(source, []byte("skip it now"), 0644))
	later := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(source, later, later))
	require.NoError(t, e.runScan())
	require.NoError(t, e.runScan())

	assert.Equal(t, 2, e.callCount("text-copier", source))
	assert.Zero(t, e.callCount("text-copier", output))
}

func TestScanConvert_OrganizedLibraryDoesNotConvertAgain(t *testing.T) {
	t.Parallel()
	e := newOrganizedConvertEnv(t)
	library := e.library

	e.installPlugin("copier", `{
  "manifestVersion": 1,
  "id": "copier",
  "name": "copier",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["epub"], "targetTypes": ["epub"]}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + "-copy.epub"`))
	e.installQAPlugin("qa-wrap")
	bookDir := testgen.CreateSubDir(t, library, "Loose")
	testgen.GenerateEPUB(t, bookDir, "book.epub", testgen.EPUBOptions{Title: "Organized Title", Authors: []string{"Some Author"}})
	e.writeFile("Loose/wrapped.qaw", "some text")

	for range 4 {
		require.NoError(t, e.runScan())
	}

	var epubs []string
	require.NoError(t, filepath.WalkDir(library, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".epub") {
			epubs = append(epubs, path)
		}
		return err
	}))
	// book.epub and its copy, wrapped.epub and its copy.
	assert.Len(t, epubs, 4, "files: %v", epubs)
	assert.Len(t, e.calls("copier"), 2)
	assert.Len(t, e.calls("qa-wrap"), 1)
}

func TestScanConvert_OutputOutsideTargetDirIsRefused(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	outside := filepath.Join(t.TempDir(), "elsewhere.epub")
	require.NoError(t, os.WriteFile(outside, []byte("not the plugin's"), 0644))
	e.installPlugin("stray", `{
  "manifestVersion": 1,
  "id": "stray",
  "name": "stray",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["qt"], "targetType": "epub"}}
}`, fmt.Sprintf(`var plugin = { inputConverter: { convert: function(ctx) { return { success: true, targetPath: %q }; } } };`, outside))
	e.writeFile("Book/a.qt", "hello")

	logs := e.runScanWithJob()
	assertExists(t, outside)
	assertNotExists(t, filepath.Join(e.library, "Book", "elsewhere.epub"))
	assert.Len(t, logsWith(logs, models.LogLevelWarn, "stray", "", outside), 1)
}

func TestScanConvert_KePubTargetTypeAcceptsKePubOutput(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installPlugin("kepubber", `{
  "manifestVersion": 1,
  "id": "kepubber",
  "name": "kepubber",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["qt"], "targetType": "kepub"}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + ".kepub.epub"`))
	e.writeFile("Book/a.qt", "hello")

	require.NoError(t, e.runScan())
	assertExists(t, filepath.Join(e.library, "Book", "a.kepub.epub"))
}

func TestMonitor_BusyBatchRearmsTheTimer(t *testing.T) {
	t.Parallel()
	m := newTestMonitor(t)
	m.processing.Lock()
	m.pending["/library/books/a.epub"] = pendingEvent{Op: fsnotify.Create, LibraryID: 1}

	m.processPendingEvents()

	m.mu.Lock()
	defer m.mu.Unlock()
	assert.Len(t, m.pending, 1)
	require.NotNil(t, m.timer, "events left by a busy batch are drained by another timer")
	m.timer.Stop()
	m.processing.Unlock()
}

func TestScanConvert_SurvivingOutputKeepsItsWholeChain(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	// first makes x.qx1 from x.qx0, and would make x.qx3 from x.qx2.
	e.installPlugin("first", `{
  "manifestVersion": 1,
  "id": "first",
  "name": "first",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["qx0", "qx2"], "targetTypes": ["qx1", "qx3"]}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + (ctx.sourcePath.slice(-4) === ".qx0" ? ".qx1" : ".qx3")`))
	e.installChainPlugin("second", "qx1", "qx2")
	start := e.writeFile("Chain/x.qx0", "content")
	middle := filepath.Join(e.library, "Chain", "x.qx1")
	end := filepath.Join(e.library, "Chain", "x.qx2")

	require.NoError(t, e.runScan())
	assertExists(t, end)
	require.NoError(t, os.Remove(start))
	require.NoError(t, os.Remove(middle))
	require.NoError(t, e.runScan())
	require.NoError(t, e.runScan())

	assert.Zero(t, e.callCount("first", end), "first made the file x.qx2 came from")
	assertNotExists(t, filepath.Join(e.library, "Chain", "x.qx3"))
}

// pickyConverterJS is a converter from qaw to epub that logs each call to
// calls.log, declines a file starting with "skip" with a reason, runs
// forever on one starting with "hang", "flaky", or "lost" (except that on
// the third call it throws for a flaky file and names a missing output for a
// lost one), and copies anything else.
const pickyConverterJS = `var plugin = (function() {
  return {
    inputConverter: {
      convert: function(ctx) {
        var logPath = shisho.dataDir + "/calls.log";
        var previous = shisho.fs.exists(logPath) ? shisho.fs.readTextFile(logPath) : "";
        shisho.fs.writeTextFile(logPath, previous + ctx.sourcePath + "\n");
        var text = shisho.fs.readTextFile(ctx.sourcePath);
        if (text.indexOf("skip") === 0) {
          return { success: false, reason: "This file starts with skip." };
        }
        if (text.indexOf("hang") === 0) {
          while (true) {}
        }
        if (text.indexOf("flaky") === 0 || text.indexOf("lost") === 0) {
          // On its third call it throws, or names an output it never
          // wrote, and it runs forever on the rest.
          if ((previous + ctx.sourcePath + "\n").split(ctx.sourcePath + "\n").length - 1 === 3) {
            if (text.indexOf("flaky") === 0) {
              throw new Error("flaky failure");
            }
            return { success: true, targetPath: ctx.targetDir + "/missing.epub" };
          }
          while (true) {}
        }
        var targetPath = ctx.targetDir + "/out.epub";
        shisho.fs.writeFile(targetPath, shisho.fs.readFile(ctx.sourcePath));
        return { success: true, targetPath: targetPath };
      }
    }
  };
})();`

const pickyManifest = `{
  "manifestVersion": 1,
  "id": "picky",
  "name": "picky",
  "version": "1.0.0",
  "capabilities": {
    "inputConverter": {"sourceTypes": ["qaw"], "targetType": "epub"}
  }
}`

// conversionFor returns the stored record of plugin's attempt on source.
func (e *convertEnv) conversionFor(plugin, source string) *models.PluginConversion {
	e.t.Helper()
	record := &models.PluginConversion{}
	require.NoError(e.t, e.db.NewSelect().Model(record).
		Where("scope = ? AND plugin_id = ? AND source_path = ?", convertTestScope, plugin, source).
		Scan(e.ctx))
	return record
}

func TestScanConvert_DeclinedRunsAgainAfterReloadWithNewCode(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installPlugin("picky", pickyManifest, pickyConverterJS)
	skip := e.writeFile("Skip/skip.qaw", "skip this one")

	require.NoError(t, e.runScan())
	require.NoError(t, e.runScan())
	assert.Equal(t, 1, e.callCount("picky", skip))

	// New code under the same version, as Reload plugin from disk loads.
	mainPath := filepath.Join(e.pluginDir, convertTestScope, "picky", "main.js")
	require.NoError(t, os.WriteFile(mainPath, []byte(pickyConverterJS+"\n// fixed\n"), 0644))
	require.NoError(t, e.worker.pluginManager.ReloadPlugin(e.ctx, convertTestScope, "picky"))

	require.NoError(t, e.runScan())
	assert.Equal(t, 2, e.callCount("picky", skip), "a declined file runs again after new code is loaded")
	require.NoError(t, e.runScan())
	assert.Equal(t, 2, e.callCount("picky", skip))
}

func TestScanConvert_DeclineReasonIsStoredAndLogged(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installPlugin("picky", pickyManifest, pickyConverterJS)
	skip := e.writeFile("Skip/skip.qaw", "skip this one")

	logs := e.runScanWithJob()
	record := e.conversionFor("picky", skip)
	assert.Equal(t, models.PluginConversionDeclined, record.Outcome)
	require.NotNil(t, record.Reason)
	assert.Equal(t, "This file starts with skip.", *record.Reason)
	assert.Len(t, logsWith(logs, models.LogLevelInfo, "picky", "converter declined file", skip, "This file starts with skip."), 1)
}

func TestScanConvert_MIMETypeDeclineStoresItsReason(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installPlugin("epub-only", `{
  "manifestVersion": 1,
  "id": "epub-only",
  "name": "epub-only",
  "version": "1.0.0",
  "capabilities": {
    "inputConverter": {"sourceTypes": ["qaw"], "mimeTypes": ["application/epub+zip"], "targetType": "epub"}
  }
}`, countingConverterJS(`baseName(ctx.sourcePath) + ".epub"`))
	text := e.writeFile("Text/text.qaw", "plain text")

	require.NoError(t, e.runScan())
	record := e.conversionFor("epub-only", text)
	require.NotNil(t, record.Reason)
	assert.Contains(t, *record.Reason, "text/plain")
}

func TestScanConvert_TimeoutsAreRememberedAfterThreeInARow(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.worker.pluginManager.SetInputConverterTimeout(100 * time.Millisecond)
	e.installPlugin("picky", pickyManifest, pickyConverterJS)
	hang := e.writeFile("Hang/hang.qaw", "hang forever")

	for i := 1; i <= 3; i++ {
		logs := e.runScanWithJob()
		assert.Len(t, logsWith(logs, models.LogLevelWarn, "picky", "converter timed out", hang), 1)
		assert.Equal(t, i, e.callCount("picky", hang))
		assert.Equal(t, i, e.conversionFor("picky", hang).Timeouts)
	}
	record := e.conversionFor("picky", hang)
	assert.Equal(t, models.PluginConversionTimedOut, record.Outcome)
	require.NotNil(t, record.Reason)
	assert.Contains(t, *record.Reason, "ran out of time")

	logs := e.runScanWithJob()
	assert.Equal(t, 3, e.callCount("picky", hang), "a file that timed out three times in a row isn't tried again")
	assert.Empty(t, logsWith(logs, "", "", "", hang))

	require.NoError(t, e.worker.pluginService.SetConfig(e.ctx, convertTestScope, "picky", "note", "changed"))
	require.NoError(t, e.runScan())
	assert.Equal(t, 4, e.callCount("picky", hang), "it runs again after a settings change")
	assert.Equal(t, 1, e.conversionFor("picky", hang).Timeouts, "and the count starts over")
}

// An attempt that fails another way between timeouts ends the run of
// timeouts, so a file is only skipped after three in a row.
func TestScanConvert_AnotherFailureEndsARunOfTimeouts(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ text, warning string }{
		"error":          {"flaky file", "converter failed"},
		"missing output": {"lost file", "converter output is not a file in its target directory, skipping"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newConvertEnv(t)
			// Room for a busy runner: a call that fails after the limit
			// passed counts as a timeout, and these calls must not.
			e.worker.pluginManager.SetInputConverterTimeout(time.Second)
			e.installPlugin("picky", pickyManifest, pickyConverterJS)
			path := e.writeFile("Book/book.qaw", tc.text)

			for i := 1; i <= 2; i++ {
				require.NoError(t, e.runScan())
				assert.Equal(t, i, e.conversionFor("picky", path).Timeouts)
			}
			logs := e.runScanWithJob()
			assert.Len(t, logsWith(logs, models.LogLevelWarn, "picky", tc.warning, path), 1)
			assert.Equal(t, 0, e.conversionFor("picky", path).Timeouts)

			require.NoError(t, e.runScan())
			assert.Equal(t, 1, e.conversionFor("picky", path).Timeouts)
			require.NoError(t, e.runScan())
			assert.Equal(t, 5, e.callCount("picky", path), "two timeouts after the failure don't skip the file")
		})
	}
}

// A dropped KePub from a converter that declares epub, which allows a KePub,
// stays remembered while a KePub is made from the file.
func TestScanConvert_DroppedKePubIsRemembered(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installPlugin("copy-k", `{
  "manifestVersion": 1,
  "id": "copy-k",
  "name": "copy-k",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["epub"], "targetTypes": ["kepub"]}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + "-k.kepub.epub"`))
	e.installPlugin("copy-m", `{
  "manifestVersion": 1,
  "id": "copy-m",
  "name": "copy-m",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["epub"], "targetTypes": ["epub", "pdf"]}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + "-m.kepub.epub"`))
	bookDir := testgen.CreateSubDir(t, e.library, "Book")
	testgen.GenerateEPUB(t, bookDir, "book.epub", testgen.EPUBOptions{Title: "Book"})
	source := filepath.Join(bookDir, "book.epub")

	require.NoError(t, e.runScan())
	assertNotExists(t, filepath.Join(bookDir, "book-m.kepub.epub"))
	assert.Equal(t, models.PluginConversionDuplicate, e.conversionFor("copy-m", source).Outcome)
	require.NoError(t, e.runScan())
	assert.Equal(t, 1, e.callCount("copy-m", source))
}

// A drop is remembered while its own type is made from the file, not while
// any type the converter declares is.
func TestScanConvert_DropIsRememberedOnlyForItsOwnType(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installPlugin("copy-a", `{
  "manifestVersion": 1,
  "id": "copy-a",
  "name": "copy-a",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["epub"], "targetTypes": ["epub"]}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + "-a.epub"`))
	e.installPlugin("copy-m", `{
  "manifestVersion": 1,
  "id": "copy-m",
  "name": "copy-m",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["epub"], "targetTypes": ["epub", "pdf"]}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + "-m.epub"`))
	bookDir := testgen.CreateSubDir(t, e.library, "Book")
	testgen.GenerateEPUB(t, bookDir, "book.epub", testgen.EPUBOptions{Title: "Book"})
	source := filepath.Join(bookDir, "book.epub")
	require.NoError(t, e.runScan())
	require.Equal(t, models.PluginConversionDuplicate, e.conversionFor("copy-m", source).Outcome)

	// A PDF maker ahead of copy-m replaces copy-a.
	e.uninstallPlugin("copy-a")
	e.installPlugin("copy-p", `{
  "manifestVersion": 1,
  "id": "copy-p",
  "name": "copy-p",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["epub"], "targetTypes": ["pdf"]}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + "-p.pdf"`))
	require.NoError(t, e.worker.pluginService.SetOrder(e.ctx, models.PluginHookInputConverter, []models.PluginHookConfig{
		{Scope: convertTestScope, PluginID: "copy-p"},
		{Scope: convertTestScope, PluginID: "copy-m"},
	}))

	require.NoError(t, e.runScan())
	assert.Equal(t, 2, e.callCount("copy-m", source), "nothing makes an EPUB from it any more")
	assertExists(t, filepath.Join(bookDir, "book-m.epub"))
}

// "Try again" on a skipped file has the next scan offer it to the plugin
// again, once, and leaves the plugin's earlier output known as its own.
// forgetSkip does what Try again on a skipped file does to the record of
// pluginID's attempt on path.
func (e *convertEnv) forgetSkip(pluginID, path string) {
	e.t.Helper()
	record := e.conversionFor(pluginID, path)
	forgotten, err := e.worker.pluginService.ForgetSkip(e.ctx, record.ID, plugins.ConversionAttempt{
		Version: record.PluginVersion, CodeHash: record.CodeHash, SettingsHash: record.SettingsHash,
	})
	require.NoError(e.t, err)
	require.True(e.t, forgotten)
}

func TestScanConvert_ForgottenAttemptRunsAgain(t *testing.T) {
	t.Parallel()

	t.Run("declined", func(t *testing.T) {
		t.Parallel()
		e := newConvertEnv(t)
		e.installQAPlugin("qa-wrap")
		skip := e.writeFile("Skip/skip.qaw", "skip this one")

		require.NoError(t, e.runScan())
		require.NoError(t, e.runScan())
		require.Equal(t, 1, e.callCount("qa-wrap", skip))

		e.forgetSkip("qa-wrap", skip)
		require.NoError(t, e.runScan())
		assert.Equal(t, 2, e.callCount("qa-wrap", skip), "the file is offered again")
		require.NoError(t, e.runScan())
		assert.Equal(t, 2, e.callCount("qa-wrap", skip), "and skipped again once it's declined")
	})

	t.Run("timed out", func(t *testing.T) {
		t.Parallel()
		e := newConvertEnv(t)
		e.worker.pluginManager.SetInputConverterTimeout(100 * time.Millisecond)
		e.installPlugin("picky", pickyManifest, pickyConverterJS)
		hang := e.writeFile("Hang/hang.qaw", "hang forever")
		for range plugins.MaxConversionTimeouts {
			require.NoError(t, e.runScan())
		}

		e.forgetSkip("picky", hang)
		require.NoError(t, e.runScan())
		assert.Equal(t, plugins.MaxConversionTimeouts+1, e.callCount("picky", hang))
		assert.Equal(t, 1, e.conversionFor("picky", hang).Timeouts, "the count starts over")
	})

	t.Run("declined after an earlier output", func(t *testing.T) {
		t.Parallel()
		e := newConvertEnv(t)
		e.installTextConverter("text-copier")
		source := e.writeFile("Book/a.qt", "hello")
		output := filepath.Join(e.library, "Book", "a-c.qt")
		require.NoError(t, e.runScan())
		require.NoError(t, os.WriteFile(source, []byte("skip it now"), 0644))
		later := time.Now().Add(time.Hour)
		require.NoError(t, os.Chtimes(source, later, later))
		require.NoError(t, e.runScan())
		require.Equal(t, 2, e.callCount("text-copier", source))

		e.forgetSkip("text-copier", source)
		require.NoError(t, e.runScan())
		assert.Equal(t, 3, e.callCount("text-copier", source))
		assert.Zero(t, e.callCount("text-copier", output), "the plugin still isn't offered its own output")
	})
}
