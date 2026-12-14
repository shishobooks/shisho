package historyimport

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/binder"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/sortname"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// today is the user's date in every request.
const today = "2026-12-05"

// importAPI drives the History Import and reading routes as one signed-in
// user, as the server mounts them together under /reading.
type importAPI struct {
	t    *testing.T
	db   *bun.DB
	e    *echo.Echo
	user *models.User
}

func newImportAPI(t *testing.T, db *bun.DB, user *models.User) *importAPI {
	t.Helper()
	e := echo.New()
	b, err := binder.New()
	require.NoError(t, err)
	e.Binder = b
	e.HTTPErrorHandler = errcodes.NewHandler().Handle
	g := e.Group("/reading", func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			auth.SetUser(c, user)
			return next(c)
		}
	})
	reading.RegisterRoutes(g, db)
	RegisterRoutes(g, db)
	return &importAPI{t: t, db: db, e: e, user: user}
}

func (a *importAPI) do(method, path string, body any) *httptest.ResponseRecorder {
	a.t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(a.t, err)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, "/reading"+path, reader)
	if body != nil {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	rec := httptest.NewRecorder()
	a.e.ServeHTTP(rec, req)
	return rec
}

// upload uploads content as the export.
func (a *importAPI) upload(content string) *httptest.ResponseRecorder {
	a.t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	require.NoError(a.t, w.WriteField("today", today))
	part, err := w.CreateFormFile("file", "export.csv")
	require.NoError(a.t, err)
	_, err = part.Write([]byte(content))
	require.NoError(a.t, err)
	require.NoError(a.t, w.Close())
	req := httptest.NewRequest(http.MethodPost, "/reading/imports", &body)
	req.Header.Set(echo.HeaderContentType, w.FormDataContentType())
	rec := httptest.NewRecorder()
	a.e.ServeHTTP(rec, req)
	return rec
}

// mustUpload uploads content, which must make a draft, and returns it.
func (a *importAPI) mustUpload(content string) HistoryImportResponse {
	a.t.Helper()
	rec := a.upload(content)
	require.Equal(a.t, http.StatusCreated, rec.Code, rec.Body.String())
	return decode[HistoryImportResponse](a.t, rec)
}

func (a *importAPI) draft() HistoryImportResponse {
	a.t.Helper()
	rec := a.do(http.MethodGet, "/imports/draft?today="+today, nil)
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	return decode[HistoryImportResponse](a.t, rec)
}

func (a *importAPI) updateRow(id int, payload UpdateHistoryImportRowPayload) *httptest.ResponseRecorder {
	a.t.Helper()
	payload.Today = today
	return a.do(http.MethodPatch, fmt.Sprintf("/imports/draft/rows/%d", id), payload)
}

func (a *importAPI) mustUpdateRow(id int, payload UpdateHistoryImportRowPayload) HistoryImportResponse {
	a.t.Helper()
	rec := a.updateRow(id, payload)
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	return decode[HistoryImportResponse](a.t, rec)
}

// bulk makes a bulk change to the draft the user has, as the review page
// does with the draft it shows.
func (a *importAPI) bulk(payload UpdateHistoryImportRowsPayload) HistoryImportResponse {
	a.t.Helper()
	payload.Today = today
	if payload.ID == 0 {
		payload.ID = a.draft().ID
	}
	// A change to a card names the rows the review shows on it, and the
	// Book it goes to.
	if payload.Card != nil && payload.RowIDs == nil {
		for _, card := range a.draft().Cards {
			if card.ID == *payload.Card {
				payload.RowIDs, payload.CardBookID = card.RowIDs, card.BookID
			}
		}
	}
	rec := a.do(http.MethodPost, "/imports/draft/rows/bulk", payload)
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	return decode[HistoryImportResponse](a.t, rec)
}

// confirmAll confirms every row of every group, as "confirm all" on each
// group does.
func (a *importAPI) confirmAll() HistoryImportResponse {
	a.t.Helper()
	return a.bulk(UpdateHistoryImportRowsPayload{Confirm: true})
}

