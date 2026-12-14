package reading

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

func (a *readingAPI) suggestionCount() int {
	a.t.Helper()
	rec := a.do(http.MethodGet, "/history/suggestions/count", nil)
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	var resp ReadingSuggestionCountResponse
	require.NoError(a.t, json.Unmarshal(rec.Body.Bytes(), &resp))
	return resp.Count
}

func (a *readingAPI) rejectSuggestion(rtID, bookID int) {
	a.t.Helper()
	rec := a.do(http.MethodDelete, fmt.Sprintf("/read-throughs/%d/suggestions/%d", rtID, bookID), nil)
	require.Equal(a.t, http.StatusNoContent, rec.Code, rec.Body.String())
}

// suggestedBooks are the ids of the Books Reading History suggests for
// Read-through rtID.
func (a *readingAPI) suggestedBooks(rtID int) []int {
	a.t.Helper()
	for _, entry := range a.history("?limit=100").Items {
		if entry.ReadThrough.ID != rtID {
			continue
		}
		ids := []int{}
		for _, s := range entry.Suggestions {
			ids = append(ids, s.Book.ID)
		}
		return ids
	}
	a.t.Fatalf("Read-through %d isn't on Reading History", rtID)
	return nil
}

// addUnlinkedCopy records an Unlinked Read-through finished on end, with
// the copy a History Import or a deleted Book leaves on it.
func addUnlinkedCopy(t *testing.T, db *bun.DB, user *models.User, title string, authors []string, ids []models.ReadThroughIdentifier, end string) *models.ReadThrough {
	t.Helper()
	now := time.Now()
	if authors == nil {
		authors = []string{}
	}
	if ids == nil {
		ids = []models.ReadThroughIdentifier{}
	}
	rt := &models.ReadThrough{
		CreatedAt: now, UpdatedAt: now, UserID: user.ID,
		BookTitle: &title, BookAuthors: authors, BookIdentifiers: ids,
		EndDay: &end, Outcome: models.ReadThroughOutcomeFinished,
	}
	_, err := db.NewInsert().Model(rt).Exec(context.Background())
	require.NoError(t, err)
	return rt
}

// addBook adds a Book with authors, and an EPUB File carrying identifiers
// as type and value pairs.
func addBook(t *testing.T, db *bun.DB, title string, authors []string, identifiers ...string) *models.Book {
	t.Helper()
	book := createBook(t, db, title)
	for i, name := range authors {
		addAuthor(t, db, book, name, i+1)
	}
	file := &models.File{
		LibraryID: book.LibraryID, BookID: book.ID, FileType: models.FileTypeEPUB, FileRole: models.FileRoleMain,
		Filepath: fmt.Sprintf("/test/%d.epub", book.ID), FilesizeBytes: 1,
	}
	_, err := db.NewInsert().Model(file).Exec(context.Background())
	require.NoError(t, err)
	for i := 0; i+1 < len(identifiers); i += 2 {
		addIdentifier(t, db, file, identifiers[i], identifiers[i+1])
	}
	return book
}

func identifier(kind, value string) []models.ReadThroughIdentifier {
	return []models.ReadThroughIdentifier{{Type: kind, Value: value}}
}

func TestSuggestions_ABookAddedBackIsSuggestedForItsUnlinkedReadThrough(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	gone := addBook(t, db, "Dune", []string{"Frank Herbert"})
	api.mustTransition(gone.ID, "finish", "2026-03-01")
	deleteBook(t, db, gone)
	assert.Equal(t, 0, api.suggestionCount(), "nothing to suggest yet")

	back := addBook(t, db, "Dune", []string{"Frank Herbert"})

	entry := api.history("").Items[0]
	require.Len(t, entry.Suggestions, 1)
	suggestion := entry.Suggestions[0]
	assert.Equal(t, back.ID, suggestion.Book.ID)
	assert.Equal(t, back.LibraryID, suggestion.Book.LibraryID)
	assert.Equal(t, "Dune", suggestion.Title)
	assert.Equal(t, []string{"Frank Herbert"}, suggestion.Authors)
	assert.Equal(t, "Lib Dune", suggestion.LibraryName)
	assert.Equal(t, 1, api.suggestionCount())

	api.link(entry.ReadThrough.ID, back.ID, ChangeReadThroughBookPayload{})

	assert.Empty(t, api.history("").Items[0].Suggestions, "a linked Read-through has no suggestions")
	assert.NotNil(t, api.history("").Items[0].Suggestions, "suggestions is an empty array, not null")
	assert.Equal(t, 0, api.suggestionCount())
}

