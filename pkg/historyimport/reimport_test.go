package historyimport

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/bookmatch"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// Importing the same history again adds only what isn't there, including
// what the reader decided by hand the first time: a pass they said is one
// Shisho has, and a book they matched to a Book themselves.

func TestImport_ASamePassKeptWithShishosDaysIsntAddedAgain(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Lantern Season", []string{"Ida Brook"}, models.FileTypeEPUB)
	// Mark as read on the day the reader set Shisho up.
	api.transition(book.ID, "finish")
	content := goodreads(t, map[string]string{"Book Id": "5", "Title": "Lantern Season", "Author": "Ida Brook", "Exclusive Shelf": "read", "Date Read": "2022/01/05"})

	row := api.mustUpload(content).Rows[0]
	require.Len(t, row.Plan.Duplicates, 1)
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Duplicate: strp(models.HistoryImportDuplicateSameBookDays)})
	api.confirmAll()
	api.mustApply()
	require.Equal(t, []string{"finished ?.." + today}, passes(api.book(book.ID).ReadThroughs))

	row = api.mustUpload(content).Rows[0]
	assert.Empty(t, row.Plan.Duplicates, "the pass is known to be the one Shisho has")
	assert.Empty(t, row.Plan.Creates)
	require.Len(t, row.Plan.Combines, 1)
	assert.False(t, row.Plan.Combines[0].Conflict)
	api.confirmAll()
	applied := api.mustApply()
	assert.Zero(t, applied.ReadThroughsCreated)
	assert.Zero(t, applied.ReadThroughsUpdated)
	assert.Equal(t, []string{"finished ?.." + today}, passes(api.book(book.ID).ReadThroughs))
}

func TestImport_ADayConflictKeptWithShishosDaysIsntAskedAgain(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	api.transition(book.ID, "finish")
	api.patchReadThrough(api.book(book.ID).ReadThroughs[0].ID, strp("2021-03-01"), strp("2021-03-12"))
	content := storyGraph(t, map[string]string{"Title": "The Glass Orchard", "Authors": "Mara Quill", "Read Status": "read", "Dates Read": "2021/03/01-2021/03/10", "Read Count": "1"})

	row := api.mustUpload(content).Rows[0]
	require.Len(t, row.Plan.Combines, 1)
	require.True(t, row.Plan.Combines[0].Conflict)
	api.confirmAll()
	api.mustApply()

	row = api.mustUpload(content).Rows[0]
	require.Len(t, row.Plan.Combines, 1)
	assert.False(t, row.Plan.Combines[0].Conflict, "Shisho's days were chosen for this pass already")
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"finished 2021-03-01..2021-03-12"}, passes(api.book(book.ID).ReadThroughs))
}

func TestImport_ARowMatchedByHandGoesToItsBookAgain(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Harry Potter and the Sorcerer's Stone", []string{"J.K. Rowling"}, models.FileTypeEPUB)
	content := goodreads(t, map[string]string{"Book Id": "77", "Title": "Harry Potter and the Philosopher's Stone (Harry Potter, #1)", "Author": "J.K. Rowling", "Exclusive Shelf": "read", "Date Read": "2005/07/16"})

	row := api.mustUpload(content).Rows[0]
	require.Equal(t, models.HistoryImportGroupUnlinked, row.Group, "the titles differ")
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &book.ID})
	api.confirmAll()
	api.mustApply()

	row = api.mustUpload(content).Rows[0]
	assert.Equal(t, models.HistoryImportGroupConfident, row.Group, "the reader matched it before")
	require.NotNil(t, row.Book)
	assert.Equal(t, book.ID, row.Book.Book.ID)
	assert.Empty(t, row.Plan.Creates)
	api.confirmAll()
	applied := api.mustApply()
	assert.Zero(t, applied.ReadThroughsCreated)
	assert.Empty(t, api.unlinked())
	assert.Equal(t, []string{"finished ?..2005-07-16"}, passes(api.book(book.ID).ReadThroughs))
}

