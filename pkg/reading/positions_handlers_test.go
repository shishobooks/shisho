package reading

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createFile(t *testing.T, f *positionsFixture, book *models.Book) *models.File {
	t.Helper()
	return f.addFile(book, fmt.Sprintf("book-%d.epub", book.ID))
}

func decode[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(body, &v))
	return v
}

func TestPositionRoutes_SaveReadAndFinish(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	api := newReadingAPI(t, f.db, f.user)
	path := fmt.Sprintf("/files/%d/position", f.file.ID)

	empty := api.do(http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, empty.Code, empty.Body.String())
	assert.JSONEq(t, `{"position": null}`, empty.Body.String())

	rec := api.do(http.MethodPost, path, map[string]any{
		"cfi": "epubcfi(/6/4!/4/2)", "percentage": 0.25,
		"session": map[string]any{
			"started_at": "2026-10-15T11:50:00Z", "ended_at": "2026-10-15T12:00:00Z",
			"start_percentage": 0.2, "end_percentage": 0.25,
		},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	resp := decode[UpdatePositionResponse](t, rec.Body.Bytes())
	assert.True(t, resp.Accepted)
	assert.True(t, resp.Started)
	assert.Equal(t, f.book.ID, resp.BookID)
	assert.Equal(t, 1, f.count("reading_sessions"))

	got := decode[FilePositionResponse](t, api.do(http.MethodGet, path, nil).Body.Bytes())
	require.NotNil(t, got.Position)
	assert.Equal(t, "epubcfi(/6/4!/4/2)", *got.Position.CFI)
	assert.InDelta(t, 0.25, got.Position.Percentage, 1e-9)

	rec = api.do(http.MethodPost, path, map[string]any{"cfi": "epubcfi(/6/40!/4/2)", "percentage": 1, "at_end": true})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	resp = decode[UpdatePositionResponse](t, rec.Body.Bytes())
	require.NotNil(t, resp.FinishedReadThroughID)

	undo := api.ok(http.MethodPost, fmt.Sprintf("/read-throughs/%d/undo-finish", *resp.FinishedReadThroughID), nil)
	assert.Equal(t, models.ReadingStatusCurrentlyReading, status(undo))

	again := api.do(http.MethodPost, fmt.Sprintf("/read-throughs/%d/undo-finish", *resp.FinishedReadThroughID), nil)
	assert.Equal(t, http.StatusUnprocessableEntity, again.Code, again.Body.String())
}

func TestPositionRoutes_SaveAPageAndSeconds(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	comic := f.addComic()
	audio := f.addAudiobook(3600)
	api := newReadingAPI(t, f.db, f.user)

	rec := api.do(http.MethodPost, fmt.Sprintf("/files/%d/position", comic.ID), map[string]any{"page": 12, "percentage": 0.6})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decode[FilePositionResponse](t, api.do(http.MethodGet, fmt.Sprintf("/files/%d/position", comic.ID), nil).Body.Bytes())
	require.NotNil(t, got.Position)
	assert.Equal(t, 12, *got.Position.Page)

	rec = api.do(http.MethodPost, fmt.Sprintf("/files/%d/position", audio.ID), map[string]any{"seconds": 90.5, "percentage": 0.025})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got = decode[FilePositionResponse](t, api.do(http.MethodGet, fmt.Sprintf("/files/%d/position", audio.ID), nil).Body.Bytes())
	require.NotNil(t, got.Position)
	assert.InDelta(t, 90.5, *got.Position.Seconds, 1e-9)

	// The first page is a position too, though zero.
	rec = api.do(http.MethodPost, fmt.Sprintf("/files/%d/position", comic.ID), map[string]any{"page": 0, "percentage": 0})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got = decode[FilePositionResponse](t, api.do(http.MethodGet, fmt.Sprintf("/files/%d/position", comic.ID), nil).Body.Bytes())
	assert.Equal(t, 0, *got.Position.Page)
}

func TestPositionRoutes_ListenedSecondsCountTowardStarting(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	audio := f.addAudiobook(3600)
	api := newReadingAPI(t, f.db, f.user)
	path := fmt.Sprintf("/files/%d/position", audio.ID)

	rec := api.do(http.MethodPost, path, map[string]any{"seconds": 75, "percentage": 0.02, "listened_seconds": 3})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.False(t, decode[UpdatePositionResponse](t, rec.Body.Bytes()).Started)

	rec = api.do(http.MethodPost, path, map[string]any{"seconds": 105, "percentage": 0.03, "listened_seconds": 60, "listening_since": time.Now().Add(-time.Minute)})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.True(t, decode[UpdatePositionResponse](t, rec.Body.Bytes()).Started)

	rec = api.do(http.MethodPost, path, map[string]any{"seconds": 105, "percentage": 0.03, "listened_seconds": -1})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
}

// An out of range instant would backdate a read or claim old rows, so it's left
// out, but the place still saves: a device's clock shouldn't cost the listener it.
func TestPositionRoutes_ListeningSinceOutOfRangeIsIgnored(t *testing.T) {
	t.Parallel()
	for name, offset := range map[string]time.Duration{
		"over a day ago": -25 * time.Hour,
		"in the future":  time.Hour,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newPositionsFixture(t)
			audio := f.addAudiobook(3600)
			api := newReadingAPI(t, f.db, f.user)
			since := time.Now().UTC().Add(offset)

			rec := api.do(http.MethodPost, fmt.Sprintf("/files/%d/position", audio.ID), map[string]any{
				"seconds": 75, "percentage": 0.02, "listened_seconds": 60, "listening_since": since,
			})

			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.NotNil(t, f.position(audio))
			rts := f.readThroughs()
			require.Len(t, rts, 1)
			assert.Equal(t, time.Now().In(time.UTC).Format(time.DateOnly), *rts[0].BeginDay)
		})
	}
}

