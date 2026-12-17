package historyimport

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cardOf is the draft's card holding row rowID.
func cardOf(t *testing.T, resp HistoryImportResponse, rowID int) HistoryImportCard {
	t.Helper()
	for _, card := range resp.Cards {
		for _, id := range card.RowIDs {
			if id == rowID {
				return card
			}
		}
	}
	t.Fatalf("no card holds row %d", rowID)
	return HistoryImportCard{}
}

// outcomePasses are an outcome's new Read-throughs as planPasses has them,
// each with the rows it comes from.
func outcomePasses(list []HistoryImportOutcomePass) []string {
	out := []string{}
	for _, p := range list {
		pass := planPasses([]models.HistoryImportPass{p.Pass})[0]
		out = append(out, pass)
	}
	return out
}

// sgRead is a StoryGraph row of a book read once, from begin to end.
func sgRead(title, begin, end string) map[string]string {
	return map[string]string{
		"Title": title, "Authors": "Sarah J. Maas", "Read Status": "read",
		"Last Date Read": end, "Dates Read": begin + "-" + end, "Read Count": "1",
	}
}

// Two editions of one book read on the same days are one Read-through: the
// second row's plan pairs with the first's, and the card says so.
func TestImport_RowsOnTheSameBookPlanAgainstEachOther(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	book := lib.add("A Court of Frost and Starlight", []string{"Sarah J. Maas"}, models.FileTypeEPUB)

	draft := api.mustUpload(storyGraph(t,
		sgRead("A Court of Frost and Starlight (1 of 1) [Dramatized Adaption]", "2026/11/10", "2026/11/12"),
		sgRead("A Court of Frost and Starlight [Dramatized Adaptation]", "2026/11/10", "2026/11/12"),
	))
	first, second := draft.Rows[0], draft.Rows[1]
	assert.Equal(t, []string{"finished 2026-11-10..2026-11-12"}, planPasses(first.Plan.Creates))
	assert.Empty(t, second.Plan.Creates, "the first row brings it in")
	require.Len(t, second.Plan.Combines, 1)
	require.NotNil(t, second.Plan.Combines[0].ExistingRowID)
	assert.Equal(t, first.ID, *second.Plan.Combines[0].ExistingRowID)

	require.Len(t, draft.Cards, 1)
	card := draft.Cards[0]
	assert.Equal(t, first.ID, card.ID)
	assert.Equal(t, []int{first.ID, second.ID}, card.RowIDs)
	require.NotNil(t, card.Outcome)
	assert.Equal(t, []string{"finished 2026-11-10..2026-11-12"}, outcomePasses(card.Outcome.Created))
	assert.Equal(t, []int{first.ID, second.ID}, card.Outcome.Created[0].RowIDs)
	assert.Nil(t, card.Outcome.StatusBefore)
	assert.Equal(t, models.ReadingStatusRead, *card.Outcome.StatusAfter)

	api.confirmAll()
	assert.Equal(t, 1, api.mustApply().ReadThroughsCreated)
	assert.Equal(t, []string{"finished 2026-11-10..2026-11-12"}, passes(api.book(book.ID).ReadThroughs))
}

// The card's status is the Book's once every row is in, not what one row
// would leave it as on its own.
func TestImport_CardStatusIsTheBooksOnceEveryRowIsIn(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	book := lib.add("A Court of Frost and Starlight", []string{"Sarah J. Maas"}, models.FileTypeEPUB)

	abandoned := map[string]string{
		"Title": "A Court of Frost and Starlight (1 of 1) [Dramatized Adaption]", "Authors": "Sarah J. Maas",
		"Read Status": "did-not-finish", "Read Count": "1",
	}
	draft := api.mustUpload(storyGraph(t, abandoned, sgRead("A Court of Frost and Starlight [Dramatized Adaptation]", "2026/11/10", "2026/11/12")))
	card := cardOf(t, draft, draft.Rows[0].ID)
	assert.Equal(t, []int{draft.Rows[0].ID, draft.Rows[1].ID}, card.RowIDs)
	assert.Equal(t, []string{"abandoned ?..?", "finished 2026-11-10..2026-11-12"}, outcomePasses(card.Outcome.Created))
	assert.Equal(t, models.ReadingStatusRead, *card.Outcome.StatusAfter, "a dated finish is later than an undated stop")

	api.confirmAll()
	api.mustApply()
	assert.Equal(t, models.ReadingStatusRead, *api.book(book.ID).Status)
	assert.Len(t, api.book(book.ID).ReadThroughs, 2)
}

