package plugins

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/safehttp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// trustRepositoryServers points repository fetches at a transport that
// trusts the given TLS servers' certificates and keeps the production dial
// policy. dialAs maps a "host:port" a URL names to the address that answers
// for it, so a test can serve a real-looking host such as github.com. It
// sets the package's repository transport for the rest of the test, so its
// callers can't run in parallel.
func trustRepositoryServers(t *testing.T, dialAs map[string]string, certs ...*x509.Certificate) {
	t.Helper()
	pool := x509.NewCertPool()
	for _, cert := range certs {
		pool.AddCert(cert)
	}
	transport := safehttp.NewTransport(safehttp.IsPublicOrLocal)
	transport.Proxy = nil
	transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	dial := transport.DialContext
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if to, ok := dialAs[addr]; ok {
			addr = to
		}
		return dial(ctx, network, addr)
	}
	orig := repositoryTransport
	repositoryTransport = transport
	t.Cleanup(func() {
		transport.CloseIdleConnections()
		repositoryTransport = orig
	})
}

// forge is a TLS server standing in for a self-hosted forge. It serves a
// repository index, listing the versions set on it, at any path ending in
// /repository.json, and any other path from files.
type forge struct {
	*httptest.Server
	mu       sync.Mutex
	imageURL string
	versions []PluginVersion
	files    map[string][]byte
	redirect map[string]string
}

func newForge(t *testing.T) *forge {
	t.Helper()
	f := &forge{files: map[string][]byte{}, redirect: map[string]string{}}
	f.Server = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *forge) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if to, ok := f.redirect[r.URL.Path]; ok {
		http.Redirect(w, r, to, http.StatusFound)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/repository.json") {
		_ = json.NewEncoder(w).Encode(RepositoryManifest{
			RepositoryVersion: 1, Scope: "test", Name: "Forge",
			Plugins: []AvailablePlugin{{ID: "forged", Name: "Forged", ImageURL: f.imageURL, Versions: f.versions}},
		})
		return
	}
	data, ok := f.files[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	_, _ = w.Write(data)
}

// release puts a package for version at path and lists it first in the
// index, pointing at downloadURL.
func (f *forge) release(version, path, downloadURL string, pkg []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files[path] = pkg
	f.versions = append([]PluginVersion{{Version: version, ManifestVersion: 1, DownloadURL: downloadURL, SHA256: sha256Hex(pkg)}}, f.versions...)
}

func forgedPackage(t *testing.T, version string) []byte {
	t.Helper()
	files := lifecycleSpec{id: "forged", version: version, enricher: true}.files()
	return pluginZip(t, files)
}

// addRepositoryVia adds url through the handler, as the add-repository form does.
func addRepositoryVia(e *lifecycleEnv, url string) error {
	c, _ := pluginRequestContext(fmt.Sprintf(`{"url":%q,"scope":"test"}`, url), "", "")
	return e.h.addRepository(c)
}

func installFromRepository(e *lifecycleEnv) error {
	c, _ := pluginRequestContext(`{"scope":"test","id":"forged"}`, "", "")
	return e.h.install(c)
}

// A repository on any HTTPS host, here a forge on loopback, adds, installs,
// and updates like a GitHub one.
// Sets the repository transport.
func TestRepository_AnyHTTPSHost_AddsInstallsAndUpdates(t *testing.T) {
	f := newForge(t)
	trustRepositoryServers(t, nil, f.Certificate())
	f.release("1.0.0", "/releases/1.0.0/forged.zip", f.URL+"/releases/1.0.0/forged.zip", forgedPackage(t, "1.0.0"))
	e := newLifecycleEnv(t)

	require.NoError(t, addRepositoryVia(e, f.URL+"/repository.json"))
	require.NoError(t, installFromRepository(e))
	assert.Equal(t, "1.0.0", liveManifestVersion(t, e.pluginDir, "forged"))

	f.release("2.0.0", "/releases/2.0.0/forged.zip", f.URL+"/releases/2.0.0/forged.zip", forgedPackage(t, "2.0.0"))
	c, _ := pluginRequestContext("", "test", "")
	c.SetParamNames("scope")
	c.SetParamValues("test")
	require.NoError(t, e.h.syncRepository(c))
	require.NotNil(t, e.row(t, "forged").UpdateAvailableVersion)

	c, _ = pluginRequestContext("", "test", "forged")
	require.NoError(t, e.h.updateVersion(c))
	assert.Equal(t, "2.0.0", liveManifestVersion(t, e.pluginDir, "forged"))
	assert.Equal(t, "2.0.0", e.row(t, "forged").Version)
}