func TestPositionRoutes_BookReadingIncludesTheBooksProgress(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	api := newReadingAPI(t, f.db, f.user)
	f.read(f.file, "epubcfi(/6/20!/4/2)", 0.4, false)
	f.listenFor(f.addAudiobook(3600), 2232, 60)
	f.readPage(f.addSupplement(), 9, 1)

	resp := decode[BookReadingResponse](t, api.do(http.MethodGet, fmt.Sprintf("/books/%d", f.book.ID), nil).Body.Bytes())

	require.NotNil(t, resp.Progress)
	assert.InDelta(t, 0.62, *resp.Progress, 1e-9)
}

func TestPositionRoutes_OpenedSavesWithoutStarting(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	comic := f.addComic()
	api := newReadingAPI(t, f.db, f.user)

	rec := api.do(http.MethodPost, fmt.Sprintf("/files/%d/position", comic.ID), map[string]any{"page": 19, "percentage": 1, "opened": true})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	resp := decode[UpdatePositionResponse](t, rec.Body.Bytes())
	assert.False(t, resp.Started)
	assert.Nil(t, resp.FinishedReadThroughID)
	assert.Empty(t, f.status())
}

func TestPositionRoutes_BookReadingIncludesPositions(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	api := newReadingAPI(t, f.db, f.user)
	f.read(f.file, "epubcfi(/6/20!/4/2)", 0.4, false)

	rec := api.do(http.MethodGet, fmt.Sprintf("/books/%d", f.book.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	resp := decode[BookReadingResponse](t, rec.Body.Bytes())
	require.Len(t, resp.Positions, 1)
	assert.Equal(t, f.file.ID, resp.Positions[0].FileID)
}

func TestPositionRoutes_RejectInvalidUpdates(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	api := newReadingAPI(t, f.db, f.user)
	path := fmt.Sprintf("/files/%d/position", f.file.ID)

	for name, body := range map[string]map[string]any{
		"no position":         {"percentage": 0.5},
		"two forms":           {"cfi": "epubcfi(/6/4!/4/2)", "page": 3, "percentage": 0.5},
		"negative page":       {"page": -1, "percentage": 0.5},
		"negative seconds":    {"seconds": -1, "percentage": 0.5},
		"page, no percentage": {"page": 3},
		"percentage above 1":  {"cfi": "epubcfi(/6/4!/4/2)", "percentage": 1.5},
		"negative percentage": {"cfi": "epubcfi(/6/4!/4/2)", "percentage": -0.1},
		"session ends before it starts": {"cfi": "epubcfi(/6/4!/4/2)", "percentage": 0.5, "session": map[string]any{
			"started_at": "2026-10-15T12:00:00Z", "ended_at": "2026-10-15T11:00:00Z",
			"start_percentage": 0.4, "end_percentage": 0.5,
		}},
		"session ending in the future": {"cfi": "epubcfi(/6/4!/4/2)", "percentage": 0.5, "session": map[string]any{
			"started_at": "2999-01-01T11:00:00Z", "ended_at": "2999-01-01T12:00:00Z",
			"start_percentage": 0.4, "end_percentage": 0.5,
		}},
		"session longer than a day": {"cfi": "epubcfi(/6/4!/4/2)", "percentage": 0.5, "session": map[string]any{
			"started_at": "2026-10-01T00:00:00Z", "ended_at": "2026-10-03T00:00:00Z",
			"start_percentage": 0.4, "end_percentage": 0.5,
		}},
	} {
		rec := api.do(http.MethodPost, path, body)
		assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "%s: %s", name, rec.Body.String())
	}
	assert.Nil(t, f.position(f.file))
}

func TestPositionRoutes_FileAccess(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	other := createBook(t, f.db, "Elsewhere")
	otherFile := createFile(t, f, other)
	f.user.LibraryAccess = []*models.UserLibraryAccess{{UserID: f.user.ID, LibraryID: &f.book.LibraryID}}
	api := newReadingAPI(t, f.db, f.user)

	body := map[string]any{"cfi": "epubcfi(/6/4!/4/2)", "percentage": 0.5}
	assert.Equal(t, http.StatusNotFound, api.do(http.MethodPost, "/files/9999/position", body).Code)
	assert.Equal(t, http.StatusNotFound, api.do(http.MethodGet, "/files/9999/position", nil).Code)
	assert.Equal(t, http.StatusForbidden, api.do(http.MethodPost, fmt.Sprintf("/files/%d/position", otherFile.ID), body).Code)
	assert.Equal(t, http.StatusForbidden, api.do(http.MethodGet, fmt.Sprintf("/files/%d/position", otherFile.ID), nil).Code)
}

func TestPositionRoutes_UndoFinishOfAnotherUsersReadThroughIsNotFound(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	f.read(f.file, "epubcfi(/6/20!/4/2)", 0.5, false)
	result := f.read(f.file, "epubcfi(/6/40!/4/2)", 1, true)
	require.NotNil(t, result.FinishedReadThroughID)

	db := f.db
	api := newReadingAPI(t, db, createUser(t, db, "other", 2))
	rec := api.do(http.MethodPost, fmt.Sprintf("/read-throughs/%d/undo-finish", *result.FinishedReadThroughID), nil)
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, models.ReadingStatusRead, f.status())
}

