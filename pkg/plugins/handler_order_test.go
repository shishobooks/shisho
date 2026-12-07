package plugins

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/dop251/goja"
	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The order routes take the hook type from the URL. An unknown one, such as
// the removed outputGenerator, is rejected instead of read or stored.
func TestPluginOrder_RejectsUnknownHookType(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	library := insertTestLibrary(t, db, "Test Library")
	plugin := &models.Plugin{Scope: "test", ID: "p", Name: "P", Version: "1.0.0", Status: models.PluginStatusActive}
	_, err := db.NewInsert().Model(plugin).Exec(t.Context())
	require.NoError(t, err)
	h := NewHandler(svc, nil, nil)

	for _, tc := range []struct {
		name    string
		run     func(echo.Context) error
		body    string
		library bool
	}{
		{name: "get global order", run: h.getOrder},
		{name: "set global order", run: h.setOrder, body: `{"order":[{"scope":"test","id":"p"}]}`},
		{name: "get library order", run: h.getLibraryOrder, library: true},
		{name: "set library order", run: h.setLibraryOrder, body: `{"plugins":[{"scope":"test","id":"p"}]}`, library: true},
		{name: "reset library order", run: h.resetLibraryOrder, library: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(tc.body))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			c := echo.New().NewContext(req, httptest.NewRecorder())
			if tc.library {
				c.SetParamNames("id", "hookType")
				c.SetParamValues(strconv.Itoa(library.ID), "outputGenerator")
			} else {
				c.SetParamNames("hookType")
				c.SetParamValues("outputGenerator")
			}
			assertErrcodeFields(t, tc.run(c), http.StatusUnprocessableEntity, "validation_error")

			for _, table := range []string{"plugin_hook_configs", "library_plugin_customizations", "library_plugin_hook_configs"} {
				var n int
				require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM "+table).Scan(&n))
				assert.Zero(t, n, table)
			}
		})
	}
}

// The order routes accept exactly the hook types a plugin can provide.
func TestValidHookTypes_MatchRuntimeHookTypes(t *testing.T) {
	t.Parallel()
	all := &Runtime{inputConverter: goja.Undefined(), fileParser: goja.Undefined(), metadataEnricher: goja.Undefined()}
	valid := make([]string, 0, len(validHookTypes))
	for hookType := range validHookTypes {
		valid = append(valid, hookType)
	}
	assert.ElementsMatch(t, all.HookTypes(), valid)
}

// An order that names a plugin that isn't installed, as a page left open
// after an uninstall sends, is a 404 that changes nothing, not a failed
// foreign key.
func TestPluginOrder_UninstalledPluginReturnsNotFound(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	library := insertTestLibrary(t, db, "Test Library")
	plugin := &models.Plugin{Scope: "test", ID: "p", Name: "P", Version: "1.0.0", Status: models.PluginStatusActive}
	_, err := db.NewInsert().Model(plugin).Exec(t.Context())
	require.NoError(t, err)
	require.NoError(t, svc.AppendToOrder(t.Context(), models.PluginHookMetadataEnricher, "test", "p"))
	h := NewHandler(svc, nil, nil)

	for _, tc := range []struct {
		name    string
		run     func(echo.Context) error
		body    string
		library bool
	}{
		{name: "set global order", run: h.setOrder, body: `{"order":[{"scope":"test","id":"p"},{"scope":"test","id":"gone"}]}`},
		{name: "set library order", run: h.setLibraryOrder, body: `{"plugins":[{"scope":"test","id":"p"},{"scope":"test","id":"gone"}]}`, library: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(tc.body))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			c := echo.New().NewContext(req, httptest.NewRecorder())
			if tc.library {
				c.SetParamNames("id", "hookType")
				c.SetParamValues(strconv.Itoa(library.ID), models.PluginHookMetadataEnricher)
			} else {
				c.SetParamNames("hookType")
				c.SetParamValues(models.PluginHookMetadataEnricher)
			}
			assertErrcodeFields(t, tc.run(c), http.StatusNotFound, "not_found")

			var global, customized int
			require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM plugin_hook_configs").Scan(&global))
			assert.Equal(t, 1, global, "the global order is left as it was")
			require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM library_plugin_customizations").Scan(&customized))
			assert.Zero(t, customized, "no library order is started")
		})
	}
}

// A failed plugin lookup is a 500, not the 404 for a plugin that isn't
// installed, and it changes nothing.
func TestPluginOrder_FailedPluginLookupIsNotNotFound(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	library := insertTestLibrary(t, db, "Test Library")
	plugin := &models.Plugin{Scope: "test", ID: "p", Name: "P", Version: "1.0.0", Status: models.PluginStatusActive}
	_, err := db.NewInsert().Model(plugin).Exec(t.Context())
	require.NoError(t, err)
	require.NoError(t, svc.AppendToOrder(t.Context(), models.PluginHookMetadataEnricher, "test", "p"))
	require.NoError(t, svc.SetLibraryOrder(t.Context(), library.ID, models.PluginHookMetadataEnricher,
		[]models.LibraryPluginHookConfig{{Scope: "test", PluginID: "p", Mode: models.PluginModeDisabled}}))
	// Renaming the table makes the lookup fail. SQLite repoints the order
	// tables' foreign keys at the new name, so their rows stay.
	_, err = db.ExecContext(t.Context(), "ALTER TABLE plugins RENAME TO plugins_unreachable")
	require.NoError(t, err)
	h := NewHandler(svc, nil, nil)

	for _, tc := range []struct {
		name    string
		run     func(echo.Context) error
		body    string
		library bool
	}{
		{name: "set global order", run: h.setOrder, body: `{"order":[{"scope":"test","id":"p","mode":"disabled"}]}`},
		{name: "set library order", run: h.setLibraryOrder, body: `{"plugins":[{"scope":"test","id":"p","mode":"enabled"}]}`, library: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(tc.body))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			e := echo.New()
			e.HTTPErrorHandler = errcodes.NewHandler().Handle
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)
			if tc.library {
				c.SetParamNames("id", "hookType")
				c.SetParamValues(strconv.Itoa(library.ID), models.PluginHookMetadataEnricher)
			} else {
				c.SetParamNames("hookType")
				c.SetParamValues(models.PluginHookMetadataEnricher)
			}
			err := tc.run(c)
			require.Error(t, err)
			// Rendered the way the server renders it.
			e.HTTPErrorHandler(err, c)
			assert.Equal(t, http.StatusInternalServerError, rec.Code)

			var globalMode, libraryMode string
			require.NoError(t, db.QueryRow("SELECT mode FROM plugin_hook_configs WHERE plugin_id = 'p'").Scan(&globalMode))
			assert.Equal(t, models.PluginModeEnabled, globalMode, "the global order is left as it was")
			require.NoError(t, db.QueryRow("SELECT mode FROM library_plugin_hook_configs WHERE plugin_id = 'p'").Scan(&libraryMode))
			assert.Equal(t, models.PluginModeDisabled, libraryMode, "the library order is left as it was")
		})
	}
}
