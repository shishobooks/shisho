package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/shishoapp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequestLoggingSkipsSuccessfulFrontendAndLogViewerResponses(t *testing.T) {
	// This test changes the process-wide logger output.
	var output bytes.Buffer
	previous := logger.Output()
	logger.SetOutput(&output)
	t.Cleanup(func() { logger.SetOutput(previous) })
	e := echo.New()
	e.Use(requestLoggerMiddleware)
	e.GET("/*", func(c echo.Context) error {
		if c.Request().URL.Path == "/broken" {
			return echo.ErrInternalServerError
		}
		return c.String(http.StatusOK, "frontend")
	})
	e.GET("/api/books", func(c echo.Context) error { return c.NoContent(http.StatusOK) })
	e.GET("/api/logs", func(c echo.Context) error {
		if c.QueryParam("limit") == "bad" {
			return echo.ErrBadRequest
		}
		return c.NoContent(http.StatusOK)
	})
	for _, path := range []string{"/assets/app.js", "/library/42", "/api/books", "/broken", "/api/logs", "/api/logs?limit=bad"} {
		output.Reset()
		e.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
		if path == "/api/books" || path == "/broken" || path == "/api/logs?limit=bad" {
			assert.Contains(t, output.String(), "request handled", path)
			assert.Contains(t, output.String(), strings.Split(path, "?")[0])
		} else {
			assert.Empty(t, output.String(), path)
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	t.Parallel()
	e := echo.New()
	e.Use(securityHeadersMiddleware)
	e.GET("/", func(c echo.Context) error {
		c.Response().Header().Set("Server", "secret")
		return c.NoContent(http.StatusOK)
	})
	for _, path := range []string{"/", "/missing"} {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		assert.Equal(t, "SAMEORIGIN", rec.Header().Get("X-Frame-Options"))
		assert.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
		assert.Equal(t, "strict-origin-when-cross-origin", rec.Header().Get("Referrer-Policy"))
		assert.Empty(t, rec.Header().Get("Server"))
		assert.Empty(t, rec.Header().Get("X-XSS-Protection"))
	}
}

func TestCompressionHonorsAcceptEncoding(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ accept, encoding string }{
		{"gzip", "gzip"}, {"br, gzip;q=0.5", "gzip"},
		{"gzip;q=0, identity;q=1", ""}, {"gzip;q=0.000", ""},
		{"gzip;q=invalid", ""}, {"gzip;q=NaN", ""}, {"gzip;q=2", ""},
		{"notgzip", ""}, {"", ""},
	} {
		t.Run(tc.accept, func(t *testing.T) {
			t.Parallel()
			e := echo.New()
			e.Use(compressionMiddleware())
			e.GET("/", func(c echo.Context) error { return c.String(http.StatusOK, strings.Repeat("a", 2048)) })
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Accept-Encoding", tc.accept)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			assert.Equal(t, tc.encoding, rec.Header().Get("Content-Encoding"))
			assert.Contains(t, rec.Header().Values("Vary"), "Accept-Encoding")
		})
	}
}

func TestCompression(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		path     string
		size     int
		encoding string
	}{
		{"/api/books", 2048, "gzip"}, {"/api/books", 20, ""},
		{"/assets/app-123.js", 2048, "gzip"}, {"/assets/cover-123.webp", 2048, ""},
		{"/api/events", 2048, ""}, {"/api/books/:id/cover", 2048, ""},
		{"/api/plugins/installed/:scope/:id/image", 2048, ""},
		{"/api/books/files/:id/page/:pageNum", 2048, ""},
		{"/api/books/files/:id/download/original", 2048, ""},
		{"/api/books/files/:id/stream", 2048, ""}, {"/api/jobs/:id/download", 2048, ""},
		{"/opds/download/:file", 2048, ""}, {"/opds/v1/books/:id/cover", 2048, ""},
		{"/ereader/key/:credential/file/:fileId", 2048, ""},
		{"/kobo/:credential/v1/books/:bookId/file/epub", 2048, ""},
		{"/kobo/:credential/v1/books/:imageId/thumbnail/:w/:h/*", 2048, ""},
	} {
		t.Run(tc.path+tc.encoding, func(t *testing.T) {
			t.Parallel()
			e := echo.New()
			e.Use(compressionMiddleware())
			e.GET(tc.path, func(c echo.Context) error { return c.String(http.StatusOK, strings.Repeat("a", tc.size)) })
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Header.Set("Accept-Encoding", "gzip")
			e.ServeHTTP(rec, req)
			assert.Equal(t, tc.encoding, rec.Header().Get("Content-Encoding"))
			assert.Equal(t, http.StatusOK, rec.Code)
		})
	}
}

