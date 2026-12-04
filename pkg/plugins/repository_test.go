package plugins

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/shishobooks/shisho/pkg/version"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFetchRepository_Success(t *testing.T) {
	manifest := RepositoryManifest{
		RepositoryVersion: 1,
		Scope:             "shisho",
		Name:              "Official Shisho Plugins",
		Plugins: []AvailablePlugin{
			{
				ID:          "goodreads-metadata",
				Name:        "Goodreads Metadata",
				Description: "Fetches book metadata from Goodreads",
				Homepage:    "https://example.com",
				Versions: []PluginVersion{
					{
						Version:          "1.2.0",
						MinShishoVersion: "1.1.0",
						ManifestVersion:  1,
						ReleaseDate:      "2025-01-15",
						Changelog:        "Added series detection",
						DownloadURL:      "/releases/goodreads-1.2.0/goodreads-metadata.zip",
						SHA256:           "abc123",
					},
				},
			},
		},
	}

	server := serveIndexWithDownloads(t, manifest)

	trustRepositoryServers(t, nil, server.Certificate())

	result, err := FetchRepository(server.URL + "/plugins.json")
	require.NoError(t, err)
	assert.Equal(t, 1, result.RepositoryVersion)
	assert.Equal(t, "shisho", result.Scope)
	assert.Equal(t, "Official Shisho Plugins", result.Name)
	require.Len(t, result.Plugins, 1)
	assert.Equal(t, "goodreads-metadata", result.Plugins[0].ID)
	assert.Equal(t, "Goodreads Metadata", result.Plugins[0].Name)
	require.Len(t, result.Plugins[0].Versions, 1)
	assert.Equal(t, "1.2.0", result.Plugins[0].Versions[0].Version)
	assert.Equal(t, "abc123", result.Plugins[0].Versions[0].SHA256)
}

func TestFetchRepository_InvalidURL(t *testing.T) {
	t.Parallel()
	_, err := FetchRepository("http://example.com/plugins.json")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid repository URL")
}

func TestFetchRepository_ParseError(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte("not valid json{{{"))
	}))
	defer server.Close()

	trustRepositoryServers(t, nil, server.Certificate())

	_, err := FetchRepository(server.URL + "/plugins.json")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to parse repository manifest JSON")
}

// A forge that requires signing in answers with its login page. The error
// says the index came back as a web page, which points at the cause, rather
// than reporting a JSON syntax error.
// Sets the repository transport.
func TestFetchRepository_WebPageInsteadOfJSON(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/login" {
			http.Redirect(w, r, "/user/login", http.StatusSeeOther)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("\n<!DOCTYPE html><html><body>Sign in</body></html>"))
	}))
	defer server.Close()
	trustRepositoryServers(t, nil, server.Certificate())

	_, err := FetchRepository(server.URL + "/robin/plugins/raw/branch/master/repository.json")
	require.Error(t, err)
	assert.Equal(t, "the repository index came back as a web page, not JSON; check that the URL is the raw file and that it loads without signing in", err.Error())
}

func TestFetchRepository_UnsupportedVersion(t *testing.T) {
	manifest := RepositoryManifest{
		RepositoryVersion: 99,
		Scope:             "shisho",
		Name:              "Future Plugins",
	}

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(manifest)
	}))
	defer server.Close()

	trustRepositoryServers(t, nil, server.Certificate())

	_, err := FetchRepository(server.URL + "/plugins.json")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported repositoryVersion 99")
}

func TestFetchRepository_HTTPError(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	trustRepositoryServers(t, nil, server.Certificate())

	_, err := FetchRepository(server.URL + "/plugins.json")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "HTTP 404")
}

func TestFilterCompatibleVersions(t *testing.T) {
	t.Parallel()
	versions := []PluginVersion{
		{Version: "1.0.0", ManifestVersion: 1},
		{Version: "2.0.0", ManifestVersion: 2},
		{Version: "1.1.0", ManifestVersion: 1},
		{Version: "3.0.0", ManifestVersion: 3},
	}

	compatible := FilterCompatibleVersions(versions)
	require.Len(t, compatible, 2)
	assert.Equal(t, "1.0.0", compatible[0].Version)
	assert.Equal(t, "1.1.0", compatible[1].Version)
}

func TestFilterCompatibleVersions_NoMatch(t *testing.T) {
	t.Parallel()
	versions := []PluginVersion{
		{Version: "2.0.0", ManifestVersion: 2},
		{Version: "3.0.0", ManifestVersion: 3},
	}

	compatible := FilterCompatibleVersions(versions)
	assert.Empty(t, compatible)
}

func TestFilterCompatibleVersions_Empty(t *testing.T) {
	t.Parallel()
	compatible := FilterCompatibleVersions(nil)
	assert.Empty(t, compatible)
}

func TestFilterVersionCompatibleVersions(t *testing.T) {
	origVersion := version.Version
	version.Version = "1.0.0"
	defer func() { version.Version = origVersion }()

	versions := []PluginVersion{
		{Version: "1.0.0", MinShishoVersion: "0.1.0", ManifestVersion: 1},
		{Version: "2.0.0", MinShishoVersion: "99.0.0", ManifestVersion: 1},
		{Version: "1.1.0", MinShishoVersion: "", ManifestVersion: 1},
	}

	compatible := FilterVersionCompatibleVersions(versions)
	require.Len(t, compatible, 2)
	assert.Equal(t, "1.0.0", compatible[0].Version)
	assert.Equal(t, "1.1.0", compatible[1].Version)
}

