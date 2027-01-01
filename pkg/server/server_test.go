package server

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/config"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/shishobooks/shisho/pkg/shishoapp"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/shishobooks/shisho/pkg/worker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew_RoutingBoundary(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	cfg := config.NewForTest()
	cfg.TestMode = false
	cfg.CacheDir = t.TempDir()
	originalNotFound := reflect.ValueOf(echo.NotFoundHandler).Pointer()
	srv, err := New(cfg, tc.db, tc.worker, nil, nil, nil, nil, nil, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, originalNotFound, reflect.ValueOf(echo.NotFoundHandler).Pointer(), "constructing a server must not mutate Echo's global fallback")

	for _, path := range []string{"/", "/books/42", "/settings", "/apiary", "/opds-other"} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			rec := httptest.NewRecorder()
			srv.Handler.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
			assert.Equal(t, http.StatusOK, rec.Code, "%s %s", method, path)
			assert.Contains(t, rec.Header().Get(echo.HeaderContentType), "text/html")
			assert.Equal(t, "no-cache", rec.Header().Get(echo.HeaderCacheControl))
			if method == http.MethodHead {
				assert.Empty(t, rec.Body.String())
			}
		}
	}
	for _, prefix := range []string{"/api", "/opds", "/kobo", "/ereader", "/e"} {
		for _, path := range []string{prefix, prefix + "/missing/nested/path"} {
			rec := httptest.NewRecorder()
			srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			assert.Equal(t, http.StatusNotFound, rec.Code, path)
			assert.Contains(t, rec.Header().Get(echo.HeaderContentType), "application/json")
			if strings.HasPrefix(path, "/e/") {
				// Echo's terminal parameter matches the remainder of the path.
				assert.Contains(t, rec.Body.String(), `"message":"Short URL not found."`)
			} else {
				assert.Contains(t, rec.Body.String(), `"code":"not_found"`)
			}
		}
	}
	for _, path := range []string{"/api/books/42/missing", "/opds/v1/missing", "/ereader/key/missing/unknown", "/kobo/missing/unknown", "/kobo/missing/all/unknown"} {
		rec := httptest.NewRecorder()
		srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		assert.Equal(t, http.StatusNotFound, rec.Code, path)
		assert.Contains(t, rec.Body.String(), `"code":"not_found"`)
	}
	for _, path := range []string{"/api/books", "/api/libraries", "/api/settings/user"} {
		rec := httptest.NewRecorder()
		srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		assert.Equal(t, http.StatusUnauthorized, rec.Code, path)
	}
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	assert.Equal(t, http.StatusOK, rec.Code)
	// Uptime monitors often probe with HEAD, which must not fall through to
	// the frontend and report HTML.
	rec = httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/health", nil))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
}

func TestNew_ServerAddress(t *testing.T) {
	t.Parallel()
	cfg := config.NewForTest()
	cfg.TestMode = false
	cfg.ServerHost = "::1"
	cfg.ServerPort = 3689
	srv, err := New(cfg, testdb.New(t), &worker.Worker{}, nil, nil, nil, nil, nil, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, "[::1]:3689", srv.Addr)
}

