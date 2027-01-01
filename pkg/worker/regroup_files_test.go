package worker

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/binder"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/cbzpages"
	"github.com/shishobooks/shisho/pkg/config"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/pdfpages"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/sidecar"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newBooksServer serves the books routes with the worker as their scanner,
// for an admin with access to every library.
func newBooksServer(t *testing.T, tc *testContext) *echo.Echo {
	t.Helper()

	e := echo.New()
	b, err := binder.New()
	require.NoError(t, err)
	e.Binder = b
	e.HTTPErrorHandler = errcodes.NewHandler().Handle

	user := &models.User{Username: "admin", PasswordHash: "x", RoleID: 1, IsActive: true}
	_, err = tc.db.NewInsert().Model(user).Exec(tc.ctx)
	require.NoError(t, err)
	require.NoError(t, tc.db.NewSelect().Model(user).Relation("Role").Relation("Role.Permissions").WherePK().Scan(tc.ctx))
	user.LibraryAccess = []*models.UserLibraryAccess{{UserID: user.ID}}

	cfg := config.NewForTest()
	cfg.CacheDir = t.TempDir()
	authMiddleware := auth.NewMiddleware(auth.NewService(tc.db, cfg.JWTSecret, cfg.SessionDuration()))
	g := e.Group("/books", func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			auth.SetUser(c, user)
			return next(c)
		}
	})
	books.RegisterRoutes(g, tc.db, cfg, authMiddleware, tc.worker, nil, nil,
		books.NewService(tc.db, appsettings.NewService(tc.db)),
		cbzpages.NewCache(cfg.CacheDir), pdfpages.NewCache(cfg.CacheDir, cfg.PDFRenderDPI, cfg.PDFRenderQuality), nil)
	return e
}

func postJSON(ctx context.Context, t *testing.T, e *echo.Echo, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	payload := "{}"
	if body != nil {
		data, err := json.Marshal(body)
		require.NoError(t, err)
		payload = string(data)
	}
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, strings.NewReader(payload))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func filesByID(files []*models.File) map[int]*models.File {
	out := make(map[int]*models.File, len(files))
	for _, f := range files {
		out[f.ID] = f
	}
	return out
}

// Splitting a File of two M4Bs gives each its own File pinned split, with
// the reading record moved by time. A fresh Scan keeps them apart, a third
// part arriving later becomes a File of its own, and a Resync reset keeps
// the pin.
func TestSplitAudioFile_PinsHoldAndTheRecordMovesByTime(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	e := newBooksServer(t, tc)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Split Book")
	part := func(name string) string {
		return testgen.GenerateM4B(t, dir, name, testgen.M4BOptions{Title: "Split Book", Composer: "Narrator", Duration: 4})
	}
	part1 := part("Part 1.m4b")
	part2 := part("Part 2.m4b")
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	original := files[0]
	require.Equal(t, []string{"Part 1.m4b", "Part 2.m4b"}, trackNames(original))
	firstDuration := original.Tracks[0].DurationSeconds

	reader := tc.newReader()
	now := time.Now().UTC()
	tc.exec(`INSERT INTO annotations (user_id, file_id, seconds, kind, source) VALUES (?, ?, 1, 'bookmark', 'web')`, reader.userID, original.ID)
	tc.exec(`INSERT INTO annotations (user_id, file_id, seconds, kind, source) VALUES (?, ?, ?, 'bookmark', 'web')`, reader.userID, original.ID, firstDuration+2)
	tc.exec(`INSERT INTO reading_positions (user_id, file_id, seconds, percentage, source, occurred_at) VALUES (?, ?, ?, 0.75, 'web', ?)`,
		reader.userID, original.ID, firstDuration+3, now)

	rec := postJSON(tc.ctx, t, e, "/books/files/"+strconv.Itoa(original.ID)+"/split", nil)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	files = tc.mainAudioFiles()
	require.Len(t, files, 2)
	byID := filesByID(files)
	first := byID[original.ID]
	require.NotNil(t, first, "the first Track's File keeps the File's id")
	assert.Equal(t, part1, first.Filepath)
	assert.Equal(t, models.FileGroupingSplit, first.Grouping)
	var second *models.File
	for _, f := range files {
		if f.ID != original.ID {
			second = f
		}
	}
	assert.Equal(t, part2, second.Filepath)
	assert.Equal(t, models.FileGroupingSplit, second.Grouping)
	// Both hold one embedded title, so their file names tell them apart.
	assert.Equal(t, "Split Book - Part 1", deref(first.Name))
	assert.Equal(t, "Split Book - Part 2", deref(second.Name))
	// Each File's chapters are its own Track's, not the old File's, which
	// its Sidecar still held.
	assert.Len(t, tc.listChapters(first.ID), 1)
	assert.Len(t, tc.listChapters(second.ID), 1)
	assert.Equal(t, []string{"Narrator"}, narratorNames(second))
	require.NotNil(t, second.AudiobookDurationSeconds)
	assert.InDelta(t, 4, *second.AudiobookDurationSeconds, 0.3)

	var bookmarks []*models.Bookmark
	require.NoError(t, tc.db.NewSelect().Model(&bookmarks).Order("seconds").Scan(tc.ctx))
	require.Len(t, bookmarks, 2)
	assert.Equal(t, first.ID, bookmarks[0].FileID)
	assert.InDelta(t, 1, bookmarks[0].Seconds, 0.01)
	assert.Equal(t, second.ID, bookmarks[1].FileID)
	assert.InDelta(t, 2, bookmarks[1].Seconds, 0.01)

	var positions []*models.ReadingPosition
	require.NoError(t, tc.db.NewSelect().Model(&positions).Scan(tc.ctx))
	require.Len(t, positions, 1)
	assert.Equal(t, second.ID, positions[0].FileID)
	require.NotNil(t, positions[0].Seconds)
	assert.InDelta(t, 3, *positions[0].Seconds, 0.01)
	// The app feed hears the original File lost the position.
	var deleted bool
	require.NoError(t, tc.db.QueryRowContext(tc.ctx,
		`SELECT deleted FROM change_log_entries WHERE kind = 'reading_position' AND record_id = ? AND user_id = ?`,
		original.ID, reader.userID).Scan(&deleted))
	assert.True(t, deleted)

	// A fresh Scan keeps the split, and a part arriving later stays apart.
	require.NoError(t, tc.runScan())
	part("Part 3.m4b")
	require.NoError(t, tc.runScan())
	files = tc.mainAudioFiles()
	require.Len(t, files, 3)
	for _, f := range files {
		assert.Len(t, f.Tracks, 1, "file %d", f.ID)
	}
	assert.Equal(t, []string{"Part 1.m4b"}, trackNames(filesByID(files)[first.ID]))
	assert.Equal(t, []string{"Part 2.m4b"}, trackNames(filesByID(files)[second.ID]))
	assert.Equal(t, "Split Book - Part 2", deref(filesByID(files)[second.ID].Name), "a scan keeps the name")
	assert.Equal(t, models.DataSourceManual, deref(filesByID(files)[second.ID].NameSource))

	// A Resync reset never changes the grouping.
	rec = postJSON(tc.ctx, t, e, "/books/files/"+strconv.Itoa(second.ID)+"/resync", map[string]string{"mode": "reset"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, tc.runScan())
	files = tc.mainAudioFiles()
	require.Len(t, files, 3)
	assert.Equal(t, models.FileGroupingSplit, filesByID(files)[second.ID].Grouping)
	assert.Equal(t, "Split Book", deref(filesByID(files)[second.ID].Name), "a reset brings the embedded title back")
}

// Files that are really separate books hold titles of their own, which name
// them better than their file names do.
func TestSplitAudioFile_OwnTitlesNameTheFiles(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	e := newBooksServer(t, tc)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Duology")
	testgen.GenerateM4B(t, dir, "a.m4b", testgen.M4BOptions{Title: "Book One", Composer: "Narrator", Duration: 2})
	testgen.GenerateM4B(t, dir, "b.m4b", testgen.M4BOptions{Title: "Book Two", Composer: "Narrator", Duration: 2})
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)

	rec := postJSON(tc.ctx, t, e, "/books/files/"+strconv.Itoa(files[0].ID)+"/split", nil)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	names := map[string]string{}
	for _, f := range tc.mainAudioFiles() {
		names[filepath.Base(f.Filepath)] = deref(f.Name)
		require.NotNil(t, f.NameSource)
		assert.Equal(t, models.DataSourceM4BMetadata, *f.NameSource)
	}
	assert.Equal(t, map[string]string{"a.m4b": "Book One", "b.m4b": "Book Two"}, names)
}

