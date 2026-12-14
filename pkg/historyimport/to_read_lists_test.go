package historyimport

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// toRead is the user's To Read, in order.
func (a *importAPI) toRead() []int {
	a.t.Helper()
	ids := []int{}
	err := a.db.NewSelect().
		Model((*models.UserBook)(nil)).
		Column("book_id").
		Where("user_id = ? AND to_read_position IS NOT NULL", a.user.ID).
		Order("to_read_position ASC").
		Scan(context.Background(), &ids)
	require.NoError(a.t, err)
	return ids
}

func (a *importAPI) addToRead(bookID int) {
	a.t.Helper()
	rec := a.do(http.MethodPost, fmt.Sprintf("/books/%d/to-read", bookID), nil)
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
}

func (a *importAPI) removeFromToRead(bookID int) {
	a.t.Helper()
	rec := a.do(http.MethodDelete, fmt.Sprintf("/books/%d/to-read", bookID), nil)
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
}

// lists are the user's own Lists by name, each with its Book ids in the
// order they were added.
func (a *importAPI) lists() map[string][]int {
	a.t.Helper()
	ctx := context.Background()
	var lists []*models.List
	require.NoError(a.t, a.db.NewSelect().Model(&lists).Where("l.user_id = ?", a.user.ID).Scan(ctx))
	out := map[string][]int{}
	for _, list := range lists {
		assert.False(a.t, list.IsOrdered, "%s is unordered", list.Name)
		ids := []int{}
		err := a.db.NewSelect().Model((*models.ListBook)(nil)).Column("book_id").
			Where("list_id = ?", list.ID).Order("id").Scan(ctx, &ids)
		require.NoError(a.t, err)
		out[list.Name] = ids
	}
	return out
}

func (a *importAPI) createList(name string, bookIDs ...int) {
	a.t.Helper()
	ctx := context.Background()
	list := &models.List{UserID: a.user.ID, Name: name, DefaultSort: models.ListSortAddedAtDesc}
	_, err := a.db.NewInsert().Model(list).Exec(ctx)
	require.NoError(a.t, err)
	for _, id := range bookIDs {
		_, err := a.db.NewInsert().Model(&models.ListBook{ListID: list.ID, BookID: id}).Exec(ctx)
		require.NoError(a.t, err)
	}
}

func (a *importAPI) setShelf(name string, included bool) HistoryImportResponse {
	a.t.Helper()
	rec := a.do(http.MethodPatch, "/imports/draft/shelves", UpdateHistoryImportShelfPayload{
		ID: a.draft().ID, Name: name, Included: included, Today: today,
	})
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	return decode[HistoryImportResponse](a.t, rec)
}

// toReadPlans are each row's To Read plan by its export title, "" for a
// row that isn't on the export's To Read.
func toReadPlans(resp HistoryImportResponse) map[string]string {
	out := map[string]string{}
	for _, row := range resp.Rows {
		out[row.Data.Title] = ""
		if row.Plan != nil && row.Plan.ToRead != nil {
			out[row.Data.Title] = *row.Plan.ToRead
		}
	}
	return out
}

// shelvesByName are the draft's shelves by name.
func shelvesByName(resp HistoryImportResponse) map[string]HistoryImportShelf {
	out := map[string]HistoryImportShelf{}
	for _, shelf := range resp.Shelves {
		out[shelf.Name] = shelf
	}
	return out
}

func goodreadsToRead(title, author, position string) map[string]string {
	row := map[string]string{"Book Id": title, "Title": title, "Author": author, "Exclusive Shelf": "to-read", "Bookshelves": "to-read"}
	if position != "" {
		row["Bookshelves with positions"] = "to-read (#" + position + ")"
	}
	return row
}

