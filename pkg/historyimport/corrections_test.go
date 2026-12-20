package historyimport

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Each thing Shisho works out about a listening history can be corrected
// on the review: a finish, listening after a finish, a title left out for
// being brief, and whether titles on one Book are parts of one book.

// tidewater are the three numbered parts of one book, an hour each.
var tidewater = []audiobook{
	{asin: "B0TESTTID1", product: "Tidewater (1 of 3) (Unabridged)", minutes: 60},
	{asin: "B0TESTTID2", product: "Tidewater (2 of 3) (Unabridged)", minutes: 60},
	{asin: "B0TESTTID3", product: "Tidewater (3 of 3) (Unabridged)", minutes: 60},
}

// toBook points every row of the draft at book and confirms the ones that
// need no other answer. Each title joining the Book has the ones there
// confirmed again, so they're confirmed once all are there.
func (a *importAPI) toBook(book *models.Book) HistoryImportResponse {
	a.t.Helper()
	for _, row := range a.draft().Rows {
		a.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &book.ID})
	}
	return a.confirmAll()
}

// cardWith is the draft's card holding row id.
func cardWith(t *testing.T, draft HistoryImportResponse, id int) HistoryImportCard {
	t.Helper()
	for _, c := range draft.Cards {
		for _, rowID := range c.RowIDs {
			if rowID == id {
				return c
			}
		}
	}
	require.Failf(t, "no card", "row %d is on no card", id)
	return HistoryImportCard{}
}

// combineParts switches whether the parts on the card of row id combine.
func (a *importAPI) combineParts(id int, combine bool) HistoryImportResponse {
	a.t.Helper()
	draft := a.draft()
	c := cardWith(a.t, draft, id)
	return a.bulk(UpdateHistoryImportRowsPayload{ID: draft.ID, Card: &c.ID, RowIDs: c.RowIDs, CardBookID: c.BookID, CombineParts: &combine})
}

func TestAudible_AFinishCanBeChangedToDidNotFinishOrStillListening(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	content := audibleCSV(t, orchard.listen("2026-03-01", 0, 300), orchard.listen("2026-03-02", 300, 600))

	for _, outcome := range []string{models.ReadThroughOutcomeAbandoned, models.ReadThroughOutcomeUnderway} {
		api := newImportAPI(t, db, newUser(t, db, outcome))
		row := api.mustUpload(content).Rows[0]
		row = rowsByTitle(api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(outcome)}))[row.Data.Title]
		assert.Equal(t, outcome, row.Listening.Passes[0].Outcome, "the summary follows the choice")
		assert.Equal(t, models.HistoryImportFinishEnd, row.Listening.Passes[0].Finish, "how Shisho worked it out still shows")
		api.confirmAll()
		api.mustApply()
		want := map[string]string{
			models.ReadThroughOutcomeAbandoned: "abandoned 2026-03-01..2026-03-02",
			models.ReadThroughOutcomeUnderway:  "underway 2026-03-01..?",
		}[outcome]
		assert.Equal(t, []string{want}, passes(api.book(book.ID).ReadThroughs), outcome)

		row = api.mustUpload(content).Rows[0]
		assert.Equal(t, outcome, row.Listening.Passes[0].Outcome, "importing again keeps the choice")
		assert.True(t, row.Listening.Passes[0].FromShisho)
		api.confirmAll()
		applied := api.mustApply()
		assert.Zero(t, applied.ReadThroughsCreated+applied.ReadThroughsUpdated+applied.SessionsCreated, "and adds nothing")
		assert.Equal(t, []string{want}, passes(api.book(book.ID).ReadThroughs), outcome)
	}
}

func TestAudible_OnlyTheLastPassCanBeStillListening(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	row := api.mustUpload(audibleCSV(t, orchard.listen("2026-03-01", 0, 600), orchard.listen("2026-05-01", 0, 600))).Rows[0]

	rec := api.updateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeUnderway)})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeAbandoned)})
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(1), Outcome: strp(models.ReadThroughOutcomeUnderway)})
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"abandoned 2026-03-01..2026-03-01", "underway 2026-05-01..?"}, passes(api.unlinkedReadThroughs()))
}

func TestAudible_ListeningAfterAFinishCanBeAReadThroughOfItsOwn(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	content := audibleCSV(t, orchard.listen("2026-03-01", 0, 600), orchard.listen("2026-04-01", 400, 460), orchard.listen("2026-04-02", 460, 520))

	row := api.mustUpload(content).Rows[0]
	require.Len(t, row.Listening.Passes, 1)
	assert.Equal(t, 2, row.Listening.Extra.Sessions)
	row = rowsByTitle(api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{ExtraPass: new(true)}))[row.Data.Title]
	require.Len(t, row.Listening.Passes, 2, "the listening is a pass of its own")
	extra := row.Listening.Passes[1]
	assert.True(t, extra.Extra)
	assert.True(t, extra.Asks, "it stopped partway")
	assert.Equal(t, 2, extra.Sessions)
	assert.Zero(t, row.Listening.Extra.Sessions)
	assert.False(t, row.Ready)
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(1), Outcome: strp(models.ReadThroughOutcomeAbandoned)})
	api.mustApply()
	assert.Equal(t, []string{"abandoned 2026-04-01..2026-04-02", "finished 2026-03-01..2026-03-01"}, passes(api.book(book.ID).ReadThroughs))
	for _, s := range api.sessions() {
		assert.NotNil(t, s.ReadThroughID)
	}

	row = api.mustUpload(content).Rows[0]
	require.Len(t, row.Listening.Passes, 2, "importing again keeps it a pass of its own")
	assert.Equal(t, models.ReadThroughOutcomeAbandoned, row.Listening.Passes[1].Outcome)
	api.confirmAll()
	applied := api.mustApply()
	assert.Zero(t, applied.ReadThroughsCreated+applied.SessionsCreated, "and adds nothing")
	assert.Len(t, api.book(book.ID).ReadThroughs, 2)
}