func TestSplitFileNames(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		paths    []string
		embedded []string
		want     []string
		book     string
	}{
		{"file names that hold the title", []string{"/b/Tidewater - Part 1.m4b", "/b/Tidewater (Abridged).m4b"}, []string{"Tidewater", "Tidewater"}, []string{"Tidewater - Part 1", "Tidewater (Abridged)"}, ""},
		{"file names without the title", []string{"/b/01 Departure.mp3", "/b/02 Crossing.mp3"}, []string{"Lantern Road", "Lantern Road"}, []string{"Lantern Road - 01 Departure", "Lantern Road - 02 Crossing"}, ""},
		{"organized names lose the narrator and get the full title back", []string{"/b/Dune Part One {Ned} - 01.mp3", "/b/Dune Part One {Ned} - 02.mp3"}, []string{"Dune: Part One", "Dune: Part One"}, []string{"Dune: Part One - 01", "Dune: Part One - 02"}, ""},
		{"names two discs share number in play order", []string{"/b/CD1/01.mp3", "/b/CD1/02.mp3", "/b/CD2/01.mp3"}, []string{"Book", "Book", "Book"}, []string{"Book - 01", "Book - 02", "Book - 03"}, ""},
		{"a title alone to its Track is left to the scan", []string{"/b/a.m4b", "/b/b.m4b", "/b/c.m4b"}, []string{"Set", "Other", "set"}, []string{"Set - a", "", "set - c"}, ""},
		{"no embedded title", []string{"/b/one.mp3", "/b/two.mp3"}, []string{"", ""}, []string{"The Book - one", "The Book - two"}, ""},
		{"a title inside another word isn't the title", []string{"/b/Items 1.mp3", "/b/Items 2.mp3"}, []string{"It", "It"}, []string{"It - Items 1", "It - Items 2"}, ""},
		{"file names that hold the Book title", []string{"/b/Tidewater {Ned} - 01.m4b", "/b/Tidewater {Ned} - 02.m4b"}, []string{"Tidewater (Unabridged)", "Tidewater (Unabridged)"}, []string{"Tidewater - 01", "Tidewater - 02"}, "Tidewater"},
		{"file names that hold the title as it is", []string{"/b/Dune: Part One - 01.m4b", "/b/Dune: Part One - 02.m4b"}, []string{"Dune: Part One", "Dune: Part One"}, []string{"Dune: Part One - 01", "Dune: Part One - 02"}, ""},
		{"a colon typed as a dash", []string{"/b/Dune - Part One - 01.mp3", "/b/Dune - Part One - 02.mp3"}, []string{"Dune: Part One", "Dune: Part One"}, []string{"Dune: Part One - 01", "Dune: Part One - 02"}, ""},
		{"a curly apostrophe", []string{"/b/Ender's Game Part 1.m4b", "/b/Ender's Game Part 2.m4b"}, []string{"Ender’s Game", "Ender’s Game"}, []string{"Ender’s Game Part 1", "Ender’s Game Part 2"}, ""},
		{"a decomposed accent", []string{"/b/Café - 1.m4b", "/b/Café - 2.m4b"}, []string{"Café", "Café"}, []string{"Café - 1", "Café - 2"}, ""},
		{"a long title that organizing cuts short", []string{"/b/" + strings.Repeat("日", 66) + " - 01.m4b", "/b/" + strings.Repeat("日", 66) + " - 02.m4b"}, []string{strings.Repeat("日", 67), strings.Repeat("日", 67)}, []string{strings.Repeat("日", 67) + " - 01", strings.Repeat("日", 67) + " - 02"}, ""},
		{"a title organizing took characters out of", []string{"/b/Catch-2212 - 01.mp3", "/b/Catch-2212 - 02.mp3"}, []string{"Catch-22:1/2", "Catch-22:1/2"}, []string{"Catch-22:1/2 - 01", "Catch-22:1/2 - 02"}, ""},
		{"a title ending in punctuation", []string{"/b/Tidewater (Unabridged) - 01.m4b", "/b/Tidewater (Unabridged) - 02.m4b"}, []string{"Tidewater (Unabridged)", "Tidewater (Unabridged)"}, []string{"Tidewater (Unabridged) - 01", "Tidewater (Unabridged) - 02"}, ""},
		{"a title ending in more punctuation than the name", []string{"/b/Stop! - 01.m4b", "/b/Stop! - 02.m4b"}, []string{"Stop!!", "Stop!!"}, []string{"Stop!! - 01", "Stop!! - 02"}, ""},
		{"a title of punctuation alone", []string{"/b/!!! - 01.m4b", "/b/!!! - 02.m4b"}, []string{"!!!", "!!!"}, []string{"!!! - 01", "!!! - 02"}, ""},
		{"a title ending in a vowel sign", []string{"/b/किताबे - 01.m4b", "/b/किताबे - 02.m4b"}, []string{"किताबे", "किताबे"}, []string{"किताबे - 01", "किताबे - 02"}, ""},
		{"titles that differ in case alone", []string{"/b/a.m4b", "/b/b.m4b"}, []string{"ΦΩΣ", "φως"}, []string{"ΦΩΣ - a", "φως - b"}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, splitFileNames(tt.paths, tt.embedded, cmp.Or(tt.book, "The Book")))
		})
	}
}

