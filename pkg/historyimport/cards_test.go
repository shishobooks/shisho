package historyimport

import (
	"net/http"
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