func TestAudible_ATitleLeftOutForBeingBriefCanBeBroughtIn(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	lib := newLibrary(t, db)
	brief := audiobook{asin: "B0TESTBRIE", product: "A Short Walk (Unabridged)", minutes: 300}
	book := lib.add("A Short Walk", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, brief.asin)
	content := audibleCSV(t, orchard.listen("2026-03-01", 0, 600), brief.listen("2026-03-05", 0, 4))

	api := newImportAPI(t, db, newUser(t, db, "leaves"))
	draft := api.mustUpload(content)
	short := rowsByTitle(draft)["A Short Walk"]
	assert.True(t, short.LeftOut)
	for _, c := range draft.Cards {
		assert.NotContains(t, c.RowIDs, short.ID, "a title left out is on no card")
	}
	api.confirmAll()
	api.mustApply()
	assert.Empty(t, api.book(book.ID).ReadThroughs, "nor comes in")
	assert.Len(t, api.sessions(), 1)

	api = newImportAPI(t, db, newUser(t, db, "brings"))
	short = rowsByTitle(api.mustUpload(content))["A Short Walk"]
	draft = api.mustUpdateRow(short.ID, UpdateHistoryImportRowPayload{LeftOut: new(false)})
	short = rowsByTitle(draft)["A Short Walk"]
	assert.False(t, short.LeftOut)
	assert.Equal(t, 2, draft.Undecided, "it's reviewed like any other")
	assert.Contains(t, cardOf(t, draft, short.ID).RowIDs, short.ID)
	api.mustUpdateRow(short.ID, UpdateHistoryImportRowPayload{Outcome: strp(models.ReadThroughOutcomeAbandoned)})
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"abandoned 2026-03-05..2026-03-05"}, passes(api.book(book.ID).ReadThroughs))

	short = rowsByTitle(api.mustUpload(content))["A Short Walk"]
	assert.False(t, short.LeftOut, "importing again keeps it in")
	api.confirmAll()
	applied := api.mustApply()
	assert.Zero(t, applied.ReadThroughsCreated+applied.SessionsCreated, "and adds nothing")
}

func TestAudible_NumberedPartsCombineIntoOneReadThrough(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Tidewater", []string{"Mara Quill"}, models.FileTypeEPUB)
	whole := lib.addFile(book, models.FileTypeM4B, 180*60)
	content := audibleCSV(t,
		tidewater[0].listen("2026-07-01", 0, 60),
		tidewater[1].listen("2026-07-06", 0, 60),
		tidewater[2].listen("2026-07-12", 0, 30), tidewater[2].listen("2026-07-14", 30, 60),
	)

	api.mustUpload(content)
	draft := api.toBook(book)
	c := cardOf(t, draft, draft.Rows[0].ID)
	require.NotNil(t, c.Parts)
	assert.True(t, c.Parts.Combined, "numbered parts combine by default")
	assert.True(t, c.Parts.Numbered)
	require.NotNil(t, c.Outcome)
	require.Len(t, c.Outcome.Created, 1)
	assert.Equal(t, "2026-07-01", *c.Outcome.Created[0].Pass.BeginDay)
	assert.Equal(t, "2026-07-14", *c.Outcome.Created[0].Pass.EndDay)
	assert.Zero(t, draft.Undecided)

	api.mustApply()
	rts := api.book(book.ID).ReadThroughs
	require.Equal(t, []string{"finished 2026-07-01..2026-07-14"}, passes(rts))
	sessions := api.sessions()
	require.Len(t, sessions, 4, "every part's sessions")
	ends := []float64{}
	for _, s := range sessions {
		assert.Equal(t, &rts[0].ID, s.ReadThroughID)
		assert.Equal(t, &whole.ID, s.FileID)
		ends = append(ends, s.EndPercentage)
	}
	assert.InDeltaSlice(t, []float64{1.0 / 3, 2.0 / 3, 2.5 / 3, 1}, ends, 0.01, "progress runs through the whole book")

	draft = api.mustUpload(content)
	c = cardOf(t, draft, draft.Rows[0].ID)
	require.NotNil(t, c.Parts)
	assert.True(t, c.Parts.Combined, "importing again keeps them combined")
	api.confirmAll()
	applied := api.mustApply()
	assert.Zero(t, applied.ReadThroughsCreated+applied.SessionsCreated, "and adds nothing")
	assert.Len(t, api.book(book.ID).ReadThroughs, 1)
}

func TestAudible_PartsKeptSeparateStaySeparate(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Tidewater", []string{"Mara Quill"}, models.FileTypeM4B)
	content := audibleCSV(t,
		tidewater[0].listen("2026-07-01", 0, 60),
		tidewater[1].listen("2026-07-06", 0, 60),
		tidewater[2].listen("2026-07-12", 0, 60),
	)

	api.mustUpload(content)
	api.toBook(book)
	draft := api.combineParts(api.draft().Rows[0].ID, false)
	c := cardOf(t, draft, draft.Rows[0].ID)
	assert.False(t, c.Parts.Combined)
	assert.Len(t, c.Outcome.Created, 3, "the summary shows three")
	draft = api.combineParts(draft.Rows[0].ID, true)
	assert.Len(t, cardOf(t, draft, draft.Rows[0].ID).Outcome.Created, 1, "and one again")
	api.combineParts(draft.Rows[0].ID, false)
	api.confirmAll()
	api.mustApply()
	assert.Len(t, api.book(book.ID).ReadThroughs, 3)

	draft = api.mustUpload(content)
	assert.False(t, cardOf(t, draft, draft.Rows[0].ID).Parts.Combined, "importing again keeps them separate")
	api.confirmAll()
	applied := api.mustApply()
	assert.Zero(t, applied.ReadThroughsCreated+applied.SessionsCreated, "and adds nothing")
	assert.Len(t, api.book(book.ID).ReadThroughs, 3)
}

