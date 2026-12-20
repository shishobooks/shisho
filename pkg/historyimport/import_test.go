package historyimport

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// fixtureBooks are the library the fixture exports are read against.
type fixtureBooks struct {
	glassOrchard, lanternSeason, emberTide, quietEngines, northbound, hymnsAudio, hymnsEbook *models.Book
}

func addFixtureBooks(lib *library) fixtureBooks {
	return fixtureBooks{
		// The File carries the ISBN-10 of the ISBN-13 the exports have.
		glassOrchard:  lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB, models.IdentifierTypeISBN10, "1841950017"),
		lanternSeason: lib.add("Lantern Season", []string{"Ida Brook"}, models.FileTypeEPUB),
		emberTide:     lib.add("Ember Tide", []string{"Tomás Reyes"}, models.FileTypeEPUB),
		quietEngines:  lib.add("Quiet Engines", []string{"Liu Wen"}, models.FileTypeEPUB),
		northbound:    lib.add("Northbound", []string{"Asha Kell"}, models.FileTypeM4B, models.IdentifierTypeASIN, "B0NORTH001"),
		hymnsAudio:    lib.add("Saltwater Hymns", []string{"Ines Okafor"}, models.FileTypeM4B),
		hymnsEbook:    lib.add("Saltwater Hymns", []string{"Ines Okafor"}, models.FileTypeEPUB),
	}
}

// A reader imports Goodreads, then StoryGraph, which knows some of the
// same books, and then each again.
func TestImport_GoodreadsThenStoryGraph(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	books := addFixtureBooks(newLibrary(t, db))

	// Goodreads.
	draft := api.mustUpload(fixture(t, "goodreads.csv"))
	assert.Equal(t, models.HistoryImportServiceGoodreads, draft.Service)
	assert.Equal(t, map[string][]string{
		// The ISBN-13 in its ="…" wrapper finds the File's ISBN-10.
		models.HistoryImportGroupConfident: {"The\u200b Glass Orchard"},
		// The zero-width space, the series suffix and edition tag, and
		// authors written another way don't stop a title match.
		models.HistoryImportGroupSuggested: {"Ember Tide (The Salt Roads, #2)", "Lan\u200btern Season", "Quiet Engines [10th Anniversary Edition]"},
		models.HistoryImportGroupUnlinked:  {"Harry Potter and the Philosopher's Stone (Harry Potter, #1)", "The Hollow Crown of Ashes"},
	}, groups(draft))
	assert.Equal(t, 6, draft.Undecided, "nothing is confirmed until the user says so")

	rows := rowsByTitle(draft)
	glass := rows["The\u200b Glass Orchard"]
	require.NotNil(t, glass.Book)
	assert.Equal(t, books.glassOrchard.ID, glass.Book.Book.ID)
	assert.Equal(t, []models.ReadThroughIdentifier{
		{Type: models.IdentifierTypeGoodreads, Value: "9000001"},
		{Type: models.IdentifierTypeISBN13, Value: "9781841950013"},
	}, glass.Data.Identifiers, "the ISBN wrappers are stripped, and the empty ISBN-10 left out")
	assert.Equal(t, 16, *glass.Data.RatingUnits)
	assert.Equal(t, models.HistoryImportFormatEbook, glass.Data.Format)
	assert.Equal(t, []string{"favorites"}, glass.Data.Shelves)

	ember := rows["Ember Tide (The Salt Roads, #2)"]
	assert.Nil(t, ember.Data.RatingUnits, "a Goodreads rating of 0 is unrated")
	require.NotNil(t, ember.Plan)
	assert.Equal(t, []string{"finished ?..2019-08-01", "finished ?..?", "finished ?..?"}, planPasses(ember.Plan.Creates),
		"a read count of 3 with one date is one dated finish and two undated")

	quiet := rows["Quiet Engines [10th Anniversary Edition]"]
	assert.Equal(t, []string{"underway ?..?"}, planPasses(quiet.Plan.Creates), "Goodreads has no start dates")

	hollow := rows["The Hollow Crown of Ashes"]
	assert.Equal(t, models.ReadingStatusToRead, hollow.Data.Status)
	assert.Equal(t, 1, *hollow.Data.ToReadOrder)
	assert.Empty(t, hollow.Plan.Creates, "To Read comes in with Lists, and needs a Book")

	api.confirmAll()
	applied := api.mustApply()
	assert.Equal(t, 7, applied.ReadThroughsCreated)
	assert.Equal(t, 1, applied.UnlinkedCreated)
	assert.Equal(t, 3, applied.RatingsSet, "Glass Orchard, Lantern Season, and Philosopher's Stone")
	require.NotNil(t, applied.AppliedAt)

	assert.Equal(t, []string{"finished ?..2021-03-10"}, passes(api.book(books.glassOrchard.ID).ReadThroughs))
	assert.InDelta(t, 4.0, *api.book(books.glassOrchard.ID).Rating, 0.001)
	assert.Len(t, api.book(books.emberTide.ID).ReadThroughs, 3)
	assert.Nil(t, api.book(books.emberTide.ID).Rating)
	assert.Equal(t, models.ReadingStatusCurrentlyReading, *api.book(books.quietEngines.ID).Status)
	unlinked := api.unlinked()
	require.Len(t, unlinked, 1)
	philosopher := unlinked[0]
	assert.Equal(t, "Harry Potter and the Philosopher's Stone (Harry Potter, #1)", philosopher.Title)
	assert.Equal(t, []string{"J.K. Rowling"}, philosopher.Authors)
	assert.Equal(t, 20, *philosopher.ReadThrough.Rating, "an unlinked row keeps its Rating on its Read-through")

	// StoryGraph.
	draft = api.mustUpload(fixture(t, "storygraph.csv"))
	assert.Equal(t, models.HistoryImportServiceStoryGraph, draft.Service)
	assert.Equal(t, map[string][]string{
		// The B0… UID is an ASIN.
		models.HistoryImportGroupConfident: {"Northbound", "The Glass Orchard"},
		// A listen picks the audiobook of the two Saltwater Hymns.
		models.HistoryImportGroupSuggested: {"Ember Tide", "Quiet Engines", "Saltwater Hymns"},
		models.HistoryImportGroupUnlinked:  {"Harry Potter and the Sorcerer's Stone", "Wintering Light"},
	}, groups(draft))
	rows = rowsByTitle(draft)
	assert.Equal(t, books.hymnsAudio.ID, rows["Saltwater Hymns"].Book.Book.ID)
	assert.Equal(t, []string{"abandoned 2024-04-01..2024-04-20"}, planPasses(rows["Saltwater Hymns"].Plan.Creates))
	assert.Equal(t, []string{"finished 2020-02-01..2020-02-09", "finished 2023-06-01..2023-06-05"}, planPasses(rows["Northbound"].Plan.Creates))
	assert.Equal(t, 15, *rows["Northbound"].Data.RatingUnits, "3.75 stars")
	assert.Equal(t, 18, *rows["The Glass Orchard"].Data.RatingUnits, "4.5 stars")
	assert.False(t, rows["The Glass Orchard"].Plan.RatingApplies, "the Book has a Rating already")
	require.Len(t, rows["The Glass Orchard"].Plan.Combines, 1, "the same pass, with a begin day Goodreads didn't have")
	assert.False(t, rows["The Glass Orchard"].Plan.Combines[0].Conflict)
	assert.Empty(t, rows["The Glass Orchard"].Plan.Creates)

	// Philosopher's and Sorcerer's Stone are one book under two titles: the
	// reader points the row at the Unlinked Read-through Goodreads left.
	sorcerer := rows["Harry Potter and the Sorcerer's Stone"]
	assert.Equal(t, 0, sorcerer.Plan.Joins, "no identity of its own yet")
	draft = api.mustUpdateRow(sorcerer.ID, UpdateHistoryImportRowPayload{
		Target: strp(models.HistoryImportTargetUnlinked), ReadThroughID: &philosopher.ReadThrough.ID,
	})
	sorcerer = rowsByTitle(draft)["Harry Potter and the Sorcerer's Stone"]
	assert.True(t, sorcerer.Confirmed, "choosing a target confirms the row")
	require.NotNil(t, sorcerer.Unlinked)
	assert.Equal(t, "Harry Potter and the Philosopher's Stone (Harry Potter, #1)", sorcerer.Unlinked.Title)
	assert.Equal(t, 1, sorcerer.Plan.Joins)
	assert.Len(t, sorcerer.Plan.Combines, 1)

	api.confirmAll()
	applied = api.mustApply()
	assert.Equal(t, 3, applied.ReadThroughsCreated, "Northbound's two passes and Saltwater Hymns")
	assert.Equal(t, 0, applied.UnlinkedCreated)
	assert.Equal(t, 4, applied.ReadThroughsUpdated, "begin days for Glass Orchard, Ember Tide, Quiet Engines, and the Stone")
	assert.Equal(t, 1, applied.RatingsSet, "only Northbound had none")

	assert.Equal(t, []string{"finished 2021-03-01..2021-03-10"}, passes(api.book(books.glassOrchard.ID).ReadThroughs))
	assert.Equal(t, []string{"finished 2019-07-20..2019-08-01", "finished ?..?", "finished ?..?"}, passes(api.book(books.emberTide.ID).ReadThroughs))
	assert.Equal(t, []string{"underway 2026-11-20..?"}, passes(api.book(books.quietEngines.ID).ReadThroughs))
	assert.Equal(t, models.ReadingStatusDidNotFinish, *api.book(books.hymnsAudio.ID).Status)
	assert.Nil(t, api.book(books.hymnsEbook.ID).Status)
	unlinked = api.unlinked()
	require.Len(t, unlinked, 1, "one book under two titles is one Unlinked Read-through")
	assert.Equal(t, "2005-07-10", *unlinked[0].ReadThrough.BeginDay)

	// Each again creates nothing.
	applied = api.importAll(fixture(t, "goodreads.csv"))
	assert.Zero(t, applied.ReadThroughsCreated)
	assert.Zero(t, applied.ReadThroughsUpdated)
	assert.Zero(t, applied.RatingsSet)
	draft = api.mustUpload(fixture(t, "storygraph.csv"))
	assert.Equal(t, models.HistoryImportGroupUnlinked, rowsByTitle(draft)["Harry Potter and the Sorcerer's Stone"].Group)
	assert.Equal(t, 1, rowsByTitle(draft)["Harry Potter and the Sorcerer's Stone"].Plan.Joins,
		"the Stone took the Sorcerer's ISBN, so it's found this time")
	api.confirmAll()
	applied = api.mustApply()
	assert.Zero(t, applied.ReadThroughsCreated)
	assert.Zero(t, applied.ReadThroughsUpdated)
	assert.Len(t, api.history("").Items, 10)

	// A Read-through deleted since comes back.
	undated := api.book(books.emberTide.ID).ReadThroughs
	var gone int
	for _, rt := range undated {
		if rt.EndDay == nil {
			gone = rt.ID
		}
	}
	rec := api.do(http.MethodDelete, fmt.Sprintf("/read-throughs/%d", gone), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, api.book(books.emberTide.ID).ReadThroughs, 2)
	applied = api.importAll(fixture(t, "goodreads.csv"))
	assert.Equal(t, 1, applied.ReadThroughsCreated)
	assert.Len(t, api.book(books.emberTide.ID).ReadThroughs, 3)

	// Reading History lists each applied import.
	rec = api.do(http.MethodGet, "/imports", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	records := decode[[]models.HistoryImport](t, rec)
	require.Len(t, records, 5)
	assert.Equal(t, models.HistoryImportServiceGoodreads, records[0].Service, "latest first")
	assert.Equal(t, 1, records[0].ReadThroughsCreated)
}

func planPasses(list []models.HistoryImportPass) []string {
	rts := make([]*models.ReadThrough, len(list))
	for i, p := range list {
		rts[i] = &models.ReadThrough{Outcome: p.Outcome, BeginDay: p.BeginDay, EndDay: p.EndDay}
	}
	return passes(rts)
}

func TestImport_RefusesAFileThatIsntAnExport(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))

	for name, content := range map[string]string{
		"another CSV":  "Name,Amount\nRent,1200\n",
		"empty":        "",
		"not CSV":      "\x00\x01\x02 binary",
		"half a match": "Title,Author,My Rating\nDune,Frank Herbert,5\n",
	} {
		rec := api.upload(content)
		assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, name)
		assert.Contains(t, rec.Body.String(), "isn't a Goodreads, StoryGraph, or Audible export", name)
	}
	rec := api.do(http.MethodGet, "/imports/draft?today="+today, nil)
	assert.Equal(t, http.StatusNoContent, rec.Code, "a refused file leaves no draft")
}

