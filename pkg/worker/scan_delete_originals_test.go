package worker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/shishobooks/shisho/pkg/sidecar"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These tests cover "Delete originals after converting" (ADR 0038) through
// the qa-comic plugin, which declares that its output can replace the
// source, as the CBR Converter does.

// turnOnDeleteOriginals turns on the plugin's "Delete originals after
// converting" setting.
func (e *convertEnv) turnOnDeleteOriginals(id string) {
	e.t.Helper()
	plugin, err := e.worker.pluginService.RetrievePlugin(e.ctx, convertTestScope, id)
	require.NoError(e.t, err)
	plugin.DeleteOriginals = true
	require.NoError(e.t, e.worker.pluginService.UpdatePluginColumns(e.ctx, plugin, "delete_originals"))
}

// deletableOriginals returns the sources the plugin's setting would delete
// if it were on, as the count an admin confirms reads them.
func (e *convertEnv) deletableOriginals(id string) []string {
	e.t.Helper()
	count, err := e.worker.pluginManager.CountDeletableOriginals(e.ctx, convertTestScope, id)
	require.NoError(e.t, err)
	libraryID := e.listLibraryIDs()[0]
	records, err := e.worker.pluginManager.DeletableOriginals(e.ctx, plugins.DeletableOriginalsQuery{
		LibraryID: libraryID,
		Roots:     []string{e.library},
		Scope:     convertTestScope,
		PluginID:  id,
	})
	require.NoError(e.t, err)
	sources := []string{}
	for _, r := range records {
		sources = append(sources, r.SourcePath)
	}
	require.Len(e.t, sources, count, "the count is the number of sources")
	return sources
}

// hasFileAt reports whether the library has a File, of any role, at path.
func (e *convertEnv) hasFileAt(path string) bool {
	e.t.Helper()
	for _, f := range e.listFiles() {
		if f.Filepath == path {
			return true
		}
	}
	return false
}

// convertedComic writes a CBR into a folder of its own and returns it with
// the path of the CBZ the scan makes from it.
func (e *convertEnv) convertedComic(folder string) (string, string) {
	e.t.Helper()
	source := e.writeRAR(testgen.RAR5Comic, filepath.Join(folder, "Comic.cbr"))
	return source, filepath.Join(e.library, folder, "Comic.cbz")
}

const qaComicWithoutReplacesSource = `{
  "manifestVersion": 1,
  "id": "plain-comic",
  "name": "Plain Comic",
  "version": "1.0.0",
  "capabilities": {
    "inputConverter": {
      "sourceTypes": ["cbr", "cbz"],
      "mimeTypes": ["application/vnd.rar", "application/zip"],
      "targetType": "cbz"
    }
  }
}`

func TestDeleteOriginals_OffKeepsOriginals(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	source, output := e.convertedComic("Saga")

	require.NoError(t, e.runScan())

	e.assertConvertedComic(output)
	assertExists(t, source)
	assert.Equal(t, models.FileRoleSupplement, e.fileAt(source).FileRole, "the original stays as a supplement")
}

func TestDeleteOriginals_DeletesOnceTheCopyIsImported(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	e.turnOnDeleteOriginals("qa-comic")
	source, output := e.convertedComic("Saga")

	logs := e.runScanWithJob()

	e.assertConvertedComic(output)
	assertNotExists(t, source)
	assert.False(t, e.hasFileAt(source), "the original's supplement entry is gone")
	assert.Len(t, logsWith(logs, models.LogLevelInfo, "qa-comic", "deleted converted original", source, output), 1)

	// The record stays, so the copy isn't offered back to the converter, and
	// a later Scan does nothing more.
	logs = e.runScanWithJob()
	assert.Equal(t, 1, e.callCount("qa-comic", source))
	assert.Zero(t, e.callCount("qa-comic", output))
	assert.Empty(t, logsWith(logs, "", "qa-comic", "", source))
	assert.Equal(t, models.PluginConversionConverted, e.conversionFor("qa-comic", source).Outcome)
	e.assertConvertedComic(output)
}