// A version whose ZIP is on another host than the index is left out of the
// index as Shisho reads it, so Discover, installs, and the update check never
// offer it, and Sync names both hosts. Two loopback servers differ by port,
// which the rule compares.
// Sets the repository transport.
func TestRepository_ZipOnAnotherHostIsSkipped(t *testing.T) {
	index := newForge(t)
	other := newForge(t)
	trustRepositoryServers(t, nil, index.Certificate(), other.Certificate())
	index.release("1.0.0", "/forged-1.0.0.zip", index.URL+"/forged-1.0.0.zip", forgedPackage(t, "1.0.0"))
	off := forgedPackage(t, "2.0.0")
	other.files["/forged-2.0.0.zip"] = off
	index.release("2.0.0", "/unused.zip", other.URL+"/forged-2.0.0.zip", off)
	e := newLifecycleEnv(t)
	require.NoError(t, addRepositoryVia(e, index.URL+"/repository.json"))

	manifest, err := FetchRepository(index.URL + "/repository.json")
	require.NoError(t, err)
	require.Len(t, manifest.Plugins, 1)
	require.Len(t, manifest.Plugins[0].Versions, 1)
	assert.Equal(t, "1.0.0", manifest.Plugins[0].Versions[0].Version)

	// Discover doesn't list it. The official repository is turned off so the
	// listing doesn't reach the network.
	_, err = e.db.Exec("UPDATE plugin_repositories SET enabled = false WHERE scope = 'shisho'")
	require.NoError(t, err)
	c, rec := pluginRequestContext("", "", "")
	require.NoError(t, e.h.listAvailable(c))
	var available []AvailablePluginResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &available))
	require.Len(t, available, 1)
	require.Len(t, available[0].Versions, 1)
	assert.Equal(t, "1.0.0", available[0].Versions[0].Version)

	// Asking for the skipped version by name says why it can't be installed,
	// and installing takes the newest version the index really offers.
	c, _ = pluginRequestContext(`{"scope":"test","id":"forged","version":"2.0.0"}`, "", "")
	err = e.h.install(c)
	assertErrcodeFields(t, err, http.StatusUnprocessableEntity, "validation_error")
	assert.Contains(t, err.Error(), hostOf(t, index.URL))
	assert.Contains(t, err.Error(), hostOf(t, other.URL))
	require.NoError(t, installFromRepository(e))
	assert.Equal(t, "1.0.0", liveManifestVersion(t, e.pluginDir, "forged"))

	// Sync offers no update and says which version it skipped and why.
	c, rec = pluginRequestContext("", "", "")
	c.SetParamNames("scope")
	c.SetParamValues("test")
	require.NoError(t, e.h.syncRepository(c))
	var resp SyncRepositoryResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Len(t, resp.SkippedVersions, 1)
	skipped := resp.SkippedVersions[0]
	assert.Equal(t, "forged", skipped.PluginID)
	assert.Equal(t, "2.0.0", skipped.Version)
	assert.Contains(t, skipped.Reason, hostOf(t, index.URL))
	assert.Contains(t, skipped.Reason, hostOf(t, other.URL))
	assert.Nil(t, e.row(t, "forged").UpdateAvailableVersion)
}

// When an index lists one version twice, once with a ZIP on another host and
// once on its own host, the installable entry wins.
// Sets the repository transport.
func TestRepository_DuplicateVersionPrefersTheInstallableEntry(t *testing.T) {
	index := newForge(t)
	other := newForge(t)
	trustRepositoryServers(t, nil, index.Certificate(), other.Certificate())
	pkg := forgedPackage(t, "1.0.0")
	other.files["/forged.zip"] = pkg
	index.release("1.0.0", "/forged.zip", index.URL+"/forged.zip", pkg)
	index.release("1.0.0", "/unused.zip", other.URL+"/forged.zip", pkg)
	e := newLifecycleEnv(t)
	require.NoError(t, addRepositoryVia(e, index.URL+"/repository.json"))

	c, _ := pluginRequestContext(`{"scope":"test","id":"forged","version":"1.0.0"}`, "", "")
	require.NoError(t, e.h.install(c))
	assert.Equal(t, "1.0.0", liveManifestVersion(t, e.pluginDir, "forged"))
}

func hostOf(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	require.NoError(t, err)
	return u.Host
}