func TestImport_EachUserHasAtMostOneDraft(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	other := newImportAPI(t, db, newUser(t, db, "other"))

	api.mustUpload(fixture(t, "goodreads.csv"))
	rec := api.upload(fixture(t, "storygraph.csv"))
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Equal(t, models.HistoryImportServiceGoodreads, api.draft().Service)

	// Another user's draft is theirs.
	other.mustUpload(fixture(t, "storygraph.csv"))

	rec = api.do(http.MethodDelete, "/imports/draft", nil)
	require.Equal(t, http.StatusNoContent, rec.Code)
	rec = api.do(http.MethodGet, "/imports/draft?today="+today, nil)
	assert.Equal(t, http.StatusNoContent, rec.Code, "Discard deletes the draft")
	assert.Equal(t, models.HistoryImportServiceStoryGraph, other.draft().Service)
	api.mustUpload(fixture(t, "storygraph.csv"))
}

func TestImport_ApplyWaitsForEveryRow(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	lib.add("Lantern Season", []string{"Ida Brook"}, models.FileTypeEPUB)
	// Two Books of one title and author leave the row a choice to make.
	twinA := lib.add("Ember Tide", []string{"Tomas Reyes"}, models.FileTypeEPUB)
	lib.add("Ember Tide", []string{"Tomas Reyes"}, models.FileTypePDF)

	draft := api.mustUpload(fixture(t, "goodreads.csv"))
	rows := rowsByTitle(draft)
	ember := rows["Ember Tide (The Salt Roads, #2)"]
	assert.Equal(t, models.HistoryImportGroupNeedsChoice, ember.Group)
	assert.Nil(t, ember.Target)
	assert.Len(t, ember.Candidates, 2)
	assert.Nil(t, ember.Plan)

	rec := api.apply()
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), "Confirm or skip every row")

	// Confirming every group confirms all but the row with no Book chosen.
	draft = api.confirmAll()
	assert.Equal(t, 1, draft.Undecided)
	rec = api.updateRow(ember.ID, UpdateHistoryImportRowPayload{Confirmed: ptr(true)})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "a row with no Book can't be confirmed")
	assert.Equal(t, http.StatusUnprocessableEntity, api.apply().Code)

	// Leaving and coming back keeps every choice.
	draft = api.mustUpdateRow(ember.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &twinA.ID})
	assert.Zero(t, draft.Undecided)
	again := rowsByTitle(api.draft())["Ember Tide (The Salt Roads, #2)"]
	assert.True(t, again.Confirmed)
	assert.Equal(t, twinA.ID, again.Book.Book.ID)

	// A skipped row is decided, and brings nothing.
	hollow := rowsByTitle(api.draft())["The Hollow Crown of Ashes"]
	draft = api.mustUpdateRow(hollow.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetSkip)})
	assert.Zero(t, draft.Undecided)

	applied := api.mustApply()
	assert.Equal(t, 1, applied.RowsSkipped)
	assert.Len(t, api.book(twinA.ID).ReadThroughs, 3)
	rec = api.do(http.MethodGet, "/imports/draft?today="+today, nil)
	assert.Equal(t, http.StatusNoContent, rec.Code, "applying leaves no draft")
}