func TestDeleteOriginals_TurningItOnCoversEarlierConversions(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	first, firstOutput := e.convertedComic("One")
	second, secondOutput := e.convertedComic("Two")
	// The third one changed after it was converted.
	taken, other := e.convertedComic("Three")
	require.NoError(t, e.runScan())
	later := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(taken, later, later))

	toDelete := e.deletableOriginals("qa-comic")
	assert.ElementsMatch(t, []string{first, second}, toDelete)
	for _, path := range []string{first, second, taken} {
		assertExists(t, path)
	}

	e.turnOnDeleteOriginals("qa-comic")
	require.NoError(t, e.runScan())

	for _, path := range toDelete {
		assertNotExists(t, path)
	}
	assertExists(t, taken)
	assertExists(t, other)
	e.assertConvertedComic(firstOutput)
	e.assertConvertedComic(secondOutput)
	assert.Empty(t, e.deletableOriginals("qa-comic"))
}

// A file already under the copy's name, such as a supplement Organize named
// after its Book's main file, isn't taken for the copy: the copy goes beside
// it as "(converted)", and the original is deleted for that copy.
func TestDeleteOriginals_ACopyWhoseNameIsTakenGoesBesideIt(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	e.turnOnDeleteOriginals("qa-comic")
	source := e.writeRAR(testgen.RAR5Comic, "Saga/Comic.cbr")
	other := e.writeZIPComic("Saga/Comic.cbz", "Someone Else")
	before, err := os.ReadFile(other)
	require.NoError(t, err)

	require.NoError(t, e.runScan())

	// Both CBZs are main Files of the one Book in the folder.
	copied := filepath.Join(e.library, "Saga", "Comic (converted).cbz")
	file := e.fileAt(copied)
	assert.Equal(t, models.FileRoleMain, file.FileRole)
	require.NotNil(t, file.PageCount)
	assert.Equal(t, 2, *file.PageCount)
	after, err := os.ReadFile(other)
	require.NoError(t, err)
	assert.Equal(t, before, after, "the file that had the name is left alone")
	assertNotExists(t, source)
	record := e.conversionFor("qa-comic", source)
	require.NotNil(t, record.OutputPath)
	assert.Equal(t, copied, *record.OutputPath)
}

// With "(converted)" taken too, the copy is numbered, so no file already
// there is taken for it.
func TestDeleteOriginals_NumbersACopyWhenItsConvertedNameIsTaken(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	e.turnOnDeleteOriginals("qa-comic")
	source := e.writeRAR(testgen.RAR5Comic, "Saga/Comic.cbr")
	e.writeZIPComic("Saga/Comic.cbz", "Someone Else")
	e.writeZIPComic("Saga/Comic (converted).cbz", "Someone Else")

	require.NoError(t, e.runScan())

	copied := filepath.Join(e.library, "Saga", "Comic (converted 2).cbz")
	assert.Equal(t, models.FileRoleMain, e.fileAt(copied).FileRole)
	assertNotExists(t, source)
	assert.Equal(t, copied, *e.conversionFor("qa-comic", source).OutputPath)
}

// A copy this converter made that was since replaced by another file isn't
// its copy any more, so converting the changed source again puts the new
// copy beside that file.
func TestScanConvert_AReplacedCopyIsntTakenForTheNewOne(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	source, output := e.convertedComic("Saga")
	require.NoError(t, e.runScan())
	require.Equal(t, output, *e.conversionFor("qa-comic", source).OutputPath)

	require.NoError(t, os.Remove(output))
	e.writeZIPComic("Saga/Comic.cbz", "Someone Else")
	later := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(source, later, later))
	require.NoError(t, e.runScan())

	copied := filepath.Join(e.library, "Saga", "Comic (converted).cbz")
	assertExists(t, copied)
	record := e.conversionFor("qa-comic", source)
	assert.Equal(t, copied, *record.OutputPath)
	assert.True(t, record.MadeOutput())
}

// A copy kept for a changed source keeps its fingerprint, so replacing it
// later is still noticed.
func TestScanConvert_AReplacedCopyIsNoticedAfterAChangedSourceKeptIt(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	source, output := e.convertedComic("Saga")
	require.NoError(t, e.runScan())

	later := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(source, later, later))
	require.NoError(t, e.runScan())
	require.Nil(t, e.conversionFor("qa-comic", source).OutputPlaced, "the earlier copy is kept, as unknown")

	require.NoError(t, os.Remove(output))
	e.writeZIPComic("Saga/Comic.cbz", "Someone Else")
	later = later.Add(time.Hour)
	require.NoError(t, os.Chtimes(source, later, later))
	require.NoError(t, e.runScan())

	copied := filepath.Join(e.library, "Saga", "Comic (converted).cbz")
	assertExists(t, copied)
	assert.Equal(t, copied, *e.conversionFor("qa-comic", source).OutputPath)
}

