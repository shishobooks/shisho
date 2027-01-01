package plugins

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeEnricherRuntime is a minimal enricherRuntime for testing the search
// aggregation loop without a real Goja VM.
type fakeEnricherRuntime struct {
	scope    string
	id       string
	manifest *Manifest
}

func (f *fakeEnricherRuntime) Scope() string       { return f.scope }
func (f *fakeEnricherRuntime) PluginID() string    { return f.id }
func (f *fakeEnricherRuntime) Manifest() *Manifest { return f.manifest }

func newFakeEnricher(id string, fileTypes []string) *fakeEnricherRuntime {
	return &fakeEnricherRuntime{
		scope: "shisho",
		id:    id,
		manifest: &Manifest{
			Name: id,
			Capabilities: Capabilities{
				MetadataEnricher: &MetadataEnricherCap{FileTypes: fileTypes},
			},
		},
	}
}

func TestAggregateEnricherSearches_StopsOnContextCancel(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	runtimes := []*fakeEnricherRuntime{
		newFakeEnricher("first", []string{"epub"}),
		newFakeEnricher("second", []string{"epub"}),
		newFakeEnricher("third", []string{"epub"}),
	}

	var invoked []string
	runSearch := func(_ context.Context, rt *fakeEnricherRuntime) (*SearchResponse, error) {
		invoked = append(invoked, rt.PluginID())
		// The client disconnects after the first plugin runs. The aggregator
		// must notice the cancellation and stop before invoking the rest.
		if rt.PluginID() == "first" {
			cancel()
		}
		return &SearchResponse{Results: []mediafile.ParsedMetadata{{Title: rt.PluginID()}}}, nil
	}
	disabled := func(_ context.Context, _ *fakeEnricherRuntime) []string { return nil }

	response := aggregateEnricherSearches(ctx, runtimes, "epub", runSearch, disabled, testLogger())

	assert.Equal(t, []string{"first"}, invoked, "should stop invoking plugins once the context is cancelled")
	require.Len(t, response.Results, 1)
	assert.Equal(t, "first", response.Results[0].Title)
	assert.Empty(t, response.Errors, "client cancellation must not be reported as a plugin error")
}

func TestAggregateEnricherSearches_CancellationNotReportedAsError(t *testing.T) {
	t.Parallel()

	runtimes := []*fakeEnricherRuntime{
		newFakeEnricher("cancelled", []string{"epub"}),
	}
	runSearch := func(_ context.Context, _ *fakeEnricherRuntime) (*SearchResponse, error) {
		// A per-plugin search that fails specifically due to client
		// cancellation must not be surfaced as a plugin failure.
		return nil, context.Canceled
	}
	disabled := func(_ context.Context, _ *fakeEnricherRuntime) []string { return nil }

	response := aggregateEnricherSearches(context.Background(), runtimes, "epub", runSearch, disabled, testLogger())

	assert.Empty(t, response.Results)
	assert.Empty(t, response.SearchedPlugins)
	assert.Empty(t, response.Errors, "context.Canceled must not be added to plugin errors")
}

func TestAggregateEnricherSearches_TimeoutStillReported(t *testing.T) {
	t.Parallel()

	runtimes := []*fakeEnricherRuntime{
		newFakeEnricher("timed-out", []string{"epub"}),
	}
	runSearch := func(_ context.Context, _ *fakeEnricherRuntime) (*SearchResponse, error) {
		// A genuine per-plugin timeout (deadline exceeded) is a real failure
		// and must still be reported to the user.
		return nil, context.DeadlineExceeded
	}
	disabled := func(_ context.Context, _ *fakeEnricherRuntime) []string { return nil }

	response := aggregateEnricherSearches(context.Background(), runtimes, "epub", runSearch, disabled, testLogger())

	assert.Empty(t, response.Results)
	assert.Empty(t, response.SearchedPlugins)
	require.Len(t, response.Errors, 1, "per-plugin timeout must still be reported")
	assert.Equal(t, "timed-out", response.Errors[0].PluginID)
}

