package safehttp

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// localhostURL names srv by the hostname localhost, so the address check
// has to run on the resolved address rather than the URL's text.
func localhostURL(srv *httptest.Server) string {
	return fmt.Sprintf("http://localhost:%d", srv.Listener.Addr().(*net.TCPAddr).Port)
}

func TestIsPublic(t *testing.T) {
	t.Parallel()

	blocked := []string{
		"0.0.0.0",
		"0.1.2.3",
		"10.0.0.1",
		"100.64.0.1",      // carrier-grade NAT, also Tailscale
		"127.0.0.1",       // loopback
		"127.255.255.254", // loopback
		"169.254.169.254", // cloud metadata
		"172.16.0.1",
		"192.0.0.1",
		"192.0.2.1",
		"192.168.1.1",
		"198.18.0.1",
		"198.51.100.1",
		"203.0.113.1",
		"224.0.0.1",
		"240.0.0.1",
		"255.255.255.255",
		"::",
		"::1",
		"::127.0.0.1",      // IPv4-compatible
		"::ffff:127.0.0.1", // IPv4-mapped
		"::ffff:10.0.0.1",
		"::ffff:169.254.169.254",
		"64:ff9b::7f00:1", // NAT64
		"64:ff9b:1::1",
		"100::1",
		"2001::1",      // Teredo
		"2001:db8::1",  // documentation
		"2002:7f00::1", // 6to4
		"fc00::1",
		"fd12:3456::1",
		"fe80::1",
		"fec0::1",
		"ff02::1",
	}
	for _, s := range blocked {
		assert.False(t, IsPublic(netip.MustParseAddr(s)), "%s should be blocked", s)
	}

	public := []string{
		"1.1.1.1",
		"8.8.8.8",
		"93.184.216.34",
		"::ffff:8.8.8.8",
		"2606:4700:4700::1111",
		"2a00:1450:4001:80b::200e",
	}
	for _, s := range public {
		assert.True(t, IsPublic(netip.MustParseAddr(s)), "%s should be allowed", s)
	}
}

// httptest servers listen on loopback, which the default policy refuses, so
// the client never sends the request.
func TestNewClient_RefusesLoopback(t *testing.T) {
	t.Parallel()

	var hit atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hit.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	for _, host := range []string{srv.URL, localhostURL(srv)} {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, host, nil)
		require.NoError(t, err)
		resp, err := NewClient(5 * time.Second).Do(req)
		if resp != nil {
			resp.Body.Close()
		}
		require.Error(t, err, host)
		require.ErrorIs(t, err, ErrBlockedAddress, host)
	}
	assert.False(t, hit.Load())
}

// A redirect is dialed like the first request, so a public server can't
// bounce the client to an internal one.
func TestNewClient_RefusesRedirectToBlockedAddress(t *testing.T) {
	t.Parallel()

	var internalHit atomic.Bool
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		internalHit.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(internal.Close)

	public := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, localhostURL(internal)+"/secret", http.StatusFound)
	}))
	t.Cleanup(public.Close)

	// Allow only the literal 127.0.0.1 the public server is reached at for
	// the first hop, then refuse everything after.
	dials := 0
	client := newClient(5*time.Second, func(netip.Addr) bool {
		dials++
		return dials == 1
	})
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, public.URL, nil)
	require.NoError(t, err)
	resp, err := client.Do(req)
	if resp != nil {
		resp.Body.Close()
	}
	require.Error(t, err)
	require.ErrorIs(t, err, ErrBlockedAddress)
	assert.False(t, internalHit.Load())
}

func TestNewClient_LimitsRedirects(t *testing.T) {
	t.Parallel()

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+r.URL.Path+"x", http.StatusFound)
	}))
	t.Cleanup(srv.Close)

	client := newClient(5*time.Second, func(netip.Addr) bool { return true })
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/", nil)
	require.NoError(t, err)
	resp, err := client.Do(req)
	if resp != nil {
		resp.Body.Close()
	}
	require.Error(t, err)
	assert.Contains(t, err.Error(), fmt.Sprintf("stopped after %d redirects", maxRedirects))
}

// Proxy settings from the environment would send the request to the proxy,
// which then reaches whatever address the URL names, bypassing the check.
func TestNewClient_IgnoresProxyEnvironment(t *testing.T) {
	t.Parallel()

	client := NewClient(time.Second)
	transport, ok := client.Transport.(*http.Transport)
	require.True(t, ok)
	assert.Nil(t, transport.Proxy)
}

