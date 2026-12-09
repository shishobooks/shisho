package reading

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

const changeBookToday = "2026-10-20"

func (a *readingAPI) changeBook(id int, payload ChangeReadThroughBookPayload) *httptest.ResponseRecorder {
	a.t.Helper()
	if payload.Today == "" {
		payload.Today = changeBookToday
	}
	return a.do(http.MethodPost, fmt.Sprintf("/read-throughs/%d/book", id), payload)
}

// link links Read-through id to bookID with choices, which must succeed.
func (a *readingAPI) link(id, bookID int, choices ChangeReadThroughBookPayload) ReadThroughChangeResponse {
	a.t.Helper()
	choices.BookID = &bookID
	rec := a.changeBook(id, choices)
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	var resp ReadThroughChangeResponse
	require.NoError(a.t, json.Unmarshal(rec.Body.Bytes(), &resp))
	return resp
}

func (a *readingAPI) unlink(id int) models.ReadThrough {
	a.t.Helper()
	rec := a.changeBook(id, ChangeReadThroughBookPayload{})
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	var resp ReadThroughChangeResponse
	require.NoError(a.t, json.Unmarshal(rec.Body.Bytes(), &resp))
	assert.Nil(a.t, resp.Reading, "an Unlinked Read-through has no Book's record")
	return *resp.ReadThrough
}

func (a *readingAPI) linkPreview(id, bookID int, reference string) LinkReadThroughPreviewResponse {
	a.t.Helper()
	query := url.Values{"book_id": {strconv.Itoa(bookID)}, "today": {changeBookToday}}
	if reference != "" {
		query.Set("reference", reference)
	}
	rec := a.do(http.MethodGet, fmt.Sprintf("/read-throughs/%d/book-preview?%s", id, query.Encode()), nil)
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	var resp LinkReadThroughPreviewResponse
	require.NoError(a.t, json.Unmarshal(rec.Body.Bytes(), &resp))
	return resp
}

// addUnlinked records an Unlinked Read-through for user, as one a History
// Import or a deleted Book leaves.
func addUnlinked(t *testing.T, db *bun.DB, user *models.User, title, outcome string, begin, end *string) *models.ReadThrough {
	t.Helper()
	now := time.Now()
	rt := &models.ReadThrough{
		CreatedAt: now, UpdatedAt: now, UserID: user.ID,
		BookTitle: &title, BookAuthors: []string{},
		BeginDay: begin, EndDay: end, Outcome: outcome,
	}
	_, err := db.NewInsert().Model(rt).Exec(context.Background())
	require.NoError(t, err)
	return rt
}

func addIdentifier(t *testing.T, db *bun.DB, file *models.File, kind, value string) {
	t.Helper()
	_, err := db.NewInsert().Model(&models.FileIdentifier{
		FileID: file.ID, Type: kind, Value: value, Source: models.DataSourceFilepath,
	}).Exec(context.Background())
	require.NoError(t, err)
}

// days is a Read-through's days as "begin..end", "?" for one not known.
func days(rt *models.ReadThrough) string {
	day := func(d *string) string {
		if d == nil {
			return "?"
		}
		return *d
	}
	return day(rt.BeginDay) + ".." + day(rt.EndDay)
}

func readThroughDays(rts []*models.ReadThrough) []string {
	out := make([]string, 0, len(rts))
	for _, rt := range rts {
		out = append(out, rt.Outcome+" "+days(rt))
	}
	return out
}

func sessionsOf(t *testing.T, db *bun.DB, rtID int) int {
	t.Helper()
	n, err := db.NewSelect().Model((*models.ReadingSession)(nil)).Where("read_through_id = ?", rtID).Count(context.Background())
	require.NoError(t, err)
	return int(n)
}

func TestChangeBook_LinksAnUnlinkedReadThroughToABook(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	gone := createBook(t, db, "Dune")
	api.mustTransition(gone.ID, "finish", "2026-03-01")
	deleteBook(t, db, gone)
	id := api.history("").Items[0].ReadThrough.ID

	book := createBook(t, db, "Dune")
	resp := api.link(id, book.ID, ChangeReadThroughBookPayload{})

	assert.Equal(t, id, resp.ReadThrough.ID)
	assert.Equal(t, book.ID, *resp.ReadThrough.BookID)
	assert.Nil(t, resp.ReadThrough.BookTitle, "a linked Read-through keeps no copy")
	assert.Nil(t, resp.ReadThrough.BookAuthors)
	assert.Nil(t, resp.ReadThrough.BookIdentifiers)
	require.NotNil(t, resp.Reading)
	assert.Equal(t, models.ReadingStatusRead, status(*resp.Reading))
	assert.Equal(t, []string{"finished ?..2026-03-01"}, readThroughDays(api.get(book.ID).ReadThroughs))

	entry := api.history("").Items[0]
	assert.False(t, entry.Unlinked)
	require.NotNil(t, entry.Book)
	assert.Equal(t, book.ID, entry.Book.ID)
	assert.Equal(t, 0, api.history("?unlinked=true").Total)
}