func TestDeleteOriginals_KeepsAChangedOriginal(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	source, output := e.convertedComic("Saga")
	require.NoError(t, e.runScan())
	require.Equal(t, []string{source}, e.deletableOriginals("qa-comic"))

	later := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(source, later, later))
	assert.Empty(t, e.deletableOriginals("qa-comic"))

	// The Scan converts the changed original again, and its copy can't go
	// where the earlier one is, so it's kept.
	e.turnOnDeleteOriginals("qa-comic")
	require.NoError(t, e.runScan())
	assertExists(t, source)
	assertExists(t, output)
}

func TestDeleteOriginals_KeepsAnOriginalWhoseCopyIsGone(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	source, output := e.convertedComic("Saga")
	require.NoError(t, e.runScan())
	require.NoError(t, os.Remove(output))
	assert.Empty(t, e.deletableOriginals("qa-comic"))

	e.turnOnDeleteOriginals("qa-comic")
	require.NoError(t, e.runScan())
	assertExists(t, source)
}

// A file put at the copy's path later, which imports as well, isn't taken
// for the copy, even with the same contents as another comic's.
func TestDeleteOriginals_KeepsAnOriginalWhoseCopyWasReplaced(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	source, output := e.convertedComic("Saga")
	_, otherOutput := e.convertedComic("Paper Girls")
	require.NoError(t, e.runScan())
	require.True(t, e.hasFileAt(output))

	other, err := os.ReadFile(otherOutput)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(output, other, 0o644))
	require.NoError(t, e.runScan())
	require.True(t, e.hasFileAt(output))
	assert.Len(t, e.deletableOriginals("qa-comic"), 1, "only Paper Girls")

	e.turnOnDeleteOriginals("qa-comic")
	require.NoError(t, e.runScan())
	assertExists(t, source)
}

func TestDeleteOriginals_KeepsAnOriginalWhoseCopyWasNotImported(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	// Its CBZ is a text file the Scan can't import.
	e.installPlugin("broken", `{
  "manifestVersion": 1,
  "id": "broken",
  "name": "broken",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["qaw"], "targetType": "cbz", "replacesSource": true}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + ".cbz"`))
	e.turnOnDeleteOriginals("broken")
	source := e.writeFile("Saga/Comic.qaw", "not a comic")
	output := filepath.Join(e.library, "Saga", "Comic.cbz")

	require.NoError(t, e.runScan())

	assertExists(t, output)
	assert.False(t, e.hasFileAt(output))
	assertExists(t, source)
	assert.Empty(t, e.deletableOriginals("broken"))
}

func TestDeleteOriginals_KeepsAnOriginalFromBeforeShishoKeptTrack(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	source, _ := e.convertedComic("Saga")
	require.NoError(t, e.runScan())
	e.exec("UPDATE plugin_conversions SET output_placed = NULL")
	assert.Empty(t, e.deletableOriginals("qa-comic"))

	e.turnOnDeleteOriginals("qa-comic")
	require.NoError(t, e.runScan())
	assertExists(t, source)
}

func TestDeleteOriginals_KeepsOriginalsWhileThePluginIsDisabledForTheLibrary(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	source, _ := e.convertedComic("Saga")
	require.NoError(t, e.runScan())
	e.turnOnDeleteOriginals("qa-comic")
	libraryID := e.listLibraryIDs()[0]
	require.NoError(t, e.worker.pluginService.SetLibraryOrder(e.ctx, libraryID, models.PluginHookInputConverter, []models.LibraryPluginHookConfig{
		{Scope: convertTestScope, PluginID: "qa-comic", Mode: models.PluginModeDisabled},
	}))
	assert.Empty(t, e.deletableOriginals("qa-comic"))

	require.NoError(t, e.runScan())
	assertExists(t, source)
}