func TestAggregateEnricherSearches_SkipsUnsupportedFileType(t *testing.T) {
	t.Parallel()

	runtimes := []*fakeEnricherRuntime{
		newFakeEnricher("epub-only", []string{"epub"}),
		newFakeEnricher("cbz-only", []string{"cbz"}),
	}
	var invoked []string
	runSearch := func(_ context.Context, rt *fakeEnricherRuntime) (*SearchResponse, error) {
		invoked = append(invoked, rt.PluginID())
		return &SearchResponse{Results: []mediafile.ParsedMetadata{{Title: rt.PluginID()}}}, nil
	}
	disabled := func(_ context.Context, _ *fakeEnricherRuntime) []string { return nil }

	response := aggregateEnricherSearches(context.Background(), runtimes, "epub", runSearch, disabled, testLogger())

	assert.Equal(t, []string{"epub-only"}, invoked)
	require.Len(t, response.Results, 1)
	assert.Equal(t, "epub-only", response.Results[0].Title)
	require.Len(t, response.SearchedPlugins, 1)
	assert.Equal(t, "epub-only", response.SearchedPlugins[0].PluginID)
	require.Len(t, response.SkippedPlugins, 1)
	assert.Equal(t, "cbz-only", response.SkippedPlugins[0].PluginID)
}

// Identify searches an enricher that declares no fileTypes for any File
// Type.
func TestAggregateEnricherSearches_RunsEnricherWithoutFileTypes(t *testing.T) {
	t.Parallel()

	runtimes := []*fakeEnricherRuntime{newFakeEnricher("any-type", nil)}
	var invoked []string
	runSearch := func(_ context.Context, rt *fakeEnricherRuntime) (*SearchResponse, error) {
		invoked = append(invoked, rt.PluginID())
		return &SearchResponse{}, nil
	}
	disabled := func(_ context.Context, _ *fakeEnricherRuntime) []string { return nil }

	response := aggregateEnricherSearches(context.Background(), runtimes, "cbz", runSearch, disabled, testLogger())

	assert.Equal(t, []string{"any-type"}, invoked)
	assert.Empty(t, response.SkippedPlugins)
	require.Len(t, response.SearchedPlugins, 1)
	assert.Equal(t, "any-type", response.SearchedPlugins[0].PluginID)
}

// Each result names the plugin that produced it, so the review form can
// label the source without loading the installed plugin list.
func TestAggregateEnricherSearches_ResultsCarryPluginName(t *testing.T) {
	t.Parallel()

	rt := newFakeEnricher("goodreads", []string{"epub"})
	rt.manifest.Name = "Goodreads Metadata"
	runSearch := func(_ context.Context, rt *fakeEnricherRuntime) (*SearchResponse, error) {
		return &SearchResponse{Results: []mediafile.ParsedMetadata{{Title: "One", PluginScope: rt.Scope(), PluginID: rt.PluginID()}}}, nil
	}
	disabled := func(_ context.Context, _ *fakeEnricherRuntime) []string { return nil }

	response := aggregateEnricherSearches(context.Background(), []*fakeEnricherRuntime{rt}, "epub", runSearch, disabled, testLogger())

	require.Len(t, response.Results, 1)
	assert.Equal(t, "Goodreads Metadata", response.Results[0].PluginName)
}

// Results from every enricher are merged into one list ranked by confidence,
// so a strong match from a later plugin (or one a provider's own search
// ranked low) is shown first. Equal scores keep provider order, and results
// without a score go last.
func TestAggregateEnricherSearches_SortsByConfidence(t *testing.T) {
	t.Parallel()

	conf := func(c float64) *float64 { return &c }
	responses := map[string][]mediafile.ParsedMetadata{
		"first": {
			{Title: "first-none"},
			{Title: "first-low", Confidence: conf(0.3)},
			{Title: "first-mid", Confidence: conf(0.7)},
		},
		"second": {
			{Title: "second-high", Confidence: conf(1.0)},
			{Title: "second-mid", Confidence: conf(0.7)},
			{Title: "second-none"},
		},
	}
	runtimes := []*fakeEnricherRuntime{
		newFakeEnricher("first", []string{"epub"}),
		newFakeEnricher("second", []string{"epub"}),
	}
	runSearch := func(_ context.Context, rt *fakeEnricherRuntime) (*SearchResponse, error) {
		return &SearchResponse{Results: responses[rt.PluginID()]}, nil
	}
	disabled := func(_ context.Context, _ *fakeEnricherRuntime) []string { return nil }

	response := aggregateEnricherSearches(context.Background(), runtimes, "epub", runSearch, disabled, testLogger())

	titles := make([]string, len(response.Results))
	for i, r := range response.Results {
		titles[i] = r.Title
	}
	assert.Equal(t, []string{
		"second-high",
		"first-mid",
		"second-mid",
		"first-low",
		"first-none",
		"second-none",
	}, titles)
}

