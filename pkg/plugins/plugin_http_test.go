package plugins

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/safehttp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A plugin may name a host on the operator's network, but never reaches a
// link-local address such as the cloud metadata endpoint, even when its
// manifest lists it.
func TestHTTPFetch_RefusesLinkLocal(t *testing.T) {
	t.Parallel()
	skipIfProxied(t, "http://169.254.169.254/")
	rt := newTestRuntimeWithHTTPAccess([]string{"169.254.169.254"})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rt.hookCtx = ctx
	setupHTTPNamespace(t, rt)

	_, err := rt.vm.RunString(`shisho.http.fetch("http://169.254.169.254/latest/meta-data/")`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "connections to this address are not allowed")
}

// skipIfProxied skips a test of the dial guard when the environment sends
// rawURL through a proxy: plugin requests keep the operator's proxy, and the
// proxy, not the guard, then makes the connection.
func skipIfProxied(t *testing.T, rawURL string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, rawURL, nil)
	require.NoError(t, err)
	if proxy, _ := http.ProxyFromEnvironment(req); proxy != nil {
		t.Skip("a proxy from the environment makes this connection")
	}
}

// Both plugin request paths (shisho.http.fetch and cover downloads) share
// this client: an allowed host on loopback is reached, and a redirect from
// it to the metadata endpoint is refused at the dial, after the domain check
// passes.
func TestNewPluginHTTPClient(t *testing.T) {
	t.Parallel()
	skipIfProxied(t, "http://169.254.169.254/")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hop" {
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	client := newPluginHTTPClient([]string{srv.Listener.Addr().String(), "169.254.169.254"}, 5*time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/ok", nil)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	req, err = http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/hop", nil)
	require.NoError(t, err)
	resp, err = client.Do(req)
	if resp != nil {
		resp.Body.Close()
	}
	require.ErrorIs(t, err, safehttp.ErrBlockedAddress)

	// The manifest's domain list still applies to every redirect hop.
	other := newPluginHTTPClient([]string{srv.Listener.Addr().String()}, 5*time.Second)
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/hop", nil)
	require.NoError(t, err)
	resp, err = other.Do(req)
	if resp != nil {
		resp.Body.Close()
	}
	require.Error(t, err)
	assert.Contains(t, err.Error(), "redirect blocked")
}

// fetchFromJS runs shisho.http.fetch for a plugin with the given domains and
// returns the status, or the error the call threw.
func fetchFromJS(t *testing.T, domains []string, rawURL string) (int, error) {
	t.Helper()
	rt := newTestRuntimeWithHTTPAccess(domains)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	rt.hookCtx = ctx
	setupHTTPNamespace(t, rt)
	val, err := rt.vm.RunString(`shisho.http.fetch(` + strconv.Quote(rawURL) + `).status`)
	if err != nil {
		return 0, err
	}
	return int(val.ToInteger()), nil
}

// "*" reaches only public addresses. httptest servers listen on loopback, so
// a host that only "*" matches is refused at the dial, while the same host
// named in the manifest, alone or beside "*", is reached.
func TestHTTPFetch_AnyHostIsPublicOnly(t *testing.T) {
	t.Parallel()
	skipIfProxied(t, "http://127.0.0.1/")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	host := srv.Listener.Addr().String()

	_, err := fetchFromJS(t, []string{"*"}, srv.URL+"/ok")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "connections to this address are not allowed")

	status, err := fetchFromJS(t, []string{host}, srv.URL+"/ok")
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, status)

	status, err = fetchFromJS(t, []string{"*", host}, srv.URL+"/ok")
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, status)
}

// A redirect from a named host to one only "*" matches is held to the
// public-only policy on that hop.
func TestHTTPFetch_AnyHostRedirectToLoopbackRefused(t *testing.T) {
	t.Parallel()
	skipIfProxied(t, "http://localhost/")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hop" {
			// The same server under a name the manifest doesn't list.
			_, port, _ := net.SplitHostPort(r.Host)
			http.Redirect(w, r, "http://localhost:"+port+"/ok", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	require.NoError(t, err)

	hop := srv.URL + "/hop"
	_, err = fetchFromJS(t, []string{"*", srv.Listener.Addr().String()}, hop)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "connections to this address are not allowed")

	// Named, the redirect target is reached.
	status, err := fetchFromJS(t, []string{"*", srv.Listener.Addr().String(), "localhost:" + port}, hop)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, status)
}

// Link-local addresses, which include the cloud metadata endpoint, are
// refused whether only "*" matches or the manifest names them.
func TestHTTPFetch_AnyHostRefusesLinkLocal(t *testing.T) {
	t.Parallel()
	skipIfProxied(t, "http://169.254.169.254/")
	for _, domains := range [][]string{{"*"}, {"*", "169.254.169.254"}} {
		_, err := fetchFromJS(t, domains, "http://169.254.169.254/latest/meta-data/")
		require.Error(t, err, "domains %v", domains)
		assert.Contains(t, err.Error(), "connections to this address are not allowed", "domains %v", domains)
	}
}

// "*" matches any host on any port, since a host that comes from a plugin's
// data can carry a port too.
func TestValidateDomain_AnyHost(t *testing.T) {
	t.Parallel()
	for _, host := range []string{"example.com", "Example.COM", "api.example.org:8443", "[2001:db8::1]:8080"} {
		require.NoError(t, validateDomain(host, []string{"*"}), host)
	}
	assert.Error(t, validateDomain("example.com", []string{"other.example.com"}))
}