func TestForwardedHeadersTrustDirectPeer(t *testing.T) {
	t.Parallel()
	headers := []string{"X-Forwarded-Proto", "X-Forwarded-Host", "X-Forwarded-Port", "X-Forwarded-Prefix", "X-Forwarded-For"}
	for _, tc := range []struct {
		peer    string
		trusted bool
	}{
		{"8.8.8.8:1234", false}, {"[2001:4860:4860::8888]:1234", false},
		{"100.64.0.1:1234", false}, {"invalid", false},
		{"127.0.0.1:1234", true}, {"10.1.2.3:1234", true}, {"172.16.0.1:1234", true},
		{"192.168.1.2:1234", true}, {"169.254.1.2:1234", true}, {"[::1]:1234", true},
		{"[fe80::1%eth0]:1234", true}, {"[fd00::1]:1234", true}, {"[::ffff:192.168.1.2]:1234", true},
	} {
		t.Run(tc.peer, func(t *testing.T) {
			t.Parallel()
			e := echo.New()
			e.Pre(forwardedHeadersMiddleware)
			e.GET("/", func(c echo.Context) error {
				for _, name := range headers {
					expected := ""
					if tc.trusted {
						expected = "value"
					}
					assert.Equal(t, expected, c.Request().Header.Get(name), name)
				}
				return c.NoContent(http.StatusOK)
			})
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.peer
			for _, name := range headers {
				req.Header.Set(name, "value")
			}
			e.ServeHTTP(httptest.NewRecorder(), req)
		})
	}
}

// The access log names the version the web app sends in X-Version as the
// client's, since it is the bundle's version rather than the server's, and
// the Shisho app's version, marked as the app's.
func TestRequestLoggingClientVersion(t *testing.T) {
	// This test changes the process-wide logger output.
	var output bytes.Buffer
	previous := logger.Output()
	logger.SetOutput(&output)
	t.Cleanup(func() { logger.SetOutput(previous) })
	e := echo.New()
	e.Use(requestLoggerMiddleware)
	e.GET("/api/books", func(c echo.Context) error { return c.NoContent(http.StatusOK) })

	for name, tc := range map[string]struct {
		set  func(*http.Request)
		want string
	}{
		"web app":    {func(r *http.Request) { r.Header.Set("X-Version", "0.0.9") }, "0.0.9"},
		"nothing":    {func(*http.Request) {}, "unknown"},
		"Shisho app": {func(r *http.Request) { r.Header.Set(shishoapp.HeaderAppVersion, "1.2.0 (7)") }, "app/1.2.0 (7)"},
		// The system player streams with cookies, not headers.
		"Shisho app stream": {func(r *http.Request) {
			r.AddCookie(&http.Cookie{Name: shishoapp.CookieAppVersion, Value: "1.2.0 (7)"})
		}, "app/1.2.0 (7)"},
	} {
		output.Reset()
		req := httptest.NewRequest(http.MethodGet, "/api/books", nil)
		tc.set(req)
		e.ServeHTTP(httptest.NewRecorder(), req)

		var line map[string]any
		require.NoError(t, json.Unmarshal(output.Bytes(), &line), output.String())
		assert.Equal(t, tc.want, line["client_version"], name)
		assert.NotContains(t, line, "version")
	}
}

