package annotations

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/binder"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/filegen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reflowable"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// novel is a chapter of two sections, each named by an id the table of
// contents links to.
const novel = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml">
<head><title>Novel</title></head>
<body>
  <h1 id="one">The Harbor</h1>
  <p>The gulls were quiet, and nobody spoke of the ship that had not come back.</p>
  <h1 id="two">The Lighthouse</h1>
  <p>A lighthouse stood on the rocks, its lamp long dark, its keeper long gone.</p>
  <p>Every evening the widow climbed the path to watch the sea.</p>
</body>
</html>`

type fixture struct {
	t       *testing.T
	db      *bun.DB
	dir     string
	library *models.Library
	book    *models.Book
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, db: testdb.New(t), dir: t.TempDir()}
	f.library = &models.Library{Name: "Books", CoverAspectRatio: "book"}
	f.insert(f.library)
	f.book = &models.Book{
		LibraryID: f.library.ID, Title: "Novel", TitleSource: models.DataSourceFilepath,
		SortTitle: "Novel", AuthorSource: models.DataSourceFilepath, Filepath: f.dir,
	}
	f.insert(f.book)
	return f
}

func (f *fixture) insert(model any) {
	f.t.Helper()
	_, err := f.db.NewInsert().Model(model).Exec(context.Background())
	require.NoError(f.t, err)
}

func (f *fixture) addFile(fileType, path string, pageCount *int) *models.File {
	f.t.Helper()
	file := &models.File{
		LibraryID: f.library.ID, BookID: f.book.ID, FileType: fileType, FileRole: models.FileRoleMain,
		Filepath: path, FilesizeBytes: 1, PageCount: pageCount,
	}
	f.insert(file)
	return file
}

// epub writes novel.epub, whose one content document is novel, with a table
// of contents linking to its two sections.
func (f *fixture) epub() *models.File {
	f.t.Helper()
	path := testgen.GenerateEPUB(f.t, f.dir, "novel.epub", testgen.EPUBOptions{Title: "Novel", Chapter: []byte(novel)})
	file := f.addFile(models.FileTypeEPUB, path, nil)
	f.chapters(file, "chapter1.xhtml#one", "The Harbor", "chapter1.xhtml#two", "The Lighthouse")
	return file
}

// chapters gives file chapters, as pairs of href and title.
func (f *fixture) chapters(file *models.File, pairs ...string) {
	f.t.Helper()
	for i := 0; i+1 < len(pairs); i += 2 {
		href := pairs[i]
		f.insert(&models.Chapter{FileID: file.ID, SortOrder: i / 2, Title: pairs[i+1], Href: &href})
	}
}

func (f *fixture) user(username string, libraryIDs ...int) *models.User {
	f.t.Helper()
	user := &models.User{Username: username, PasswordHash: "test", RoleID: 2, IsActive: true}
	f.insert(user)
	if len(libraryIDs) == 0 {
		user.LibraryAccess = []*models.UserLibraryAccess{{UserID: user.ID}}
	}
	for _, id := range libraryIDs {
		user.LibraryAccess = append(user.LibraryAccess, &models.UserLibraryAccess{UserID: user.ID, LibraryID: &id})
	}
	return user
}

// cfi is the CFI of text in the File at path, as the web reader writes it
// for a selection of it.
func cfi(t *testing.T, path, fileType, text string) string {
	t.Helper()
	book, err := reflowable.Open(context.Background(), path, fileType, fileType)
	require.NoError(t, err)
	r, ok := book.Find(text, "", "")
	require.True(t, ok, text)
	return book.CFIRange(r)
}

// point is the CFI of where text starts in the File at path.
func point(t *testing.T, path, fileType, text string) string {
	t.Helper()
	book, err := reflowable.Open(context.Background(), path, fileType, fileType)
	require.NoError(t, err)
	r, ok := book.Find(text, "", "")
	require.True(t, ok, text)
	return book.CFI(r.Start)
}

type api struct {
	t *testing.T
	e *echo.Echo
}

func newAPI(t *testing.T, db *bun.DB, user *models.User) *api {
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
	RegisterRoutes(g, db)
	return &api{t: t, e: e}
}

func (a *api) do(method, path string, body any) *httptest.ResponseRecorder {
	a.t.Helper()
	reader := bytes.NewReader(nil)
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(a.t, err)
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, "/reading"+path, reader)
	if body != nil {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	rec := httptest.NewRecorder()
	a.e.ServeHTTP(rec, req)
	return rec
}

func (a *api) list(fileID int) FileAnnotationsResponse {
	a.t.Helper()
	rec := a.do(http.MethodGet, fmt.Sprintf("/files/%d/annotations", fileID), nil)
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	var out FileAnnotationsResponse
	require.NoError(a.t, json.Unmarshal(rec.Body.Bytes(), &out))
	return out
}

func (a *api) create(fileID int, body map[string]any) AnnotationResponse {
	a.t.Helper()
	rec := a.do(http.MethodPost, fmt.Sprintf("/files/%d/annotations", fileID), body)
	require.Equal(a.t, http.StatusCreated, rec.Code, rec.Body.String())
	var out AnnotationResponse
	require.NoError(a.t, json.Unmarshal(rec.Body.Bytes(), &out))
	return out
}

func (a *api) update(id int, body map[string]any) *httptest.ResponseRecorder {
	a.t.Helper()
	return a.do(http.MethodPatch, fmt.Sprintf("/annotations/%d", id), body)
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) AnnotationResponse {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var out AnnotationResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	return out
}

func assertError(t *testing.T, rec *httptest.ResponseRecorder, status int, code, message string) {
	t.Helper()
	require.Equal(t, status, rec.Code, rec.Body.String())
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, code, body.Error.Code)
	if message != "" {
		assert.Equal(t, message, body.Error.Message)
	}
}

func ptr[T any](v T) *T { return &v }

// message is what a reader is told for err.
func message(err error) string {
	for _, r := range rejections {
		if r.err == err {
			return r.message
		}
	}
	return ""
}

// A Highlight keeps its text, the text around it, its chapter, and how far
// through the File it is, and comes back placed exactly where it was made.
func TestCreateHighlightKeepsEveryLayer(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	file := f.epub()
	a := newAPI(t, f.db, f.user("reader"))
	cfiRange := cfi(t, file.Filepath, file.FileType, "its lamp long dark")

	made := a.create(file.ID, map[string]any{"kind": "highlight", "color": "pink", "cfi": cfiRange, "note": "  eerie  "})

	assert.Equal(t, models.AnnotationKindHighlight, made.Kind)
	assert.Equal(t, ptr("pink"), made.Color)
	assert.Equal(t, ptr("eerie"), made.Note)
	assert.Equal(t, ptr("its lamp long dark"), made.Text)
	assert.Equal(t, ptr("The Lighthouse"), made.Chapter)
	require.NotNil(t, made.Fraction)
	assert.Greater(t, *made.Fraction, 0.4)
	assert.Less(t, *made.Fraction, 0.8)
	assert.Equal(t, ptr(cfiRange), made.CFI)
	assert.Equal(t, ptr(PlacementExact), made.Placement)

	listed := a.list(file.ID)
	assert.True(t, listed.Highlights)
	require.Len(t, listed.Annotations, 1)
	assert.Equal(t, made.ID, listed.Annotations[0].ID)
	assert.Equal(t, ptr(cfiRange), listed.Annotations[0].CFI)

	stored := &models.Annotation{}
	require.NoError(t, f.db.NewSelect().Model(stored).Where("an.id = ?", made.ID).Scan(context.Background()))
	assert.Equal(t, ptr(models.FileTypeEPUB), stored.LocatorCopy)
	assert.NotNil(t, stored.LocatorFingerprint)
	assert.Equal(t, "The Lighthouse A lighthouse stood on the rocks, ", *stored.TextBefore)
	assert.Equal(t, ", its keeper long gone. Every evening the widow ", *stored.TextAfter)
	assert.Equal(t, models.AnnotationSourceWeb, stored.Source)
}

// A Bookmark is a point, with some of the text there to show in lists, and
// the chapter it's in.
func TestCreateBookmarkKeepsTheTextAtItsPlace(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	file := f.epub()
	a := newAPI(t, f.db, f.user("reader"))
	at := point(t, file.Filepath, file.FileType, "The gulls were quiet")

	made := a.create(file.ID, map[string]any{"kind": "bookmark", "cfi": at})

	assert.Nil(t, made.Color)
	require.NotNil(t, made.Text)
	assert.Contains(t, *made.Text, "The gulls were quiet, and nobody spoke")
	// It stops at a whole word.
	rest := "The gulls were quiet, and nobody spoke of the ship that had not come back. The Lighthouse A lighthouse stood on the rocks, its lamp long dark, its keeper long gone."
	require.True(t, strings.HasPrefix(rest, *made.Text), *made.Text)
	assert.Equal(t, " ", rest[len(*made.Text):len(*made.Text)+1], "%q ends mid-word", *made.Text)
	assert.Equal(t, ptr("The Harbor"), made.Chapter)
	assert.Equal(t, ptr(at), made.CFI)
	assert.Equal(t, ptr(PlacementExact), made.Placement)
}

// Each File Type takes what its readers offer: a Highlight only where the
// translator places one exactly, a page Bookmark in a PDF or comic, and
// nothing in an audiobook, whose Bookmarks the player makes.
func TestCreateChecksWhatTheFileOffers(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	epub := f.epub()
	mobi := f.addFile(models.FileTypeMOBI, filepath.Join(f.dir, "novel.mobi"), nil)
	pdf := f.addFile(models.FileTypePDF, filepath.Join(f.dir, "manual.pdf"), ptr(10))
	f.insert(&models.Chapter{FileID: pdf.ID, SortOrder: 0, Title: "Setup", StartPage: ptr(0)})
	f.insert(&models.Chapter{FileID: pdf.ID, SortOrder: 1, Title: "Care", StartPage: ptr(4)})
	audiobook := f.addFile(models.FileTypeM4B, filepath.Join(f.dir, "novel.m4b"), nil)
	a := newAPI(t, f.db, f.user("reader"))
	cfiRange := cfi(t, epub.Filepath, epub.FileType, "its lamp long dark")

	tests := []struct {
		name    string
		fileID  int
		body    map[string]any
		status  int
		code    string
		message string
	}{
		{"highlight in a MOBI", mobi.ID, map[string]any{"kind": "highlight", "color": "blue", "cfi": "epubcfi(/6/2!/4/2/1:0)"},
			http.StatusUnprocessableEntity, "invalid_state", message(ErrNoHighlights)},
		{"highlight in a PDF", pdf.ID, map[string]any{"kind": "highlight", "color": "blue", "page": 1},
			http.StatusUnprocessableEntity, "invalid_state", message(ErrNoHighlights)},
		{"bookmark in an audiobook", audiobook.ID, map[string]any{"kind": "bookmark", "page": 1},
			http.StatusUnprocessableEntity, "invalid_state", message(ErrAudiobook)},
		{"highlight without a color", epub.ID, map[string]any{"kind": "highlight", "cfi": cfiRange},
			http.StatusUnprocessableEntity, "validation_error", message(ErrColorNeeded)},
		{"bookmark with a color", epub.ID, map[string]any{"kind": "bookmark", "color": "blue", "cfi": cfiRange},
			http.StatusUnprocessableEntity, "validation_error", message(ErrBookmarkColor)},
		{"book bookmark without a place", epub.ID, map[string]any{"kind": "bookmark", "page": 1},
			http.StatusUnprocessableEntity, "validation_error", message(ErrPlaceNeeded)},
		{"pdf bookmark without a page", pdf.ID, map[string]any{"kind": "bookmark"},
			http.StatusUnprocessableEntity, "validation_error", message(ErrPlaceNeeded)},
		{"page past the end", pdf.ID, map[string]any{"kind": "bookmark", "page": 10},
			http.StatusUnprocessableEntity, "validation_error", message(ErrPlaceNotInFile)},
		{"place not in the book", epub.ID, map[string]any{"kind": "bookmark", "cfi": "epubcfi(/6/40!/4/2/1:0)"},
			http.StatusUnprocessableEntity, "validation_error", message(ErrPlaceNotInFile)},
		{"highlight at a point", epub.ID, map[string]any{"kind": "highlight", "color": "blue", "cfi": point(t, epub.Filepath, epub.FileType, "its lamp")},
			http.StatusUnprocessableEntity, "validation_error", message(ErrNoText)},
		{"unknown color", epub.ID, map[string]any{"kind": "highlight", "color": "red", "cfi": cfiRange},
			http.StatusUnprocessableEntity, "validation_error", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := a.do(http.MethodPost, fmt.Sprintf("/files/%d/annotations", tt.fileID), tt.body)
			assertError(t, rec, tt.status, tt.code, tt.message)
		})
	}

	t.Run("page bookmark", func(t *testing.T) {
		made := a.create(pdf.ID, map[string]any{"kind": "bookmark", "page": 5})
		assert.Equal(t, ptr(5), made.Page)
		assert.Equal(t, ptr("Care"), made.Chapter)
		assert.Equal(t, ptr(0.5), made.Fraction)
		assert.Nil(t, made.CFI)
		assert.False(t, a.list(pdf.ID).Highlights)
	})

	t.Run("mobi bookmark keeps the reader's description and place", func(t *testing.T) {
		made := a.create(mobi.ID, map[string]any{
			"kind": "bookmark", "cfi": "epubcfi(/6/4!/4/2/1:7)", "text": "It was a dark night.", "chapter": "One", "fraction": 0.25,
		})
		assert.Equal(t, ptr("It was a dark night."), made.Text)
		assert.Equal(t, ptr("One"), made.Chapter)
		assert.Equal(t, ptr(0.25), made.Fraction)
		assert.Equal(t, ptr("epubcfi(/6/4!/4/2/1:7)"), made.CFI)
		assert.False(t, a.list(mobi.ID).Highlights)
	})
}

// Edits converge field by field: each field takes the latest edit by the
// edit's own time, an omitted field stays, an empty note clears, ties break
// by the greater value, and a time later than now counts as now.
func TestEditsConvergeFieldByField(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	file := f.epub()
	a := newAPI(t, f.db, f.user("reader"))
	made := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	created := a.create(file.ID, map[string]any{
		"kind": "highlight", "color": "yellow", "note": "first", "made_at": made,
		"cfi": cfi(t, file.Filepath, file.FileType, "its lamp long dark"),
	})

	// A note edit leaves the color alone.
	got := decode(t, a.update(created.ID, map[string]any{"note": "second", "edited_at": made.Add(20 * time.Minute)}))
	assert.Equal(t, ptr("second"), got.Note)
	assert.Equal(t, ptr("yellow"), got.Color)

	// An older color edit still wins its field, which nothing edited since
	// the Highlight was made; an older note edit loses.
	got = decode(t, a.update(created.ID, map[string]any{
		"note": "stale", "color": "green", "edited_at": made.Add(10 * time.Minute),
	}))
	assert.Equal(t, ptr("second"), got.Note)
	assert.Equal(t, ptr("green"), got.Color)

	// Edits replayed with times before the Highlight was made lose.
	got = decode(t, a.update(created.ID, map[string]any{"color": "pink", "edited_at": made.Add(-time.Minute)}))
	assert.Equal(t, ptr("green"), got.Color)

	// On a tie the greater value wins, whichever arrives first.
	tie := made.Add(30 * time.Minute)
	decode(t, a.update(created.ID, map[string]any{"color": "blue", "edited_at": tie}))
	got = decode(t, a.update(created.ID, map[string]any{"color": "pink", "edited_at": tie}))
	assert.Equal(t, ptr("pink"), got.Color)
	got = decode(t, a.update(created.ID, map[string]any{"color": "blue", "edited_at": tie}))
	assert.Equal(t, ptr("pink"), got.Color)

	// An empty note clears it.
	got = decode(t, a.update(created.ID, map[string]any{"note": "", "edited_at": made.Add(40 * time.Minute)}))
	assert.Nil(t, got.Note)

	// A clock running ahead counts as now, so a real edit after it still
	// wins.
	decode(t, a.update(created.ID, map[string]any{"color": "yellow", "edited_at": time.Now().Add(24 * time.Hour)}))
	time.Sleep(10 * time.Millisecond)
	got = decode(t, a.update(created.ID, map[string]any{"color": "blue"}))
	assert.Equal(t, ptr("blue"), got.Color)

	// A Bookmark has no color to edit.
	bookmark := a.create(file.ID, map[string]any{"kind": "bookmark", "cfi": point(t, file.Filepath, file.FileType, "Every evening")})
	assertError(t, a.update(bookmark.ID, map[string]any{"color": "blue"}), http.StatusUnprocessableEntity, "validation_error", message(ErrBookmarkColor))
}

// A range edit moves a Highlight and takes its text and chapter with it.
func TestRangeEditMovesTheHighlight(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	file := f.epub()
	a := newAPI(t, f.db, f.user("reader"))
	created := a.create(file.ID, map[string]any{
		"kind": "highlight", "color": "yellow", "cfi": cfi(t, file.Filepath, file.FileType, "its lamp long dark"),
	})
	moved := cfi(t, file.Filepath, file.FileType, "The gulls were quiet")

	got := decode(t, a.update(created.ID, map[string]any{"cfi": moved}))

	assert.Equal(t, ptr("The gulls were quiet"), got.Text)
	assert.Equal(t, ptr("The Harbor"), got.Chapter)
	assert.Equal(t, ptr(moved), got.CFI)
	assert.Equal(t, ptr("yellow"), got.Color)
}

// A delete wins over every edit: an edit to a deleted Annotation is taken in
// and ignored, and a delete sent again changes nothing. Its record is kept.
func TestDeleteWinsOverEdits(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	file := f.epub()
	a := newAPI(t, f.db, f.user("reader"))
	created := a.create(file.ID, map[string]any{
		"kind": "highlight", "color": "yellow", "cfi": cfi(t, file.Filepath, file.FileType, "its lamp long dark"),
	})

	rec := a.do(http.MethodDelete, fmt.Sprintf("/annotations/%d", created.ID), nil)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	rec = a.update(created.ID, map[string]any{"note": "too late", "edited_at": time.Now()})
	assert.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	rec = a.do(http.MethodDelete, fmt.Sprintf("/annotations/%d", created.ID), nil)
	assert.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	assert.Empty(t, a.list(file.ID).Annotations)

	deleted, err := f.db.NewSelect().Model((*models.AnnotationDeletion)(nil)).Where("ad.annotation_id = ?", created.ID).Exists(context.Background())
	require.NoError(t, err)
	assert.True(t, deleted)

	assertError(t, a.update(999999, map[string]any{"note": "x"}), http.StatusNotFound, "not_found", "Annotation not found.")
}

// A write sent again after a lost answer makes nothing new, even once the
// File has changed, and a reader
// that reuses its id after a delete makes a new Annotation only when the
// create is newer than the delete.
func TestRetriedCreateChangesNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	file := f.epub()
	a := newAPI(t, f.db, f.user("reader"))
	body := map[string]any{
		"kind": "highlight", "color": "yellow", "client_id": "h-1", "made_at": time.Now().Add(-time.Hour),
		"cfi": cfi(t, file.Filepath, file.FileType, "its lamp long dark"),
	}
	created := a.create(file.ID, body)

	rec := a.do(http.MethodPost, fmt.Sprintf("/files/%d/annotations", file.ID), body)
	again := decode(t, rec)
	assert.Equal(t, created.ID, again.ID)
	assert.Len(t, a.list(file.ID).Annotations, 1)

	// Sent again once the File changed so that its place is gone, it still
	// gets what it made.
	moved := map[string]any{}
	for k, v := range body {
		moved[k] = v
	}
	moved["cfi"] = "epubcfi(/6/40!/4/2/1:0)"
	rec = a.do(http.MethodPost, fmt.Sprintf("/files/%d/annotations", file.ID), moved)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, created.ID, decode(t, rec).ID)

	require.Equal(t, http.StatusNoContent, a.do(http.MethodDelete, fmt.Sprintf("/annotations/%d", created.ID), nil).Code)

	// The create replayed after the delete, with its old time, loses.
	rec = a.do(http.MethodPost, fmt.Sprintf("/files/%d/annotations", file.ID), body)
	assert.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	assert.Empty(t, a.list(file.ID).Annotations)
	// So it does once the File changed so that its place is gone.
	rec = a.do(http.MethodPost, fmt.Sprintf("/files/%d/annotations", file.ID), moved)
	assert.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	// The same id made again since is a new Annotation.
	body["made_at"] = time.Now()
	remade := a.create(file.ID, body)
	assert.NotEqual(t, created.ID, remade.ID)
	assert.Len(t, a.list(file.ID).Annotations, 1)
}

// Annotations are the user's own, and reach only Files they can open.
func TestAnnotationsAreTheUsersOwn(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	file := f.epub()
	owner := newAPI(t, f.db, f.user("owner"))
	created := owner.create(file.ID, map[string]any{
		"kind": "highlight", "color": "yellow", "cfi": cfi(t, file.Filepath, file.FileType, "its lamp long dark"),
	})

	other := newAPI(t, f.db, f.user("other"))
	assert.Empty(t, other.list(file.ID).Annotations)
	assertError(t, other.update(created.ID, map[string]any{"note": "mine"}), http.StatusNotFound, "not_found", "")
	assertError(t, other.do(http.MethodDelete, fmt.Sprintf("/annotations/%d", created.ID), nil), http.StatusNotFound, "not_found", "")

	elsewhere := &models.Library{Name: "Elsewhere", CoverAspectRatio: "book"}
	f.insert(elsewhere)
	locked := newAPI(t, f.db, f.user("locked", elsewhere.ID))
	assert.Equal(t, http.StatusForbidden, locked.do(http.MethodGet, fmt.Sprintf("/files/%d/annotations", file.ID), nil).Code)
	assert.Equal(t, http.StatusForbidden, locked.do(http.MethodGet, fmt.Sprintf("/books/%d/annotations", f.book.ID), nil).Code)
	assertError(t, locked.do(http.MethodGet, "/files/999999/annotations", nil), http.StatusNotFound, "not_found", "File not found.")
	assertError(t, locked.do(http.MethodGet, "/books/999999/annotations", nil), http.StatusNotFound, "not_found", "Book not found.")
}

// A Book's Annotations come by File, audiobook Bookmarks included, each
// placed as in its File's list. An audiobook Bookmark is listed with the
// chapter playing at its time.
func TestBookAnnotationsComeByFile(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	epub := f.epub()
	audiobook := f.addFile(models.FileTypeM4B, filepath.Join(f.dir, "novel.m4b"), nil)
	partOne := &models.Chapter{FileID: audiobook.ID, SortOrder: 0, Title: "Part One", StartTimestampMs: ptr(int64(0))}
	f.insert(partOne)
	f.insert(&models.Chapter{FileID: audiobook.ID, ParentID: &partOne.ID, SortOrder: 0, Title: "The Storm", StartTimestampMs: ptr(int64(10000))})
	f.insert(&models.Chapter{FileID: audiobook.ID, SortOrder: 1, Title: "Part Two", StartTimestampMs: ptr(int64(60000))})
	f.addFile(models.FileTypePDF, filepath.Join(f.dir, "none.pdf"), ptr(3))
	user := f.user("reader")
	a := newAPI(t, f.db, user)
	a.create(epub.ID, map[string]any{"kind": "highlight", "color": "blue", "cfi": cfi(t, epub.Filepath, epub.FileType, "The gulls")})
	_, err := f.db.ExecContext(context.Background(),
		`INSERT INTO annotations (user_id, file_id, kind, source, seconds, note) VALUES (?, ?, 'bookmark', 'web', 12.5, 'here')`,
		user.ID, audiobook.ID)
	require.NoError(t, err)

	rec := a.do(http.MethodGet, fmt.Sprintf("/books/%d/annotations", f.book.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var groups []BookFileAnnotations
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &groups))
	require.Len(t, groups, 2)
	assert.Equal(t, epub.ID, groups[0].FileID)
	assert.Equal(t, models.FileTypeEPUB, groups[0].FileType)
	require.Len(t, groups[0].Annotations, 1)
	assert.Equal(t, ptr("The gulls"), groups[0].Annotations[0].Text)
	assert.Equal(t, ptr(PlacementExact), groups[0].Annotations[0].Placement, "placed as the reader places it")
	assert.NotNil(t, groups[0].Annotations[0].CFI)
	assert.Equal(t, audiobook.ID, groups[1].FileID)
	require.Len(t, groups[1].Annotations, 1)
	assert.Equal(t, ptr(12.5), groups[1].Annotations[0].Seconds)
	assert.Equal(t, ptr("The Storm"), groups[1].Annotations[0].Chapter, "the chapter playing at its time, the deepest one")

	// Audiobook Bookmarks aren't edited through these routes.
	assertError(t, a.update(groups[1].Annotations[0].ID, map[string]any{"note": "x"}), http.StatusNotFound, "not_found", "")
}

// A Highlight made in a File's Generated File is exact in the File, whose
// content it shares, and in a changed edition is found again by its text
// when that occurs once. A Highlight whose text can't be found is listed as
// not found, and a Bookmark goes where its fraction falls, as an estimate.
// Nothing stored changes because of a placement.
func TestPlacementAcrossCopiesAndEditions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFixture(t)
	file := f.epub()
	a := newAPI(t, f.db, f.user("reader"))

	gen, err := filegen.GeneratorFor(models.FileTypeEPUB, models.FileTypeEPUB)
	require.NoError(t, err)
	generated := filepath.Join(t.TempDir(), "generated.epub")
	require.NoError(t, gen.Generate(ctx, file.Filepath, generated, &models.Book{Title: "Renamed"}, &models.File{FileType: models.FileTypeEPUB}))
	fromGenerated := cfi(t, generated, models.FileTypeEPUB, "its lamp long dark")
	highlight := a.create(file.ID, map[string]any{"kind": "highlight", "color": "yellow", "cfi": fromGenerated})
	assert.Equal(t, ptr(PlacementExact), highlight.Placement)
	assert.Equal(t, ptr(cfi(t, file.Filepath, file.FileType, "its lamp long dark")), highlight.CFI)
	gone := a.create(file.ID, map[string]any{"kind": "highlight", "color": "pink", "cfi": cfi(t, file.Filepath, file.FileType, "The gulls were quiet")})
	bookmark := a.create(file.ID, map[string]any{"kind": "bookmark", "cfi": point(t, file.Filepath, file.FileType, "The gulls were quiet")})

	var before []models.Annotation
	require.NoError(t, f.db.NewSelect().Model(&before).Order("an.id").Scan(ctx))

	// A new edition: a foreword before everything, and the harbor scene
	// cut.
	edition := `<?xml version="1.0" encoding="UTF-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Novel</title></head><body>
  <p>A foreword, added for this edition, about lighthouses.</p>
  <h1 id="two">The Lighthouse</h1>
  <p>A lighthouse stood on the rocks, its lamp long dark, its keeper long gone.</p>
  <p>Every evening the widow climbed the path to watch the sea.</p>
