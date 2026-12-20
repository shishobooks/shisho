package worker

import (
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These tests scan comics through the qa-comic plugin in testdata/plugins,
// which converts them as the CBR Converter does: a CBR, or a .cbz that is
// really a RAR, becomes a CBZ, and a .cbz that is a ZIP needs nothing.

// writeRAR writes the RAR fixture name into the library as rel.
func (e *convertEnv) writeRAR(name, rel string) string {
	e.t.Helper()
	return testgen.WriteRARFixture(e.t, name, e.library, rel)
}

// writeZIPComic writes a CBZ of two pages into the library as rel, whatever
// its extension.
func (e *convertEnv) writeZIPComic(rel, title string) string {
	e.t.Helper()
	path := filepath.Join(e.library, rel)
	require.NoError(e.t, os.MkdirAll(filepath.Dir(path), 0o755))
	written := testgen.GenerateCBZ(e.t, filepath.Dir(path), "tmp-"+filepath.Base(path)+".cbz", testgen.CBZOptions{Title: title, PageCount: 2, HasComicInfo: true})
	require.NoError(e.t, os.Rename(written, path))
	return path
}

// fileAt returns the File at path, with its Book, or fails.
func (e *convertEnv) fileAt(path string) *models.File {
	e.t.Helper()
	for _, f := range e.listFiles() {
		if f.Filepath == path {
			return f
		}
	}
	e.t.Fatalf("no File at %s", path)
	return nil
}

// bookOf returns the Book of the File at path.
func (e *convertEnv) bookOf(path string) *models.Book {
	e.t.Helper()
	file := e.fileAt(path)
	for _, b := range e.listBooks() {
		if b.ID == file.BookID {
			return b
		}
	}
	e.t.Fatalf("no Book for %s", path)
	return nil
}

// assertConvertedComic checks the fixture comic at path became a Book with
// its title, both pages, a chapter per folder, and a cover.
func (e *convertEnv) assertConvertedComic(path string) {
	e.t.Helper()
	file := e.fileAt(path)
	assert.Equal(e.t, models.FileRoleMain, file.FileRole, path)
	assert.Equal(e.t, testgen.RARFixtureComicTitle, e.bookOf(path).Title, path)
	require.NotNil(e.t, file.PageCount, path)
	assert.Equal(e.t, 2, *file.PageCount, path)
	assert.NotNil(e.t, file.CoverImageFilename, "%s has a cover", path)
	chapters, err := e.worker.chapterService.ListChapters(e.ctx, file.ID)
	require.NoError(e.t, err)
	var titles []string
	for _, c := range chapters {
		titles = append(titles, c.Title)
	}
	assert.Equal(e.t, []string{"Chapter 1", "Chapter 2"}, titles, path)
}

func TestScanConvert_Comics(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	rar5 := e.writeRAR(testgen.RAR5Comic, "RAR5/Comic.cbr")
	rar4 := e.writeRAR(testgen.RAR4Comic, "RAR4/Comic.cbr")
	solid := e.writeRAR(testgen.RARSolidComic, "Solid/Comic.cbr")
	zipCBR := e.writeZIPComic("ZIP CBR/Comic.cbr", "Zipped")
	rarCBZ := e.writeRAR(testgen.RAR5Comic, "RAR CBZ/Comic.cbz")
	plain := e.writeZIPComic("Plain/Comic.cbz", "Plain")

	logs := e.runScanWithJob()

	for _, source := range []string{rar5, rar4, solid} {
		e.assertConvertedComic(filepath.Join(filepath.Dir(source), "Comic.cbz"))
	}
	assert.Equal(t, "Zipped", e.bookOf(filepath.Join(e.library, "ZIP CBR", "Comic.cbz")).Title)
	converted := filepath.Join(e.library, "RAR CBZ", "Comic (converted).cbz")
	e.assertConvertedComic(converted)

	assert.ElementsMatch(t, []string{
		filepath.Join(e.library, "RAR5", "Comic.cbz"),
		filepath.Join(e.library, "RAR4", "Comic.cbz"),
		filepath.Join(e.library, "Solid", "Comic.cbz"),
		filepath.Join(e.library, "ZIP CBR", "Comic.cbz"),
		converted,
		plain,
	}, e.importedPaths(), "the .cbz that is a RAR isn't a File, and the plain CBZ has no copy")
	for _, source := range []string{rar5, rar4, solid, zipCBR, rarCBZ, plain} {
		assertExists(t, source)
	}
	assertNotExists(t, filepath.Join(e.library, "Plain", "Comic (converted).cbz"))
	assert.Empty(t, logsWith(logs, models.LogLevelWarn, "", "mime type is not expected", rarCBZ),
		"a mislabeled file a converter takes isn't turned down")

	record := e.conversionFor("qa-comic", plain)
	assert.Equal(t, models.PluginConversionNothingToDo, record.Outcome)
	assert.Nil(t, record.OutputPath)
}

// The title of a converted file comes from its name without "(converted)",
// as other parenthesized parts of a comic's name are left out.
func TestDeriveInitialTitle_LeavesOutConverted(t *testing.T) {
	t.Parallel()
	// It gets the title the same name without the suffix gets.
	assert.Equal(t, deriveInitialTitle("/library/Saga 01.cbz", true, nil), deriveInitialTitle("/library/Saga 01 (converted).cbz", true, nil))
	// A name that is all parenthesized parts falls back to the file name,
	// still without the suffix the CBR Converter adds.
	assert.Equal(t, "(Special)", deriveInitialTitle("/library/(Special) (converted).cbz", true, nil))
	assert.Equal(t, "(Special)", deriveInitialTitle("/library/(Special) (converted 2).cbz", true, nil))
}

func TestScanConvert_NothingToDoIsRememberedAndNotSkipped(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	plain := e.writeZIPComic("Plain/Comic.cbz", "Plain")

	logs := e.runScanWithJob()
	assert.Empty(t, logsWith(logs, "", "qa-comic", "", plain), "a file with nothing to do adds no job log lines")
	assert.Empty(t, logsWith(logs, "", "", "converter declined file", plain))
	logs = e.runScanWithJob()
	assert.Equal(t, 1, e.callCount("qa-comic", plain), "the second scan doesn't ask again")
	assert.Empty(t, logsWith(logs, "", "", "", plain), "a remembered file adds no job log lines")

	rt := e.worker.pluginManager.GetRuntime(convertTestScope, "qa-comic")
	attempt, err := e.worker.pluginService.CurrentConversionAttempt(e.ctx, rt)
	require.NoError(t, err)
	assert.False(t, attempt.Skips(e.conversionFor("qa-comic", plain)), "it isn't a skipped file")

	// New code asks again.
	dir := filepath.Join(e.pluginDir, convertTestScope, "qa-comic")
	mainJS, err := os.ReadFile(filepath.Join(dir, "main.js"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.js"), append(mainJS, []byte("\n// changed\n")...), 0o644))
	require.NoError(t, e.worker.pluginManager.ReloadPlugin(e.ctx, convertTestScope, "qa-comic"))
	require.NoError(t, e.runScan())
	assert.Equal(t, 2, e.callCount("qa-comic", plain))

	// So does a changed file.
	later := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(plain, later, later))
	require.NoError(t, e.runScan())
	assert.Equal(t, 3, e.callCount("qa-comic", plain))
}

func TestScanConvert_NothingToDoAfterSettingsChange(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installPlugin("idle", `{
  "manifestVersion": 1,
  "id": "idle",
  "name": "idle",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["qaw"], "targetType": "epub"}},
  "configSchema": {"mode": {"type": "string", "label": "Mode"}}
}`, `var plugin = (function() {
  return {
    inputConverter: {
      convert: function(ctx) {
        var logPath = shisho.dataDir + "/calls.log";
        var previous = shisho.fs.exists(logPath) ? shisho.fs.readTextFile(logPath) : "";
        shisho.fs.writeTextFile(logPath, previous + ctx.sourcePath + "\n");
        return { success: false, nothingToDo: true };
      }
    }
  };
})();`)
	source := e.writeFile("Book/book.qaw", "text")
	require.NoError(t, e.runScan())
	require.NoError(t, e.runScan())
	require.Equal(t, 1, e.callCount("idle", source))

	require.NoError(t, e.worker.pluginService.SetConfig(e.ctx, convertTestScope, "idle", "mode", "other"))
	require.NoError(t, e.runScan())
	assert.Equal(t, 2, e.callCount("idle", source))
}

func TestScanConvert_UnreadableArchivesAreDeclinedWithReasons(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	locked := e.writeRAR(testgen.RAREncryptedComic, "Locked/Comic.cbr")
	split := e.writeRAR(testgen.RARMultiPartFirst, "Split/Comic.part1.cbr")
	damaged := filepath.Join(e.library, "Damaged", "Comic.cbr")
	require.NoError(t, os.MkdirAll(filepath.Dir(damaged), 0o755))
	data := testgen.RARFixtureBytes(t, testgen.RAR5Comic)
	require.NoError(t, os.WriteFile(damaged, data[:len(data)*2/3], 0o644))
	good := e.writeRAR(testgen.RAR5Comic, "Good/Comic.cbr")

	require.NoError(t, e.runScan())
	for source, reason := range map[string]string{
		locked:  "It needs a password.",
		split:   "It is split into parts.",
		damaged: "It is damaged.",
	} {
		record := e.conversionFor("qa-comic", source)
		assert.Equal(t, models.PluginConversionDeclined, record.Outcome, source)
		require.NotNil(t, record.Reason, source)
		assert.Equal(t, reason, *record.Reason, source)
	}
	assert.Equal(t, []string{filepath.Join(e.library, "Good", "Comic.cbz")}, e.importedPaths())
	assertExists(t, good)
}

// A file whose contents don't match its built-in extension is turned down
// when no converter declares both, as it was before converters could take it.
func TestScanConvert_MislabeledFileWithoutAConverterIsTurnedDown(t *testing.T) {
	t.Parallel()

	t.Run("no converter", func(t *testing.T) {
		t.Parallel()
		e := newConvertEnv(t)
		rarCBZ := e.writeRAR(testgen.RAR5Comic, "RAR CBZ/Comic.cbz")
		logs := e.runScanWithJob()
		assert.Empty(t, e.importedPaths())
		assert.Len(t, logsWith(logs, models.LogLevelWarn, "", "mime type is not expected", rarCBZ), 1)
	})

	t.Run("a converter of the extension but not the type", func(t *testing.T) {
		t.Parallel()
		e := newConvertEnv(t)
		e.installPlugin("zip-only", `{
  "manifestVersion": 1,
  "id": "zip-only",
  "name": "zip-only",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["cbz"], "mimeTypes": ["application/zip"], "targetType": "cbz"}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + " (copy).cbz"`))
		rarCBZ := e.writeRAR(testgen.RAR5Comic, "RAR CBZ/Comic.cbz")
		logs := e.runScanWithJob()
		assert.Empty(t, e.importedPaths())
		assert.Zero(t, e.callCount("zip-only", rarCBZ))
		assert.Len(t, logsWith(logs, models.LogLevelWarn, "", "mime type is not expected", rarCBZ), 1)
	})

	t.Run("a converter without MIME types", func(t *testing.T) {
		t.Parallel()
		e := newConvertEnv(t)
		e.installPlugin("any-cbz", `{
  "manifestVersion": 1,
  "id": "any-cbz",
  "name": "any-cbz",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["cbz"], "targetType": "cbz"}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + " (copy).cbz"`))
		rarCBZ := e.writeRAR(testgen.RAR5Comic, "RAR CBZ/Comic.cbz")
		require.NoError(t, e.runScan())
		assert.Zero(t, e.callCount("any-cbz", rarCBZ), "a converter has to declare the file's type to be offered it")
	})
}