// Two rows of one pass with different days: the later row's choice
// decides, keeping the earlier row's days unless it says otherwise.
func TestImport_ADayConflictBetweenRowsIsAChoice(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	book := lib.add("A Court of Frost and Starlight", []string{"Sarah J. Maas"}, models.FileTypeEPUB)

	draft := api.mustUpload(storyGraph(t,
		sgRead("A Court of Frost and Starlight", "2026/02/11", "2026/02/28"),
		sgRead("A Court of Frost and Starlight (Full-Cast Edition)", "2026/02/14", "2026/02/28"),
	))
	first, second := draft.Rows[0], draft.Rows[1]
	require.Len(t, second.Plan.Combines, 1)
	conflict := second.Plan.Combines[0]
	assert.True(t, conflict.Conflict)
	assert.Equal(t, first.ID, *conflict.ExistingRowID)
	assert.Equal(t, []string{"finished 2026-02-11..2026-02-28"}, outcomePasses(cardOf(t, draft, first.ID).Outcome.Created))

	draft = api.mustUpdateRow(second.ID, UpdateHistoryImportRowPayload{Pass: intp(0), KeepDays: strp(reading.KeepDaysReadThrough)})
	card := cardOf(t, draft, first.ID)
	assert.Equal(t, []string{"finished 2026-02-14..2026-02-28"}, outcomePasses(card.Outcome.Created))

	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"finished 2026-02-14..2026-02-28"}, passes(api.book(book.ID).ReadThroughs))
}

// A card sits in the section of its least sure row, and a section's
// Confirm all confirms the cards it shows, rows from other groups
// included, and none it doesn't.
func TestImport_CardsSitInTheSectionOfTheirLeastSureRow(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	lib.add("Northbound", []string{"Asha Kell"}, models.FileTypeM4B, models.IdentifierTypeASIN, "B0NORTH001")

	draft := api.mustUpload(storyGraph(t,
		map[string]string{"Title": "Northbound", "Authors": "Asha Kell", "ISBN/UID": "B0NORTH001", "Format": "audio", "Read Status": "read", "Dates Read": "2020/02/01-2020/02/09", "Read Count": "1"},
		map[string]string{"Title": "Northbound (Unabridged)", "Authors": "Asha Kell", "Format": "audio", "Read Status": "read", "Dates Read": "2023/06/01-2023/06/05", "Read Count": "1"},
	))
	confident, suggested := draft.Rows[0], draft.Rows[1]
	assert.Equal(t, models.HistoryImportGroupConfident, confident.Group)
	assert.Equal(t, models.HistoryImportGroupSuggested, suggested.Group)
	card := cardOf(t, draft, confident.ID)
	assert.Equal(t, models.HistoryImportGroupSuggested, card.Section)

	draft = api.bulk(UpdateHistoryImportRowsPayload{Group: strp(models.HistoryImportGroupConfident), Confirm: true})
	assert.Equal(t, 2, draft.Undecided, "the Matched section shows no card")

	draft = api.bulk(UpdateHistoryImportRowsPayload{Group: strp(models.HistoryImportGroupSuggested), Confirm: true})
	assert.Zero(t, draft.Undecided)
}

// A card's Confirm confirms each of its rows, and only those.
func TestImport_ConfirmingACardConfirmsItsRows(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	lib.add("A Court of Frost and Starlight", []string{"Sarah J. Maas"}, models.FileTypeEPUB)
	lib.add("Lantern Season", []string{"Ida Brook"}, models.FileTypeEPUB)

	draft := api.mustUpload(storyGraph(t,
		sgRead("A Court of Frost and Starlight", "2026/02/11", "2026/02/28"),
		map[string]string{"Title": "Lantern Season", "Authors": "Ida Brook", "Read Status": "read", "Read Count": "1"},
		sgRead("A Court of Frost and Starlight (Full-Cast Edition)", "2025/02/14", "2025/02/28"),
	))
	require.Len(t, draft.Cards, 2)
	card := cardOf(t, draft, draft.Rows[0].ID)
	assert.Equal(t, []int{draft.Rows[0].ID, draft.Rows[2].ID}, card.RowIDs)

	draft = api.bulk(UpdateHistoryImportRowsPayload{Card: intp(card.ID), Confirm: true})
	rows := rowsByTitle(draft)
	assert.True(t, rows["A Court of Frost and Starlight"].Confirmed)
	assert.True(t, rows["A Court of Frost and Starlight (Full-Cast Edition)"].Confirmed)
	assert.False(t, rows["Lantern Season"].Confirmed)

	// Unconfirming the card puts both back to be confirmed, and leaves the
	// other card as it was.
	api.bulk(UpdateHistoryImportRowsPayload{Card: intp(rows["Lantern Season"].ID), Confirm: true})
	rows = rowsByTitle(api.bulk(UpdateHistoryImportRowsPayload{Card: intp(card.ID), Unconfirm: true}))
	assert.False(t, rows["A Court of Frost and Starlight"].Confirmed)
	assert.False(t, rows["A Court of Frost and Starlight (Full-Cast Edition)"].Confirmed)
	assert.True(t, rows["Lantern Season"].Confirmed)
}