func TestImport_AnUnlinkedReadThroughLinkedByHandTakesItsRowToTheBook(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	content := goodreads(t, map[string]string{"Book Id": "77", "Title": "Harry Potter and the Philosopher's Stone (Harry Potter, #1)", "Author": "J.K. Rowling", "Exclusive Shelf": "read", "Date Read": "2005/07/16"})
	api.importAll(content)
	unlinked := api.unlinked()
	require.Len(t, unlinked, 1)

	book := lib.add("Harry Potter and the Sorcerer's Stone", []string{"J.K. Rowling"}, models.FileTypeEPUB)
	rec := api.do(http.MethodPost, fmt.Sprintf("/read-throughs/%d/book", unlinked[0].ReadThrough.ID), reading.ChangeReadThroughBookPayload{BookID: &book.ID, Today: today})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	row := api.mustUpload(content).Rows[0]
	assert.Equal(t, models.HistoryImportGroupConfident, row.Group)
	require.NotNil(t, row.Book)
	assert.Equal(t, book.ID, row.Book.Book.ID)
	api.confirmAll()
	applied := api.mustApply()
	assert.Zero(t, applied.ReadThroughsCreated)
	assert.Empty(t, api.unlinked())
	assert.Equal(t, []string{"finished ?..2005-07-16"}, passes(api.book(book.ID).ReadThroughs))
}

func TestImport_ARowFollowsItsReadThroughToTheBookItWasMovedTo(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Harry Potter and the Sorcerer's Stone", []string{"J.K. Rowling"}, models.FileTypeEPUB)
	other := lib.add("The Illustrated Edition", []string{"J.K. Rowling"}, models.FileTypeEPUB)
	content := goodreads(t, map[string]string{"Book Id": "77", "Title": "Harry Potter and the Philosopher's Stone", "Author": "J.K. Rowling", "Exclusive Shelf": "read", "Date Read": "2005/07/16"})

	row := api.mustUpload(content).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &book.ID})
	api.confirmAll()
	api.mustApply()
	// The reader moves the Read-through to the Book it's really of.
	rt := api.book(book.ID).ReadThroughs[0]
	rec := api.do(http.MethodPost, fmt.Sprintf("/read-throughs/%d/book", rt.ID), reading.ChangeReadThroughBookPayload{BookID: &other.ID, Today: today})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	row = api.mustUpload(content).Rows[0]
	require.NotNil(t, row.Book)
	assert.Equal(t, other.ID, row.Book.Book.ID, "the Book it was moved to, not the one it left")
}

func TestImport_EachDayConflictHasItsOwnChoice(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Northbound", []string{"Asha Kell"}, models.FileTypeEPUB)
	// Shisho has both of StoryGraph's passes, each ending a few days later.
	api.transition(book.ID, "finish")
	first := api.book(book.ID).ReadThroughs[0].ID
	api.patchReadThrough(first, strp("2020-02-01"), strp("2020-02-11"))
	api.transition(book.ID, "finish")
	for _, rt := range api.book(book.ID).ReadThroughs {
		if rt.ID != first {
			api.patchReadThrough(rt.ID, strp("2023-06-01"), strp("2023-06-07"))
		}
	}
	content := storyGraph(t, map[string]string{"Title": "Northbound", "Authors": "Asha Kell", "Read Status": "read", "Dates Read": "2020/02/01-2020/02/09, 2023/06/01-2023/06/05", "Read Count": "2"})

	row := api.mustUpload(content).Rows[0]
	require.Len(t, row.Plan.Combines, 2)
	require.Len(t, row.PassChoices, 2)
	later := -1
	for _, c := range row.Plan.Combines {
		assert.True(t, c.Conflict)
		if *c.Imported.BeginDay == "2023-06-01" {
			later = c.Pass
		}
	}
	require.GreaterOrEqual(t, later, 0)

	row = rowsByTitle(api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: &later, KeepDays: strp(reading.KeepDaysReadThrough)}))["Northbound"]
	for i, choice := range row.PassChoices {
		want := reading.KeepDaysBook
		if i == later {
			want = reading.KeepDaysReadThrough
		}
		assert.Equal(t, want, choice.KeepDays, "pass %d", i)
	}
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"finished 2020-02-01..2020-02-11", "finished 2023-06-01..2023-06-05"}, passes(api.book(book.ID).ReadThroughs))
}