func TestDeleteOriginals_KeepsOriginalsOfAConverterThatDoesNotReplaceItsSource(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	mainJS, err := os.ReadFile(filepath.Join("testdata", "plugins", "qa-comic", "main.js"))
	require.NoError(t, err)
	e.installPlugin("plain-comic", qaComicWithoutReplacesSource, string(mainJS))
	// Set directly: the API refuses it for this plugin.
	e.turnOnDeleteOriginals("plain-comic")
	source, output := e.convertedComic("Saga")

	require.NoError(t, e.runScan())

	e.assertConvertedComic(output)
	assertExists(t, source)
	assert.Empty(t, e.deletableOriginals("plain-comic"))
}

// A file found under the name a copy would get isn't the converter's own
// output, so it's still offered to the converter as a source.
func TestScanConvert_AFileFoundUnderTheOutputNameIsStillASource(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	cbr := e.writeRAR(testgen.RAR4Comic, "Saga/Saga.cbr")
	rarCBZ := e.writeRAR(testgen.RAR5Comic, "Saga/Saga.cbz")

	require.NoError(t, e.runScan())

	assert.Equal(t, 1, e.callCount("qa-comic", cbr))
	assert.Equal(t, 1, e.callCount("qa-comic", rarCBZ))
	// Each gets a copy of its own, whichever is converted first.
	var outputs []string
	for _, source := range []string{cbr, rarCBZ} {
		record := e.conversionFor("qa-comic", source)
		require.True(t, record.MadeOutput(), source)
		assertExists(t, *record.OutputPath)
		outputs = append(outputs, *record.OutputPath)
	}
	assert.ElementsMatch(t, []string{
		filepath.Join(e.library, "Saga", "Saga (converted).cbz"),
		filepath.Join(e.library, "Saga", "Saga (converted 2).cbz"),
	}, outputs)
}

func TestMonitor_DeletesANewOriginalOnceItsCopyIsImported(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	e.turnOnDeleteOriginals("qa-comic")
	libraryID := e.listLibraryIDs()[0]

	m := newMonitor(e.worker)
	m.pathToLibrary[e.library] = libraryID
	source, output := e.convertedComic("Saga")

	m.pending[source] = pendingEvent{Op: fsnotify.Create, LibraryID: libraryID}
	m.processPendingEvents()

	e.assertConvertedComic(output)
	assertNotExists(t, source)
	assert.False(t, e.hasFileAt(source))
	assert.True(t, m.isIgnored(source), "the deletion doesn't set off another event")
}

func TestDeleteOriginals_MainFileOriginalIsKept(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	// A converter that makes a CBZ copy of a CBZ, which is a main File.
	e.installPlugin("cbz-copier", `{
  "manifestVersion": 1,
  "id": "cbz-copier",
  "name": "cbz-copier",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["cbz"], "targetType": "cbz", "replacesSource": true}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + " (copy).cbz"`))
	e.turnOnDeleteOriginals("cbz-copier")
	source := e.writeZIPComic("Saga/Comic.cbz", "Saga")

	require.NoError(t, e.runScan())

	assertExists(t, filepath.Join(e.library, "Saga", "Comic (copy).cbz"))
	assertExists(t, source)
	assert.Equal(t, models.FileRoleMain, e.fileAt(source).FileRole)
}

func TestDeleteOriginals_KeepsAnOriginalWhoseCopyCanNoLongerBeRead(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	source, output := e.convertedComic("Saga")
	require.NoError(t, e.runScan())
	require.NoError(t, os.WriteFile(output, []byte("not a zip"), 0o644))
	e.turnOnDeleteOriginals("qa-comic")

	require.NoError(t, e.runScan())

	assertExists(t, source)
	assert.Empty(t, e.deletableOriginals("qa-comic"))
}

// A source converted again after it changed finds its earlier copy under
// the output's name. That copy is still the converter's own, so it isn't
// offered back, but it isn't a copy of this version, so the source stays.
func TestDeleteOriginals_AChangedOriginalsEarlierCopyIsStillTheConvertersOwn(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	source, output := e.convertedComic("Saga")
	require.NoError(t, e.runScan())
	e.turnOnDeleteOriginals("qa-comic")
	later := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(source, later, later))

	require.NoError(t, e.runScan())
	require.NoError(t, e.runScan())

	assertExists(t, source)
	assert.Equal(t, 2, e.callCount("qa-comic", source))
	assert.Zero(t, e.callCount("qa-comic", output), "its own copy isn't offered back")
	assert.Nil(t, e.conversionFor("qa-comic", source).OutputPlaced)
}