func TestImport_GoodreadsToReadJoinsTheEndInShelfOrder(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	queued := lib.add("Already Queued", []string{"Ada Vale"}, models.FileTypeEPUB)
	first := lib.add("First Light", []string{"Ida Brook"}, models.FileTypeEPUB)
	second := lib.add("Second Wind", []string{"Mara Quill"}, models.FileTypeEPUB)
	third := lib.add("Third Shift", []string{"Wen Liu"}, models.FileTypeEPUB)
	api.addToRead(queued.ID)

	draft := api.mustUpload(goodreads(t,
		goodreadsToRead("Third Shift", "Wen Liu", "3"),
		goodreadsToRead("First Light", "Ida Brook", "1"),
		goodreadsToRead("Second Wind", "Mara Quill", "2"),
	))
	assert.Equal(t, map[string]string{
		"First Light": models.HistoryImportToReadAdd, "Second Wind": models.HistoryImportToReadAdd, "Third Shift": models.HistoryImportToReadAdd,
	}, toReadPlans(draft))
	assert.Equal(t, models.ReadingStatusToRead, *rowsByTitle(draft)["First Light"].Plan.StatusAfter, "joining To Read is the status it leaves")
	places := map[string]int{}
	for title, row := range rowsByTitle(draft) {
		places[title] = *row.ToReadPlace
	}
	assert.Equal(t, map[string]int{"First Light": 1, "Second Wind": 2, "Third Shift": 3}, places, "the review lists them in Goodreads' order")
	positions := map[string]int{}
	for title, row := range rowsByTitle(draft) {
		require.NotNil(t, row.Plan.ToReadPosition, title)
		positions[title] = *row.Plan.ToReadPosition
	}
	assert.Equal(t, map[string]int{"First Light": 2, "Second Wind": 3, "Third Shift": 4}, positions,
		"each says where on the user's To Read it lands, after the one queued already")

	api.confirmAll()
	applied := api.mustApply()
	assert.Equal(t, 3, applied.ToReadAdded)
	assert.Equal(t, []int{queued.ID, first.ID, second.ID, third.ID}, api.toRead(),
		"the queue keeps its order, and the export's follows in Goodreads' shelf order")
}

func TestImport_StoryGraphToReadFollowsDateAdded(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	queued := lib.add("Already Queued", []string{"Ada Vale"}, models.FileTypeEPUB)
	older := lib.add("Older Pick", []string{"Ida Brook"}, models.FileTypeEPUB)
	newer := lib.add("Newer Pick", []string{"Mara Quill"}, models.FileTypeEPUB)
	api.addToRead(queued.ID)

	api.importAll(storyGraph(t,
		map[string]string{"Title": "Newer Pick", "Authors": "Mara Quill", "Read Status": "to-read", "Date Added": "2024/05/01"},
		map[string]string{"Title": "Older Pick", "Authors": "Ida Brook", "Read Status": "to-read", "Date Added": "2021/02/03"},
	))
	assert.Equal(t, []int{queued.ID, older.ID, newer.ID}, api.toRead())
}

func TestImport_ToReadSkipsBooksReadUnderwayReferenceOrQueued(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	read := lib.add("Read Before", []string{"Ada Vale"}, models.FileTypeEPUB)
	underway := lib.add("Reading Now", []string{"Ida Brook"}, models.FileTypeEPUB)
	reference := lib.add("Field Guide", []string{"Mara Quill"}, models.FileTypeEPUB)
	queued := lib.add("Queued Already", []string{"Wen Liu"}, models.FileTypeEPUB)
	other := lib.add("Other Pick", []string{"Tomas Reyes"}, models.FileTypeEPUB)
	fresh := lib.add("Fresh Pick", []string{"Asha Kell"}, models.FileTypeEPUB)
	api.transition(read.ID, "finish")
	api.transition(underway.ID, "start")
	rec := api.do(http.MethodPost, fmt.Sprintf("/books/%d/reference", reference.ID), reading.MarkReferencePayload{})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	api.addToRead(queued.ID)
	api.addToRead(other.ID)

	draft := api.mustUpload(goodreads(t,
		goodreadsToRead("Read Before", "Ada Vale", "1"),
		goodreadsToRead("Reading Now", "Ida Brook", "2"),
		goodreadsToRead("Field Guide", "Mara Quill", "3"),
		goodreadsToRead("Queued Already", "Wen Liu", "4"),
		goodreadsToRead("Not In Shisho", "Corin Ash", "5"),
		goodreadsToRead("Fresh Pick", "Asha Kell", "6"),
	))
	assert.Equal(t, map[string]string{
		"Read Before":    models.HistoryImportToReadRead,
		"Reading Now":    models.HistoryImportToReadUnderway,
		"Field Guide":    models.HistoryImportToReadReference,
		"Queued Already": models.HistoryImportToReadQueued,
		"Not In Shisho":  models.HistoryImportToReadUnlinked,
		"Fresh Pick":     models.HistoryImportToReadAdd,
	}, toReadPlans(draft))
	positions := map[string]int{}
	for title, row := range rowsByTitle(draft) {
		if row.Plan != nil && row.Plan.ToReadPosition != nil {
			positions[title] = *row.Plan.ToReadPosition
		}
	}
	assert.Equal(t, map[string]int{"Queued Already": 1, "Fresh Pick": 3}, positions,
		"a Book on To Read already says the place it keeps; one joining, where it lands")

	api.confirmAll()
	applied := api.mustApply()
	assert.Equal(t, 1, applied.ToReadAdded)
	assert.Equal(t, []int{queued.ID, other.ID, fresh.ID}, api.toRead(), "a Book already queued keeps its place")
	assert.Equal(t, models.ReadingStatusReference, *api.book(reference.ID).Status)
}