func TestFilterVersionCompatibleVersions_AllIncompatible(t *testing.T) {
	origVersion := version.Version
	version.Version = "1.0.0"
	defer func() { version.Version = origVersion }()

	versions := []PluginVersion{
		{Version: "1.0.0", MinShishoVersion: "99.0.0", ManifestVersion: 1},
		{Version: "2.0.0", MinShishoVersion: "100.0.0", ManifestVersion: 1},
	}

	compatible := FilterVersionCompatibleVersions(versions)
	assert.Empty(t, compatible)
}

func TestFilterVersionCompatibleVersions_Empty(t *testing.T) {
	t.Parallel()

	compatible := FilterVersionCompatibleVersions(nil)
	assert.Empty(t, compatible)
}

func TestAnnotateVersionCompatibility(t *testing.T) {
	origVersion := version.Version
	version.Version = "1.0.0"
	defer func() { version.Version = origVersion }()

	versions := []PluginVersion{
		{Version: "1.0.0", MinShishoVersion: "0.5.0", ManifestVersion: 1},
		{Version: "2.0.0", MinShishoVersion: "99.0.0", ManifestVersion: 1},
		{Version: "1.1.0", MinShishoVersion: "", ManifestVersion: 1},
	}

	annotated := AnnotateVersionCompatibility(versions)
	require.Len(t, annotated, 3)

	assert.True(t, annotated[0].Compatible)  // 0.5.0 <= 1.0.0
	assert.False(t, annotated[1].Compatible) // 99.0.0 > 1.0.0
	assert.True(t, annotated[2].Compatible)  // empty = compatible

	// Verify original fields preserved
	assert.Equal(t, "1.0.0", annotated[0].Version)
	assert.Equal(t, "2.0.0", annotated[1].Version)
	assert.Equal(t, "1.1.0", annotated[2].Version)
}

func TestAnnotateVersionCompatibility_AllIncompatible(t *testing.T) {
	origVersion := version.Version
	version.Version = "1.0.0"
	defer func() { version.Version = origVersion }()

	versions := []PluginVersion{
		{Version: "1.0.0", MinShishoVersion: "99.0.0", ManifestVersion: 1},
	}

	annotated := AnnotateVersionCompatibility(versions)
	require.Len(t, annotated, 1)
	assert.False(t, annotated[0].Compatible)
}

func TestFetchRepository_WithCapabilities(t *testing.T) {
	manifest := RepositoryManifest{
		RepositoryVersion: 1,
		Scope:             "test",
		Name:              "Test Plugins",
		Plugins: []AvailablePlugin{
			{
				ID:   "enricher",
				Name: "Enricher",
				Versions: []PluginVersion{
					{
						Version:         "1.0.0",
						ManifestVersion: 1,
						DownloadURL:     "/releases/v1.0.0/plugin.zip",
						SHA256:          "abc123",
						Capabilities: &Capabilities{
							MetadataEnricher: &MetadataEnricherCap{
								FileTypes: []string{"epub", "m4b"},
								Fields:    []string{"title", "authors"},
							},
							HTTPAccess: &HTTPAccessCap{
								Domains: []string{"*.example.com"},
							},
						},
					},
				},
			},
		},
	}

	server := serveIndexWithDownloads(t, manifest)

	trustRepositoryServers(t, nil, server.Certificate())

	result, err := FetchRepository(server.URL + "/plugins.json")
	require.NoError(t, err)
	require.Len(t, result.Plugins, 1)
	require.Len(t, result.Plugins[0].Versions, 1)

	caps := result.Plugins[0].Versions[0].Capabilities
	require.NotNil(t, caps)
	require.NotNil(t, caps.MetadataEnricher)
	assert.Equal(t, []string{"epub", "m4b"}, caps.MetadataEnricher.FileTypes)
	assert.Equal(t, []string{"title", "authors"}, caps.MetadataEnricher.Fields)
	require.NotNil(t, caps.HTTPAccess)
	assert.Equal(t, []string{"*.example.com"}, caps.HTTPAccess.Domains)
	assert.Nil(t, caps.FFmpegAccess)
	assert.Nil(t, caps.ShellAccess)
}

// serveIndexWithDownloads serves manifest from a TLS server, with each version's DownloadURL that starts with "/" put
// on the server's own host, as the same-host rule requires.
func serveIndexWithDownloads(t *testing.T, manifest RepositoryManifest) *httptest.Server {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		m := manifest
		m.Plugins = slices.Clone(manifest.Plugins)
		for i := range m.Plugins {
			m.Plugins[i].Versions = slices.Clone(m.Plugins[i].Versions)
			for j, v := range m.Plugins[i].Versions {
				if strings.HasPrefix(v.DownloadURL, "/") {
					m.Plugins[i].Versions[j].DownloadURL = server.URL + v.DownloadURL
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(m)
	}))
	t.Cleanup(server.Close)
	return server
}