func TestDeleteOriginals_KeepsOriginalsWhileThePluginIsDisabled(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	source, _ := e.convertedComic("Saga")
	require.NoError(t, e.runScan())
	e.turnOnDeleteOriginals("qa-comic")
	e.worker.pluginManager.UnloadPlugin(convertTestScope, "qa-comic")
	assert.Empty(t, e.deletableOriginals("qa-comic"))

	require.NoError(t, e.runScan())
	assertExists(t, source)
}

// A watcher batch deletes the files a chain made along the way too.
func TestMonitor_DeletesAnOriginalMadeEarlierInTheChain(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installPlugin("unpack", `{
  "manifestVersion": 1,
  "id": "unpack",
  "name": "unpack",
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["qx0"], "targetType": "qaw", "replacesSource": true}}
}`, countingConverterJS(`baseName(ctx.sourcePath) + ".qaw"`))
	wrapManifest, err := os.ReadFile(filepath.Join("testdata", "plugins", "qa-wrap", "manifest.json"))
	require.NoError(t, err)
	wrapJS, err := os.ReadFile(filepath.Join("testdata", "plugins", "qa-wrap", "main.js"))
	require.NoError(t, err)
	e.installPlugin("qa-wrap", strings.Replace(string(wrapManifest), `"targetTypes"`, `"replacesSource": true, "targetTypes"`, 1), string(wrapJS))
	e.turnOnDeleteOriginals("unpack")
	e.turnOnDeleteOriginals("qa-wrap")
	libraryID := e.listLibraryIDs()[0]

	m := newMonitor(e.worker)
	m.pathToLibrary[e.library] = libraryID
	source := e.writeFile("Saga/book.qx0", "some text")
	middle := filepath.Join(e.library, "Saga", "book.qaw")

	m.pending[source] = pendingEvent{Op: fsnotify.Create, LibraryID: libraryID}
	m.processPendingEvents()

	assert.Equal(t, []string{filepath.Join(e.library, "Saga", "book.epub")}, e.importedPaths())
	assertNotExists(t, middle)
	assertExists(t, source)
}

// deleteOriginalsWith runs the deletion pass of a Scan of the first Library,
// calling each with the source before it's deleted.
func (e *convertEnv) deleteOriginalsWith(each func(source string)) {
	e.t.Helper()
	libraryID := e.listLibraryIDs()[0]
	library, err := e.worker.libraryService.RetrieveLibrary(e.ctx, libraries.RetrieveLibraryOptions{ID: &libraryID})
	require.NoError(e.t, err)
	discard := func(string, logger.Data) {}
	e.worker.deleteConvertedOriginals(e.ctx, library, nil, conversionLog{info: discard, warn: discard}, each)
}

// twoConvertedComics converts two comics with the setting off and returns
// their sources.
func (e *convertEnv) twoConvertedComics() (string, string) {
	e.t.Helper()
	e.installQAPlugin("qa-comic")
	first, _ := e.convertedComic("One")
	second, _ := e.convertedComic("Two")
	require.NoError(e.t, e.runScan())
	require.Len(e.t, e.deletableOriginals("qa-comic"), 2)
	e.turnOnDeleteOriginals("qa-comic")
	return first, second
}

// Turning the setting off part way through stops the deletions not yet made.
func TestDeleteOriginals_StopsWhenTheSettingIsTurnedOffPartWay(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	first, second := e.twoConvertedComics()

	var deleted []string
	e.deleteOriginalsWith(func(source string) {
		deleted = append(deleted, source)
		plugin, err := e.worker.pluginService.RetrievePlugin(e.ctx, convertTestScope, "qa-comic")
		require.NoError(t, err)
		plugin.DeleteOriginals = false
		require.NoError(t, e.worker.pluginService.UpdatePluginColumns(e.ctx, plugin, "delete_originals"))
	})

	require.Len(t, deleted, 1)
	kept := first
	if deleted[0] == first {
		kept = second
	}
	assertExists(t, kept)
}