// An http:// repository can't be added or fetched, and a version with an
// http:// ZIP in an HTTPS index is skipped.
// Sets the repository transport.
func TestRepository_PlainHTTPRefused(t *testing.T) {
	f := newForge(t)
	trustRepositoryServers(t, nil, f.Certificate())
	plain := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(plain.Close)
	pkg := forgedPackage(t, "1.0.0")
	f.release("1.0.0", "/forged.zip", plain.URL+"/forged.zip", pkg)
	e := newLifecycleEnv(t)

	err := addRepositoryVia(e, plain.URL+"/repository.json")
	assertErrcodeFields(t, err, http.StatusUnprocessableEntity, "invalid_repo_url")
	assert.Contains(t, err.Error(), "https://")
	_, err = FetchRepository(plain.URL + "/repository.json")
	require.Error(t, err)

	manifest, err := FetchRepository(f.URL + "/repository.json")
	require.NoError(t, err)
	assert.Empty(t, manifest.Plugins[0].Versions)
	require.Len(t, manifest.SkippedVersions, 1)
	assert.Contains(t, manifest.SkippedVersions[0].Reason, "https://")
	assert.NotContains(t, manifest.SkippedVersions[0].Reason, plain.URL)
}

// A rejected download URL can carry a signed token, and the reason reaches
// logs and the browser without any install, so it names hosts only.
func TestValidateRepositoryDownloadURL_DoesNotEchoTheURL(t *testing.T) {
	t.Parallel()
	index := "https://forge.example.com/robin/plugins/raw/branch/master/repository.json"
	for _, download := range []string{
		"http://forge.example.com/x.zip?token=s3cret",
		"https://cdn.example.com/x.zip?token=s3cret",
		"https://bad\\x00host/x.zip?token=s3cret",
		"https://xn--/x.zip?token=s3cret",
		"",
	} {
		err := validateRepositoryDownloadURL(index, download)
		require.ErrorIs(t, err, ErrInvalidDownloadURL, download)
		assert.NotContains(t, err.Error(), "s3cret", download)
	}
}

// A ZIP whose bytes don't match the index's SHA256 is refused.
// Sets the repository transport.
func TestRepository_SHA256MismatchRefused(t *testing.T) {
	f := newForge(t)
	trustRepositoryServers(t, nil, f.Certificate())
	f.release("1.0.0", "/forged.zip", f.URL+"/forged.zip", forgedPackage(t, "1.0.0"))
	f.files["/forged.zip"] = forgedPackage(t, "1.0.1")
	e := newLifecycleEnv(t)
	require.NoError(t, addRepositoryVia(e, f.URL+"/repository.json"))

	err := installFromRepository(e)
	assertErrcodeFields(t, err, http.StatusUnprocessableEntity, "validation_error")
	assert.Contains(t, err.Error(), "SHA256 mismatch")
}

// The same-host rule applies to the URL in the index, so a ZIP download that
// redirects to another host, as forge release downloads do, installs. A
// redirect to http:// does not.
// Sets the repository transport.
func TestRepository_ZipRedirectToAnotherHostInstalls(t *testing.T) {
	f := newForge(t)
	storage := newForge(t)
	trustRepositoryServers(t, nil, f.Certificate(), storage.Certificate())
	pkg := forgedPackage(t, "1.0.0")
	storage.files["/blob"] = pkg
	f.release("1.0.0", "/unused.zip", f.URL+"/releases/forged.zip", pkg)
	f.redirect["/releases/forged.zip"] = storage.URL + "/blob"
	e := newLifecycleEnv(t)
	require.NoError(t, addRepositoryVia(e, f.URL+"/repository.json"))

	require.NoError(t, installFromRepository(e))
	assert.Equal(t, "1.0.0", liveManifestVersion(t, e.pluginDir, "forged"))

	plain := httptest.NewServer(http.HandlerFunc(storage.serve))
	t.Cleanup(plain.Close)
	f.redirect["/releases/forged.zip"] = plain.URL + "/blob?token=sekrit"
	e2 := newLifecycleEnv(t)
	require.NoError(t, addRepositoryVia(e2, f.URL+"/repository.json"))
	err := installFromRepository(e2)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "sekrit", "the error, which is logged, names the redirect without its query")
	assert.NoDirExists(t, filepath.Join(e2.pluginDir, "test", "forged"))

	// A redirect may not add credentials, which the client would send.
	f.redirect["/releases/forged.zip"] = strings.Replace(storage.URL, "https://", "https://user:pass@", 1) + "/blob"
	e3 := newLifecycleEnv(t)
	require.NoError(t, addRepositoryVia(e3, f.URL+"/repository.json"))
	err = installFromRepository(e3)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "username or password")
	assert.NotContains(t, err.Error(), "user:", "the error, which is logged, names the redirect without its credentials")
	assert.NoDirExists(t, filepath.Join(e3.pluginDir, "test", "forged"))
}