func TestSuggestions_MatchBySharedIdentifier(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		kept     []models.ReadThroughIdentifier
		fileType string
		value    string
	}{
		{"ISBN-13 kept, ISBN-10 on the File", identifier(models.IdentifierTypeISBN13, "9780316769488"), models.IdentifierTypeISBN10, "0316769487"},
		{"ISBN-10 kept, ISBN-13 on the File", identifier(models.IdentifierTypeISBN10, "0316769487"), models.IdentifierTypeISBN13, "9780316769488"},
		{"the same ISBN-13", identifier(models.IdentifierTypeISBN13, "9780316769488"), models.IdentifierTypeISBN13, "9780316769488"},
		{"an ASIN in another case", identifier(models.IdentifierTypeASIN, "b002v1of70"), models.IdentifierTypeASIN, "B002V1OF70"},
		{"a Goodreads ID", identifier(models.IdentifierTypeGoodreads, "234225"), models.IdentifierTypeGoodreads, "234225"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := testdb.New(t)
			user := createUser(t, db, "reader", 2)
			api := newReadingAPI(t, db, user)
			// Title and authors differ, so only the identifier matches.
			rt := addUnlinkedCopy(t, db, user, "Something Else Entirely", []string{"Nobody"}, tc.kept, "2020-01-01")
			book := addBook(t, db, "The Catcher in the Rye", []string{"J. D. Salinger"}, tc.fileType, tc.value)

			assert.Equal(t, []int{book.ID}, api.suggestedBooks(rt.ID))
		})
	}
}

func TestSuggestions_AnIdentifierOfAnotherKindDoesNotMatch(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	rt := addUnlinkedCopy(t, db, user, "Something Else", nil, identifier(models.IdentifierTypeGoodreads, "0316769487"), "2020-01-01")
	addBook(t, db, "The Catcher in the Rye", nil, models.IdentifierTypeISBN10, "0316769487")
	uuidRT := addUnlinkedCopy(t, db, user, "Another", nil, identifier(models.IdentifierTypeUUID, "a1b2c3d4-e5f6-7890-abcd-ef1234567890"), "2020-01-01")
	addBook(t, db, "Unrelated", nil, models.IdentifierTypeUUID, "a1b2c3d4-e5f6-7890-abcd-ef1234567890")

	assert.Empty(t, api.suggestedBooks(rt.ID))
	assert.Empty(t, api.suggestedBooks(uuidRT.ID), "only Goodreads IDs, ISBNs, and ASINs identify a Book")
}

func TestSuggestions_MatchByNormalizedTitleAndAnAuthor(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		keptTitle   string
		keptAuthors []string
		bookTitle   string
		bookAuthors []string
	}{
		{"series suffix in parentheses", "The Way of Kings (The Stormlight Archive, #1)", []string{"Brandon Sanderson"}, "The Way of Kings", []string{"Brandon Sanderson"}},
		{"bracketed edition tag", "Dune [Illustrated Edition]", []string{"Frank Herbert"}, "Dune", []string{"Frank Herbert"}},
		{"subtitle after a colon", "Sapiens: A Brief History of Humankind", []string{"Yuval Noah Harari"}, "Sapiens", []string{"Yuval Noah Harari"}},
		{"leading article", "The Hobbit", []string{"J.R.R. Tolkien"}, "Hobbit", []string{"J.R.R. Tolkien"}},
		{"punctuation and case", "Ender's Game!", []string{"Orson Scott Card"}, "ENDERS GAME", []string{"Orson Scott Card"}},
		{"zero-width and invisible characters", "Pro\u200bject Hail\u00ad Mary\ufeff", []string{"Andy Weir"}, "Project Hail Mary", []string{"Andy Weir"}},
		{"author name words in another order", "The Three-Body Problem", []string{"Liu Cixin"}, "The Three-Body Problem", []string{"Cixin Liu"}},
		{"author written surname first", "Dune", []string{"Herbert, Frank"}, "Dune", []string{"Frank Herbert"}},
		{"initials written differently", "Mere Christianity", []string{"C. S. Lewis"}, "Mere Christianity", []string{"C.S. Lewis"}},
		{"a co-author listed first", "The Long Way to a Small, Angry Planet", []string{"Someone Else", "Becky Chambers"}, "The Long Way to a Small, Angry Planet", []string{"Becky Chambers"}},
		{"accents", "Cien años de soledad", []string{"Gabriel García Márquez"}, "Cien Anos de Soledad", []string{"Gabriel Garcia Marquez"}},
		{"a series suffix against a subtitle", "The Way of Kings (The Stormlight Archive, #1)", []string{"Brandon Sanderson"}, "The Way of Kings: Book One of the Stormlight Archive", []string{"Brandon Sanderson"}},
		{"series suffixes written differently", "The Way of Kings (The Stormlight Archive, #1)", []string{"Brandon Sanderson"}, "The Way of Kings (Stormlight Archive 1)", []string{"Brandon Sanderson"}},
		{"an author with a middle initial", "Dune", []string{"Frank Herbert"}, "Dune", []string{"Frank P. Herbert"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := testdb.New(t)
			user := createUser(t, db, "reader", 2)
			api := newReadingAPI(t, db, user)
			rt := addUnlinkedCopy(t, db, user, tc.keptTitle, tc.keptAuthors, nil, "2020-01-01")
			book := addBook(t, db, tc.bookTitle, tc.bookAuthors)

			assert.Equal(t, []int{book.ID}, api.suggestedBooks(rt.ID))
		})
	}
}