// An original that changes after the pass found it is kept.
func TestDeleteOriginals_KeepsAnOriginalThatChangesPartWay(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	first, second := e.twoConvertedComics()

	var deleted []string
	e.deleteOriginalsWith(func(source string) {
		deleted = append(deleted, source)
		other := first
		if source == first {
			other = second
		}
		f, err := os.OpenFile(other, os.O_APPEND|os.O_WRONLY, 0)
		require.NoError(t, err)
		_, err = f.WriteString("more")
		require.NoError(t, err)
		require.NoError(t, f.Close())
	})

	require.Len(t, deleted, 1)
}

// An original that is a supplement in two Libraries sharing a folder loses
// its entry in both.
func TestDeleteOriginals_RemovesTheSupplementEntryInEveryLibrary(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.createLibrary([]string{e.library})
	e.installQAPlugin("qa-comic")
	source, output := e.convertedComic("Saga")
	require.NoError(t, e.runScan())
	var entries int
	for _, f := range e.listFiles() {
		if f.Filepath == source {
			entries++
		}
	}
	require.Equal(t, 2, entries, "a supplement in each Library")

	e.turnOnDeleteOriginals("qa-comic")
	require.NoError(t, e.runScan())

	assertNotExists(t, source)
	assert.False(t, e.hasFileAt(source))
	assert.True(t, e.hasFileAt(output))
}

// The original's sidecar goes with it.
func TestDeleteOriginals_DeletesTheOriginalsSidecar(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	source, _ := e.convertedComic("Saga")
	require.NoError(t, e.runScan())
	sidecarPath := sidecar.FileSidecarPath(source)
	require.NoError(t, os.WriteFile(sidecarPath, []byte(`{"version":1}`), 0o644))

	e.turnOnDeleteOriginals("qa-comic")
	require.NoError(t, e.runScan())

	assertNotExists(t, source)
	assertNotExists(t, sidecarPath)
}

// Organizing moves the original and its copy, and their conversion record
// moves with them, so turning the setting on afterwards still deletes the
// original at its new path.
func TestDeleteOriginals_DeletesAnOriginalOrganizeMoved(t *testing.T) {
	t.Parallel()
	e := newOrganizedConvertEnv(t)
	e.installQAPlugin("qa-comic")
	source, output := e.convertedComic("Loose")

	require.NoError(t, e.runScan())

	var records []*models.PluginConversion
	require.NoError(t, e.db.NewSelect().Model(&records).Scan(e.ctx))
	require.Len(t, records, 1)
	record := records[0]
	require.NotNil(t, record.OutputPath)
	require.NotEqual(t, source, record.SourcePath, "organize moved the original")
	require.NotEqual(t, output, *record.OutputPath, "organize moved the copy")
	assertExists(t, record.SourcePath)
	require.True(t, e.hasFileAt(*record.OutputPath))
	require.Equal(t, []string{record.SourcePath}, e.deletableOriginals("qa-comic"))

	e.turnOnDeleteOriginals("qa-comic")
	require.NoError(t, e.runScan())

	assertNotExists(t, record.SourcePath)
	assertExists(t, *record.OutputPath)
	assert.True(t, e.hasFileAt(*record.OutputPath))
}

// With Organize file structure on, a copy whose organized name an original
// still holds takes a numbered name. Once the original is deleted, the copy
// takes the name it frees.
func TestDeleteOriginals_ACopyTakesTheNameItsOriginalFrees(t *testing.T) {
	t.Parallel()
	e := newOrganizedConvertEnv(t)
	e.installQAPlugin("qa-comic")
	// A RAR named .cbz, already at the name organizing gives its copy.
	source := e.writeRAR(testgen.RAR5Comic, filepath.Join("Fixture Comic", "Fixture Comic.cbz"))
	numbered := filepath.Join(e.library, "Fixture Comic", "Fixture Comic (1).cbz")

	require.NoError(t, e.runScan())
	require.True(t, e.hasFileAt(numbered), "the original holds the copy's organized name")

	e.turnOnDeleteOriginals("qa-comic")
	require.NoError(t, e.runScan())

	assertNotExists(t, numbered)
	assert.True(t, e.hasFileAt(source), "the copy takes the name the original freed")
	assert.Equal(t, source, *e.conversionFor("qa-comic", source).OutputPath)
}