// A converter that declares the file's extension but no MIME types, ahead of
// one that declares the type, isn't offered a mislabeled file by the scan or
// the watcher, so it can't take the output's place.
func TestScanConvert_MislabeledFileGoesOnlyToConvertersOfItsType(t *testing.T) {
	t.Parallel()
	for _, watcher := range []bool{false, true} {
		t.Run(map[bool]string{false: "scan", true: "watcher"}[watcher], func(t *testing.T) {
			t.Parallel()
			e := newConvertEnv(t)
			e.installPlugin("any-cbz", `{
  "manifestVersion": 1,
  "id": "any-cbz",
  "name": "any-cbz",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["cbz"], "targetType": "cbz"}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + " (copy).cbz"`))
			e.installQAPlugin("qa-comic")
			rarCBZ := e.writeRAR(testgen.RAR5Comic, "Comic.cbz")
			if watcher {
				libraryID := e.listLibraryIDs()[0]
				m := newMonitor(e.worker)
				m.pathToLibrary[e.library] = libraryID
				m.pending[rarCBZ] = pendingEvent{Op: fsnotify.Create, LibraryID: libraryID}
				m.processPendingEvents()
			} else {
				require.NoError(t, e.runScan())
			}
			assert.Zero(t, e.callCount("any-cbz", rarCBZ))
			e.assertConvertedComic(filepath.Join(e.library, "Comic (converted).cbz"))
		})
	}
}