// apply applies the draft the user has, as the review page does with the
// draft it shows.
func (a *importAPI) apply() *httptest.ResponseRecorder {
	a.t.Helper()
	return a.applyID(a.draft().ID)
}

func (a *importAPI) applyID(id int) *httptest.ResponseRecorder {
	a.t.Helper()
	return a.do(http.MethodPost, "/imports/draft/apply", ApplyHistoryImportPayload{ID: id, Today: today})
}

// mustApply applies the draft the user has, which must apply, and checks
// each Book ends up as its card said it would.
func (a *importAPI) mustApply() models.HistoryImport {
	a.t.Helper()
	draft := a.draft()
	before := a.readThroughCounts(draft)
	unlinkedBefore := len(a.unlinkedReadThroughs())
	rec := a.applyID(draft.ID)
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	a.checkOutcomes(draft, before, unlinkedBefore)
	return decode[models.HistoryImport](a.t, rec)
}

// cardBook is the Book card's rows go to, 0 for none.
func cardBook(draft HistoryImportResponse, card HistoryImportCard) int {
	for _, id := range card.RowIDs {
		for _, row := range draft.Rows {
			if row.ID == id && row.Plan != nil && row.Book != nil {
				return row.Book.Book.ID
			}
		}
	}
	return 0
}

// readThroughCounts are how many Read-throughs each Book of draft's cards
// has, by its id.
func (a *importAPI) readThroughCounts(draft HistoryImportResponse) map[int]int {
	a.t.Helper()
	counts := map[int]int{}
	for _, card := range draft.Cards {
		if id := cardBook(draft, card); id != 0 {
			counts[id] = len(a.book(id).ReadThroughs)
		}
	}
	return counts
}

// checkOutcomes checks each Book of draft, just applied, is as its card
// said: its Reading Status and Rating, and the Read-throughs the card
// created or changed, with their days, each as many times as the card says.
// The unlinked cards' new Read-throughs are among the Unlinked ones, and
// there are as many of those as the cards add and link away. before are
// how many Read-throughs each Book had before, and unlinkedBefore how many
// Unlinked Read-throughs the user had.
func (a *importAPI) checkOutcomes(draft HistoryImportResponse, before map[int]int, unlinkedBefore int) {
	a.t.Helper()
	unlinked := unlinkedBefore
	var unlinkedWant []models.HistoryImportPass
	for _, card := range draft.Cards {
		bookID := cardBook(draft, card)
		if card.Outcome == nil {
			continue
		}
		if bookID == 0 {
			for _, p := range card.Outcome.Created {
				unlinkedWant = append(unlinkedWant, p.Pass)
			}
			unlinked += len(card.Outcome.Created)
			continue
		}
		unlinked -= len(card.Outcome.Linked)
		book := a.book(bookID)
		status := func(s *string) string {
			if s == nil {
				return ""
			}
			return *s
		}
		assert.Equal(a.t, status(card.Outcome.StatusAfter), status(book.Status), "the status of Book %d", bookID)
		if card.Outcome.RatingAfter == nil {
			assert.Nil(a.t, book.Rating, "the Rating of Book %d", bookID)
		} else if assert.NotNil(a.t, book.Rating, "the Rating of Book %d", bookID) {
			assert.InDelta(a.t, float64(*card.Outcome.RatingAfter)/4, *book.Rating, 0.001, "the Rating of Book %d", bookID)
		}
		have := passes(book.ReadThroughs)
		var want []models.HistoryImportPass
		for _, p := range card.Outcome.Created {
			want = append(want, p.Pass)
		}
		for _, c := range card.Outcome.Combined {
			want = append(want, c.After)
		}
		assertHas(a.t, have, planPasses(want), fmt.Sprintf("the Read-throughs of Book %d", bookID))
		// A linked Read-through may land as one of its own or combine.
		if len(card.Outcome.Linked) == 0 {
			assert.Len(a.t, have, before[bookID]+len(card.Outcome.Created), "how many Read-throughs Book %d has", bookID)
		}
	}
	rts := a.unlinkedReadThroughs()
	assert.Len(a.t, rts, unlinked, "how many Unlinked Read-throughs there are")
	assertHas(a.t, passes(rts), planPasses(unlinkedWant), "the Unlinked Read-throughs")
}