func TestImport_OnlyBooksTheUserCanReachAreCandidates(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	lib := newLibrary(t, db)
	hidden := newLibrary(t, db)
	user.LibraryAccess = []*models.UserLibraryAccess{{UserID: user.ID, LibraryID: &lib.id}}
	api := newImportAPI(t, db, user)
	out := hidden.add("Lantern Season", []string{"Ida Brook"}, models.FileTypeEPUB)

	row := rowsByTitle(api.mustUpload(fixture(t, "goodreads.csv")))["Lan\u200btern Season"]
	assert.Equal(t, models.HistoryImportGroupUnlinked, row.Group)
	rec := api.updateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &out.ID})
	assert.Equal(t, http.StatusForbidden, rec.Code, "a Book out of reach can't be chosen")
	missing := out.ID + 1000
	rec = api.updateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &missing})
	assert.Equal(t, http.StatusNotFound, rec.Code, "nor a Book that doesn't exist")
	rec = api.updateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook)})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "a book target names its Book")
	rec = api.updateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked), ReadThroughID: &missing})
	assert.Equal(t, http.StatusNotFound, rec.Code, "nor a Read-through that isn't the user's unlinked one")
}

// A Book deleted and added back: its Unlinked Read-through matches the row
// by identifier, and linking the row to the Book brings it along.
func TestImport_ARowLinkedToABookBringsItsEarlierUnlinkedReadThroughs(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	gone := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB, models.IdentifierTypeISBN13, "9781841950013")
	api.transition(gone.ID, "finish")
	ctx := context.Background()
	require.NoError(t, reading.UnlinkBooks(ctx, db, []int{gone.ID}))
	_, err := db.NewDelete().Model((*models.Book)(nil)).Where("id = ?", gone.ID).Exec(ctx)
	require.NoError(t, err)
	require.Len(t, api.unlinked(), 1)

	back := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB, models.IdentifierTypeISBN13, "9781841950013")
	row := rowsByTitle(api.mustUpload(fixture(t, "goodreads.csv")))["The\u200b Glass Orchard"]
	assert.Equal(t, back.ID, row.Book.Book.ID)
	assert.Equal(t, 1, row.Plan.Links)

	api.confirmAll()
	applied := api.mustApply()
	assert.Equal(t, 1, applied.ReadThroughsLinked)
	for _, entry := range api.unlinked() {
		assert.NotEqual(t, "The Glass Orchard", entry.Title)
	}
	assert.Equal(t, []string{"finished ?..2021-03-10", "finished ?.." + today}, passes(api.book(back.ID).ReadThroughs))
}

// A reader who hit Mark as read on the day they set Shisho up says the
// finish Goodreads has from years before is the same pass.
func TestImport_APossibleDuplicateCanBeTheSamePass(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	book := lib.add("Lantern Season", []string{"Ida Brook"}, models.FileTypeEPUB)
	other := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	api.transition(book.ID, "finish")
	api.transition(other.ID, "finish")

	rows := rowsByTitle(api.mustUpload(fixture(t, "goodreads.csv")))
	lantern := rows["Lan\u200btern Season"]
	require.Len(t, lantern.Plan.Duplicates, 1)
	duplicate := lantern.Plan.Duplicates[0]
	assert.Equal(t, "2022-01-05", *duplicate.Imported.EndDay)
	assert.Equal(t, today, *duplicate.Existing.EndDay)
	assert.Equal(t, []string{"finished ?..2022-01-05"}, planPasses(lantern.Plan.Creates), "separate unless the reader says otherwise")

	draft := api.mustUpdateRow(lantern.ID, UpdateHistoryImportRowPayload{Duplicate: strp(models.HistoryImportDuplicateSameImportedDays)})
	lantern = rowsByTitle(draft)["Lan\u200btern Season"]
	assert.Empty(t, lantern.Plan.Creates)
	assert.False(t, lantern.Confirmed, "a duplicate choice alone doesn't confirm the row")

	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"finished ?..2022-01-05"}, passes(api.book(book.ID).ReadThroughs))
	assert.Equal(t, []string{"finished ?..2021-03-10", "finished ?.." + today}, passes(api.book(other.ID).ReadThroughs),
		"the other duplicate stayed separate")
}

func TestImport_DayConflictsKeepShishosDaysUnlessChosen(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	glass := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB, models.IdentifierTypeISBN13, "9781841950013")
	northbound := lib.add("Northbound", []string{"Asha Kell"}, models.FileTypeM4B, models.IdentifierTypeASIN, "B0NORTH001")
	// Shisho has each finishing on a later day than StoryGraph says.
	for _, book := range []*models.Book{glass, northbound} {
		api.transition(book.ID, "finish")
	}
	api.patchReadThrough(api.book(glass.ID).ReadThroughs[0].ID, strp("2021-03-01"), strp("2021-03-12"))
	api.patchReadThrough(api.book(northbound.ID).ReadThroughs[0].ID, strp("2020-02-01"), strp("2020-02-11"))

	rows := rowsByTitle(api.mustUpload(fixture(t, "storygraph.csv")))
	conflict := rows["The Glass Orchard"].Plan.Combines[0]
	assert.True(t, conflict.Conflict)
	assert.Equal(t, "2021-03-12", *conflict.ShishoDays.EndDay)
	assert.Equal(t, "2021-03-10", *conflict.ImportedDays.EndDay)
	assert.Equal(t, reading.KeepDaysBook, rows["The Glass Orchard"].PassChoices[0].KeepDays)

	// The imported days for one row; the other keeps Shisho's.
	api.mustUpdateRow(rows["Northbound"].ID, UpdateHistoryImportRowPayload{KeepDays: strp(reading.KeepDaysReadThrough)})
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"finished 2021-03-01..2021-03-12"}, passes(api.book(glass.ID).ReadThroughs))
	assert.Equal(t, []string{"finished 2020-02-01..2020-02-09", "finished 2023-06-01..2023-06-05"}, passes(api.book(northbound.ID).ReadThroughs))
}

func TestImport_CurrentlyReadingOnABookUnderwayOnlyFillsDays(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	book := lib.add("Quiet Engines", []string{"Liu Wen"}, models.FileTypeEPUB)
	api.transition(book.ID, "start")
	underway := api.book(book.ID).ReadThroughs[0]
	api.patchReadThrough(underway.ID, nil, nil)

	content := storyGraph(t, map[string]string{
		"Title": "Quiet Engines", "Authors": "Liu Wen", "Read Status": "currently-reading",
		"Dates Read": "2026/11/20-", "Format": "paperback",
	})
	row := api.mustUpload(content).Rows[0]
	require.Len(t, row.Plan.Combines, 1)
	assert.Empty(t, row.Plan.Creates)
	api.confirmAll()
	api.mustApply()
	rts := api.book(book.ID).ReadThroughs
	require.Len(t, rts, 1)
	assert.Equal(t, underway.ID, rts[0].ID)
	assert.Equal(t, "2026-11-20", *rts[0].BeginDay)
}