func TestImport_EachPossibleDuplicateHasItsOwnChoice(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Northbound", []string{"Asha Kell"}, models.FileTypeEPUB)
	api.transition(book.ID, "finish")
	first := api.book(book.ID).ReadThroughs[0].ID
	api.patchReadThrough(first, nil, strp("2026-01-01"))
	api.transition(book.ID, "finish")
	require.Len(t, api.book(book.ID).ReadThroughs, 2)
	content := storyGraph(t, map[string]string{"Title": "Northbound", "Authors": "Asha Kell", "Read Status": "read", "Dates Read": "2020/02/01-2020/02/09, 2023/06/01-2023/06/05", "Read Count": "2"})

	row := api.mustUpload(content).Rows[0]
	require.Len(t, row.Plan.Duplicates, 2)
	earlier := -1
	for _, d := range row.Plan.Duplicates {
		if *d.Imported.BeginDay == "2020-02-01" {
			earlier = d.Pass
		}
	}
	require.GreaterOrEqual(t, earlier, 0)

	// The 2020 pass is the one Shisho has as January's; the 2023 one is
	// another.
	row = rowsByTitle(api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: &earlier, Duplicate: strp(models.HistoryImportDuplicateSameImportedDays)}))["Northbound"]
	assert.Equal(t, []string{"finished 2023-06-01..2023-06-05"}, planPasses(row.Plan.Creates))
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"finished 2020-02-01..2020-02-09", "finished 2023-06-01..2023-06-05", "finished ?.." + today}, passes(api.book(book.ID).ReadThroughs))
}

func TestImport_ARowsFormatChoosesItsBookOverAnIdentifierMatchOfAnother(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	// Only the ebook's File carries the ISBN.
	lib.add("Saltwater Hymns", []string{"Noor Adair"}, models.FileTypeEPUB, models.IdentifierTypeISBN13, "9781841950013")
	audio := lib.add("Saltwater Hymns", []string{"Noor Adair"}, models.FileTypeM4B)
	content := storyGraph(t, map[string]string{"Title": "Saltwater Hymns", "Authors": "Noor Adair", "ISBN/UID": "9781841950013", "Format": "audio", "Read Status": "read", "Dates Read": "2024/01/01-2024/01/09", "Read Count": "1"})

	row := api.mustUpload(content).Rows[0]
	require.NotNil(t, row.Book)
	assert.Equal(t, audio.ID, row.Book.Book.ID, "a listen goes to the audiobook")
	require.Len(t, row.Candidates, 1)
}

func TestImport_ARowJoinedToAnUnlinkedReadThroughByHandJoinsItAgain(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	api.importAll(goodreads(t, map[string]string{"Book Id": "1", "Title": "Harry Potter and the Sorcerer's Stone", "Author": "J.K. Rowling", "Exclusive Shelf": "read", "Date Read": "2005/07/16"}))
	unlinked := api.unlinked()
	require.Len(t, unlinked, 1)
	content := storyGraph(t, map[string]string{"Title": "Harry Potter and the Philosopher's Stone", "Authors": "J.K. Rowling", "Read Status": "read", "Dates Read": "2005/07/01-2005/07/16", "Read Count": "1"})

	row := api.mustUpload(content).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked), ReadThroughID: &unlinked[0].ReadThrough.ID})
	api.confirmAll()
	api.mustApply()
	require.Len(t, api.unlinked(), 1, "the two are one pass")

	row = api.mustUpload(content).Rows[0]
	require.NotNil(t, row.Plan)
	assert.Equal(t, 1, row.Plan.Joins, "it joins the Read-through it was pointed at before")
	assert.Empty(t, row.Plan.Creates)
	api.confirmAll()
	applied := api.mustApply()
	assert.Zero(t, applied.ReadThroughsCreated)
	assert.Len(t, api.unlinked(), 1)
}

func TestImport_ARowShishoMatchedFollowsItsReadThroughToTheBookItWasMovedTo(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	wrong := lib.add("Lantern Season", []string{"Ida Brook"}, models.FileTypeEPUB)
	right := lib.add("Season of Lanterns", []string{"Ida Brook"}, models.FileTypeEPUB)
	content := goodreads(t, map[string]string{"Book Id": "5", "Title": "Lantern Season", "Author": "Ida Brook", "Exclusive Shelf": "read", "Date Read": "2022/01/05"})
	api.importAll(content)
	// The reader finds Shisho's match was wrong and fixes it with Change Book.
	rt := api.book(wrong.ID).ReadThroughs[0]
	rec := api.do(http.MethodPost, fmt.Sprintf("/read-throughs/%d/book", rt.ID), reading.ChangeReadThroughBookPayload{BookID: &right.ID, Today: today})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	row := api.mustUpload(content).Rows[0]
	require.NotNil(t, row.Book)
	assert.Equal(t, right.ID, row.Book.Book.ID)
	api.confirmAll()
	assert.Zero(t, api.mustApply().ReadThroughsCreated)
	assert.Empty(t, api.book(wrong.ID).ReadThroughs)
}