func TestAudible_CombinedPartsWithOneMissingAskHowItEnded(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Tidewater", []string{"Mara Quill"}, models.FileTypeM4B)

	api.mustUpload(audibleCSV(t, tidewater[0].listen("2026-07-01", 0, 60), tidewater[2].listen("2026-07-12", 0, 60)))
	draft := api.toBook(book)
	c := cardOf(t, draft, draft.Rows[0].ID)
	require.NotNil(t, c.Parts)
	assert.True(t, c.Parts.Combined)
	require.Len(t, c.Parts.Passes, 1)
	assert.True(t, c.Parts.Passes[0].Asks, "a part is missing, so it isn't finished")
	assert.Equal(t, 1, draft.Undecided, "the card waits for the answer")
	draft = api.mustUpdateRow(c.Parts.RowID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeAbandoned)})
	assert.Equal(t, models.ReadThroughOutcomeAbandoned, cardOf(t, draft, c.Parts.RowID).Parts.Passes[0].Outcome)
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"abandoned 2026-07-01..2026-07-12"}, passes(api.book(book.ID).ReadThroughs))
}

func TestAudible_TitlesWithoutPartNumbersStaySeparateUntilCombined(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B)
	other := audiobook{asin: "B0TESTORC2", product: "The Glass Orchard: Full Cast (Unabridged)", minutes: 500}
	content := audibleCSV(t, orchard.listen("2026-03-01", 0, 600), other.listen("2026-05-01", 0, 500))

	api := newImportAPI(t, db, newUser(t, db, "apart"))
	api.mustUpload(content)
	draft := api.toBook(book)
	c := cardOf(t, draft, draft.Rows[0].ID)
	require.NotNil(t, c.Parts)
	assert.False(t, c.Parts.Combined, "two editions stay two")
	assert.False(t, c.Parts.Numbered)
	api.mustApply()
	assert.Len(t, api.book(book.ID).ReadThroughs, 2)

	api = newImportAPI(t, db, newUser(t, db, "together"))
	api.mustUpload(content)
	api.toBook(book)
	draft = api.combineParts(api.draft().Rows[0].ID, true)
	assert.Len(t, cardOf(t, draft, draft.Rows[0].ID).Outcome.Created, 1)
	api.mustApply()
	assert.Equal(t, []string{"finished 2026-03-01..2026-05-01"}, passes(api.book(book.ID).ReadThroughs))
}

func TestAudible_AChangedFinishCanGoBackToWhatShishoWorkedOut(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	row := api.mustUpload(audibleCSV(t, orchard.listen("2026-03-01", 0, 600))).Rows[0]

	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeAbandoned)})
	row = api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp("")}).Rows[0]
	assert.Equal(t, models.ReadThroughOutcomeFinished, row.Listening.Passes[0].Outcome)
}

func TestAudible_StillListeningHoldsOnlyWhileThePassIsTheLast(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	row := api.mustUpload(audibleCSV(t, orchard.listen("2026-03-01", 0, 600), orchard.listen("2026-04-01", 400, 460))).Rows[0]

	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeUnderway)})
	row = api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{ExtraPass: new(true)}).Rows[0]
	assert.Equal(t, models.ReadThroughOutcomeFinished, row.Listening.Passes[0].Outcome,
		"a pass with one after it can't still be going")
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(1), Outcome: strp(models.ReadThroughOutcomeUnderway)})
	api.mustApply()
	assert.Equal(t, []string{"finished 2026-03-01..2026-03-01", "underway 2026-04-01..?"}, passes(api.unlinkedReadThroughs()))
}

func TestAudible_ListeningMadeItsOwnReadThroughAsksHowItEnded(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	api.importAll(storyGraph(t, map[string]string{
		"Title": "The Glass Orchard", "Authors": "Mara Quill", "Read Status": "read", "Dates Read": "2026/03/01-2026/03/12", "Read Count": "1",
	}))

	row := api.mustUpload(audibleCSV(t, orchard.listen("2026-03-01", 0, 300), orchard.listen("2026-03-10", 300, 600), orchard.listen("2026-03-11", 100, 160))).Rows[0]
	require.Equal(t, book.ID, row.Book.Book.ID)
	row = api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{ExtraPass: new(true)}).Rows[0]
	require.Len(t, row.Listening.Passes, 2)
	assert.True(t, row.Listening.Passes[1].Asks, "the Read-through the finish pairs with doesn't say how the listening after it went")
}

func TestAudible_AChangedFinishOfCombinedPartsCanChangeAgain(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Tidewater", []string{"Mara Quill"}, models.FileTypeM4B)
	api.mustUpload(audibleCSV(t, tidewater[0].listen("2026-07-01", 0, 60), tidewater[1].listen("2026-07-06", 0, 60), tidewater[2].listen("2026-07-12", 0, 60)))
	draft := api.toBook(book)
	lead := cardWith(t, draft, draft.Rows[0].ID).Parts.RowID

	draft = api.mustUpdateRow(lead, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeAbandoned)})
	parts := cardWith(t, draft, lead).Parts
	assert.Equal(t, models.ReadThroughOutcomeAbandoned, parts.Passes[0].Outcome)
	assert.Equal(t, models.HistoryImportFinishEnd, parts.Passes[0].Finish, "it still shows every part was finished")
	draft = api.mustUpdateRow(lead, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp("")})
	assert.Equal(t, models.ReadThroughOutcomeFinished, cardWith(t, draft, lead).Parts.Passes[0].Outcome)
}

