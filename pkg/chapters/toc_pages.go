package chapters

import (
	"math"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/httputil"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/tocpage"
)

// parseTOCPages turns a File's table of contents pages into chapter rows for the
// client to review. It saves nothing: the client applies the rows it keeps
// through the chapter editor's own save.
func (h *handler) parseTOCPages(c echo.Context) error {
	ctx := c.Request().Context()

	fileID, err := httputil.ParamID(c, "id", "File")
	if err != nil {
		return err
	}

	var payload ParseTOCPagesPayload
	if err := c.Bind(&payload); err != nil {
		return errors.WithStack(err)
	}

	file, err := h.bookService.RetrieveFile(ctx, books.RetrieveFileOptions{ID: &fileID})
	if err != nil {
		return errors.WithStack(err)
	}
	if err := auth.RequireLibraryAccessFor(c, file.LibraryID); err != nil {
		return err
	}

	if !models.IsPageBasedFileType(file.FileType) {
		return errcodes.InvalidState("Only CBZ and PDF files have table of contents pages.")
	}
	if file.PageCount == nil {
		return errcodes.InvalidState("This file's pages haven't been counted.")
	}
	for i, page := range payload.Pages {
		if *page.Page >= *file.PageCount {
			return errcodes.ValidationError("A table of contents page is past the file's last page.")
		}
		if i > 0 && *page.Page != *payload.Pages[i-1].Page+1 {
			return errcodes.ValidationError("Table of contents pages must be consecutive and in the file's order.")
		}
	}

	return errors.WithStack(c.JSON(http.StatusOK, buildTOCPagesResponse(payload.Pages)))
}

func buildTOCPagesResponse(pages []TOCPageInput) ParseTOCPagesResponse {
	results := make([]TOCPageResult, 0, len(pages))
	var ordered [][]string
	for _, page := range pages {
		if page.Lines == nil {
			results = append(results, TOCPageResult{Page: *page.Page, Source: TOCPageSourceNeedsRecognition})
			continue
		}
		results = append(results, TOCPageResult{Page: *page.Page, Source: TOCPageSourceClient})
		lines := make([]tocpage.Line, 0, len(page.Lines))
		for _, l := range page.Lines {
			lines = append(lines, tocpage.Line{Text: l.Text, Box: tocpage.Box{
				Left:   math.Min(l.Box.Left, l.Box.Right),
				Top:    math.Min(l.Box.Top, l.Box.Bottom),
				Right:  math.Max(l.Box.Left, l.Box.Right),
				Bottom: math.Max(l.Box.Top, l.Box.Bottom),
			}})
		}
		ordered = append(ordered, tocpage.Order(lines))
	}

	parsed := tocpage.Parse(ordered)
	offset := tocpage.StartingOffset(parsed, *pages[len(pages)-1].Page)
	rows := make([]TOCPageRow, 0, len(parsed))
	for _, p := range parsed {
		rows = append(rows, buildTOCPageRow(p, offset))
	}

	return ParseTOCPagesResponse{
		Pages:            results,
		Rows:             rows,
		PageOffset:       offset,
		PageOffsetSource: TOCPageOffsetSourceAfterTOCPages,
	}
}

func buildTOCPageRow(p tocpage.Row, offset int) TOCPageRow {
	row := TOCPageRow{
		Title:             p.Title,
		PrintedPageNumber: p.Number,
		Checked:           p.Number != nil,
		Flags:             []TOCPageRowFlag{},
	}
	if p.TitleCase != "" {
		row.TitleCase = &p.TitleCase
	}
	if p.PrintedPage != "" {
		row.PrintedPage = &p.PrintedPage
	}
	if p.Number != nil {
		if start := *p.Number + offset; start >= 0 {
			row.StartPage = &start
		}
	}
	if p.NoPage {
		row.Flags = append(row.Flags, TOCPageRowFlagNoPage)
	}
	if p.Roman {
		row.Flags = append(row.Flags, TOCPageRowFlagRomanNumeral)
	}
	if p.GoesBackward {
		row.Flags = append(row.Flags, TOCPageRowFlagGoesBackward)
	}
	if p.Corrected {
		row.Flags = append(row.Flags, TOCPageRowFlagCorrectedDigits)
	}
	return row
}
