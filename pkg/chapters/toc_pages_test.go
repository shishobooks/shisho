package chapters

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/config"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/spreads"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/shishobooks/shisho/pkg/tocpage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// tocPagesServer registers the chapter routes behind the real
// permission middleware, signed in as a user of roleName with access to
// libraryID, or every library when it's nil.
func tocPagesServer(t *testing.T, db *bun.DB, roleName string, libraryID ...*int) *echo.Echo {
	t.Helper()
	ctx := context.Background()

	role := &models.Role{}
	require.NoError(t, db.NewSelect().Model(role).Where("name = ?", roleName).Scan(ctx))
	user := &models.User{Username: roleName + "-user", PasswordHash: "unused", RoleID: role.ID, IsActive: true}
	_, err := db.NewInsert().Model(user).Returning("*").Exec(ctx)
	require.NoError(t, err)
	require.NoError(t, db.NewSelect().Model(user).Relation("Role").Relation("Role.Permissions").Where("u.id = ?", user.ID).Scan(ctx))
	user.LibraryAccess = []*models.UserLibraryAccess{{UserID: user.ID}}
	if len(libraryID) > 0 {
		user.LibraryAccess[0].LibraryID = libraryID[0]
	}

	e := newTestEcho(t)
	e.HTTPErrorHandler = errcodes.NewHandler().Handle
	cfg := config.NewForTest()
	g := e.Group("/books")
	g.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			auth.SetUser(c, user)
			return next(c)
		}
	})
	RegisterRoutes(g, db, auth.NewMiddleware(auth.NewService(db, cfg.JWTSecret, cfg.SessionDuration())), books.NewService(db, nil), spreads.NewFinder())
	return e
}

// seedPagedFile inserts a File of fileType with pageCount pages.
func seedPagedFile(t *testing.T, db *bun.DB, fileType string, pageCount int) *models.File {
	t.Helper()
	_, file := seedChapterFile(t, db, fileType, nil)
	file.PageCount = &pageCount
	_, err := db.NewUpdate().Model(file).Column("page_count").WherePK().Exec(context.Background())
	require.NoError(t, err)
	return file
}

func postTOCPages(t *testing.T, e *echo.Echo, file *models.File, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/books/files/%d/chapters/from-toc-pages", file.ID), strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func decodeTOCPages(t *testing.T, rec *httptest.ResponseRecorder) ParseTOCPagesResponse {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var resp ParseTOCPagesResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	return resp
}

// line is a request line one line tall, across most of the page.
func line(text string, top float64) string {
	return fmt.Sprintf(`{"text":%q,"box":{"left":0.1,"top":%v,"right":0.9,"bottom":%v}}`, text, top, top+0.03)
}

// chapterRows returns the rows read from the page, leaving out the Cover
// and the Table of Contents.
func chapterRows(resp ParseTOCPagesResponse) []TOCPageRow {
	rows := []TOCPageRow{}
	for _, row := range resp.Rows {
		if !row.FrontMatter {
			rows = append(rows, row)
		}
	}
	return rows
}

// The rows start with the Table of Contents on the first table of contents
// page and, unless that's the File's first page, the Cover before it, so
// every page is in a chapter. Every client gets them from here.
func TestParseTOCPages_FrontMatterRows(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 40)
	e := tocPagesServer(t, db, models.RoleAdmin)

	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":3,"lines":[`+line("The Storm 1", 0.1)+`]}]}`))
	require.Len(t, resp.Rows, 3)
	assert.Equal(t, TOCPageRow{Title: "Cover", StartPage: intPtr(0), Checked: true, FrontMatter: true, Flags: []TOCPageRowFlag{}, Lines: []TOCPageLineRef{}}, resp.Rows[0])
	assert.Equal(t, TOCPageRow{Title: "Table of Contents", StartPage: intPtr(3), Checked: true, FrontMatter: true, Flags: []TOCPageRowFlag{}, Lines: []TOCPageLineRef{}}, resp.Rows[1])
	assert.Equal(t, "The Storm", resp.Rows[2].Title)

	resp = decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":0,"lines":[`+line("The Storm 1", 0.1)+`]}]}`))
	require.Len(t, resp.Rows, 2)
	assert.Equal(t, "Table of Contents", resp.Rows[0].Title)
	assert.Equal(t, intPtr(0), resp.Rows[0].StartPage)
}

func strPtr(s string) *string { return &s }
func intPtr(n int) *int       { return &n }