func testLogger() logger.Logger {
	return logger.New()
}

// testServerHost returns the host:port from an httptest server URL,
// suitable for use in the allowedDomains list.
func testServerHost(srv *httptest.Server) string {
	u, _ := url.Parse(srv.URL)
	return u.Host
}

func TestDownloadCoverFromURL_Success(t *testing.T) {
	t.Parallel()

	fakeJPEG := []byte{0xFF, 0xD8, 0xFF, 0xE0}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(fakeJPEG)
	}))
	defer srv.Close()

	md := &mediafile.ParsedMetadata{CoverURL: srv.URL + "/cover.jpg"}
	ok := DownloadCoverFromURL(context.Background(), md, []string{testServerHost(srv)}, testLogger())

	assert.True(t, ok)
	assert.Equal(t, fakeJPEG, md.CoverData)
	assert.Equal(t, "image/jpeg", md.CoverMimeType)
}

func TestDownloadCoverFromURL_StripsContentTypeParameters(t *testing.T) {
	t.Parallel()

	fakeJPEG := []byte{0xFF, 0xD8, 0xFF, 0xE0}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg; charset=utf-8")
		w.Write(fakeJPEG)
	}))
	defer srv.Close()

	md := &mediafile.ParsedMetadata{CoverURL: srv.URL + "/cover.jpg"}
	ok := DownloadCoverFromURL(context.Background(), md, []string{testServerHost(srv)}, testLogger())

	assert.True(t, ok)
	assert.Equal(t, "image/jpeg", md.CoverMimeType, "parameters must be stripped so the JPEG is not re-encoded as PNG")
}

func TestDownloadCoverFromURL_CoverDataTakesPrecedence(t *testing.T) {
	t.Parallel()

	existing := []byte{0xFF, 0xD8, 0xFF, 0xE0}
	md := &mediafile.ParsedMetadata{
		CoverData:     existing,
		CoverMimeType: "image/jpeg",
		CoverURL:      "https://should-not-be-called.example.com/cover.jpg",
	}

	ok := DownloadCoverFromURL(context.Background(), md, []string{"example.com"}, testLogger())

	assert.False(t, ok, "should skip when CoverData already set")
	assert.Equal(t, existing, md.CoverData, "CoverData should be unchanged")
}

func TestDownloadCoverFromURL_NonImageRejected(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<html>Not an image</html>"))
	}))
	defer srv.Close()

	md := &mediafile.ParsedMetadata{CoverURL: srv.URL + "/not-image"}
	ok := DownloadCoverFromURL(context.Background(), md, []string{testServerHost(srv)}, testLogger())

	assert.False(t, ok, "should reject non-image content type")
	assert.Nil(t, md.CoverData, "CoverData should remain nil")
}

func TestDownloadCoverFromURL_EmptyURL(t *testing.T) {
	t.Parallel()

	md := &mediafile.ParsedMetadata{}
	ok := DownloadCoverFromURL(context.Background(), md, nil, testLogger())

	assert.False(t, ok, "should return false for empty URL")
}

func TestDownloadCoverFromURL_ServerError(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	md := &mediafile.ParsedMetadata{CoverURL: srv.URL + "/error"}
	ok := DownloadCoverFromURL(context.Background(), md, []string{testServerHost(srv)}, testLogger())

	assert.False(t, ok, "should return false on server error")
	assert.Nil(t, md.CoverData, "CoverData should remain nil")
}

func TestDownloadCoverFromURL_DomainNotAllowed(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0})
	}))
	defer srv.Close()

	md := &mediafile.ParsedMetadata{CoverURL: srv.URL + "/cover.jpg"}
	ok := DownloadCoverFromURL(context.Background(), md, []string{"example.com"}, testLogger())

	assert.False(t, ok, "should reject URL with domain not in allowed list")
	assert.Nil(t, md.CoverData, "CoverData should remain nil")
}

func TestDownloadCoverFromURL_NoHTTPAccess(t *testing.T) {
	t.Parallel()

	md := &mediafile.ParsedMetadata{CoverURL: "https://example.com/cover.jpg"}
	ok := DownloadCoverFromURL(context.Background(), md, nil, testLogger())

	assert.False(t, ok, "should reject when no domains are allowed")
	assert.Nil(t, md.CoverData, "CoverData should remain nil")
}