// Skipping a row keeps it in its card, and undoing the skip puts it back
// on the Book it went to.
func TestImport_ASkippedRowStaysInItsCard(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	book := lib.add("A Court of Frost and Starlight", []string{"Sarah J. Maas"}, models.FileTypeEPUB)

	draft := api.mustUpload(storyGraph(t,
		sgRead("A Court of Frost and Starlight", "2026/02/11", "2026/02/28"),
		sgRead("A Court of Frost and Starlight (Full-Cast Edition)", "2025/02/14", "2025/02/28"),
	))
	first, second := draft.Rows[0], draft.Rows[1]
	draft = api.mustUpdateRow(first.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetSkip)})
	card := cardOf(t, draft, first.ID)
	assert.Equal(t, []int{first.ID, second.ID}, card.RowIDs)
	skipped := rowsByTitle(draft)["A Court of Frost and Starlight"]
	require.NotNil(t, skipped.Book, "a skipped row says which Book it went to")
	assert.Equal(t, book.ID, skipped.Book.Book.ID)
	assert.Nil(t, skipped.Plan)
	assert.Equal(t, []string{"finished 2025-02-14..2025-02-28"}, outcomePasses(card.Outcome.Created), "the skipped row brings nothing")

	// Skip all, then Undo skip all, keeps them together too.
	draft = api.bulk(UpdateHistoryImportRowsPayload{Skip: true})
	assert.Len(t, draft.Cards, 1)
	draft = api.bulk(UpdateHistoryImportRowsPayload{Unskip: true})
	for _, row := range draft.Rows {
		require.NotNil(t, row.Book)
		assert.Equal(t, book.ID, row.Book.Book.ID)
	}
	assert.Len(t, draft.Cards, 1)
}

// A row's Rating is on the card with the row it came from, and the Book
// takes the first row's when it has none.
func TestImport_CardOutcomeSaysWhichRatingTheBookTakes(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	book := lib.add("A Court of Frost and Starlight", []string{"Sarah J. Maas"}, models.FileTypeEPUB)

	audio := sgRead("A Court of Frost and Starlight [Dramatized Adaptation]", "2025/02/14", "2025/02/28")
	audio["Star Rating"] = "4.5"
	ebook := sgRead("A Court of Frost and Starlight", "2026/02/11", "2026/02/28")
	ebook["Star Rating"] = "3"
	draft := api.mustUpload(storyGraph(t, audio, ebook))
	card := cardOf(t, draft, draft.Rows[0].ID)
	assert.Nil(t, card.Outcome.RatingBefore)
	require.NotNil(t, card.Outcome.RatingAfter)
	assert.Equal(t, 18, *card.Outcome.RatingAfter)
	assert.Equal(t, draft.Rows[0].ID, *card.Outcome.RatingRowID)
	assert.False(t, draft.Rows[1].Plan.RatingApplies, "the first row's Rating is in by then")

	api.confirmAll()
	api.mustApply()
	assert.InDelta(t, 4.5, *api.book(book.ID).Rating, 0.001)
}

// Rows staying unlinked as one identity share a card, as they share their
// Unlinked Read-throughs.
func TestImport_RowsStayingUnlinkedAsOneIdentityShareACard(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)

	draft := api.mustUpload(storyGraph(t,
		map[string]string{"Title": "Wintering Light", "Authors": "Petra Vance", "Read Status": "read", "Dates Read": "2024/06/03-2024/06/20", "Read Count": "1"},
		map[string]string{"Title": "Wintering Light", "Authors": "Petra Vance", "Read Status": "read", "Dates Read": "2024/06/03-2024/06/20", "Read Count": "1", "Format": "audio"},
		map[string]string{"Title": "Ember Tide", "Authors": "Tomás Reyes", "Read Status": "read", "Read Count": "1"},
	))
	require.Len(t, draft.Cards, 2)
	card := cardOf(t, draft, draft.Rows[0].ID)
	assert.Equal(t, []int{draft.Rows[0].ID, draft.Rows[1].ID}, card.RowIDs)
	assert.Equal(t, models.HistoryImportGroupUnlinked, card.Section)
	assert.Equal(t, []string{"finished 2024-06-03..2024-06-20"}, outcomePasses(card.Outcome.Created))

	// Skipped, they stay on their card, the first alone or both of them,
	// and Ember Tide stays on its own.
	together := func(draft HistoryImportResponse, why string) {
		t.Helper()
		require.Len(t, draft.Cards, 2, why)
		assert.Equal(t, []int{draft.Rows[0].ID, draft.Rows[1].ID}, cardOf(t, draft, draft.Rows[0].ID).RowIDs, why)
	}
	together(api.mustUpdateRow(draft.Rows[0].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetSkip)}), "one skipped")
	draft = api.mustUpdateRow(draft.Rows[1].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetSkip)})
	together(draft, "both skipped")
	assert.Equal(t, models.HistoryImportGroupUnlinked, cardOf(t, draft, draft.Rows[0].ID).Section)
	together(api.bulk(UpdateHistoryImportRowsPayload{Unskip: true}), "skips undone")

	api.confirmAll()
	assert.Equal(t, 2, api.mustApply().UnlinkedCreated, "one Wintering Light, one Ember Tide")
}