func TestScanConvert_CBRThatWasASupplement(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	main := e.writeZIPComic("Saga/Saga.cbz", "Saga")
	extra := e.writeRAR(testgen.RAR5Comic, "Saga/Extras.cbr")
	require.NoError(t, e.runScan())
	require.Equal(t, models.FileRoleSupplement, e.fileAt(extra).FileRole, "before the plugin, the CBR is a supplement")

	e.installQAPlugin("qa-comic")
	require.NoError(t, e.runScan())
	converted := filepath.Join(e.library, "Saga", "Extras.cbz")
	assert.ElementsMatch(t, []string{main, converted}, e.importedPaths())
	assert.Equal(t, models.FileRoleMain, e.fileAt(converted).FileRole)
	assertExists(t, extra)
}

func TestMonitor_ConvertsComics(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	libraryID := e.listLibraryIDs()[0]
	m := newMonitor(e.worker)
	m.pathToLibrary[e.library] = libraryID

	cbr := e.writeRAR(testgen.RAR5Comic, "dropped.cbr")
	rarCBZ := e.writeRAR(testgen.RAR4Comic, "mislabeled.cbz")
	plain := e.writeZIPComic("plain.cbz", "Plain")
	for _, path := range []string{cbr, rarCBZ, plain} {
		m.pending[path] = pendingEvent{Op: fsnotify.Create, LibraryID: libraryID}
	}
	m.processPendingEvents()

	assert.ElementsMatch(t, []string{
		filepath.Join(e.library, "dropped.cbz"),
		filepath.Join(e.library, "mislabeled (converted).cbz"),
		plain,
	}, e.importedPaths())
	e.assertConvertedComic(filepath.Join(e.library, "mislabeled (converted).cbz"))
	assert.Equal(t, models.PluginConversionNothingToDo, e.conversionFor("qa-comic", plain).Outcome)
}