// Edited chapters move with the Track they start in, shifted to its start.
func TestSplitAudioFile_EditedChaptersFollowTheirTrack(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	e := newBooksServer(t, tc)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Chaptered")
	for _, name := range []string{"Part 1.m4b", "Part 2.m4b"} {
		testgen.GenerateM4B(t, dir, name, testgen.M4BOptions{Title: "Chaptered", Composer: "Narrator", Duration: 4})
	}
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	file := files[0]
	firstMs := int64(file.Tracks[0].DurationSeconds * 1000)

	now := time.Now().UTC()
	tc.exec(`DELETE FROM chapters WHERE file_id = ?`, file.ID)
	tc.exec(`INSERT INTO chapters (file_id, title, sort_order, start_timestamp_ms, created_at, updated_at) VALUES (?, 'Opening', 0, 0, ?, ?)`, file.ID, now, now)
	tc.exec(`INSERT INTO chapters (file_id, title, sort_order, start_timestamp_ms, created_at, updated_at) VALUES (?, 'Later', 1, ?, ?, ?)`, file.ID, firstMs+1500, now, now)
	tc.exec(`UPDATE files SET chapter_source = ? WHERE id = ?`, models.DataSourceManual, file.ID)

	rec := postJSON(tc.ctx, t, e, "/books/files/"+strconv.Itoa(file.ID)+"/split", nil)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	files = tc.mainAudioFiles()
	require.Len(t, files, 2)
	for _, f := range files {
		chapters := tc.listChapters(f.ID)
		if f.ID == file.ID {
			assert.Equal(t, []string{"Opening"}, chapterTitles(chapters))
			continue
		}
		assert.Equal(t, []string{"Later"}, chapterTitles(chapters))
		assert.InDelta(t, 1.5, chapterStartsSeconds(chapters)[0], 0.01)
		require.NotNil(t, f.ChapterSource)
		assert.Equal(t, models.DataSourceManual, *f.ChapterSource)
	}
}

// Combining two M4Bs of different narrators, in the order the user gives,
// makes one File pinned combined that takes the other's reading record as
// an automatic merge does. A fresh Scan keeps it despite the narrators, a
// Track removed from disk leaves the rest, and a Resync reset keeps the pin.
func TestCombineAudioFiles_PinsHoldAndTheRecordCarriesOver(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	e := newBooksServer(t, tc)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Two Narrators")
	partA := testgen.GenerateM4B(t, dir, "A.m4b", testgen.M4BOptions{Title: "Two Narrators", Composer: "One Narrator", Duration: 4})
	partB := testgen.GenerateM4B(t, dir, "B.m4b", testgen.M4BOptions{Title: "Two Narrators", Composer: "Other Narrator", Duration: 4})
	testgen.GenerateM4B(t, dir, "C.m4b", testgen.M4BOptions{Title: "Two Narrators", Composer: "Third Narrator", Duration: 4})
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 3)
	byPath := map[string]*models.File{}
	for _, f := range files {
		byPath[f.Filepath] = f
	}
	a, b := byPath[partA], byPath[partB]
	require.NotNil(t, a)
	require.NotNil(t, b)
	bDuration := *b.AudiobookDurationSeconds

	reader := tc.newReader()
	tc.exec(`INSERT INTO annotations (user_id, file_id, seconds, kind, source) VALUES (?, ?, 1, 'bookmark', 'web')`, reader.userID, a.ID)
	tc.exec(`INSERT INTO reading_positions (user_id, file_id, seconds, percentage, source, occurred_at) VALUES (?, ?, 2, 0.5, 'web', ?)`,
		reader.userID, a.ID, time.Now().UTC())

	// B first: the order is the user's, not the paths'.
	rec := postJSON(tc.ctx, t, e, "/books/"+strconv.Itoa(b.BookID)+"/combine-files", books.CombineFilesPayload{FileIDs: []int{b.ID, a.ID}})
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	files = tc.mainAudioFiles()
	require.Len(t, files, 2)
	combined := filesByID(files)[b.ID]
	require.NotNil(t, combined, "the first File listed keeps its id")
	assert.Equal(t, models.FileGroupingCombined, combined.Grouping)
	assert.Equal(t, []string{"B.m4b", "A.m4b"}, trackNames(combined))
	assert.InDelta(t, 8, *combined.AudiobookDurationSeconds, 0.6)
	// No narrator is left that nothing names.
	orphans, err := tc.db.NewSelect().Table("persons").
		Where("id NOT IN (SELECT person_id FROM narrators) AND id NOT IN (SELECT person_id FROM authors)").
		Count(tc.ctx)
	require.NoError(t, err)
	assert.Zero(t, orphans)
	// Chapters cover both Files, though B's Sidecar held only its own.
	chapters := tc.listChapters(combined.ID)
	require.Len(t, chapters, 2)
	assert.InDelta(t, bDuration, chapterStartsSeconds(chapters)[1], 0.3)

	var bookmark models.Bookmark
	require.NoError(t, tc.db.NewSelect().Model(&bookmark).Scan(tc.ctx))
	assert.Equal(t, combined.ID, bookmark.FileID)
	assert.InDelta(t, bDuration+1, bookmark.Seconds, 0.01)
	var position models.ReadingPosition
	require.NoError(t, tc.db.NewSelect().Model(&position).Scan(tc.ctx))
	assert.Equal(t, combined.ID, position.FileID)
	require.NotNil(t, position.Seconds)
	assert.InDelta(t, bDuration+2, *position.Seconds, 0.01)

	// A fresh Scan keeps the Files together although their narrators differ.
	require.NoError(t, tc.runScan())
	files = tc.mainAudioFiles()
	require.Len(t, files, 2)
	assert.Equal(t, []string{"B.m4b", "A.m4b"}, trackNames(filesByID(files)[combined.ID]))

	// A Resync reset keeps the pin.
	rec = postJSON(tc.ctx, t, e, "/books/files/"+strconv.Itoa(combined.ID)+"/resync", map[string]string{"mode": "reset"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, tc.runScan())
	files = tc.mainAudioFiles()
	require.Len(t, files, 2)
	assert.Equal(t, models.FileGroupingCombined, filesByID(files)[combined.ID].Grouping)
	assert.Equal(t, []string{"B.m4b", "A.m4b"}, trackNames(filesByID(files)[combined.ID]))

	// Losing a Track keeps the rest.
	require.NoError(t, os.Remove(partB))
	require.NoError(t, tc.runScan())
	files = tc.mainAudioFiles()
	require.Len(t, files, 2)
	kept := filesByID(files)[combined.ID]
	require.NotNil(t, kept)
	assert.Equal(t, []string{"A.m4b"}, trackNames(kept))
	assert.Equal(t, models.FileGroupingCombined, kept.Grouping)
}