// A Book's subtitle is part of its title for matching, as a colon is in the
// title a Read-through kept.
func TestSuggestions_ABooksSubtitleMatchesATitleAfterAColon(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	rt := addUnlinkedCopy(t, db, user, "Mistborn: The Final Empire", []string{"Brandon Sanderson"}, nil, "2020-01-01")
	first := addBook(t, db, "Mistborn", []string{"Brandon Sanderson"})
	_, err := db.NewUpdate().Model(first).Set("subtitle = ?", "The Final Empire").WherePK().Exec(context.Background())
	require.NoError(t, err)
	second := addBook(t, db, "Mistborn", []string{"Brandon Sanderson"})
	_, err = db.NewUpdate().Model(second).Set("subtitle = ?", "The Well of Ascension").WherePK().Exec(context.Background())
	require.NoError(t, err)

	assert.Equal(t, []int{first.ID}, api.suggestedBooks(rt.ID))
}

func TestSuggestions_NearMissesAreNotSuggested(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		keptTitle   string
		keptAuthors []string
		bookTitle   string
		bookAuthors []string
	}{
		{"another volume after a colon", "Mistborn: The Final Empire", []string{"Brandon Sanderson"}, "Mistborn: The Well of Ascension", []string{"Brandon Sanderson"}},
		{"another volume in parentheses", "One Piece (Vol. 2)", []string{"Eiichiro Oda"}, "One Piece (Vol. 3)", []string{"Eiichiro Oda"}},
		{"another numbered volume", "Saga, Volume 1", []string{"Brian K. Vaughan"}, "Saga, Volume 2", []string{"Brian K. Vaughan"}},
		{"a sequel whose title starts the same", "Dune", []string{"Frank Herbert"}, "Dune Messiah", []string{"Frank Herbert"}},
		{"the same title by another author", "Dune", []string{"Frank Herbert"}, "Dune", []string{"Brian Herbert"}},
		{"the same title and no authors", "Dune", nil, "Dune", []string{"Frank Herbert"}},
		{"an author who shares only a surname", "Dune", []string{"Herbert"}, "Dune", []string{"Brian Herbert"}},
		{"another volume in brackets", "Saga [Volume 1]", []string{"Brian K. Vaughan"}, "Saga [Volume 2]", []string{"Brian K. Vaughan"}},
		{"another volume in another series suffix", "The Way of Kings (The Stormlight Archive, #1)", []string{"Brandon Sanderson"}, "The Way of Kings (The Stormlight Archive, #2)", []string{"Brandon Sanderson"}},
		{"a mark that changes a Japanese letter", "ガラス", []string{"Ann Author"}, "カラス", []string{"Ann Author"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := testdb.New(t)
			user := createUser(t, db, "reader", 2)
			api := newReadingAPI(t, db, user)
			rt := addUnlinkedCopy(t, db, user, tc.keptTitle, tc.keptAuthors, nil, "2020-01-01")
			addBook(t, db, tc.bookTitle, tc.bookAuthors)

			assert.Empty(t, api.suggestedBooks(rt.ID))
			assert.Equal(t, 0, api.suggestionCount())
		})
	}
}

