package main

import (
	"context"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testApp() appInfo {
	return appInfo{BundleID: "com.shishobooks.shisho.dev", Name: "Shisho Dev", Version: "0.3.0", Build: "261223.0905"}
}

func TestCertHost(t *testing.T) {
	t.Parallel()

	host, err := certHost([]byte(`{"BackendState":"Running","CertDomains":["mac.example.ts.net"]}`))
	require.NoError(t, err)
	assert.Equal(t, "mac.example.ts.net", host)

	_, err = certHost([]byte(`{"BackendState":"Stopped","CertDomains":["mac.example.ts.net"]}`))
	require.ErrorContains(t, err, "Stopped")

	// A tailnet without HTTPS certificates lists none.
	_, err = certHost([]byte(`{"BackendState":"Running","CertDomains":null}`))
	require.ErrorContains(t, err, "HTTPS")
}

func get(t *testing.T, handler http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	return recorder
}

// The phone follows the page to the manifest and the manifest to the build,
// and the build's path names it, so a phone never gets a cached older one.
func TestHandlerLeadsFromThePageToTheBuild(t *testing.T) {
	t.Parallel()

	ipa := filepath.Join(t.TempDir(), "app.ipa")
	require.NoError(t, os.WriteFile(ipa, []byte("the build"), 0o600))
	downloads := 0
	handler, err := newHandler(testApp(), ipa, "https://mac.example.ts.net:8443", func() { downloads++ })
	require.NoError(t, err)

	page := get(t, handler, "/")
	assert.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), "0.3.0 (261223.0905)")
	assert.Contains(t, page.Body.String(),
		`href="itms-services://?action=download-manifest&amp;url=https%3A%2F%2Fmac.example.ts.net%3A8443%2Fmanifest.plist"`)

	manifest := get(t, handler, "/manifest.plist")
	assert.Equal(t, http.StatusOK, manifest.Code)
	assert.Contains(t, manifest.Header().Get("Content-Type"), "xml")
	assert.Contains(t, manifest.Body.String(), "<string>https://mac.example.ts.net:8443/261223.0905.ipa</string>")
	assert.Contains(t, manifest.Body.String(), "<string>com.shishobooks.shisho.dev</string>")
	assert.Zero(t, downloads)

	build := get(t, handler, "/261223.0905.ipa")
	assert.Equal(t, http.StatusOK, build.Code)
	assert.Equal(t, "the build", build.Body.String())
	assert.Equal(t, 1, downloads)

	assert.Equal(t, http.StatusNotFound, get(t, handler, "/other").Code)
}

// The phone asks for the build's size first, which is no download.
func TestHandlerDoesNotCountAHeadRequest(t *testing.T) {
	t.Parallel()

	ipa := filepath.Join(t.TempDir(), "app.ipa")
	require.NoError(t, os.WriteFile(ipa, []byte("the build"), 0o600))
	downloads := 0
	handler, err := newHandler(testApp(), ipa, "https://mac.example.ts.net:8443", func() { downloads++ })
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodHead, "/261223.0905.ipa", nil))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "9", recorder.Header().Get("Content-Length"))
	assert.Zero(t, downloads)
}

func TestManifestEscapesTheAppsName(t *testing.T) {
	t.Parallel()

	app := testApp()
	app.Name = "Books & <More>"
	manifest := renderManifest(app, "https://mac.example.ts.net:8443/1.ipa")
	assert.Contains(t, string(manifest), "Books &amp; &lt;More&gt;")
	decoder := xml.NewDecoder(strings.NewReader(string(manifest)))
	for {
		if _, err := decoder.Token(); err != nil {
			assert.Equal(t, "EOF", err.Error())
			break
		}
	}
}

func TestReadStatusSaysWhyTailscaleFailed(t *testing.T) {
	t.Parallel()

	script := filepath.Join(t.TempDir(), "tailscale")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\necho 'is Tailscale running?' >&2\nexit 1\n"), 0o700))
	_, err := readStatus(t.Context(), script)
	require.ErrorContains(t, err, "is Tailscale running?")
}

func TestReadAppRefusesAnEmptyValue(t *testing.T) {
	t.Parallel()

	if _, err := exec.LookPath("plutil"); err != nil {
		t.Skip("plutil comes with macOS")
	}
	plist := func(build string) string {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "Info.plist"), []byte(`<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>com.shishobooks.shisho.dev</string>
<key>CFBundleDisplayName</key><string>Shisho Dev</string>
<key>CFBundleShortVersionString</key><string>0.3.0</string>
<key>CFBundleVersion</key><string>`+build+`</string>
</dict></plist>`), 0o600))
		return dir
	}

	app, err := readApp(t.Context(), plist("261223.0905"))
	require.NoError(t, err)
	assert.Equal(t, testApp(), app)

	_, err = readApp(t.Context(), plist(""))
	require.ErrorContains(t, err, "empty CFBundleVersion")
}

func TestRunRefusesAPortThatIsNotOne(t *testing.T) {
	t.Parallel()

	for _, port := range []string{"0", "70000"} {
		require.ErrorContains(t, run(t.Context(), []string{"-port", port, "Shisho.app"}), "isn't a port")
	}
}

// Another page already shared on the port answers too, and isn't this run's.
func TestAnswersOnlyForThisRun(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(runHeader, "127.0.0.1:1")
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)
	require.NoError(t, answers(t.Context(), server.Client(), server.URL, "127.0.0.1:1"))
	require.ErrorContains(t, answers(t.Context(), server.Client(), server.URL, "127.0.0.1:2"), "something else")

	status = http.StatusNotFound
	require.ErrorContains(t, answers(t.Context(), server.Client(), server.URL, "127.0.0.1:1"), "404")
}

// The Mac app's tailscale is a script around the real tool, and both stop
// with the run, even one that ignores the interrupt, or the address would
// stay shared.
func TestServeStopsWhatTheTailscaleScriptStarted(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	script := filepath.Join(dir, "tailscale")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\n/bin/sh -c 'trap \"\" INT; echo $$ > "+pidFile+"; exec sleep 60'\nexit $?\n"), 0o700))

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, script, http.NotFoundHandler(), "http://127.0.0.1:1", 8443, func() {})
	}()
	var pid int
	require.Eventually(t, func() bool {
		text, err := os.ReadFile(pidFile)
		if err != nil {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(text)))
		return err == nil
	}, 10*time.Second, 10*time.Millisecond)

	cancel()
	require.NoError(t, <-done)
	assert.Eventually(t, func() bool { return syscall.Kill(pid, 0) != nil }, 5*time.Second, 10*time.Millisecond)
}
