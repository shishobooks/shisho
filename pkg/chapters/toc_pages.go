package chapters

import (
	"context"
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
	"github.com/shishobooks/shisho/pkg/pdf"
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

	var text pdfText
	if file.FileType == models.FileTypePDF {
		if text, err = readPDFText(ctx, file, payload.Pages); err != nil {
			return err
		}
	}

	return errors.WithStack(c.JSON(http.StatusOK, buildTOCPagesResponse(payload.Pages, *file.PageCount, spreadPages, text)))
}

// pdfText is what a PDF holds besides its pages' images: the text layers of
// the pages sent without lines, by 0-indexed page, and its page labels.
type pdfText struct {
	layers map[int]tocpage.TextLayer
	labels tocpage.Labels
}

// readPDFText reads the text layers of the pages sent without lines, and the
// PDF's page labels. A PDF that can't be read fails the request when a page
// needed its text: answering that the page needs recognition would drop the
// rows of pages already read from their text. With every page's lines sent,
// it only goes without labels, and its rows are placed by the offset.
func readPDFText(ctx context.Context, file *models.File, pages []TOCPageInput) (pdfText, error) {
	text := pdfText{layers: map[int]tocpage.TextLayer{}}
	var unread []int
	for _, page := range pages {
		if page.Lines == nil {
			unread = append(unread, *page.Page)
		}
	}
	if err := ctx.Err(); err != nil {
		return text, errors.WithStack(err)
	}
	read, err := pdf.ReadText(file.Filepath, unread, pdf.InteractivePdfiumTimeout)
	if err != nil {
		if len(unread) > 0 {
			return text, errors.WithStack(err)
		}
		logger.FromContext(ctx).Warn("failed to read the PDF's page labels", logger.Data{"file_id": file.ID, "error": err.Error()})
		return text, nil
	}
	for i, layer := range read.Pages {
		chars := make([]tocpage.Char, len(layer.Chars))
		for j, c := range layer.Chars {
			chars[j] = tocpage.Char{Rune: c.Rune, Box: tocpage.Box{Left: c.Left, Top: c.Top, Right: c.Right, Bottom: c.Bottom}}
		}
		text.layers[unread[i]] = tocpage.TextLayer{Width: layer.Width, Height: layer.Height, Chars: chars}
	}
	text.labels = tocpage.NewLabels(read.Labels)
	return text, nil
}

func buildTOCPagesResponse(pages []TOCPageInput, pageCount int, spreadPages []int, text pdfText) ParseTOCPagesResponse {
	results := make([]TOCPageResult, 0, len(pages))
	var ordered [][]tocpage.Ordered
	// The File page of each page in ordered, which skips unread pages.
	var orderedPages []int
	for _, page := range pages {
		if page.Lines == nil {
			var area *tocpage.Box
			if page.Area != nil {
				box := toBox(*page.Area)
				area = &box
			}
			lines := text.layers[*page.Page].Lines(area)
			if len(lines) == 0 {
				results = append(results, TOCPageResult{Page: *page.Page, Source: TOCPageSourceNeedsRecognition})
				continue
			}
			results = append(results, TOCPageResult{Page: *page.Page, Source: TOCPageSourceTextLayer, Lines: fromLines(lines)})
			ordered = append(ordered, tocpage.Order(lines))
			orderedPages = append(orderedPages, *page.Page)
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
	offsetSource := TOCPageOffsetSourceAfterTOCPages
	labelPages, labelOffset, labeled := text.labels.Place(parsed, *pages[len(pages)-1].Page, pageMap)
	if labeled {
		offset = labelOffset
		offsetSource = TOCPageOffsetSourcePageLabels
	}
	rows := frontMatterRows(*pages[0].Page)
	skipped := []TOCPageLineRef{}
	refs := func(lines []tocpage.LineRef) []TOCPageLineRef {
		out := make([]TOCPageLineRef, 0, len(lines))
		for _, ref := range lines {
			out = append(out, TOCPageLineRef{Page: orderedPages[ref.Page], Index: ref.Line})
		}
		return out
	}
	for i, p := range parsed {
		skipped = append(skipped, refs(p.Skipped)...)
		if p.Noise {
			skipped = append(skipped, refs(p.Lines)...)
			continue
		}
		row := buildTOCPageRow(p, offset, pageMap, labelPages[i])
		row.Lines = append(row.Lines, refs(p.Lines)...)
		rows = append(rows, row)
	}

	return ParseTOCPagesResponse{
		Pages:            results,
		Rows:             rows,
		PageOffset:       offset,
		PageOffsetSource: offsetSource,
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
		lines = append(lines, tocpage.Line{Text: l.Text, Box: toBox(*l.Box)})
	}
	return lines
}

func toBox(b TOCPageBox) tocpage.Box {
	return tocpage.Box{
		Left:   math.Min(b.Left, b.Right),
		Top:    math.Min(b.Top, b.Bottom),
		Right:  math.Max(b.Left, b.Right),
		Bottom: math.Max(b.Top, b.Bottom),
	}
}

// fromLines are lines read from a text layer, as the response sends them.
func fromLines(in []tocpage.Line) []TOCPageLine {
	lines := make([]TOCPageLine, 0, len(in))
	for _, l := range in {
		lines = append(lines, TOCPageLine{Text: l.Text, Box: &TOCPageBox{Left: l.Box.Left, Top: l.Box.Top, Right: l.Box.Right, Bottom: l.Box.Bottom}})
	}
	return lines
}

// buildTOCPageRow is a parsed row as the response sends it. A row on a
// page its PDF's page labels name (labelPage, or -1) starts there, Roman
// numerals included; any other row with a page number starts on it plus
// the offset.
func buildTOCPageRow(p tocpage.Row, offset int, pageMap tocpage.PageMap, labelPage int) TOCPageRow {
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
	switch {
	case labelPage >= 0:
		row.StartPage = &labelPage
	case p.Number != nil:
		// A Printed page plus the offset is a position counted from 1, a
		// spread counting as two.
		if start := pageMap.Page(*p.Number + offset); start >= 0 {
			row.StartPage = &start
		}
	}
	if p.NoPage {
		row.Flags = append(row.Flags, TOCPageRowFlagNoPage)
	}
	// A Roman numeral its label places needs no picking, though front
	// matter still comes in unchecked.
	if p.Roman && labelPage < 0 {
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
