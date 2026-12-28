package plugins

import (
	"context"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/covers"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/orphanguard"
	"github.com/shishobooks/shisho/pkg/search"
)

func (h *handler) applyMetadata(c echo.Context) error {
	if h.enrich == nil {
		return errors.New("enrichment dependencies not available")
	}

	var payload PluginApplyPayload
	if err := c.Bind(&payload); err != nil {
		return errors.WithStack(err)
	}

	if err := validateSourceIntents(&payload); err != nil {
		return err
	}
	if err := validateIdentifierTypes(payload.Fields); err != nil {
		return err
	}

	ctx := c.Request().Context()

	// Look up book with all relations
	book, err := h.enrich.bookStore.RetrieveBook(ctx, payload.BookID)
	if err != nil {
		return errors.WithStack(err)
	}

	// Library access check
	if err := auth.RequireLibraryAccessFor(c, book.LibraryID); err != nil {
		return err
	}

	updatedBook, warnings, err := h.apply(ctx, book, payload)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, PluginApplyResponse{Book: *updatedBook, Warnings: warnings})
}

// apply applies payload's chosen fields to book, which the caller loaded
// with its relations, and returns it as it is now with the warnings the
// user should see.
func (h *handler) apply(ctx context.Context, book *models.Book, payload PluginApplyPayload) (*models.Book, []string, error) {
	log := logger.FromContext(ctx)
	// A cleanup running meanwhile, as after a Scan or a delete, would
	// otherwise delete what the apply just created before it's linked.
	ctx, end := orphanguard.Begin(ctx, h.db)
	defer end()

	if title, ok := payload.Fields["title"].(string); ok && strings.TrimSpace(title) == "" {
		return nil, nil, errcodes.ValidationError("Title cannot be blank")
	}

	// Look up plugin runtime (for httpAccess domain validation on cover download)
	rt := h.manager.GetRuntime(payload.PluginScope, payload.PluginID)
	if rt == nil {
		return nil, nil, errcodes.NotFound("Plugin")
	}

	// Resolve target file. When the caller doesn't pin a specific FileID,
	// resolveTargetFile falls back to the first FileRoleMain — supplements
	// never represent the book, so applying enriched book-level metadata
	// to a supplement (whose Name is e.g. "Supplement.pdf") would be wrong.
	targetFile := resolveTargetFile(book.Files, payload.FileID)
	if payload.FileID != nil && targetFile == nil {
		return nil, nil, errcodes.NotFound("File")
	}

	// Convert fields map to ParsedMetadata
	md := convertFieldsToMetadata(payload.Fields)

	// Build apply-path overrides from valid selected fields and explicit
	// top-level file-name fields. A pointer to an empty or whitespace-only
	// file name is an intentional clear; an omitted pointer leaves it untouched.
	overrides := convertFieldsToOverrides(payload.Fields, md)
	if payload.FileName != nil {
		fileName := strings.TrimSpace(*payload.FileName)
		if overrides == nil {
			overrides = &ApplyOverrides{}
		}
		overrides.FileName = &fileName
	}

	if len(payload.Sources) > 0 {
		if overrides == nil {
			overrides = &ApplyOverrides{}
		}
		overrides.Intents = payload.Sources
	}

	// Extract multi-series entries from fields (array format from identify
	// form). A malformed Series Number group rejects the whole apply before
	// any field is persisted.
	seriesEntries, err := extractSeriesEntries(payload.Fields)
	if err != nil {
		return nil, nil, err
	}
	if seriesEntries != nil {
		if overrides == nil {
			overrides = &ApplyOverrides{}
		}
		overrides.SeriesEntries = seriesEntries
	}

	// Download cover if cover_url set. A failed download is not fatal to the
	// apply, but the user chose that cover, so the response must say it was
	// not applied.
	warnings := []string{}
	if md.CoverURL != "" {
		manifest := rt.Manifest()
		var allowedDomains []string
		if manifest.Capabilities.HTTPAccess != nil {
			allowedDomains = manifest.Capabilities.HTTPAccess.Domains
		}
		if !DownloadCoverFromURL(ctx, md, allowedDomains, log) {
			warnings = append(warnings, coverWarning("the cover could not be downloaded"))
		}
	}

	// The apply can change the title, authors, series, narrators, and file
	// paths, and organizing below moves the files after they are persisted.
	// Collect the series the book is in before relinking, and reindex after
	// everything, including when a later write fails after earlier ones
	// committed.
	if h.enrich.searchIndexer != nil {
		affected := h.enrich.searchIndexer.CollectAffected(ctx, search.Affected{BookIDs: []int{book.ID}})
		defer h.enrich.searchIndexer.ReindexAffected(ctx, affected)
	}

	// Persist metadata (no field filtering — user already selected fields)
	persistWarnings, err := h.persistMetadata(ctx, book, targetFile, md, payload.PluginScope, payload.PluginID, overrides, log)
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to apply metadata")
	}
	warnings = append(warnings, persistWarnings...)

	// Organize files after path-affecting updates and clears. Presence matters
	// for authors, file Name, and series because empty selected values remove
	// metadata that may already be represented in an organized path.
	hasFileName := overrides != nil && overrides.FileName != nil
	hasSeriesEntries := overrides != nil && overrides.SeriesEntries != nil
	hasAudiobookNarrators := targetFile != nil && models.IsAudiobookFileType(targetFile.FileType) && applyFieldSelected(overrides, "narrators")
	if strings.TrimSpace(md.Title) != "" || applyFieldSelected(overrides, "authors") || hasAudiobookNarrators || strings.TrimSpace(md.Series) != "" || hasFileName || hasSeriesEntries {
		freshBook, err := h.enrich.bookStore.RetrieveBook(ctx, payload.BookID)
		if err != nil {
			log.Warn("failed to retrieve book for file organization", logger.Data{"book_id": payload.BookID, "error": err.Error()})
		} else {
			if orgErr := h.enrich.bookStore.OrganizeBookFiles(ctx, freshBook); orgErr != nil {
				log.Warn("failed to organize book files after metadata apply", logger.Data{"book_id": book.ID, "error": orgErr.Error()})
			}
		}
	}

	// Reload and return updated book with the same cover cache key GET
	// /books/:id computes, so a consumer of this body never builds a stale
	// cover URL.
	updatedBook, err := h.enrich.bookStore.RetrieveBook(ctx, payload.BookID)
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to reload book")
	}
	aspectRatio := ""
	if updatedBook.Library != nil {
		aspectRatio = updatedBook.Library.CoverAspectRatio
	}
	updatedBook.CoverCacheKey = covers.CacheKey(updatedBook.Files, aspectRatio)

	return updatedBook, warnings, nil
}