func TestChangeBook_MovesALinkedReadThroughToAnotherBook(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	wrong := createBook(t, db, "Dune Messiah")
	right := createBook(t, db, "Dune")
	api.mustTransition(wrong.ID, "finish", "2026-03-01")
	id := api.get(wrong.ID).ReadThroughs[0].ID

	resp := api.link(id, right.ID, ChangeReadThroughBookPayload{})

	assert.Equal(t, right.ID, *resp.ReadThrough.BookID)
	assert.Empty(t, api.get(wrong.ID).ReadThroughs)
	assert.Nil(t, api.get(wrong.ID).Status, "the Book it left has no status")
	assert.Equal(t, models.ReadingStatusRead, status(api.get(right.ID)))
}

func TestChangeBook_UnlinksCopyingTheBooksTitleAuthorsAndIdentifiers(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	api := newReadingAPI(t, f.db, f.user)
	addAuthor(t, f.db, f.book, "Frank Herbert", 1)
	addIdentifier(t, f.db, f.file, models.IdentifierTypeISBN13, "9780441013593")
	audio := f.addFile(f.book, "dune.m4b")
	addIdentifier(t, f.db, audio, models.IdentifierTypeASIN, "B002V1OF70")
	addIdentifier(t, f.db, audio, models.IdentifierTypeISBN13, "9780441013593")
	api.mustTransition(f.book.ID, "finish", "2026-03-01")
	id := api.get(f.book.ID).ReadThroughs[0].ID

	rt := api.unlink(id)

	assert.Nil(t, rt.BookID)
	assert.Equal(t, "Dune", *rt.BookTitle)
	assert.Equal(t, []string{"Frank Herbert"}, rt.BookAuthors)
	assert.Equal(t, []models.ReadThroughIdentifier{
		{Type: models.IdentifierTypeISBN13, Value: "9780441013593"},
		{Type: models.IdentifierTypeASIN, Value: "B002V1OF70"},
	}, rt.BookIdentifiers, "each identifier once")
	assert.Empty(t, api.get(f.book.ID).ReadThroughs)
	entry := api.history("?unlinked=true").Items[0]
	assert.True(t, entry.Unlinked)
	assert.Equal(t, "Dune", entry.Title)
	assert.Equal(t, []string{"Frank Herbert"}, entry.Authors)
}

// grantLibraries stores user's library access, which createUser only sets
// on the struct, for code that reads it from the database.
func grantLibraries(t *testing.T, db *bun.DB, user *models.User, libraryID *int) {
	t.Helper()
	_, err := db.NewInsert().Model(&models.UserLibraryAccess{UserID: user.ID, LibraryID: libraryID}).Exec(context.Background())
	require.NoError(t, err)
}

// Deleting a Book keeps its File identifiers on the Read-throughs of users
// who can reach it, and not on those of a user who no longer can.
func TestChangeBook_DeletingABookKeepsItsFileIdentifiers(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	grantLibraries(t, f.db, f.user, nil)
	api := newReadingAPI(t, f.db, f.user)
	outsider := createUser(t, f.db, "outsider", 2)
	elsewhere := createBook(t, f.db, "Elsewhere")
	require.NotEqual(t, f.book.LibraryID, elsewhere.LibraryID)
	grantLibraries(t, f.db, outsider, &elsewhere.LibraryID)
	outsiderAPI := newReadingAPI(t, f.db, outsider)
	addIdentifier(t, f.db, f.file, models.IdentifierTypeGoodreads, "234225")
	api.mustTransition(f.book.ID, "finish", "2026-03-01")
	outsiderAPI.mustTransition(f.book.ID, "finish", "2026-04-01")

	deleteBook(t, f.db, f.book)

	rt := api.history("?unlinked=true").Items[0].ReadThrough
	assert.Equal(t, []models.ReadThroughIdentifier{{Type: models.IdentifierTypeGoodreads, Value: "234225"}}, rt.BookIdentifiers)
	theirs := outsiderAPI.history("?unlinked=true").Items[0].ReadThrough
	require.NotNil(t, theirs.BookTitle)
	assert.Equal(t, "Dune", *theirs.BookTitle)
	assert.Empty(t, theirs.BookIdentifiers)
}