func TestNewClient_RefusesNonHTTPRedirect(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
	}))
	t.Cleanup(srv.Close)

	client := newClient(5*time.Second, func(netip.Addr) bool { return true })
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
	require.NoError(t, err)
	resp, err := client.Do(req)
	if resp != nil {
		resp.Body.Close()
	}
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrUnsupportedScheme), "got %v", err)
}

// Plugins may reach the hosts their manifest names, including ones on the
// operator's network, so only addresses no plugin needs are refused.
func TestIsPublicOrLocal(t *testing.T) {
	t.Parallel()

	blocked := []string{
		"0.0.0.0",
		"0.1.2.3",
		"169.254.169.254", // cloud metadata
		"169.254.0.1",
		"100.100.100.200", // Alibaba Cloud metadata
		"224.0.0.1",
		"240.0.0.1",
		"255.255.255.255",
		"::",
		"::ffff:169.254.169.254",
		"64:ff9b::a9fe:a9fe", // NAT64 of 169.254.169.254
		"fd00:ec2::254",      // AWS metadata over IPv6
		"fe80::1",
		"ff02::1",
	}
	for _, s := range blocked {
		assert.False(t, IsPublicOrLocal(netip.MustParseAddr(s)), "%s should be blocked", s)
	}

	allowed := []string{
		"127.0.0.1",
		"::1",
		"10.0.0.5",
		"172.16.0.1",
		"192.168.1.10",
		"100.64.0.1",      // Tailscale
		"100.100.100.100", // Tailscale DNS
		"fd12:3456::1",
		"8.8.8.8",
		"2606:4700:4700::1111",
		"64:ff9b::808:808", // NAT64 of 8.8.8.8
	}
	for _, s := range allowed {
		assert.True(t, IsPublicOrLocal(netip.MustParseAddr(s)), "%s should be allowed", s)
	}
}

// NewTransport is the default transport with the dial guard: it keeps the
// environment's proxy settings, unlike NewClient.
func TestNewTransport_KeepsEnvironmentProxy(t *testing.T) {
	t.Parallel()
	transport := NewTransport(IsPublicOrLocal)
	require.NotNil(t, transport.Proxy)
	// The dial is what's under test; with HTTP_PROXY set in the
	// environment the request would dial the proxy instead.
	transport.Proxy = nil

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://169.254.169.254/", nil)
	require.NoError(t, err)
	resp, err := (&http.Client{Transport: transport}).Do(req)
	if resp != nil {
		resp.Body.Close()
	}
	require.ErrorIs(t, err, ErrBlockedAddress)
}

// A zone (an interface name after %) defeats netip's prefix and equality
// checks, so "::%lo0" would pass as public. Policies judge the address
// without its zone, and the dial refuses zoned addresses outright: no
// user- or plugin-supplied URL needs one.
func TestZonedAddresses(t *testing.T) {
	t.Parallel()

	for _, s := range []string{"::%lo0", "::127.0.0.1%en0", "64:ff9b::7f00:1%en0", "2002:7f00::1%en0", "fd00:ec2::254%en0"} {
		addr := netip.MustParseAddr(s)
		assert.False(t, IsPublic(addr), "%s should not be public", s)
	}
	for _, s := range []string{"::%lo0", "64:ff9b::a9fe:a9fe%en0", "fd00:ec2::254%en0", "fe80::1%en0"} {
		addr := netip.MustParseAddr(s)
		assert.False(t, IsPublicOrLocal(addr), "%s should be refused for plugins", s)
	}

	control := dialControl(func(netip.Addr) bool { return true })
	require.ErrorIs(t, control("tcp6", "[2606:4700:4700::1111%en0]:443", nil), ErrBlockedAddress)
	require.NoError(t, control("tcp6", "[2606:4700:4700::1111]:443", nil))
}

// Each redirect hop names its own site as the referrer, when the first
// request named one.
func TestNewClient_SetsEachHopsRefererOrigin(t *testing.T) {
	t.Parallel()
	var got atomic.Value
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Store(r.Header.Get("Referer"))
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(second.Close)
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, localhostURL(second)+"/img.png", http.StatusFound)
	}))
	t.Cleanup(first.Close)

	client := newClient(5*time.Second, func(netip.Addr) bool { return true })
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, first.URL+"/a?token=x", nil)
	require.NoError(t, err)
	req.Header.Set("Referer", first.URL+"/")
	resp, err := client.Do(req)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, localhostURL(second)+"/", got.Load())
}