func TestImport_CurrentlyReadingAfterAFinishIsFlagged(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	book := lib.add("Quiet Engines", []string{"Liu Wen"}, models.FileTypeEPUB)
	api.transition(book.ID, "finish")
	api.patchReadThrough(api.book(book.ID).ReadThroughs[0].ID, nil, strp("2026-11-25"))

	dated := storyGraph(t, map[string]string{
		"Title": "Quiet Engines", "Authors": "Liu Wen", "Read Status": "currently-reading", "Dates Read": "2026/11/20-",
	})
	assert.NotNil(t, api.mustUpload(dated).Rows[0].Plan.Ended, "it ended after the imported pass began")
	require.Equal(t, http.StatusNoContent, api.do(http.MethodDelete, "/imports/draft", nil).Code)

	before := storyGraph(t, map[string]string{
		"Title": "Quiet Engines", "Authors": "Liu Wen", "Read Status": "currently-reading", "Dates Read": "2026/11/30-",
	})
	assert.Nil(t, api.mustUpload(before).Rows[0].Plan.Ended)
	require.Equal(t, http.StatusNoContent, api.do(http.MethodDelete, "/imports/draft", nil).Code)

	undated := goodreads(t, map[string]string{
		"Book Id": "1", "Title": "Quiet Engines", "Author": "Liu Wen", "Exclusive Shelf": "currently-reading",
	})
	assert.NotNil(t, api.mustUpload(undated).Rows[0].Plan.Ended, "any finish, when the pass has no begin day")
}

func TestImport_CurrentlyReadingOnAReferenceBookNeedsAChoice(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	book := lib.add("Quiet Engines", []string{"Liu Wen"}, models.FileTypeEPUB)
	rec := api.do(http.MethodPost, fmt.Sprintf("/books/%d/reference", book.ID), reading.MarkReferencePayload{})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	content := storyGraph(t, map[string]string{
		"Title": "Quiet Engines", "Authors": "Liu Wen", "Read Status": "currently-reading", "Dates Read": "2026/11/20-",
	})
	row := api.mustUpload(content).Rows[0]
	assert.Equal(t, models.HistoryImportGroupNeedsChoice, row.Group)
	assert.True(t, row.Plan.NeedsReferenceChoice)
	assert.Equal(t, 1, api.confirmAll().Undecided, "confirm all leaves a row that needs a choice")
	assert.Equal(t, http.StatusUnprocessableEntity, api.updateRow(row.ID, UpdateHistoryImportRowPayload{Confirmed: ptr(true)}).Code)

	draft := api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Reference: strp(reading.ReferenceChoiceFinish)})
	assert.Zero(t, draft.Undecided, "making the choice confirms the row")
	assert.Equal(t, []string{"finished 2026-11-20.." + today}, planPasses(draft.Rows[0].Plan.Creates))
	api.mustApply()
	resp := api.book(book.ID)
	assert.Equal(t, models.ReadingStatusReference, *resp.Status)
	assert.Equal(t, []string{"finished 2026-11-20.." + today}, passes(resp.ReadThroughs))
}

func TestImport_ARatingFillsOnlyBooksWithNone(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	glass := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB, models.IdentifierTypeISBN13, "9781841950013")
	lantern := lib.add("Lantern Season", []string{"Ida Brook"}, models.FileTypeEPUB)
	rec := api.do(http.MethodPut, fmt.Sprintf("/books/%d/rating", glass.ID), reading.SetRatingPayload{Rating: ptr(2.5)})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	applied := api.importAll(fixture(t, "goodreads.csv"))
	assert.Equal(t, 2, applied.RatingsSet, "Lantern Season and the unlinked Stone")
	assert.InDelta(t, 2.5, *api.book(glass.ID).Rating, 0.001)
	assert.InDelta(t, 3.0, *api.book(lantern.ID).Rating, 0.001)
}

func TestImport_ParsesEachServicesQuirks(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)

	content := goodreads(t,
		map[string]string{
			"Book Id": "1", "Title": "Unrated Twice", "Author": "Ann Vale", "Additional Authors": "Bo Lind, Cy Moss",
			"Exclusive Shelf": "read", "Read Count": "2", "My Rating": "0", "ISBN": `="0306406152"`, "ISBN13": `=""`,
			"Bookshelves": "read, favorites, book-club", "Binding": "Audible Audio",
		},
		map[string]string{"Book Id": "2", "Title": "Read Undated", "Author": "Ann Vale", "Exclusive Shelf": "read", "My Rating": "4.5"},
		map[string]string{"Book Id": "3", "Title": "Gave Up", "Author": "Ann Vale", "Exclusive Shelf": "did-not-finish", "Date Read": "2020/01/02"},
	)
	rows := rowsByTitle(api.mustUpload(content))
	twice := rows["Unrated Twice"]
	assert.Equal(t, []string{"Ann Vale", "Bo Lind", "Cy Moss"}, twice.Data.Authors)
	assert.Nil(t, twice.Data.RatingUnits)
	assert.Equal(t, models.HistoryImportFormatAudio, twice.Data.Format)
	assert.Equal(t, []string{"favorites", "book-club"}, twice.Data.Shelves)
	assert.Equal(t, []models.ReadThroughIdentifier{
		{Type: models.IdentifierTypeGoodreads, Value: "1"},
		{Type: models.IdentifierTypeISBN10, Value: "0306406152"},
	}, twice.Data.Identifiers)
	assert.Equal(t, []string{"finished ?..?", "finished ?..?"}, planPasses(twice.Data.Passes))
	assert.Equal(t, 18, *rows["Read Undated"].Data.RatingUnits, "fractional ratings are kept")
	assert.Equal(t, []string{"finished ?..?"}, planPasses(rows["Read Undated"].Data.Passes), "read with no date or count is one undated finish")
	assert.Equal(t, []string{"abandoned ?..2020-01-02"}, planPasses(rows["Gave Up"].Data.Passes))
	require.Equal(t, http.StatusNoContent, api.do(http.MethodDelete, "/imports/draft", nil).Code)

	content = storyGraph(t,
		map[string]string{
			"Title": "Many Ranges", "Authors": "Ann Vale, Bo Lind", "Read Status": "read", "Read Count": "4",
			"Dates Read": "2023/06/01-2023/06/05, 2020/02/01-2020/02/09,  2021/01/01", "Star Rating": "2.25", "Format": "digital",
		},
		map[string]string{"Title": "Undated Read", "Authors": "Ann Vale", "Read Status": "read", "Last Date Read": "2022/02/02"},
		map[string]string{"Title": "Gave Up Too", "Authors": "Ann Vale", "Read Status": "did-not-finish"},
		map[string]string{"Title": "On Hold", "Authors": "Ann Vale", "Read Status": "paused", "Dates Read": "2019/01/01-2019/01/09, 2026/10/01-"},
		map[string]string{"Title": "Later", "Authors": "Ann Vale", "Read Status": "to-read", "Date Added": "2024/05/05"},
		map[string]string{"Title": "Sooner", "Authors": "Ann Vale", "Read Status": "to-read", "Date Added": "2023/05/05"},
	)
	rows = rowsByTitle(api.mustUpload(content))
	many := rows["Many Ranges"]
	assert.Equal(t, []string{"Ann Vale", "Bo Lind"}, many.Data.Authors)
	assert.Equal(t, 9, *many.Data.RatingUnits)
	assert.Equal(t, []string{"finished 2020-02-01..2020-02-09", "finished 2023-06-01..2023-06-05", "finished ?..2021-01-01", "finished ?..?"}, planPasses(many.Data.Passes),
		"each range is a pass, and a read count above them adds undated ones")
	assert.Equal(t, []string{"finished ?..2022-02-02"}, planPasses(rows["Undated Read"].Data.Passes))
	assert.Equal(t, []string{"abandoned ?..?"}, planPasses(rows["Gave Up Too"].Data.Passes))
	onHold := rows["On Hold"].Data.Passes
	assert.Equal(t, []string{"finished 2019-01-01..2019-01-09", "underway 2026-10-01..?"}, planPasses(onHold))
	assert.True(t, onHold[len(onHold)-1].Paused)
	assert.Equal(t, 2, *rows["Later"].Data.ToReadOrder)
	assert.Equal(t, 1, *rows["Sooner"].Data.ToReadOrder)
}