// The warning about a pass underway on a Book with a later finish names
// the Read-through it clashes with.
func TestImport_UnderwayAfterAFinishNamesTheFinish(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	book := lib.add("Jade Legacy", []string{"Fonda Lee"}, models.FileTypeEPUB)
	api.transition(book.ID, "finish")
	api.patchReadThrough(api.book(book.ID).ReadThroughs[0].ID, strp("2026-02-10"), strp("2026-03-03"))

	draft := api.mustUpload(storyGraph(t, map[string]string{
		"Title": "Jade Legacy", "Authors": "Fonda Lee", "Read Status": "currently-reading",
	}))
	ended := draft.Rows[0].Plan.Ended
	require.NotNil(t, ended)
	assert.Nil(t, ended.RowID, "the Read-through is Shisho's")
	assert.Equal(t, []string{"finished 2026-02-10..2026-03-03"}, planPasses([]models.HistoryImportPass{ended.Pass}))
	require.Equal(t, http.StatusNoContent, api.do(http.MethodDelete, "/imports/draft", nil).Code)

	// The finish can come from another row of the export.
	draft = api.mustUpload(storyGraph(t,
		map[string]string{"Title": "Jade Legacy (Audiobook)", "Authors": "Fonda Lee", "Read Status": "read", "Dates Read": "2026/04/01-2026/04/09", "Read Count": "1"},
		map[string]string{"Title": "Jade Legacy", "Authors": "Fonda Lee", "Read Status": "currently-reading", "Dates Read": "2026/04/02-"},
	))
	ended = draft.Rows[1].Plan.Ended
	require.NotNil(t, ended)
	require.NotNil(t, ended.RowID)
	assert.Equal(t, draft.Rows[0].ID, *ended.RowID)

	// Imported again, the pass underway matches the one it brought, so
	// nothing new is underway and there's nothing to warn about.
	api.confirmAll()
	api.mustApply()
	draft = api.mustUpload(storyGraph(t,
		map[string]string{"Title": "Jade Legacy (Audiobook)", "Authors": "Fonda Lee", "Read Status": "read", "Dates Read": "2026/04/01-2026/04/09", "Read Count": "1"},
		map[string]string{"Title": "Jade Legacy", "Authors": "Fonda Lee", "Read Status": "currently-reading", "Dates Read": "2026/04/02-"},
	))
	require.NotNil(t, draft.Rows[1].Plan)
	assert.Empty(t, draft.Rows[1].Plan.Creates)
	assert.Nil(t, draft.Rows[1].Plan.Ended)
}

// Cards are in the order of their titles, as the library sorts them, so a
// long section can be scanned for a book: the Book's title, or the
// export's where there's no Book.
func TestImport_CardsAreInTitleOrder(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	lib.add("Zebra Crossing", []string{"Ida Brook"}, models.FileTypeEPUB)
	lib.add("The Mango Tree", []string{"Ida Brook"}, models.FileTypeEPUB)

	draft := api.mustUpload(storyGraph(t,
		map[string]string{"Title": "Zebra Crossing", "Authors": "Ida Brook", "Read Status": "read", "Read Count": "1"},
		map[string]string{"Title": "Northbound", "Authors": "Asha Kell", "Read Status": "read", "Read Count": "1"},
		map[string]string{"Title": "The Mango Tree", "Authors": "Ida Brook", "Read Status": "read", "Read Count": "1"},
		map[string]string{"Title": "an apple a day", "Authors": "Asha Kell", "Read Status": "read", "Read Count": "1"},
	))
	byID := map[int]string{}
	for _, row := range draft.Rows {
		byID[row.ID] = row.Data.Title
	}
	var titles []string
	for _, card := range draft.Cards {
		titles = append(titles, byID[card.RowIDs[0]])
	}
	assert.Equal(t, []string{"an apple a day", "The Mango Tree", "Northbound", "Zebra Crossing"}, titles)
}

// Titles' numbers are read by value, as the library sorts them: volume 2
// before volume 10.
func TestImport_CardsReadTitleNumbersByValue(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	lib.add("Saga v10", []string{"Ida Brook"}, models.FileTypeCBZ)
	lib.add("Saga v2", []string{"Ida Brook"}, models.FileTypeCBZ)

	draft := api.mustUpload(storyGraph(t,
		map[string]string{"Title": "Saga v10", "Authors": "Ida Brook", "Read Status": "read", "Read Count": "1"},
		map[string]string{"Title": "Saga v2", "Authors": "Ida Brook", "Read Status": "read", "Read Count": "1"},
		map[string]string{"Title": "Saga v9 Extra", "Authors": "Asha Kell", "Read Status": "read", "Read Count": "1"},
	))
	byID := map[int]string{}
	for _, row := range draft.Rows {
		byID[row.ID] = row.Data.Title
	}
	var titles []string
	for _, card := range draft.Cards {
		titles = append(titles, byID[card.RowIDs[0]])
	}
	assert.Equal(t, []string{"Saga v2", "Saga v9 Extra", "Saga v10"}, titles)
}

