package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/safehttp"
	"golang.org/x/net/idna"
)

// errDomainNotAllowed is returned when a request targets a domain not in the allowed list.
var errDomainNotAllowed = errors.New("domain is not in the allowed domains list")

// injectHTTPNamespace sets up shisho.http.fetch on the given shisho object.
// It validates requests against the plugin's declared httpAccess.domains list.
func injectHTTPNamespace(vm *goja.Runtime, shishoObj *goja.Object, rt *Runtime) error {
	httpObj := vm.NewObject()
	if err := shishoObj.Set("http", httpObj); err != nil {
		return fmt.Errorf("failed to set shisho.http: %w", err)
	}

	httpObj.Set("fetch", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		// Parse arguments
		if len(call.Arguments) < 1 {
			panic(vm.ToValue("shisho.http.fetch: url argument is required"))
		}
		rawURL := call.Argument(0).String()

		// Parse options
		method := "GET"
		var headers map[string]string
		var body string
		var hasBody bool

		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) && !goja.IsNull(call.Argument(1)) {
			optsObj := call.Argument(1).ToObject(vm)
			if m := optsObj.Get("method"); m != nil && !goja.IsUndefined(m) {
				method = strings.ToUpper(m.String())
			}
			if h := optsObj.Get("headers"); h != nil && !goja.IsUndefined(h) {
				headers = make(map[string]string)
				hObj := h.ToObject(vm)
				for _, key := range hObj.Keys() {
					headers[key] = hObj.Get(key).String()
				}
			}
			if b := optsObj.Get("body"); b != nil && !goja.IsUndefined(b) {
				body = b.String()
				hasBody = true
			}
		}

		// Parse and validate the URL
		parsedURL, err := url.Parse(rawURL)
		if err != nil {
			panic(vm.ToValue(fmt.Sprintf("shisho.http.fetch: invalid URL: %v", err)))
		}
		if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
			panic(vm.ToValue("shisho.http.fetch: only http and https schemes are supported"))
		}

		// Check httpAccess capability
		if rt.manifest.Capabilities.HTTPAccess == nil {
			panic(vm.ToValue("shisho.http.fetch: plugin does not declare httpAccess capability"))
		}
		allowedDomains := rt.manifest.Capabilities.HTTPAccess.Domains

		// Validate the request domain
		if err := validateDomain(parsedURL.Host, allowedDomains); err != nil {
			panic(vm.ToValue(fmt.Sprintf("shisho.http.fetch: %v", err)))
		}

		// Build the request. Thread the hook ctx in so cancellation cancels
		// the in-flight request at the network layer — goja's vm.Interrupt
		// only fires between JS statements, not while blocked on a read.
		var bodyReader io.Reader
		if hasBody {
			bodyReader = strings.NewReader(body)
		}
		reqCtx := rt.hookCtx
		if reqCtx == nil {
			reqCtx = context.Background()
		}
		req, err := http.NewRequestWithContext(reqCtx, method, rawURL, bodyReader)
		if err != nil {
			panic(vm.ToValue(fmt.Sprintf("shisho.http.fetch: failed to create request: %v", err)))
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}

		client := newPluginHTTPClient(allowedDomains, 0)

		// Execute request
		resp, err := client.Do(req)
		if err != nil {
			panic(vm.ToValue(fmt.Sprintf("shisho.http.fetch: request failed: %v", err)))
		}
		defer resp.Body.Close()

		// Buffer the body
		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			panic(vm.ToValue(fmt.Sprintf("shisho.http.fetch: failed to read response body: %v", err)))
		}

		// Build response headers as a plain object
		respHeaders := vm.NewObject()
		for key := range resp.Header {
			respHeaders.Set(strings.ToLower(key), resp.Header.Get(key)) //nolint:errcheck
		}

		// Build the response object
		responseObj := vm.NewObject()
		responseObj.Set("ok", resp.StatusCode >= 200 && resp.StatusCode <= 299) //nolint:errcheck
		responseObj.Set("status", resp.StatusCode)                              //nolint:errcheck
		responseObj.Set("statusText", http.StatusText(resp.StatusCode))         //nolint:errcheck
		responseObj.Set("headers", respHeaders)                                 //nolint:errcheck
		responseObj.Set("text", func(_ goja.FunctionCall) goja.Value {          //nolint:errcheck
			return vm.ToValue(string(bodyBytes))
		})
		responseObj.Set("arrayBuffer", func(_ goja.FunctionCall) goja.Value { //nolint:errcheck
			return vm.ToValue(vm.NewArrayBuffer(bodyBytes))
		})
		responseObj.Set("json", func(_ goja.FunctionCall) goja.Value { //nolint:errcheck
			var result interface{}
			if err := json.Unmarshal(bodyBytes, &result); err != nil {
				panic(vm.ToValue(fmt.Sprintf("response.json(): failed to parse JSON: %v", err)))
			}
			return vm.ToValue(result)
		})

		return responseObj
	})

	return nil
}