// assertHas checks have, what's named, holds each of want, as many times
// as want does.
func assertHas(t *testing.T, have, want []string, what string) {
	t.Helper()
	count := map[string]int{}
	for _, p := range have {
		count[p]++
	}
	for _, p := range want {
		count[p]--
		assert.GreaterOrEqual(t, count[p], 0, "%s lack %s: %v", what, p, have)
	}
}

// importAll uploads content, confirms every row, and applies it.
func (a *importAPI) importAll(content string) models.HistoryImport {
	a.t.Helper()
	a.mustUpload(content)
	resp := a.confirmAll()
	require.Zero(a.t, resp.Undecided, "every row confirms")
	return a.mustApply()
}

func (a *importAPI) history(query string) reading.ListReadingHistoryResponse {
	a.t.Helper()
	rec := a.do(http.MethodGet, "/history?limit=100"+query, nil)
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	return decode[reading.ListReadingHistoryResponse](a.t, rec)
}

func (a *importAPI) book(id int) reading.BookReadingResponse {
	a.t.Helper()
	rec := a.do(http.MethodGet, fmt.Sprintf("/books/%d", id), nil)
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	return decode[reading.BookReadingResponse](a.t, rec)
}

func (a *importAPI) transition(bookID int, action string) {
	a.t.Helper()
	rec := a.do(http.MethodPost, fmt.Sprintf("/books/%d/%s", bookID, action), reading.DayPayload{Today: today})
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
}

func (a *importAPI) patchReadThrough(id int, begin, end *string) {
	a.t.Helper()
	rec := a.do(http.MethodPatch, fmt.Sprintf("/read-throughs/%d", id), reading.UpdateReadThroughPayload{BeginDay: begin, EndDay: end})
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out), rec.Body.String())
	return out
}

// library is a library of Books for one test.
type library struct {
	t  *testing.T
	db *bun.DB
	id int
}

func newLibrary(t *testing.T, db *bun.DB) *library {
	t.Helper()
	lib := &models.Library{Name: "Books", CoverAspectRatio: "book"}
	_, err := db.NewInsert().Model(lib).Exec(context.Background())
	require.NoError(t, err)
	return &library{t: t, db: db, id: lib.ID}
}

// add adds a Book, one per title and file type, with authors and one main File of fileType carrying
// identifiers, as type and value pairs.
func (l *library) add(title string, authors []string, fileType string, identifiers ...string) *models.Book {
	l.t.Helper()
	ctx := context.Background()
	book := &models.Book{
		LibraryID: l.id, Title: title, TitleSource: models.DataSourceFilepath, SortTitle: sortname.ForTitle(title),
		AuthorSource: models.DataSourceFilepath, Filepath: fmt.Sprintf("/books/%s (%s)", title, fileType),
	}
	_, err := l.db.NewInsert().Model(book).Exec(ctx)
	require.NoError(l.t, err)
	for i, name := range authors {
		person := &models.Person{LibraryID: l.id, Name: name, SortName: name, SortNameSource: models.DataSourceFilepath}
		_, err := l.db.NewInsert().Model(person).On("CONFLICT DO NOTHING").Exec(ctx)
		require.NoError(l.t, err)
		if person.ID == 0 {
			require.NoError(l.t, l.db.NewSelect().Model(person).Where("library_id = ? AND name = ?", l.id, name).Scan(ctx))
		}
		_, err = l.db.NewInsert().Model(&models.Author{BookID: book.ID, PersonID: person.ID, SortOrder: i + 1}).Exec(ctx)
		require.NoError(l.t, err)
	}
	file := &models.File{
		LibraryID: l.id, BookID: book.ID, FileType: fileType, FileRole: models.FileRoleMain,
		Filepath: fmt.Sprintf("/books/%d.%s", book.ID, fileType), FilesizeBytes: 1,
	}
	_, err = l.db.NewInsert().Model(file).Exec(ctx)
	require.NoError(l.t, err)
	for i := 0; i+1 < len(identifiers); i += 2 {
		_, err := l.db.NewInsert().Model(&models.FileIdentifier{
			FileID: file.ID, Type: identifiers[i], Value: identifiers[i+1], Source: models.DataSourceFilepath,
		}).Exec(ctx)
		require.NoError(l.t, err)
	}
	return book
}