// The pairing rule (ADR 0034): a pass the Book already has combines with
// the one linked instead of being recorded twice.

func TestChangeBook_ASamePassCombinesFillingTheMissingDays(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	book := createBook(t, db, "Dune")
	api.mustTransition(book.ID, "finish", "2026-05-10")
	kept := api.get(book.ID).ReadThroughs[0].ID
	unlinked := addUnlinked(t, db, user, "Dune", models.ReadThroughOutcomeFinished, strp("2026-04-01"), strp("2026-05-10"))

	preview := api.linkPreview(unlinked.ID, book.ID, "")
	require.NotNil(t, preview.CombinesWith)
	assert.Equal(t, kept, preview.CombinesWith.ID)
	assert.False(t, preview.DaysConflict)

	resp := api.link(unlinked.ID, book.ID, ChangeReadThroughBookPayload{})

	assert.Equal(t, kept, resp.ReadThrough.ID, "the Book's own Read-through stays")
	assert.Equal(t, []string{"finished 2026-04-01..2026-05-10"}, readThroughDays(api.get(book.ID).ReadThroughs))
	assert.Equal(t, 1, api.history("").Total, "the linked one is gone into it")
}

func TestChangeBook_ConflictingDaysAskWhoseToKeep(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		keep string
		want string
	}{
		{KeepDaysBook, "finished 2026-04-01..2026-05-10"},
		{KeepDaysReadThrough, "finished 2026-04-03..2026-05-12"},
	} {
		t.Run(tc.keep, func(t *testing.T) {
			t.Parallel()
			f := newPositionsFixture(t)
			api := newReadingAPI(t, f.db, f.user)
			// The Book's pass has a Reading Session, and so does the one linked.
			f.recordSession(f.file, 0.1, 0.3)
			kept := api.get(f.book.ID).ReadThroughs[0].ID
			api.patchReadThrough(kept, strp("2026-04-01"), nil)
			api.mustTransition(f.book.ID, "finish", "2026-05-10")
			api.patchReadThrough(kept, strp("2026-04-01"), strp("2026-05-10"))

			other := createBook(t, f.db, "Dune copy")
			otherFile := f.addFile(other, "copy.epub")
			f.recordSession(otherFile, 0.2, 0.4)
			linked := api.get(other.ID).ReadThroughs[0].ID
			api.mustTransition(other.ID, "finish", "2026-05-12")
			api.patchReadThrough(linked, strp("2026-04-03"), strp("2026-05-12"))
			deleteBook(t, f.db, other)

			preview := api.linkPreview(linked, f.book.ID, "")
			require.NotNil(t, preview.CombinesWith)
			assert.Equal(t, kept, preview.CombinesWith.ID)
			assert.True(t, preview.DaysConflict)
			require.NotNil(t, preview.BookDays)
			require.NotNil(t, preview.ReadThroughDays)
			assert.Equal(t, "2026-04-01", *preview.BookDays.BeginDay)
			assert.Equal(t, "2026-05-10", *preview.BookDays.EndDay)
			assert.Equal(t, "2026-04-03", *preview.ReadThroughDays.BeginDay)
			assert.Equal(t, "2026-05-12", *preview.ReadThroughDays.EndDay)

			rec := api.changeBook(linked, ChangeReadThroughBookPayload{BookID: &f.book.ID})
			assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
			assert.Contains(t, rec.Body.String(), "invalid_state")
			assert.Equal(t, 1, api.history("?unlinked=true").Total, "refusing to choose links nothing")

			resp := api.link(linked, f.book.ID, ChangeReadThroughBookPayload{KeepDays: &tc.keep})

			assert.Equal(t, kept, resp.ReadThrough.ID)
			assert.Equal(t, []string{tc.want}, readThroughDays(api.get(f.book.ID).ReadThroughs))
			assert.Equal(t, 2, sessionsOf(t, f.db, kept), "both passes' Reading Sessions are kept")
			assert.Equal(t, 1, api.history("").Total)
		})
	}
}

func TestChangeBook_PassesThatDontOverlapStaySeparate(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	book := createBook(t, db, "Dune")
	api.mustTransition(book.ID, "start", "2026-04-01")
	api.mustTransition(book.ID, "finish", "2026-05-10")
	unlinked := addUnlinked(t, db, user, "Dune", models.ReadThroughOutcomeFinished, strp("2019-02-01"), strp("2019-03-01"))

	assert.Nil(t, api.linkPreview(unlinked.ID, book.ID, "").CombinesWith)
	resp := api.link(unlinked.ID, book.ID, ChangeReadThroughBookPayload{})

	assert.Equal(t, unlinked.ID, resp.ReadThrough.ID)
	assert.Equal(t, []string{"finished 2026-04-01..2026-05-10", "finished 2019-02-01..2019-03-01"},
		readThroughDays(api.get(book.ID).ReadThroughs))
}

