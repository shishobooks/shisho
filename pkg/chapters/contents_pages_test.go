package chapters

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/config"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// contentsPagesServer registers the chapter routes behind the real
// permission middleware, signed in as a user of roleName with access to
// libraryID, or every library when it's nil.
func contentsPagesServer(t *testing.T, db *bun.DB, roleName string, libraryID ...*int) *echo.Echo {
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
	RegisterRoutes(g, db, auth.NewMiddleware(auth.NewService(db, cfg.JWTSecret, cfg.SessionDuration())), books.NewService(db, nil))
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

func postContentsPages(t *testing.T, e *echo.Echo, file *models.File, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/books/files/%d/chapters/from-contents-pages", file.ID), strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func decodeContentsPages(t *testing.T, rec *httptest.ResponseRecorder) ParseContentsPagesResponse {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var resp ParseContentsPagesResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	return resp
}

// line is a request line one line tall, across most of the page.
func line(text string, top float64) string {
	return fmt.Sprintf(`{"text":%q,"box":{"left":0.1,"top":%v,"right":0.9,"bottom":%v}}`, text, top, top+0.03)
}

func strPtr(s string) *string { return &s }
func intPtr(n int) *int       { return &n }

func TestParseContentsPages_CBZPageWithLines(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 40)
	e := contentsPagesServer(t, db, models.RoleAdmin)

	rec := postContentsPages(t, e, file, `{"pages":[{"page":2,"lines":[`+
		line("CONTENTS", 0.05)+","+
		line("Part One", 0.10)+","+
		line("THE STORM ........ 3", 0.15)+","+
		line("Ashes ........ 2l", 0.20)+","+
		line("Smoke ........ 12", 0.25)+","+
		line("Afterword ........ xi", 0.30)+
		`]}]}`)

	resp := decodeContentsPages(t, rec)
	assert.Equal(t, []ContentsPageResult{{Page: 2, Source: ContentsPageSourceClient}}, resp.Pages)
	assert.Equal(t, 0, resp.PageOffset, "Printed page 3 lands on the page after the Contents page")
	assert.Equal(t, ContentsPageOffsetSourceAfterContentsPages, resp.PageOffsetSource)
	assert.Equal(t, []ContentsPageRow{
		{Title: "Part One", Flags: []ContentsPageRowFlag{ContentsPageRowFlagNoPage}},
		{Title: "THE STORM", TitleCase: strPtr("The Storm"), PrintedPage: strPtr("3"), PrintedPageNumber: intPtr(3), StartPage: intPtr(3), Checked: true, Flags: []ContentsPageRowFlag{}},
		{Title: "Ashes", PrintedPage: strPtr("2l"), PrintedPageNumber: intPtr(21), StartPage: intPtr(21), Checked: true, Flags: []ContentsPageRowFlag{ContentsPageRowFlagCorrectedDigits}},
		{Title: "Smoke", PrintedPage: strPtr("12"), PrintedPageNumber: intPtr(12), StartPage: intPtr(12), Checked: true, Flags: []ContentsPageRowFlag{ContentsPageRowFlagGoesBackward}},
		{Title: "Afterword", PrintedPage: strPtr("xi"), Flags: []ContentsPageRowFlag{ContentsPageRowFlagRomanNumeral}},
	}, resp.Rows)
}

func TestParseContentsPages_CBZPageWithoutLinesNeedsRecognition(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 40)
	e := contentsPagesServer(t, db, models.RoleAdmin)

	resp := decodeContentsPages(t, postContentsPages(t, e, file, `{"pages":[{"page":2}]}`))
	assert.Equal(t, []ContentsPageResult{{Page: 2, Source: ContentsPageSourceNeedsRecognition}}, resp.Pages)
	assert.Equal(t, []ContentsPageRow{}, resp.Rows)
}

func TestParseContentsPages_NothingRecognized(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypePDF, 40)
	e := contentsPagesServer(t, db, models.RoleAdmin)

	resp := decodeContentsPages(t, postContentsPages(t, e, file, `{"pages":[{"page":4,"lines":[]}]}`))
	assert.Equal(t, []ContentsPageResult{{Page: 4, Source: ContentsPageSourceClient}}, resp.Pages)
	assert.Equal(t, []ContentsPageRow{}, resp.Rows)
	assert.Equal(t, 4, resp.PageOffset, "a row typed as Printed page 1 lands after the Contents page")
}

func TestParseContentsPages_SeveralPages(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 60)
	e := contentsPagesServer(t, db, models.RoleAdmin)

	resp := decodeContentsPages(t, postContentsPages(t, e, file, `{"pages":[`+
		`{"page":3,"lines":[`+line("The Storm 1", 0.1)+","+line("A Title That Wraps", 0.9)+`]},`+
		`{"page":4,"lines":[`+line("Onto the Next One 20", 0.1)+`]}]}`))

	assert.Equal(t, []ContentsPageResult{
		{Page: 3, Source: ContentsPageSourceClient},
		{Page: 4, Source: ContentsPageSourceClient},
	}, resp.Pages)
	assert.Equal(t, 4, resp.PageOffset, "Printed page 1 lands on the page after the last Contents page")
	require.Len(t, resp.Rows, 2)
	assert.Equal(t, intPtr(5), resp.Rows[0].StartPage)
	assert.Equal(t, "A Title That Wraps Onto the Next One", resp.Rows[1].Title)
	assert.Equal(t, intPtr(24), resp.Rows[1].StartPage)
}

func TestParseContentsPages_RejectsPages(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 10)
	e := contentsPagesServer(t, db, models.RoleAdmin)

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
			rec := postContentsPages(t, e, file, body)
			assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
			assert.Contains(t, rec.Body.String(), `"code":"validation_error"`)
		})
	}
}

func TestParseContentsPages_RejectsAnEPUB(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	_, file := seedChapterFile(t, db, models.FileTypeEPUB, nil)
	e := contentsPagesServer(t, db, models.RoleAdmin)

	rec := postContentsPages(t, e, file, `{"pages":[{"page":0,"lines":[]}]}`)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"invalid_state"`)
}

func TestParseContentsPages_RefusesAUserWhoCannotEditChapters(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 10)
	e := contentsPagesServer(t, db, models.RoleViewer)

	rec := postContentsPages(t, e, file, `{"pages":[{"page":2,"lines":[]}]}`)
	assert.Equal(t, http.StatusForbidden, rec.Code)
}

func TestParseContentsPages_RefusesAUserWithoutAccessToTheLibrary(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 10)
	other := &models.Library{Name: "Other Library", CoverAspectRatio: "book"}
	_, err := db.NewInsert().Model(other).Exec(context.Background())
	require.NoError(t, err)
	e := contentsPagesServer(t, db, models.RoleAdmin, &other.ID)

	rec := postContentsPages(t, e, file, `{"pages":[{"page":2,"lines":[]}]}`)
	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
}

func TestParseContentsPages_LoadFailureIs500(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	file := seedPagedFile(t, db, models.FileTypeCBZ, 10)
	e := contentsPagesServer(t, db, models.RoleAdmin)
	_, err := db.ExecContext(context.Background(), "UPDATE files SET created_at = 'not a time' WHERE id = ?", file.ID)
	require.NoError(t, err)

	rec := postContentsPages(t, e, file, `{"pages":[{"page":2,"lines":[]}]}`)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}
