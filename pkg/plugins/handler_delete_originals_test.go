package plugins

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// patchPlugin runs PATCH /plugins/installed/test/:id with body.
func patchPlugin(t *testing.T, e *lifecycleEnv, id, body string) (PluginResponse, error) {
	t.Helper()
	c, rec := pluginRequestContext(body, "test", id)
	if err := e.h.update(c); err != nil {
		return PluginResponse{}, err
	}
	require.Equal(t, http.StatusOK, rec.Code)
	var resp PluginResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	return resp, nil
}

// deletableOriginalsCount runs GET
// /plugins/installed/test/:id/deletable-originals.
func deletableOriginalsCount(t *testing.T, e *lifecycleEnv, id string) int {
	t.Helper()
	c, rec := pluginRequestContext("", "test", id)
	require.NoError(t, e.h.countDeletableOriginals(c))
	require.Equal(t, http.StatusOK, rec.Code)
	var resp DeletableOriginalsResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	return resp.Count
}

func TestUpdate_DeleteOriginalsTurnsOnAndOff(t *testing.T) {
	t.Parallel()
	e := newLifecycleEnv(t)
	e.install(t, lifecycleSpec{id: "conv", version: "1.0.0", converter: true, replacesSource: true}, models.PluginStatusActive, "")
	assert.False(t, e.row(t, "conv").DeleteOriginals, "it starts off")

	resp, err := patchPlugin(t, e, "conv", `{"delete_originals":true}`)
	require.NoError(t, err)
	assert.True(t, resp.DeleteOriginals)
	assert.True(t, e.row(t, "conv").DeleteOriginals)

	// A PATCH of something else leaves it alone.
	_, err = patchPlugin(t, e, "conv", `{"auto_update":false}`)
	require.NoError(t, err)
	assert.True(t, e.row(t, "conv").DeleteOriginals)

	resp, err = patchPlugin(t, e, "conv", `{"delete_originals":false}`)
	require.NoError(t, err)
	assert.False(t, resp.DeleteOriginals)
	assert.False(t, e.row(t, "conv").DeleteOriginals)
}

// Only a converter whose manifest says its output can replace the source
// takes the setting.
func TestUpdate_DeleteOriginalsIsRefusedForOtherPlugins(t *testing.T) {
	t.Parallel()
	e := newLifecycleEnv(t)
	e.install(t, lifecycleSpec{id: "conv", version: "1.0.0", converter: true}, models.PluginStatusActive, "")
	e.install(t, lifecycleSpec{id: "enr", version: "1.0.0", enricher: true}, models.PluginStatusActive, "")

	for _, id := range []string{"conv", "enr"} {
		_, err := patchPlugin(t, e, id, `{"delete_originals":true}`)
		var codeErr *errcodes.Error
		require.ErrorAs(t, err, &codeErr, id)
		assert.Equal(t, http.StatusUnprocessableEntity, codeErr.HTTPCode, id)
		assert.Equal(t, "invalid_state", codeErr.Code, id)
		assert.False(t, e.row(t, id).DeleteOriginals, id)

		// Turning it off is always allowed.
		_, err = patchPlugin(t, e, id, `{"delete_originals":false}`)
		require.NoError(t, err, id)
	}
}

// originalsEnv is a Shisho with converters from .lcc to EPUB whose copies
// can replace their originals.
type originalsEnv struct {
	*lifecycleEnv
	t *testing.T
}

func newOriginalsEnv(t *testing.T, ids ...string) *originalsEnv {
	t.Helper()
	e := newLifecycleEnv(t)
	var order []models.PluginHookConfig
	for _, id := range ids {
		e.install(t, lifecycleSpec{id: id, version: "1.0.0", converter: true, replacesSource: true}, models.PluginStatusActive, "")
		order = append(order, models.PluginHookConfig{Scope: "test", PluginID: id, Mode: models.PluginModeEnabled})
	}
	require.NoError(t, e.svc.SetOrder(t.Context(), models.PluginHookInputConverter, order))
	return &originalsEnv{lifecycleEnv: e, t: t}
}

