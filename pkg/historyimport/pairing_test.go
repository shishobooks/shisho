package historyimport

import (
	"fmt"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An export that lists a finish with no days pairs it with a finish another
// export knows the days of, whichever was imported first (the note on ADR
// 0034). Goodreads and StoryGraph both list finishes with no days, and all
// three services list them with days.

// lighthouse is the book each export here is of, in Audible's terms.
var lighthouse = audiobook{asin: "B0TESTLIGH", product: "The Lighthouse Keeper (Unabridged)", minutes: 600}

// exports are one finish of The Lighthouse Keeper, as each service lists it
// without days or with them.
func undatedExports(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		"Goodreads": goodreads(t, map[string]string{"Book Id": "1", "Title": "The Lighthouse Keeper", "Author": "Nell Ash", "Exclusive Shelf": "read", "Read Count": "1"}),
		"StoryGraph": storyGraph(t, map[string]string{
			"Title": "The Lighthouse Keeper", "Authors": "Nell Ash", "Read Status": "read", "Read Count": "1",
		}),
	}
}

func datedExports(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		"Goodreads": goodreads(t, map[string]string{"Book Id": "1", "Title": "The Lighthouse Keeper", "Author": "Nell Ash", "Exclusive Shelf": "read", "Date Read": "2024/05/09", "Read Count": "1"}),
		"StoryGraph": storyGraph(t, map[string]string{
			"Title": "The Lighthouse Keeper", "Authors": "Nell Ash", "Read Status": "read", "Dates Read": "2024/05/01-2024/05/09", "Read Count": "1",
		}),
		"Audible": audibleZip(t,
			audibleCSV(t, lighthouse.listen("2024-05-01", 0, 300), lighthouse.listen("2024-05-09", 300, 600)),
			audibleLibraryCSV(t, lighthouse.shelf("The Lighthouse Keeper", "Nell Ash", true)),
		),
	}
}

// datedDays are the days each dated export gives the Read-through.
var datedDays = map[string]string{
	"Goodreads":  "finished ?..2024-05-09",
	"StoryGraph": "finished 2024-05-01..2024-05-09",
	"Audible":    "finished 2024-05-01..2024-05-09",
}

func TestImport_AnUndatedFinishPairsWithADatedOneWhicheverComesFirst(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	lib := newLibrary(t, db)
	book := lib.add("The Lighthouse Keeper", []string{"Nell Ash"}, models.FileTypeM4B)
	users := 0
	for undatedName, undated := range undatedExports(t) {
		for datedName, dated := range datedExports(t) {
			for _, undatedFirst := range []bool{true, false} {
				name := fmt.Sprintf("%s undated, %s dated, undated first %v", undatedName, datedName, undatedFirst)
				users++
				api := newImportAPI(t, db, newUser(t, db, fmt.Sprintf("reader%d", users)))
				first, second := undated, dated
				if !undatedFirst {
					first, second = dated, undated
				}
				api.importAll(first)
				draft := api.mustUpload(second)
				row := draft.Rows[0]
				require.NotNil(t, row.Plan, name)
				assert.Empty(t, row.Plan.Creates, name)
				require.Len(t, row.Plan.Duplicates, 1, "%s: the review shows the pairing", name)
				assert.True(t, row.Plan.Duplicates[0].Undated, name)
				api.confirmAll()
				api.mustApply()
				assert.Equal(t, []string{datedDays[datedName]}, passes(api.book(book.ID).ReadThroughs), name)

				// Each again adds nothing.
				api.importAll(first)
				api.importAll(second)
				assert.Equal(t, []string{datedDays[datedName]}, passes(api.book(book.ID).ReadThroughs), "%s, imported again", name)
			}
		}
	}
}