// The places the review gives count only the To Read Books the user can
// reach, as the To Read page lists them.
func TestImport_ToReadPlacesCountOnlyBooksTheUserCanReach(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	hidden := newLibrary(t, db)
	api.addToRead(hidden.add("Out Of Reach", []string{"Corin Ash"}, models.FileTypeEPUB).ID)
	api.addToRead(lib.add("Queued Already", []string{"Wen Liu"}, models.FileTypeEPUB).ID)
	lib.add("Fresh Pick", []string{"Asha Kell"}, models.FileTypeEPUB)
	user.LibraryAccess = []*models.UserLibraryAccess{{UserID: user.ID, LibraryID: &lib.id}}

	draft := api.mustUpload(goodreads(t,
		goodreadsToRead("Queued Already", "Wen Liu", "1"),
		goodreadsToRead("Fresh Pick", "Asha Kell", "2"),
	))
	positions := map[string]int{}
	for title, row := range rowsByTitle(draft) {
		if row.Plan != nil && row.Plan.ToReadPosition != nil {
			positions[title] = *row.Plan.ToReadPosition
		}
	}
	assert.Equal(t, map[string]int{"Queued Already": 1, "Fresh Pick": 2}, positions)
}

// A to-read row whose Book has Unlinked Read-throughs of the row's
// identity gets them on linking, so it's a Book read before.
func TestImport_ToReadSkipsABookTheRowLinksReadThroughsTo(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	api.importAll(storyGraph(t, map[string]string{
		"Title": "Late Arrival", "Authors": "Ida Brook", "Read Status": "read", "Dates Read": "2020/01/01-2020/01/05",
	}))
	book := newLibrary(t, db).add("Late Arrival", []string{"Ida Brook"}, models.FileTypeEPUB)

	draft := api.mustUpload(goodreads(t, goodreadsToRead("Late Arrival", "Ida Brook", "1")))
	assert.Equal(t, models.HistoryImportToReadRead, toReadPlans(draft)["Late Arrival"])
	api.confirmAll()
	api.mustApply()
	assert.Empty(t, api.toRead())
	assert.Len(t, api.book(book.ID).ReadThroughs, 1)
}

func TestImport_GoodreadsShelvesBecomeListsLeavingOutExclusiveOnes(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	orchard := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	lantern := lib.add("Lantern Season", []string{"Ida Brook"}, models.FileTypeEPUB)
	engines := lib.add("Quiet Engines", []string{"Wen Liu"}, models.FileTypeEPUB)

	draft := api.mustUpload(goodreads(t,
		map[string]string{
			"Book Id": "1", "Title": "The Glass Orchard", "Author": "Mara Quill", "Exclusive Shelf": "read",
			"Bookshelves": "favorites, cozy-winter", "Date Read": "2021/03/10", "Read Count": "1",
		},
		map[string]string{
			"Book Id": "2", "Title": "Lantern Season", "Author": "Ida Brook", "Exclusive Shelf": "read",
			"Bookshelves": "favorites, currently-reading, on-hold", "Date Read": "2022/01/05", "Read Count": "1",
		},
		// A custom exclusive shelf is a status, not a shelf, wherever it
		// shows.
		map[string]string{
			"Book Id": "3", "Title": "Quiet Engines", "Author": "Wen Liu", "Exclusive Shelf": "on-hold",
			"Bookshelves": "on-hold, favorites",
		},
		map[string]string{
			"Book Id": "4", "Title": "Not In Shisho", "Author": "Corin Ash", "Exclusive Shelf": "read",
			"Bookshelves": "favorites, lost-books", "Date Read": "2020/02/02", "Read Count": "1",
		},
	))
	shelves := shelvesByName(draft)
	assert.ElementsMatch(t, []string{"favorites", "cozy-winter", "lost-books"}, keys(shelves))
	assert.Equal(t, HistoryImportShelf{Name: "favorites", Included: true, Books: 3, Rows: 4}, shelves["favorites"])
	assert.Equal(t, HistoryImportShelf{Name: "cozy-winter", Included: true, Books: 1, Rows: 1}, shelves["cozy-winter"])
	assert.Equal(t, HistoryImportShelf{Name: "lost-books", Included: true, Books: 0, Rows: 1}, shelves["lost-books"],
		"a shelf of only unlinked rows adds nothing")

	api.confirmAll()
	applied := api.mustApply()
	assert.Equal(t, map[string][]int{
		"favorites":   {orchard.ID, lantern.ID, engines.ID},
		"cozy-winter": {orchard.ID},
	}, api.lists(), "unlinked rows drop their shelves, and a shelf with none linked creates nothing")
	assert.Equal(t, 2, applied.ListsCreated)
	assert.Equal(t, 4, applied.ListEntriesAdded)
}