func TestAudible_CombinedPartsAreNotAskedAboutWhenShishoEndedThem(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Tidewater", []string{"Mara Quill"}, models.FileTypeM4B)
	api.importAll(storyGraph(t, map[string]string{
		"Title": "Tidewater", "Authors": "Mara Quill", "Read Status": "read", "Dates Read": "2026/07/01-2026/07/20", "Read Count": "1",
	}))

	api.mustUpload(audibleCSV(t, tidewater[0].listen("2026-07-01", 0, 60), tidewater[2].listen("2026-07-12", 0, 60)))
	draft := api.toBook(book)
	parts := cardWith(t, draft, draft.Rows[0].ID).Parts
	require.Len(t, parts.Passes, 1)
	assert.False(t, parts.Passes[0].Asks)
	assert.Equal(t, models.ReadThroughOutcomeFinished, parts.Passes[0].Outcome)
	assert.True(t, parts.Passes[0].FromShisho)
	assert.Zero(t, draft.Undecided)
}

func TestAudible_OnlyABriefTitleCanBeLeftOut(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	row := api.mustUpload(audibleCSV(t, orchard.listen("2026-03-01", 0, 600))).Rows[0]

	rec := api.updateRow(row.ID, UpdateHistoryImportRowPayload{LeftOut: new(true)})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "invalid_state")
}

func TestAudible_APartNumberPastAnyBooksIsNoPart(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	huge := audiobook{asin: "B0TESTHUGE", product: "Tidewater (1 of 999999999) (Unabridged)", minutes: 60}
	row := api.mustUpload(audibleCSV(t, huge.listen("2026-07-01", 0, 60))).Rows[0]
	assert.Zero(t, row.Data.Listening.Parts)
	assert.Zero(t, row.Data.Listening.Part)
}

func TestAudible_NoOtherPassIsStillGoingWhileOneInShishoIs(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	row := api.mustUpload(audibleCSV(t, orchard.listen("2026-03-01", 0, 600))).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeUnderway)})
	api.confirmAll()
	api.mustApply()

	// Listening from the beginning to the end again is a pass of its own.
	row = api.mustUpload(audibleCSV(t, orchard.listen("2026-03-01", 0, 600), orchard.listen("2026-04-01", 0, 600))).Rows[0]
	require.Len(t, row.Listening.Passes, 2)
	require.Equal(t, models.ReadThroughOutcomeUnderway, row.Listening.Passes[0].Outcome)
	rec := api.updateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(1), Outcome: strp(models.ReadThroughOutcomeUnderway)})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "invalid_state")
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"finished 2026-04-01..2026-04-01", "underway 2026-03-01..?"}, passes(api.book(book.ID).ReadThroughs))
}

func TestAudible_ListeningAfterAFinishTheUserSaysIsStillGoingIsPartOfIt(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	finished, again := orchard.listen("2026-03-01", 0, 600), orchard.listen("2026-04-01", 400, 460)
	row := api.mustUpload(audibleCSV(t, finished, again)).Rows[0]
	require.Equal(t, 1, row.Listening.Extra.Sessions)

	row = api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeUnderway)}).Rows[0]
	assert.Zero(t, row.Listening.Extra.Sessions, "there's no finish for it to be after")
	assert.Equal(t, 2, row.Listening.Passes[0].Sessions)
	api.confirmAll()
	api.mustApply()

	row = api.mustUpload(audibleCSV(t, finished, again, orchard.listen("2026-05-01", 460, 500))).Rows[0]
	assert.Zero(t, row.Listening.Extra.Sessions)
	assert.Equal(t, models.ReadThroughOutcomeUnderway, row.Listening.Passes[0].Outcome, "it's still going")
	assert.True(t, row.Listening.Passes[0].FromShisho)
	assert.Equal(t, 1, row.Listening.NewSessions)
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"underway 2026-03-01..?"}, passes(api.book(book.ID).ReadThroughs))
	sessions := api.sessions()
	assert.Len(t, sessions, 3)
	for _, s := range sessions {
		assert.NotNil(t, s.ReadThroughID)
	}
}

func TestAudible_CombinedListeningAfterAFinishAsksHowItEnded(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Tidewater", []string{"Mara Quill"}, models.FileTypeM4B)
	api.importAll(storyGraph(t, map[string]string{
		"Title": "Tidewater", "Authors": "Mara Quill", "Read Status": "read", "Dates Read": "2026/07/01-2026/07/20", "Read Count": "1",
	}))

	api.mustUpload(audibleCSV(t, tidewater[0].listen("2026-07-01", 0, 60), tidewater[1].listen("2026-07-06", 0, 60),
		tidewater[2].listen("2026-07-12", 0, 60), tidewater[2].listen("2026-07-15", 10, 20)))
	draft := api.toBook(book)
	third := rowsByTitle(draft)["Tidewater (3 of 3)"]
	draft = api.mustUpdateRow(third.ID, UpdateHistoryImportRowPayload{ExtraPass: new(true)})
	parts := cardWith(t, draft, third.ID).Parts
	require.Len(t, parts.Passes, 2)
	assert.True(t, parts.Passes[1].Asks, "the Read-through the finish pairs with doesn't say how the listening after it went")
}

func TestAudible_AnyTitleOfCombinedOnesConfirmsWithTheLeadsAnswer(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B)
	other := audiobook{asin: "B0TESTORC2", product: "The Glass Orchard: Full Cast (Unabridged)", minutes: 500}
	api.mustUpload(audibleCSV(t, orchard.listen("2026-03-01", 0, 300), other.listen("2026-05-01", 0, 200)))
	api.toBook(book)
	draft := api.combineParts(api.draft().Rows[0].ID, true)
	lead := cardWith(t, draft, draft.Rows[0].ID).Parts.RowID
	api.mustUpdateRow(lead, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeAbandoned)})
	for _, row := range api.draft().Rows {
		draft = api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Confirmed: new(true)})
	}
	for _, row := range draft.Rows {
		assert.True(t, row.Confirmed, "%s is confirmed", row.Data.Title)
	}
	assert.Zero(t, draft.Undecided)
}