// An archive that never finishes decoding stops with the converter's time
// limit, and the scan goes on to the other files.
func TestScanConvert_ArchiveThatNeverFinishesDoesNotHoldTheScan(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.worker.pluginManager.SetInputConverterTimeout(time.Second)
	e.installPlugin("stuck", `{
  "manifestVersion": 1,
  "id": "stuck",
  "name": "stuck",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["cbr"], "targetType": "cbz"}}
}`, `var plugin = (function() {
  return {
    inputConverter: {
      convert: function(ctx) {
        // The pipe in the data directory sends a RAR signature, then nothing.
        shisho.archive.listEntries(shisho.dataDir + "/stalled.rar");
        return { success: false };
      }
    }
  };
})();`)
	fifo := filepath.Join(e.dataDir, convertTestScope, "stuck", "stalled.rar")
	require.NoError(t, os.MkdirAll(filepath.Dir(fifo), 0o755))
	require.NoError(t, syscall.Mkfifo(fifo, 0o644))
	// Held open for writing, so the helper's open never blocks and it waits
	// for more until the test ends.
	w, err := os.OpenFile(fifo, os.O_RDWR, 0)
	require.NoError(t, err)
	t.Cleanup(func() { _ = w.Close() })
	_, err = w.Write([]byte("Rar!\x1a\x07\x01\x00"))
	require.NoError(t, err)
	e.writeRAR(testgen.RAR5Comic, "Stuck/Comic.cbr")
	plain := e.writeZIPComic("Plain/Comic.cbz", "Plain")

	start := time.Now()
	logs := e.runScanWithJob()
	assert.Less(t, time.Since(start), 30*time.Second)
	assert.Equal(t, []string{plain}, e.importedPaths())
	assert.NotEmpty(t, logsWith(logs, models.LogLevelWarn, "stuck", "converter timed out"))
	assert.Equal(t, models.PluginConversionTimedOut, e.conversionFor("stuck", filepath.Join(e.library, "Stuck", "Comic.cbr")).Outcome)
}

// Every line the conversion step logs about a plugin names its scope beside
// its ID, as the plugin's own shisho.log lines do, so the watcher's server
// log and a scan's job log tag a plugin the same way.
func TestRunInputConverters_LogLinesNameThePluginsScope(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	converted := e.writeRAR(testgen.RAR5Comic, "RAR/Comic.cbr")
	locked := e.writeRAR(testgen.RAREncryptedComic, "Locked/Comic.cbr")
	plain := e.writeZIPComic("Plain/Comic.cbz", "Plain")

	var mu sync.Mutex
	var lines []logger.Data
	record := func(_ string, data logger.Data) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, data)
	}
	e.worker.runInputConverters(e.ctx, e.listLibraryIDs()[0], []string{converted, locked, plain}, conversionLog{info: record, warn: record}, func(string) {})

	require.NotEmpty(t, lines)
	for _, data := range lines {
		assert.Equal(t, "qa-comic", data["plugin"], data)
		assert.Equal(t, convertTestScope, data["plugin_scope"], data)
	}
}