func TestSuggestions_OnlyBooksInLibrariesTheUserCanReach(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	reachable := addBook(t, db, "Dune", []string{"Frank Herbert"})
	addBook(t, db, "Dune", []string{"Frank Herbert"})
	user.LibraryAccess = []*models.UserLibraryAccess{{UserID: user.ID, LibraryID: &reachable.LibraryID}}
	api := newReadingAPI(t, db, user)
	rt := addUnlinkedCopy(t, db, user, "Dune", []string{"Frank Herbert"}, nil, "2020-01-01")

	assert.Equal(t, []int{reachable.ID}, api.suggestedBooks(rt.ID))
}

func TestSuggestions_FilterListsOnlyRowsWithASuggestion(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	matched := addUnlinkedCopy(t, db, user, "Dune", []string{"Frank Herbert"}, nil, "2020-01-01")
	addUnlinkedCopy(t, db, user, "Not In Shisho", []string{"Nobody"}, nil, "2020-02-01")
	addBook(t, db, "Dune", []string{"Frank Herbert"})
	linked := addBook(t, db, "Linked", nil)
	api.mustTransition(linked.ID, "finish", "2020-03-01")

	resp := api.history("?suggested=true")

	assert.Equal(t, 1, resp.Total)
	require.Len(t, resp.Items, 1)
	assert.Equal(t, matched.ID, resp.Items[0].ReadThrough.ID)
	assert.Len(t, resp.Items[0].Suggestions, 1)
	assert.Equal(t, 3, api.history("").Total)
}

func TestSuggestions_NotThisBookRejectsItForGood(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	rt := addUnlinkedCopy(t, db, user, "Dune", []string{"Frank Herbert"}, nil, "2020-01-01")
	reread := addUnlinkedCopy(t, db, user, "Dune", []string{"Frank Herbert"}, nil, "2022-01-01")
	wrong := addBook(t, db, "Dune", []string{"Frank Herbert"})
	other := addBook(t, db, "Dune", []string{"Frank Herbert"})
	require.Equal(t, 1, api.suggestionCount())

	api.rejectSuggestion(rt.ID, wrong.ID)

	assert.Equal(t, []int{other.ID}, api.suggestedBooks(rt.ID))
	assert.Equal(t, []int{other.ID}, api.suggestedBooks(reread.ID), "a reread of the same book is the same identity")
	assert.Equal(t, 1, api.suggestionCount(), "another Book is still suggested")

	api.rejectSuggestion(rt.ID, other.ID)

	assert.Empty(t, api.suggestedBooks(rt.ID))
	assert.Empty(t, api.suggestedBooks(reread.ID))
	assert.Equal(t, 0, api.suggestionCount())
	assert.Equal(t, 0, api.history("?suggested=true").Total)

	// Deleting the Read-throughs and making them again doesn't bring it back.
	for _, id := range []int{rt.ID, reread.ID} {
		require.Equal(t, http.StatusOK, api.do(http.MethodDelete, fmt.Sprintf("/read-throughs/%d", id), nil).Code)
	}
	again := addUnlinkedCopy(t, db, user, "Dune", []string{"Frank Herbert"}, nil, "2024-01-01")
	assert.Empty(t, api.suggestedBooks(again.ID))
}

func TestSuggestions_ARejectionIsTheUsersOwn(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	other := createUser(t, db, "other", 2)
	otherAPI := newReadingAPI(t, db, other)
	mine := addUnlinkedCopy(t, db, user, "Dune", []string{"Frank Herbert"}, nil, "2020-01-01")
	theirs := addUnlinkedCopy(t, db, other, "Dune", []string{"Frank Herbert"}, nil, "2020-01-01")
	book := addBook(t, db, "Dune", []string{"Frank Herbert"})

	api.rejectSuggestion(mine.ID, book.ID)

	assert.Equal(t, []int{book.ID}, otherAPI.suggestedBooks(theirs.ID))
	assert.Equal(t, 1, otherAPI.suggestionCount())
}

