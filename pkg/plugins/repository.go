package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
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

// maxRepositoryRedirects matches the limit http.Client applies when it has
// no CheckRedirect of its own.
const maxRepositoryRedirects = 10

// newRepositoryClient returns a client for repository fetches that follows
// redirects only to https:// URLs, so a download can't leave TLS on the way.
// Every hop dials through repositoryTransport's policy.
func newRepositoryClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: repositoryTransport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRepositoryRedirects {
				return errors.Errorf("stopped after %d redirects", maxRepositoryRedirects)
			}
			if req.URL.Scheme != "https" {
				return errors.Errorf("refused a redirect to %s://%s: only https:// is allowed", req.URL.Scheme, req.URL.Host)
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
// with a host.
func validateRepositoryURL(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return errors.Errorf("invalid repository URL %q: it must be an https:// URL", rawURL)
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
		return errors.WithStack(fmt.Errorf("%w: the repository URL %q is not an https:// URL", ErrInvalidDownloadURL, indexURL))
	}
	download, err := url.Parse(downloadURL)
	if err != nil || download.Scheme != "https" || download.Hostname() == "" {
		return errors.WithStack(fmt.Errorf("%w: %q is not an https:// URL", ErrInvalidDownloadURL, downloadURL))
	}
	indexHost, downloadHost := repositoryHost(index), repositoryHost(download)
	if downloadHost == indexHost || (indexHost == githubRawHost && downloadHost == githubReleaseHost) {
		return nil
	}
	return errors.WithStack(fmt.Errorf("%w: the download is on %s, but the repository index is on %s, and a repository's downloads must be on its index's host",
		ErrInvalidDownloadURL, downloadHost, indexHost))
}

// repositoryHost is u's host for the same-host rule: lowercase, with the
// port kept unless it is https's default.
func repositoryHost(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" || port == "443" {
		return host
	}
	return net.JoinHostPort(host, port)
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

// RepositoryManifest is the parsed JSON from a repository URL.
type RepositoryManifest struct {
	RepositoryVersion int               `json:"repositoryVersion"`
	Scope             string            `json:"scope"`
	Name              string            `json:"name"`
	Plugins           []AvailablePlugin `json:"plugins"`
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
		return nil, errors.Wrap(err, "failed to fetch repository manifest")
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
		return nil, errors.Wrap(err, "failed to parse repository manifest JSON")
	}

	if manifest.RepositoryVersion != 1 {
		return nil, errors.Errorf("unsupported repositoryVersion %d (only version 1 is supported)", manifest.RepositoryVersion)
	}

	filterInvalidReleaseDates(&manifest)

	return &manifest, nil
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