func TestImport_SearchesUnlinkedReadThroughsByIdentity(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	content := goodreads(t,
		map[string]string{"Book Id": "1", "Title": "Paper Moons", "Author": "Odile Varn", "Exclusive Shelf": "read", "Read Count": "2"},
		map[string]string{"Book Id": "2", "Title": "Iron Choir", "Author": "Pell Arden", "Exclusive Shelf": "read"},
	)
	api.importAll(content)

	rec := api.do(http.MethodGet, "/imports/unlinked?search=varn", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	found := decode[[]HistoryImportUnlinked](t, rec)
	require.Len(t, found, 1)
	assert.Equal(t, "Paper Moons", found[0].Title)
	assert.Equal(t, 2, found[0].Count, "rereads are one identity")
	rec = api.do(http.MethodGet, "/imports/unlinked", nil)
	assert.Len(t, decode[[]HistoryImportUnlinked](t, rec), 2)
}

// Failing to look up a row of a draft that exists is a server error, not a
// row that isn't there.
func TestImport_RowSessionsDatabaseFailureIs500(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	row := api.mustUpload(fixture(t, "goodreads.csv")).Rows[0]
	_, err := db.ExecContext(context.Background(), `DROP TABLE history_import_rows`)
	require.NoError(t, err)

	rec := api.do(http.MethodGet, fmt.Sprintf("/imports/draft/rows/%d/sessions", row.ID), nil)
	assert.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
}

// A database failure is a server error, not one of the refusals.
func TestImport_DatabaseFailureIs500(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	_, err := db.ExecContext(context.Background(), `DROP TABLE history_import_rows`)
	require.NoError(t, err)
	_, err = db.ExecContext(context.Background(), `DROP TABLE history_imports`)
	require.NoError(t, err)

	assert.Equal(t, http.StatusInternalServerError, api.upload(fixture(t, "goodreads.csv")).Code)
	assert.Equal(t, http.StatusInternalServerError, api.do(http.MethodGet, "/imports/draft?today="+today, nil).Code)
	assert.Equal(t, http.StatusInternalServerError, api.applyID(1).Code)
	assert.Equal(t, http.StatusInternalServerError, api.do(http.MethodDelete, "/imports/draft", nil).Code)
	assert.Equal(t, http.StatusInternalServerError, api.updateRow(1, UpdateHistoryImportRowPayload{Confirmed: ptr(true)}).Code)
	assert.Equal(t, http.StatusInternalServerError, api.do(http.MethodGet, "/imports/draft/rows/1/sessions", nil).Code)
	assert.Equal(t, http.StatusInternalServerError,
		api.do(http.MethodPost, "/imports/draft/rows/bulk", UpdateHistoryImportRowsPayload{ID: 1, Skip: true, Today: today}).Code)
	assert.Equal(t, http.StatusInternalServerError,
		api.do(http.MethodPatch, "/imports/draft/shelves", UpdateHistoryImportShelfPayload{ID: 1, Name: "favorites", Today: today}).Code)
}

// A confirmed row whose Book goes before the import is applied is undecided
// again, rather than leaving Apply to fail on it.
func TestImport_AConfirmedRowWhoseBookGoesIsUndecidedAgain(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Northbound", []string{"Asha Kell"}, models.FileTypeEPUB)

	content := goodreads(t, map[string]string{"Book Id": "1", "Title": "Northbound", "Author": "Asha Kell", "Exclusive Shelf": "read"})
	api.mustUpload(content)
	require.Zero(t, api.confirmAll().Undecided)
	_, err := db.ExecContext(context.Background(), `DELETE FROM books WHERE id = ?`, book.ID)
	require.NoError(t, err)

	draft := api.draft()
	assert.Equal(t, 1, draft.Undecided)
	assert.False(t, draft.Rows[0].Confirmed)
	assert.False(t, draft.Rows[0].Ready)
	assert.Equal(t, http.StatusUnprocessableEntity, api.apply().Code)
}

// A row pointed at an Unlinked Read-through that's linked meanwhile waits
// for a new choice, rather than coming in under the row's own title.
func TestImport_ARowPointedAtAnUnlinkedReadThroughLinkedSinceIsUndecided(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	gone := lib.add("Philosopher's Stone", []string{"J. K. Rowling"}, models.FileTypeEPUB)
	api.transition(gone.ID, "finish")
	rtID := api.book(gone.ID).ReadThroughs[0].ID
	_, err := db.ExecContext(context.Background(), `DELETE FROM books WHERE id = ?`, gone.ID)
	require.NoError(t, err)

	content := storyGraph(t, map[string]string{"Title": "Sorcerer's Stone", "Authors": "J.K. Rowling", "Read Status": "read", "Dates Read": "2020/01/01-2020/01/09"})
	row := api.mustUpload(content).Rows[0]
	draft := api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked), ReadThroughID: &rtID})
	require.True(t, draft.Rows[0].Confirmed)

	back := lib.add("Philosopher's Stone", []string{"J. K. Rowling"}, models.FileTypeEPUB)
	rec := api.do(http.MethodPost, fmt.Sprintf("/read-throughs/%d/book", rtID), reading.ChangeReadThroughBookPayload{BookID: &back.ID, Today: today})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	draft = api.draft()
	assert.Equal(t, 1, draft.Undecided)
	assert.Nil(t, draft.Rows[0].Plan)
}

func TestImport_ApplyRefusesADraftOtherThanTheOneReviewed(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	content := goodreads(t, map[string]string{"Book Id": "1", "Title": "Nowhere", "Author": "Ann Vale", "Exclusive Shelf": "read"})

	reviewed := api.mustUpload(content).ID
	require.Equal(t, http.StatusNoContent, api.do(http.MethodDelete, "/imports/draft", nil).Code)
	api.mustUpload(content)
	api.confirmAll()

	assert.Equal(t, http.StatusConflict, api.applyID(reviewed).Code)
	assert.Empty(t, api.unlinked(), "nothing is applied")
}

// Pointing a row elsewhere drops the choices made for its old target.
func TestImport_DayChoicesFollowTheirConflicts(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	glass := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	lib.add("Northbound", []string{"Asha Kell"}, models.FileTypeEPUB)
	other := lib.add("Northbound Again", []string{"Asha Kell"}, models.FileTypeEPUB)
	api.transition(glass.ID, "finish")
	api.patchReadThrough(api.book(glass.ID).ReadThroughs[0].ID, strp("2021-03-01"), strp("2021-03-12"))

	content := goodreads(t,
		map[string]string{"Book Id": "1", "Title": "The Glass Orchard", "Author": "Mara Quill", "Exclusive Shelf": "read", "Date Read": "2021/03/10"},
		map[string]string{"Book Id": "2", "Title": "Northbound", "Author": "Asha Kell", "Exclusive Shelf": "read", "Date Read": "2022/05/01"},
	)
	api.mustUpload(content)
	rows := rowsByTitle(api.draft())
	rows = rowsByTitle(api.mustUpdateRow(rows["The Glass Orchard"].ID, UpdateHistoryImportRowPayload{KeepDays: strp(reading.KeepDaysReadThrough)}))
	assert.Equal(t, reading.KeepDaysReadThrough, rows["The Glass Orchard"].PassChoices[0].KeepDays)

	api.mustUpdateRow(rows["The Glass Orchard"].ID, UpdateHistoryImportRowPayload{Duplicate: strp(models.HistoryImportDuplicateSameImportedDays)})
	rows = rowsByTitle(api.mustUpdateRow(rows["The Glass Orchard"].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &other.ID}))
	assert.Equal(t, reading.KeepDaysBook, rows["The Glass Orchard"].PassChoices[0].KeepDays)
	assert.Empty(t, rows["The Glass Orchard"].PassChoices[0].Duplicate, "back to Shisho's call")
}