// A row kept unlinked whose identity a later row links to a Book goes to
// that Book on applying, so it's on the Book's card, and its pass is there
// once. A third row of the identity on another Book finds none left.
func TestImport_AnUnlinkedRowALaterRowLinksIsOnThatBooksCard(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	x := lib.add("Wintering Light", []string{"Petra Vance"}, models.FileTypeEPUB)
	y := lib.add("Wintering Light", []string{"Petra Vance"}, models.FileTypeM4B)
	read := func(year string) map[string]string {
		return map[string]string{"Title": "Wintering Light", "Authors": "Petra Vance", "Read Status": "read", "Dates Read": year + "/06/03-" + year + "/06/20", "Read Count": "1"}
	}
	draft := api.mustUpload(storyGraph(t, read("2020"), read("2022"), read("2024")))
	rows := draft.Rows
	api.mustUpdateRow(rows[0].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked)})
	api.mustUpdateRow(rows[1].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &x.ID})
	draft = api.mustUpdateRow(rows[2].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &y.ID})

	onX := cardOf(t, draft, rows[1].ID)
	assert.Equal(t, []int{rows[0].ID, rows[1].ID}, onX.RowIDs)
	assert.ElementsMatch(t, []string{"finished 2020-06-03..2020-06-20", "finished 2022-06-03..2022-06-20"}, outcomePasses(onX.Outcome.Created))
	assert.Empty(t, onX.Outcome.Linked, "the import's own Read-through isn't one the user had unlinked")
	onY := cardOf(t, draft, rows[2].ID)
	assert.Equal(t, []string{"finished 2024-06-03..2024-06-20"}, outcomePasses(onY.Outcome.Created))
	assert.Empty(t, onY.Outcome.Linked)

	api.confirmAll()
	api.mustApply()
	assert.Empty(t, api.unlinked())
}

// The question about a pass Shisho has names that pass as it is, whichever
// days the row keeps.
func TestImport_KeepingTheImportsDaysLeavesTheExistingPassAsItIs(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	book := newLibrary(t, db).add("Jade Legacy", []string{"Fonda Lee"}, models.FileTypeEPUB)
	api.transition(book.ID, "finish")
	api.patchReadThrough(api.book(book.ID).ReadThroughs[0].ID, strp("2026-02-10"), strp("2026-03-03"))

	row := api.mustUpload(storyGraph(t, map[string]string{
		"Title": "Jade Legacy", "Authors": "Fonda Lee", "Read Status": "read", "Dates Read": "2026/02/11-2026/02/28", "Read Count": "1",
	})).Rows[0]
	row = api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), KeepDays: strp(reading.KeepDaysReadThrough)}).Rows[0]
	assert.Equal(t, []string{"finished 2026-02-10..2026-03-03"}, planPasses([]models.HistoryImportPass{row.Plan.Combines[0].Existing}))
}

// A change to a card names the rows the user saw on it, and is refused
// when the card has others now.
func TestImport_AChangeToACardThatChangedSinceIsRefused(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	lib.add("Northbound", []string{"Asha Kell"}, models.FileTypeEPUB)
	other := lib.add("Lantern Season", []string{"Ida Brook"}, models.FileTypeEPUB)
	draft := api.mustUpload(goodreads(t,
		map[string]string{"Book Id": "1", "Title": "Northbound", "Author": "Asha Kell", "Exclusive Shelf": "read", "Date Read": "2022/05/01"},
		map[string]string{"Book Id": "2", "Title": "Lantern Season", "Author": "Ida Brook", "Exclusive Shelf": "read", "Date Read": "2023/05/01"},
	))
	first := draft.Rows[0].ID
	seen := cardOf(t, draft, first).RowIDs
	// Another tab moves the first row onto the other Book's card.
	api.mustUpdateRow(first, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &other.ID, Confirmed: ptr(false)})

	rec := api.do(http.MethodPost, "/imports/draft/rows/bulk", UpdateHistoryImportRowsPayload{ID: draft.ID, Card: &first, RowIDs: seen, Confirm: true, Today: today})
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	for _, row := range api.draft().Rows {
		assert.False(t, row.Confirmed, row.Data.Title)
	}
}

// A change to a card names the Book the user saw it go to, and is refused
// when it goes to another now, though its rows are the same.
func TestImport_AChangeToACardThatMovedSinceIsRefused(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	x := lib.add("Northbound", []string{"Asha Kell"}, models.FileTypeEPUB)
	y := lib.add("Lantern Season", []string{"Ida Brook"}, models.FileTypeEPUB)
	draft := api.mustUpload(goodreads(t, map[string]string{"Book Id": "1", "Title": "Northbound", "Author": "Asha Kell", "Exclusive Shelf": "read", "Date Read": "2022/05/01"}))
	row := draft.Rows[0].ID
	// Another tab moves it to the other Book.
	api.mustUpdateRow(row, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &y.ID, Confirmed: ptr(false)})

	rec := api.do(http.MethodPost, "/imports/draft/rows/bulk", UpdateHistoryImportRowsPayload{ID: draft.ID, Card: &row, RowIDs: []int{row}, CardBookID: &x.ID, Confirm: true, Today: today})
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.False(t, api.draft().Rows[0].Confirmed)
}

