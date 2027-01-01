package plugins

import (
	"context"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
)

// searchMetadata runs search() across all enricher plugins available for manual invocation
// and returns aggregated results.
func (h *handler) searchMetadata(c echo.Context) error {
	ctx := c.Request().Context()

	var payload PluginSearchPayload
	if err := c.Bind(&payload); err != nil {
		return errors.WithStack(err)
	}

	// Only RegisterIdentifyRoutes registers this handler, and it always sets
	// the enrich dependencies, so their absence is a server fault.
	if h.enrich == nil || h.enrich.nameResolver == nil {
		return errors.New("search dependencies not available")
	}

	// Look up the book with relations first (needed for library access check
	// and libraryID). The store returns a 404 for a missing book.
	book, err := h.enrich.bookStore.RetrieveBook(ctx, payload.BookID)
	if err != nil {
		return errors.WithStack(err)
	}

	// Check library access
	if err := auth.RequireLibraryAccessFor(c, book.LibraryID); err != nil {
		return err
	}

	// Select the target file. resolveTargetFile prefers an explicitly pinned
	// FileID, otherwise falls back to the first FileRoleMain. Supplements
	// never represent the book, so feeding their hints to enrichers (or
	// scoping the read-only sandbox to a supplement's path) would mislead
	// enrichment for books like an M4B + supplement-PDF where the supplement
	// could land first in book.Files.
	targetFile := resolveTargetFile(book.Files, payload.FileID)

	response, err := h.search(ctx, book.LibraryID, IdentifySearch{
		Query:       payload.Query,
		Author:      payload.Author,
		Identifiers: payload.Identifiers,
	}, targetFile)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, response)
}

// IdentifySearch is what Identify searches the metadata plugins for.
type IdentifySearch struct {
	Query       string
	Author      string
	Identifiers []mediafile.ParsedIdentifier
}

// search runs search() across the enricher plugins a Library has for
// manual invocation, with targetFile's hints when there is one, and
// aggregates the results.
func (h *handler) search(ctx context.Context, libraryID int, params IdentifySearch, targetFile *models.File) (*PluginSearchResponse, error) {
	runtimes, err := h.manager.GetManualRuntimes(ctx, models.PluginHookMetadataEnricher, libraryID)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if len(runtimes) == 0 {
		return &PluginSearchResponse{Results: []EnrichSearchResult{}}, nil
	}

	// Build flat search context from payload
	searchCtx := map[string]interface{}{
		"query": params.Query,
	}
	if params.Author != "" {
		searchCtx["author"] = params.Author
	}
	if len(params.Identifiers) > 0 {
		ids := make([]map[string]interface{}, len(params.Identifiers))
		for i, id := range params.Identifiers {
			ids[i] = map[string]interface{}{
				"type":  id.Type,
				"value": id.Value,
			}
		}
		searchCtx["identifiers"] = ids
	}

	// Add file hints from the target file (non-modifiable context)
	var fileType string
	var readablePaths []string
	if targetFile != nil {
		fileType = targetFile.FileType
		var fileCtx map[string]interface{}
		fileCtx, readablePaths = EnricherFileContext(targetFile)
		searchCtx["file"] = fileCtx
	}

	log := logger.FromContext(ctx)
	runSearch := func(ctx context.Context, rt *Runtime) (*SearchResponse, error) {
		return h.manager.RunMetadataSearch(ctx, rt, searchCtx, readablePaths...)
	}
	disabledFields := func(ctx context.Context, rt *Runtime) []string {
		manifest := rt.Manifest()
		if manifest.Capabilities.MetadataEnricher == nil {
			return nil
		}
		declaredFields := manifest.Capabilities.MetadataEnricher.Fields
		effectiveSettings, fErr := h.service.GetEffectiveFieldSettings(ctx, libraryID, rt.Scope(), rt.PluginID(), declaredFields)
		if fErr != nil {
			return nil
		}
		var out []string
		for field, enabled := range effectiveSettings {
			if !enabled {
				out = append(out, field)
			}
		}
		return out
	}

	response := aggregateEnricherSearches(ctx, runtimes, fileType, runSearch, disabledFields, log)
	canonicalizeSearchResultIdentifiers(response.Results)
	h.setScanThresholds(ctx, libraryID, response.Results, log)
	if err := canonicalizeSearchResultNames(ctx, h.enrich.nameResolver, libraryID, response.Results); err != nil {
		return nil, err
	}
	return &response, nil
}