func TestNew_DemoModeSession(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	cfg := config.NewForTest()
	cfg.CacheDir = t.TempDir()
	svc := auth.NewService(tc.db, cfg.JWTSecret, cfg.SessionDuration())
	_, err := svc.CreateFirstAdmin(t.Context(), "admin", nil, "test-password-123")
	require.NoError(t, err)

	for _, demo := range []bool{false, true} {
		cfg.DemoMode = demo
		srv, err := New(cfg, tc.db, tc.worker, nil, nil, nil, nil, nil, nil, nil)
		require.NoError(t, err)
		rec := httptest.NewRecorder()
		srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/status", nil))
		assert.Equal(t, http.StatusOK, rec.Code)
		expected := `{"needs_setup":false,"demo_mode":false,"pdf_render_key":"200-85"}`
		if demo {
			expected = `{"needs_setup":false,"demo_mode":true,"pdf_render_key":"200-85"}`
		}
		assert.JSONEq(t, expected, rec.Body.String())

		rec = httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"admin","password":"test-password-123"}`))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		srv.Handler.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		cookies := rec.Result().Cookies()
		require.NotEmpty(t, cookies)

		if demo {
			for _, path := range []string{"/api/users/1/reset-password", "/api/jobs", "/api/books/42", "/api/settings", "/api/auth/setup"} {
				rec = httptest.NewRecorder()
				req = httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
				req.AddCookie(cookies[0])
				srv.Handler.ServeHTTP(rec, req)
				assert.Equal(t, http.StatusForbidden, rec.Code, path)
				assert.Contains(t, rec.Body.String(), `"code":"demo_mode"`)
			}
		}

		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
		req.AddCookie(cookies[0])
		srv.Handler.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusNoContent, rec.Code)
		require.NotEmpty(t, rec.Result().Cookies())
		assert.Negative(t, rec.Result().Cookies()[0].MaxAge)
	}
}

// The Public Demo never contacts GitHub, whatever update_check_enabled says.
func TestUpdateCheckConfig_OffInDemoMode(t *testing.T) {
	t.Parallel()
	cfg := config.NewForTest()
	cfg.UpdateCheckEnabled = true
	assert.True(t, updateCheckConfig(cfg).Enabled)

	cfg.DemoMode = true
	assert.False(t, updateCheckConfig(cfg).Enabled)
}

func TestNew_DemoModeRoutes(t *testing.T) {
	// Test-mode route registration sets the shared plugin download policy.
	originalHTTP := plugins.AllowLoopbackHTTPDownloads
	t.Cleanup(func() { plugins.AllowLoopbackHTTPDownloads = originalHTTP })

	for _, demo := range []bool{false, true} {
		name := "normal"
		if demo {
			name = "demo"
		}
		t.Run(name, func(t *testing.T) {
			cfg := config.NewForTest()
			cfg.DemoMode = demo
			cfg.TestMode = true
			cfg.CacheDir = t.TempDir()
			srv, err := New(cfg, testdb.New(t), &worker.Worker{}, nil, nil, nil, nil, nil, nil, nil)
			require.NoError(t, err)
			e := srv.Handler.(*echo.Echo)
			routes := make(map[string]bool)
			for _, route := range e.Routes() {
				routes[route.Method+" "+route.Path] = true
				if demo {
					for _, prefix := range []string{"/opds", "/ereader", "/e/", "/kobo", "/koreader", "/api/plugins", "/api/test", "/api/share/", "/api/uploads"} {
						// The KOReader plugin's routes are all POSTs, which
						// the middleware refuses.
						if strings.HasPrefix(route.Path, "/koreader/plugin/") && route.Method == http.MethodPost {
							continue
						}
						assert.False(t, strings.HasPrefix(route.Path, prefix), "unexpected route: %s %s", route.Method, route.Path)
					}
					assert.NotContains(t, route.Path, "/plugins/")
				}
			}

			for _, route := range []string{
				"GET /opds/v1/catalog",
				"GET /ereader/key/:credential/",
				"GET /e/:shortCode",
				"GET /kobo/:credential/v1/library/sync",
				"PUT /koreader/syncs/progress",
				"GET /kobo/:credential/all/v1/library/sync",
				"GET /kobo/:credential/library/:scopeId/v1/library/sync",
				"GET /api/plugins/installed",
				"GET /api/plugins/installed/:scope/:id/skipped-files",
				"GET /api/plugins/installed/:scope/:id/deletable-originals",
				"GET /api/plugins/identifier-types",
				"GET /api/plugins/order/:hookType",
				"POST /api/plugins/search",
				"POST /api/plugins/apply",
				"GET /api/libraries/:id/plugins/order/:hookType",
				"GET /api/libraries/:id/unopened-files",
				"POST /api/libraries/:id/unopened-files/:extension/dismiss",
				"GET /api/test/plugins/fixture-info",
				"GET /api/share/:token",
				"GET /api/share/:token/cover",
				"GET /api/share/:token/files/:fileId/cover",
				"GET /api/share/:token/files/:fileId/download",
				"HEAD /api/share/:token/files/:fileId/download",
				"GET /api/users/directory",
				// Demo Mode adds no books, so uploading isn't there at all.
				"GET /api/uploads/current", "POST /api/uploads",
				"PATCH /api/uploads/transfers/:storageId", "HEAD /api/uploads/transfers/:storageId",
			} {
				assert.Equal(t, !demo, routes[route], route)
			}
			for _, route := range []string{
				"GET /api/auth/status", "POST /api/auth/login", "POST /api/auth/logout",
				"GET /api/books", "GET /api/books/files/:id/download",
				"GET /api/books/files/:id/page/:pageNum", "GET /api/books/files/:id/stream",
				"GET /api/books/files/:id/tracks/:trackId/stream",
				"GET /api/books/:id/share-links", "POST /api/books/:id/share-links",
				"POST /api/books/:id/share-links/:linkId/revoke", "DELETE /api/books/:id/share-links/:linkId",
				"GET /api/user/libraries",
				// Demo Mode loads no plugins, so the list is empty, and the
				// middleware refuses the retry.
				"GET /api/libraries/:id/skipped-files", "POST /api/libraries/:id/skipped-files/:skippedFileId/retry",
				// The update check stays registered; Demo Mode turns the
				// check off, so it never contacts GitHub.
				"GET /api/update-check",
				// Devices can be viewed in Demo Mode; the middleware rejects
				// every change to them.
				"GET /api/user/devices", "POST /api/user/devices", "GET /api/user/devices/:id",
				"PATCH /api/user/devices/:id", "DELETE /api/user/devices/:id",
				"POST /api/user/devices/:id/credential", "POST /api/user/devices/:id/short-url",
				"DELETE /api/user/devices/:id/kobo-sync", "GET /api/devices", "DELETE /api/devices/:id",
				// The KOReader plugin's download and API are all POSTs, which
				// the middleware refuses in Demo Mode.
				"POST /api/user/devices/:id/koreader-plugin",
				"POST /koreader/plugin/pair", "POST /koreader/plugin/status", "POST /koreader/plugin/download",
				"POST /koreader/plugin/lookup", "POST /koreader/plugin/upload", "POST /koreader/plugin/pull",
				// A KOReader Device's unrecognized books can be viewed in
				// Demo Mode; linking, dismissing, restoring, and deleting
				// their reading history are refused.
				"GET /api/user/devices/:id/koreader-unrecognized", "GET /api/user/devices/:id/koreader-unrecognized/candidates",
				"POST /api/user/devices/:id/koreader-unrecognized/:document/link",
				"POST /api/user/devices/:id/koreader-unrecognized/:document/unlink",
				"POST /api/user/devices/:id/koreader-unrecognized/dismiss-all",
				"POST /api/user/devices/:id/koreader-unrecognized/:document/dismiss",
				"POST /api/user/devices/:id/koreader-unrecognized/:document/restore",
				"POST /api/user/devices/:id/koreader-unrecognized/:document/delete-reading",
				// Delivery Rules can be viewed in Demo Mode; the middleware
				// rejects every change to them.
				"GET /api/user/delivery-rules", "PUT /api/user/delivery-rules", "DELETE /api/user/delivery-rules",
				// What each Device gets is read-only, so both are GETs.
				"GET /api/books/:id/devices", "GET /api/user/devices/:id/delivery-preview",
				// Reading data can be viewed in Demo Mode; the middleware
				// rejects every change to it.
				"GET /api/reading/books/:id", "POST /api/reading/books/:id/start",
				"POST /api/reading/books/:id/pause", "POST /api/reading/books/:id/resume",
				"POST /api/reading/books/:id/finish", "POST /api/reading/books/:id/abandon",
				"POST /api/reading/books/bulk/finish", "POST /api/reading/books/bulk/not-started",
				"POST /api/reading/books/bulk/reference", "POST /api/reading/books/bulk/remove-reference",
				"POST /api/reading/books/:id/reference", "DELETE /api/reading/books/:id/reference",
				"PUT /api/reading/books/:id/rating", "PUT /api/reading/books/:id/page-flow",
				"PATCH /api/reading/read-throughs/:id",
				"DELETE /api/reading/read-throughs/:id",
				"POST /api/reading/read-throughs/:id/finish", "POST /api/reading/read-throughs/:id/abandon",
				"POST /api/reading/read-throughs/:id/book", "GET /api/reading/read-throughs/:id/book-preview",
				"DELETE /api/reading/read-throughs/:id/suggestions/:bookId", "GET /api/reading/history/suggestions/count",
				"GET /api/reading/history", "GET /api/reading/stats", "GET /api/reading/stats/finished",
				"GET /api/reading/stats/heatmap", "GET /api/reading/read-throughs/:id/sessions", "GET /api/reading/books/:id/other-sessions", "GET /api/reading/stats/calendar", "GET /api/reading/stats/day", "DELETE /api/reading/sessions/:id",
				"POST /api/reading/books/:id/to-read", "DELETE /api/reading/books/:id/to-read",
				"PUT /api/reading/to-read/order", "POST /api/lists/:id/copy-to-to-read",
				"GET /api/reading/files/:id/bookmarks", "POST /api/reading/files/:id/bookmarks",
				"PATCH /api/reading/bookmarks/:id", "DELETE /api/reading/bookmarks/:id",
				"GET /api/reading/files/:id/annotations", "POST /api/reading/files/:id/annotations",
				"PATCH /api/reading/annotations/:id", "DELETE /api/reading/annotations/:id",
				"GET /api/reading/books/:id/annotations",
				// A History Import's draft, its records, and the Unlinked
				// Read-through search can be viewed in Demo Mode; uploading,
				// deciding, applying, and discarding are refused.
				"GET /api/reading/imports", "POST /api/reading/imports", "GET /api/reading/imports/draft",
				"DELETE /api/reading/imports/draft", "PATCH /api/reading/imports/draft/rows/:rowId",
				"GET /api/reading/imports/draft/rows/:rowId/sessions",
				"POST /api/reading/imports/draft/rows/bulk", "PATCH /api/reading/imports/draft/shelves",
				"POST /api/reading/imports/draft/apply", "GET /api/reading/imports/unlinked",
				// Server Stats is an admin read.
				"GET /api/server-stats", "GET /api/server-stats/reading",
				// Getting Started reports itself off in Demo Mode, and the
				// middleware refuses every change to it.
				"GET /api/getting-started", "POST /api/getting-started/dismiss", "POST /api/getting-started/restore",
				"DELETE /api/getting-started/auto-open", "POST /api/getting-started/steps/:step/not-for-me",
				"DELETE /api/getting-started/steps/:step/not-for-me", "POST /api/users/:id/show-getting-started",
				// Invite Links stay registered; the middleware refuses all
				// of them in Demo Mode, the two reads included.
				"GET /api/invite-links", "POST /api/invite-links", "POST /api/invite-links/:id/revoke",
				"GET /api/invites/:token", "POST /api/invites/:token/accept",
				// The Shisho app's Device surface stays registered, so
				// signing in hears Demo Mode's refusal.
				"GET /mobile/server", "POST /mobile/sign-in", "DELETE /mobile/device",
				"GET /mobile/changes", "GET /mobile/books/:id/cover", "GET /mobile/files/:id/cover", "POST /mobile/journal",
				"GET /mobile/stats", "GET /mobile/stats/heatmap", "GET /mobile/stats/calendar", "GET /mobile/stats/day",
				"GET /mobile/files/:id/download", "HEAD /mobile/files/:id/download",
				"GET /mobile/files/:id/stream", "HEAD /mobile/files/:id/stream",
				"GET /mobile/files/:id/share", "HEAD /mobile/files/:id/share",
				"GET /mobile/files/:id/tracks/:trackId/download", "HEAD /mobile/files/:id/tracks/:trackId/download",
				"GET /mobile/files/:id/tracks/:trackId/stream", "HEAD /mobile/files/:id/tracks/:trackId/stream",
				"GET /mobile/files/:id/pages/:page",
			} {
				assert.True(t, routes[route], route)
			}

			if demo {
				for _, path := range []string{
					"/opds", "/opds/v1/catalog", "/ereader", "/ereader/key/example/", "/e", "/e/example",
					"/kobo", "/kobo/example/v1/library/sync", "/kobo/example/all/v1/library/sync", "/api/plugins/installed",
					"/api/test/plugins/fixture-info", "/api/share/example", "/api/share/example/files/1/download",
				} {
					rec := httptest.NewRecorder()
					e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
					assert.Equal(t, http.StatusNotFound, rec.Code, path)
					assert.Contains(t, rec.Body.String(), `"code":"not_found"`)
				}
			}

			// Exercise the registered boundary, not just the standalone middleware.
			for _, request := range []struct{ method, path string }{
				{http.MethodPost, "/api/books/42"},
				{http.MethodPut, "/api/books/files/42/chapters"},
				{http.MethodPost, "/api/books/files/42/chapters/from-toc-pages"},
				{http.MethodDelete, "/api/books/42"},
				{http.MethodGet, "/api/books/files/42/download/original"},
				{http.MethodGet, "/api/books/files/42/download/kepub"},
				{http.MethodHead, "/api/books/files/42/download/kepub"},
				{http.MethodGet, "/api/jobs/42/download"},
				{http.MethodPost, "/api/books/42/share-links"},
				{http.MethodPost, "/api/books/42/share-links/1/revoke"},
				{http.MethodDelete, "/api/books/42/share-links/1"},
				{http.MethodPost, "/api/user/devices"},
				{http.MethodPatch, "/api/user/devices/abc"},
				{http.MethodDelete, "/api/user/devices/abc"},
				{http.MethodPost, "/api/user/devices/abc/credential"},
				{http.MethodPost, "/api/user/devices/abc/short-url"},
				{http.MethodDelete, "/api/user/devices/abc/kobo-sync"},
				{http.MethodPost, "/api/user/devices/abc/koreader-plugin"},
				{http.MethodPost, "/api/user/devices/abc/koreader-unrecognized/0ddc/link"},
				{http.MethodPost, "/api/user/devices/abc/koreader-unrecognized/0ddc/unlink"},
				{http.MethodPost, "/api/user/devices/abc/koreader-unrecognized/dismiss-all"},
				{http.MethodPost, "/api/user/devices/abc/koreader-unrecognized/0ddc/dismiss"},
				{http.MethodDelete, "/api/devices/abc"},
				{http.MethodPut, "/api/user/delivery-rules"},
				{http.MethodDelete, "/api/user/delivery-rules"},
				{http.MethodPost, "/api/reading/books/bulk/finish"},
				{http.MethodPost, "/api/reading/books/bulk/not-started"},
				{http.MethodPost, "/api/reading/books/bulk/reference"},
				{http.MethodPost, "/api/reading/books/bulk/remove-reference"},
				{http.MethodPost, "/api/reading/books/42/reference"},
				{http.MethodDelete, "/api/reading/books/42/reference"},
				{http.MethodPost, "/api/reading/files/42/bookmarks"},
				{http.MethodPatch, "/api/reading/bookmarks/42"},
				{http.MethodDelete, "/api/reading/bookmarks/42"},
				{http.MethodPost, "/api/reading/files/42/annotations"},
				{http.MethodPatch, "/api/reading/annotations/42"},
				{http.MethodDelete, "/api/reading/annotations/42"},
				{http.MethodPost, "/api/reading/imports"},
				{http.MethodPatch, "/api/reading/imports/draft/rows/42"},
				{http.MethodPost, "/api/reading/imports/draft/rows/bulk"},
				{http.MethodPatch, "/api/reading/imports/draft/shelves"},
				{http.MethodPost, "/api/reading/imports/draft/apply"},
				{http.MethodDelete, "/api/reading/imports/draft"},
				{http.MethodPost, "/api/getting-started/dismiss"},
				{http.MethodPost, "/api/getting-started/restore"},
				{http.MethodDelete, "/api/getting-started/auto-open"},
				{http.MethodPost, "/api/getting-started/steps/device/not-for-me"},
				{http.MethodDelete, "/api/getting-started/steps/device/not-for-me"},
				{http.MethodPost, "/api/users/42/show-getting-started"},
				{http.MethodPost, "/api/invite-links"},
				{http.MethodPost, "/api/invite-links/42/revoke"},
			} {
				rec := httptest.NewRecorder()
				e.ServeHTTP(rec, httptest.NewRequest(request.method, request.path, nil))
				if demo {
					assert.Equal(t, http.StatusForbidden, rec.Code, request.path)
					assert.Contains(t, rec.Body.String(), `"code":"demo_mode"`)
				} else {
					assert.Equal(t, http.StatusUnauthorized, rec.Code, "normal mode must still reach authentication")
				}
			}

			// The KOReader plugin's routes check its protocol before its
			// sign-in, and pairing needs none, so outside Demo Mode they
			// answer something other than the demo refusal.
			for _, path := range []string{"/koreader/plugin/pair", "/koreader/plugin/status", "/koreader/plugin/download", "/koreader/plugin/lookup", "/koreader/plugin/upload", "/koreader/plugin/pull"} {
				rec := httptest.NewRecorder()
				e.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
				if demo {
					assert.Equal(t, http.StatusForbidden, rec.Code, path)
					assert.Contains(t, rec.Body.String(), `"code":"demo_mode"`, path)
				} else {
					assert.NotContains(t, rec.Body.String(), `"code":"demo_mode"`, path)
					assert.NotEqual(t, http.StatusNotFound, rec.Code, path)
				}
			}

			// The Shisho app recognizes Demo Mode's own code on sign-in, sent
			// before the handler reads the body, and every app and /api
			// response carries the capability header.
			req := httptest.NewRequest(http.MethodPost, "/mobile/sign-in", strings.NewReader(`{"username":"a","password":"b","installation_id":"i","device_name":"iPhone","app_version":"1"}`))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			req.Header.Set(shishoapp.HeaderAppProtocol, "1")
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if demo {
				assert.Equal(t, http.StatusForbidden, rec.Code)
				assert.Contains(t, rec.Body.String(), `"code":"demo_mode"`)
			} else {
				assert.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
			}
			assert.Contains(t, rec.Header(), shishoapp.HeaderCapabilities)
			for _, path := range []string{"/mobile/server", "/api/auth/status", "/api/books", "/mobile/nope"} {
				rec := httptest.NewRecorder()
				e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
				assert.Contains(t, rec.Header(), shishoapp.HeaderCapabilities, path)
			}
			rec = httptest.NewRecorder()
			e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/mobile/nope", nil))
			assert.Equal(t, http.StatusNotFound, rec.Code, "an unknown /mobile path is a JSON 404, not the web app")
		})
	}
}