func TestSuggestions_RejectRefusesAnotherUsersOrALinkedReadThrough(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	other := createUser(t, db, "other", 2)
	theirs := addUnlinkedCopy(t, db, other, "Dune", []string{"Frank Herbert"}, nil, "2020-01-01")
	book := addBook(t, db, "Dune", []string{"Frank Herbert"})
	api.mustTransition(book.ID, "finish", "2026-03-01")
	linked := api.get(book.ID).ReadThroughs[0].ID

	reject := func(rtID, bookID int) int {
		return api.do(http.MethodDelete, fmt.Sprintf("/read-throughs/%d/suggestions/%d", rtID, bookID), nil).Code
	}
	assert.Equal(t, http.StatusNotFound, reject(theirs.ID, book.ID))
	assert.Equal(t, http.StatusUnprocessableEntity, reject(linked, book.ID))
	mine := addUnlinkedCopy(t, db, user, "Dune", []string{"Frank Herbert"}, nil, "2020-01-01")
	assert.Equal(t, http.StatusNotFound, reject(mine.ID, 9999))
}

func TestSuggestions_TheCountIsOfIdentitiesNotReadThroughs(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	gone := addBook(t, db, "Dune", []string{"Frank Herbert"}, models.IdentifierTypeISBN13, "9780441013593")
	for _, day := range []string{"2020-01-01", "2022-01-01", "2024-01-01"} {
		api.mustTransition(gone.ID, "start", day)
		api.mustTransition(gone.ID, "finish", day)
	}
	deleteBook(t, db, gone)
	addUnlinkedCopy(t, db, user, "Hyperion", []string{"Dan Simmons"}, nil, "2021-01-01")
	addUnlinkedCopy(t, db, user, "Not In Shisho", []string{"Nobody"}, nil, "2021-01-01")
	require.Equal(t, 0, api.suggestionCount())

	addBook(t, db, "Dune", []string{"Frank Herbert"}, models.IdentifierTypeISBN10, "0441013597")
	assert.Equal(t, 1, api.suggestionCount(), "three reads of one Book count once")
	assert.Equal(t, 3, api.history("?suggested=true").Total)

	addBook(t, db, "Hyperion", []string{"Dan Simmons"})
	assert.Equal(t, 2, api.suggestionCount())
}

// Two volumes of one series are two identities, so each counts, and
// rejecting a Book for one leaves the other's suggestions.
func TestSuggestions_VolumesOfOneSeriesAreSeparateIdentities(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	first := addUnlinkedCopy(t, db, user, "Mistborn: The Final Empire", []string{"Brandon Sanderson"}, nil, "2020-01-01")
	second := addUnlinkedCopy(t, db, user, "Mistborn: The Well of Ascension", []string{"Brandon Sanderson"}, nil, "2020-02-01")
	firstBook := addBook(t, db, "Mistborn: The Final Empire", []string{"Brandon Sanderson"})
	secondBook := addBook(t, db, "Mistborn: The Well of Ascension", []string{"Brandon Sanderson"})
	// A Book with only the series name could be either.
	either := addBook(t, db, "Mistborn", []string{"Brandon Sanderson"})

	assert.Equal(t, []int{firstBook.ID, either.ID}, api.suggestedBooks(first.ID))
	assert.Equal(t, []int{secondBook.ID, either.ID}, api.suggestedBooks(second.ID))
	assert.Equal(t, 2, api.suggestionCount())

	api.rejectSuggestion(first.ID, either.ID)

	assert.Equal(t, []int{firstBook.ID}, api.suggestedBooks(first.ID))
	assert.Equal(t, []int{secondBook.ID, either.ID}, api.suggestedBooks(second.ID))
}

// An identifier match wins: title and author only count when no Book
// shares an identifier.
func TestSuggestions_AnIdentifierMatchComesBeforeTitleAndAuthor(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	rt := addUnlinkedCopy(t, db, user, "Dune", []string{"Frank Herbert"}, identifier(models.IdentifierTypeISBN13, "9780441013593"), "2020-01-01")
	byISBN := addBook(t, db, "Dune", []string{"Frank Herbert"}, models.IdentifierTypeISBN13, "9780441013593")
	addBook(t, db, "Dune", []string{"Frank Herbert"})

	assert.Equal(t, []int{byISBN.ID}, api.suggestedBooks(rt.ID))
}