// A book one export says was finished twice, with days for one of them,
// keeps both finishes, in either order.
func TestImport_ATwiceFinishedBookStaysTwoWithAnUndatedFinish(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	lib := newLibrary(t, db)
	book := lib.add("The Lighthouse Keeper", []string{"Nell Ash"}, models.FileTypeM4B)
	twice := storyGraph(t, map[string]string{
		"Title": "The Lighthouse Keeper", "Authors": "Nell Ash", "Read Status": "read",
		"Dates Read": "2024/05/01-2024/05/09", "Read Count": "2",
	})
	audible := datedExports(t)["Audible"]
	want := []string{"finished 2024-05-01..2024-05-09", "finished ?..?"}

	api := newImportAPI(t, db, newUser(t, db, "storygraph-first"))
	api.importAll(twice)
	api.importAll(audible)
	assert.Equal(t, want, passes(api.book(book.ID).ReadThroughs))

	api = newImportAPI(t, db, newUser(t, db, "audible-first"))
	api.importAll(audible)
	api.importAll(twice)
	assert.Equal(t, want, passes(api.book(book.ID).ReadThroughs))
}

// The user can keep an undated finish apart from the dated one it paired
// with, and importing again keeps them apart.
func TestImport_KeepingAnUndatedFinishSeparateHolds(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	book := newLibrary(t, db).add("The Lighthouse Keeper", []string{"Nell Ash"}, models.FileTypeM4B)
	undated, dated := undatedExports(t)["StoryGraph"], datedExports(t)["Audible"]
	api.importAll(undated)

	row := api.mustUpload(dated).Rows[0]
	require.Len(t, row.Plan.Duplicates, 1)
	row = api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Duplicate: strp(models.HistoryImportDuplicateSeparate)}).Rows[0]
	assert.Equal(t, []string{"finished 2024-05-01..2024-05-09"}, planPasses(row.Plan.Creates))
	card := cardOf(t, api.draft(), row.ID)
	assert.Equal(t, []string{"finished 2024-05-01..2024-05-09"}, outcomePasses(card.Outcome.Created), "the card says so right away")
	api.confirmAll()
	api.mustApply()
	want := []string{"finished 2024-05-01..2024-05-09", "finished ?..?"}
	assert.Equal(t, want, passes(api.book(book.ID).ReadThroughs))

	for _, again := range []string{dated, undated, dated} {
		draft := api.mustUpload(again)
		assert.Empty(t, draft.Rows[0].Plan.Creates)
		assert.Empty(t, draft.Rows[0].Plan.Duplicates, "nothing to ask again")
		api.confirmAll()
		api.mustApply()
		assert.Equal(t, want, passes(api.book(book.ID).ReadThroughs))
	}
}

// Two rows of one export on the same Book pair the same way, and the user
// can keep them apart there too.
func TestImport_RowsOfOneExportPairAnUndatedFinishWithADatedOne(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	book := newLibrary(t, db).add("The Lighthouse Keeper", []string{"Nell Ash"}, models.FileTypeM4B)
	content := storyGraph(t,
		map[string]string{"Title": "The Lighthouse Keeper", "Authors": "Nell Ash", "Read Status": "read", "Read Count": "1"},
		map[string]string{"Title": "The Lighthouse Keeper [Anniversary Edition]", "Authors": "Nell Ash", "Read Status": "read", "Dates Read": "2024/05/01-2024/05/09", "Read Count": "1"},
	)

	draft := api.mustUpload(content)
	second := draft.Rows[1]
	require.Len(t, second.Plan.Duplicates, 1)
	assert.True(t, second.Plan.Duplicates[0].Undated)
	assert.Equal(t, draft.Rows[0].ID, *second.Plan.Duplicates[0].ExistingRowID)
	card := cardOf(t, draft, second.ID)
	require.Len(t, card.Outcome.Created, 1, "one Read-through, with the second row's days")
	assert.Equal(t, []string{"finished 2024-05-01..2024-05-09"}, outcomePasses(card.Outcome.Created))

	draft = api.mustUpdateRow(second.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Duplicate: strp(models.HistoryImportDuplicateSeparate)})
	assert.Len(t, cardOf(t, draft, second.ID).Outcome.Created, 2)
	draft = api.mustUpdateRow(second.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Duplicate: strp(models.HistoryImportDuplicateSameBookDays)})
	assert.Len(t, cardOf(t, draft, second.ID).Outcome.Created, 1)
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"finished 2024-05-01..2024-05-09"}, passes(api.book(book.ID).ReadThroughs))
}