func TestDownloadCoverFromURL_RedirectToDisallowedDomain(t *testing.T) {
	t.Parallel()

	// Target server (will be on a different port, not in allowed list)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0})
	}))
	defer target.Close()

	// Redirect server that redirects to target
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/cover.jpg", http.StatusFound)
	}))
	defer redirector.Close()

	md := &mediafile.ParsedMetadata{CoverURL: redirector.URL + "/cover.jpg"}
	// Only allow the redirector's host:port, not the target's
	ok := DownloadCoverFromURL(context.Background(), md, []string{testServerHost(redirector)}, testLogger())

	assert.False(t, ok, "should reject redirect to disallowed domain")
	assert.Nil(t, md.CoverData, "CoverData should remain nil")
}

func TestDownloadCoverFromURL_UnsupportedScheme(t *testing.T) {
	t.Parallel()

	md := &mediafile.ParsedMetadata{CoverURL: "ftp://example.com/cover.jpg"}
	ok := DownloadCoverFromURL(context.Background(), md, []string{"example.com"}, testLogger())

	assert.False(t, ok, "should reject non-http/https scheme")
	assert.Nil(t, md.CoverData, "CoverData should remain nil")
}

// A cover URL the plugin isn't allowed to download from is left out of its
// results, so a review never offers a cover applying it can't fetch.
func TestAggregateEnricherSearches_DropsCoverURLsThePluginCantDownload(t *testing.T) {
	t.Parallel()

	rt := newFakeEnricher("covers", []string{"epub"})
	rt.manifest.Capabilities.HTTPAccess = &HTTPAccessCap{Domains: []string{"covers.example.com"}}
	noAccess := newFakeEnricher("no-access", []string{"epub"})
	runSearch := func(_ context.Context, r *fakeEnricherRuntime) (*SearchResponse, error) {
		return &SearchResponse{Results: []mediafile.ParsedMetadata{
			{Title: r.PluginID() + " allowed", CoverURL: "https://covers.example.com/a.jpg"},
			{Title: r.PluginID() + " other host", CoverURL: "https://elsewhere.example.com/a.jpg"},
			{Title: r.PluginID() + " other port", CoverURL: "https://covers.example.com:8443/a.jpg"},
			{Title: r.PluginID() + " not http", CoverURL: "ftp://covers.example.com/a.jpg"},
		}}, nil
	}
	disabled := func(_ context.Context, _ *fakeEnricherRuntime) []string { return nil }

	response := aggregateEnricherSearches(context.Background(), []*fakeEnricherRuntime{rt, noAccess}, "epub", runSearch, disabled, testLogger())

	covers := map[string]string{}
	for _, r := range response.Results {
		covers[r.Title] = r.CoverURL
	}
	assert.Equal(t, map[string]string{
		"covers allowed":       "https://covers.example.com/a.jpg",
		"covers other host":    "",
		"covers other port":    "",
		"covers not http":      "",
		"no-access allowed":    "",
		"no-access other host": "",
		"no-access other port": "",
		"no-access not http":   "",
	}, covers)
}

// Why a cover URL is refused never repeats a token the URL carries, since
// it's logged.
func TestCheckCoverURL_KeepsTokensOutOfItsReason(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{
		"https://user:secret@elsewhere.example.com/a.jpg?token=secret",
		"https://covers.example.com/a.jpg?token=secret\x00",
	} {
		err := checkCoverURL(raw, []string{"covers.example.com"})
		require.Error(t, err, raw)
		assert.NotContains(t, err.Error(), "secret", raw)
	}
}

func TestCoverRequestError_KeepsARedirectsTokenOut(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Go can't parse this Location, and quotes it whole in the error.
		w.Header().Set("Location", "/bad%zz?token=secret")
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()

	client := newPluginHTTPClient([]string{testServerHost(srv)}, 5*time.Second)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/cover.jpg", nil)
	require.NoError(t, err)
	resp, err := client.Do(req)
	if resp != nil {
		resp.Body.Close()
	}
	require.Error(t, err)
	require.Contains(t, redactURLError(err).Error(), "secret", "the client's error quotes the Location header")

	assert.NotContains(t, coverRequestError(err), "secret")
	assert.NotEmpty(t, coverRequestError(err))
}