// "Keep all unlinked" keeps the rows staying unlinked, not one the user
// pointed at a Book.
func TestImport_KeepingAllUnlinkedLeavesARowPointedAtABook(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	book := newLibrary(t, db).add("Somewhere Else", []string{"Corin Ash"}, models.FileTypeEPUB)
	draft := api.mustUpload(goodreads(t,
		map[string]string{"Book Id": "1", "Title": "Faraway Shore", "Author": "Ida Brook", "Exclusive Shelf": "read", "Date Read": "2022/05/01"},
		map[string]string{"Book Id": "2", "Title": "Distant Harbor", "Author": "Wen Liu", "Exclusive Shelf": "read", "Date Read": "2023/05/01"},
	))
	rows := rowsByTitle(draft)
	require.Equal(t, models.HistoryImportGroupUnlinked, rows["Faraway Shore"].Group)
	api.mustUpdateRow(rows["Faraway Shore"].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &book.ID, Confirmed: ptr(false)})

	rows = rowsByTitle(api.bulk(UpdateHistoryImportRowsPayload{Group: strp(models.HistoryImportGroupUnlinked), Confirm: true}))
	assert.False(t, rows["Faraway Shore"].Confirmed)
	assert.True(t, rows["Distant Harbor"].Confirmed)
}

// Cards are in the order of their Books' sort titles.
func TestImport_CardsFollowABooksOwnSortTitle(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	zebra := lib.add("Zebra", []string{"Ann Vale"}, models.FileTypeEPUB)
	lib.add("Mango", []string{"Ann Vale"}, models.FileTypeEPUB)
	_, err := db.NewUpdate().Model(zebra).Set("sort_title = ?", "Alpha").WherePK().Exec(context.Background())
	require.NoError(t, err)

	draft := api.mustUpload(goodreads(t,
		map[string]string{"Book Id": "1", "Title": "Mango", "Author": "Ann Vale", "Exclusive Shelf": "read", "Date Read": "2022/05/01"},
		map[string]string{"Book Id": "2", "Title": "Zebra", "Author": "Ann Vale", "Exclusive Shelf": "read", "Date Read": "2023/05/01"},
	))
	rows := rowsByTitle(draft)
	assert.Equal(t, []int{rows["Zebra"].ID}, draft.Cards[0].RowIDs)
}

// A paused pass the import adds says it's paused.
func TestImport_APausedPassItAddsSaysSo(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	newLibrary(t, db).add("Quiet Engines", []string{"Liu Wen"}, models.FileTypeEPUB)
	draft := api.mustUpload(storyGraph(t, map[string]string{"Title": "Quiet Engines", "Authors": "Liu Wen", "Read Status": "paused", "Dates Read": "2026/11/20-"}))
	created := draft.Cards[0].Outcome.Created
	require.Len(t, created, 1)
	assert.True(t, created[0].Pass.Paused)
}

// A choice that a pass is the same as another row's is about that row's
// pass, so skipping that row puts the choice back to its default, and the
// row it was made on is to be confirmed again.
func TestImport_SkippingARowResetsAChoiceAnotherMadeAboutIt(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	book := newLibrary(t, db).add("Wintering Light", []string{"Petra Vance"}, models.FileTypeEPUB)
	read := func(year string) map[string]string {
		return map[string]string{"Title": "Wintering Light", "Authors": "Petra Vance", "Read Status": "read", "Dates Read": year + "/06/03-" + year + "/06/20", "Read Count": "1"}
	}
	draft := api.mustUpload(storyGraph(t, read("2020"), read("2021"), read("2022")))
	rows := draft.Rows
	require.Len(t, rows[2].Plan.Duplicates, 1)
	require.Equal(t, rows[0].ID, *rows[2].Plan.Duplicates[0].ExistingRowID)
	api.mustUpdateRow(rows[2].ID, UpdateHistoryImportRowPayload{Pass: intp(0), Duplicate: strp(models.HistoryImportDuplicateSameImportedDays)})
	api.confirmAll()

	draft = api.mustUpdateRow(rows[0].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetSkip)})
	last := draft.Rows[2]
	assert.Equal(t, models.HistoryImportDuplicateSeparate, last.PassChoices[0].Duplicate)
	assert.False(t, last.Confirmed)
	api.confirmAll()
	api.mustApply()
	assert.Len(t, api.book(book.ID).ReadThroughs, 2, "the 2021 and 2022 finishes stay apart")
}

// A row the user set to stay unlinked keeps its card when skipped, beside
// the other rows of its identity.
func TestImport_SkippingARowSetToStayUnlinkedKeepsItsCard(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	newLibrary(t, db).add("Northbound", []string{"Asha Kell"}, models.FileTypeEPUB)
	read := func(year string) map[string]string {
		return map[string]string{"Title": "Northbound", "Authors": "Asha Kell", "Read Status": "read", "Dates Read": year + "/06/03-" + year + "/06/20", "Read Count": "1"}
	}
	rows := api.mustUpload(storyGraph(t, read("2020"), read("2022"))).Rows
	for _, row := range rows {
		api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked)})
	}
	draft := api.mustUpdateRow(rows[0].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetSkip)})
	assert.Equal(t, []int{rows[0].ID, rows[1].ID}, cardOf(t, draft, rows[0].ID).RowIDs)
}