func TestImport_ARememberedBookOfAnotherFormatYieldsToOneOfTheRowsFormat(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	ebook := lib.add("Saltwater Hymns", []string{"Asha Kell"}, models.FileTypeEPUB)
	audiobook := lib.add("Saltwater Hymns", []string{"Asha Kell"}, models.FileTypeM4B)
	goodreadsRow := goodreads(t, map[string]string{"Book Id": "9", "Title": "Saltwater Hymns", "Author": "Asha Kell", "Exclusive Shelf": "read", "Date Read": "2021/05/01"})
	row := api.mustUpload(goodreadsRow).Rows[0]
	require.Equal(t, models.HistoryImportGroupNeedsChoice, row.Group)
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &ebook.ID})
	api.confirmAll()
	api.mustApply()

	listen := storyGraph(t, map[string]string{"Title": "Saltwater Hymns", "Authors": "Asha Kell", "Format": "audio", "Read Status": "read", "Dates Read": "2023/06/01-2023/06/05", "Read Count": "1"})
	row = api.mustUpload(listen).Rows[0]
	require.NotNil(t, row.Book)
	assert.Equal(t, audiobook.ID, row.Book.Book.ID, "a listen goes to the audiobook")
}

func TestImport_AnIdentifierMatchOfTheRowsFormatBeatsAnotherRowsRememberedBook(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	ebook := lib.add("Northbound", []string{"Asha Kell"}, models.FileTypeEPUB, models.IdentifierTypeISBN13, "9781841950013")
	audiobook := lib.add("Narrated Northbound", []string{"Asha Kell"}, models.FileTypeM4B)
	content := storyGraph(t,
		map[string]string{"Title": "Northbound", "Authors": "Asha Kell", "Format": "audio", "ISBN/UID": "B012345678", "Read Status": "read", "Dates Read": "2020/02/01-2020/02/09", "Read Count": "1"},
		map[string]string{"Title": "Northbound", "Authors": "Asha Kell", "Format": "ebook", "ISBN/UID": "9781841950013", "Read Status": "read", "Dates Read": "2023/06/01-2023/06/05", "Read Count": "1"},
	)
	rows := api.mustUpload(content).Rows
	api.mustUpdateRow(rows[0].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &audiobook.ID})
	api.confirmAll()
	api.mustApply()

	rows = api.mustUpload(content).Rows
	require.NotNil(t, rows[0].Book)
	assert.Equal(t, audiobook.ID, rows[0].Book.Book.ID)
	require.NotNil(t, rows[1].Book)
	assert.Equal(t, ebook.ID, rows[1].Book.Book.ID)
	api.confirmAll()
	assert.Zero(t, api.mustApply().ReadThroughsCreated)
}

func TestImport_ADayChoiceHoldsWhenTheRowsUnlinkedReadThroughLinksToo(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	content := storyGraph(t, map[string]string{"Title": "Northbound", "Authors": "Asha Kell", "Read Status": "read", "Dates Read": "2020/02/01-2020/02/09", "Read Count": "1"})
	api.importAll(content)
	require.Len(t, api.unlinked(), 1)
	lib := newLibrary(t, db)
	book := lib.add("Northbound", []string{"Asha Kell"}, models.FileTypeEPUB)
	api.transition(book.ID, "finish")
	api.patchReadThrough(api.book(book.ID).ReadThroughs[0].ID, strp("2020-02-01"), strp("2020-02-11"))

	row := api.mustUpload(content).Rows[0]
	require.Equal(t, 1, row.Plan.Links)
	require.Len(t, row.Plan.Combines, 1)
	require.True(t, row.Plan.Combines[0].Conflict)
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), KeepDays: strp(reading.KeepDaysReadThrough)})
	api.confirmAll()
	api.mustApply()

	assert.Equal(t, []string{"finished 2020-02-01..2020-02-09"}, passes(api.book(book.ID).ReadThroughs), "the dates the reader chose")
}