func TestImport_ReadsAnExportThatStartsWithAByteOrderMarkAndQuotedHeaders(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))

	content := "\ufeff\"Book Id\",\"Title\",\"Author\",\"Exclusive Shelf\",\"My Rating\",\"Date Read\"\n1,Northbound,Asha Kell,read,4,2022/05/01\n"
	draft := api.mustUpload(content)
	assert.Equal(t, models.HistoryImportServiceGoodreads, draft.Service)
	assert.Len(t, draft.Rows, 1)
}

// A read count no one reads to is refused, naming the book, rather than
// bringing in fewer than the export says or holding millions of passes.
func TestImport_RefusesAReadCountNoOneReadsTo(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))

	content := goodreads(t, map[string]string{"Book Id": "1", "Title": "Northbound", "Author": "Asha Kell", "Exclusive Shelf": "read", "Read Count": "2000000000"})
	rec := api.upload(content)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), `\"Northbound\" has a Read Count of 2000000000`)

	content = goodreads(t, map[string]string{"Book Id": "1", "Title": "Northbound", "Author": "Asha Kell", "Exclusive Shelf": "read", "Read Count": "100"})
	assert.Len(t, api.mustUpload(content).Rows[0].Data.Passes, 100, "a hundred is still brought in whole")
}

// A database failure while checking a row's chosen Book or Unlinked
// Read-through is the server's, not a missing one.
func TestImport_DatabaseFailureCheckingATargetIs500(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	content := goodreads(t, map[string]string{"Book Id": "1", "Title": "Nowhere", "Author": "Ann Vale", "Exclusive Shelf": "read"})
	row := api.mustUpload(content).Rows[0]
	_, err := db.ExecContext(context.Background(), `ALTER TABLE books RENAME TO books_gone`)
	require.NoError(t, err)
	_, err = db.ExecContext(context.Background(), `ALTER TABLE read_throughs RENAME TO read_throughs_gone`)
	require.NoError(t, err)

	id := 1
	rec := api.updateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &id})
	assert.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
	rec = api.updateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked), ReadThroughID: &id})
	assert.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
}

// A row pointed at an Unlinked Read-through that's then deleted waits for
// a new choice, though the delete clears which one it was.
func TestImport_ARowPointedAtAnUnlinkedReadThroughDeletedSinceIsUndecided(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	gone := lib.add("Philosopher's Stone", []string{"J. K. Rowling"}, models.FileTypeEPUB)
	api.transition(gone.ID, "finish")
	rtID := api.book(gone.ID).ReadThroughs[0].ID
	_, err := db.ExecContext(context.Background(), `DELETE FROM books WHERE id = ?`, gone.ID)
	require.NoError(t, err)

	content := storyGraph(t, map[string]string{"Title": "Sorcerer's Stone", "Authors": "J.K. Rowling", "Read Status": "read", "Dates Read": "2020/01/01-2020/01/09"})
	row := api.mustUpload(content).Rows[0]
	require.True(t, api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked), ReadThroughID: &rtID}).Rows[0].Confirmed)
	require.Equal(t, http.StatusOK, api.do(http.MethodDelete, fmt.Sprintf("/read-throughs/%d", rtID), nil).Code)

	draft := api.draft()
	assert.Equal(t, 1, draft.Undecided)
	assert.Equal(t, http.StatusUnprocessableEntity, api.apply().Code)
	assert.Empty(t, api.unlinked(), "nothing comes in under the export's own title")
}

// Apply reads the draft before its transaction; a row changed in between,
// as from another tab, makes it refuse and apply nothing.
func TestImport_ApplyRefusesRowsChangedWhileApplying(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	svc := NewService(db)
	content := goodreads(t,
		map[string]string{"Book Id": "1", "Title": "Nowhere", "Author": "Ann Vale", "Exclusive Shelf": "read"},
		map[string]string{"Book Id": "2", "Title": "Elsewhere", "Author": "Ann Vale", "Exclusive Shelf": "read"},
	)
	api := newImportAPI(t, db, user)
	draft := api.mustUpload(content)
	api.confirmAll()
	ctx := context.Background()
	v, err := svc.view(ctx, user, today)
	require.NoError(t, err)

	_, err = db.NewUpdate().Model((*models.HistoryImportRow)(nil)).
		Set("target = ?", models.HistoryImportTargetSkip).Set("confirmed = FALSE").
		Where("id = ?", draft.Rows[0].ID).Exec(ctx)
	require.NoError(t, err)
	err = svc.requireUnchanged(ctx, mustTx(t, db), v.imp.ID, v.rows)
	assert.ErrorIs(t, err, ErrRowsChanged)
}

func mustTx(t *testing.T, db *bun.DB) bun.Tx {
	t.Helper()
	tx, err := db.BeginTx(context.Background(), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	return tx
}

// Skip all skips every row of a group, and only that group: those rows
// bring in nothing, and what Shisho has stays as it is.
func TestImport_SkipAllSkipsAGroup(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	content := goodreads(t,
		map[string]string{"Book Id": "1", "Title": "The Glass Orchard", "Author": "Mara Quill", "Exclusive Shelf": "read", "Date Read": "2021/03/10"},
		map[string]string{"Book Id": "2", "Title": "Nowhere", "Author": "Ann Vale", "Exclusive Shelf": "read", "My Rating": "4"},
		map[string]string{"Book Id": "3", "Title": "Elsewhere", "Author": "Ann Vale", "Exclusive Shelf": "read"},
	)
	api.mustUpload(content)

	rows := rowsByTitle(api.bulk(UpdateHistoryImportRowsPayload{Group: strp(models.HistoryImportGroupUnlinked), Skip: true}))
	for _, title := range []string{"Nowhere", "Elsewhere"} {
		require.NotNil(t, rows[title].Target)
		assert.Equal(t, models.HistoryImportTargetSkip, *rows[title].Target, title)
		assert.False(t, rows[title].Confirmed, title)
	}
	assert.Equal(t, models.HistoryImportTargetBook, *rows["The Glass Orchard"].Target, "another group is left alone")

	api.confirmAll()
	applied := api.mustApply()
	assert.Equal(t, 2, applied.RowsSkipped)
	assert.Equal(t, 1, applied.ReadThroughsCreated)
	assert.Empty(t, api.unlinked())
}

// StoryGraph's ranges read the same with either separator in their days.
func TestImport_ReadsStoryGraphRangesWrittenWithDashes(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))

	content := storyGraph(t, map[string]string{"Title": "Northbound", "Authors": "Asha Kell", "Read Status": "read",
		"Dates Read": "2020-02-01-2020-02-09, 2023/06/01-2023/06/05, -2024-01-03"})
	passes := api.mustUpload(content).Rows[0].Data.Passes
	require.Len(t, passes, 3)
	assert.Equal(t, strp("2020-02-01"), passes[0].BeginDay)
	assert.Equal(t, strp("2020-02-09"), passes[0].EndDay)
	assert.Equal(t, strp("2023-06-05"), passes[1].EndDay)
	assert.Nil(t, passes[2].BeginDay)
	assert.Equal(t, strp("2024-01-03"), passes[2].EndDay)
}