</body></html>`
	testgen.GenerateEPUB(t, f.dir, "novel.epub", testgen.EPUBOptions{Title: "Novel", Chapter: []byte(edition)})
	later := time.Now().Add(time.Minute)
	require.NoError(t, os.Chtimes(file.Filepath, later, later))

	placed := map[int]*AnnotationResponse{}
	for _, item := range a.list(file.ID).Annotations {
		placed[item.ID] = item
	}
	assert.Equal(t, ptr(PlacementFound), placed[highlight.ID].Placement)
	assert.Equal(t, ptr(cfi(t, file.Filepath, file.FileType, "its lamp long dark")), placed[highlight.ID].CFI)
	assert.Equal(t, ptr(PlacementNotFound), placed[gone.ID].Placement)
	assert.Nil(t, placed[gone.ID].CFI)
	assert.Equal(t, ptr("The gulls were quiet"), placed[gone.ID].Text)
	assert.Equal(t, ptr(PlacementEstimated), placed[bookmark.ID].Placement)
	assert.NotNil(t, placed[bookmark.ID].CFI)

	var after []models.Annotation
	require.NoError(t, f.db.NewSelect().Model(&after).Order("an.id").Scan(ctx))
	assert.Equal(t, before, after)
}

// A KePub File's Annotations are placed in the KePub, the copy its web
// reader opens.
func TestKePubAnnotationsRoundTrip(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	path := testgen.GenerateEPUB(t, f.dir, "novel.kepub.epub", testgen.EPUBOptions{Title: "Novel", KoboMarkup: true})
	file := f.addFile(models.FileTypeKePub, path, nil)
	a := newAPI(t, f.db, f.user("reader"))
	cfiRange := cfi(t, path, models.FileTypeKePub, "a test chapter")

	made := a.create(file.ID, map[string]any{"kind": "highlight", "color": "green", "cfi": cfiRange})

	assert.Equal(t, ptr("a test chapter"), made.Text)
	assert.Equal(t, ptr(cfiRange), made.CFI)
	assert.Equal(t, ptr(PlacementExact), made.Placement)
	assert.True(t, a.list(file.ID).Highlights)
}

// Errors other than the rejections a handler maps are server faults.
func TestServerFaultsAre500(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("chapter lookup", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		pdf := f.addFile(models.FileTypePDF, filepath.Join(f.dir, "manual.pdf"), ptr(10))
		a := newAPI(t, f.db, f.user("reader"))
		_, err := f.db.ExecContext(ctx, `DROP TABLE chapters`)
		require.NoError(t, err)
		rec := a.do(http.MethodPost, fmt.Sprintf("/files/%d/annotations", pdf.ID), map[string]any{"kind": "bookmark", "page": 1})
		assert.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
	})

	t.Run("audiobook chapter lookup", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		audiobook := f.addFile(models.FileTypeM4B, filepath.Join(f.dir, "novel.m4b"), nil)
		user := f.user("reader")
		a := newAPI(t, f.db, user)
		_, err := f.db.ExecContext(ctx,
			`INSERT INTO annotations (user_id, file_id, kind, source, seconds) VALUES (?, ?, 'bookmark', 'web', 12.5)`,
			user.ID, audiobook.ID)
		require.NoError(t, err)
		_, err = f.db.ExecContext(ctx, `DROP TABLE chapters`)
		require.NoError(t, err)
		rec := a.do(http.MethodGet, fmt.Sprintf("/books/%d/annotations", f.book.ID), nil)
		assert.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
	})

	t.Run("file lookup", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		pdf := f.addFile(models.FileTypePDF, filepath.Join(f.dir, "manual.pdf"), ptr(10))
		a := newAPI(t, f.db, f.user("reader"))
		_, err := f.db.ExecContext(ctx, `UPDATE files SET page_count = 'not a number' WHERE id = ?`, pdf.ID)
		require.NoError(t, err)
		rec := a.do(http.MethodGet, fmt.Sprintf("/files/%d/annotations", pdf.ID), nil)
		assert.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
	})

	t.Run("deletion lookup", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		a := newAPI(t, f.db, f.user("reader"))
		_, err := f.db.ExecContext(ctx, `DROP TABLE annotation_deletions`)
		require.NoError(t, err)
		rec := a.update(999999, map[string]any{"note": "x"})
		assert.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
	})

	t.Run("book lookup", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		a := newAPI(t, f.db, f.user("reader"))
		_, err := f.db.ExecContext(ctx, `PRAGMA foreign_keys = OFF`)
		require.NoError(t, err)
		_, err = f.db.ExecContext(ctx, `UPDATE books SET library_id = 'not a number' WHERE id = ?`, f.book.ID)
		require.NoError(t, err)
		rec := a.do(http.MethodGet, fmt.Sprintf("/books/%d/annotations", f.book.ID), nil)
		assert.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
	})
}