// Split and Combine refuse Files they can't regroup.
func TestSplitAndCombine_Refusals(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	e := newBooksServer(t, tc)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Mixed")
	m4b := testgen.GenerateM4B(t, dir, "Book.m4b", testgen.M4BOptions{Title: "Mixed", Composer: "Narrator", Duration: 2})
	mp3 := testgen.GenerateMP3(t, dir, "Book.mp3", testgen.MP3Options{Album: "Mixed", Composer: "Narrator", Duration: 2})
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 2)
	byPath := map[string]*models.File{}
	for _, f := range files {
		byPath[f.Filepath] = f
	}
	single := byPath[m4b]
	require.NotNil(t, single)
	require.NotNil(t, byPath[mp3])

	errorCode := func(rec *httptest.ResponseRecorder) string {
		var body errcodes.ErrorResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), rec.Body.String())
		return body.Error.Code
	}

	rec := postJSON(tc.ctx, t, e, "/books/files/"+strconv.Itoa(single.ID)+"/split", nil)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	assert.Equal(t, "invalid_state", errorCode(rec))

	combine := "/books/" + strconv.Itoa(single.BookID) + "/combine-files"
	rec = postJSON(tc.ctx, t, e, combine, books.CombineFilesPayload{FileIDs: []int{single.ID, byPath[mp3].ID}})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	assert.Equal(t, "invalid_state", errorCode(rec))

	rec = postJSON(tc.ctx, t, e, combine, books.CombineFilesPayload{FileIDs: []int{single.ID}})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	assert.Equal(t, "validation_error", errorCode(rec))

	rec = postJSON(tc.ctx, t, e, combine, books.CombineFilesPayload{FileIDs: []int{single.ID, single.ID}})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	assert.Equal(t, "validation_error", errorCode(rec))

	assert.Len(t, tc.mainAudioFiles(), 2, "a refusal changes nothing")
}

// A chapter goes to the Track it starts in, and a child that starts in a
// later Track becomes a chapter of that Track's own.
func TestSplitEditedChapters_NestedChaptersFollowTheirOwnStart(t *testing.T) {
	t.Parallel()
	ms := func(s int64) *int64 { v := s * 1000; return &v }
	parentID := 1
	manual := models.DataSourceManual
	file := &models.File{
		ChapterSource: &manual,
		Tracks:        []*models.FileTrack{{DurationSeconds: 100}, {DurationSeconds: 100}},
		Chapters: []*models.Chapter{
			{ID: 1, Title: "Part", SortOrder: 0, StartTimestampMs: ms(10)},
			{ID: 2, Title: "A", ParentID: &parentID, SortOrder: 0, StartTimestampMs: ms(20)},
			{ID: 3, Title: "B", ParentID: &parentID, SortOrder: 1, StartTimestampMs: ms(110)},
			{ID: 4, Title: "C", SortOrder: 1, StartTimestampMs: ms(150)},
		},
	}

	parts, source := splitEditedChapters(file)

	assert.Equal(t, models.DataSourceManual, source)
	require.Len(t, parts, 2)
	require.Len(t, parts[0], 1)
	assert.Equal(t, "Part", parts[0][0].Title)
	assert.Equal(t, int64(10000), *parts[0][0].StartTimestampMs)
	require.Len(t, parts[0][0].Children, 1)
	assert.Equal(t, "A", parts[0][0].Children[0].Title)
	require.Len(t, parts[1], 2)
	assert.Equal(t, "B", parts[1][0].Title)
	assert.Equal(t, int64(10000), *parts[1][0].StartTimestampMs)
	assert.Equal(t, "C", parts[1][1].Title)
	assert.Equal(t, int64(50000), *parts[1][1].StartTimestampMs)
}

// With Organize file structure on, a folder of MP3s copied into the library
// gets an organized folder and numbered Track names, a Split leaves each
// File's Track where its row says, and Combining them back numbers them
// again, with the cover following the first Track.
func TestSplitAndCombine_Organized(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	e := newBooksServer(t, tc)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibraryWithOptions([]string{libraryPath}, true)
	incoming := testgen.CreateSubDir(t, libraryPath, "Incoming")
	common := testgen.MP3Options{Album: "Organized Book", Artist: "Ann Author", Composer: "Nia Narrator", Duration: 1}
	for _, tr := range []struct{ name, track string }{{"a.mp3", "1/2"}, {"b.mp3", "2/2"}} {
		opts := common
		opts.Track = tr.track
		opts.HasCover = tr.track == "1/2"
		testgen.GenerateMP3(t, incoming, tr.name, opts)
	}
	require.NoError(t, tc.runScan())

	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	file := files[0]
	folder := filepath.Join(libraryPath, "[Ann Author] Organized Book")
	want := []string{
		filepath.Join(folder, "Organized Book {Nia Narrator} - 01.mp3"),
		filepath.Join(folder, "Organized Book {Nia Narrator} - 02.mp3"),
	}
	assert.Equal(t, want, models.TrackPaths(file.Tracks))
	assert.NoDirExists(t, incoming)

	rec := postJSON(tc.ctx, t, e, "/books/files/"+strconv.Itoa(file.ID)+"/split", nil)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	files = tc.mainAudioFiles()
	require.Len(t, files, 2)
	ids := make([]int, 0, len(files))
	splitPaths := make([]string, 0, len(files))
	for _, f := range files {
		splitPaths = append(splitPaths, filepath.Base(f.Filepath))
		require.Len(t, f.Tracks, 1)
		assert.Equal(t, f.Filepath, f.Tracks[0].Filepath)
		assert.FileExists(t, f.Filepath)
		ids = append(ids, f.ID)
	}
	assert.ElementsMatch(t, []string{"Organized Book - 01 {Nia Narrator}.mp3", "Organized Book - 02 {Nia Narrator}.mp3"}, splitPaths)

	rec = postJSON(tc.ctx, t, e, "/books/"+strconv.Itoa(file.BookID)+"/combine-files", books.CombineFilesPayload{FileIDs: ids})
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	combined := files[0]
	assert.Equal(t, file.ID, combined.ID)
	assert.Equal(t, want, models.TrackPaths(combined.Tracks))
	assert.Equal(t, "Organized Book", deref(combined.Name), "a part's name doesn't name the whole")
	assert.Equal(t, []string{"Track 1", "Track 2"}, chapterTitles(tc.listChapters(combined.ID)))
	for _, p := range want {
		assert.FileExists(t, p)
	}
	require.NotNil(t, combined.CoverImageFilename)
	assert.True(t, strings.HasPrefix(*combined.CoverImageFilename, filepath.Base(want[0])+".cover"), *combined.CoverImageFilename)
}