func TestAudible_StillListeningIsRefusedOnAPassListeningAfterItsFinishFollows(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	row := api.mustUpload(audibleCSV(t, orchard.listen("2026-03-01", 0, 600), orchard.listen("2026-04-01", 400, 460))).Rows[0]

	rec := api.updateRow(row.ID, UpdateHistoryImportRowPayload{ExtraPass: new(true), Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeUnderway)})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
}

func TestAudible_APartComingBackClearsTheAnswerAboutTheOthers(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	lib := newLibrary(t, db)
	book := lib.add("Tidewater", []string{"Mara Quill"}, models.FileTypeM4B)
	content := audibleCSV(t, tidewater[0].listen("2026-07-01", 0, 60), tidewater[1].listen("2026-07-06", 0, 60), tidewater[2].listen("2026-07-12", 0, 60))

	for _, by := range []string{"row", "card"} {
		api := newImportAPI(t, db, newUser(t, db, by))
		api.mustUpload(content)
		draft := api.toBook(book)
		second := rowsByTitle(draft)["Tidewater (2 of 3)"]
		draft = api.mustUpdateRow(second.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetSkip)})
		lead := cardWith(t, draft, draft.Rows[0].ID).Parts.RowID
		draft = api.mustUpdateRow(lead, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeAbandoned)})
		require.Equal(t, models.ReadThroughOutcomeAbandoned, cardWith(t, draft, lead).Parts.Passes[0].Outcome, by)

		if by == "row" {
			draft = api.mustUpdateRow(second.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &book.ID})
		} else {
			c := cardWith(t, draft, second.ID)
			draft = api.bulk(UpdateHistoryImportRowsPayload{ID: draft.ID, Card: &c.ID, RowIDs: c.RowIDs, CardBookID: c.BookID, Unskip: true})
		}
		pass := cardWith(t, draft, lead).Parts.Passes[0]
		assert.Equal(t, models.ReadThroughOutcomeFinished, pass.Outcome, "%s: the answer was about the parts without it", by)
	}
}

func TestAudible_TitlesCombinedByHandSeparateWhenOneLeaves(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B)
	fullCast := audiobook{asin: "B0TESTORC2", product: "The Glass Orchard: Full Cast (Unabridged)", minutes: 500}
	dramatized := audiobook{asin: "B0TESTORC3", product: "The Glass Orchard: Dramatized (Unabridged)", minutes: 400}
	api.mustUpload(audibleCSV(t, orchard.listen("2026-03-01", 0, 300), fullCast.listen("2026-05-01", 0, 200), dramatized.listen("2026-06-01", 0, 400)))
	byTitle := rowsByTitle(api.draft())
	for _, title := range []string{"The Glass Orchard", "The Glass Orchard: Full Cast"} {
		api.mustUpdateRow(byTitle[title].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &book.ID})
	}
	draft := api.combineParts(byTitle["The Glass Orchard"].ID, true)
	lead := cardWith(t, draft, byTitle["The Glass Orchard"].ID).Parts.RowID
	api.mustUpdateRow(lead, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeAbandoned)})

	api.mustUpdateRow(byTitle["The Glass Orchard: Full Cast"].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked)})
	draft = api.mustUpdateRow(byTitle["The Glass Orchard: Dramatized"].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &book.ID})
	parts := cardWith(t, draft, lead).Parts
	require.NotNil(t, parts)
	assert.False(t, parts.Combined, "the titles combined were another pair")
	assert.True(t, rowsByTitle(draft)["The Glass Orchard"].Listening.Passes[0].Asks, "the answer went with the pair")
}

func TestAudible_TheTitlesATitleLeavesAreConfirmedAgain(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B)
	fullCast := audiobook{asin: "B0TESTORC2", product: "The Glass Orchard: Full Cast (Unabridged)", minutes: 500}
	api.mustUpload(audibleCSV(t, orchard.listen("2026-03-01", 0, 600), fullCast.listen("2026-05-01", 0, 500)))
	byTitle := rowsByTitle(api.draft())
	for _, title := range []string{"The Glass Orchard", "The Glass Orchard: Full Cast"} {
		api.mustUpdateRow(byTitle[title].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &book.ID})
	}
	api.confirmAll()

	draft := api.mustUpdateRow(byTitle["The Glass Orchard: Full Cast"].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked)})
	assert.False(t, rowsByTitle(draft)["The Glass Orchard"].Confirmed, "the Book's card changed after it was confirmed")
	assert.True(t, rowsByTitle(draft)["The Glass Orchard: Full Cast"].Confirmed, "the title moved is confirmed where it went")

	api.confirmAll()
	draft = api.mustUpdateRow(byTitle["The Glass Orchard: Full Cast"].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &book.ID})
	assert.False(t, rowsByTitle(draft)["The Glass Orchard"].Confirmed, "a title joining changes the card too")
}

func TestAudible_NewListeningOnAReadThroughThatEndedMovesItsEnd(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	finished, again := orchard.listen("2026-03-01", 0, 600), orchard.listen("2026-04-01", 400, 460)
	row := api.mustUpload(audibleCSV(t, finished, again)).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{ExtraPass: new(true)})
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(1), Outcome: strp(models.ReadThroughOutcomeAbandoned)})
	api.mustApply()

	row = api.mustUpload(audibleCSV(t, finished, again, orchard.listen("2026-05-01", 460, 500))).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(1), Outcome: strp(models.ReadThroughOutcomeAbandoned)})
	draft := api.draft()
	combined := cardOf(t, draft, row.ID).Outcome.Combined
	require.Len(t, combined, 2)
	var moved []string
	for _, c := range combined {
		if c.Kind != models.HistoryImportCombineMatched {
			moved = append(moved, c.Kind)
		}
	}
	assert.Equal(t, []string{models.HistoryImportCombineImported}, moved, "the card says the days change")
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"abandoned 2026-04-01..2026-05-01", "finished 2026-03-01..2026-03-01"}, passes(api.book(book.ID).ReadThroughs))
}