// Books not in Shisho pair the same way among the Unlinked Read-throughs.
func TestImport_UnlinkedReadThroughsPairAnUndatedFinishWithADatedOne(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	for _, undatedFirst := range []bool{true, false} {
		api := newImportAPI(t, db, newUser(t, db, fmt.Sprintf("reader-%v", undatedFirst)))
		first, second := undatedExports(t)["Goodreads"], datedExports(t)["StoryGraph"]
		if !undatedFirst {
			first, second = second, first
		}
		api.importAll(first)
		row := api.mustUpload(second).Rows[0]
		require.Len(t, row.Plan.Duplicates, 1)
		assert.True(t, row.Plan.Duplicates[0].Undated)
		api.confirmAll()
		api.mustApply()
		assert.Equal(t, []string{"finished 2024-05-01..2024-05-09"}, passes(api.unlinkedReadThroughs()), "undated first %v", undatedFirst)
	}
}

// A Read-through that took in an undated finish still pairs with a dated
// one an export lists beside an undated one, so the order of the imports
// doesn't change the result.
func TestImport_AReadThroughThatTookInAnUndatedFinishPairsFirstWithDays(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	lib := newLibrary(t, db)
	book := lib.add("The Lighthouse Keeper", []string{"Nell Ash"}, models.FileTypeM4B)
	undated := undatedExports(t)["StoryGraph"]
	audible := datedExports(t)["Audible"]
	// Goodreads: read twice, the latest on May 9.
	twice := goodreads(t, map[string]string{"Book Id": "1", "Title": "The Lighthouse Keeper", "Author": "Nell Ash", "Exclusive Shelf": "read", "Date Read": "2024/05/09", "Read Count": "2"})

	var results [][]string
	for i, order := range [][]string{{undated, audible, twice}, {twice, undated, audible}, {audible, twice, undated}} {
		api := newImportAPI(t, db, newUser(t, db, fmt.Sprintf("reader%d", i)))
		for _, content := range order {
			api.importAll(content)
		}
		results = append(results, passes(api.book(book.ID).ReadThroughs))
	}
	want := []string{"finished 2024-05-01..2024-05-09", "finished ?..?"}
	for i, got := range results {
		assert.Equal(t, want, got, "order %d", i)
	}
}

// A book read twice, with days for a different time in each export, is two
// Read-throughs whatever order the exports come in: each export's finish
// with no days is the one the other has days for.
func TestImport_EachExportsUndatedFinishIsTheOneTheOtherHasDaysFor(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	lib := newLibrary(t, db)
	book := lib.add("The Lighthouse Keeper", []string{"Nell Ash"}, models.FileTypeM4B)
	exports := map[string]string{
		"StoryGraph": storyGraph(t, map[string]string{
			"Title": "The Lighthouse Keeper", "Authors": "Nell Ash", "Read Status": "read", "Dates Read": "2024/01/01-2024/01/09", "Read Count": "2",
		}),
		"Goodreads": goodreads(t, map[string]string{
			"Book Id": "1", "Title": "The Lighthouse Keeper", "Author": "Nell Ash", "Exclusive Shelf": "read", "Date Read": "2024/02/09", "Read Count": "2",
		}),
		"Audible": audibleZip(t,
			audibleCSV(t, lighthouse.listen("2024-01-01", 0, 300), lighthouse.listen("2024-01-09", 300, 600)),
			audibleLibraryCSV(t, lighthouse.shelf("The Lighthouse Keeper", "Nell Ash", true)),
		),
	}
	want := []string{"finished 2024-01-01..2024-01-09", "finished ?..2024-02-09"}
	orders := [][]string{
		{"StoryGraph", "Goodreads"}, {"Goodreads", "StoryGraph"},
		{"StoryGraph", "Goodreads", "Audible"}, {"StoryGraph", "Audible", "Goodreads"},
		{"Goodreads", "StoryGraph", "Audible"}, {"Goodreads", "Audible", "StoryGraph"},
		{"Audible", "StoryGraph", "Goodreads"}, {"Audible", "Goodreads", "StoryGraph"},
	}
	for n, order := range orders {
		api := newImportAPI(t, db, newUser(t, db, fmt.Sprintf("reader%d", n)))
		for _, name := range order {
			api.importAll(exports[name])
		}
		assert.Equal(t, want, passes(api.book(book.ID).ReadThroughs), "%v", order)
	}
}