// Undoing Skip all puts each skipped row of a group back where it matched,
// still to be confirmed: a row that matched several Books waits for a
// choice again.
func TestImport_UndoSkipAllPutsAGroupBack(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	glass := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	lib.add("Twin Tide", []string{"Ann Vale"}, models.FileTypeEPUB)
	lib.add("Twin Tide", []string{"Ann Vale"}, models.FileTypeCBZ)
	content := goodreads(t,
		map[string]string{"Book Id": "1", "Title": "The Glass Orchard", "Author": "Mara Quill", "Exclusive Shelf": "read"},
		map[string]string{"Book Id": "2", "Title": "Twin Tide", "Author": "Ann Vale", "Exclusive Shelf": "read"},
		map[string]string{"Book Id": "3", "Title": "Nowhere", "Author": "Ann Vale", "Exclusive Shelf": "read"},
	)
	api.mustUpload(content)
	for _, group := range []string{models.HistoryImportGroupSuggested, models.HistoryImportGroupNeedsChoice, models.HistoryImportGroupUnlinked} {
		api.bulk(UpdateHistoryImportRowsPayload{Group: strp(group), Skip: true})
		api.bulk(UpdateHistoryImportRowsPayload{Group: strp(group), Unskip: true})
	}

	rows := rowsByTitle(api.draft())
	require.NotNil(t, rows["The Glass Orchard"].Target)
	assert.Equal(t, models.HistoryImportTargetBook, *rows["The Glass Orchard"].Target)
	require.NotNil(t, rows["The Glass Orchard"].Book)
	assert.Equal(t, glass.ID, rows["The Glass Orchard"].Book.Book.ID)
	assert.Nil(t, rows["Twin Tide"].Target, "several matches wait for a choice")
	require.NotNil(t, rows["Nowhere"].Target)
	assert.Equal(t, models.HistoryImportTargetUnlinked, *rows["Nowhere"].Target)
	for title, row := range rows {
		assert.False(t, row.Confirmed, title)
	}
}

// Each row's plan says the Reading Status its Book has now and the one
// applying it leaves, as Shisho derives it: a paused pass leaves it
// Paused, a finish makes a Book with no status Read, a finish older than
// the latest ending changes nothing, and To Read outranks an ended pass.
func TestImport_PlanSaysTheStatusApplyingLeaves(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	paused := lib.add("Quiet Engines", []string{"Liu Wen"}, models.FileTypeEPUB)
	fresh := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	older := lib.add("Lantern Season", []string{"Ida Brook"}, models.FileTypeEPUB)
	api.transition(older.ID, "start")
	api.transition(older.ID, "abandon")
	queued := lib.add("Salt Roads", []string{"Ann Vale"}, models.FileTypeEPUB)
	api.transition(queued.ID, "to-read")
	content := storyGraph(t,
		map[string]string{"Title": "Quiet Engines", "Authors": "Liu Wen", "Read Status": "paused", "Dates Read": "2026/11/20-"},
		map[string]string{"Title": "The Glass Orchard", "Authors": "Mara Quill", "Read Status": "read", "Dates Read": "2021/03/10"},
		map[string]string{"Title": "Lantern Season", "Authors": "Ida Brook", "Read Status": "read", "Dates Read": "2020/01/05"},
		map[string]string{"Title": "Salt Roads", "Authors": "Ann Vale", "Read Status": "read", "Dates Read": "2019/06/01"},
	)
	rows := rowsByTitle(api.mustUpload(content))
	status := func(s *string) string {
		if s == nil {
			return "none"
		}
		return *s
	}
	want := map[string][2]string{
		"Quiet Engines":     {"none", models.ReadingStatusPaused},
		"The Glass Orchard": {"none", models.ReadingStatusRead},
		"Lantern Season":    {models.ReadingStatusDidNotFinish, models.ReadingStatusDidNotFinish},
		"Salt Roads":        {models.ReadingStatusToRead, models.ReadingStatusToRead},
	}
	for title, w := range want {
		plan := rows[title].Plan
		require.NotNil(t, plan, title)
		got := [2]string{status(plan.Status), status(plan.StatusAfter)}
		assert.Equal(t, w, got, title)
	}

	api.confirmAll()
	api.mustApply()
	for title, book := range map[string]*models.Book{"Quiet Engines": paused, "The Glass Orchard": fresh, "Lantern Season": older, "Salt Roads": queued} {
		assert.Equal(t, want[title][1], status(api.book(book.ID).Status), "%s: the plan said what applying did", title)
	}
}

// Linking an Unlinked Read-through that has a Rating gives its Book that
// Rating when the user hasn't rated the Book, and the plan says so.
func TestImport_PlanSaysLinkingBringsTheUnlinkedRating(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	gone := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	api.transition(gone.ID, "finish")
	ctx := context.Background()
	require.NoError(t, reading.UnlinkBooks(ctx, db, []int{gone.ID}))
	_, err := db.NewDelete().Model((*models.Book)(nil)).Where("id = ?", gone.ID).Exec(ctx)
	require.NoError(t, err)
	_, err = db.NewUpdate().Model((*models.ReadThrough)(nil)).Set("rating = 12").Where("user_id = ? AND book_id IS NULL", user.ID).Exec(ctx)
	require.NoError(t, err)

	back := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	content := goodreads(t, map[string]string{"Book Id": "1", "Title": "The Glass Orchard", "Author": "Mara Quill", "Exclusive Shelf": "read", "Date Read": "2021/03/10"})
	row := api.mustUpload(content).Rows[0]
	require.NotNil(t, row.Plan)
	assert.Equal(t, 1, row.Plan.Links)
	assert.True(t, row.Plan.LinksRating)

	api.confirmAll()
	api.mustApply()
	rating := api.book(back.ID).Rating
	require.NotNil(t, rating)
	assert.InDelta(t, 3.0, *rating, 0.001)
}

// Undo skip all leaves a row whose matched Book has been deleted since to
// be chosen again, and puts the rest of the group back.
func TestImport_UndoSkipAllLeavesARowWhoseBookIsGoneToBeChosen(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	glass := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	lantern := lib.add("Lantern Season", []string{"Ida Brook"}, models.FileTypeEPUB)
	content := goodreads(t,
		map[string]string{"Book Id": "1", "Title": "The Glass Orchard", "Author": "Mara Quill", "Exclusive Shelf": "read"},
		map[string]string{"Book Id": "2", "Title": "Lantern Season", "Author": "Ida Brook", "Exclusive Shelf": "read"},
	)
	group := rowsByTitle(api.mustUpload(content))["The Glass Orchard"].Group
	api.bulk(UpdateHistoryImportRowsPayload{Group: strp(group), Skip: true})
	_, err := db.NewDelete().Model((*models.Book)(nil)).Where("id = ?", glass.ID).Exec(context.Background())
	require.NoError(t, err)

	rows := rowsByTitle(api.bulk(UpdateHistoryImportRowsPayload{Group: strp(group), Unskip: true}))
	assert.Nil(t, rows["The Glass Orchard"].Target, "its Book is gone, so it waits for a choice")
	require.NotNil(t, rows["Lantern Season"].Book)
	assert.Equal(t, lantern.ID, rows["Lantern Season"].Book.Book.ID)
}

// The choices a row's plan asked for were about the Book it went to, so
// skipping it and undoing the skip starts it from the defaults, as moving
// it to another Book does.
func TestImport_SkipAllForgetsChoicesMadeForTheOldTarget(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	other := lib.add("Lantern Season", []string{"Ida Brook"}, models.FileTypeEPUB)
	content := goodreads(t, map[string]string{"Book Id": "1", "Title": "The Glass Orchard", "Author": "Mara Quill", "Exclusive Shelf": "read"})
	row := api.mustUpload(content).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &other.ID})
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{
		KeepDays: strp(reading.KeepDaysReadThrough), Duplicate: strp(models.HistoryImportDuplicateSameImportedDays),
	})

	api.bulk(UpdateHistoryImportRowsPayload{Group: strp(row.Group), Skip: true})
	got := api.bulk(UpdateHistoryImportRowsPayload{Group: strp(row.Group), Unskip: true}).Rows[0]
	assert.Equal(t, reading.KeepDaysBook, got.PassChoices[0].KeepDays)
	assert.Empty(t, got.PassChoices[0].Duplicate, "back to Shisho's call")
}

// A bulk change names the draft the page shows, so a page left open on a
// draft discarded since can't change another.
func TestImport_BulkRefusesADraftOtherThanTheOneReviewed(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	content := goodreads(t, map[string]string{"Book Id": "1", "Title": "Nowhere", "Author": "Ann Vale", "Exclusive Shelf": "read"})
	stale := api.mustUpload(content).ID
	require.Equal(t, http.StatusNoContent, api.do(http.MethodDelete, "/imports/draft", nil).Code)
	api.mustUpload(content)

	rec := api.do(http.MethodPost, "/imports/draft/rows/bulk", UpdateHistoryImportRowsPayload{ID: stale, Skip: true, Today: today})
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.False(t, skipped(&models.HistoryImportRow{Target: api.draft().Rows[0].Target}))
}

