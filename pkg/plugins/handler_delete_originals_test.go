package plugins

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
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
		assert.False(t, e.row(t, id).DeleteOriginals, id)

		// Turning it off is always allowed.
		_, err = patchPlugin(t, e, id, `{"delete_originals":false}`)
		require.NoError(t, err, id)
	}
}

func TestCountDeletableOriginals_CountsWhatTheSettingWouldDelete(t *testing.T) {
	t.Parallel()
	e := newLifecycleEnv(t)
	e.install(t, lifecycleSpec{id: "conv", version: "1.0.0", converter: true, replacesSource: true}, models.PluginStatusActive, "")
	require.NoError(t, e.svc.SetOrder(t.Context(), models.PluginHookInputConverter, []models.PluginHookConfig{
		{Scope: "test", PluginID: "conv", Mode: models.PluginModeEnabled},
	}))
	root := t.TempDir()
	library := insertTestLibrary(t, e.db, "Books")
	_, err := e.db.NewInsert().Model(&models.LibraryPath{LibraryID: library.ID, Filepath: root, CreatedAt: time.Now(), UpdatedAt: time.Now()}).Exec(t.Context())
	require.NoError(t, err)

	// One original whose copy Shisho put in place and imported, and one
	// whose copy was already there.
	convert := func(name string, placed bool) {
		source := filepath.Join(root, name+".lcc")
		output := filepath.Join(root, name+".epub")
		require.NoError(t, os.WriteFile(source, []byte("source"), 0o644))
		require.NoError(t, os.WriteFile(output, []byte("output"), 0o644))
		info, err := os.Stat(source)
		require.NoError(t, err)
		require.NoError(t, e.svc.SaveConversion(t.Context(), &models.PluginConversion{
			Scope: "test", PluginID: "conv", SourcePath: source, SourceSize: info.Size(), SourceModifiedAt: info.ModTime(),
			PluginVersion: "1.0.0", Outcome: models.PluginConversionConverted, OutputPath: &output, OutputPlaced: &placed,
		}))
		book := &models.Book{LibraryID: library.ID, Filepath: filepath.Join(root, name), Title: name, TitleSource: models.DataSourceFilepath, SortTitle: name, SortTitleSource: models.DataSourceFilepath, AuthorSource: models.DataSourceFilepath, CreatedAt: time.Now(), UpdatedAt: time.Now()}
		_, err = e.db.NewInsert().Model(book).Exec(t.Context())
		require.NoError(t, err)
		_, err = e.db.NewInsert().Model(&models.File{
			LibraryID: library.ID, BookID: book.ID, Filepath: output, FileType: models.FileTypeEPUB, FileRole: models.FileRoleMain,
			CreatedAt: time.Now(), UpdatedAt: time.Now(),
		}).Exec(t.Context())
		require.NoError(t, err)
	}
	convert("made", true)
	convert("found", false)

	assert.Equal(t, 1, deletableOriginalsCount(t, e, "conv"), "the count is as if the setting were on")
	assert.False(t, e.row(t, "conv").DeleteOriginals)

	// Nothing to count for a plugin that isn't enabled.
	_, err = patchPlugin(t, e, "conv", `{"enabled":false}`)
	require.NoError(t, err)
	assert.Zero(t, deletableOriginalsCount(t, e, "conv"))
}
