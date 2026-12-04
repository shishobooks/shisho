package chapters

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/httputil"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/sidecar"
	"github.com/shishobooks/shisho/pkg/spreads"
)

type handler struct {
	chapterService *Service
	bookService    *books.Service
	spreads        *spreads.Finder
}

func (h *handler) list(c echo.Context) error {
	ctx := c.Request().Context()

	fileID, err := httputil.ParamID(c, "id", "File")
	if err != nil {
		return err
	}

	// Verify file exists and check access
	file, err := h.bookService.RetrieveFile(ctx, books.RetrieveFileOptions{ID: &fileID})
	if err != nil {
		return errors.WithStack(err)
	}

	if err := auth.RequireLibraryAccessFor(c, file.LibraryID); err != nil {
		return err
	}

	chapters, err := h.chapterService.ListChapters(ctx, fileID)
	if err != nil {
		return errors.WithStack(err)
	}

	return errors.WithStack(c.JSON(http.StatusOK, chapters))
}

func (h *handler) replace(c echo.Context) error {
	ctx := c.Request().Context()

	fileID, err := httputil.ParamID(c, "id", "File")
	if err != nil {
		return err
	}

	// Bind payload
	var payload ReplaceChaptersPayload
	if err := c.Bind(&payload); err != nil {
		return errors.WithStack(err)
	}

	// Verify file exists and check access
	file, err := h.bookService.RetrieveFile(ctx, books.RetrieveFileOptions{ID: &fileID})
	if err != nil {
		return errors.WithStack(err)
	}

	if err := auth.RequireLibraryAccessFor(c, file.LibraryID); err != nil {
		return err
	}

	// Validate chapters based on file type
	if err := validateChapters(file, payload.Chapters); err != nil {
		return err
	}

	// Convert input to ParsedChapter
	chapters := convertInputToChapters(payload.Chapters)

	// Replace chapters, recorded as a manual edit like every other edited
	// field, so a scan in scan mode does not put the file's own chapters
	// back over them.
	if err := h.chapterService.ReplaceChaptersWithSource(ctx, fileID, chapters, models.DataSourceManual); err != nil {
		return errors.WithStack(err)
	}

	// Recompute reviewed state — chapters are a configurable audio_field
	h.bookService.RecomputeReviewedForFile(ctx, fileID)

	// Return updated chapters
	updatedChapters, err := h.chapterService.ListChapters(ctx, fileID)
	if err != nil {
		return errors.WithStack(err)
	}

	// Write sidecar file with updated chapters. Best effort: the chapters
	// are saved, so a failure is logged rather than failing the request.
	log := logger.FromContext(ctx)
	fileWithRelations, err := h.bookService.RetrieveFileWithRelations(ctx, fileID)
	if err != nil {
		log.Warn("failed to load file for sidecar", logger.Data{"file_id": fileID, "error": err.Error()})
	} else if err := sidecar.WriteFileSidecarWithChapters(fileWithRelations, updatedChapters); err != nil {
		log.Warn("failed to write file sidecar", logger.Data{"file_id": fileID, "error": err.Error()})
	}

	return errors.WithStack(c.JSON(http.StatusOK, updatedChapters))
}

// validateChapters validates chapter data against file constraints. Its
// messages reach the reader as they are, so they name the chapter and show
// pages and times the way the chapter editor does.
func validateChapters(file *models.File, chapters []ChapterInput) error {
	for _, ch := range chapters {
		if ch.StartPage != nil && *ch.StartPage < 0 {
			return errcodes.ValidationError(chapterName(ch) + " starts before the first page.")
		}
		if ch.StartPage != nil && file.PageCount != nil {
			if *ch.StartPage >= *file.PageCount {
				// Pages are 0-indexed here and 1-indexed on screen. As a
				// uint64, adding one can't overflow.
				page := uint64(*ch.StartPage) + 1 //nolint:gosec // at least page_count here, so never negative
				return errcodes.ValidationError(fmt.Sprintf(
					"%s starts on page %d, but the file ends on page %d.",
					chapterName(ch), page, *file.PageCount,
				))
			}
		}
		if ch.StartTimestampMs != nil && file.AudiobookDurationSeconds != nil {
			maxMs := int64(*file.AudiobookDurationSeconds * 1000)
			if *ch.StartTimestampMs > maxMs {
				return errcodes.ValidationError(fmt.Sprintf(
					"%s starts at %s, but the file ends at %s.",
					chapterName(ch), formatTimestamp(*ch.StartTimestampMs), formatTimestamp(maxMs),
				))
			}
		}

		// Validate children recursively
		if len(ch.Children) > 0 {
			if err := validateChapters(file, ch.Children); err != nil {
				return err
			}
		}
	}
	return nil
}

// chapterName is how a validation message names a chapter: its title in
// quotes, or a description when it has none.
func chapterName(ch ChapterInput) string {
	if strings.TrimSpace(ch.Title) == "" {
		return "A chapter with no title"
	}
	return `"` + ch.Title + `"`
}

// formatTimestamp is the web app's formatTimestamp, which the chapter editor
// shows: "01:05:42.491".
func formatTimestamp(ms int64) string {
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms%3600000/60000, ms%60000/1000, ms%1000)
}

// convertInputToChapters converts ChapterInput slice to ParsedChapter slice.
func convertInputToChapters(inputs []ChapterInput) []mediafile.ParsedChapter {
	chapters := make([]mediafile.ParsedChapter, 0, len(inputs))
	for _, in := range inputs {
		ch := mediafile.ParsedChapter{
			Title:            in.Title,
			StartPage:        in.StartPage,
			StartTimestampMs: in.StartTimestampMs,
			Href:             in.Href,
		}
		if len(in.Children) > 0 {
			ch.Children = convertInputToChapters(in.Children)
		}
		chapters = append(chapters, ch)
	}
	return chapters
}