func TestBuildHeaderMiddlewareNamesTheEmbeddedBuild(t *testing.T) {
	t.Parallel()
	e := echo.New()
	e.Use(buildHeaderMiddleware("a1b2c3d4e5f6"))
	e.GET("/api/books", func(c echo.Context) error { return c.NoContent(http.StatusOK) })
	e.GET("/api/broken", func(_ echo.Context) error { return echo.ErrInternalServerError })
	for _, path := range []string{"/api/books", "/api/broken", "/missing"} {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		assert.Equal(t, "a1b2c3d4e5f6", rec.Header().Get(buildHeader), path)
	}
}

func TestBuildHeaderMiddlewareSendsNothingWithoutABuild(t *testing.T) {
	t.Parallel()
	e := echo.New()
	e.Use(buildHeaderMiddleware(""))
	e.GET("/api/books", func(c echo.Context) error { return c.NoContent(http.StatusOK) })
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/books", nil))
	_, sent := rec.Header()[buildHeader]
	assert.False(t, sent)
}

// An Invite Link or Share Link token works like a password, and the log
// viewer needs only Config Read, so neither the path nor the referer of a
// request logs one.
func TestRequestLoggingRedactsLinkTokens(t *testing.T) {
	// This test changes the process-wide logger output.
	var output bytes.Buffer
	previous := logger.Output()
	logger.SetOutput(&output)
	t.Cleanup(func() { logger.SetOutput(previous) })
	e := echo.New()
	e.Use(requestLoggerMiddleware)
	ok := func(c echo.Context) error { return c.NoContent(http.StatusNotFound) }
	e.GET("/api/invites/:token", ok)
	e.POST("/api/invites/:token/accept", ok)
	e.GET("/api/share/:token/files/:fileId/download", ok)
	e.GET("/api/auth/me", ok)

	const secret = "s3cr3tT0k3nValue"
	for _, request := range []struct{ method, path, referer string }{
		{http.MethodGet, "/api/invites/" + secret, ""},
		{http.MethodPost, "/api/invites/" + secret + "/accept", ""},
		{http.MethodGet, "/api/share/" + secret + "/files/4/download", ""},
		{http.MethodGet, "/api/auth/me", "http://shisho.local/invite/" + secret},
		{http.MethodGet, "/api/auth/me", "http://shisho.local/share/" + secret + "?x=1"},
	} {
		output.Reset()
		req := httptest.NewRequest(request.method, request.path, nil)
		if request.referer != "" {
			req.Header.Set("Referer", request.referer)
		}
		e.ServeHTTP(httptest.NewRecorder(), req)
		assert.Contains(t, output.String(), "request handled", request.path)
		assert.NotContains(t, output.String(), secret, "%s %s", request.path, request.referer)
	}
}

// The access log names the error code a request failed with, so the app's
// harness can tell a field the server doesn't take from a value it refuses,
// which share a status.
func TestRequestLoggingNamesTheErrorCode(t *testing.T) {
	// This test changes the process-wide logger output.
	var output bytes.Buffer
	previous := logger.Output()
	logger.SetOutput(&output)
	t.Cleanup(func() { logger.SetOutput(previous) })
	e := echo.New()
	e.HTTPErrorHandler = errcodes.NewHandler().Handle
	e.Use(requestLoggerMiddleware)
	e.GET("/unknown", func(echo.Context) error { return errcodes.UnknownParameter("nope") })
	e.GET("/invalid", func(echo.Context) error { return errcodes.ValidationError("bad") })
	e.GET("/fine", func(c echo.Context) error { return c.NoContent(http.StatusOK) })

	for path, want := range map[string]any{"/unknown": "unknown_parameter", "/invalid": "validation_error", "/fine": nil} {
		output.Reset()
		e.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
		var line map[string]any
		require.NoError(t, json.Unmarshal(output.Bytes(), &line), output.String())
		assert.Equal(t, want, line["error_code"], path)
	}
}