func TestImport_APassWhoseDaysAnotherImportReplacedIsntAddedAgain(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	lib.add("Northbound", []string{"Asha Kell"}, models.FileTypeEPUB)
	fromGoodreads := goodreads(t, map[string]string{"Book Id": "77", "Title": "Northbound", "Author": "Asha Kell", "Exclusive Shelf": "read", "Date Read": "2019/03/10"})
	fromStoryGraph := storyGraph(t, map[string]string{"Title": "Northbound", "Authors": "Asha Kell", "Read Status": "read", "Dates Read": "2020/02/01-2020/02/09", "Read Count": "1"})
	api.importAll(fromGoodreads)
	row := api.mustUpload(fromStoryGraph).Rows[0]
	require.Len(t, row.Plan.Duplicates, 1)
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Duplicate: strp(models.HistoryImportDuplicateSameImportedDays)})
	api.confirmAll()
	api.mustApply()

	assert.Zero(t, api.importAll(fromGoodreads).ReadThroughsCreated)
}

func TestImport_APassWhoseDaysTheReaderEditedIsAskedAboutAgain(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Northbound", []string{"Asha Kell"}, models.FileTypeEPUB)
	content := goodreads(t, map[string]string{"Book Id": "77", "Title": "Northbound", "Author": "Asha Kell", "Exclusive Shelf": "read", "Date Read": "2019/03/10"})
	api.importAll(content)
	api.patchReadThrough(api.book(book.ID).ReadThroughs[0].ID, nil, strp("2019-03-11"))

	// The reader's correction may be of another pass, so it's theirs to say.
	row := api.mustUpload(content).Rows[0]
	require.Len(t, row.Plan.Duplicates, 1)
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Duplicate: strp(models.HistoryImportDuplicateSameBookDays)})
	api.confirmAll()
	assert.Zero(t, api.mustApply().ReadThroughsCreated)
	assert.Equal(t, []string{"finished ?..2019-03-11"}, passes(api.book(book.ID).ReadThroughs))
}

func TestImport_AReadersDateCorrectionDoesntHoldAnotherPass(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	book := newLibrary(t, db).add("Northbound", []string{"Asha Kell"}, models.FileTypeEPUB)
	api.transition(book.ID, "finish")
	api.patchReadThrough(api.book(book.ID).ReadThroughs[0].ID, nil, strp("2019-03-10"))

	api.importAll(goodreads(t, map[string]string{"Book Id": "77", "Title": "Northbound", "Author": "Asha Kell", "Exclusive Shelf": "read", "Date Read": "2026/12/05"}))

	assert.Equal(t, []string{"finished ?..2019-03-10", "finished ?.." + today}, passes(api.book(book.ID).ReadThroughs))
}

func TestImport_DatesForAllKeepsAPassChoiceMadeMeanwhile(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	book := lib.add("Northbound", []string{"Asha Kell"}, models.FileTypeEPUB)
	api.transition(book.ID, "finish")
	api.patchReadThrough(api.book(book.ID).ReadThroughs[0].ID, strp("2020-02-01"), strp("2020-02-11"))
	api.transition(book.ID, "finish")
	content := storyGraph(t, map[string]string{"Title": "Northbound", "Authors": "Asha Kell", "Read Status": "read", "Dates Read": "2020/02/01-2020/02/09, 2023/06/01-2023/06/05", "Read Count": "2"})
	row := api.mustUpload(content).Rows[0]
	require.Len(t, row.Plan.Combines, 1)
	require.Len(t, row.Plan.Duplicates, 1)
	svc := NewService(db)
	// Dates for all reads the draft, and the reader answers the duplicate
	// in another tab before it writes.
	v, err := svc.view(context.Background(), user, today)
	require.NoError(t, err)
	duplicate := row.Plan.Duplicates[0].Pass
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: &duplicate, Duplicate: strp(models.HistoryImportDuplicateSameBookDays)})

	require.NoError(t, svc.writeRows(context.Background(), v, UpdateHistoryImportRowsPayload{KeepDays: strp(reading.KeepDaysReadThrough), Today: today}))

	assert.Equal(t, models.HistoryImportDuplicateSameBookDays, api.draft().Rows[0].PassChoices[duplicate].Duplicate)
}