func (e *originalsEnv) addLibrary(roots ...string) *models.Library {
	e.t.Helper()
	library := insertTestLibrary(e.t, e.db, "Books")
	for _, root := range roots {
		lp := &models.LibraryPath{LibraryID: library.ID, Filepath: root, CreatedAt: time.Now(), UpdatedAt: time.Now()}
		_, err := e.db.NewInsert().Model(lp).Exec(e.t.Context())
		require.NoError(e.t, err)
		library.LibraryPaths = append(library.LibraryPaths, lp)
	}
	return library
}

// convert writes source and its copy name.epub beside it, and records that
// plugin converted it, with placed saying whether Shisho put the copy there.
// It returns the copy's path.
func (e *originalsEnv) convert(plugin, source string, placed bool) string {
	e.t.Helper()
	output := strings.TrimSuffix(source, filepath.Ext(source)) + ".epub"
	require.NoError(e.t, os.WriteFile(source, []byte("source"), 0o644))
	require.NoError(e.t, os.WriteFile(output, []byte("output"), 0o644))
	info, err := os.Stat(source)
	require.NoError(e.t, err)
	record := &models.PluginConversion{
		Scope: "test", PluginID: plugin, SourcePath: source, SourceSize: info.Size(), SourceModifiedAt: info.ModTime(),
		PluginVersion: "1.0.0", Outcome: models.PluginConversionConverted, OutputPath: &output, OutputPlaced: &placed,
	}
	if placed {
		outputInfo, err := os.Stat(output)
		require.NoError(e.t, err)
		record.SetOutput(outputInfo)
	}
	require.NoError(e.t, e.svc.SaveConversion(e.t.Context(), record))
	return output
}

