package plugins

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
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

// recordingTransport records the host of each request it carries, under its
// name, then sends it directly.
type recordingTransport struct {
	name string
	log  *[]string
	next http.RoundTripper
}

func (r recordingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	*r.log = append(*r.log, r.name+" "+req.URL.Hostname())
	return r.next.RoundTrip(req)
}

// newRecordingPluginClient returns a plugin client whose two transports
// record which hops they carry, with proxy deciding which requests an
// environment proxy would take.
func newRecordingPluginClient(domains []string, proxy func(*http.Request) (*url.URL, error)) (*http.Client, *[]string) {
	log := &[]string{}
	direct := &http.Transport{Proxy: nil}
	client := newPluginHTTPClient(domains, 5*time.Second)
	client.Transport = pluginRoundTripper{
		allowedDomains: domains,
		named:          recordingTransport{name: "named", log: log, next: direct},
		public:         recordingTransport{name: "public", log: log, next: direct},
		proxy:          proxy,
	}
	return client, log
}

// Each hop takes the public-only policy once the chain has passed through a
// host only "*" matches, so a public site can't redirect a plugin onto a
// named host on the server's own network. A chain of named hosts keeps the
// named policy, and a request "*" admits succeeds through the public one.
func TestPluginRoundTripper_RedirectChainPolicy(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, port, _ := net.SplitHostPort(r.Host)
		switch r.URL.Path {
		case "/to-named":
			http.Redirect(w, r, "http://127.0.0.1:"+port+"/ok", http.StatusFound)
		case "/to-any":
			http.Redirect(w, r, "http://localhost:"+port+"/ok", http.StatusFound)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	require.NoError(t, err)
	domains := []string{"*", "127.0.0.1:" + port}

	get := func(rawURL string) []string {
		client, log := newRecordingPluginClient(domains, nil)
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, rawURL, nil)
		require.NoError(t, err)
		resp, err := client.Do(req)
		require.NoError(t, err)
		resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		return *log
	}

	assert.Equal(t, []string{"public localhost", "public 127.0.0.1"}, get("http://localhost:"+port+"/to-named"))
	assert.Equal(t, []string{"named 127.0.0.1", "named 127.0.0.1"}, get("http://127.0.0.1:"+port+"/to-named"))
	assert.Equal(t, []string{"named 127.0.0.1", "public localhost"}, get("http://127.0.0.1:"+port+"/to-any"))
}

// A request an environment proxy takes goes through the named transport,
// which keeps the proxy, so "*" works behind a proxy on the server's own
// network and the proxy applies its own policy. Requests it doesn't take
// keep the public-only policy.
func TestPluginRoundTripper_ProxiedAnyHostUsesProxy(t *testing.T) {
	t.Parallel()
	ok := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})
	log := &[]string{}
	client := &http.Client{Transport: pluginRoundTripper{
		allowedDomains: []string{"*"},
		named:          recordingTransport{name: "named", log: log, next: ok},
		public:         recordingTransport{name: "public", log: log, next: ok},
		proxy: func(req *http.Request) (*url.URL, error) {
			if req.URL.Hostname() == "proxied.example" {
				return url.Parse("http://proxy.example.lan:3128")
			}
			return nil, nil
		},
	}}

	for _, rawURL := range []string{"http://proxied.example/x", "http://direct.example/x"} {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, rawURL, nil)
		require.NoError(t, err)
		resp, err := client.Do(req)
		require.NoError(t, err)
		resp.Body.Close()
	}
	assert.Equal(t, []string{"named proxied.example", "public direct.example"}, *log)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// Hosts compare in the ASCII form the dial uses, so a Unicode name that
// lowercases to a named host but dials a different one doesn't match it.
func TestMatchesNamedDomain_ComparesIDNAForm(t *testing.T) {
	t.Parallel()
	assert.False(t, matchesNamedDomain("İ.example.com", []string{"i.example.com"}))
	assert.True(t, matchesNamedDomain("bücher.example", []string{"xn--bcher-kva.example"}))
	assert.True(t, matchesNamedDomain("xn--bcher-kva.example", []string{"Bücher.example"}))
	assert.True(t, matchesNamedDomain("api.bücher.example", []string{"*.bücher.example"}))
}
