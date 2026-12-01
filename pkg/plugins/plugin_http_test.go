package plugins

import (
	"context"
	"net/http"
	"net/http/httptest"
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