func TestImport_StoryGraphTagsBecomeLists(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	north := lib.add("Northbound", []string{"Asha Kell"}, models.FileTypeM4B)
	hymns := lib.add("Saltwater Hymns", []string{"Ines Okafor"}, models.FileTypeEPUB)

	draft := api.mustUpload(storyGraph(t,
		map[string]string{"Title": "Northbound", "Authors": "Asha Kell", "Read Status": "read", "Tags": "road trips, Comfort"},
		// Tags differing only in case are one shelf.
		map[string]string{"Title": "Saltwater Hymns", "Authors": "Ines Okafor", "Read Status": "to-read", "Tags": "comfort"},
	))
	assert.ElementsMatch(t, []string{"road trips", "Comfort"}, keys(shelvesByName(draft)))
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, map[string][]int{"road trips": {north.ID}, "Comfort": {north.ID, hymns.ID}}, api.lists())
}

func TestImport_AShelfJoinsTheListOfItsNameIgnoringCase(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	orchard := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	lantern := lib.add("Lantern Season", []string{"Ida Brook"}, models.FileTypeEPUB)
	api.createList("Favorites", orchard.ID)
	// Another user's List of the same name isn't the user's.
	other := newUser(t, db, "other")
	newImportAPI(t, db, other).createList("favorites")

	draft := api.mustUpload(goodreads(t,
		map[string]string{"Book Id": "1", "Title": "The Glass Orchard", "Author": "Mara Quill", "Exclusive Shelf": "read", "Bookshelves": "favorites"},
		map[string]string{"Book Id": "2", "Title": "Lantern Season", "Author": "Ida Brook", "Exclusive Shelf": "read", "Bookshelves": "favorites"},
	))
	shelf := shelvesByName(draft)["favorites"]
	require.NotNil(t, shelf.List)
	assert.Equal(t, "Favorites", shelf.List.Name)
	assert.Equal(t, 1, shelf.Books, "a Book on the List already isn't added again")

	api.confirmAll()
	applied := api.mustApply()
	assert.Equal(t, map[string][]int{"Favorites": {orchard.ID, lantern.ID}}, api.lists())
	assert.Zero(t, applied.ListsCreated)
	assert.Equal(t, 1, applied.ListEntriesAdded)
}

func TestImport_AnUntickedShelfCreatesNothing(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	orchard := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)

	api.mustUpload(goodreads(t, map[string]string{
		"Book Id": "1", "Title": "The Glass Orchard", "Author": "Mara Quill", "Exclusive Shelf": "read", "Bookshelves": "favorites, owned",
	}))
	draft := api.setShelf("owned", false)
	assert.False(t, shelvesByName(draft)["owned"].Included)
	assert.False(t, shelvesByName(api.draft())["owned"].Included, "the choice is saved in the draft")
	assert.False(t, shelvesByName(api.setShelf("favorites", false))["favorites"].Included)
	assert.True(t, shelvesByName(api.setShelf("favorites", true))["favorites"].Included, "a shelf can be ticked again")
	assert.Equal(t, http.StatusNotFound, api.do(http.MethodPatch, "/imports/draft/shelves", UpdateHistoryImportShelfPayload{
		ID: api.draft().ID, Name: "never-a-shelf", Included: false, Today: today,
	}).Code)

	api.confirmAll()
	api.mustApply()
	assert.Equal(t, map[string][]int{"favorites": {orchard.ID}}, api.lists())
}