func newUser(t *testing.T, db *bun.DB, username string) *models.User {
	t.Helper()
	user := &models.User{Username: username, PasswordHash: "test", RoleID: 2, IsActive: true}
	_, err := db.NewInsert().Model(user).Exec(context.Background())
	require.NoError(t, err)
	// A nil library ID grants every library.
	user.LibraryAccess = []*models.UserLibraryAccess{{UserID: user.ID}}
	return user
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err)
	return string(raw)
}

// rowsByTitle are the draft's rows by their export title.
func rowsByTitle(resp HistoryImportResponse) map[string]HistoryImportRowResponse {
	rows := map[string]HistoryImportRowResponse{}
	for _, row := range resp.Rows {
		rows[row.Data.Title] = row
	}
	return rows
}

// groups are the draft's export titles in each group.
func groups(resp HistoryImportResponse) map[string][]string {
	out := map[string][]string{}
	for _, row := range resp.Rows {
		out[row.Group] = append(out[row.Group], row.Data.Title)
	}
	for _, titles := range out {
		sort.Strings(titles)
	}
	return out
}

// passes are a Book's or a list's Read-throughs as "outcome begin..end",
// "?" for a day not known, sorted.
func passes(rts []*models.ReadThrough) []string {
	out := []string{}
	day := func(d *string) string {
		if d == nil {
			return "?"
		}
		return *d
	}
	for _, rt := range rts {
		out = append(out, rt.Outcome+" "+day(rt.BeginDay)+".."+day(rt.EndDay))
	}
	sort.Strings(out)
	return out
}

func (a *importAPI) unlinked() []*reading.ReadingHistoryEntry {
	a.t.Helper()
	return a.history("&unlinked=true").Items
}

// unlinkedReadThroughs are all the user's Unlinked Read-throughs, past the
// page that unlinked gives.
func (a *importAPI) unlinkedReadThroughs() []*models.ReadThrough {
	a.t.Helper()
	var rts []*models.ReadThrough
	err := a.db.NewSelect().Model(&rts).Where("user_id = ? AND book_id IS NULL", a.user.ID).Scan(context.Background())
	require.NoError(a.t, err)
	return rts
}

// goodreadsHeader is a Goodreads export's header row.
var goodreadsHeader = strings.Split("Book Id,Title,Author,Author l-f,Additional Authors,ISBN,ISBN13,My Rating,Average Rating,Publisher,Binding,Number of Pages,Year Published,Original Publication Year,Date Read,Date Added,Bookshelves,Bookshelves with positions,Exclusive Shelf,My Review,Spoiler,Private Notes,Read Count,Owned Copies", ",")

// storyGraphHeader is a StoryGraph export's header row.
var storyGraphHeader = strings.Split("Title,Authors,Contributors,ISBN/UID,Format,Read Status,Date Added,Last Date Read,Dates Read,Read Count,Moods,Pace,Character- or Plot-Driven?,Strong Character Development?,Loveable Characters?,Diverse Characters?,Flawed Characters?,Star Rating,Review,Content Warnings,Content Warning Description,Tags,Owned?", ",")

// exportCSV writes rows, each by column name, under header, as the
// service writes its export.
func exportCSV(t *testing.T, header []string, rows ...map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	require.NoError(t, w.Write(header))
	for _, row := range rows {
		record := make([]string, len(header))
		for i, name := range header {
			record[i] = row[name]
		}
		require.NoError(t, w.Write(record))
	}
	w.Flush()
	require.NoError(t, w.Error())
	return buf.String()
}

func goodreads(t *testing.T, rows ...map[string]string) string {
	t.Helper()
	return exportCSV(t, goodreadsHeader, rows...)
}

func storyGraph(t *testing.T, rows ...map[string]string) string {
	t.Helper()
	return exportCSV(t, storyGraphHeader, rows...)
}

func strp(s string) *string { return &s }

func intp(n int) *int { return &n }

var _ = time.Now