func TestImport_AChoiceForAPassTheRowDoesntHaveIsRefused(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	content := storyGraph(t, map[string]string{"Title": "Northbound", "Authors": "Asha Kell", "Read Status": "read", "Dates Read": "2020/02/01-2020/02/09", "Read Count": "1"})
	row := api.mustUpload(content).Rows[0]

	rec := api.updateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(1), KeepDays: strp(reading.KeepDaysReadThrough)})

	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"validation_error"`)
	assert.Contains(t, rec.Body.String(), "The row has no such Read-through.")
	assert.Equal(t, []models.HistoryImportRowPassChoice{{KeepDays: reading.KeepDaysBook, Duplicate: models.HistoryImportDuplicateSeparate}}, api.draft().Rows[0].PassChoices, "nothing changes")
}

func TestImport_AnotherEditionsRememberedRecordDoesntBeatTheRowsIdentifier(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	first := lib.add("Harbor Lights: Part One", []string{"Ines Marr"}, models.FileTypeEPUB, models.IdentifierTypeGoodreads, "301")
	second := lib.add("Harbor Lights: Part Two", []string{"Ines Marr"}, models.FileTypeEPUB, models.IdentifierTypeGoodreads, "302")
	// Both parts are titled the same on Goodreads; only the ids tell them
	// apart.
	api.importAll(goodreads(t, map[string]string{"Book Id": "301", "Title": "Harbor Lights", "Author": "Ines Marr", "Exclusive Shelf": "read", "Date Read": "2019/02/05"}))
	require.Len(t, api.book(first.ID).ReadThroughs, 1)

	row := api.mustUpload(goodreads(t, map[string]string{"Book Id": "302", "Title": "Harbor Lights", "Author": "Ines Marr", "Exclusive Shelf": "read", "Date Read": "2022/04/05"})).Rows[0]

	require.NotNil(t, row.Book)
	assert.Equal(t, second.ID, row.Book.Book.ID)
	assert.Equal(t, models.HistoryImportGroupConfident, row.Group)
}

func TestImport_ARowMovedToABookOfAnotherFormatGoesThereAgain(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	audiobook := lib.add("Copper Road", []string{"Wen Oduya"}, models.FileTypeM4B)
	ebook := lib.add("Copper Road", []string{"Wen Oduya"}, models.FileTypeEPUB)
	content := storyGraph(t, map[string]string{"Title": "Copper Road", "Authors": "Wen Oduya", "Format": "audio", "ISBN/UID": "B012345678", "Read Status": "read", "Dates Read": "2020/02/01-2020/02/09", "Read Count": "1"})
	api.importAll(content)
	rt := api.book(audiobook.ID).ReadThroughs[0]
	// The listing's format was wrong: the reader read the ebook.
	rec := api.do(http.MethodPost, fmt.Sprintf("/read-throughs/%d/book", rt.ID), reading.ChangeReadThroughBookPayload{BookID: &ebook.ID, Today: today})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	row := api.mustUpload(content).Rows[0]
	require.NotNil(t, row.Book)
	assert.Equal(t, ebook.ID, row.Book.Book.ID)
	api.confirmAll()
	assert.Zero(t, api.mustApply().ReadThroughsCreated)
}

func TestImport_ARowSuggestedByFormatIsSuggestedAgain(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	audiobook := lib.add("Copper Road", []string{"Wen Oduya"}, models.FileTypeM4B)
	lib.add("Copper Road", []string{"Wen Oduya"}, models.FileTypeEPUB)
	content := storyGraph(t, map[string]string{"Title": "Copper Road", "Authors": "Wen Oduya", "Format": "audio", "Read Status": "read", "Dates Read": "2020/02/01-2020/02/09", "Read Count": "1"})
	first := api.mustUpload(content).Rows[0]
	require.Equal(t, models.HistoryImportGroupSuggested, first.Group)
	api.confirmAll()
	api.mustApply()

	row := api.mustUpload(content).Rows[0]

	assert.Equal(t, models.HistoryImportGroupSuggested, row.Group)
	require.NotNil(t, row.Book)
	assert.Equal(t, audiobook.ID, row.Book.Book.ID)
}

func TestImport_ABookRejectedForAnUnlinkedReadThroughIsntMatchedToItsRow(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	scan := lib.add("scan_0042", nil, models.FileTypeEPUB)
	content := goodreads(t, map[string]string{"Book Id": "77", "Title": "Lantern Season", "Author": "Ida Brook", "Exclusive Shelf": "read", "Date Read": "2020/02/09"})
	row := api.mustUpload(content).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &scan.ID})
	api.confirmAll()
	api.mustApply()
	rt := api.book(scan.ID).ReadThroughs[0]
	// The reader takes it off the Book, then says another isn't it either.
	rec := api.do(http.MethodPost, fmt.Sprintf("/read-throughs/%d/book", rt.ID), reading.ChangeReadThroughBookPayload{Today: today})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	other := lib.add("Lantern Season", []string{"Ida Brook"}, models.FileTypeEPUB, models.IdentifierTypeGoodreads, "77")
	require.Len(t, api.unlinked()[0].Suggestions, 1)
	rec = api.do(http.MethodDelete, fmt.Sprintf("/read-throughs/%d/suggestions/%d", rt.ID, other.ID), nil)
	require.Equal(t, http.StatusNoContent, rec.Code)

	row = api.mustUpload(content).Rows[0]

	assert.Nil(t, row.Book)
	assert.Equal(t, models.HistoryImportGroupUnlinked, row.Group)
}

func TestImport_AFinishedReadThroughDoesntHoldAPassStillUnderway(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	book := newLibrary(t, db).add("Copper Road", []string{"Wen Oduya"}, models.FileTypeEPUB)
	api.transition(book.ID, "start")
	api.patchReadThrough(api.book(book.ID).ReadThroughs[0].ID, strp("2020-02-03"), nil)
	content := storyGraph(t, map[string]string{"Title": "Copper Road", "Authors": "Wen Oduya", "Read Status": "currently-reading", "Dates Read": "2020/02/01-"})
	// The pass underway is said to be the Book's, which keeps its days.
	require.True(t, api.mustUpload(content).Rows[0].Plan.Combines[0].Conflict)
	api.confirmAll()
	api.mustApply()
	api.transition(book.ID, "finish")
	require.Equal(t, models.ReadingStatusRead, *api.book(book.ID).Status)

	row := api.mustUpload(content).Rows[0]
	require.True(t, row.Plan.UnderwayAfterEnded)
	api.confirmAll()
	api.mustApply()

	assert.Equal(t, models.ReadingStatusCurrentlyReading, *api.book(book.ID).Status)
}

// cancelAfterBooks cancels a context once the books query has run.
type cancelAfterBooks struct {
	cancel func()
}

func (h *cancelAfterBooks) BeforeQuery(ctx context.Context, _ *bun.QueryEvent) context.Context {
	return ctx
}

func (h *cancelAfterBooks) AfterQuery(_ context.Context, e *bun.QueryEvent) {
	if strings.Contains(e.Query, `FROM "books" AS "b"`) {
		h.cancel()
	}
}

func TestImport_MatchingRememberedBooksStopsWhenCanceled(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	book := newLibrary(t, db).add("Copper Road", nil, models.FileTypeEPUB)
	var rows []models.HistoryImportRowData
	var keys []bookmatch.Key
	var rts []models.ReadThrough
	for i := range 100 {
		title := fmt.Sprintf("Volume %d", i)
		rows = append(rows, models.HistoryImportRowData{Title: title, Authors: []string{"Wen Oduya"}})
		keys = append(keys, rowKey(rows[i]))
		rts = append(rts, models.ReadThrough{CreatedAt: time.Now(), UpdatedAt: time.Now(), UserID: user.ID, BookID: &book.ID, Outcome: models.ReadThroughOutcomeFinished, KnownAs: []models.ReadThroughIdentity{{Title: title, Authors: []string{"Wen Oduya"}}}})
	}
	_, err := db.NewInsert().Model(&rts).Exec(context.Background())
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	testdb.AddQueryHook(t, db, &cancelAfterBooks{cancel: cancel})

	_, err = NewService(db).knownBooks(ctx, user, rows, keys)

	assert.ErrorIs(t, err, context.Canceled)
}