// githubCert is a self-signed certificate for GitHub's raw and release
// hosts, so a test server can answer as them.
func githubCert(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "github test"},
		DNSNames:              []string{"github.com", "raw.githubusercontent.com"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// A GitHub repository keeps its pairing: the index on
// raw.githubusercontent.com and the ZIPs on github.com.
// Sets the repository transport.
func TestRepository_GitHubPairingInstalls(t *testing.T) {
	cert := githubCert(t)
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	require.NoError(t, err)
	f := &forge{files: map[string][]byte{}, redirect: map[string]string{}}
	f.Server = httptest.NewUnstartedServer(http.HandlerFunc(f.serve))
	f.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	f.StartTLS()
	t.Cleanup(f.Close)
	addr := f.Listener.Addr().String()
	trustRepositoryServers(t, map[string]string{"github.com:443": addr, "raw.githubusercontent.com:443": addr}, leaf)

	zipURL := "https://github.com/example/plugins/releases/download/v1/forged.zip"
	f.release("1.0.0", "/example/plugins/releases/download/v1/forged.zip", zipURL, forgedPackage(t, "1.0.0"))
	e := newLifecycleEnv(t)
	require.NoError(t, addRepositoryVia(e, "https://raw.githubusercontent.com/example/plugins/main/repository.json"))

	require.NoError(t, installFromRepository(e))
	assert.Equal(t, "1.0.0", liveManifestVersion(t, e.pluginDir, "forged"))
}

// The host rules on their own: any https:// index, ZIPs on the index's host
// compared without case and with the port, and GitHub's pairing.
func TestRepositoryHostRules(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{
		"https://raw.githubusercontent.com/o/r/main/repository.json",
		"https://forge.example.lan/o/r/raw/branch/main/repository.json",
		"https://192.168.1.20:3000/o/r/raw/repository.json",
	} {
		require.NoError(t, validateRepositoryURL(ok), ok)
	}
	for _, bad := range []string{
		"http://forge.example.lan/repository.json",
		"ftp://forge.example.lan/repository.json",
		"https:///repository.json",
		"https://admin:hunter2@forge.example.lan/repository.json",
		"forge.example.lan/repository.json",
		"",
	} {
		require.Error(t, validateRepositoryURL(bad), bad)
	}

	tests := []struct {
		index, zip string
		ok         bool
	}{
		{"https://forge.example.lan/r.json", "https://forge.example.lan/o/r/releases/download/v1/p.zip", true},
		{"https://Forge.Example.LAN/r.json", "https://forge.example.lan/p.zip", true},
		{"https://forge.example.lan/r.json", "https://forge.example.lan:443/p.zip", true},
		{"https://forge.example.lan:3000/r.json", "https://forge.example.lan:3000/p.zip", true},
		{"https://forge.example.lan:3000/r.json", "https://forge.example.lan/p.zip", false},
		{"https://forge.example.lan/r.json", "https://cdn.example.lan/p.zip", false},
		{"https://forge.example.lan/r.json", "http://forge.example.lan/p.zip", false},
		{"https://raw.githubusercontent.com/o/r/main/r.json", "https://github.com/o/r/releases/download/v1/p.zip", true},
		{"https://raw.githubusercontent.com/o/r/main/r.json", "https://raw.githubusercontent.com/o/r/main/p.zip", true},
		{"https://github.com/o/r/raw/main/r.json", "https://raw.githubusercontent.com/o/r/main/p.zip", false},
		{"https://raw.githubusercontent.com/o/r/main/r.json", "https://objects.githubusercontent.com/p.zip", false},
		{"https://bücher.example/r.json", "https://xn--bcher-kva.example/p.zip", true},
		{"https://i.example.com/r.json", "https://İ.example.com/p.zip", false},
		{"https://forge.example.lan/r.json", "https://user:pass@forge.example.lan/p.zip", false},
	}
	for _, tt := range tests {
		err := validateRepositoryDownloadURL(tt.index, tt.zip)
		if tt.ok {
			assert.NoError(t, err, "%s -> %s", tt.index, tt.zip)
		} else {
			assert.ErrorIs(t, err, ErrInvalidDownloadURL, "%s -> %s", tt.index, tt.zip)
		}
	}
}

// An icon the index lists installs with the package when it's on the
// index's host, and is left out when it's on another host.
// Sets the repository transport.
func TestRepository_IconFollowsTheHostRule(t *testing.T) {
	f := newForge(t)
	other := newForge(t)
	trustRepositoryServers(t, nil, f.Certificate(), other.Certificate())
	f.files["/icon.png"] = []byte("forge icon")
	other.files["/icon.png"] = []byte("other icon")
	f.release("1.0.0", "/forged.zip", f.URL+"/forged.zip", forgedPackage(t, "1.0.0"))

	for _, tt := range []struct {
		imageURL string
		want     bool
	}{{f.URL + "/icon.png", true}, {other.URL + "/icon.png", false}} {
		f.mu.Lock()
		f.imageURL = tt.imageURL
		f.mu.Unlock()
		e := newLifecycleEnv(t)
		require.NoError(t, addRepositoryVia(e, f.URL+"/repository.json"))
		require.NoError(t, installFromRepository(e))
		icon := filepath.Join(e.pluginDir, "test", "forged", "icon.png")
		if tt.want {
			data, err := os.ReadFile(icon)
			require.NoError(t, err, tt.imageURL)
			assert.Equal(t, "forge icon", string(data))
		} else {
			assert.NoFileExists(t, icon, tt.imageURL)
		}
	}
}

// Repository fetches go through the safe transport, which refuses
// link-local addresses such as the cloud metadata endpoint.
func TestFetchRepository_RefusesLinkLocal(t *testing.T) {
	t.Parallel()
	skipIfProxied(t, "https://169.254.169.254/")
	_, err := FetchRepository("https://169.254.169.254/repository.json")
	require.ErrorIs(t, err, safehttp.ErrBlockedAddress)
}

// installDirectVia installs forged from downloadURL with sha256 and no
// repository, as a script calling the API does.
func installDirectVia(e *lifecycleEnv, downloadURL, sha256 string) error {
	c, _ := pluginRequestContext(fmt.Sprintf(`{"scope":"test","id":"forged","download_url":%q,"sha256":%q}`, downloadURL, sha256), "", "")
	return e.h.install(c)
}

// A package an install request names directly, with its SHA256, may be on
// any HTTPS host, here a forge on loopback, and its SHA256 is still checked.
// Sets the repository transport.
func TestInstall_DirectURL_AnyHTTPSHost(t *testing.T) {
	f := newForge(t)
	trustRepositoryServers(t, nil, f.Certificate())
	pkg := forgedPackage(t, "1.0.0")
	f.release("1.0.0", "/robin/plugins/forged.zip", "", pkg)
	e := newLifecycleEnv(t)

	err := installDirectVia(e, f.URL+"/robin/plugins/forged.zip", sha256Hex([]byte("other bytes")))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "SHA256 mismatch")
	assert.NoDirExists(t, filepath.Join(e.pluginDir, "test", "forged"))

	require.NoError(t, installDirectVia(e, f.URL+"/robin/plugins/forged.zip", sha256Hex(pkg)))
	assert.Equal(t, "1.0.0", liveManifestVersion(t, e.pluginDir, "forged"))
	plugin, err := e.svc.RetrievePlugin(context.Background(), "test", "forged")
	require.NoError(t, err)
	assert.Nil(t, plugin.RepositoryURL, "a direct install belongs to no repository")
}

// A direct install's URL must be https:// without credentials, and its
// download dials under the repository policy, which refuses link-local
// addresses such as cloud metadata endpoints.
func TestInstall_DirectURL_Refusals(t *testing.T) {
	pkg := forgedPackage(t, "1.0.0")
	tests := []struct {
		name    string
		url     string
		wantErr string
	}{
		{"plain http", "http://forge.example.com/forged.zip", "invalid download URL: it must be an https:// URL"},
		{"no host", "https:///forged.zip", "invalid download URL: it must be an https:// URL"},
		{"not a URL", "forge.example.com/forged.zip", "invalid download URL: it must be an https:// URL"},
		{"credentials", "https://robin:secret@forge.example.com/forged.zip", "invalid download URL: it must not include a username or password"},
		{"link-local", "https://169.254.169.254/forged.zip", "failed to download plugin"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newLifecycleEnv(t)
			err := installDirectVia(e, tt.url, sha256Hex(pkg))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}
