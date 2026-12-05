package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/safehttp"
	"github.com/shishobooks/shisho/pkg/version"
)

// repositoryTransport carries repository index, package, and icon fetches.
// An admin who adds a repository trusts its host, which may be a forge on
// the server's own network (ADR 0032), so private and loopback addresses
// are allowed; link-local addresses, which include cloud metadata
// endpoints, and other special ranges are refused at the dial. Tests swap it
// for one that trusts their TLS servers.
var repositoryTransport http.RoundTripper = safehttp.NewTransport(safehttp.IsPublicOrLocal)

// newRepositoryClient returns a client for repository fetches that follows
// redirects only to https:// URLs without credentials, so a download can't
// leave TLS on the way or send a username and password a redirect chose.
// Every hop dials through repositoryTransport's policy.
func newRepositoryClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: repositoryTransport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.Errorf("stopped after %d redirects", maxRedirects)
			}
			if req.URL.Scheme != "https" {
				return errors.Errorf("refused a redirect to %s://%s: only https:// is allowed", req.URL.Scheme, req.URL.Host)
			}
			if req.URL.User != nil {
				return errors.Errorf("refused a redirect to %s: it must not include a username or password", req.URL.Host)
			}
			return nil
		},
	}
}

// GitHub serves a repository's raw files and its release downloads from
// different hosts, so an index on githubRawHost may list ZIPs on
// githubReleaseHost.
const (
	githubRawHost     = "raw.githubusercontent.com"
	githubReleaseHost = "github.com"
)

// validateRepositoryURL checks a repository index URL: any https:// URL
// with a host. A URL with credentials is refused, since the stored URL is
// shown to every user who can read the plugin settings, and logged.
func validateRepositoryURL(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return errors.New("invalid repository URL: it must be an https:// URL")
	}
	if u.User != nil {
		return errors.New("invalid repository URL: it must not include a username or password")
	}
	return nil
}

// validateRepositoryDownloadURL checks a URL a repository index lists for a
// package or icon: https:// on the index's host, or on github.com for an
// index on raw.githubusercontent.com (ADR 0032). Hosts compare without case
// and with their port. The rule covers the URL the index lists, not where
// it redirects; the SHA256 covers a package's bytes.
func validateRepositoryDownloadURL(indexURL, downloadURL string) error {
	index, err := url.Parse(indexURL)
	if err != nil || index.Scheme != "https" || index.Hostname() == "" {
		return errors.WithStack(fmt.Errorf("%w: the repository URL is not an https:// URL", ErrInvalidDownloadURL))
	}
	download, err := url.Parse(downloadURL)
	if err != nil || download.Scheme != "https" || download.Hostname() == "" {
		return errors.WithStack(fmt.Errorf("%w: the download URL is not an https:// URL", ErrInvalidDownloadURL))
	}
	if download.User != nil {
		return errors.WithStack(fmt.Errorf("%w: the download URL must not include a username or password", ErrInvalidDownloadURL))
	}
	indexHost, indexOK := repositoryHost(index)
	downloadHost, downloadOK := repositoryHost(download)
	if !indexOK || !downloadOK {
		return errors.WithStack(fmt.Errorf("%w: the download URL has a host name that isn't valid", ErrInvalidDownloadURL))
	}
	if downloadHost == indexHost || (indexHost == githubRawHost && downloadHost == githubReleaseHost) {
		return nil
	}
	return errors.WithStack(fmt.Errorf("%w: the download is on %s, but the repository index is on %s, and a repository's downloads must be on its index's host",
		ErrInvalidDownloadURL, downloadHost, indexHost))
}

// repositoryHost is u's host for the same-host rule: the lowercase ASCII
// form the dial uses (normalizeHostname), with the port kept unless it is
// https's default. It reports false for a name IDNA rejects.
func repositoryHost(u *url.URL) (string, bool) {
	host, ok := normalizeHostname(u.Hostname())
	if !ok {
		return "", false
	}
	port := u.Port()
	if port == "" || port == "443" {
		return host, true
	}
	return net.JoinHostPort(host, port), true
}