func TestAudible_FinishingAReadThroughThatEndedSaysHowItEndsNow(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	partway := orchard.listen("2026-03-01", 0, 300)
	row := api.mustUpload(audibleCSV(t, partway)).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeAbandoned)})
	api.mustApply()

	row = api.mustUpload(audibleCSV(t, partway, orchard.listen("2026-05-01", 300, 600))).Rows[0]
	combined := cardOf(t, api.draft(), row.ID).Outcome.Combined
	require.Len(t, combined, 1)
	assert.Equal(t, models.HistoryImportCombineUpdated, combined[0].Kind)
	assert.Equal(t, models.ReadThroughOutcomeAbandoned, combined[0].Before.Outcome)
	assert.Equal(t, models.ReadThroughOutcomeFinished, combined[0].After.Outcome)
}

func TestAudible_PartsKeptSeparateAreNotAskedAboutTheReadThroughAnEarlierOneTook(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Tidewater", []string{"Mara Quill"}, models.FileTypeM4B)
	api.importAll(storyGraph(t, map[string]string{"Title": "Tidewater", "Authors": "Mara Quill", "Read Status": "read", "Read Count": "1"}))

	api.mustUpload(audibleCSV(t, tidewater[0].listen("2026-07-01", 0, 60), tidewater[1].listen("2026-07-06", 0, 60), tidewater[2].listen("2026-07-12", 0, 60)))
	api.toBook(book)
	draft := api.combineParts(api.draft().Rows[0].ID, false)
	for _, row := range draft.Rows {
		if row.Data.Title == "Tidewater (1 of 3)" {
			continue
		}
		for _, d := range row.Plan.Duplicates {
			assert.NotNil(t, d.ExistingRowID, "%s: the Read-through Shisho has is the first part's", row.Data.Title)
		}
	}
	assert.Len(t, cardOf(t, draft, draft.Rows[0].ID).Outcome.Created, 2)
}

func TestAudible_ChangingAFinishDoesNotConfirmTheBook(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	row := api.mustUpload(audibleCSV(t, orchard.listen("2026-03-01", 0, 600))).Rows[0]
	require.False(t, row.Confirmed)

	row = api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeAbandoned)}).Rows[0]
	assert.False(t, row.Confirmed, "only answering a question confirms")
	row = api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp("")}).Rows[0]
	assert.False(t, row.Confirmed)
}

func TestAudible_AnsweringHowCombinedPartsEndedConfirmsEveryPart(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Tidewater", []string{"Mara Quill"}, models.FileTypeM4B)
	api.mustUpload(audibleCSV(t, tidewater[0].listen("2026-07-01", 0, 60), tidewater[2].listen("2026-07-12", 0, 60)))
	draft := api.toBook(book)
	for _, row := range draft.Rows {
		api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Confirmed: new(false)})
	}
	lead := cardWith(t, api.draft(), draft.Rows[0].ID).Parts.RowID

	draft = api.mustUpdateRow(lead, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeAbandoned)})
	for _, row := range draft.Rows {
		assert.True(t, row.Confirmed, row.Data.Title)
	}
	assert.Zero(t, draft.Undecided)
}

func TestAudible_ACombinedReadThroughNamesOnlyTheTitlesListenedToThen(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B)
	fullCast := audiobook{asin: "B0TESTORC2", product: "The Glass Orchard: Full Cast (Unabridged)", minutes: 500}
	api.mustUpload(audibleCSV(t,
		orchard.listen("2026-03-01", 0, 600),
		fullCast.listen("2026-03-05", 0, 500), fullCast.listen("2026-09-01", 0, 500),
	))
	api.toBook(book)
	draft := api.combineParts(api.draft().Rows[0].ID, true)
	fullCastID := rowsByTitle(draft)["The Glass Orchard: Full Cast"].ID
	lead := cardOf(t, draft, fullCastID).Parts.RowID
	draft = api.mustUpdateRow(lead, UpdateHistoryImportRowPayload{Pass: intp(1), Outcome: strp(models.ReadThroughOutcomeAbandoned)})
	created := cardOf(t, draft, fullCastID).Outcome.Created
	require.Len(t, created, 2)
	byDay := map[string][]int{}
	for _, c := range created {
		byDay[*c.Pass.BeginDay] = c.RowIDs
	}
	assert.Len(t, byDay["2026-03-01"], 2, "both titles were listened to in March")
	assert.Equal(t, []int{fullCastID}, byDay["2026-09-01"], "only the full cast in September")
}

func TestAudible_TheCardSaysAReadThroughWithNoDatesStaysApart(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	api.importAll(storyGraph(t, map[string]string{"Title": "The Glass Orchard", "Authors": "Mara Quill", "Read Status": "read", "Read Count": "1"}))

	row := api.mustUpload(audibleCSV(t, orchard.listen("2026-03-01", 0, 600))).Rows[0]
	assert.Empty(t, cardOf(t, api.draft(), row.ID).Outcome.Apart, "it pairs")
	draft := api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeAbandoned)})
	outcome := cardOf(t, draft, row.ID).Outcome
	require.Len(t, outcome.Created, 1)
	require.Len(t, outcome.Apart, 1, "StoryGraph's finish stays apart from the one it adds")
	assert.Equal(t, models.ReadThroughOutcomeFinished, outcome.Apart[0].Outcome)
	assert.Nil(t, outcome.Apart[0].EndDay)
}