// setScanThresholds gives each result the confidence threshold scans apply to
// its plugin in the library, leaving it out for plugins scans don't run there.
func (h *handler) setScanThresholds(ctx context.Context, libraryID int, results []EnrichSearchResult, log logger.Logger) {
	automatic, err := h.manager.GetOrderedRuntimes(ctx, models.PluginHookMetadataEnricher, libraryID)
	if err != nil {
		if ctx.Err() == nil {
			log.Warn("could not load the plugin order for confidence thresholds", logger.Data{"error": err.Error()})
		}
		return
	}
	applyScanThresholds(ctx, automatic, h.service.GetPlugin, h.enrich.defaultConfidenceThreshold, results, log)
}

// applyScanThresholds sets each result's threshold from the plugins scans run
// (automatic), the plugin's own or the server's. The threshold only explains
// the results, so a failed lookup leaves it out rather than failing the
// search, and so does a plugin uninstalled since the search began. A search
// the client gave up on (a newer one replaced it) stops quietly.
func applyScanThresholds[T enricherRuntime](
	ctx context.Context,
	automatic []T,
	getPlugin func(ctx context.Context, scope, id string) (*models.Plugin, error),
	serverDefault float64,
	results []EnrichSearchResult,
	log logger.Logger,
) {
	thresholds := make(map[string]float64, len(automatic))
	for _, rt := range automatic {
		if ctx.Err() != nil {
			return
		}
		plugin, err := getPlugin(ctx, rt.Scope(), rt.PluginID())
		if err != nil {
			if ctx.Err() == nil {
				log.Warn("could not load a plugin's confidence threshold", LogData(rt.Scope(), rt.PluginID(), logger.Data{"error": err.Error()}))
			}
			continue
		}
		if plugin == nil {
			continue
		}
		thresholds[pluginKey(rt.Scope(), rt.PluginID())] = EffectiveConfidenceThreshold(plugin.ConfidenceThreshold, serverDefault)
	}
	for i := range results {
		if t, ok := thresholds[pluginKey(results[i].PluginScope, results[i].PluginID)]; ok {
			results[i].ConfidenceThreshold = &t
		}
	}
}

// enricherRuntime is the subset of *Runtime that aggregateEnricherSearches
// needs. It exists so the aggregation loop can be unit-tested with a fake
// runtime instead of a full Goja VM.
type enricherRuntime interface {
	Scope() string
	PluginID() string
	Manifest() *Manifest
}

// aggregateEnricherSearches runs each enricher's search() hook in order and
// aggregates the results, per-plugin errors, and file-type skips.
//
// Results are ranked by confidence, highest first, across all plugins. The
// sort is stable, so equal scores keep plugin and provider order, and results
// without a score go last.
//
// It checks the request context for cancellation before invoking each plugin
// and stops early when the client has gone away, since there is no point
// fanning out to the remaining plugins (and their outbound API calls) for a
// search the client has already superseded. A per-plugin failure that is
// itself caused by client cancellation (context.Canceled) is dropped rather
// than reported as a plugin failure or logged as a warning; a genuine
// per-plugin timeout (context.DeadlineExceeded) is still reported.
func aggregateEnricherSearches[T enricherRuntime](
	ctx context.Context,
	runtimes []T,
	fileType string,
	runSearch func(context.Context, T) (*SearchResponse, error),
	disabledFields func(context.Context, T) []string,
	log logger.Logger,
) PluginSearchResponse {
	response := PluginSearchResponse{Results: []EnrichSearchResult{}, TotalPlugins: len(runtimes)}
	for _, rt := range runtimes {
		// Stop early if the client has cancelled the request. Continuing would
		// fan out to plugins (and their external APIs) for a superseded search.
		if ctx.Err() != nil {
			break
		}

		manifest := rt.Manifest()
		provider := PluginSearchProvider{PluginScope: rt.Scope(), PluginID: rt.PluginID(), PluginName: manifest.Name}
		// Skip plugins that don't handle this file type.
		if fileType != "" {
			enricherCap := manifest.Capabilities.MetadataEnricher
			if enricherCap == nil {
				continue
			}
			if !enricherCap.HandlesFileType(fileType) {
				response.SkippedPlugins = append(response.SkippedPlugins, provider)
				continue
			}
		}

		resp, sErr := runSearch(ctx, rt)
		if sErr != nil {
			// Don't report a per-plugin failure that's just the client
			// cancelling the request, since it's not a plugin malfunction, and
			// logging it would be noise. A genuine deadline timeout is a real
			// failure and is still reported.
			if errors.Is(sErr, context.Canceled) {
				continue
			}
			log.Warn("enricher search failed", LogData(rt.Scope(), rt.PluginID(), logger.Data{
				"error": sErr.Error(),
			}))
			response.Errors = append(response.Errors, PluginSearchError{
				PluginScope: rt.Scope(),
				PluginID:    rt.PluginID(),
				PluginName:  manifest.Name,
				Message:     sErr.Error(),
			})
			continue
		}
		response.SearchedPlugins = append(response.SearchedPlugins, provider)
		if resp == nil {
			continue
		}

		df := disabledFields(ctx, rt)
		// A cover applying the result couldn't download isn't offered,
		// logged once a search for the plugin rather than for each result.
		dropped := 0
		var reason error
		for _, md := range resp.Results {
			if md.CoverURL != "" {
				if err := checkCoverURL(md.CoverURL, manifest.HTTPDomains()); err != nil {
					if dropped == 0 {
						reason = errors.Wrapf(err, "%s", redactURL(md.CoverURL))
					}
					dropped++
					md.CoverURL = ""
				}
			}
			response.Results = append(response.Results, EnrichSearchResult{
				ParsedMetadata: md,
				PluginScope:    md.PluginScope,
				PluginID:       md.PluginID,
				PluginName:     manifest.Name,
				DisabledFields: df,
			})
		}
		if dropped > 0 {
			log.Warn("dropped the cover URLs of search results the plugin can't download", LogData(rt.Scope(), rt.PluginID(), logger.Data{"count": dropped, "first": reason.Error()}))
		}
	}
	mediafile.SortByConfidence(response.Results, func(r EnrichSearchResult) *float64 { return r.Confidence })
	return response
}