func TestParseTOCPages_CBZPageWithLines(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 40)
	e := tocPagesServer(t, db, models.RoleAdmin)

	rec := postTOCPages(t, e, file, `{"pages":[{"page":2,"lines":[`+
		line("CONTENTS", 0.05)+","+
		line("Part One", 0.10)+","+
		line("THE STORM ........ 3", 0.15)+","+
		line("Ashes ........ 2l", 0.20)+","+
		line("Smoke ........ 12", 0.25)+","+
		line("Afterword ........ xi", 0.30)+
		`]}]}`)

	resp := decodeTOCPages(t, rec)
	assert.Equal(t, []TOCPageResult{{Page: 2, Source: TOCPageSourceClient, Unclear: true}}, resp.Pages, "a page number goes backward")
	assert.Equal(t, 1, resp.PageOffset, "Printed page 3 lands on the page after the table of contents page")
	assert.Equal(t, TOCPageOffsetSourceAfterTOCPages, resp.PageOffsetSource)
	assert.Equal(t, []TOCPageRow{
		{Title: "Part One", Flags: []TOCPageRowFlag{TOCPageRowFlagNoPage}, Lines: lineRefs(2, 1)},
		{Title: "THE STORM", TitleCase: strPtr("The Storm"), PrintedPage: strPtr("3"), PrintedPageNumber: intPtr(3), StartPage: intPtr(3), Checked: true, Flags: []TOCPageRowFlag{}, Lines: lineRefs(2, 2)},
		{Title: "Ashes", PrintedPage: strPtr("2l"), PrintedPageNumber: intPtr(21), StartPage: intPtr(21), Checked: true, Flags: []TOCPageRowFlag{TOCPageRowFlagCorrectedDigits}, Lines: lineRefs(2, 3)},
		{Title: "Smoke", PrintedPage: strPtr("12"), PrintedPageNumber: intPtr(12), StartPage: intPtr(12), Checked: true, Flags: []TOCPageRowFlag{TOCPageRowFlagGoesBackward}, Lines: lineRefs(2, 4)},
		{Title: "Afterword", PrintedPage: strPtr("xi"), Flags: []TOCPageRowFlag{TOCPageRowFlagRomanNumeral}, Lines: lineRefs(2, 5)},
	}, chapterRows(resp))
}

// lineRefs refers to lines of one File page.
func lineRefs(page int, indexes ...int) []TOCPageLineRef {
	refs := make([]TOCPageLineRef, len(indexes))
	for i, index := range indexes {
		refs[i] = TOCPageLineRef{Page: page, Index: index}
	}
	return refs
}

// boxed is a request line with its own box.
func boxed(text string, left, top, right float64) string {
	return fmt.Sprintf(`{"text":%q,"box":{"left":%v,"top":%v,"right":%v,"bottom":%v}}`, text, left, top, right, top+0.03)
}

func TestParseTOCPages_UnclearPageTakesItsAlternateLines(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 40)
	e := tocPagesServer(t, db, models.RoleAdmin)

	// The first reading missed the page numbers; the second has them.
	unclear := `[` + line("The Storm", 0.2) + "," + line("Ashes", 0.3) + `]`
	clearLines := `[` + line("The Storm 3", 0.2) + "," + line("Ashes 9", 0.3) + "," + line("Smoke 15", 0.4) + `]`

	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":2,"lines":`+unclear+`}]}`))
	assert.Equal(t, []TOCPageResult{{Page: 2, Source: TOCPageSourceClient, Unclear: true}}, resp.Pages)

	resp = decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":2,"lines":`+unclear+`,"alternate_lines":`+clearLines+`}]}`))
	assert.Equal(t, []TOCPageResult{{Page: 2, Source: TOCPageSourceClient, AlternateUsed: true}}, resp.Pages, "a page read twice isn't asked for again")
	require.Len(t, chapterRows(resp), 3)
	assert.Equal(t, "Smoke", chapterRows(resp)[2].Title)

	resp = decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":2,"lines":`+clearLines+`,"alternate_lines":`+unclear+`}]}`))
	require.Len(t, chapterRows(resp), 3, "the better reading wins whichever way round")
	assert.False(t, resp.Pages[0].AlternateUsed)
}

// Each row names the lines it was read from, by File page and their index
// in the reading the server kept, so a client can outline them.
func TestParseTOCPages_RowsNameTheirLines(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 40)
	e := tocPagesServer(t, db, models.RoleAdmin)

	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[`+
		`{"page":3,"lines":[`+line("CONTENTS", 0.05)+","+line("The Storm 1", 0.1)+","+line("A Title That", 0.9)+`]},`+
		`{"page":4,"lines":[`+line("Wraps 20", 0.1)+`]}]}`))

	require.Len(t, chapterRows(resp), 2)
	assert.Equal(t, lineRefs(3, 1), chapterRows(resp)[0].Lines)
	assert.Equal(t, append(lineRefs(3, 2), lineRefs(4, 0)...), chapterRows(resp)[1].Lines)
}

// Lines the server leaves out of every row on purpose, a chapter's label
// and artwork read as text, are named so a client doesn't outline them,
// and a row of artwork isn't returned.
func TestParseTOCPages_SkipsLabelsAndNoise(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 40)
	e := tocPagesServer(t, db, models.RoleAdmin)

	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":3,"lines":[`+
		line("Chapter 1", 0.1)+","+line("The Storm 4", 0.15)+","+line("pr n \\\\ Ly 444", 0.2)+`]}]}`))

	require.Len(t, chapterRows(resp), 1)
	assert.Equal(t, "The Storm", chapterRows(resp)[0].Title)
	assert.Equal(t, lineRefs(3, 1), chapterRows(resp)[0].Lines)
	assert.ElementsMatch(t, lineRefs(3, 0, 2), resp.SkippedLines)
}