func TestAudible_PickingTheSameBookAgainKeepsHowItsTitlesCombine(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B)
	fullCast := audiobook{asin: "B0TESTORC2", product: "The Glass Orchard: Full Cast (Unabridged)", minutes: 500}
	api.mustUpload(audibleCSV(t, orchard.listen("2026-03-01", 0, 300), fullCast.listen("2026-05-01", 0, 200)))
	api.toBook(book)
	draft := api.combineParts(api.draft().Rows[0].ID, true)
	lead := cardWith(t, draft, draft.Rows[0].ID).Parts.RowID
	api.mustUpdateRow(lead, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeAbandoned)})

	for _, row := range api.draft().Rows {
		draft = api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &book.ID})
	}
	parts := cardWith(t, draft, lead).Parts
	assert.True(t, parts.Combined, "no title joined or left")
	assert.Equal(t, models.ReadThroughOutcomeAbandoned, parts.Passes[0].Outcome, "the answer stays")
	for _, row := range draft.Rows {
		assert.True(t, row.Confirmed, "%s stays confirmed", row.Data.Title)
	}
}

func TestAudible_ImportingAgainKeepsAnEndDayTheUserMoved(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	content := audibleCSV(t, orchard.listen("2026-03-01", 0, 300), orchard.listen("2026-03-10", 300, 600))
	api.importAll(content)
	rts := api.book(book.ID).ReadThroughs
	require.Equal(t, []string{"finished 2026-03-01..2026-03-10"}, passes(rts))
	api.patchReadThrough(rts[0].ID, strp("2026-03-01"), strp("2026-03-05"))

	row := api.mustUpload(content).Rows[0]
	for _, c := range cardOf(t, api.draft(), row.ID).Outcome.Combined {
		assert.Equal(t, models.HistoryImportCombineMatched, c.Kind, "nothing is new")
	}
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"finished 2026-03-01..2026-03-05"}, passes(api.book(book.ID).ReadThroughs))
}

func TestAudible_ANewerExportsFinishEndsAReadThroughStillGoing(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	half := orchard.listen("2026-03-01", 0, 300)
	row := api.mustUpload(audibleCSV(t, half)).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeUnderway)})
	api.mustApply()

	row = api.mustUpload(audibleCSV(t, half, orchard.listen("2026-04-01", 300, 600), orchard.listen("2026-05-01", 400, 460))).Rows[0]
	assert.Equal(t, models.ReadThroughOutcomeFinished, row.Listening.Passes[0].Outcome, "the new listening finishes it")
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"finished 2026-03-01..2026-04-01"}, passes(api.book(book.ID).ReadThroughs))
}

func TestAudible_StillListeningTakesOnlyTheListeningAfterItsOwnFinish(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	row := api.mustUpload(audibleCSV(t,
		orchard.listen("2026-01-01", 0, 600),
		orchard.listen("2026-02-01", 400, 460),
		orchard.listen("2026-03-01", 0, 600),
	)).Rows[0]
	require.Len(t, row.Listening.Passes, 2)

	row = api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(1), Outcome: strp(models.ReadThroughOutcomeUnderway)}).Rows[0]
	assert.Equal(t, 1, row.Listening.Passes[1].Sessions, "February's listening was after January's finish")
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"finished 2026-01-01..2026-01-01", "underway 2026-03-01..?"}, passes(api.book(book.ID).ReadThroughs))
}

func TestAudible_CombinedTitlesStillListeningTakeTheListeningAfterTheirFinish(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Tidewater", []string{"Mara Quill"}, models.FileTypeEPUB)
	lib.addFile(book, models.FileTypeM4B, 180*60)
	api.mustUpload(audibleCSV(t,
		tidewater[0].listen("2026-07-01", 0, 60), tidewater[1].listen("2026-07-06", 0, 60),
		tidewater[2].listen("2026-07-12", 0, 60), tidewater[2].listen("2026-07-20", 10, 20),
	))
	draft := api.toBook(book)
	parts := cardOf(t, draft, draft.Rows[0].ID).Parts
	require.True(t, parts.Combined)

	draft = api.mustUpdateRow(parts.RowID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeUnderway)})
	third := rowsByTitle(draft)["Tidewater (3 of 3)"]
	assert.Zero(t, third.Listening.Extra.Sessions, "there's no finish for it to be after")
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"underway 2026-07-01..?"}, passes(api.book(book.ID).ReadThroughs))
	for _, s := range api.sessions() {
		assert.NotNil(t, s.ReadThroughID)
	}
}

func TestAudible_AnUpdatedReadThroughSaysItWasPaused(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	half := orchard.listen("2026-03-01", 0, 300)
	row := api.mustUpload(audibleCSV(t, half)).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeUnderway)})
	api.mustApply()
	api.transition(book.ID, "pause")

	row = api.mustUpload(audibleCSV(t, half, orchard.listen("2026-04-01", 300, 600))).Rows[0]
	combined := cardOf(t, api.draft(), row.ID).Outcome.Combined
	require.Len(t, combined, 1)
	assert.Equal(t, models.HistoryImportCombineUpdated, combined[0].Kind)
	assert.True(t, combined[0].Before.Paused, "it was paused")
	assert.False(t, combined[0].After.Paused)
}

func TestAudible_CombinedTitlesStillListeningStayGoingWithNewListening(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Tidewater", []string{"Mara Quill"}, models.FileTypeEPUB)
	lib.addFile(book, models.FileTypeM4B, 180*60)
	listening := []map[string]string{
		tidewater[0].listen("2026-07-01", 0, 60), tidewater[1].listen("2026-07-06", 0, 60), tidewater[2].listen("2026-07-12", 0, 60),
	}
	api.mustUpload(audibleCSV(t, listening...))
	draft := api.toBook(book)
	api.mustUpdateRow(cardOf(t, draft, draft.Rows[0].ID).Parts.RowID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeUnderway)})
	api.confirmAll()
	api.mustApply()
	require.Equal(t, []string{"underway 2026-07-01..?"}, passes(api.book(book.ID).ReadThroughs))

	api.mustUpload(audibleCSV(t, append(listening, tidewater[2].listen("2026-07-20", 30, 40))...))
	draft = api.toBook(book)
	parts := cardOf(t, draft, draft.Rows[0].ID).Parts
	require.True(t, parts.Combined)
	assert.Equal(t, models.ReadThroughOutcomeUnderway, parts.Passes[0].Outcome, "the user said it's still going")
	api.mustApply()
	assert.Equal(t, []string{"underway 2026-07-01..?"}, passes(api.book(book.ID).ReadThroughs))
}

