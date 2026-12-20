package books

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/settings"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// listBookIDs lists books as user through the handler and returns the ids
// in order and the total.
func listBookIDs(t *testing.T, db *bun.DB, user *models.User, query string) ([]int, int) {
	t.Helper()
	h := &handler{bookService: NewService(db, appsettings.NewService(db)), settingsService: settings.NewService(db)}
	e := newTestEchoBooks(t)
	req := httptest.NewRequest(http.MethodGet, "/books?"+query, nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	auth.SetUser(c, user)
	require.NoError(t, h.list(c))
	var resp ListBooksResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	ids := []int{}
	for _, b := range resp.Items {
		ids = append(ids, b.ID)
	}
	return ids, resp.Total
}

func units(n int) *int { return &n }

var itoa = strconv.Itoa

// Each Reading Status filters to the caller's Books with it, "none" to the
// ones with no status, and several values match any of them. Another
// user's reading never counts.
func TestListHandler_FiltersByReadingStatus(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	lib := seedLibrary(t, db, "Library")
	reader := seedUserWithLibAccess(t, db, "reader", lib)
	other := seedUserWithLibAccess(t, db, "other", lib)

	now := time.Now()
	current := seedBook(t, db, lib, "Reading", "Reading", now)
	paused := seedBook(t, db, lib, "Paused", "Paused", now.Add(-1*time.Hour))
	queued := seedBook(t, db, lib, "Queued", "Queued", now.Add(-2*time.Hour))
	read := seedBook(t, db, lib, "Read", "Read", now.Add(-3*time.Hour))
	dnf := seedBook(t, db, lib, "DNF", "DNF", now.Add(-4*time.Hour))
	untouched := seedBook(t, db, lib, "Untouched", "Untouched", now.Add(-5*time.Hour))
	ratedOnly := seedBook(t, db, lib, "Rated only", "Rated only", now.Add(-6*time.Hour))
	reference := seedBook(t, db, lib, "Reference", "Reference", now.Add(-7*time.Hour))

	seedReading(t, db, reader.ID, current.ID, nil, [2]string{"start", "2026-01-01"})
	require.NoError(t, reading.NewService(db).MarkReference(context.Background(), reader.ID, reference.ID, nil))
	seedReading(t, db, reader.ID, paused.ID, nil, [2]string{"start", "2026-01-01"}, [2]string{"pause", ""})
	require.NoError(t, reading.NewService(db).AddToRead(context.Background(), reader.ID, queued.ID))
	seedReading(t, db, reader.ID, read.ID, nil, [2]string{"finish", "2026-02-01"})
	seedReading(t, db, reader.ID, dnf.ID, nil, [2]string{"start", "2026-01-01"}, [2]string{"abandon", "2026-02-01"})
	// A Rating alone gives no status.
	seedReading(t, db, reader.ID, ratedOnly.ID, units(12))
	// Another user's reading doesn't give the reader a status.
	seedReading(t, db, other.ID, untouched.ID, nil, [2]string{"finish", "2026-02-01"})

	for _, tc := range []struct {
		query string
		want  []int
	}{
		{"reading_status=currently_reading", []int{current.ID}},
		{"reading_status=paused", []int{paused.ID}},
		{"reading_status=to_read", []int{queued.ID}},
		{"reading_status=read", []int{read.ID}},
		{"reading_status=did_not_finish", []int{dnf.ID}},
		{"reading_status=reference", []int{reference.ID}},
		{"reading_status=none", []int{untouched.ID, ratedOnly.ID}},
		{"reading_status=read&reading_status=did_not_finish", []int{read.ID, dnf.ID}},
		{"reading_status=none&reading_status=currently_reading", []int{current.ID, untouched.ID, ratedOnly.ID}},
	} {
		ids, total := listBookIDs(t, db, reader, "library_id="+itoa(lib.ID)+"&"+tc.query)
		assert.Equal(t, tc.want, ids, tc.query)
		assert.Equal(t, len(tc.want), total, tc.query)
	}

	ids, _ := listBookIDs(t, db, other, "library_id="+itoa(lib.ID)+"&reading_status=read")
	assert.Equal(t, []int{untouched.ID}, ids, "each user filters on their own status")
}

func TestListHandler_RejectsAnUnknownReadingStatus(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	lib := seedLibrary(t, db, "Library")
	reader := seedUserWithLibAccess(t, db, "reader", lib)
	h := &handler{bookService: NewService(db, appsettings.NewService(db)), settingsService: settings.NewService(db)}
	e := newTestEchoBooks(t)
	req := httptest.NewRequest(http.MethodGet, "/books?reading_status=finished", nil)
	c := e.NewContext(req, httptest.NewRecorder())
	auth.SetUser(c, reader)
	err := h.list(c)
	var codeErr *errcodes.Error
	require.ErrorAs(t, err, &codeErr)
	assert.Equal(t, http.StatusUnprocessableEntity, codeErr.HTTPCode)
}

// The rating range keeps the caller's rated Books inside it, both ends
// included. Unrated Books never match a range.
func TestListHandler_FiltersByRatingRange(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	lib := seedLibrary(t, db, "Library")
	reader := seedUserWithLibAccess(t, db, "reader", lib)
	other := seedUserWithLibAccess(t, db, "other", lib)

	now := time.Now()
	five := seedBook(t, db, lib, "Five", "Five", now)
	fourQuarter := seedBook(t, db, lib, "Four and a quarter", "Four and a quarter", now.Add(-1*time.Hour))
	four := seedBook(t, db, lib, "Four", "Four", now.Add(-2*time.Hour))
	threeHalf := seedBook(t, db, lib, "Three and a half", "Three and a half", now.Add(-3*time.Hour))
	one := seedBook(t, db, lib, "One", "One", now.Add(-4*time.Hour))
	unrated := seedBook(t, db, lib, "Unrated", "Unrated", now.Add(-5*time.Hour))

	seedReading(t, db, reader.ID, five.ID, units(20))
	seedReading(t, db, reader.ID, fourQuarter.ID, units(17))
	seedReading(t, db, reader.ID, four.ID, units(16))
	seedReading(t, db, reader.ID, threeHalf.ID, units(14))
	seedReading(t, db, reader.ID, one.ID, units(4))
	seedReading(t, db, other.ID, unrated.ID, units(20))

	for _, tc := range []struct {
		query string
		want  []int
	}{
		{"rating_min=4", []int{five.ID, fourQuarter.ID, four.ID}},
		{"rating_max=3.5", []int{threeHalf.ID, one.ID}},
		{"rating_min=3.5&rating_max=4.25", []int{fourQuarter.ID, four.ID, threeHalf.ID}},
		{"rating_min=5&rating_max=5", []int{five.ID}},
	} {
		ids, total := listBookIDs(t, db, reader, "library_id="+itoa(lib.ID)+"&"+tc.query)
		assert.Equal(t, tc.want, ids, tc.query)
		assert.Equal(t, len(tc.want), total, tc.query)
	}
}

func TestListHandler_RejectsARatingOutOfRange(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	lib := seedLibrary(t, db, "Library")
	reader := seedUserWithLibAccess(t, db, "reader", lib)
	h := &handler{bookService: NewService(db, appsettings.NewService(db)), settingsService: settings.NewService(db)}
	for _, query := range []string{"rating_min=0", "rating_max=5.5", "rating_min=4&rating_max=3"} {
		e := newTestEchoBooks(t)
		req := httptest.NewRequest(http.MethodGet, "/books?"+query, nil)
		c := e.NewContext(req, httptest.NewRecorder())
		auth.SetUser(c, reader)
		err := h.list(c)
		var codeErr *errcodes.Error
		require.ErrorAs(t, err, &codeErr, query)
		assert.Equal(t, http.StatusUnprocessableEntity, codeErr.HTTPCode, query)
	}
}

// Sorting by rating orders by the caller's Rating, unrated Books last in
// either direction.
func TestListHandler_SortsByRating(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	lib := seedLibrary(t, db, "Library")
	reader := seedUserWithLibAccess(t, db, "reader", lib)
	other := seedUserWithLibAccess(t, db, "other", lib)

	now := time.Now()
	mid := seedBook(t, db, lib, "Mid", "Mid", now)
	unrated := seedBook(t, db, lib, "Unrated", "Unrated", now.Add(-1*time.Hour))
	top := seedBook(t, db, lib, "Top", "Top", now.Add(-2*time.Hour))
	low := seedBook(t, db, lib, "Low", "Low", now.Add(-3*time.Hour))
	seedReading(t, db, reader.ID, mid.ID, units(12))
	seedReading(t, db, reader.ID, top.ID, units(19))
	seedReading(t, db, reader.ID, low.ID, units(2))
	// Another user's Rating doesn't sort the reader's listing.
	seedReading(t, db, other.ID, unrated.ID, units(20))
	seedReading(t, db, other.ID, low.ID, units(20))

	ids, _ := listBookIDs(t, db, reader, "library_id="+itoa(lib.ID)+"&sort=rating:desc")
	assert.Equal(t, []int{top.ID, mid.ID, low.ID, unrated.ID}, ids)

	ids, _ = listBookIDs(t, db, reader, "library_id="+itoa(lib.ID)+"&sort=rating:asc")
	assert.Equal(t, []int{low.ID, mid.ID, top.ID, unrated.ID}, ids)
}

// Sorting by finish date orders by the end day of the caller's latest
// finished Read-through. Books never finished, or finished on no known day,
// come last; an abandoned Read-through doesn't count.
func TestListHandler_SortsByFinishDate(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	lib := seedLibrary(t, db, "Library")
	reader := seedUserWithLibAccess(t, db, "reader", lib)
	other := seedUserWithLibAccess(t, db, "other", lib)

	now := time.Now()
	reread := seedBook(t, db, lib, "Reread", "Reread", now)
	march := seedBook(t, db, lib, "March", "March", now.Add(-1*time.Hour))
	abandoned := seedBook(t, db, lib, "Abandoned", "Abandoned", now.Add(-2*time.Hour))
	january := seedBook(t, db, lib, "January", "January", now.Add(-3*time.Hour))
	never := seedBook(t, db, lib, "Never", "Never", now.Add(-4*time.Hour))

	// Finished in January, then again in May: May counts.
	seedReading(t, db, reader.ID, reread.ID, nil,
		[2]string{"finish", "2026-01-10"},
		[2]string{"start", "2026-04-01"}, [2]string{"finish", "2026-05-01"})
	seedReading(t, db, reader.ID, march.ID, nil, [2]string{"finish", "2026-03-01"})
	seedReading(t, db, reader.ID, january.ID, nil, [2]string{"finish", "2026-01-15"})
	seedReading(t, db, reader.ID, abandoned.ID, nil, [2]string{"start", "2026-01-01"}, [2]string{"abandon", "2026-06-01"})
	seedReading(t, db, other.ID, never.ID, nil, [2]string{"finish", "2026-07-01"})

	ids, _ := listBookIDs(t, db, reader, "library_id="+itoa(lib.ID)+"&sort=date_finished:desc")
	assert.Equal(t, []int{reread.ID, march.ID, january.ID, abandoned.ID, never.ID}, ids)

	ids, _ = listBookIDs(t, db, reader, "library_id="+itoa(lib.ID)+"&sort=date_finished:asc")
	assert.Equal(t, []int{january.ID, march.ID, reread.ID, abandoned.ID, never.ID}, ids)
}

// Last read sorts on the reader's own latest reading, with books they haven't
// read yet last in both directions. Listening imported from Audible, which
// knows only its day, counts on that day.
func TestListHandler_SortsByLastRead(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	lib := seedLibrary(t, db, "A")
	reader := seedUserWithLibAccess(t, db, "reader", lib)
	now := time.Now()
	seedRead := func(title string, age time.Duration) *models.Book {
		b := seedBook(t, db, lib, title, title, now)
		file := &models.File{
			LibraryID: lib.ID, BookID: b.ID, FileType: models.FileTypeEPUB, FileRole: models.FileRoleMain,
			Filepath: "/test/" + title + ".epub", FilesizeBytes: 1,
		}
		_, err := db.NewInsert().Model(file).Exec(context.Background())
		require.NoError(t, err)
		cfi := "epubcfi(/6/4)"
		at := now.Add(-age)
		_, err = reading.NewService(db).UpdatePosition(context.Background(), reading.PositionUpdate{
			UserID: reader.ID, FileID: file.ID, Source: models.ReadingSourceWebReader,
			Locator: models.ReadingLocator{CFI: &cfi}, Percentage: 0.5, OccurredAt: &at,
		})
		require.NoError(t, err)
		return b
	}
	older := seedRead("Older", 48*time.Hour)
	newer := seedRead("Newer", time.Hour)
	unread := seedBook(t, db, lib, "Unread", "Unread", now)
	// Listened to on Audible yesterday, which is between the two.
	audible := seedBook(t, db, lib, "Audible", "Audible", now)
	rt := &models.ReadThrough{
		CreatedAt: now, UpdatedAt: now, UserID: reader.ID, BookID: &audible.ID,
		Outcome: models.ReadThroughOutcomeUnderway,
	}
	_, err := db.NewInsert().Model(rt).Exec(context.Background())
	require.NoError(t, err)
	yesterday := now.UTC().AddDate(0, 0, -1).Format(time.DateOnly)
	session := &models.ReadingSession{
		CreatedAt: now, UserID: reader.ID, Source: models.ReadingSourceAudible, StartedAt: now, EndedAt: now,
		Measured: true, Kind: models.ReadingKindListening, Duration: 600, EndPercentage: 0.1,
		Day: &yesterday, ReadThroughID: &rt.ID,
	}
	_, err = db.NewInsert().Model(session).Exec(context.Background())
	require.NoError(t, err)
	require.NoError(t, reading.LayOutDays(context.Background(), db, reader.ID, []string{yesterday}))

	ids, _ := listBookIDs(t, db, reader, "library_id="+itoa(lib.ID)+"&sort=last_read:desc")
	assert.Equal(t, []int{newer.ID, audible.ID, older.ID, unread.ID}, ids)

	ids, _ = listBookIDs(t, db, reader, "library_id="+itoa(lib.ID)+"&sort=last_read:asc")
	assert.Equal(t, []int{older.ID, audible.ID, newer.ID, unread.ID}, ids)
}

// Filters apply before paging, so the total counts every match and each
// page holds the next matches, across the libraries the caller can reach
// and never one they can't.
func TestListHandler_ReadingFilterPagesAndTotals(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	libA := seedLibrary(t, db, "A")
	libB := seedLibrary(t, db, "B")
	hidden := seedLibrary(t, db, "Hidden")
	reader := seedUserWithLibAccess(t, db, "reader", libA)
	_, err := db.NewInsert().Model(&models.UserLibraryAccess{UserID: reader.ID, LibraryID: &libB.ID}).Exec(context.Background())
	require.NoError(t, err)
	reader = reloadUser(t, db, reader.ID)

	now := time.Now()
	var want []int
	for i, lib := range []*models.Library{libA, libB, libA, libB, libA} {
		b := seedBook(t, db, lib, "Read "+itoa(i), "Read "+itoa(i), now.Add(-time.Duration(i)*time.Hour))
		seedReading(t, db, reader.ID, b.ID, units(20-i), [2]string{"finish", "2026-01-01"})
		want = append(want, b.ID)
		// Unread books between the read ones.
		seedBook(t, db, lib, "Unread "+itoa(i), "Unread "+itoa(i), now.Add(-time.Duration(i)*time.Hour-time.Minute))
	}
	hiddenBook := seedBook(t, db, hidden, "Hidden", "Hidden", now.Add(time.Hour))
	seedReading(t, db, reader.ID, hiddenBook.ID, units(20), [2]string{"finish", "2026-01-01"})

	ids, total := listBookIDs(t, db, reader, "reading_status=read&sort=rating:desc&limit=2&offset=0")
	assert.Equal(t, want[:2], ids)
	assert.Equal(t, 5, total)
	ids, total = listBookIDs(t, db, reader, "reading_status=read&sort=rating:desc&limit=2&offset=2")
	assert.Equal(t, want[2:4], ids)
	assert.Equal(t, 5, total)
	ids, total = listBookIDs(t, db, reader, "reading_status=read&sort=rating:desc&limit=2&offset=4")
	assert.Equal(t, want[4:], ids)
	assert.Equal(t, 5, total)

	ids, total = listBookIDs(t, db, reader, "library_id="+itoa(libB.ID)+"&rating_min=4.25&limit=1")
	assert.Equal(t, []int{want[1]}, ids)
	assert.Equal(t, 2, total)
}

// Sorting by Reading Status orders by the caller's status, in the order
// reading.StatusRankExpr gives, or the reverse descending. Later levels
// order books with the same status.
func TestListHandler_SortsByReadingStatus(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	lib := seedLibrary(t, db, "Library")
	reader := seedUserWithLibAccess(t, db, "reader", lib)
	other := seedUserWithLibAccess(t, db, "other", lib)

	now := time.Now()
	untouched := seedBook(t, db, lib, "Untouched", "Untouched", now)
	reference := seedBook(t, db, lib, "Reference", "Reference", now.Add(-30*time.Minute))
	dnf := seedBook(t, db, lib, "DNF", "DNF", now.Add(-1*time.Hour))
	read := seedBook(t, db, lib, "Read", "Read", now.Add(-2*time.Hour))
	queued := seedBook(t, db, lib, "Queued", "Queued", now.Add(-3*time.Hour))
	paused := seedBook(t, db, lib, "Paused", "Paused", now.Add(-4*time.Hour))
	readingB := seedBook(t, db, lib, "Reading B", "Reading B", now.Add(-5*time.Hour))
	readingA := seedBook(t, db, lib, "Reading A", "Reading A", now.Add(-6*time.Hour))

	seedReading(t, db, reader.ID, readingA.ID, nil, [2]string{"start", "2026-01-01"})
	seedReading(t, db, reader.ID, readingB.ID, nil, [2]string{"start", "2026-01-01"})
	seedReading(t, db, reader.ID, paused.ID, nil, [2]string{"start", "2026-01-01"}, [2]string{"pause", ""})
	require.NoError(t, reading.NewService(db).AddToRead(context.Background(), reader.ID, queued.ID))
	seedReading(t, db, reader.ID, read.ID, nil, [2]string{"finish", "2026-02-01"})
	seedReading(t, db, reader.ID, dnf.ID, nil, [2]string{"start", "2026-01-01"}, [2]string{"abandon", "2026-02-01"})
	require.NoError(t, reading.NewService(db).MarkReference(context.Background(), reader.ID, reference.ID, nil))
	// Another user's reading doesn't sort the reader's listing.
	seedReading(t, db, other.ID, untouched.ID, nil, [2]string{"start", "2026-01-01"})

	ids, _ := listBookIDs(t, db, reader, "library_id="+itoa(lib.ID)+"&sort=reading_status:asc,title:asc")
	assert.Equal(t, []int{readingA.ID, readingB.ID, paused.ID, queued.ID, read.ID, dnf.ID, reference.ID, untouched.ID}, ids)

	ids, _ = listBookIDs(t, db, reader, "library_id="+itoa(lib.ID)+"&sort=reading_status:desc,title:asc")
	assert.Equal(t, []int{untouched.ID, reference.ID, dnf.ID, read.ID, queued.ID, paused.ID, readingA.ID, readingB.ID}, ids)
}

func reloadUser(t *testing.T, db *bun.DB, id int) *models.User {
	t.Helper()
	u := &models.User{}
	err := db.NewSelect().Model(u).Relation("LibraryAccess").Where("u.id = ?", id).Scan(context.Background())
	require.NoError(t, err)
	return u
}