func TestChangeBook_PassesWithDifferentOutcomesStaySeparate(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	book := createBook(t, db, "Dune")
	api.mustTransition(book.ID, "start", "2026-04-01")
	api.mustTransition(book.ID, "abandon", "2026-05-10")
	unlinked := addUnlinked(t, db, user, "Dune", models.ReadThroughOutcomeFinished, strp("2026-04-01"), strp("2026-05-10"))

	api.link(unlinked.ID, book.ID, ChangeReadThroughBookPayload{})

	assert.ElementsMatch(t, []string{"abandoned 2026-04-01..2026-05-10", "finished 2026-04-01..2026-05-10"},
		readThroughDays(api.get(book.ID).ReadThroughs))
}

func TestChangeBook_AnUndatedPassPairsOnlyWithAnUndatedOne(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	dated := createBook(t, db, "Dated")
	api.mustTransition(dated.ID, "finish", "2026-05-10")
	undated := createBook(t, db, "Undated")
	api.mustTransition(undated.ID, "finish", "2026-05-10")
	api.patchReadThrough(api.get(undated.ID).ReadThroughs[0].ID, nil, nil)

	first := addUnlinked(t, db, user, "Dated", models.ReadThroughOutcomeFinished, nil, nil)
	api.link(first.ID, dated.ID, ChangeReadThroughBookPayload{})
	assert.Len(t, api.get(dated.ID).ReadThroughs, 2, "an undated pass doesn't combine with a dated one")

	second := addUnlinked(t, db, user, "Undated", models.ReadThroughOutcomeFinished, nil, nil)
	api.link(second.ID, undated.ID, ChangeReadThroughBookPayload{})
	assert.Equal(t, []string{"finished ?..?"}, readThroughDays(api.get(undated.ID).ReadThroughs))
}

func TestChangeBook_APassCombinesWithOnlyOneOfTheBooks(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	book := createBook(t, db, "Dune")
	for range 2 {
		api.mustTransition(book.ID, "finish", "2026-05-10")
	}
	for _, rt := range api.get(book.ID).ReadThroughs {
		api.patchReadThrough(rt.ID, nil, nil)
	}
	unlinked := addUnlinked(t, db, user, "Dune", models.ReadThroughOutcomeFinished, nil, nil)

	api.link(unlinked.ID, book.ID, ChangeReadThroughBookPayload{})

	assert.Len(t, api.get(book.ID).ReadThroughs, 2, "it combined with one, not both")
}

func TestChangeBook_AnUnderwayPassCombinesWithTheBooksUnderwayOne(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	book := createBook(t, db, "Dune")
	api.mustTransition(book.ID, "start", "2026-04-01")
	kept := api.get(book.ID).ReadThroughs[0].ID
	api.patchReadThrough(kept, nil, nil)
	unlinked := addUnlinked(t, db, user, "Dune", models.ReadThroughOutcomeUnderway, strp("2026-03-20"), nil)

	resp := api.link(unlinked.ID, book.ID, ChangeReadThroughBookPayload{})

	assert.Equal(t, kept, resp.ReadThrough.ID)
	assert.Equal(t, []string{"underway 2026-03-20..?"}, readThroughDays(api.get(book.ID).ReadThroughs))
}

// What linking does to the Book besides its Read-throughs.

func TestChangeBook_LinkingAnEndedPassLeavesToReadReferenceAndPositionsAlone(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	api := newReadingAPI(t, f.db, f.user)
	queued := createBook(t, f.db, "Queued")
	queuedFile := f.addFile(queued, "queued.epub")
	api.mustTransition(queued.ID, "finish", changeBookToday)
	api.ok(http.MethodPost, fmt.Sprintf("/books/%d/to-read", queued.ID), nil)
	placePosition(f, queuedFile, 0.4)
	before := api.get(queued.ID)
	require.Equal(t, models.ReadingStatusToRead, status(before))
	require.Len(t, before.Positions, 1)
	reference := createBook(t, f.db, "Reference")
	api.markReference(reference.ID)

	old := addUnlinked(t, f.db, f.user, "Queued", models.ReadThroughOutcomeFinished, strp("2019-01-01"), strp("2019-02-01"))
	resp := api.link(old.ID, queued.ID, ChangeReadThroughBookPayload{})
	assert.Equal(t, models.ReadingStatusToRead, status(*resp.Reading), "it stays on To Read")
	assert.InDelta(t, before.Positions[0].Percentage, resp.Reading.Positions[0].Percentage, 1e-9)

	another := addUnlinked(t, f.db, f.user, "Reference", models.ReadThroughOutcomeFinished, strp("2019-01-01"), strp("2019-02-01"))
	resp = api.link(another.ID, reference.ID, ChangeReadThroughBookPayload{})
	assert.Equal(t, models.ReadingStatusReference, status(*resp.Reading), "it stays Reference")
}