func TestImport_ASkippedRowAddsToNoListOrToRead(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	lib.add("First Light", []string{"Ida Brook"}, models.FileTypeEPUB)

	row := goodreadsToRead("First Light", "Ida Brook", "1")
	row["Bookshelves"] = "to-read, favorites"
	draft := api.mustUpload(goodreads(t, row))
	draft = api.mustUpdateRow(draft.Rows[0].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetSkip)})
	assert.Zero(t, shelvesByName(draft)["favorites"].Books)
	api.mustApply()
	assert.Empty(t, api.toRead())
	assert.Empty(t, api.lists())
}

func TestImport_ImportingAgainAddsOnlyMissingToReadAndListEntries(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	first := lib.add("First Light", []string{"Ida Brook"}, models.FileTypeEPUB)
	second := lib.add("Second Wind", []string{"Mara Quill"}, models.FileTypeEPUB)
	one := goodreadsToRead("First Light", "Ida Brook", "1")
	one["Bookshelves"] = "to-read, favorites"
	two := goodreadsToRead("Second Wind", "Mara Quill", "2")
	two["Bookshelves"] = "to-read, favorites"
	content := goodreads(t, one, two)
	api.importAll(content)
	require.Equal(t, []int{first.ID, second.ID}, api.toRead())

	// Taking a Book off To Read isn't remembered, so it comes back.
	api.removeFromToRead(first.ID)
	draft := api.mustUpload(content)
	assert.Equal(t, map[string]string{
		"First Light": models.HistoryImportToReadAdd, "Second Wind": models.HistoryImportToReadQueued,
	}, toReadPlans(draft))
	assert.Zero(t, shelvesByName(draft)["favorites"].Books)
	api.confirmAll()
	applied := api.mustApply()
	assert.Equal(t, 1, applied.ToReadAdded)
	assert.Zero(t, applied.ListEntriesAdded)
	assert.Zero(t, applied.ListsCreated)
	assert.Equal(t, []int{second.ID, first.ID}, api.toRead())
	assert.Equal(t, map[string][]int{"favorites": {first.ID, second.ID}}, api.lists())
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// Two rows of an export can match one Book, such as two editions of it.
// Each row's To Read plan says what Apply does once both are in.
func TestImport_ToReadPlansAccountForOtherRowsOnTheSameBook(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	twice := lib.add("Twice Queued", []string{"Ida Brook"}, models.FileTypeEPUB)
	read := lib.add("Read Elsewhere", []string{"Mara Quill"}, models.FileTypeEPUB)

	draft := api.mustUpload(goodreads(t,
		goodreadsToRead("Twice Queued", "Ida Brook", "2"),
		map[string]string{"Book Id": "x", "Title": "Read Elsewhere", "Author": "Mara Quill", "Exclusive Shelf": "read", "Date Read": "2020/01/01"},
		goodreadsToRead("Twice Queued: A Novel", "Ida Brook", "1"),
		goodreadsToRead("Read Elsewhere: A Novel", "Mara Quill", "3"),
	))
	rows := rowsByTitle(draft)
	for _, title := range []string{"Twice Queued: A Novel", "Read Elsewhere: A Novel"} {
		require.NotNil(t, rows[title].Book, title)
	}
	assert.Equal(t, map[string]string{
		"Twice Queued: A Novel":   models.HistoryImportToReadAdd,
		"Twice Queued":            models.HistoryImportToReadQueued,
		"Read Elsewhere":          "",
		"Read Elsewhere: A Novel": models.HistoryImportToReadRead,
	}, toReadPlans(draft))
	assert.Equal(t, models.ReadingStatusRead, *rows["Read Elsewhere: A Novel"].Plan.StatusAfter, "the other row, before it, marks it Read")
	assert.Equal(t, models.ReadingStatusRead, *cardOf(t, draft, rows["Read Elsewhere"].ID).Outcome.StatusAfter)

	api.confirmAll()
	assert.Equal(t, 1, api.mustApply().ToReadAdded)
	assert.Equal(t, []int{twice.ID}, api.toRead())
	assert.Equal(t, models.ReadingStatusRead, *api.book(read.ID).Status)
}

// A tag on no row as its Exclusive Shelf is a custom shelf, even when it's
// named like a status, and a StoryGraph row with no tags has none.
func TestImport_ShelvesNamedLikeStatusesAreCustomUnlessExclusive(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	draft := api.mustUpload(goodreads(t, map[string]string{
		"Book Id": "1", "Title": "Gave Up", "Author": "Ada Vale", "Exclusive Shelf": "read", "Bookshelves": "read, dnf, to-read",
	}))
	assert.Equal(t, []string{"dnf"}, draft.Rows[0].Data.Shelves)
	api.do(http.MethodDelete, "/imports/draft", nil)

	rec := api.upload(storyGraph(t, map[string]string{"Title": "Untagged", "Authors": "Ada Vale", "Read Status": "read"}))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var raw struct {
		Rows []struct {
			Data struct {
				Shelves *[]string `json:"shelves"`
			} `json:"data"`
		} `json:"rows"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &raw))
	require.NotNil(t, raw.Rows[0].Data.Shelves, "no tags is an empty list, not null")
	assert.Empty(t, *raw.Rows[0].Data.Shelves)
}

// An applied import keeps no shelf choices, and its shelves can't be
// changed.
func TestImport_AnAppliedImportsShelvesAreSettled(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	newLibrary(t, db).add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	api.mustUpload(goodreads(t, map[string]string{
		"Book Id": "1", "Title": "The Glass Orchard", "Author": "Mara Quill", "Exclusive Shelf": "read", "Bookshelves": "favorites, owned",
	}))
	api.setShelf("owned", false)
	api.confirmAll()
	applied := api.mustApply()

	var stored models.HistoryImport
	require.NoError(t, db.NewSelect().Model(&stored).Where("hi.id = ?", applied.ID).Scan(context.Background()))
	assert.Empty(t, stored.ExcludedShelves)
	assert.Equal(t, http.StatusNotFound, api.do(http.MethodPatch, "/imports/draft/shelves", UpdateHistoryImportShelfPayload{
		ID: applied.ID, Name: "owned", Included: true, Today: today,
	}).Code)
}

// A shelf name longer than a List's name can be makes a List of its first
// 200 characters, which importing it again finds.
func TestImport_ALongShelfNameMakesOneList(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	book := newLibrary(t, db).add("Northbound", []string{"Asha Kell"}, models.FileTypeEPUB)
	// Cut at 200 characters, the name would end in a space.
	long := strings.Repeat("a", 199) + " " + strings.Repeat("b", 50)
	content := storyGraph(t, map[string]string{"Title": "Northbound", "Authors": "Asha Kell", "Read Status": "read", "Tags": long})
	api.importAll(content)
	api.importAll(content)
	assert.Equal(t, map[string][]int{strings.Repeat("a", 199): {book.ID}}, api.lists())
}

// Rows on one Book plan To Read by what Apply does once all are in: an
// earlier unlinked row's Read-throughs that a later row links, and a pass
// underway taking a queued Book off To Read.
func TestImport_ToReadPlansCountUnlinkedRowsAndUnderwayOnes(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	linked := lib.add("Linked Later", []string{"Ida Brook"}, models.FileTypeEPUB)
	queued := lib.add("Queued Now", []string{"Mara Quill"}, models.FileTypeEPUB)
	api.addToRead(queued.ID)

	draft := api.mustUpload(goodreads(t,
		map[string]string{"Book Id": "1", "Title": "Linked Later", "Author": "Ida Brook", "Exclusive Shelf": "read", "Date Read": "2020/01/01"},
		goodreadsToRead("Linked Later: A Novel", "Ida Brook", "1"),
		goodreadsToRead("Queued Now", "Mara Quill", "2"),
		map[string]string{"Book Id": "4", "Title": "Queued Now: A Novel", "Author": "Mara Quill", "Exclusive Shelf": "currently-reading"},
	))
	rows := rowsByTitle(draft)
	draft = api.mustUpdateRow(rows["Linked Later"].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked)})
	assert.Equal(t, models.HistoryImportToReadRead, toReadPlans(draft)["Linked Later: A Novel"])
	assert.Equal(t, models.HistoryImportToReadUnderway, toReadPlans(draft)["Queued Now"])

	api.confirmAll()
	assert.Zero(t, api.mustApply().ToReadAdded)
	assert.Empty(t, api.toRead())
	assert.Len(t, api.book(linked.ID).ReadThroughs, 1)
}

// An unlinked row applied after the to-read row of its identity stays
// unlinked, so the Book still joins To Read.
func TestImport_ALaterUnlinkedRowLeavesToReadAlone(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := newUser(t, db, "reader")
	api := newImportAPI(t, db, user)
	lib := newLibrary(t, db)
	book := lib.add("Linked First", []string{"Ida Brook"}, models.FileTypeEPUB)

	draft := api.mustUpload(goodreads(t,
		goodreadsToRead("Linked First: A Novel", "Ida Brook", "1"),
		map[string]string{"Book Id": "2", "Title": "Linked First", "Author": "Ida Brook", "Exclusive Shelf": "read", "Date Read": "2020/01/01"},
	))
	rows := rowsByTitle(draft)
	draft = api.mustUpdateRow(rows["Linked First"].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked)})
	assert.Equal(t, models.HistoryImportToReadAdd, toReadPlans(draft)["Linked First: A Novel"])

	api.confirmAll()
	assert.Equal(t, 1, api.mustApply().ToReadAdded)
	assert.Equal(t, []int{book.ID}, api.toRead())
}

// Applying takes a Book the import starts off To Read before the others
// join, so the places count the To Read it leaves.
func TestImport_ToReadPlacesLeaveOutBooksTheImportStarts(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	api.addToRead(lib.add("Reading Now", []string{"Ida Brook"}, models.FileTypeEPUB).ID)
	api.addToRead(lib.add("Queued Already", []string{"Wen Liu"}, models.FileTypeEPUB).ID)
	lib.add("Fresh Pick", []string{"Asha Kell"}, models.FileTypeEPUB)

	draft := api.mustUpload(goodreads(t,
		map[string]string{"Book Id": "1", "Title": "Reading Now", "Author": "Ida Brook", "Exclusive Shelf": "currently-reading", "Bookshelves": "currently-reading"},
		goodreadsToRead("Queued Already", "Wen Liu", "1"),
		goodreadsToRead("Fresh Pick", "Asha Kell", "2"),
	))
	positions := map[string]int{}
	for title, row := range rowsByTitle(draft) {
		if row.Plan != nil && row.Plan.ToReadPosition != nil {
			positions[title] = *row.Plan.ToReadPosition
		}
	}
	assert.Equal(t, map[string]int{"Queued Already": 1, "Fresh Pick": 2}, positions)
}

// A row kept unlinked brings its pass to the first Book a later row of its
// identity links it to, so a to-read row of that identity on another Book
// finds none there and joins To Read.
func TestImport_ToReadCountsAnUnlinkedRowsPassOnlyWhereItLands(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	x := lib.add("Wintering Light", []string{"Petra Vance"}, models.FileTypeEPUB)
	y := lib.add("Wintering Light", []string{"Petra Vance"}, models.FileTypeM4B)
	fresh := lib.add("Fresh Pick", []string{"Asha Kell"}, models.FileTypeEPUB)
	rows := api.mustUpload(storyGraph(t,
		map[string]string{"Title": "Wintering Light", "Authors": "Petra Vance", "Read Status": "read", "Dates Read": "2020/06/03-2020/06/20", "Read Count": "1"},
		map[string]string{"Title": "Wintering Light", "Authors": "Petra Vance", "Read Status": "read", "Dates Read": "2022/06/03-2022/06/20", "Read Count": "1"},
		map[string]string{"Title": "Wintering Light", "Authors": "Petra Vance", "Read Status": "to-read", "Date Added": "2021/02/03"},
		map[string]string{"Title": "Fresh Pick", "Authors": "Asha Kell", "Read Status": "to-read", "Date Added": "2024/05/01"},
	)).Rows
	api.mustUpdateRow(rows[0].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked)})
	api.mustUpdateRow(rows[1].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &x.ID})
	draft := api.mustUpdateRow(rows[2].ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &y.ID})

	plan := draft.Rows[2].Plan
	require.NotNil(t, plan.ToRead)
	assert.Equal(t, models.HistoryImportToReadAdd, *plan.ToRead)
	assert.Equal(t, 1, *plan.ToReadPosition)
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []int{y.ID, fresh.ID}, api.toRead())
}
