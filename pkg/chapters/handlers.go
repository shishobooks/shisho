package chapters

import (
	"net/http"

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

// validateChapters validates chapter data against file constraints.
func validateChapters(file *models.File, chapters []ChapterInput) error {
	for _, ch := range chapters {
		if ch.StartPage != nil && *ch.StartPage < 0 {
			return errcodes.ValidationError("start_page must not be negative")
		}
		if ch.StartPage != nil && file.PageCount != nil {
			if *ch.StartPage >= *file.PageCount {
				return errcodes.ValidationError("start_page must be less than page_count")
			}
		}
		if ch.StartTimestampMs != nil && file.AudiobookDurationSeconds != nil {
			maxMs := int64(*file.AudiobookDurationSeconds * 1000)
			if *ch.StartTimestampMs > maxMs {
				return errcodes.ValidationError("start_timestamp_ms exceeds file duration")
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