// importFile adds a Book in library whose main File is at path.
func (e *originalsEnv) importFile(library *models.Library, path string) *models.File {
	e.t.Helper()
	book := &models.Book{
		LibraryID: library.ID, Filepath: path + ".book", Title: "Book", TitleSource: models.DataSourceFilepath,
		SortTitle: "Book", SortTitleSource: models.DataSourceFilepath, AuthorSource: models.DataSourceFilepath,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	_, err := e.db.NewInsert().Model(book).Exec(e.t.Context())
	require.NoError(e.t, err)
	file := &models.File{
		LibraryID: library.ID, BookID: book.ID, Filepath: path, FileType: models.FileTypeEPUB, FileRole: models.FileRoleMain,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	_, err = e.db.NewInsert().Model(file).Exec(e.t.Context())
	require.NoError(e.t, err)
	return file
}

func TestCountDeletableOriginals_CountsWhatTheSettingWouldDelete(t *testing.T) {
	t.Parallel()
	e := newOriginalsEnv(t, "conv")
	root := t.TempDir()
	library := e.addLibrary(root)
	// One original whose copy Shisho put in place and imported, and one
	// whose copy was already there.
	e.importFile(library, e.convert("conv", filepath.Join(root, "made.lcc"), true))
	e.importFile(library, e.convert("conv", filepath.Join(root, "found.lcc"), false))

	assert.Equal(t, 1, deletableOriginalsCount(t, e.lifecycleEnv, "conv"), "the count is as if the setting were on")
	assert.False(t, e.row(t, "conv").DeleteOriginals)

	// Nothing to count for a plugin that isn't enabled.
	_, err := patchPlugin(t, e.lifecycleEnv, "conv", `{"enabled":false}`)
	require.NoError(t, err)
	assert.Zero(t, deletableOriginalsCount(t, e.lifecycleEnv, "conv"))
}

// A source two Libraries share is one original to delete.
func TestCountDeletableOriginals_CountsASharedSourceOnce(t *testing.T) {
	t.Parallel()
	e := newOriginalsEnv(t, "conv")
	root := t.TempDir()
	first, second := e.addLibrary(root), e.addLibrary(root)
	output := e.convert("conv", filepath.Join(root, "book.lcc"), true)
	e.importFile(first, output)
	e.importFile(second, output)

	assert.Equal(t, 1, deletableOriginalsCount(t, e.lifecycleEnv, "conv"))
}

// A source that is a Track of an audiobook File belongs to that Book.
func TestDeletableOriginals_KeepsATrack(t *testing.T) {
	t.Parallel()
	e := newOriginalsEnv(t, "conv")
	root := t.TempDir()
	library := e.addLibrary(root)
	source := filepath.Join(root, "part2.lcc")
	e.importFile(library, e.convert("conv", source, true))
	audiobook := e.importFile(library, filepath.Join(root, "part1.lcc"))
	_, err := e.db.NewInsert().Model(&models.FileTrack{
		LibraryID: library.ID, FileID: audiobook.ID, SortOrder: 2, Filepath: source,
	}).Exec(t.Context())
	require.NoError(t, err)

	assert.Zero(t, deletableOriginalsCount(t, e.lifecycleEnv, "conv"))
}

// A converter whose copy didn't make it doesn't hide another converter's
// copy of the same source that did.
func TestDeletableOriginals_AnotherConvertersCopyCounts(t *testing.T) {
	t.Parallel()
	e := newOriginalsEnv(t, "first", "second")
	root := t.TempDir()
	library := e.addLibrary(root)
	source := filepath.Join(root, "book.lcc")
	// first's copy isn't imported; second's, under another name, is.
	e.convert("first", source, true)
	other := filepath.Join(root, "book (second).epub")
	require.NoError(t, os.WriteFile(other, []byte("output"), 0o644))
	record, err := e.svc.ListConversionsForPaths(t.Context(), []string{source})
	require.NoError(t, err)
	require.Len(t, record, 1)
	second := *record[0]
	second.ID, second.PluginID, second.OutputPath = 0, "second", &other
	otherInfo, err := os.Stat(other)
	require.NoError(t, err)
	second.SetOutput(otherInfo)
	require.NoError(t, e.svc.SaveConversion(t.Context(), &second))
	e.importFile(library, other)
	for _, id := range []string{"first", "second"} {
		_, err := patchPlugin(t, e.lifecycleEnv, id, `{"delete_originals":true}`)
		require.NoError(t, err)
	}

	deletable, err := e.mgr.DeletableOriginals(t.Context(), DeletableOriginalsQuery{LibraryID: library.ID, Roots: []string{root}})
	require.NoError(t, err)
	require.Len(t, deletable, 1)
	assert.Equal(t, "second", deletable[0].PluginID)
	assert.Zero(t, deletableOriginalsCount(t, e.lifecycleEnv, "first"))
	assert.Equal(t, 1, deletableOriginalsCount(t, e.lifecycleEnv, "second"))
}

func TestCountDeletableOriginals_UnknownPluginIsNotFound(t *testing.T) {
	t.Parallel()
	e := newLifecycleEnv(t)
	c, _ := pluginRequestContext("", "test", "missing")
	err := e.h.countDeletableOriginals(c)
	var codeErr *errcodes.Error
	require.ErrorAs(t, err, &codeErr)
	assert.Equal(t, http.StatusNotFound, codeErr.HTTPCode)
	assert.Equal(t, "not_found", codeErr.Code)
}

func TestCountDeletableOriginals_DatabaseFailureIsServerError(t *testing.T) {
	t.Parallel()
	e := newLifecycleEnv(t)
	_, err := e.db.Exec("DROP TABLE plugins")
	require.NoError(t, err)
	c, _ := pluginRequestContext("", "test", "conv")
	err = e.h.countDeletableOriginals(c)
	require.Error(t, err)
	var codeErr *errcodes.Error
	assert.NotErrorAs(t, err, &codeErr, "not a 4xx")
}