// A Book whose Sidecars a rename marked stale has them written from what is
// stored when the regroup's scan reads them. What is stored holds no
// chapters of the File as it was, so each File still gets its own.
func TestSplitAndCombine_StaleSidecarsKeepTheFilesOwnChapters(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	e := newBooksServer(t, tc)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Stale Book")
	for _, name := range []string{"Part 1.m4b", "Part 2.m4b"} {
		testgen.GenerateM4B(t, dir, name, testgen.M4BOptions{Title: "Stale Book", Composer: "Narrator", Duration: 4})
	}
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	original := files[0]
	require.Len(t, tc.listChapters(original.ID), 2)
	markStale := func() {
		tc.exec(`UPDATE books SET sidecars_stale_at = ? WHERE id = ?`, time.Now().UTC(), original.BookID)
	}

	markStale()
	rec := postJSON(tc.ctx, t, e, "/books/files/"+strconv.Itoa(original.ID)+"/split", nil)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	files = tc.mainAudioFiles()
	require.Len(t, files, 2)
	ids := make([]int, 0, len(files))
	for _, f := range files {
		assert.Len(t, tc.listChapters(f.ID), 1, "file %d", f.ID)
		ids = append(ids, f.ID)
	}

	// The combined File gets both Tracks' chapters, not only the first's.
	markStale()
	slices.Sort(ids)
	rec = postJSON(tc.ctx, t, e, "/books/"+strconv.Itoa(original.BookID)+"/combine-files", books.CombineFilesPayload{FileIDs: ids})
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Len(t, tc.listChapters(files[0].ID), 2)
}

// A Split reads each Track once: what it reads to name the Files is what
// their scans use.
func TestSplitAudioFile_ReadsEachTrackOnce(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	e := newBooksServer(t, tc)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Once Split")
	for _, tr := range []string{"1", "2"} {
		testgen.GenerateMP3(t, dir, "0"+tr+".mp3", testgen.MP3Options{Album: "Once Split", Track: tr, Disc: "1", Duration: 1, HasCover: true})
	}
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)

	var mu sync.Mutex
	parses := map[string]int{}
	tc.worker.beforeParseAudioTrack = func(path string) {
		mu.Lock()
		defer mu.Unlock()
		parses[filepath.Base(path)]++
	}
	rec := postJSON(tc.ctx, t, e, "/books/files/"+strconv.Itoa(files[0].ID)+"/split", nil)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	require.Len(t, tc.mainAudioFiles(), 2)
	for _, f := range tc.mainAudioFiles() {
		assert.NotNil(t, f.CoverImageFilename, "file %s keeps its cover", f.Filepath)
	}
	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, map[string]int{"01.mp3": 1, "02.mp3": 1}, parses)
}

// A Split whose request goes away stops reading Tracks and changes nothing.
func TestSplitAudioFile_StopsWhenCanceled(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Canceled Split")
	for _, tr := range []string{"1", "2", "3"} {
		testgen.GenerateMP3(t, dir, "0"+tr+".mp3", testgen.MP3Options{Album: "Canceled Split", Track: tr, Disc: "1", Duration: 1})
	}
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)

	ctx, cancel := context.WithCancel(tc.ctx)
	defer cancel()
	parses := 0
	tc.worker.beforeParseAudioTrack = func(string) {
		parses++
		cancel()
	}
	_, err := tc.worker.SplitAudioFile(ctx, files[0].ID)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, parses)
	assert.Len(t, tc.mainAudioFiles(), 1)
}

// A name the user gave the whole File stands in for the title its Tracks
// share, and Combining Files that all have one name keeps it.
func TestSplitAndCombine_TheUsersNameForTheWhole(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	e := newBooksServer(t, tc)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Lantern Road")
	testgen.GenerateMP3(t, dir, "01 Departure.mp3", testgen.MP3Options{Album: "Lantern Road", Track: "1", Disc: "1", Duration: 1})
	testgen.GenerateMP3(t, dir, "02 Crossing.mp3", testgen.MP3Options{Album: "Lantern Road", Track: "2", Disc: "1", Duration: 1})
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	rename := func(f *models.File, name string) {
		manual := models.DataSourceManual
		f.Name, f.NameSource = &name, &manual
		require.NoError(t, tc.bookService.UpdateFile(tc.ctx, f, books.UpdateFileOptions{Columns: []string{"name", "name_source"}}))
	}
	rename(files[0], "Lantern Road: Deluxe")

	rec := postJSON(tc.ctx, t, e, "/books/files/"+strconv.Itoa(files[0].ID)+"/split", nil)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	files = tc.mainAudioFiles()
	names := make([]string, 0, len(files))
	ids := make([]int, 0, len(files))
	for _, f := range files {
		names = append(names, deref(f.Name))
		ids = append(ids, f.ID)
	}
	assert.ElementsMatch(t, []string{"Lantern Road: Deluxe - 01 Departure", "Lantern Road: Deluxe - 02 Crossing"}, names)

	for _, f := range files {
		rename(f, "Lantern Road: Deluxe")
	}
	rec = postJSON(tc.ctx, t, e, "/books/"+strconv.Itoa(files[0].BookID)+"/combine-files", books.CombineFilesPayload{FileIDs: ids})
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, "Lantern Road: Deluxe", deref(files[0].Name), "a name every File has is the whole's")
}

// Each File a Split makes is scanned with what is on disk now, even after
// the scan of another moved the Book's folder.
func TestSplitAudioFile_OrganizedFilesScanAfterTheFolderMoves(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	e := newBooksServer(t, tc)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibraryWithOptions([]string{libraryPath}, true)
	dir := testgen.CreateSubDir(t, libraryPath, "Duology")
	testgen.GenerateM4B(t, dir, "a.m4b", testgen.M4BOptions{Title: "Book One", Album: "Duology", Artist: "Ann Author", Composer: "Narrator", Duration: 2})
	testgen.GenerateM4B(t, dir, "b.m4b", testgen.M4BOptions{Title: "Book Two", Album: "Duology", Artist: "Ann Author", Composer: "Narrator", Duration: 2})
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)

	rec := postJSON(tc.ctx, t, e, "/books/files/"+strconv.Itoa(files[0].ID)+"/split", nil)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	files = tc.mainAudioFiles()
	require.Len(t, files, 2)
	for _, f := range files {
		assert.Nil(t, f.ScanError, "file %s: %s", f.Filepath, deref(f.ScanError))
		assert.FileExists(t, f.Filepath)
		require.Len(t, f.Tracks, 1)
		assert.Equal(t, f.Filepath, f.Tracks[0].Filepath)
	}
}