// anyHostDomain is the httpAccess.domains entry that allows any public
// address, for plugins whose hosts come from the data they read.
const anyHostDomain = "*"

// validateDomain checks whether the given host (with optional port) is allowed
// by the plugin's declared domains list.
//
// Rules:
//   - Exact match: "example.com" only allows "example.com"
//   - Wildcard match: "*.example.com" allows "example.com", "api.example.com", "a.b.example.com"
//   - Only standard ports (80 for http, 443 for https) are allowed unless the
//     domain is listed with an explicit port (e.g., example.com:8080)
//   - "*" allows any host on any port, and pluginRoundTripper reaches a host
//     that only "*" matches at public addresses only
//   - Hosts compare in the lowercase ASCII form the dial uses
func validateDomain(host string, allowedDomains []string) error {
	if slices.Contains(allowedDomains, anyHostDomain) || matchesNamedDomain(host, allowedDomains) {
		return nil
	}
	return errors.Wrapf(errDomainNotAllowed, "domain %q", strings.ToLower(host))
}

// normalizeHostname returns hostname in the lowercase ASCII form net/http
// dials, converting a Unicode name with IDNA as net/http does. Comparing
// lowercased Unicode instead would let two names that dial different hosts
// compare equal ("İ" lowercases to "i", while IDNA keeps its dot). It
// reports false for a name IDNA rejects.
func normalizeHostname(hostname string) (string, bool) {
	for i := 0; i < len(hostname); i++ {
		if hostname[i] >= utf8.RuneSelf {
			ascii, err := idna.Lookup.ToASCII(hostname)
			if err != nil {
				return "", false
			}
			return strings.ToLower(ascii), true
		}
	}
	return strings.ToLower(hostname), true
}

// matchesNamedDomain reports whether host matches an entry of allowedDomains
// other than "*". See validateDomain for the rules.
func matchesNamedDomain(host string, allowedDomains []string) bool {
	hostname, port := splitHostPort(host)
	hostname, ok := normalizeHostname(hostname)
	if !ok {
		return false
	}

	for _, allowed := range allowedDomains {
		if allowed == anyHostDomain {
			continue
		}
		allowedHostname, allowedPort := splitHostPort(allowed)
		wildcard := strings.HasPrefix(allowedHostname, "*.")
		allowedHostname, ok = normalizeHostname(strings.TrimPrefix(allowedHostname, "*."))
		if !ok {
			continue
		}
		if wildcard {
			allowedHostname = "*." + allowedHostname
		}

		if !matchDomainPattern(hostname, allowedHostname) {
			continue
		}

		// If the allowed domain has an explicit port, the request port must match
		if allowedPort != "" {
			if port == allowedPort {
				return true
			}
			continue
		}

		// Allowed domain has no explicit port: only standard ports (or no port) are allowed
		if port == "" || port == "80" || port == "443" {
			return true
		}
	}

	return false
}

// matchDomainPattern checks if hostname matches the pattern.
//
// Patterns:
//   - "example.com" - exact match only
//   - "*.example.com" - matches "example.com", "api.example.com", "a.b.example.com"
func matchDomainPattern(hostname, pattern string) bool {
	// Check for wildcard pattern
	if strings.HasPrefix(pattern, "*.") {
		baseDomain := pattern[2:] // Remove "*." prefix

		// Match the naked domain itself
		if hostname == baseDomain {
			return true
		}

		// Match any subdomain: hostname must end with ".baseDomain"
		if strings.HasSuffix(hostname, "."+baseDomain) {
			return true
		}

		return false
	}

	// Exact match (no wildcard)
	return hostname == pattern
}