// validateReleaseDate returns nil for an empty string, RFC3339, or date-only
// (YYYY-MM-DD) values. Any other non-empty value returns an error.
func validateReleaseDate(s string) error {
	if s == "" {
		return nil
	}
	if _, err := time.Parse(time.RFC3339, s); err == nil {
		return nil
	}
	if _, err := time.Parse("2006-01-02", s); err == nil {
		return nil
	}
	return errors.Errorf("invalid releaseDate %q: expected RFC3339 or YYYY-MM-DD", s)
}

// filterInvalidReleaseDates drops versions whose ReleaseDate fails validation,
// logging a warning for each dropped entry. It mutates manifest in place.
func filterInvalidReleaseDates(manifest *RepositoryManifest) {
	log := logger.New()
	for i := range manifest.Plugins {
		p := &manifest.Plugins[i]
		filtered := p.Versions[:0]
		for _, v := range p.Versions {
			if err := validateReleaseDate(v.ReleaseDate); err != nil {
				log.Warn("skipping plugin version with invalid releaseDate", logger.Data{
					"scope":        manifest.Scope,
					"plugin":       p.ID,
					"version":      v.Version,
					"release_date": v.ReleaseDate,
					"error":        err.Error(),
				})
				continue
			}
			filtered = append(filtered, v)
		}
		p.Versions = filtered
	}
}

// filterUninstallableDownloads drops versions whose download URL installs
// would refuse (not https, or on another host than the index), so Discover
// and the update check never offer them. They are logged in one line and
// listed in manifest.SkippedVersions for Sync to report and for an install
// of that exact version to explain. It mutates manifest in place.
func filterUninstallableDownloads(indexURL string, manifest *RepositoryManifest) {
	for i := range manifest.Plugins {
		p := &manifest.Plugins[i]
		filtered := p.Versions[:0]
		for _, v := range p.Versions {
			if err := validateRepositoryDownloadURL(indexURL, v.DownloadURL); err != nil {
				manifest.SkippedVersions = append(manifest.SkippedVersions, RepositorySkippedVersion{
					PluginID: p.ID,
					Version:  v.Version,
					Reason:   err.Error(),
				})
				continue
			}
			filtered = append(filtered, v)
		}
		p.Versions = filtered
	}
	if len(manifest.SkippedVersions) > 0 {
		logger.New().Warn("skipping plugin versions whose download URL can't be installed", logger.Data{
			"scope":   manifest.Scope,
			"count":   len(manifest.SkippedVersions),
			"skipped": manifest.SkippedVersions,
		})
	}
}

// skippedVersion returns the entry SkippedVersions holds for pluginID at
// version, if Shisho skipped it.
func (m *RepositoryManifest) skippedVersion(pluginID, version string) (RepositorySkippedVersion, bool) {
	for _, s := range m.SkippedVersions {
		if s.PluginID == pluginID && s.Version == version {
			return s, true
		}
	}
	return RepositorySkippedVersion{}, false
}

// RepositoryManifest is the parsed JSON from a repository URL.
type RepositoryManifest struct {
	RepositoryVersion int               `json:"repositoryVersion"`
	Scope             string            `json:"scope"`
	Name              string            `json:"name"`
	Plugins           []AvailablePlugin `json:"plugins"`
	// SkippedVersions lists the versions filterUninstallableDownloads
	// dropped. It is never part of the index.
	SkippedVersions []RepositorySkippedVersion `json:"-"`
}

// AvailablePlugin describes a plugin available for installation from a
// repository, as the repository index lists it. The HTTP response shape is
// AvailablePluginResponse in types.go.
type AvailablePlugin struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Overview    string          `json:"overview"`
	Description string          `json:"description"`
	Homepage    string          `json:"homepage"`
	ImageURL    string          `json:"imageUrl"`
	Versions    []PluginVersion `json:"versions"`
}