// reorderTracks asks the books routes to play file's Tracks in the order of
// the given indexes into its current Tracks, from a list of them as file
// has them.
func reorderTracks(t *testing.T, tc *testContext, e *echo.Echo, file *models.File, order ...int) *httptest.ResponseRecorder {
	t.Helper()
	listed := make([]int, len(file.Tracks))
	for i, tr := range file.Tracks {
		listed[i] = tr.ID
	}
	ids := make([]int, len(order))
	for i, at := range order {
		ids[i] = listed[at]
	}
	return postJSON(tc.ctx, t, e, "/books/files/"+strconv.Itoa(file.ID)+"/reorder-tracks", books.ReorderTracksPayload{ListedTrackIDs: listed, TrackIDs: ids})
}

// threeTrackBook makes a folder of three MP3s of 2s, 3s and 4s, numbered in
// that order, the first with a cover, and scans it into one File. With
// titled, they are titled Alpha, Beta and Gamma.
func threeTrackBook(t *testing.T, tc *testContext, libraryPath string, titled bool) *models.File {
	t.Helper()
	dir := testgen.CreateSubDir(t, libraryPath, "Incoming")
	for i, tr := range []struct {
		title    string
		duration float64
	}{{"Alpha", 2}, {"Beta", 3}, {"Gamma", 4}} {
		opts := testgen.MP3Options{
			Album: "Reordered", Artist: "Ann Author", Composer: "Nia Narrator",
			Track: strconv.Itoa(i+1) + "/3", Duration: tr.duration, HasCover: i == 0,
		}
		if titled {
			opts.Title = tr.title
		}
		testgen.GenerateMP3(t, dir, "0"+strconv.Itoa(i+1)+".mp3", opts)
	}
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	require.Len(t, files[0].Tracks, 3)
	return files[0]
}

func trackIDs(f *models.File) []int {
	ids := make([]int, len(f.Tracks))
	for i, t := range f.Tracks {
		ids[i] = t.ID
	}
	return ids
}