// The watcher can delete an original converted in an earlier batch, when an
// event that changes nothing it compares, such as a chmod, brings it back.
// Its copy takes the freed name too, and search follows the rename.
func TestMonitor_ACopyTakesTheNameItsOriginalFrees(t *testing.T) {
	t.Parallel()
	e := newOrganizedConvertEnv(t)
	e.installQAPlugin("qa-comic")
	source := e.writeRAR(testgen.RAR5Comic, filepath.Join("Fixture Comic", "Fixture Comic.cbz"))
	numbered := filepath.Join(e.library, "Fixture Comic", "Fixture Comic (1).cbz")
	require.NoError(t, e.runScan())
	require.True(t, e.hasFileAt(numbered), "the original holds the copy's organized name")

	e.turnOnDeleteOriginals("qa-comic")
	libraryID := e.listLibraryIDs()[0]
	m := newMonitor(e.worker)
	m.pathToLibrary[e.library] = libraryID
	m.pending[source] = pendingEvent{Op: fsnotify.Chmod, LibraryID: libraryID}
	m.processPendingEvents()

	assertNotExists(t, numbered)
	require.True(t, e.hasFileAt(source), "the copy takes the name the original freed")
	file, err := e.worker.bookService.RetrieveFile(e.ctx, books.RetrieveFileOptions{Filepath: &source, LibraryID: &libraryID})
	require.NoError(t, err)
	var indexed struct {
		Filenames string `bun:"filenames"`
	}
	require.NoError(t, e.db.NewRaw("SELECT filenames FROM books_fts WHERE rowid = ?", file.BookID).Scan(e.ctx, &indexed))
	assert.Equal(t, source, indexed.Filenames, "search follows the rename")
}

// In a folder named like the original, the Book's sidecar has the path the
// original's own would, and it stays.
func TestDeleteOriginals_KeepsTheBooksSidecarAtTheOriginalsSidecarPath(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	source := e.writeRAR(testgen.RAR5Comic, filepath.Join("Comic.cbr", "Comic.cbr"))
	require.NoError(t, e.runScan())
	sidecarPath := sidecar.FileSidecarPath(source)
	require.Equal(t, sidecar.BookSidecarPath(filepath.Dir(source)), sidecarPath)
	require.NoError(t, os.WriteFile(sidecarPath, []byte(`{"version":1}`), 0o644))

	e.turnOnDeleteOriginals("qa-comic")
	require.NoError(t, e.runScan())

	assertNotExists(t, source)
	assertExists(t, sidecarPath)
}

// sidecarKept writes a sidecar beside paths[0], as the
// original's, and runs removeOriginalsSidecar with paths as its aliases.
// It reports whether the sidecar is still there.
func (e *convertEnv) sidecarKept(paths ...string) bool {
	e.t.Helper()
	for _, path := range paths {
		require.NoError(e.t, os.MkdirAll(filepath.Dir(path), 0o755))
	}
	sidecarPath := sidecar.FileSidecarPath(paths[0])
	require.NoError(e.t, os.WriteFile(sidecarPath, []byte(`{"version":1}`), 0o644))
	discard := func(string, logger.Data) {}
	e.worker.removeOriginalsSidecar(e.ctx, paths, conversionLog{info: discard, warn: discard})
	_, err := os.Stat(sidecarPath)
	return err == nil
}

func TestDeleteOriginals_SidecarsABookMayUse(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	root := t.TempDir()

	assert.False(t, e.sidecarKept(filepath.Join(root, "Saga", "Comic.cbr")), "the original's own")
	// A folder named like the original, in any case, as a case-insensitive
	// file system would match it, is a folder Book's sidecar.
	assert.True(t, e.sidecarKept(filepath.Join(root, "Comic.cbr", "Comic.CBR")))
	// A file named after the original, such as a copy Comic.cbr.cbz, keys a
	// Book whose sidecar is Comic.cbr.metadata.json.
	require.NoError(t, os.MkdirAll(filepath.Join(root, "Loose"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "Loose", "Comic.cbr.cbz"), nil, 0o644))
	assert.True(t, e.sidecarKept(filepath.Join(root, "Loose", "Comic.cbr")))
}