func TestAudible_CombinedTitlesStillListeningIsntOverruledByTheListeningItTakes(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Tidewater", []string{"Mara Quill"}, models.FileTypeEPUB)
	lib.addFile(book, models.FileTypeM4B, 180*60)
	api.importAll(storyGraph(t, map[string]string{
		"Title": "Tidewater", "Authors": "Mara Quill", "Read Status": "read", "Dates Read": "2026/07/15-2026/07/17", "Read Count": "1",
	}))
	api.mustUpload(audibleCSV(t, tidewater[0].listen("2026-07-01", 0, 60), tidewater[1].listen("2026-07-06", 0, 60), tidewater[1].listen("2026-07-20", 10, 20)))
	draft := api.toBook(book)
	parts := cardOf(t, draft, draft.Rows[0].ID).Parts
	require.True(t, parts.Combined)
	require.True(t, parts.Passes[0].Asks)

	draft = api.mustUpdateRow(parts.RowID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeUnderway)})
	parts = cardOf(t, draft, draft.Rows[0].ID).Parts
	assert.True(t, parts.Passes[0].Asks, "the answer stands")
	assert.Equal(t, models.ReadThroughOutcomeUnderway, parts.Passes[0].Outcome)
}

func TestAudible_CombinedTitlesSessionsFollowTheListeningTheyTake(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Tidewater", []string{"Mara Quill"}, models.FileTypeEPUB)
	lib.addFile(book, models.FileTypeM4B, 180*60)
	api.mustUpload(audibleCSV(t,
		tidewater[0].listen("2026-07-01", 0, 60), tidewater[1].listen("2026-07-06", 0, 60),
		tidewater[2].listen("2026-07-12", 0, 60), tidewater[2].listen("2026-07-20", 10, 20),
	))
	draft := api.toBook(book)
	draft = api.mustUpdateRow(cardOf(t, draft, draft.Rows[0].ID).Parts.RowID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeUnderway)})
	third := rowsByTitle(draft)["Tidewater (3 of 3)"]

	rec := api.do(http.MethodGet, fmt.Sprintf("/imports/draft/rows/%d/sessions", third.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decode[[]HistoryImportRowSession](t, rec)
	require.Len(t, got, 2)
	for _, s := range got {
		assert.Equal(t, 0, s.Pass, "%s is part of the Read-through still going", s.Day)
	}
}

func TestAudible_StillListeningOnANewFinishCanChangeBack(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	half := orchard.listen("2026-03-01", 0, 300)
	row := api.mustUpload(audibleCSV(t, half)).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeUnderway)})
	api.mustApply()

	row = api.mustUpload(audibleCSV(t, half, orchard.listen("2026-04-01", 300, 600), orchard.listen("2026-05-01", 400, 460))).Rows[0]
	row = api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp(models.ReadThroughOutcomeUnderway)}).Rows[0]
	assert.Equal(t, models.ReadThroughOutcomeUnderway, row.Listening.Passes[0].Outcome)
	assert.False(t, row.Listening.Passes[0].FromShisho, "the user's answer, which they can change")
	row = api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Pass: intp(0), Outcome: strp("")}).Rows[0]
	assert.Equal(t, models.ReadThroughOutcomeFinished, row.Listening.Passes[0].Outcome, "back to the finish Shisho worked out")
}

func TestAudible_NewListeningBeforeAnEndDayTheUserMovedLeavesIt(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	first, last := orchard.listen("2026-03-01", 0, 300), orchard.listen("2026-03-10", 300, 600)
	api.importAll(audibleCSV(t, first, last))
	rts := api.book(book.ID).ReadThroughs
	api.patchReadThrough(rts[0].ID, strp("2026-03-01"), strp("2026-03-05"))

	api.mustUpload(audibleCSV(t, first, orchard.listen("2026-03-02", 100, 150), last))
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"finished 2026-03-01..2026-03-05"}, passes(api.book(book.ID).ReadThroughs))
}

func TestAudible_PartsWithAFileEachKeepTheirOwnProgress(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("Tidewater", []string{"Mara Quill"}, models.FileTypeEPUB)
	parts := map[int]int{}
	for i, part := range tidewater {
		parts[lib.addFile(book, models.FileTypeM4B, 61*60, models.IdentifierTypeASIN, part.asin).ID] = i + 1
	}
	api.mustUpload(audibleCSV(t,
		tidewater[0].listen("2026-07-01", 0, 60),
		tidewater[1].listen("2026-07-06", 0, 30), tidewater[1].listen("2026-07-08", 30, 60),
		tidewater[2].listen("2026-07-12", 0, 60),
	))
	api.toBook(book)
	api.mustApply()

	assert.Equal(t, []string{"finished 2026-07-01..2026-07-12"}, passes(api.book(book.ID).ReadThroughs), "still combined")
	got := []string{}
	for _, s := range api.sessions() {
		require.NotNil(t, s.FileID)
		got = append(got, fmt.Sprintf("part %d %.2f..%.2f", parts[*s.FileID], s.StartPercentage, s.EndPercentage))
	}
	assert.Equal(t, []string{"part 1 0.00..1.00", "part 2 0.00..0.50", "part 2 0.50..1.00", "part 3 0.00..1.00"}, got,
		"each part's own File, as far through the part as it went")
}