// A failed File or history lookup is a 500, not a 404 or a 422.
func TestPositionRoutes_DatabaseFailureIs500(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	f.read(f.file, "epubcfi(/6/20!/4/2)", 0.5, false)
	result := f.read(f.file, "epubcfi(/6/40!/4/2)", 1, true)
	require.NotNil(t, result.FinishedReadThroughID)
	api := newReadingAPI(t, f.db, f.user)

	_, err := f.db.Exec("DROP TABLE reading_position_updates")
	require.NoError(t, err)
	undo := api.do(http.MethodPost, fmt.Sprintf("/read-throughs/%d/undo-finish", *result.FinishedReadThroughID), nil)
	assert.Equal(t, http.StatusInternalServerError, undo.Code, undo.Body.String())

	_, err = f.db.Exec("PRAGMA foreign_keys = OFF; DROP TABLE files")
	require.NoError(t, err)
	path := fmt.Sprintf("/files/%d/position", f.file.ID)
	assert.Equal(t, http.StatusInternalServerError, api.do(http.MethodGet, path, nil).Code)
	assert.Equal(t, http.StatusInternalServerError, api.do(http.MethodPost, path, map[string]any{"cfi": "epubcfi(/6/4!/4/2)", "percentage": 0.5}).Code)
	assert.Equal(t, http.StatusInternalServerError, api.do(http.MethodDelete, path, nil).Code)
}