func TestChangeBook_LinkingAnUnderwayPassTakesTheBookOffToReadAndLeavesPositions(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	api := newReadingAPI(t, f.db, f.user)
	api.mustTransition(f.book.ID, "finish", changeBookToday)
	api.ok(http.MethodPost, fmt.Sprintf("/books/%d/to-read", f.book.ID), nil)
	placePosition(f, f.file, 0.4)
	unlinked := addUnlinked(t, f.db, f.user, "Dune", models.ReadThroughOutcomeUnderway, strp("2026-10-01"), nil)

	resp := api.link(unlinked.ID, f.book.ID, ChangeReadThroughBookPayload{})

	assert.Equal(t, models.ReadingStatusCurrentlyReading, status(*resp.Reading))
	assert.False(t, resp.Reading.OnToRead)
	require.Len(t, resp.Reading.Positions, 1)
	assert.InDelta(t, 0.4, resp.Reading.Positions[0].Percentage, 1e-9, "the place stays")

	// Deleting it puts the Book back where it was on To Read, as deleting one
	// started there does.
	rec := api.do(http.MethodDelete, fmt.Sprintf("/read-throughs/%d", unlinked.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.True(t, api.get(f.book.ID).OnToRead)
}

// placePosition saves the user's place in file at percentage, as a reader
// does, without touching any Read-through.
func placePosition(f *positionsFixture, file *models.File, percentage float64) {
	f.t.Helper()
	page := 3
	now := time.Now()
	_, err := f.db.NewInsert().Model(&models.ReadingPosition{
		UserID: f.user.ID, FileID: file.ID, CreatedAt: now, UpdatedAt: now,
		ReadingLocator: models.ReadingLocator{Page: &page}, Percentage: percentage,
		Source: models.ReadingSourceWebReader, OccurredAt: now,
	}).Exec(f.ctx)
	require.NoError(f.t, err)
}

// underwayUnlinkedWithSessions leaves an Unlinked Read-through underway with
// a Reading Session, as deleting a Book being read does.
func underwayUnlinkedWithSessions(f *positionsFixture) int {
	f.t.Helper()
	gone := createBook(f.t, f.db, "Gone")
	file := f.addFile(gone, "gone.epub")
	f.recordSession(file, 0.1, 0.3)
	api := newReadingAPI(f.t, f.db, f.user)
	id := api.get(gone.ID).ReadThroughs[0].ID
	deleteBook(f.t, f.db, gone)
	return id
}

func TestChangeBook_LinkingAnUnderwayPassToAReferenceBookAsksWhatToDo(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	api := newReadingAPI(t, f.db, f.user)
	api.markReference(f.book.ID)
	id := underwayUnlinkedWithSessions(f)

	preview := api.linkPreview(id, f.book.ID, "")
	assert.True(t, preview.NeedsReferenceChoice)
	assert.True(t, preview.CanKeepSessionsOnly)

	rec := api.changeBook(id, ChangeReadThroughBookPayload{BookID: &f.book.ID})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "invalid_state")
	assert.Equal(t, 1, api.history("?unlinked=true").Total, "refusing to choose links nothing")
	assert.Equal(t, models.ReadingStatusReference, status(api.get(f.book.ID)))
}

func TestChangeBook_EachReferenceChoice(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		choice       string
		status       string
		readThroughs []string
		sessions     int
	}{
		// The Session was read on the fixture's day, which ends it.
		{ReferenceChoiceFinish, models.ReadingStatusReference, []string{"finished 2026-10-15..2026-10-15"}, 1},
		{ReferenceChoiceAbandon, models.ReadingStatusReference, []string{"abandoned 2026-10-15..2026-10-15"}, 1},
		{ReferenceChoiceRemoveReference, models.ReadingStatusCurrentlyReading, []string{"underway 2026-10-15..?"}, 1},
		{ReferenceChoiceSessionsOnly, models.ReadingStatusReference, []string{}, 0},
	} {
		t.Run(tc.choice, func(t *testing.T) {
			t.Parallel()
			f := newPositionsFixture(t)
			api := newReadingAPI(t, f.db, f.user)
			api.markReference(f.book.ID)
			id := underwayUnlinkedWithSessions(f)

			resp := api.link(id, f.book.ID, ChangeReadThroughBookPayload{Reference: &tc.choice})

			require.NotNil(t, resp.Reading)
			assert.Equal(t, tc.status, status(*resp.Reading))
			assert.Equal(t, tc.readThroughs, readThroughDays(resp.Reading.ReadThroughs))
			assert.Equal(t, tc.sessions, sessionsOf(t, f.db, id))
			assert.Equal(t, 0, api.history("?unlinked=true").Total)
			var kept int
			require.NoError(t, f.db.NewSelect().Model((*models.ReadingSession)(nil)).ColumnExpr("COUNT(*)").Scan(f.ctx, &kept))
			assert.Equal(t, 1, kept, "its Reading Session still counts")
		})
	}
}