// PluginVersion describes a specific version of an available plugin.
type PluginVersion struct {
	Version          string `json:"version"`
	MinShishoVersion string `json:"minShishoVersion"`
	ManifestVersion  int    `json:"manifestVersion"`
	ReleaseDate      string `json:"releaseDate"`
	Changelog        string `json:"changelog"`
	DownloadURL      string `json:"downloadUrl"`
	SHA256           string `json:"sha256"`
	// ReleaseURL is an optional explicit URL for this version's release page
	// (e.g. a GitHub release, a GitLab tag page). When present, the UI renders
	// a "View release" link on the version card. When absent, no link is shown.
	// Not validated — any string URL is accepted.
	ReleaseURL   string        `json:"releaseUrl,omitempty"`
	Capabilities *Capabilities `json:"capabilities,omitempty"`
}

// FetchRepository downloads and parses a repository manifest from the given
// https:// URL.
func FetchRepository(rawURL string) (*RepositoryManifest, error) {
	if err := validateRepositoryURL(rawURL); err != nil {
		return nil, err
	}

	client := newRepositoryClient(30 * time.Second)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create request for repository manifest")
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.Wrap(redactURLError(err), "failed to fetch repository manifest")
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, errors.Errorf("failed to fetch repository manifest: HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read repository manifest response")
	}

	var manifest RepositoryManifest
	if err := json.Unmarshal(body, &manifest); err != nil {
		if looksLikeWebPage(resp.Header.Get("Content-Type"), body) {
			return nil, errors.New("the repository index came back as a web page, not JSON; check that the URL is the raw file and that it loads without signing in")
		}
		return nil, errors.Wrap(err, "failed to parse repository manifest JSON")
	}

	if manifest.RepositoryVersion != 1 {
		return nil, errors.Errorf("unsupported repositoryVersion %d (only version 1 is supported)", manifest.RepositoryVersion)
	}

	filterInvalidReleaseDates(&manifest)
	filterUninstallableDownloads(rawURL, &manifest)

	return &manifest, nil
}

// looksLikeWebPage reports whether a response that isn't valid JSON is an
// HTML page, such as a forge's sign-in page or the page around a file
// rather than its raw contents.
func looksLikeWebPage(contentType string, body []byte) bool {
	mediaType, _, _ := mime.ParseMediaType(contentType)
	return mediaType == "text/html" || bytes.HasPrefix(bytes.TrimSpace(body), []byte("<"))
}

// FilterCompatibleVersions returns only versions with a manifestVersion
// supported by this Shisho release.
func FilterCompatibleVersions(versions []PluginVersion) []PluginVersion {
	var compatible []PluginVersion
	for _, v := range versions {
		for _, supported := range SupportedManifestVersions {
			if v.ManifestVersion == supported {
				compatible = append(compatible, v)
				break
			}
		}
	}
	return compatible
}

// AnnotatedPluginVersion extends PluginVersion with a compatibility flag.
type AnnotatedPluginVersion struct {
	PluginVersion `tstype:",extends"`
	Compatible    bool `json:"compatible"`
}

// AnnotateVersionCompatibility annotates each version with whether it is
// compatible with the running Shisho version based on minShishoVersion.
func AnnotateVersionCompatibility(versions []PluginVersion) []AnnotatedPluginVersion {
	result := make([]AnnotatedPluginVersion, len(versions))
	for i, v := range versions {
		result[i] = AnnotatedPluginVersion{
			PluginVersion: v,
			Compatible:    version.IsCompatible(v.MinShishoVersion),
		}
	}
	return result
}

// FilterVersionCompatibleVersions returns only versions whose minShishoVersion
// is satisfied by the running Shisho version.
func FilterVersionCompatibleVersions(versions []PluginVersion) []PluginVersion {
	var compatible []PluginVersion
	for _, v := range versions {
		if version.IsCompatible(v.MinShishoVersion) {
			compatible = append(compatible, v)
		}
	}
	return compatible
}
