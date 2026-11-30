package chapters

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/pdf/pdftest"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// seedPDF inserts a PDF File written from doc.
func seedPDF(t *testing.T, db *bun.DB, doc pdftest.Doc) *models.File {
	t.Helper()
	file := seedPagedFile(t, db, models.FileTypePDF, len(doc.Pages))
	file.Filepath = filepath.Join(t.TempDir(), "book.pdf")
	pdftest.Write(t, file.Filepath, doc)
	_, err := db.NewUpdate().Model(file).Column("filepath").WherePK().Exec(context.Background())
	require.NoError(t, err)
	return file
}

// pdfPages is a PDF of count pages with the given pages' text.
func pdfPages(count int, pages map[int]pdftest.Page) []pdftest.Page {
	out := make([]pdftest.Page, count)
	for i, page := range pages {
		out[i] = page
	}
	return out
}

// tocText is a table of contents page: a heading, then one line per entry.
func tocText(entries ...string) pdftest.Page {
	page := pdftest.Page{{Text: "CONTENTS", Left: 0.4, Top: 0.08, Size: 16}}
	for i, entry := range entries {
		page = append(page, pdftest.Text{Text: entry, Left: 0.12, Top: 0.2 + 0.04*float64(i)})
	}
	return page
}

func rowTitles(rows []TOCPageRow) []string {
	titles := make([]string, len(rows))
	for i, row := range rows {
		titles[i] = row.Title
	}
	return titles
}

func lineTexts(lines []TOCPageLine) []string {
	texts := make([]string, len(lines))
	for i, l := range lines {
		texts[i] = l.Text
	}
	return texts
}

// A born-digital PDF's page sent without lines is read from its text layer,
// with no text recognition, and its lines come back for the client to
// outline.
func TestParseTOCPages_PDFPageReadFromItsTextLayer(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPDF(t, db, pdftest.Doc{Pages: pdfPages(30, map[int]pdftest.Page{
		0: {{Text: "A Novel", Left: 0.4, Top: 0.4, Size: 24}},
		1: tocText("The Storm ............ 1", "Ashes ............ 9", "Smoke ............ 15"),
	})})
	e := tocPagesServer(t, db, models.RoleAdmin)

	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":1}]}`))

	require.Len(t, resp.Pages, 1)
	assert.Equal(t, TOCPageSourceTextLayer, resp.Pages[0].Source)
	assert.False(t, resp.Pages[0].Unclear, "a text layer is read exactly, so there's no second reading to ask for")
	assert.Equal(t, []string{"CONTENTS", "The Storm ............ 1", "Ashes ............ 9", "Smoke ............ 15"}, lineTexts(resp.Pages[0].Lines))
	for _, l := range resp.Pages[0].Lines {
		require.NotNil(t, l.Box)
		assert.True(t, l.Box.Left >= 0 && l.Box.Right <= 1 && l.Box.Top >= 0 && l.Box.Bottom <= 1 && l.Box.Left < l.Box.Right && l.Box.Top < l.Box.Bottom, "%+v", *l.Box)
	}

	assert.Equal(t, []string{"The Storm", "Ashes", "Smoke"}, rowTitles(chapterRows(resp)))
	assert.Equal(t, lineRefs(1, 1), chapterRows(resp)[0].Lines, "rows name the lines the server read")
	// Without page labels, Printed page 1 lands after the table of contents
	// page, as for a scanned page.
	assert.Equal(t, TOCPageOffsetSourceAfterTOCPages, resp.PageOffsetSource)
	assert.Equal(t, 2, resp.PageOffset)
	assert.Equal(t, intPtr(2), chapterRows(resp)[0].StartPage)
	assert.Equal(t, intPtr(10), chapterRows(resp)[1].StartPage)
}