func TestChangeBook_KeepingOnlySessionsNeedsSessions(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	book := createBook(t, db, "Reference")
	api.markReference(book.ID)
	unlinked := addUnlinked(t, db, user, "Gone", models.ReadThroughOutcomeUnderway, strp("2026-10-01"), nil)

	preview := api.linkPreview(unlinked.ID, book.ID, "")
	assert.True(t, preview.NeedsReferenceChoice)
	assert.False(t, preview.CanKeepSessionsOnly)

	choice := ReferenceChoiceSessionsOnly
	rec := api.changeBook(unlinked.ID, ChangeReadThroughBookPayload{BookID: &book.ID, Reference: &choice})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	assert.Equal(t, 1, api.history("?unlinked=true").Total)
}

func TestChangeBook_AFinishChosenForReferencePairsLikeAnyFinish(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	api := newReadingAPI(t, f.db, f.user)
	api.mustTransition(f.book.ID, "finish", "2026-10-15")
	api.markReference(f.book.ID)
	id := underwayUnlinkedWithSessions(f)
	api.patchReadThrough(id, strp("2026-10-01"), nil)

	preview := api.linkPreview(id, f.book.ID, ReferenceChoiceFinish)
	require.NotNil(t, preview.CombinesWith, "finishing it on 2026-10-15 makes it the Book's finish that day")

	choice := ReferenceChoiceFinish
	resp := api.link(id, f.book.ID, ChangeReadThroughBookPayload{Reference: &choice})
	assert.Equal(t, []string{"finished 2026-10-01..2026-10-15"}, readThroughDays(resp.Reading.ReadThroughs))
}

func TestChangeBook_AnUnlinkedRatingGoesToABookWithNone(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	unrated := createBook(t, db, "Unrated")
	rated := createBook(t, db, "Rated")
	stars := 4.0
	api.setRating(rated.ID, &stars)

	for _, book := range []*models.Book{unrated, rated} {
		rt := addUnlinked(t, db, user, book.Title, models.ReadThroughOutcomeFinished, strp("2019-01-01"), strp("2019-02-01"))
		_, err := db.NewUpdate().Model(rt).Set("rating = 14").WherePK().Exec(context.Background())
		require.NoError(t, err)
		resp := api.link(rt.ID, book.ID, ChangeReadThroughBookPayload{})
		assert.Nil(t, resp.ReadThrough.Rating, "a linked Read-through keeps no Rating of its own")
	}

	assert.InDelta(t, 3.5, *api.get(unrated.ID).Rating, 1e-9)
	assert.InDelta(t, 4.0, *api.get(rated.ID).Rating, 1e-9, "the Book's own Rating stays")
}

func TestChangeBook_ChecksAccess(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	book := createBook(t, db, "Dune")
	hidden := createBook(t, db, "Hidden")
	user.LibraryAccess = []*models.UserLibraryAccess{{UserID: user.ID, LibraryID: &book.LibraryID}}
	api := newReadingAPI(t, db, user)
	other := newReadingAPI(t, db, createUser(t, db, "other", 2))
	unlinked := addUnlinked(t, db, user, "Dune", models.ReadThroughOutcomeFinished, nil, strp("2026-01-01"))

	assert.Equal(t, http.StatusForbidden, api.changeBook(unlinked.ID, ChangeReadThroughBookPayload{BookID: &hidden.ID}).Code)
	missing := hidden.ID + 100
	assert.Equal(t, http.StatusNotFound, api.changeBook(unlinked.ID, ChangeReadThroughBookPayload{BookID: &missing}).Code)
	assert.Equal(t, http.StatusNotFound, other.changeBook(unlinked.ID, ChangeReadThroughBookPayload{BookID: &book.ID}).Code)
	assert.Equal(t, http.StatusNotFound, other.do(http.MethodGet, fmt.Sprintf("/read-throughs/%d/book-preview?book_id=%d&today=%s", unlinked.ID, book.ID, changeBookToday), nil).Code)
	assert.Equal(t, 1, api.history("?unlinked=true").Total)
}