// checkCoverURL reports why DownloadCoverFromURL would refuse a cover URL
// before fetching it: one that isn't http or https, or whose host isn't in
// the plugin's httpAccess.domains.
func checkCoverURL(rawURL string, allowedDomains []string) error {
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		// The error repeats the URL, which can carry a token.
		return errors.Wrap(redactURLError(err), "failed to parse cover URL")
	}
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return errors.Errorf("cover URL uses unsupported scheme %q", parsedURL.Scheme)
	}
	return errors.Wrap(validateDomain(parsedURL.Host, allowedDomains), "cover URL domain not in plugin's httpAccess.domains")
}

// coverRequestError says why a cover request failed without quoting a URL.
// The client's errors can hold a redirect's Location header whole, token and
// all, where redactURLError can't reach it.
func coverRequestError(err error) string {
	var netErr net.Error
	var dnsErr *net.DNSError
	var opErr *net.OpError
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, errDomainNotAllowed):
		return errDomainNotAllowed.Error()
	case errors.As(err, &netErr) && netErr.Timeout():
		return "timed out"
	case errors.As(err, &dnsErr):
		return "DNS lookup failed"
	case errors.As(err, &opErr):
		return opErr.Op + " failed"
	default:
		return "request failed"
	}
}

// DownloadCoverFromURL fetches a cover image from a URL and populates md.CoverData and md.CoverMimeType.
// Returns true if the download succeeded, false otherwise. Skips if CoverData is already set (precedence rule).
// The URL's domain (and any redirect domains) must be in the plugin's httpAccess.domains allowlist,
// and the download never reaches a link-local or other special address (newPluginHTTPClient).
func DownloadCoverFromURL(ctx context.Context, md *mediafile.ParsedMetadata, allowedDomains []string, log logger.Logger) bool {
	if len(md.CoverData) > 0 || md.CoverURL == "" {
		return false
	}
	// Logged without the credentials, query, or fragment a token can be in.
	logURL := redactURL(md.CoverURL)

	if err := checkCoverURL(md.CoverURL, allowedDomains); err != nil {
		log.Warn("cover URL can't be downloaded", logger.Data{"url": logURL, "error": err.Error()})
		return false
	}

	client := newPluginHTTPClient(allowedDomains, 30*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, md.CoverURL, nil)
	if err != nil {
		log.Warn("failed to create cover download request", logger.Data{"url": logURL, "error": coverRequestError(err)})
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		log.Warn("failed to download cover from URL", logger.Data{"url": logURL, "error": coverRequestError(err)})
		return false
	}
	defer resp.Body.Close()

	// Keep only the media type: "image/jpeg; charset=utf-8" must be stored
	// and normalized as "image/jpeg", otherwise the JPEG would be
	// re-encoded as PNG.
	contentType := resp.Header.Get("Content-Type")
	if mediaType, _, err := mime.ParseMediaType(contentType); err == nil {
		contentType = mediaType
	}
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(contentType, "image/") {
		log.Warn("cover URL returned non-image response", logger.Data{
			"url":          logURL,
			"status":       resp.StatusCode,
			"content_type": contentType,
		})
		return false
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024)) // 10 MB max
	if err != nil {
		log.Warn("failed to read cover response body", logger.Data{"url": logURL, "error": err.Error()})
		return false
	}

	md.CoverData = body
	md.CoverMimeType = contentType
	return true
}