// A page holding two printed pages counts as two, so rows after it still
// land on their pages, and so does the starting offset when one comes
// before the table of contents page.
func TestParseTOCPages_CountsSpreads(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 30)
	file.Filepath = filepath.Join(t.TempDir(), "book.cbz")
	writeSpreadCBZ(t, file.Filepath, 30, 1, 10)
	_, err := db.NewUpdate().Model(file).Column("filepath").WherePK().Exec(context.Background())
	require.NoError(t, err)
	e := tocPagesServer(t, db, models.RoleAdmin)

	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":3,"lines":[`+
		line("The Storm 1", 0.1)+","+line("Ashes 9", 0.2)+","+line("Smoke 15", 0.3)+`]}]}`))

	assert.Equal(t, []int{1, 10}, resp.SpreadPages)
	// Pages 0 to 3 are positions 1 to 5, the spread holding 2 and 3, so
	// Printed page 1 lands on position 6, page 4.
	assert.Equal(t, 5, resp.PageOffset)
	require.Len(t, chapterRows(resp), 3)
	assert.Equal(t, intPtr(4), chapterRows(resp)[0].StartPage)
	// Page 10 is the second spread, positions 12 and 13, so Printed page 9
	// (position 14) is page 11 and Printed page 15 (position 20) is page 17.
	assert.Equal(t, intPtr(11), chapterRows(resp)[1].StartPage)
	assert.Equal(t, intPtr(17), chapterRows(resp)[2].StartPage)
}

// A File whose pages can't be read for their sizes counts none as spreads.
func TestParseTOCPages_NoSpreadsWithoutTheFile(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 30)
	e := tocPagesServer(t, db, models.RoleAdmin)

	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":3,"lines":[`+line("The Storm 1", 0.1)+`]}]}`))
	assert.Equal(t, []int{}, resp.SpreadPages)
	assert.Equal(t, 4, resp.PageOffset)
}

// writeSpreadCBZ writes a CBZ of count pages 30 by 40 pixels, with the given
// pages twice as wide.
func writeSpreadCBZ(t *testing.T, path string, count int, wide ...int) {
	t.Helper()
	isWide := map[int]bool{}
	for _, w := range wide {
		isWide[w] = true
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := 0; i < count; i++ {
		w, err := zw.Create(fmt.Sprintf("page%02d.png", i))
		require.NoError(t, err)
		width := 30
		if isWide[i] {
			width = 60
		}
		require.NoError(t, png.Encode(w, image.NewGray(image.Rect(0, 0, width, 40))))
	}
	require.NoError(t, zw.Close())
	require.NoError(t, os.WriteFile(path, buf.Bytes(), 0o600))
}

func TestParseTOCPages_UnreadablePage(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 40)
	e := tocPagesServer(t, db, models.RoleAdmin)

	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":2,"lines":[`+
		boxed("Chapter 35 Whiteout", 0.26, 0.60, 0.49)+","+boxed("7", 0.72, 0.60, 0.73)+","+
		boxed("Chapter 36 Father and Son", 0.26, 0.64, 0.56)+","+boxed("fF", 0.71, 0.64, 0.73)+","+
		boxed("Chapter 37 The Eight", 0.26, 0.68, 0.49)+","+boxed("47", 0.71, 0.68, 0.73)+`]}]}`))

	require.Len(t, chapterRows(resp), 3)
	assert.Equal(t, TOCPageRow{
		Title:       "Chapter 36 Father and Son",
		PrintedPage: strPtr("fF"),
		Checked:     true,
		Flags:       []TOCPageRowFlag{TOCPageRowFlagUnreadablePage},
		Lines:       lineRefs(2, 2, 3),
	}, chapterRows(resp)[1])
}

func TestParseTOCPages_CBZPageWithoutLinesNeedsRecognition(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 40)
	e := tocPagesServer(t, db, models.RoleAdmin)

	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":2}]}`))
	assert.Equal(t, []TOCPageResult{{Page: 2, Source: TOCPageSourceNeedsRecognition}}, resp.Pages)
	assert.Equal(t, []TOCPageRow{}, chapterRows(resp))
}