// A two-column page's text layer comes back column by column, and no line
// read from it joins the two columns.
func TestParseTOCPages_PDFTwoColumnTextLayer(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	columns := pdftest.Page{{Text: "CONTENTS", Left: 0.42, Top: 0.08, Size: 16}}
	for i, entry := range [][2]string{
		{"One ........ 1", "Four ........ 31"},
		{"Two ........ 9", "Five ........ 40"},
		{"Three ...... 20", "Six ........ 52"},
	} {
		top := 0.2 + 0.04*float64(i)
		columns = append(columns,
			pdftest.Text{Text: entry[0], Left: 0.08, Top: top},
			pdftest.Text{Text: entry[1], Left: 0.55, Top: top},
		)
	}
	file := seedPDF(t, db, pdftest.Doc{Pages: pdfPages(80, map[int]pdftest.Page{2: columns})})
	e := tocPagesServer(t, db, models.RoleAdmin)

	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":2}]}`))

	assert.Equal(t, []string{"One", "Two", "Three", "Four", "Five", "Six"}, rowTitles(chapterRows(resp)))
	for _, row := range chapterRows(resp) {
		assert.NotNil(t, row.PrintedPageNumber, "%s has its own page", row.Title)
	}
	for _, l := range resp.Pages[0].Lines {
		left := strings.Contains(l.Text, "One") || strings.Contains(l.Text, "Two") || strings.Contains(l.Text, "Three")
		right := strings.Contains(l.Text, "Four") || strings.Contains(l.Text, "Five") || strings.Contains(l.Text, "Six")
		assert.False(t, left && right, "%q joins the columns", l.Text)
	}
}

// A scanned PDF page has no text layer, so it needs recognition, and parses
// once the client sends the lines it read.
func TestParseTOCPages_ScannedPDFPageNeedsRecognition(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPDF(t, db, pdftest.Doc{Pages: pdfPages(30, map[int]pdftest.Page{
		0: {{Text: "A Novel", Left: 0.4, Top: 0.4}},
	})})
	e := tocPagesServer(t, db, models.RoleAdmin)

	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":1}]}`))
	assert.Equal(t, []TOCPageResult{{Page: 1, Source: TOCPageSourceNeedsRecognition}}, resp.Pages)
	assert.Equal(t, []TOCPageRow{}, chapterRows(resp))

	resp = decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":1,"lines":[`+
		line("The Storm 1", 0.2)+","+line("Ashes 9", 0.25)+","+line("Smoke 15", 0.3)+`]}]}`))
	assert.Equal(t, TOCPageSourceClient, resp.Pages[0].Source)
	assert.Nil(t, resp.Pages[0].Lines, "the client has the lines it sent")
	assert.Equal(t, []string{"The Storm", "Ashes", "Smoke"}, rowTitles(chapterRows(resp)))
}

// Page labels place each row on the page labeled with its Printed page,
// front matter and inserts the offset can't see included, and say so.
func TestParseTOCPages_PageLabelsPlaceRowsExactly(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	// Cover, i to iv, then 1 to 4, an unnumbered insert, and 5 on.
	file := seedPDF(t, db, pdftest.Doc{
		Pages: pdfPages(30, map[int]pdftest.Page{
			2: tocText("Preface ............ iv", "The Storm ............ 1", "Ashes ............ 3", "Smoke ............ 6", "Index ............ 99"),
		}),
		PageLabels: "<< /Nums [0 << /P (Cover) >> 1 << /S /r >> 5 << /S /D >> 9 << /P (Insert) >> 10 << /S /D /St 5 >>] >>",
	})
	e := tocPagesServer(t, db, models.RoleAdmin)

	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":2}]}`))

	assert.Equal(t, TOCPageOffsetSourcePageLabels, resp.PageOffsetSource)
	// Printed page 1 is labeled on page 5, the sixth page.
	assert.Equal(t, 5, resp.PageOffset)
	rows := chapterRows(resp)
	require.Len(t, rows, 5)
	assert.Equal(t, intPtr(4), rows[0].StartPage, "a Roman numeral lands on its label")
	assert.Empty(t, rows[0].Flags, "a Roman numeral its label places needs no picking")
	assert.False(t, rows[0].Checked, "front matter still comes in unchecked")
	assert.Equal(t, intPtr(5), rows[1].StartPage)
	assert.Equal(t, intPtr(7), rows[2].StartPage)
	assert.Equal(t, intPtr(11), rows[3].StartPage, "past the insert, which the offset alone would miss")
	// No page is labeled 99, so the offset places it, past the File's end.
	assert.Equal(t, intPtr(99+5-1), rows[4].StartPage)
}