// splitHostPort splits a host string into hostname and port.
// Unlike net.SplitHostPort, this handles the case where no port is present.
func splitHostPort(host string) (hostname, port string) {
	// Handle IPv6 addresses in brackets
	if strings.HasPrefix(host, "[") {
		closeBracket := strings.LastIndex(host, "]")
		if closeBracket == -1 {
			return host, ""
		}
		if closeBracket+1 < len(host) && host[closeBracket+1] == ':' {
			return host[:closeBracket+1], host[closeBracket+2:]
		}
		return host[:closeBracket+1], ""
	}

	// For non-IPv6, check if there's a colon for port
	lastColon := strings.LastIndex(host, ":")
	if lastColon == -1 {
		return host, ""
	}
	return host[:lastColon], host[lastColon+1:]
}

// pluginTransport carries plugin requests to hosts the manifest names. Its
// dial refuses addresses no plugin needs (link-local, which includes the
// cloud metadata endpoint, and other special ranges) after DNS resolution,
// so a listed domain that resolves there, or a redirect to one, is refused.
// Hosts on the operator's network stay reachable: a plugin may name one in
// its manifest, and the admin approves that list when installing it.
var pluginTransport = safehttp.NewTransport(safehttp.IsPublicOrLocal)

// pluginPublicTransport carries plugin requests to hosts that only "*"
// matches. Its dial reaches public addresses only, so a host taken from a
// plugin's data, or a name that resolves onto the operator's network, can't
// reach a service there. It never uses a proxy: requests an environment
// proxy takes go through pluginTransport, so the proxy's own address isn't
// held to the public-only policy, and the proxy applies its own policy.
var pluginPublicTransport = func() *http.Transport {
	transport := safehttp.NewTransport(safehttp.IsPublic)
	transport.Proxy = nil
	return transport
}()

// pluginRoundTripper sends each request, every redirect hop included,
// through the transport whose address policy fits how the manifest allows
// its host: named for a host a named entry matches, public for one only "*"
// matches. Once a redirect chain has passed through a host only "*"
// matches, every later hop is public too, so a public site can't redirect a
// plugin onto a named host on the server's own network. A request the proxy
// func sends through a proxy goes through named, which keeps the proxy.
type pluginRoundTripper struct {
	allowedDomains []string
	named, public  http.RoundTripper
	proxy          func(*http.Request) (*url.URL, error)
}

func (p pluginRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := validateDomain(req.URL.Host, p.allowedDomains); err != nil {
		// RoundTrip must close the body on every path.
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, err
	}
	if p.proxy != nil {
		// A proxy error goes to the transport that would use the proxy, so
		// it surfaces as the request's error.
		if proxyURL, err := p.proxy(req); err != nil || proxyURL != nil {
			return p.named.RoundTrip(req)
		}
	}
	if matchesNamedDomain(req.URL.Host, p.allowedDomains) && !p.passedAnyHost(req) {
		return p.named.RoundTrip(req)
	}
	return p.public.RoundTrip(req)
}

// passedAnyHost reports whether an earlier hop of req's redirect chain went
// to a host only "*" matches.
func (p pluginRoundTripper) passedAnyHost(req *http.Request) bool {
	for resp := req.Response; resp != nil && resp.Request != nil; resp = resp.Request.Response {
		if !matchesNamedDomain(resp.Request.URL.Host, p.allowedDomains) {
			return true
		}
	}
	return false
}

// maxRedirects matches the limit http.Client applies when it has no
// CheckRedirect of its own. Plugin and repository requests both use it.
const maxRedirects = 10

// newPluginHTTPClient returns the client for a plugin's requests: through
// pluginRoundTripper, with every redirect hop held to the manifest's domains.
// A zero timeout leaves the request to its context, as shisho.http.fetch
// does with the hook's.
func newPluginHTTPClient(allowedDomains []string, timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: pluginRoundTripper{
			allowedDomains: allowedDomains,
			named:          pluginTransport,
			public:         pluginPublicTransport,
			proxy:          pluginTransport.Proxy,
		},
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.Errorf("stopped after %d redirects", maxRedirects)
			}
			if err := validateDomain(req.URL.Host, allowedDomains); err != nil {
				return fmt.Errorf("redirect blocked: %w", err)
			}
			return nil
		},
	}
}