// Reordering a File's Tracks moves every Bookmark, every user's Reading
// Position, each Reading Session, and the edited chapters with the Track
// they were in, and pins the File, so a Scan and a Resync reset keep the
// order. A library that doesn't organize keeps the Tracks' names.
func TestReorderAudioTracks_TheRecordMovesWithItsTrack(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	e := newBooksServer(t, tc)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	file := threeTrackBook(t, tc, libraryPath, true)
	require.Equal(t, []string{"01.mp3", "02.mp3", "03.mp3"}, trackNames(file))
	dA, dB, dC := file.Tracks[0].DurationSeconds, file.Tracks[1].DurationSeconds, file.Tracks[2].DurationSeconds
	total := dA + dB + dC

	reader := tc.newReader()
	other := &models.User{Username: "other listener", PasswordHash: "x", RoleID: 2, IsActive: true}
	_, err := tc.db.NewInsert().Model(other).Exec(tc.ctx)
	require.NoError(t, err)
	now := time.Now().UTC()
	tc.exec(`INSERT INTO annotations (user_id, file_id, seconds, kind, source) VALUES (?, ?, 1, 'bookmark', 'web'), (?, ?, ?, 'bookmark', 'web'), (?, ?, ?, 'bookmark', 'web')`,
		reader.userID, file.ID, reader.userID, file.ID, dA+1, reader.userID, file.ID, dA+dB+1)
	tc.exec(`INSERT INTO reading_positions (user_id, file_id, seconds, percentage, source, occurred_at) VALUES (?, ?, ?, ?, 'web', ?)`,
		reader.userID, file.ID, dA+0.5, (dA+0.5)/total, now)
	tc.exec(`INSERT INTO reading_positions (user_id, file_id, percentage, source, occurred_at) VALUES (?, ?, ?, 'web', ?)`,
		other.ID, file.ID, (dA+dB+1)/total, now)
	// A Session from Alpha into Beta.
	tc.exec(`INSERT INTO reading_sessions (user_id, file_id, source, started_at, ended_at, start_percentage, end_percentage, measured, kind, duration)
		VALUES (?, ?, 'web', ?, ?, ?, ?, 1, 'listening', 2)`, reader.userID, file.ID, now, now, 1/total, (dA+1)/total)
	tc.exec(`DELETE FROM chapters WHERE file_id = ?`, file.ID)
	for i, ch := range []struct {
		title string
		start float64
	}{{"Opening", 0}, {"Middle", dA + 0.5}, {"Gamma", dA + dB}} {
		// Cut to whole milliseconds, as a scan cuts the chapter at a Track's
		// start, which can then fall just before the Track.
		tc.exec(`INSERT INTO chapters (file_id, title, sort_order, start_timestamp_ms, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			file.ID, ch.title, i, int64(ch.start*1000), now, now)
	}
	tc.exec(`UPDATE files SET chapter_source = ? WHERE id = ?`, models.DataSourceManual, file.ID)

	// Gamma, then Alpha, then Beta.
	rec := reorderTracks(t, tc, e, file, 2, 0, 1)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	reordered := files[0]
	assert.Equal(t, file.ID, reordered.ID)
	assert.Equal(t, []string{"03.mp3", "01.mp3", "02.mp3"}, trackNames(reordered), "a library that doesn't organize keeps the names")
	assert.Equal(t, models.FileGroupingCombined, reordered.Grouping)
	assert.Equal(t, filepath.Join(libraryPath, "Incoming", "03.mp3"), reordered.Filepath, "the File's path is its first Track's")
	require.NotNil(t, reordered.AudiobookDurationSeconds)
	assert.InDelta(t, total, *reordered.AudiobookDurationSeconds, 0.01)

	var bookmarks []float64
	require.NoError(t, tc.db.NewSelect().Table("annotations").Column("seconds").Order("id").Scan(tc.ctx, &bookmarks))
	assert.InDeltaSlice(t, []float64{dC + 1, dC + dA + 1, 1}, bookmarks, 0.01)

	var positions []*models.ReadingPosition
	require.NoError(t, tc.db.NewSelect().Model(&positions).Order("user_id").Scan(tc.ctx))
	require.Len(t, positions, 2)
	require.NotNil(t, positions[0].Seconds)
	assert.InDelta(t, dC+dA+0.5, *positions[0].Seconds, 0.01)
	assert.InDelta(t, (dC+dA+0.5)/total, positions[0].Percentage, 0.001)
	assert.Nil(t, positions[1].Seconds)
	assert.InDelta(t, 1/total, positions[1].Percentage, 0.001)

	var start, end float64
	require.NoError(t, tc.db.QueryRowContext(tc.ctx, `SELECT start_percentage, end_percentage FROM reading_sessions`).Scan(&start, &end))
	assert.InDelta(t, (dC+1)/total, start, 0.001)
	assert.InDelta(t, (dC+dA+1)/total, end, 0.001, "the Session keeps its length")

	chapters := tc.listChapters(file.ID)
	assert.Equal(t, []string{"Gamma", "Opening", "Middle"}, chapterTitles(chapters))
	assert.InDeltaSlice(t, []float64{0, dC, dC + dA + 0.5}, chapterStartsSeconds(chapters), 0.01)
	require.NotNil(t, reordered.ChapterSource)
	assert.Equal(t, models.DataSourceManual, *reordered.ChapterSource)

	// A Scan keeps the order the Tracks' numbers no longer give.
	require.NoError(t, tc.runScan())
	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, []string{"03.mp3", "01.mp3", "02.mp3"}, trackNames(files[0]))
	assert.Equal(t, []string{"Gamma", "Opening", "Middle"}, chapterTitles(tc.listChapters(file.ID)))

	// So does a Resync reset.
	rec = postJSON(tc.ctx, t, e, "/books/files/"+strconv.Itoa(file.ID)+"/resync", map[string]string{"mode": "reset"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, tc.runScan())
	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, []string{"03.mp3", "01.mp3", "02.mp3"}, trackNames(files[0]))
	assert.Equal(t, models.FileGroupingCombined, files[0].Grouping)
}

// In a library that organizes its files, reordering renames the Tracks so
// their numbers follow the new order, and the default chapters are rebuilt
// for it. A new first Track takes the File's cover, the user's own, and its
// Sidecar with it.
func TestReorderAudioTracks_Organized(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	e := newBooksServer(t, tc)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibraryWithOptions([]string{libraryPath}, true)
	file := threeTrackBook(t, tc, libraryPath, false)
	folder := filepath.Join(libraryPath, "[Ann Author] Reordered")
	want := []string{
		filepath.Join(folder, "Reordered {Nia Narrator} - 01.mp3"),
		filepath.Join(folder, "Reordered {Nia Narrator} - 02.mp3"),
		filepath.Join(folder, "Reordered {Nia Narrator} - 03.mp3"),
	}
	require.Equal(t, want, models.TrackPaths(file.Tracks))
	// The first scan named the chapters before organizing renamed the Tracks.
	require.Equal(t, []string{"01", "02", "03"}, chapterTitles(tc.listChapters(file.ID)))
	require.FileExists(t, sidecar.FileSidecarPath(want[0]))
	sizes := map[int]int64{}
	for _, tr := range file.Tracks {
		sizes[tr.ID] = tr.FilesizeBytes
	}
	dA, dC := file.Tracks[0].DurationSeconds, file.Tracks[2].DurationSeconds
	// The user chose a cover of their own.
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	userCover := buf.Bytes()
	require.NotNil(t, file.CoverImageFilename)
	cover := filepath.Join(folder, *file.CoverImageFilename)
	require.NoError(t, os.WriteFile(cover, userCover, 0o644))
	tc.exec(`UPDATE files SET cover_source = ? WHERE id = ?`, models.DataSourceManual, file.ID)

	// The last Track moves to the front.
	rec := reorderTracks(t, tc, e, file, 2, 0, 1)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	reordered := files[0]
	wantIDs := []int{file.Tracks[2].ID, file.Tracks[0].ID, file.Tracks[1].ID}
	assert.Equal(t, wantIDs, trackIDs(reordered), "each Track keeps its row")
	assert.Equal(t, want, models.TrackPaths(reordered.Tracks))
	assert.Equal(t, want[0], reordered.Filepath)
	for _, tr := range reordered.Tracks {
		stat, err := os.Stat(tr.Filepath)
		require.NoError(t, err)
		assert.Equal(t, sizes[tr.ID], stat.Size(), "%s holds its Track's audio", filepath.Base(tr.Filepath))
	}
	chapters := tc.listChapters(file.ID)
	assert.Equal(t, []string{"Track 1", "Track 2", "Track 3"}, chapterTitles(chapters))
	assert.InDeltaSlice(t, []float64{0, dC, dC + dA}, chapterStartsSeconds(chapters), 0.01)
	require.NotNil(t, reordered.CoverImageFilename)
	assert.Equal(t, filepath.Base(want[0])+".cover.png", *reordered.CoverImageFilename)
	data, err := os.ReadFile(filepath.Join(folder, *reordered.CoverImageFilename))
	require.NoError(t, err)
	assert.Equal(t, userCover, data, "the user's cover stays")
	assert.Equal(t, models.DataSourceManual, deref(reordered.CoverSource))
	assert.FileExists(t, sidecar.FileSidecarPath(want[0]))
	entries, err := os.ReadDir(folder)
	require.NoError(t, err)
	var sidecars []string
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".metadata.json") {
			sidecars = append(sidecars, entry.Name())
		}
	}
	assert.Len(t, sidecars, 2, "the File's Sidecar and the Book's, and no other: %v", sidecars)

	require.NoError(t, tc.runScan())
	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, wantIDs, trackIDs(files[0]))
	assert.Equal(t, want, models.TrackPaths(files[0].Tracks))
	assert.Equal(t, []string{"Track 1", "Track 2", "Track 3"}, chapterTitles(tc.listChapters(file.ID)))
}

// A chapter keeps the children that move with it, and one whose Track moves
// apart from its parent's becomes a chapter of its own.
func TestMoveEditedChapters_NestedChaptersStayWhileTheirTracksDo(t *testing.T) {
	t.Parallel()
	ms := func(s int64) *int64 { v := s * 1000; return &v }
	part, section := 1, 4
	manual := models.DataSourceManual
	file := &models.File{
		ChapterSource: &manual,
		Chapters: []*models.Chapter{
			{ID: 1, Title: "Part", SortOrder: 0, StartTimestampMs: ms(10)},
			{ID: 2, Title: "A", ParentID: &part, SortOrder: 0, StartTimestampMs: ms(20)},
			{ID: 3, Title: "B", ParentID: &part, SortOrder: 1, StartTimestampMs: ms(110)},
			{ID: 4, Title: "Section", ParentID: &part, SortOrder: 2, StartTimestampMs: ms(210)},
			{ID: 5, Title: "C", ParentID: &section, SortOrder: 0, StartTimestampMs: ms(220)},
		},
	}
	// Tracks of 100s each; the third and fourth swap, and the first two stay.
	moves := []reading.AudioTrackMove{
		{FromSeconds: 0, ToSeconds: 0},
		{FromSeconds: 100, ToSeconds: 100},
		{FromSeconds: 200, ToSeconds: 300},
		{FromSeconds: 300, ToSeconds: 200},
	}

	chapters, source := moveEditedChapters(file, moves)

	assert.Equal(t, models.DataSourceManual, source)
	require.Len(t, chapters, 2)
	assert.Equal(t, "Part", chapters[0].Title)
	assert.Equal(t, int64(10000), *chapters[0].StartTimestampMs)
	require.Len(t, chapters[0].Children, 2, "A and B stay where they were")
	assert.Equal(t, []string{"A", "B"}, []string{chapters[0].Children[0].Title, chapters[0].Children[1].Title})
	assert.Equal(t, "Section", chapters[1].Title)
	assert.Equal(t, int64(310000), *chapters[1].StartTimestampMs)
	require.Len(t, chapters[1].Children, 1, "C moves with its Section")
	assert.Equal(t, int64(320000), *chapters[1].Children[0].StartTimestampMs)
}

// A Book kept directly in a library folder keeps its Sidecar beside its
// File's first Track, so reordering another Track to the front takes the
// Sidecar to that Track. The Track that was first is still there, which
// a Scan's move takes for a copy, so the reorder moves the Sidecar itself.
func TestReorderAudioTracks_RootLevelBookSidecarFollowsTheFirstTrack(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	e := newBooksServer(t, tc)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	one := testgen.GenerateMP3(t, libraryPath, "One.mp3", testgen.MP3Options{Album: "One", Duration: 1})
	two := testgen.GenerateMP3(t, libraryPath, "Two.mp3", testgen.MP3Options{Album: "Two", Duration: 2})
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 2)
	byPath := map[string]*models.File{files[0].Filepath: files[0], files[1].Filepath: files[1]}
	first, second := byPath[one], byPath[two]
	require.NotNil(t, first)
	require.NotNil(t, second)
	// Move Two into One's Book, then combine them.
	_, err := tc.bookService.MoveFilesToBook(tc.ctx, books.MoveFilesOptions{FileIDs: []int{second.ID}, TargetBookID: &first.BookID, LibraryID: first.LibraryID})
	require.NoError(t, err)
	rec := postJSON(tc.ctx, t, e, "/books/"+strconv.Itoa(first.BookID)+"/combine-files", books.CombineFilesPayload{FileIDs: []int{first.ID, second.ID}})
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	require.Equal(t, one, files[0].Filepath)
	oldSidecar := sidecar.BookSidecarPath(one)
	require.FileExists(t, oldSidecar, "precondition: the Book's Sidecar is named after the first Track")

	rec = reorderTracks(t, tc, e, files[0], 1, 0)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	book, err := tc.bookService.RetrieveBook(tc.ctx, books.RetrieveBookOptions{ID: &files[0].BookID})
	require.NoError(t, err)
	assert.Equal(t, sidecar.BookSidecarPath(two), sidecar.BookSidecarPathForBook(book))
	assert.FileExists(t, sidecar.BookSidecarPath(two))
	assert.NoFileExists(t, oldSidecar, "nothing stays to be read for the Track that's no longer first")
}

// A chapter at the start of a Track whose start isn't a whole millisecond
// was cut down to one, and stays at its Track's start wherever the Track
// goes: never just before it, in the Track ahead, nor before the File.
func TestMoveEditedChapters_StaysAtAnUnevenTrackStart(t *testing.T) {
	t.Parallel()
	ms := func(v int64) *int64 { return &v }
	manual := models.DataSourceManual
	file := &models.File{
		ChapterSource: &manual,
		Chapters: []*models.Chapter{
			{ID: 1, Title: "A", SortOrder: 0, StartTimestampMs: ms(0)},
			{ID: 2, Title: "B", SortOrder: 1, StartTimestampMs: ms(10000)},
			{ID: 3, Title: "C", SortOrder: 2, StartTimestampMs: ms(15002)},
		},
	}
	// A 10.0009s, B 5.0012s, C 3s; C, B, A puts B at 3s, then A at 8.0012s.
	moves := []reading.AudioTrackMove{
		{FromSeconds: 0, ToSeconds: 8.0012},
		{FromSeconds: 10.0009, ToSeconds: 3},
		{FromSeconds: 15.0021, ToSeconds: 0},
	}

	chapters, _ := moveEditedChapters(file, moves)

	require.Len(t, chapters, 3)
	got := map[string]int64{}
	for _, ch := range chapters {
		got[ch.Title] = *ch.StartTimestampMs
	}
	assert.Equal(t, map[string]int64{"C": 0, "B": 3000, "A": 8001}, got)
}

// Reorder Tracks refuses a File of one Track, and an order that doesn't
// list the File's Tracks as they are now, which another change made stale.
func TestReorderAudioTracks_Refusals(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	e := newBooksServer(t, tc)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	file := threeTrackBook(t, tc, libraryPath, true)
	single := testgen.CreateSubDir(t, libraryPath, "Single")
	testgen.GenerateMP3(t, single, "Single.mp3", testgen.MP3Options{Album: "Single", Composer: "Narrator", Duration: 1})
	require.NoError(t, tc.runScan())
	var one *models.File
	for _, f := range tc.mainAudioFiles() {
		if f.ID != file.ID {
			one = f
		}
	}
	require.NotNil(t, one)

	errorCode := func(rec *httptest.ResponseRecorder) string {
		var body errcodes.ErrorResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), rec.Body.String())
		return body.Error.Code
	}
	reorder := func(f *models.File, listed []int, ids ...int) *httptest.ResponseRecorder {
		return postJSON(tc.ctx, t, e, "/books/files/"+strconv.Itoa(f.ID)+"/reorder-tracks", books.ReorderTracksPayload{ListedTrackIDs: listed, TrackIDs: ids})
	}
	a, b, c := file.Tracks[0].ID, file.Tracks[1].ID, file.Tracks[2].ID
	listed := []int{a, b, c}

	rec := reorder(one, []int{one.Tracks[0].ID, 999999}, 999999, one.Tracks[0].ID)
	assert.Equal(t, http.StatusConflict, rec.Code, "a File of one Track isn't the File listed: %s", rec.Body.String())
	rec = reorder(one, []int{one.Tracks[0].ID}, one.Tracks[0].ID)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())

	// A list of Tracks the File doesn't have, or not in its order.
	rec = reorder(file, []int{a, b}, b, a)
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	rec = reorder(file, []int{a, b, c, 999999}, c, a, b, 999999)
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	rec = reorder(file, []int{b, a, c}, c, a, b)
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())

	rec = reorder(file, listed, c, c, a)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	assert.Equal(t, "validation_error", errorCode(rec))

	files := filesByID(tc.mainAudioFiles())
	assert.Equal(t, []string{"01.mp3", "02.mp3", "03.mp3"}, trackNames(files[file.ID]), "a refusal changes nothing")
	assert.Equal(t, models.FileGroupingAutomatic, files[file.ID].Grouping)

	// Another user's reorder makes a list from before it stale.
	rec = reorder(file, listed, b, a, c)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	rec = reorder(file, listed, a, c, b)
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Equal(t, []int{b, a, c}, trackIDs(filesByID(tc.mainAudioFiles())[file.ID]))
}