// A deleted Book's subtitle stays in the title its Read-throughs keep, so
// another volume isn't suggested for them.
func TestSuggestions_ADeletedBooksSubtitleTellsVolumesApart(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	subtitled := func(subtitle string) *models.Book {
		book := addBook(t, db, "Mistborn", []string{"Brandon Sanderson"})
		_, err := db.NewUpdate().Model(book).Set("subtitle = ?", subtitle).WherePK().Exec(context.Background())
		require.NoError(t, err)
		return book
	}
	gone := subtitled("The Final Empire")
	api.mustTransition(gone.ID, "finish", "2020-01-01")
	deleteBook(t, db, gone)
	other := subtitled("The Well of Ascension")

	entry := api.history("").Items[0]
	assert.Equal(t, "Mistborn: The Final Empire", entry.Title)
	assert.Empty(t, entry.Suggestions)

	back := subtitled("The Final Empire")
	entry = api.history("").Items[0]
	require.Len(t, entry.Suggestions, 1)
	assert.Equal(t, back.ID, entry.Suggestions[0].Book.ID)
	assert.Equal(t, "Mistborn", entry.Suggestions[0].Title)
	require.NotNil(t, entry.Suggestions[0].Subtitle)
	assert.Equal(t, "The Final Empire", *entry.Suggestions[0].Subtitle, "the suggestion keeps the subtitle apart, as the book's page shows it")
	assert.NotEqual(t, other.ID, entry.Suggestions[0].Book.ID)
}

// Rejecting a Book for one Read-through holds for every Read-through of the
// same identity, even one that shares an identifier only with another of
// them, and the count agrees.
func TestSuggestions_ARejectionHoldsForTheWholeIdentity(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	goodreads := models.ReadThroughIdentifier{Type: models.IdentifierTypeGoodreads, Value: "234225"}
	asin := models.ReadThroughIdentifier{Type: models.IdentifierTypeASIN, Value: "B002V1OF70"}
	a := addUnlinkedCopy(t, db, user, "One", nil, []models.ReadThroughIdentifier{goodreads}, "2020-01-01")
	addUnlinkedCopy(t, db, user, "Two", nil, []models.ReadThroughIdentifier{goodreads, asin}, "2021-01-01")
	c := addUnlinkedCopy(t, db, user, "Three", nil, []models.ReadThroughIdentifier{asin}, "2022-01-01")
	book := addBook(t, db, "Dune", nil, models.IdentifierTypeGoodreads, "234225", models.IdentifierTypeASIN, "B002V1OF70")
	require.Equal(t, 1, api.suggestionCount())

	api.rejectSuggestion(a.ID, book.ID)
	api.rejectSuggestion(a.ID, book.ID) // saying it twice is the same

	assert.Empty(t, api.suggestedBooks(c.ID))
	assert.Equal(t, 0, api.suggestionCount())
	n, err := db.NewSelect().Model((*models.RejectedSuggestion)(nil)).Count(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, int(n))
}

// The rejection keeps every identifier its identity had, so it still holds
// after the reread that joined the identity together goes.
func TestSuggestions_ARejectionOutlastsTheRereadThatJoinedItsIdentity(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	goodreads := models.ReadThroughIdentifier{Type: models.IdentifierTypeGoodreads, Value: "234225"}
	asin := models.ReadThroughIdentifier{Type: models.IdentifierTypeASIN, Value: "B002V1OF70"}
	a := addUnlinkedCopy(t, db, user, "One", nil, []models.ReadThroughIdentifier{goodreads}, "2020-01-01")
	b := addUnlinkedCopy(t, db, user, "Two", nil, []models.ReadThroughIdentifier{goodreads, asin}, "2021-01-01")
	c := addUnlinkedCopy(t, db, user, "Three", nil, []models.ReadThroughIdentifier{asin}, "2022-01-01")
	book := addBook(t, db, "Dune", nil, models.IdentifierTypeGoodreads, "234225", models.IdentifierTypeASIN, "B002V1OF70")

	api.rejectSuggestion(a.ID, book.ID)
	require.Equal(t, http.StatusOK, api.do(http.MethodDelete, fmt.Sprintf("/read-throughs/%d", b.ID), nil).Code)

	assert.Empty(t, api.suggestedBooks(c.ID))
	assert.Equal(t, 0, api.suggestionCount())
}

