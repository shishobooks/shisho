package plugins

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// failSecondFieldWrite makes the second insert into table fail, so a request
// that writes several field settings fails part way.
func failSecondFieldWrite(t *testing.T, svc *Service, table string) {
	t.Helper()
	_, err := svc.db.Exec(`CREATE TRIGGER fail_second_field_write BEFORE INSERT ON ` + table + `
		WHEN (SELECT COUNT(*) FROM ` + table + `) >= 1
		BEGIN SELECT RAISE(ABORT, 'injected field setting fault'); END`)
	require.NoError(t, err)
}

// The Series and Number switch writes both members in one transaction, so
// a failure part way leaves neither changed.
func TestSetFieldSettings_SeriesMembersRollBackTogether(t *testing.T) {
	t.Parallel()
	h, svc, _ := newSeriesFieldsHandler(t)
	failSecondFieldWrite(t, svc, "plugin_field_settings")

	c := newErrorTestContext(`{"fields":{"series":false}}`, "scope", "community", "id", "test-plugin")
	assertServerFault(t, h.setFieldSettings(c))

	settings, err := svc.GetFieldSettings(context.Background(), "community", "test-plugin")
	require.NoError(t, err)
	assert.Empty(t, settings)
}

func TestSetLibraryFieldSettings_SeriesMembersRollBackTogether(t *testing.T) {
	t.Parallel()
	h, svc, libraryID := newSeriesFieldsHandler(t)
	failSecondFieldWrite(t, svc, "library_plugin_field_settings")

	c := newErrorTestContext(`{"fields":{"series":false}}`,
		"id", strconv.Itoa(libraryID), "scope", "community", "pluginId", "test-plugin")
	assertServerFault(t, h.setLibraryFieldSettings(c))

	settings, err := svc.GetLibraryFieldSettings(context.Background(), libraryID, "community", "test-plugin")
	require.NoError(t, err)
	assert.Empty(t, settings)
}

// A library-scoped write for a library that doesn't exist is a 404, not a
// failed foreign key.
func TestLibraryScopedWrites_MissingLibraryIs404(t *testing.T) {
	t.Parallel()
	h, _, libraryID := newSeriesFieldsHandler(t)
	missing := strconv.Itoa(libraryID + 1000)

	c := newErrorTestContext(`{"fields":{"title":false}}`,
		"id", missing, "scope", "community", "pluginId", "test-plugin")
	assertErrcode(t, h.setLibraryFieldSettings(c), http.StatusNotFound, "not_found", "Library not found.")

	c = newErrorTestContext(`{"plugins":[{"scope":"community","id":"test-plugin"}]}`,
		"id", missing, "hookType", "metadataEnricher")
	assertErrcode(t, h.setLibraryOrder(c), http.StatusNotFound, "not_found", "Library not found.")
}

// A failed library lookup is a 500, not the 404 for a missing library.
func TestLibraryScopedWrites_LibraryLookupFailureIsServerError(t *testing.T) {
	t.Parallel()
	h, svc, libraryID := newSeriesFieldsHandler(t)
	_, err := svc.db.Exec("ALTER TABLE libraries RENAME TO libraries_gone")
	require.NoError(t, err)

	c := newErrorTestContext(`{"fields":{"title":false}}`,
		"id", strconv.Itoa(libraryID), "scope", "community", "pluginId", "test-plugin")
	assertServerFault(t, h.setLibraryFieldSettings(c))

	c = newErrorTestContext(`{"plugins":[{"scope":"community","id":"test-plugin"}]}`,
		"id", strconv.Itoa(libraryID), "hookType", "metadataEnricher")
	assertServerFault(t, h.setLibraryOrder(c))
}

// The library-scoped writes check the library inside their own
// transaction, so a library deleted after the request arrived is the 404's
// sentinel, never a failed foreign key.
func TestLibraryScopedWrites_CheckTheLibraryInTheirTransaction(t *testing.T) {
	t.Parallel()
	_, svc, libraryID := newSeriesFieldsHandler(t)
	ctx := context.Background()
	missing := libraryID + 1000

	err := svc.SetLibraryFieldSettings(ctx, missing, "community", "test-plugin", map[string]bool{"title": false})
	require.ErrorIs(t, err, ErrLibraryNotFound)

	err = svc.SetLibraryOrder(ctx, missing, "metadataEnricher", []models.LibraryPluginHookConfig{{Scope: "community", PluginID: "test-plugin"}})
	require.ErrorIs(t, err, ErrLibraryNotFound)
}