// A card going to a Book says the Book's Rating, even with every row
// skipped, when nothing comes in.
func TestImport_ACardSaysItsBooksRating(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	book := newLibrary(t, db).add("Northbound", []string{"Asha Kell"}, models.FileTypeEPUB)
	rec := api.do(http.MethodPut, fmt.Sprintf("/books/%d/rating", book.ID), reading.SetRatingPayload{Rating: ptr(3.5)})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	row := api.mustUpload(goodreads(t, map[string]string{"Book Id": "1", "Title": "Northbound", "Author": "Asha Kell", "Exclusive Shelf": "read", "Date Read": "2022/05/01"})).Rows[0]

	draft := api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetSkip)})
	require.Nil(t, draft.Cards[0].Outcome)
	require.NotNil(t, draft.Cards[0].Rating)
	assert.Equal(t, 14, *draft.Cards[0].Rating)
}

// Linking an Unlinked Read-through onto the Book's same pass brings what it
// remembers, so a range it already took in isn't a question again.
func TestImport_LinkingBringsTheRangesAnUnlinkedReadThroughRemembers(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	read := func(begin, end string) string {
		return storyGraph(t, map[string]string{"Title": "Jade Legacy", "Authors": "Fonda Lee", "Read Status": "read", "Dates Read": begin + "-" + end, "Read Count": "1"})
	}
	// Unlinked, it keeps its own days over a later import's.
	api.importAll(read("2026/02/10", "2026/03/03"))
	api.importAll(read("2026/02/11", "2026/02/28"))
	require.Len(t, api.unlinked(), 1)
	book := newLibrary(t, db).add("Jade Legacy", []string{"Fonda Lee"}, models.FileTypeEPUB)
	api.transition(book.ID, "finish")
	api.patchReadThrough(api.book(book.ID).ReadThroughs[0].ID, strp("2026-02-10"), strp("2026-03-03"))

	row := api.mustUpload(read("2026/02/11", "2026/02/28")).Rows[0]
	require.Equal(t, book.ID, row.Book.Book.ID)
	require.Len(t, row.Plan.Combines, 1)
	c := row.Plan.Combines[0]
	assert.Equal(t, c.ShishoDays, c.ImportedDays, "the range is one the pass took in, so there's nothing to choose")
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"finished 2026-02-10..2026-03-03"}, passes(api.book(book.ID).ReadThroughs))
}

// A choice about another row's pass is set aside when its pass pairs with
// another row's since, however that came about: here a row moved to
// unlinked, which a row on the Book links. The row is to be confirmed
// again.
func TestImport_AChoiceWhosePassPairsWithAnotherSinceIsSetAside(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	x := lib.add("Wintering Light", []string{"Petra Vance"}, models.FileTypeEPUB)
	y := lib.add("Wintering Light", []string{"Petra Vance"}, models.FileTypeM4B)
	read := func(year string) map[string]string {
		return map[string]string{"Title": "Wintering Light", "Authors": "Petra Vance", "Read Status": "read", "Dates Read": year + "/06/03-" + year + "/06/20", "Read Count": "1"}
	}
	rows := api.mustUpload(storyGraph(t, read("2020"), read("2021"), read("2022"))).Rows
	api.mustUpdateRow(rows[0].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &y.ID})
	api.mustUpdateRow(rows[1].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &x.ID})
	draft := api.mustUpdateRow(rows[2].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &x.ID})
	require.Len(t, draft.Rows[2].Plan.Duplicates, 1)
	require.Equal(t, rows[1].ID, *draft.Rows[2].Plan.Duplicates[0].ExistingRowID)
	api.mustUpdateRow(rows[2].ID, UpdateHistoryImportRowPayload{Pass: intp(0), Duplicate: strp(models.HistoryImportDuplicateSameImportedDays)})
	api.confirmAll()

	draft = api.mustUpdateRow(rows[0].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked)})
	last := draft.Rows[2]
	require.Equal(t, rows[0].ID, *last.Plan.Duplicates[0].ExistingRowID)
	assert.Equal(t, models.HistoryImportDuplicateSeparate, last.PassChoices[0].Duplicate)
	assert.False(t, last.Confirmed)
	assert.Equal(t, 1, draft.Undecided)
	assert.Equal(t, http.StatusUnprocessableEntity, api.applyID(draft.ID).Code, "a row to confirm again holds up applying")

	api.confirmAll()
	api.mustApply()
	assert.Len(t, api.book(x.ID).ReadThroughs, 3)
}