// A finish with no days the user keeps apart from the dated one it paired
// with can still pair with one with no days, and the review still asks
// about both pairings.
func TestImport_AnUndatedFinishKeptApartFromADatedOnePairsWithOneWithout(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	book := newLibrary(t, db).add("The Lighthouse Keeper", []string{"Nell Ash"}, models.FileTypeM4B)
	api.importAll(storyGraph(t, map[string]string{
		"Title": "The Lighthouse Keeper", "Authors": "Nell Ash", "Read Status": "read", "Dates Read": "2024/01/01-2024/01/09", "Read Count": "2",
	}))

	row := api.mustUpload(goodreads(t, map[string]string{
		"Book Id": "1", "Title": "The Lighthouse Keeper", "Author": "Nell Ash", "Exclusive Shelf": "read", "Date Read": "2024/02/09", "Read Count": "2",
	})).Rows[0]
	require.Len(t, row.Plan.Duplicates, 2, "each pairs with the other export's time")
	for pass := range 2 {
		row = api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(pass), Duplicate: strp(models.HistoryImportDuplicateSeparate)}).Rows[0]
	}
	assert.Len(t, row.Plan.Duplicates, 2, "both are still asked")
	assert.Equal(t, []string{"finished ?..2024-02-09"}, planPasses(row.Plan.Creates), "the one with no days pairs with StoryGraph's")
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"finished 2024-01-01..2024-01-09", "finished ?..2024-02-09", "finished ?..?"}, passes(api.book(book.ID).ReadThroughs))
}

// A row whose undated finish the user keeps apart from both the dated one
// and the undated one keeps both answers.
func TestImport_BothAnswersAboutAnUndatedFinishHold(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	newLibrary(t, db).add("The Lighthouse Keeper", []string{"Nell Ash"}, models.FileTypeM4B)
	api.importAll(storyGraph(t, map[string]string{
		"Title": "The Lighthouse Keeper", "Authors": "Nell Ash", "Read Status": "read", "Dates Read": "2024/01/01-2024/01/09", "Read Count": "2",
	}))

	row := api.mustUpload(goodreads(t, map[string]string{
		"Book Id": "1", "Title": "The Lighthouse Keeper", "Author": "Nell Ash", "Exclusive Shelf": "read", "Date Read": "2024/02/09", "Read Count": "2",
	})).Rows[0]
	for pass := range 2 {
		api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(pass), Duplicate: strp(models.HistoryImportDuplicateSeparate)})
	}
	choices := api.draft().Rows[0].PassChoices
	require.Len(t, choices, 2)
	for pass, c := range choices {
		assert.Equal(t, models.HistoryImportDuplicateSeparate, c.Duplicate, "pass %d", pass)
	}
}

// A Read-through an earlier row of the import gave the days of a book's
// second copy, then took into a Book, isn't offered to a later row as one
// it may be: the preview and applying agree.
func TestImport_AReadThroughAnEarlierRowTookIsntOfferedAgain(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	book := newLibrary(t, db).add("Another Title", []string{"Someone Else"}, models.FileTypeEPUB)
	row := func(dates string) map[string]string {
		return map[string]string{"Title": "The Drowned Lamp", "Authors": "Ilse Varn", "Read Status": "read", "Dates Read": dates, "Read Count": "1"}
	}
	draft := api.mustUpload(storyGraph(t, row("2024/01/01-2024/01/09"), row("2024/01/01-2024/01/09"), row("2024/03/01-2024/03/09")))
	require.Len(t, draft.Rows, 3)
	for _, r := range draft.Rows[1:] {
		draft = api.mustUpdateRow(r.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &book.ID})
	}
	last := draft.Rows[2]
	for _, r := range draft.Rows {
		if r.ID == last.ID {
			last = r
		}
	}
	if len(last.Plan.Duplicates) > 0 {
		api.mustUpdateRow(last.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Duplicate: strp(models.HistoryImportDuplicateSameBookDays)})
	}
	api.confirmAll()
	api.mustApply()
}