// An edit of one row that read it before another change to it, such as a
// Skip all from another tab, is refused rather than undoing that change.
func TestImport_ARowEditRefusesAChangeMadeMeanwhile(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	content := goodreads(t, map[string]string{"Book Id": "1", "Title": "The Glass Orchard", "Author": "Mara Quill", "Exclusive Shelf": "read"})
	row := api.mustUpload(content).Rows[0]

	// Between the edit's read and its write, the row is skipped.
	hook := &skipBeforeWrite{db: db, rowID: row.ID}
	testdb.AddQueryHook(t, db, hook)
	rec := api.updateRow(row.ID, UpdateHistoryImportRowPayload{Confirmed: ptr(true)})
	require.True(t, hook.done)
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.True(t, skipped(&models.HistoryImportRow{Target: api.draft().Rows[0].Target}))
}

type skipBeforeWrite struct {
	db    *bun.DB
	rowID int
	done  bool
}

func (h *skipBeforeWrite) BeforeQuery(ctx context.Context, e *bun.QueryEvent) context.Context {
	if h.done || !strings.HasPrefix(e.Query, `UPDATE "history_import_rows"`) {
		return ctx
	}
	h.done = true
	_, err := h.db.ExecContext(ctx, `UPDATE history_import_rows SET target = 'skip', target_book_id = NULL, confirmed = FALSE WHERE id = ?`, h.rowID)
	if err != nil {
		panic(err)
	}
	return ctx
}

func (h *skipBeforeWrite) AfterQuery(context.Context, *bun.QueryEvent) {}

// Undo skip all rechecks the matched Books as it writes, so one deleted
// after the draft was read leaves its row to be chosen rather than failing
// the whole group.
func TestImport_UndoSkipAllRechecksBooksAsItWrites(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	glass := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	lib.add("Lantern Season", []string{"Ida Brook"}, models.FileTypeEPUB)
	content := goodreads(t,
		map[string]string{"Book Id": "1", "Title": "The Glass Orchard", "Author": "Mara Quill", "Exclusive Shelf": "read"},
		map[string]string{"Book Id": "2", "Title": "Lantern Season", "Author": "Ida Brook", "Exclusive Shelf": "read"},
	)
	draft := api.mustUpload(content)
	group := draft.Rows[0].Group
	api.bulk(UpdateHistoryImportRowsPayload{Group: strp(group), Skip: true})

	svc := NewService(db)
	ctx := context.Background()
	v, err := svc.view(ctx, user, today)
	require.NoError(t, err)
	_, err = db.NewDelete().Model((*models.Book)(nil)).Where("id = ?", glass.ID).Exec(ctx)
	require.NoError(t, err)
	require.NoError(t, svc.writeRows(ctx, v, UpdateHistoryImportRowsPayload{ID: draft.ID, Group: strp(group), Unskip: true, Today: today}))

	rows := rowsByTitle(api.draft())
	assert.Nil(t, rows["The Glass Orchard"].Target)
	assert.NotNil(t, rows["Lantern Season"].Book)
}

// The plan pairs a Book's Read-throughs and the Unlinked ones linking to it
// in the order they're recorded, as Apply reads them once linked, so the
// pass a duplicate choice says is the same is the one Apply changes.
func TestImport_PlanPairsLinkedReadThroughsInTheOrderApplyDoes(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	ctx := context.Background()
	gone := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	api.transition(gone.ID, "finish")
	api.patchReadThrough(api.book(gone.ID).ReadThroughs[0].ID, strp("2020-05-01"), strp("2020-05-10"))
	require.NoError(t, reading.UnlinkBooks(ctx, db, []int{gone.ID}))
	_, err := db.NewDelete().Model((*models.Book)(nil)).Where("id = ?", gone.ID).Exec(ctx)
	require.NoError(t, err)

	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	api.transition(book.ID, "start")
	api.transition(book.ID, "abandon")
	api.patchReadThrough(api.book(book.ID).ReadThroughs[0].ID, strp("2024-01-01"), strp("2024-02-01"))
	api.transition(book.ID, "finish")
	finished := api.book(book.ID).ReadThroughs
	require.Len(t, finished, 2)
	for _, rt := range finished {
		if rt.Outcome == models.ReadThroughOutcomeFinished {
			api.patchReadThrough(rt.ID, strp("2025-01-01"), strp("2025-02-01"))
		}
	}

	content := goodreads(t, map[string]string{"Book Id": "1", "Title": "The Glass Orchard", "Author": "Mara Quill", "Exclusive Shelf": "read", "Date Read": "2019/03/10"})
	row := api.mustUpload(content).Rows[0]
	row = rowsByTitle(api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Duplicate: strp(models.HistoryImportDuplicateSameImportedDays)}))["The Glass Orchard"]
	require.NotNil(t, row.Plan)
	require.Len(t, row.Plan.Duplicates, 1)
	assert.Equal(t, "2020-05-10", *row.Plan.Duplicates[0].Existing.EndDay, "the linked finish, recorded first")
	require.NotNil(t, row.Plan.StatusAfter)

	api.confirmAll()
	api.mustApply()
	after := api.book(book.ID)
	require.NotNil(t, after.Status)
	assert.Equal(t, *row.Plan.StatusAfter, *after.Status)
	assert.Contains(t, passes(after.ReadThroughs), "finished 2025-01-01..2025-02-01")
}

// A Remove Reference choice left on a row that no longer needs one, as
// when the pass underway that needed it is gone, changes nothing, in the
// plan as in Apply.
func TestImport_AStaleRemoveReferenceChoiceChangesNothing(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Salt Roads", []string{"Ann Vale"}, models.FileTypeEPUB)
	rec := api.do(http.MethodPost, fmt.Sprintf("/books/%d/reference", book.ID), reading.MarkReferencePayload{})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	content := goodreads(t, map[string]string{"Book Id": "1", "Title": "Salt Roads", "Author": "Ann Vale", "Exclusive Shelf": "read", "Date Read": "2021/03/10"})
	row := api.mustUpload(content).Rows[0]
	row = api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Reference: strp(reading.ReferenceChoiceRemoveReference)}).Rows[0]
	require.NotNil(t, row.Plan)
	require.False(t, row.Plan.NeedsReferenceChoice)
	require.NotNil(t, row.Plan.StatusAfter)
	assert.Equal(t, models.ReadingStatusReference, *row.Plan.StatusAfter)

	api.confirmAll()
	api.mustApply()
	status := api.book(book.ID).Status
	require.NotNil(t, status)
	assert.Equal(t, models.ReadingStatusReference, *status)
}

func TestImport_PickingTheSameBookAgainKeepsTheReferenceChoice(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	book := newLibrary(t, db).add("Quiet Engines", []string{"Liu Wen"}, models.FileTypeEPUB)
	rec := api.do(http.MethodPost, fmt.Sprintf("/books/%d/reference", book.ID), reading.MarkReferencePayload{})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	row := api.mustUpload(storyGraph(t, map[string]string{
		"Title": "Quiet Engines", "Authors": "Liu Wen", "Read Status": "currently-reading", "Dates Read": "2026/11/20-",
	})).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Reference: strp(reading.ReferenceChoiceFinish)})

	draft := api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &book.ID})
	assert.Zero(t, draft.Undecided, "the choice was about this Book")
	if assert.NotNil(t, draft.Rows[0].Reference) {
		assert.Equal(t, reading.ReferenceChoiceFinish, *draft.Rows[0].Reference)
	}
}
