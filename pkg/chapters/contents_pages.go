package chapters

import (
	"math"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/contentspage"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/httputil"
	"github.com/shishobooks/shisho/pkg/models"
)

// parseContentsPages turns a File's Contents pages into chapter rows for the
// client to review. It saves nothing: the client applies the rows it keeps
// through the chapter editor's own save.
func (h *handler) parseContentsPages(c echo.Context) error {
	ctx := c.Request().Context()

	fileID, err := httputil.ParamID(c, "id", "File")
	if err != nil {
		return err
	}

	var payload ParseContentsPagesPayload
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
		return errcodes.InvalidState("Only CBZ and PDF files have Contents pages.")
	}
	if file.PageCount == nil {
		return errcodes.InvalidState("This file's pages haven't been counted.")
	}
	for i, page := range payload.Pages {
		if *page.Page >= *file.PageCount {
			return errcodes.ValidationError("A Contents page is past the file's last page.")
		}
		if i > 0 && *page.Page != *payload.Pages[i-1].Page+1 {
			return errcodes.ValidationError("Contents pages must be consecutive and in the file's order.")
		}
	}

	return errors.WithStack(c.JSON(http.StatusOK, buildContentsPagesResponse(payload.Pages)))
}

func buildContentsPagesResponse(pages []ContentsPageInput) ParseContentsPagesResponse {
	results := make([]ContentsPageResult, 0, len(pages))
	var ordered [][]string
	for _, page := range pages {
		if page.Lines == nil {
			results = append(results, ContentsPageResult{Page: *page.Page, Source: ContentsPageSourceNeedsRecognition})
			continue
		}
		results = append(results, ContentsPageResult{Page: *page.Page, Source: ContentsPageSourceClient})
		lines := make([]contentspage.Line, 0, len(page.Lines))
		for _, l := range page.Lines {
			lines = append(lines, contentspage.Line{Text: l.Text, Box: contentspage.Box{
				Left:   math.Min(l.Box.Left, l.Box.Right),
				Top:    math.Min(l.Box.Top, l.Box.Bottom),
				Right:  math.Max(l.Box.Left, l.Box.Right),
				Bottom: math.Max(l.Box.Top, l.Box.Bottom),
			}})
		}
		ordered = append(ordered, contentspage.Order(lines))
	}

	parsed := contentspage.Parse(ordered)
	offset := contentspage.StartingOffset(parsed, *pages[len(pages)-1].Page)
	rows := make([]ContentsPageRow, 0, len(parsed))
	for _, p := range parsed {
		rows = append(rows, buildContentsPageRow(p, offset))
	}

	return ParseContentsPagesResponse{
		Pages:            results,
		Rows:             rows,
		PageOffset:       offset,
		PageOffsetSource: ContentsPageOffsetSourceAfterContentsPages,
	}
}

func buildContentsPageRow(p contentspage.Row, offset int) ContentsPageRow {
	row := ContentsPageRow{
		Title:             p.Title,
		PrintedPageNumber: p.Number,
		Checked:           p.Number != nil,
		Flags:             []ContentsPageRowFlag{},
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
		row.Flags = append(row.Flags, ContentsPageRowFlagNoPage)
	}
	if p.Roman {
		row.Flags = append(row.Flags, ContentsPageRowFlagRomanNumeral)
	}
	if p.GoesBackward {
		row.Flags = append(row.Flags, ContentsPageRowFlagGoesBackward)
	}
	if p.Corrected {
		row.Flags = append(row.Flags, ContentsPageRowFlagCorrectedDigits)
	}
	return row
}