// A bare series title could be any volume, so it doesn't make two volumes
// one identity.
func TestSuggestions_ABareSeriesTitleDoesNotJoinTwoVolumes(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	addUnlinkedCopy(t, db, user, "Mistborn: The Final Empire", []string{"Brandon Sanderson"}, nil, "2020-01-01")
	addUnlinkedCopy(t, db, user, "Mistborn", []string{"Brandon Sanderson"}, nil, "2020-02-01")
	addUnlinkedCopy(t, db, user, "Mistborn: The Well of Ascension", []string{"Brandon Sanderson"}, nil, "2020-03-01")
	addBook(t, db, "Mistborn: The Final Empire", []string{"Brandon Sanderson"})
	addBook(t, db, "Mistborn: The Well of Ascension", []string{"Brandon Sanderson"})

	// The bare title could be either volume, so it's an identity of its own.
	assert.Equal(t, 3, api.suggestionCount())
}

func TestSuggestions_RejectRefusesABookOutOfReach(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	reachable := addBook(t, db, "Reachable", nil)
	hidden := addBook(t, db, "Dune", []string{"Frank Herbert"})
	user.LibraryAccess = []*models.UserLibraryAccess{{UserID: user.ID, LibraryID: &reachable.LibraryID}}
	api := newReadingAPI(t, db, user)
	rt := addUnlinkedCopy(t, db, user, "Dune", []string{"Frank Herbert"}, nil, "2020-01-01")

	rec := api.do(http.MethodDelete, fmt.Sprintf("/read-throughs/%d/suggestions/%d", rt.ID, hidden.ID), nil)
	assert.Equal(t, http.StatusForbidden, rec.Code)
}

func TestSuggestions_ADatabaseFailureIs500(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	rt := addUnlinkedCopy(t, db, user, "Dune", []string{"Frank Herbert"}, nil, "2020-01-01")
	book := addBook(t, db, "Dune", []string{"Frank Herbert"})
	_, err := db.ExecContext(context.Background(), "DROP TABLE rejected_suggestions")
	require.NoError(t, err)

	rec := api.do(http.MethodDelete, fmt.Sprintf("/read-throughs/%d/suggestions/%d", rt.ID, book.ID), nil)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Equal(t, http.StatusInternalServerError, api.do(http.MethodGet, "/history/suggestions/count", nil).Code)
	assert.Equal(t, http.StatusInternalServerError, api.do(http.MethodGet, "/history?suggested=true", nil).Code)
}

// A KOReader copy describes the Read-through it holds as the copy says, so
// an import's identity it paired with lives on in KnownAs, which suggests
// Books too.
func TestSuggestions_MatchByAnIdentityTheReadThroughIsKnownAs(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	rt := addUnlinkedCopy(t, db, user, "dune_scan_final", nil, nil, "2026-03-01")
	rt.KnownAs = []models.ReadThroughIdentity{{Title: "Dune", Authors: []string{"Frank Herbert"}, Identifiers: identifier("isbn_13", "9780441013593")}}
	_, err := db.NewUpdate().Model(rt).Column("known_as").WherePK().Exec(context.Background())
	require.NoError(t, err)
	book := addBook(t, db, "Dune: Deluxe Edition", []string{"Frank Herbert"}, "isbn_13", "9780441013593")

	assert.Equal(t, []int{book.ID}, api.suggestedBooks(rt.ID))
	assert.Equal(t, 1, api.suggestionCount())
}

func TestSuggestions_NotThisBookHoldsForAnIdentityTheReadThroughIsKnownAs(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	user := createUser(t, db, "reader", 2)
	api := newReadingAPI(t, db, user)
	rt := addUnlinkedCopy(t, db, user, "dune_scan_final", nil, nil, "2026-03-01")
	rt.KnownAs = []models.ReadThroughIdentity{{Title: "Dune", Authors: []string{"Frank Herbert"}, Identifiers: identifier("isbn_13", "9780441013593")}}
	_, err := db.NewUpdate().Model(rt).Column("known_as").WherePK().Exec(context.Background())
	require.NoError(t, err)
	book := addBook(t, db, "Dune: Deluxe Edition", []string{"Frank Herbert"}, "isbn_13", "9780441013593")
	require.Equal(t, []int{book.ID}, api.suggestedBooks(rt.ID))

	api.rejectSuggestion(rt.ID, book.ID)

	assert.Empty(t, api.suggestedBooks(rt.ID))
	assert.Zero(t, api.suggestionCount())
}