// A failure partway through a clear keeps the place: the position's delete
// rolls back with it.
func TestPositionRoutes_AFailedClearKeepsThePosition(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	f.read(f.file, "epubcfi(/6/20!/4/2)", 0.5, false)
	api := newReadingAPI(t, f.db, f.user)

	_, err := f.db.Exec("DROP TABLE reading_position_updates")
	require.NoError(t, err)
	rec := api.do(http.MethodDelete, fmt.Sprintf("/files/%d/position", f.file.ID), nil)

	assert.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
	assert.NotNil(t, f.position(f.file))
}

func TestPositionRoutes_ASessionWithoutAPositionRecordsOnlyTheSession(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	api := newReadingAPI(t, f.db, f.user)

	rec := api.do(http.MethodPost, fmt.Sprintf("/files/%d/position", f.file.ID), map[string]any{
		"session": map[string]any{
			"started_at": "2026-10-15T11:59:00Z", "ended_at": "2026-10-15T12:00:00Z",
			"start_percentage": 0.125, "end_percentage": 0.125,
		},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	resp := decode[UpdatePositionResponse](t, rec.Body.Bytes())
	assert.False(t, resp.Started)
	assert.Equal(t, f.book.ID, resp.BookID)
	assert.Nil(t, f.position(f.file))
	assert.Equal(t, 1, f.count("reading_sessions"))
	assert.Empty(t, f.status())
}

// The web reader counts at most a couple of minutes per page, so a session's
// time can be less than its span, never more.
func TestPositionRoutes_ASessionKeepsTheTimeTheReaderCounted(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	api := newReadingAPI(t, f.db, f.user)
	path := fmt.Sprintf("/files/%d/position", f.file.ID)

	post := func(startedAt string, duration any) {
		session := map[string]any{
			"started_at": startedAt, "ended_at": "2026-10-15T12:00:00Z",
			"start_percentage": 0.125, "end_percentage": 0.125,
		}
		if duration != nil {
			session["duration"] = duration
		}
		rec := api.do(http.MethodPost, path, map[string]any{"session": session})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	}
	post("2026-10-15T11:50:00Z", 90)
	post("2026-10-15T11:59:00Z", 300)
	post("2026-10-15T11:58:00Z", nil)

	var durations []int
	require.NoError(t, f.db.NewSelect().Table("reading_sessions").Column("duration").Order("id").Scan(f.ctx, &durations))
	assert.Equal(t, []int{90, 60, 120}, durations)
}

// The web reader opens where KOReader left off: its XPointer, in the KePub
// KOReader holds, comes back as a CFI in the File's own EPUB. The places are
// the start of "Beta" in the handoff EPUB, as foliate and KOReader write it.
func TestPositionRoutes_KOReadersPositionComesAsACFI(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	path := testgen.GenerateHandoffEPUB(t, t.TempDir(), "handoff.epub")
	_, err := f.db.NewUpdate().Model(f.file).Set("filepath = ?", path).WherePK().Exec(f.ctx)
	require.NoError(t, err)
	xp := "/body/DocFragment[2]/body/div/div/section/p[1]/span[3]/text().0"
	kepub := models.FileTypeKePub
	_, err = f.svc.UpdatePosition(f.ctx, PositionUpdate{
		UserID: f.user.ID, FileID: f.file.ID, Source: models.ReadingSourceKOReader,
		Locator: models.ReadingLocator{XPointer: &xp}, LocatorFileType: &kepub, Percentage: 0.12,
	})
	require.NoError(t, err)

	api := newReadingAPI(t, f.db, f.user)
	rec := api.do(http.MethodGet, fmt.Sprintf("/files/%d/position", f.file.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decode[FilePositionResponse](t, rec.Body.Bytes())
	require.NotNil(t, got.Position)
	require.NotNil(t, got.Position.CFI)
	assert.Equal(t, "epubcfi(/6/4!/4/2/4/1:67)", *got.Position.CFI)
	assert.Nil(t, got.Position.XPointer)
	assert.Equal(t, models.ReadingSourceKOReader, got.Position.Source)
}

// The web reader measures how far through an EPUB it is by each content
// document's text, which the server counts, rather than by its size in the
// archive. A File it can't count, such as an audiobook, has none.
func TestPositionRoutes_TextLengths(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	path := testgen.GenerateHandoffEPUB(t, t.TempDir(), "handoff.epub")
	_, err := f.db.NewUpdate().Model(f.file).Set("filepath = ?", path).WherePK().Exec(f.ctx)
	require.NoError(t, err)
	audio := f.addAudiobook(3600)
	api := newReadingAPI(t, f.db, f.user)

	rec := api.do(http.MethodGet, fmt.Sprintf("/files/%d/text-lengths", f.file.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decode[FileTextLengthsResponse](t, rec.Body.Bytes())
	assert.Equal(t, map[string]int{
		"OEBPS/cover.xhtml": 41, "OEBPS/text/one.xhtml": 1083, "OEBPS/text/two.xhtml": 4915,
		"OEBPS/text/notes.xhtml": 44, "OEBPS/text/three.xhtml": 1977,
	}, got.Lengths)

	rec = api.do(http.MethodGet, fmt.Sprintf("/files/%d/text-lengths", audio.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Nil(t, decode[FileTextLengthsResponse](t, rec.Body.Bytes()).Lengths)
	assert.Equal(t, http.StatusNotFound, api.do(http.MethodGet, "/files/9999/text-lengths", nil).Code)

	// A File that can't be looked up is a server fault, not a missing File.
	_, err = f.db.Exec("DROP TABLE files")
	require.NoError(t, err)
	assert.Equal(t, http.StatusInternalServerError,
		api.do(http.MethodGet, fmt.Sprintf("/files/%d/text-lengths", f.file.ID), nil).Code)
}

func TestPositionRoutes_ClearRemovesOnlyThatFilesPosition(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	audio := f.addAudiobook(3600)
	f.read(f.file, "epubcfi(/6/20!/4/2)", 0.4, false)
	f.listenFor(audio, 900, 60)
	otherUser := createUser(t, f.db, "other", 2)
	_, err := f.svc.UpdatePosition(f.ctx, PositionUpdate{
		UserID: otherUser.ID, FileID: f.file.ID, Source: models.ReadingSourceWebReader,
		Locator: models.ReadingLocator{CFI: new("epubcfi(/6/8!/4/2)")}, Percentage: 0.1,
	})
	require.NoError(t, err)
	updates := f.count("reading_position_updates")
	api := newReadingAPI(t, f.db, f.user)

	resp := api.ok(http.MethodDelete, fmt.Sprintf("/files/%d/position", f.file.ID), nil)

	assert.Equal(t, f.book.ID, resp.BookID)
	require.Len(t, resp.Positions, 1)
	assert.Equal(t, audio.ID, resp.Positions[0].FileID)
	// The Read-through and the update log are history, not the place.
	assert.Equal(t, models.ReadingStatusCurrentlyReading, status(resp))
	assert.Equal(t, updates, f.count("reading_position_updates"))
	assert.Nil(t, f.position(f.file))
	theirs, err := f.svc.RetrievePosition(f.ctx, otherUser.ID, f.file.ID)
	require.NoError(t, err)
	assert.NotNil(t, theirs)

	// Clearing a File with no position is a no-op, not an error.
	again := api.ok(http.MethodDelete, fmt.Sprintf("/files/%d/position", f.file.ID), nil)
	assert.Len(t, again.Positions, 1)
}

func TestPositionRoutes_ClearChecksFileAccess(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	other := createBook(t, f.db, "Elsewhere")
	otherFile := createFile(t, f, other)
	f.user.LibraryAccess = []*models.UserLibraryAccess{{UserID: f.user.ID, LibraryID: &f.book.LibraryID}}
	api := newReadingAPI(t, f.db, f.user)

	assert.Equal(t, http.StatusNotFound, api.do(http.MethodDelete, "/files/9999/position", nil).Code)
	assert.Equal(t, http.StatusForbidden, api.do(http.MethodDelete, fmt.Sprintf("/files/%d/position", otherFile.ID), nil).Code)
}