// Rows on a scanned page's recognized lines are placed by the PDF's page
// labels too.
func TestParseTOCPages_PageLabelsPlaceRecognizedRows(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPDF(t, db, pdftest.Doc{
		Pages:      make([]pdftest.Page, 20),
		PageLabels: "<< /Nums [0 << /S /r >> 4 << /S /D >>] >>",
	})
	e := tocPagesServer(t, db, models.RoleAdmin)

	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":1,"lines":[`+line("The Storm 1", 0.2)+","+line("Ashes 9", 0.25)+`]}]}`))
	assert.Equal(t, TOCPageOffsetSourcePageLabels, resp.PageOffsetSource)
	assert.Equal(t, intPtr(4), chapterRows(resp)[0].StartPage)
	assert.Equal(t, intPtr(12), chapterRows(resp)[1].StartPage)
}

// An area box reads only the text inside it.
func TestParseTOCPages_PDFTextLayerInAnArea(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	page := tocText("The Storm ............ 1", "Ashes ............ 9")
	page = append(page, pdftest.Text{Text: "Advertisement 2", Left: 0.12, Top: 0.8})
	file := seedPDF(t, db, pdftest.Doc{Pages: pdfPages(30, map[int]pdftest.Page{1: page})})
	e := tocPagesServer(t, db, models.RoleAdmin)

	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":1,"area":{"left":0,"top":0.15,"right":1,"bottom":0.5}}]}`))
	assert.Equal(t, []string{"The Storm ............ 1", "Ashes ............ 9"}, lineTexts(resp.Pages[0].Lines))
	assert.Equal(t, []string{"The Storm", "Ashes"}, rowTitles(chapterRows(resp)))
}

// A PDF Shisho can't read the text of fails the request rather than
// answering that its pages need recognition, which would drop the rows of
// pages already read from their text when the next page is added.
func TestParseTOCPages_UnreadablePDFFails(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypePDF, 10)
	e := tocPagesServer(t, db, models.RoleAdmin)

	rec := postTOCPages(t, e, file, `{"pages":[{"page":1}]}`)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)

	// With every page's lines sent, it only goes without page labels.
	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":1,"lines":[`+line("The Storm 1", 0.2)+`]}]}`))
	assert.Equal(t, TOCPageOffsetSourceAfterTOCPages, resp.PageOffsetSource)
	assert.Equal(t, []string{"The Storm"}, rowTitles(chapterRows(resp)))
}

// A title with its page number set far to the right, under a centered
// heading, stays one row with its own page, however long the title.
func TestParseTOCPages_PDFRightAlignedNumbers(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	page := pdftest.Page{{Text: "CONTENTS", Left: 0.42, Top: 0.08, Size: 16}}
	for i, entry := range [][2]string{
		{"The Storm", "1"},
		{"Ashes", "9"},
		{"Smoke and Mirrors in the Long Night", "15"},
		{"Embers", "22"},
		{"Epilogue", "120"},
	} {
		top := 0.2 + 0.04*float64(i)
		page = append(page, pdftest.Text{Text: entry[0], Left: 0.12, Top: top}, pdftest.Text{Text: entry[1], Left: 0.85, Top: top})
	}
	file := seedPDF(t, db, pdftest.Doc{Pages: pdfPages(140, map[int]pdftest.Page{1: page})})
	e := tocPagesServer(t, db, models.RoleAdmin)

	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":1}]}`))
	rows := chapterRows(resp)
	assert.Equal(t, []string{"The Storm", "Ashes", "Smoke and Mirrors in the Long Night", "Embers", "Epilogue"}, rowTitles(rows))
	printed := make([]string, len(rows))
	for i, row := range rows {
		if row.PrintedPage != nil {
			printed[i] = *row.PrintedPage
		}
	}
	assert.Equal(t, []string{"1", "9", "15", "22", "120"}, printed)
}

// Labels that put the first chapter on the table of contents page or before
// it don't say what the book prints, so the offset places the rows.
func TestParseTOCPages_IgnoresLabelsBeforeTheTOCPage(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	// The cover renamed, then every page counted from 1.
	file := seedPDF(t, db, pdftest.Doc{
		Pages:      pdfPages(30, map[int]pdftest.Page{2: tocText("The Storm ............ 1", "Ashes ............ 9")}),
		PageLabels: "<< /Nums [0 << /P (Cover) >> 1 << /S /D >>] >>",
	})
	e := tocPagesServer(t, db, models.RoleAdmin)

	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":2}]}`))
	assert.Equal(t, TOCPageOffsetSourceAfterTOCPages, resp.PageOffsetSource)
	assert.Equal(t, intPtr(3), chapterRows(resp)[0].StartPage)
}