func TestParseTOCPages_NothingRecognized(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypePDF, 40)
	e := tocPagesServer(t, db, models.RoleAdmin)

	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[{"page":4,"lines":[]}]}`))
	assert.Equal(t, []TOCPageResult{{Page: 4, Source: TOCPageSourceClient, Unclear: true}}, resp.Pages, "a page with no rows is worth reading another way")
	assert.Equal(t, []TOCPageRow{}, chapterRows(resp))
	assert.Equal(t, 5, resp.PageOffset, "a row typed as Printed page 1 lands after the table of contents page")
}

func TestParseTOCPages_SeveralPages(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 60)
	e := tocPagesServer(t, db, models.RoleAdmin)

	resp := decodeTOCPages(t, postTOCPages(t, e, file, `{"pages":[`+
		`{"page":3,"lines":[`+line("The Storm 1", 0.1)+","+line("A Title That Wraps", 0.9)+`]},`+
		`{"page":4,"lines":[`+line("Onto the Next One 20", 0.1)+`]}]}`))

	assert.Equal(t, []TOCPageResult{
		{Page: 3, Source: TOCPageSourceClient, Unclear: true},
		{Page: 4, Source: TOCPageSourceClient, Unclear: true},
	}, resp.Pages)
	assert.Equal(t, 5, resp.PageOffset, "Printed page 1 lands on the page after the last table of contents page")
	require.Len(t, chapterRows(resp), 2)
	assert.Equal(t, intPtr(5), chapterRows(resp)[0].StartPage)
	assert.Equal(t, "A Title That Wraps Onto the Next One", chapterRows(resp)[1].Title)
	assert.Equal(t, intPtr(24), chapterRows(resp)[1].StartPage)
}

func TestParseTOCPages_RejectsPages(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 10)
	e := tocPagesServer(t, db, models.RoleAdmin)

	for name, body := range map[string]string{
		"past the last page":  `{"pages":[{"page":10,"lines":[]}]}`,
		"not consecutive":     `{"pages":[{"page":2,"lines":[]},{"page":4,"lines":[]}]}`,
		"out of order":        `{"pages":[{"page":3,"lines":[]},{"page":2,"lines":[]}]}`,
		"no pages":            `{"pages":[]}`,
		"a page with no page": `{"pages":[{"lines":[]}]}`,
		"a line with no box":  `{"pages":[{"page":2,"lines":[{"text":"The Storm 4"}]}]}`,
		"a box past the page": `{"pages":[{"page":2,"lines":[{"text":"x","box":{"left":0,"top":0,"right":1.5,"bottom":1}}]}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			rec := postTOCPages(t, e, file, body)
			assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
			assert.Contains(t, rec.Body.String(), `"code":"validation_error"`)
		})
	}
}

func TestParseTOCPages_RejectsAnEPUB(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	_, file := seedChapterFile(t, db, models.FileTypeEPUB, nil)
	e := tocPagesServer(t, db, models.RoleAdmin)

	rec := postTOCPages(t, e, file, `{"pages":[{"page":0,"lines":[]}]}`)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"invalid_state"`)
}

func TestParseTOCPages_RefusesAUserWhoCannotEditChapters(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 10)
	e := tocPagesServer(t, db, models.RoleViewer)

	rec := postTOCPages(t, e, file, `{"pages":[{"page":2,"lines":[]}]}`)
	assert.Equal(t, http.StatusForbidden, rec.Code)
}

func TestParseTOCPages_RefusesAUserWithoutAccessToTheLibrary(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 10)
	other := &models.Library{Name: "Other Library", CoverAspectRatio: "book"}
	_, err := db.NewInsert().Model(other).Exec(context.Background())
	require.NoError(t, err)
	e := tocPagesServer(t, db, models.RoleAdmin, &other.ID)

	rec := postTOCPages(t, e, file, `{"pages":[{"page":2,"lines":[]}]}`)
	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
}

// The Page offset counts in the pages a user sees: with none, Printed page
// 5 starts on the File's fifth page, which is page 4 counting from 0.
func TestBuildTOCPageRow_OffsetCountsInShownPages(t *testing.T) {
	t.Parallel()
	five := 5
	row := buildTOCPageRow(tocpage.Row{Title: "Ashes", PrintedPage: "5", Number: &five}, 0, tocpage.NewPageMap(10, nil), -1)
	assert.Equal(t, intPtr(4), row.StartPage)
}

func TestParseTOCPages_LoadFailureIs500(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 10)
	e := tocPagesServer(t, db, models.RoleAdmin)
	_, err := db.ExecContext(context.Background(), "UPDATE files SET created_at = 'not a time' WHERE id = ?", file.ID)
	require.NoError(t, err)

	rec := postTOCPages(t, e, file, `{"pages":[{"page":2,"lines":[]}]}`)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}