func TestChangeBook_RefusesLinkingToTheBookItsOnOrUnlinkingAnUnlinkedOne(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	book := createBook(t, db, "Dune")
	api.mustTransition(book.ID, "finish", "2026-03-01")
	linked := api.get(book.ID).ReadThroughs[0].ID
	unlinked := addUnlinked(t, db, user, "Gone", models.ReadThroughOutcomeFinished, nil, nil)

	rec := api.changeBook(linked, ChangeReadThroughBookPayload{BookID: &book.ID})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	rec = api.changeBook(unlinked.ID, ChangeReadThroughBookPayload{})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
}

func TestChangeBook_DatabaseFailureIs500(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	book := createBook(t, db, "Dune")
	unlinked := addUnlinked(t, db, user, "Dune", models.ReadThroughOutcomeFinished, nil, strp("2026-01-01"))
	_, err := db.ExecContext(context.Background(), `CREATE TRIGGER fail_link BEFORE UPDATE ON read_throughs BEGIN SELECT RAISE(ABORT, 'boom'); END`)
	require.NoError(t, err)

	assert.Equal(t, http.StatusInternalServerError, api.changeBook(unlinked.ID, ChangeReadThroughBookPayload{BookID: &book.ID}).Code)
}

func TestChangeBook_TwoUnderwayPassesWithDifferentBeginDaysAskWhoseToKeep(t *testing.T) {
	t.Parallel()
	for _, keep := range []string{KeepDaysBook, KeepDaysReadThrough} {
		t.Run(keep, func(t *testing.T) {
			t.Parallel()
			db := testdb.New(t)
			user := createUser(t, db, "reader", 2)
			api := newReadingAPI(t, db, user)
			book := createBook(t, db, "Dune")
			api.mustTransition(book.ID, "start", "2026-10-05")
			unlinked := addUnlinked(t, db, user, "Dune", models.ReadThroughOutcomeUnderway, strp("2026-10-01"), nil)

			preview := api.linkPreview(unlinked.ID, book.ID, "")
			assert.True(t, preview.DaysConflict)
			rec := api.changeBook(unlinked.ID, ChangeReadThroughBookPayload{BookID: &book.ID})
			assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())

			api.link(unlinked.ID, book.ID, ChangeReadThroughBookPayload{KeepDays: &keep})

			want := map[string]string{KeepDaysBook: "underway 2026-10-05..?", KeepDaysReadThrough: "underway 2026-10-01..?"}[keep]
			assert.Equal(t, []string{want}, readThroughDays(api.get(book.ID).ReadThroughs))
		})
	}
}

