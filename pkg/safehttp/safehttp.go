// Package safehttp makes HTTP requests to URLs that a user or a plugin
// supplies, such as a cover image URL, without letting the request reach
// addresses it has no business reaching (server-side request forgery).
//
// The check runs on the address each connection actually dials, after DNS
// resolution, rather than on the URL's text. That covers a hostname that
// resolves to a private address, a DNS answer that changes between a check
// and the dial (rebinding), and a redirect from a public server to an
// internal one, since every redirect hop dials through the same guard.
package safehttp

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"

	"github.com/pkg/errors"
)

// ErrBlockedAddress is returned, wrapped, when a request would connect to
// an address its policy refuses.
var ErrBlockedAddress = errors.New("connections to this address are not allowed")

// ErrUnsupportedScheme is returned, wrapped, for a URL or redirect that is
// not http or https.
var ErrUnsupportedScheme = errors.New("only http and https URLs are supported")

const maxRedirects = 5

// nonPublicPrefixes are special-purpose ranges that netip's predicates do
// not cover. The IPv6 ones that embed an IPv4 address (NAT64, 6to4, Teredo,
// IPv4-compatible) are refused whole, since the embedded address could be a
// private one reached through a translator.
var nonPublicPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // "this network"
	netip.MustParsePrefix("100.64.0.0/10"),   // carrier-grade NAT (and Tailscale)
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // documentation
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // documentation
	netip.MustParsePrefix("203.0.113.0/24"),  // documentation
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved
	netip.MustParsePrefix("::/96"),           // IPv4-compatible
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64
	netip.MustParsePrefix("64:ff9b:1::/48"),  // local-use NAT64
	netip.MustParsePrefix("100::/64"),        // discard
	netip.MustParsePrefix("2001::/32"),       // Teredo
	netip.MustParsePrefix("2001:db8::/32"),   // documentation
	netip.MustParsePrefix("2002::/16"),       // 6to4
	netip.MustParsePrefix("fec0::/10"),       // deprecated site-local
}

// IsPublic reports whether addr is a public unicast address: not loopback,
// private, link-local (which includes cloud metadata endpoints), multicast,
// unspecified, or one of the special-purpose ranges above. An IPv4-mapped
// IPv6 address is judged by its IPv4 address.
func IsPublic(addr netip.Addr) bool {
	// A zone defeats Prefix.Contains and equality checks ("::%lo0" is not
	// IPv6Unspecified), so judge the address without it.
	addr = addr.Unmap().WithZone("")
	if !addr.IsValid() || !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return false
	}
	for _, prefix := range nonPublicPrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

// neverReachablePrefixes are refused by IsPublicOrLocal along with what
// netip's predicates catch: ranges no host is reached at, and cloud metadata
// endpoints outside the link-local ranges.
var neverReachablePrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),          // "this network"
	netip.MustParsePrefix("240.0.0.0/4"),        // reserved, and broadcast
	netip.MustParsePrefix("100.100.100.200/32"), // Alibaba Cloud metadata
	netip.MustParsePrefix("fd00:ec2::254/128"),  // AWS metadata over IPv6
}

// nat64Prefix is the well-known NAT64 prefix, whose addresses carry an IPv4
// address in their last four bytes.
var nat64Prefix = netip.MustParsePrefix("64:ff9b::/96")

// IsPublicOrLocal reports whether addr is a public, private, or loopback
// address: anything but link-local (which includes the 169.254.169.254
// cloud metadata endpoint), unspecified, multicast, reserved, or a metadata
// endpoint. It is the policy for plugins, which reach only the hosts their
// manifest names and may name one on the operator's own network, so the
// addresses refused are the ones no plugin needs. A NAT64 address is judged
// by the IPv4 address it carries.
func IsPublicOrLocal(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	if !addr.IsValid() || addr.IsUnspecified() || addr.IsMulticast() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsInterfaceLocalMulticast() {
		return false
	}
	if nat64Prefix.Contains(addr) {
		b := addr.As16()
		return IsPublicOrLocal(netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}))
	}
	for _, prefix := range neverReachablePrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

// NewClient returns a client for user-supplied URLs. It connects only to
// public addresses, follows at most a few http or https redirects, ignores
// proxy settings from the environment (a proxy would reach the address on
// the client's behalf, past the check), and gives up after timeout.
func NewClient(timeout time.Duration) *http.Client {
	return newClient(timeout, IsPublic)
}

// newClient is NewClient with the address policy as a parameter, so tests
// can reach httptest servers, which listen on loopback.
func newClient(timeout time.Duration, allow func(netip.Addr) bool) *http.Client {
	transport := NewTransport(allow)
	transport.Proxy = nil
	transport.TLSHandshakeTimeout = 10 * time.Second
	transport.ResponseHeaderTimeout = 15 * time.Second
	transport.MaxResponseHeaderBytes = 64 << 10
	transport.MaxIdleConns = 4
	transport.IdleConnTimeout = 30 * time.Second
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.Errorf("stopped after %d redirects", maxRedirects)
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return errors.Wrapf(ErrUnsupportedScheme, "redirect to %s", req.URL.Scheme)
			}
			// A caller that names the image's own site as the referrer, to
			// get past hotlink protection, means each hop's own site: Go
			// would otherwise send the first host's on every hop.
			if via[0].Header.Get("Referer") != "" {
				req.Header.Set("Referer", req.URL.Scheme+"://"+req.URL.Host+"/")
			}
			return nil
		},
	}
}

// NewTransport returns http.DefaultTransport's settings with a dial that
// refuses any address allow rejects, wrapping ErrBlockedAddress. Unlike
// NewClient it keeps the environment's proxy settings, so a caller that has
// always honored an operator's egress proxy still does; when a proxy is set,
// the proxy makes the connection and only the dial to the proxy is checked.
func NewTransport(allow func(netip.Addr) bool) *http.Transport {
	dialer := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
		// Control runs after DNS resolution, once for each address the
		// dialer tries, with the address it is about to connect to.
		Control: dialControl(allow),
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return dialer.DialContext(ctx, network, addr)
	}
	return transport
}

// dialControl returns a net.Dialer Control func that refuses any address
// allow rejects, and any address with an IPv6 zone: no user- or
// plugin-supplied URL needs one, and a zone is how "::%lo0" or a zoned
// translation address would otherwise slip past a policy.
func dialControl(allow func(netip.Addr) bool) func(network, address string, _ syscall.RawConn) error {
	return func(network, address string, _ syscall.RawConn) error {
		if network != "tcp4" && network != "tcp6" {
			return errors.Wrapf(ErrBlockedAddress, "network %s", network)
		}
		addrPort, err := netip.ParseAddrPort(address)
		if err != nil {
			return errors.Wrapf(ErrBlockedAddress, "unparseable address %q", address)
		}
		addr := addrPort.Addr()
		if addr.Zone() != "" || !allow(addr) {
			return errors.Wrapf(ErrBlockedAddress, "%s", addr)
		}
		return nil
	}
}