// A range an Unlinked Read-through took in comes with it when it's linked
// onto the Book's pass, so importing that range again changes nothing.
func TestImport_ARangeALinkedReadThroughTookInIsntADuplicate(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	read := func(begin, end string) map[string]string {
		return map[string]string{"Title": "Jade Legacy", "Authors": "Fonda Lee", "Read Status": "read", "Dates Read": begin + "-" + end, "Read Count": "1"}
	}
	api.importAll(storyGraph(t, read("2026/01/01", "2026/01/10"), read("2026/01/05", "2026/01/20")))
	require.Len(t, api.unlinked(), 1)
	book := newLibrary(t, db).add("Jade Legacy", []string{"Fonda Lee"}, models.FileTypeEPUB)
	api.transition(book.ID, "finish")
	api.patchReadThrough(api.book(book.ID).ReadThroughs[0].ID, strp("2026-01-01"), strp("2026-01-03"))

	plan := api.mustUpload(storyGraph(t, read("2026/01/05", "2026/01/20"))).Rows[0].Plan
	assert.Empty(t, plan.Creates)
	assert.Empty(t, plan.Duplicates)
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"finished 2026-01-01..2026-01-03"}, passes(api.book(book.ID).ReadThroughs))
}

// A pass a row keeps unlinked, which a later row of its identity links to a
// Book where it combines with a pass the user has, is on that Book's card
// as the pass it combines with.
func TestImport_AnUnlinkedPassThatCombinesOnLinkingIsOnTheCard(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	book := newLibrary(t, db).add("Harrow Bay", []string{"Mira Sol"}, models.FileTypeEPUB)
	api.importAll(goodreads(t, map[string]string{"Book Id": "1", "Title": "Harrow Bay", "Author": "Mira Sol", "Exclusive Shelf": "read", "Date Read": "2026/01/10"}))
	require.Equal(t, []string{"finished ?..2026-01-10"}, passes(api.book(book.ID).ReadThroughs))
	read := func(dates string) map[string]string {
		return map[string]string{"Title": "Harrow Bay", "Authors": "Mira Sol", "Read Status": "read", "Dates Read": dates, "Read Count": "1"}
	}
	rows := api.mustUpload(storyGraph(t, read("2026/01/01-2026/01/10"), read("2024/03/01-2024/03/05"))).Rows
	draft := api.mustUpdateRow(rows[0].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked)})

	var outcome *HistoryImportOutcome
	for _, card := range draft.Cards {
		if card.BookID != nil && *card.BookID == book.ID {
			require.Contains(t, card.RowIDs, rows[0].ID)
			outcome = card.Outcome
		}
	}
	require.NotNil(t, outcome)
	require.Len(t, outcome.Combined, 1)
	assert.Equal(t, models.HistoryImportCombineFilled, outcome.Combined[0].Kind)
	assert.Equal(t, []int{rows[0].ID}, outcome.Combined[0].RowIDs)
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"finished 2024-03-01..2024-03-05", "finished 2026-01-01..2026-01-10"}, passes(api.book(book.ID).ReadThroughs))
}

// A pass the user paused, which an import's pass combines with, says it's
// paused still.
func TestImport_APausedPassItCombinesWithSaysSo(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	book := newLibrary(t, db).add("Quiet Engines", []string{"Liu Wen"}, models.FileTypeEPUB)
	api.transition(book.ID, "start")
	api.transition(book.ID, "pause")
	draft := api.mustUpload(storyGraph(t, map[string]string{"Title": "Quiet Engines", "Authors": "Liu Wen", "Read Status": "currently-reading", "Dates Read": "2026/12/05-"}))
	combined := draft.Cards[0].Outcome.Combined
	require.Len(t, combined, 1)
	assert.True(t, combined[0].After.Paused)
}

// An unlinked row after the row that links its identity to a Book starts
// the identity again: the Read-throughs it had are on the Book by then, so
// it joins none of them.
func TestImport_AnUnlinkedRowAfterItsIdentityLinksJoinsNothing(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	read := func(year string) map[string]string {
		return map[string]string{"Title": "Copper Vale", "Authors": "Tess Orrin", "Read Status": "read", "Dates Read": year + "/04/01-" + year + "/04/09", "Read Count": "1"}
	}
	api.importAll(storyGraph(t, read("2019")))
	require.Len(t, api.unlinked(), 1)
	book := newLibrary(t, db).add("Copper Vale", []string{"Tess Orrin"}, models.FileTypeEPUB)

	rows := api.mustUpload(storyGraph(t, read("2020"), read("2021"), read("2022"))).Rows
	api.mustUpdateRow(rows[0].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked)})
	draft := api.mustUpdateRow(rows[2].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked)})

	var outcome *HistoryImportOutcome
	for _, card := range draft.Cards {
		if slices.Contains(card.RowIDs, rows[2].ID) {
			require.Nil(t, card.BookID)
			outcome = card.Outcome
		}
	}
	require.NotNil(t, outcome)
	assert.Equal(t, 0, outcome.Joins)
	require.Len(t, outcome.Created, 1)
	api.confirmAll()
	api.mustApply()
	assert.Len(t, api.book(book.ID).ReadThroughs, 3)
	assert.Len(t, api.unlinked(), 1)
}