// A pass started from To Read on one Book doesn't carry that place to
// another: deleting it there must not queue the other Book.
func TestChangeBook_MovingAnUnderwayPassLeavesItsOldToReadPlaceBehind(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	api := newReadingAPI(t, f.db, f.user)
	f.queueWithBookSecond()
	api.mustTransition(f.book.ID, "start", changeBookToday)
	id := api.get(f.book.ID).ReadThroughs[0].ID
	other := createBook(t, f.db, "Other")

	api.link(id, other.ID, ChangeReadThroughBookPayload{})
	api.ok(http.MethodPut, fmt.Sprintf("/books/%d/rating", other.ID), SetRatingPayload{Rating: floatp(4)})
	rec := api.do(http.MethodDelete, fmt.Sprintf("/read-throughs/%d", id), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	assert.False(t, api.get(other.ID).OnToRead, "the other Book was never queued")
}

// Linking a pass underway is a status choice, as starting one is, so an older
// Reference choice arriving late from the Shisho app doesn't undo it.
func TestChangeBook_LinkingAnUnderwayPassIsAStatusChoice(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	api := newReadingAPI(t, f.db, f.user)
	unlinked := addUnlinked(t, f.db, f.user, "Dune", models.ReadThroughOutcomeUnderway, strp("2026-10-01"), nil)
	before := time.Now().Add(-time.Minute)

	api.link(unlinked.ID, f.book.ID, ChangeReadThroughBookPayload{})
	require.NoError(t, f.svc.LateReference(f.ctx, LateEvent{UserID: f.user.ID, BookID: f.book.ID, At: before, DeviceDay: "2026-10-20"}, true))

	assert.Equal(t, models.ReadingStatusCurrentlyReading, status(api.get(f.book.ID)))
	require.Len(t, api.get(f.book.ID).ReadThroughs, 1)
}

// A finish the reader made on the old Book can't be undone from there once
// the Read-through is on another Book.
func TestChangeBook_AMovedFinishIsNotUndoneFromTheOldBooksFile(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	api := newReadingAPI(t, f.db, f.user)
	f.read(f.file, "epubcfi(/6/20!/4/2)", 0.5, false)
	f.clock.advance(time.Minute)
	f.read(f.file, "epubcfi(/6/40!/4/2)", 1, true)
	require.Equal(t, models.ReadingStatusRead, f.status())
	id := f.readThroughs()[0].ID
	other := createBook(t, f.db, "Other")

	api.link(id, other.ID, ChangeReadThroughBookPayload{})
	f.clock.advance(time.Minute)
	result := f.read(f.file, "epubcfi(/6/20!/4/2)", 0.5, false)

	assert.False(t, result.Reverted)
	assert.Equal(t, []string{"finished 2026-10-15..2026-10-15"}, readThroughDays(api.get(other.ID).ReadThroughs))
}

// A Reference choice made for a Book that is no longer Reference, such as
// one cleared in another tab after the dialog asked, links nothing, so the
// user is asked again.
func TestChangeBook_RefusesAReferenceChoiceTheBookNoLongerNeeds(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	book := createBook(t, db, "Dune")
	unlinked := addUnlinked(t, db, user, "Dune", models.ReadThroughOutcomeUnderway, strp("2026-10-01"), nil)
	finish := ReferenceChoiceFinish

	rec := api.changeBook(unlinked.ID, ChangeReadThroughBookPayload{BookID: &book.ID, Reference: &finish})

	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	assert.Equal(t, 1, api.history("?unlinked=true").Total)
}

// Unlinking a Read-through of a Book in a library the user can no longer
// reach keeps the title and authors Reading History already shows, but not
// the Book's File identifiers.
func TestChangeBook_UnlinkingFromAnUnreachableBookCopiesNoIdentifiers(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	hidden := createBook(t, db, "Hidden")
	file := &models.File{LibraryID: hidden.LibraryID, BookID: hidden.ID, FileType: models.FileTypeEPUB, FileRole: models.FileRoleMain, Filepath: "/test/hidden.epub", FilesizeBytes: 1}
	_, err := db.NewInsert().Model(file).Exec(context.Background())
	require.NoError(t, err)
	addIdentifier(t, db, file, models.IdentifierTypeISBN13, "9780441478125")
	api.mustTransition(hidden.ID, "finish", "2026-03-01")
	id := api.get(hidden.ID).ReadThroughs[0].ID
	elsewhere := createBook(t, db, "Elsewhere")
	user.LibraryAccess = []*models.UserLibraryAccess{{UserID: user.ID, LibraryID: &elsewhere.LibraryID}}
	require.NotEqual(t, hidden.LibraryID, elsewhere.LibraryID)

	rt := api.unlink(id)

	require.NotNil(t, rt.BookTitle)
	assert.Equal(t, "Hidden", *rt.BookTitle)
	assert.Empty(t, rt.BookIdentifiers)
}

func TestChangeBook_PreviewAndUnlinkDatabaseFailuresAre500(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	api := newReadingAPI(t, f.db, f.user)
	api.markReference(f.book.ID)
	id := underwayUnlinkedWithSessions(f)
	linked := addUnlinked(t, f.db, f.user, "Dune", models.ReadThroughOutcomeFinished, nil, strp("2026-01-01"))
	api.link(linked.ID, f.book.ID, ChangeReadThroughBookPayload{})
	_, err := f.db.ExecContext(f.ctx, `DROP TABLE reading_sessions`)
	require.NoError(t, err)
	_, err = f.db.ExecContext(f.ctx, `CREATE TRIGGER fail_unlink BEFORE UPDATE ON read_throughs BEGIN SELECT RAISE(ABORT, 'boom'); END`)
	require.NoError(t, err)

	preview := api.do(http.MethodGet, fmt.Sprintf("/read-throughs/%d/book-preview?book_id=%d&today=%s", id, f.book.ID, changeBookToday), nil)
	assert.Equal(t, http.StatusInternalServerError, preview.Code, preview.Body.String())
	assert.Equal(t, http.StatusInternalServerError, api.changeBook(linked.ID, ChangeReadThroughBookPayload{}).Code)
}
