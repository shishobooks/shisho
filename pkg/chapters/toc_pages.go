package chapters

import (
	"math"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/httputil"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/tocpage"
)

// parseTOCPages turns a File's table of contents pages into chapter rows for
// the client to review. It saves nothing: the client applies the rows it keeps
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

	// Without its spreads every page counts as one, which only shifts start
	// pages the user can move.
	spreadPages, err := h.spreads.Find(ctx, file)
	if err != nil {
		if ctx.Err() != nil {
			return errors.WithStack(ctx.Err())
		}
		logger.FromContext(ctx).Warn("failed to find the file's spreads", logger.Data{"file_id": file.ID, "error": err.Error()})
		spreadPages = nil
	}

	return errors.WithStack(c.JSON(http.StatusOK, buildTOCPagesResponse(payload.Pages, *file.PageCount, spreadPages)))
}

func buildTOCPagesResponse(pages []TOCPageInput, pageCount int, spreadPages []int) ParseTOCPagesResponse {
	results := make([]TOCPageResult, 0, len(pages))
	var ordered [][]tocpage.Ordered
	// The File page of each page in ordered, which skips unread pages.
	var orderedPages []int
	for _, page := range pages {
		if page.Lines == nil {
			results = append(results, TOCPageResult{Page: *page.Page, Source: TOCPageSourceNeedsRecognition})
			continue
		}
		readings := [][]tocpage.Ordered{tocpage.Order(toLines(page.Lines))}
		if page.AlternateLines != nil {
			readings = append(readings, tocpage.Order(toLines(page.AlternateLines)))
		}
		best, isClear := tocpage.Pick(readings)
		results = append(results, TOCPageResult{
			Page:          *page.Page,
			Source:        TOCPageSourceClient,
			Unclear:       !isClear && page.AlternateLines == nil,
			AlternateUsed: best == 1,
		})
		ordered = append(ordered, readings[best])
		orderedPages = append(orderedPages, *page.Page)
	}

	parsed := tocpage.Parse(ordered)
	pageMap := tocpage.NewPageMap(pageCount, spreadPages)
	offset := tocpage.StartingOffset(parsed, *pages[len(pages)-1].Page, pageMap)
	rows := frontMatterRows(*pages[0].Page)
	skipped := []TOCPageLineRef{}
	refs := func(lines []tocpage.LineRef) []TOCPageLineRef {
		out := make([]TOCPageLineRef, 0, len(lines))
		for _, ref := range lines {
			out = append(out, TOCPageLineRef{Page: orderedPages[ref.Page], Index: ref.Line})
		}
		return out
	}
	for _, p := range parsed {
		skipped = append(skipped, refs(p.Skipped)...)
		if p.Noise {
			skipped = append(skipped, refs(p.Lines)...)
			continue
		}
		row := buildTOCPageRow(p, offset, pageMap)
		row.Lines = append(row.Lines, refs(p.Lines)...)
		rows = append(rows, row)
	}

	return ParseTOCPagesResponse{
		Pages:            results,
		Rows:             rows,
		PageOffset:       offset,
		PageOffsetSource: TOCPageOffsetSourceAfterTOCPages,
		SpreadPages:      append([]int{}, spreadPages...),
		SkippedLines:     skipped,
	}
}

// frontMatterRows are the rows before the chapters, so every page is in a
// chapter: the Table of Contents on the first table of contents page and,
// unless that's the File's first page, the Cover before it.
func frontMatterRows(firstTOCPage int) []TOCPageRow {
	row := func(title string, start int) TOCPageRow {
		return TOCPageRow{Title: title, StartPage: &start, Checked: true, FrontMatter: true, Flags: []TOCPageRowFlag{}, Lines: []TOCPageLineRef{}}
	}
	if firstTOCPage == 0 {
		return []TOCPageRow{row("Table of Contents", 0)}
	}
	return []TOCPageRow{row("Cover", 0), row("Table of Contents", firstTOCPage)}
}

func toLines(in []TOCPageLine) []tocpage.Line {
	lines := make([]tocpage.Line, 0, len(in))
	for _, l := range in {
		lines = append(lines, tocpage.Line{Text: l.Text, Box: tocpage.Box{
			Left:   math.Min(l.Box.Left, l.Box.Right),
			Top:    math.Min(l.Box.Top, l.Box.Bottom),
			Right:  math.Max(l.Box.Left, l.Box.Right),
			Bottom: math.Max(l.Box.Top, l.Box.Bottom),
		}})
	}
	return lines
}

func buildTOCPageRow(p tocpage.Row, offset int, pageMap tocpage.PageMap) TOCPageRow {
	row := TOCPageRow{
		Title:             p.Title,
		PrintedPageNumber: p.Number,
		Checked:           p.Number != nil || p.Unreadable,
		Flags:             []TOCPageRowFlag{},
		Lines:             []TOCPageLineRef{},
	}
	if p.TitleCase != "" {
		row.TitleCase = &p.TitleCase
	}
	if p.PrintedPage != "" {
		row.PrintedPage = &p.PrintedPage
	}
	if p.Number != nil {
		// A Printed page plus the offset is a position counted from 1, a
		// spread counting as two.
		if start := pageMap.Page(*p.Number + offset); start >= 0 {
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
	if p.Unreadable {
		row.Flags = append(row.Flags, TOCPageRowFlagUnreadablePage)
	}
	return row
}
