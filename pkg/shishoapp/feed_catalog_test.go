package shishoapp

import (
	"archive/zip"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// entryOf is the first entry of kind for id in resp, or nil.
func entryOf(resp FeedResponse, kind string, id int) *FeedEntry {
	for i := range resp.Entries {
		if resp.Entries[i].Kind == kind && resp.Entries[i].ID == id {
			return &resp.Entries[i]
		}
	}
	return nil
}

// addCatalog fills Library 1 with a Book that names a Series, a Person, a
// Genre, a Tag, and a Publisher, each with an alias, and a File with an
// identifier.
func (f *fixture) addCatalog() {
	f.t.Helper()
	f.addLibrary(1, "Fiction")
	f.addBook(1, 1, "Dune")
	f.exec(`UPDATE books SET description = 'Spice.' WHERE id = 1`)
	f.exec(`INSERT INTO persons (id, library_id, name, sort_name, sort_name_source) VALUES (1, 1, 'Frank Herbert', 'Herbert, Frank', 'file')`)
	f.exec(`INSERT INTO person_aliases (person_id, name, library_id) VALUES (1, 'F. Herbert', 1)`)
	f.exec(`INSERT INTO authors (id, book_id, person_id, sort_order) VALUES (1, 1, 1, 1)`)
	f.exec(`INSERT INTO series (id, library_id, name, name_source, sort_name, sort_name_source, description) VALUES (1, 1, 'Dune Chronicles', 'file', 'Dune Chronicles', 'file', 'Arrakis.')`)
	f.exec(`INSERT INTO series_aliases (series_id, name, library_id) VALUES (1, 'Dune Saga', 1)`)
	f.exec(`INSERT INTO book_series (id, book_id, series_id, series_number, sort_order) VALUES (1, 1, 1, 1, 1)`)
	f.exec(`INSERT INTO genres (id, library_id, name) VALUES (1, 1, 'Science Fiction')`)
	f.exec(`INSERT INTO genre_aliases (genre_id, name, library_id) VALUES (1, 'SF', 1)`)
	f.exec(`INSERT INTO book_genres (id, book_id, genre_id) VALUES (1, 1, 1)`)
	f.exec(`INSERT INTO tags (id, library_id, name) VALUES (1, 1, 'Desert')`)
	f.exec(`INSERT INTO tag_aliases (tag_id, name, library_id) VALUES (1, 'Sand', 1)`)
	f.exec(`INSERT INTO book_tags (id, book_id, tag_id) VALUES (1, 1, 1)`)
	f.exec(`INSERT INTO publishers (id, library_id, name) VALUES (1, 1, 'Chilton')`)
	f.exec(`INSERT INTO publisher_aliases (publisher_id, name, library_id) VALUES (1, 'Chilton Books', 1)`)
	f.exec(`INSERT INTO files (id, library_id, book_id, filepath, file_type, filesize_bytes, publisher_id) VALUES (1, 1, 1, '/dune.epub', 'epub', 1, 1)`)
	f.exec(`INSERT INTO file_identifiers (id, file_id, type, value, source) VALUES (1, 1, 'isbn_13', '9780441013593', 'file')`)
}

func TestFeed_CatalogResourceDocuments(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addCatalog()
	f.addUser()
	credential := f.signIn()

	resp := f.changes(credential, 0, 0)

	book := entryOf(resp, FeedKindBook, 1)
	require.NotNil(t, book)
	require.NotNil(t, book.Book)
	require.NotNil(t, book.Book.Description)
	assert.Equal(t, "Spice.", *book.Book.Description)
	assert.Equal(t, []FeedGenreRef{{GenreID: 1, Name: "Science Fiction"}}, book.Book.Genres)
	assert.Equal(t, []FeedTagRef{{TagID: 1, Name: "Desert"}}, book.Book.Tags)
	require.Len(t, book.Book.Files, 1)
	file := book.Book.Files[0]
	require.NotNil(t, file.Publisher)
	assert.Equal(t, FeedPublisherRef{PublisherID: 1, Name: "Chilton"}, *file.Publisher)
	assert.Equal(t, []FeedIdentifier{{Type: "isbn_13", Value: "9780441013593"}}, file.Identifiers)
	assert.Equal(t, []string{}, file.Pages, "only a CBZ has pages")

	series := entryOf(resp, FeedKindSeries, 1)
	require.NotNil(t, series)
	require.NotNil(t, series.Series)
	assert.Equal(t, 1, series.LibraryID)
	assert.Equal(t, "Dune Chronicles", series.Series.Name)
	require.NotNil(t, series.Series.Description)
	assert.Equal(t, "Arrakis.", *series.Series.Description)
	assert.Equal(t, []string{"Dune Saga"}, series.Series.Aliases)

	person := entryOf(resp, FeedKindPerson, 1)
	require.NotNil(t, person)
	require.NotNil(t, person.Person)
	assert.Equal(t, "Herbert, Frank", person.Person.SortName)
	assert.Equal(t, []string{"F. Herbert"}, person.Person.Aliases)

	genre := entryOf(resp, FeedKindGenre, 1)
	require.NotNil(t, genre)
	require.NotNil(t, genre.Genre)
	assert.Equal(t, FeedGenre{ID: 1, LibraryID: 1, Name: "Science Fiction", Aliases: []string{"SF"}}, *genre.Genre)

	tag := entryOf(resp, FeedKindTag, 1)
	require.NotNil(t, tag)
	require.NotNil(t, tag.Tag)
	assert.Equal(t, FeedTag{ID: 1, LibraryID: 1, Name: "Desert", Aliases: []string{"Sand"}}, *tag.Tag)

	publisher := entryOf(resp, FeedKindPublisher, 1)
	require.NotNil(t, publisher)
	require.NotNil(t, publisher.Publisher)
	assert.Equal(t, FeedPublisher{ID: 1, LibraryID: 1, Name: "Chilton", Aliases: []string{"Chilton Books"}}, *publisher.Publisher)
}

// A CBZ's pages are the archive's images in the order the server reads them
// (ADR 0025): naturally sorted, without ComicInfo.xml or other files.
func TestFeed_CBZCarriesItsPages(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addLibrary(1, "Comics")
	f.addBook(1, 1, "Saga")
	path := filepath.Join(t.TempDir(), "saga.cbz")
	out, err := os.Create(path)
	require.NoError(t, err)
	w := zip.NewWriter(out)
	for _, name := range []string{"ComicInfo.xml", "page10.jpg", "page2.jpg", "page1.jpg", "notes.txt"} {
		entry, err := w.Create(name)
		require.NoError(t, err)
		_, err = entry.Write([]byte("x"))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	require.NoError(t, out.Close())
	f.exec(`INSERT INTO files (id, library_id, book_id, filepath, file_type, filesize_bytes) VALUES (1, 1, 1, ?, 'cbz', 1)`, path)
	f.exec(`INSERT INTO files (id, library_id, book_id, filepath, file_type, filesize_bytes) VALUES (2, 1, 1, '/missing.cbz', 'cbz', 1)`)
	f.addUser()
	credential := f.signIn()

	book := entryOf(f.changes(credential, 0, 0), FeedKindBook, 1)
	require.NotNil(t, book)
	require.Len(t, book.Book.Files, 2)
	assert.Equal(t, []string{"page1.jpg", "page2.jpg", "page10.jpg"}, book.Book.Files[0].Pages)
	assert.Equal(t, []string{}, book.Book.Files[1].Pages, "a CBZ the server can't read has none")
}

// Every feed page says which Library the user opens on, as the web does, so
// a new account starts there; none when it's unset or not theirs to see.
func TestFeed_PageSaysTheDefaultLibrary(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addLibrary(1, "Fiction")
	f.addLibrary(2, "Comics")
	f.addLibrary(3, "Theirs")
	userID := f.addUser(1, 2)
	credential := f.signIn()

	assert.Nil(t, f.changes(credential, 0, 0).DefaultLibraryID, "none set")

	f.exec(`INSERT INTO user_settings (user_id, default_library_id) VALUES (?, 2)`, userID)
	first := f.changes(credential, 0, 0)
	require.NotNil(t, first.DefaultLibraryID)
	assert.Equal(t, 2, *first.DefaultLibraryID)
	assert.Equal(t, 2, *f.changes(credential, first.Cursor, 0).DefaultLibraryID, "answered outside the cursor")

	f.exec(`UPDATE user_settings SET default_library_id = 3 WHERE user_id = ?`, userID)
	assert.Nil(t, f.changes(credential, first.Cursor, 0).DefaultLibraryID, "a Library the user can't access")
}

// writeCBZ writes a CBZ at path holding names, each one byte.
func writeCBZ(t *testing.T, path string, names ...string) {
	t.Helper()
	out, err := os.Create(path)
	require.NoError(t, err)
	w := zip.NewWriter(out)
	for _, name := range names {
		entry, err := w.Create(name)
		require.NoError(t, err)
		_, err = entry.Write([]byte("x"))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	require.NoError(t, out.Close())
}

// An app that asks for each CBZ's pages when it downloads the File asks
// the feed to leave them out, and the feed opens no archives for it.
func TestFeed_LeavesPagesOutWhenAsked(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addLibrary(1, "Comics")
	f.addBook(1, 1, "Saga")
	path := filepath.Join(t.TempDir(), "saga.cbz")
	writeCBZ(t, path, "page1.jpg")
	f.exec(`INSERT INTO files (id, library_id, book_id, filepath, file_type, filesize_bytes, page_count) VALUES (1, 1, 1, ?, 'cbz', 1, 1)`, path)
	f.addUser()
	credential := f.signIn()
	opened := 0
	f.h.openCBZ = func(path string) (*zip.ReadCloser, error) {
		opened++
		return zip.OpenReader(path)
	}

	book := entryOf(f.changesIn(credential, "cursor=0&without_pages=true", 0), FeedKindBook, 1)
	require.NotNil(t, book)
	assert.Equal(t, []string{}, book.Book.Files[0].Pages)
	assert.Equal(t, 1, *book.Book.Files[0].PageCount, "the count still comes")
	assert.Zero(t, opened)
}

// A CBZ's pages, for the app to read the copy it downloads, in the server's
// order (ADR 0025). Another File Type has none, and a File outside the
// user's Libraries is a 404.
func TestPageList(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addLibrary(1, "Comics")
	f.addLibrary(2, "Theirs")
	f.addBook(1, 1, "Saga")
	f.addBook(2, 2, "Hidden")
	path := filepath.Join(t.TempDir(), "saga.cbz")
	writeCBZ(t, path, "ComicInfo.xml", "page10.jpg", "page2.jpg", "page1.jpg")
	f.exec(`INSERT INTO files (id, library_id, book_id, filepath, file_type, filesize_bytes) VALUES (1, 1, 1, ?, 'cbz', 1)`, path)
	pdf := filepath.Join(t.TempDir(), "saga.pdf")
	require.NoError(t, os.WriteFile(pdf, []byte("%PDF-1.4"), 0o600))
	f.exec(`INSERT INTO files (id, library_id, book_id, filepath, file_type, filesize_bytes) VALUES (2, 1, 1, ?, 'pdf', 1)`, pdf)
	f.exec(`INSERT INTO files (id, library_id, book_id, filepath, file_type, filesize_bytes) VALUES (3, 2, 2, ?, 'cbz', 1)`, path)
	f.addUser(1)
	credential := f.signIn()

	list := func(fileID int) (int, PageList) {
		rec := f.do(call{path: fmt.Sprintf("/mobile/files/%d/pages", fileID), credential: credential})
		var body PageList
		if rec.Code == http.StatusOK {
			require.NoError(t, decodeJSON(rec, &body))
		}
		return rec.Code, body
	}
	code, body := list(1)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []string{"page1.jpg", "page2.jpg", "page10.jpg"}, body.Pages)
	code, body = list(2)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []string{}, body.Pages)
	code, _ = list(3)
	assert.Equal(t, http.StatusNotFound, code)
}

// A CBZ's archive is opened with the feed's read done. Opening one can take
// a while on a slow disk, and the server has one database connection, so
// every other request would wait on it meanwhile.
func TestFeed_CBZsAreReadWithTheDatabaseFree(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addLibrary(1, "Comics")
	f.addBook(1, 1, "Saga")
	path := filepath.Join(t.TempDir(), "saga.cbz")
	writeCBZ(t, path, "page1.jpg")
	f.exec(`INSERT INTO files (id, library_id, book_id, filepath, file_type, filesize_bytes) VALUES (1, 1, 1, ?, 'cbz', 1)`, path)
	f.addUser()
	credential := f.signIn()

	var queryErr error
	f.h.openCBZ = func(path string) (*zip.ReadCloser, error) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		var n int
		queryErr = f.db.NewSelect().Table("books").ColumnExpr("COUNT(*)").Scan(ctx, &n)
		return zip.OpenReader(path)
	}
	book := entryOf(f.changes(credential, 0, 0), FeedKindBook, 1)
	require.NotNil(t, book)
	assert.Equal(t, []string{"page1.jpg"}, book.Book.Files[0].Pages)
	assert.NoError(t, queryErr, "another request could use the database while the archive was read")
}

// Reading archives that outlasts the page's budget ends the page at the
// last Book it finished, so every Book sent has its pages, and the next page
// goes on from there.
func TestFeed_SlowCBZReadsEndThePageEarly(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.h.feedBudget = -1
	f.addLibrary(1, "Comics")
	dir := t.TempDir()
	for id := 1; id <= 3; id++ {
		f.addBook(id, 1, fmt.Sprintf("Comic %d", id))
		path := filepath.Join(dir, fmt.Sprintf("%d.cbz", id))
		writeCBZ(t, path, "page1.jpg")
		f.exec(`INSERT INTO files (id, library_id, book_id, filepath, file_type, filesize_bytes) VALUES (?, 1, ?, ?, 'cbz', 1)`, id, id, path)
	}
	f.addUser()
	credential := f.signIn()

	// The first page reads only its first Book's archive, and what it
	// dropped is counted as remaining.
	first := f.changes(credential, 0, 0)
	assert.Equal(t, []string{"library:1"}, summary(first))
	require.NotNil(t, first.Remaining)
	assert.Equal(t, 3, *first.Remaining)

	cursor, sent := int64(0), []string{}
	for range 5 {
		resp := f.changes(credential, cursor, 0)
		for _, entry := range resp.Entries {
			if entry.Book != nil {
				assert.Equal(t, []string{"page1.jpg"}, entry.Book.Files[0].Pages, "book %d", entry.ID)
			}
		}
		sent = append(sent, summary(resp)...)
		cursor = resp.Cursor
		if !resp.HasMore {
			break
		}
	}
	assert.Equal(t, []string{"library:1", "book:1", "book:2", "book:3"}, sent)
}

// A change to a resource moves its own entry, and to a join table or a name
// a Book carries, the Book's (ADR 0023).
func TestFeed_ResourceAndJoinTableChangesMoveTheirRecords(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addCatalog()
	f.addBook(2, 1, "Emma")
	userID := f.addUser()
	credential := f.signIn()

	steps := []struct {
		name  string
		write string
		want  []string
	}{
		{"description", `UPDATE books SET description = 'Melange.' WHERE id = 1`, []string{"book:1"}},
		{"person renamed", `UPDATE persons SET name = 'F. Herbert' WHERE id = 1`, []string{"book:1", "person:1"}},
		{"person alias added", `INSERT INTO person_aliases (id, person_id, name, library_id) VALUES (9, 1, 'Frank H.', 1)`, []string{"person:1"}},
		{"person alias renamed", `UPDATE person_aliases SET name = 'Frank Herbert Jr.' WHERE id = 9`, []string{"person:1"}},
		{"person alias removed", `DELETE FROM person_aliases WHERE id = 9`, []string{"person:1"}},
		{"series described", `UPDATE series SET description = 'Desert planet.' WHERE id = 1`, []string{"series:1"}},
		{"series renamed", `UPDATE series SET name = 'Dune' WHERE id = 1`, []string{"book:1", "series:1"}},
		{"series alias", `INSERT INTO series_aliases (series_id, name, library_id) VALUES (1, 'Arrakis', 1)`, []string{"series:1"}},
		{"genre added", `INSERT INTO book_genres (id, book_id, genre_id) VALUES (2, 2, 1)`, []string{"book:2"}},
		{"genre renamed", `UPDATE genres SET name = 'SF' WHERE id = 1`, []string{"book:1", "book:2", "genre:1"}},
		{"genre alias", `INSERT INTO genre_aliases (genre_id, name, library_id) VALUES (1, 'Sci-Fi', 1)`, []string{"genre:1"}},
		{"genre removed", `DELETE FROM book_genres WHERE id = 2`, []string{"book:2"}},
		{"tag added", `INSERT INTO book_tags (id, book_id, tag_id) VALUES (2, 2, 1)`, []string{"book:2"}},
		{"tag renamed", `UPDATE tags SET name = 'Dunes' WHERE id = 1`, []string{"book:1", "book:2", "tag:1"}},
		{"tag alias", `INSERT INTO tag_aliases (tag_id, name, library_id) VALUES (1, 'Sands', 1)`, []string{"tag:1"}},
		{"tag removed", `DELETE FROM book_tags WHERE id = 2`, []string{"book:2"}},
		{"publisher renamed", `UPDATE publishers SET name = 'Chilton Co.' WHERE id = 1`, []string{"book:1", "publisher:1"}},
		{"publisher alias", `INSERT INTO publisher_aliases (publisher_id, name, library_id) VALUES (1, 'Chilton Company', 1)`, []string{"publisher:1"}},
		{"publisher cleared", `UPDATE files SET publisher_id = NULL WHERE id = 1`, []string{"book:1"}},
		{"identifier added", `INSERT INTO file_identifiers (id, file_id, type, value, source) VALUES (2, 1, 'asin', 'B000', 'file')`, []string{"book:1"}},
		{"identifier changed", `UPDATE file_identifiers SET value = 'B001' WHERE id = 2`, []string{"book:1"}},
		{"identifier removed", `DELETE FROM file_identifiers WHERE id = 2`, []string{"book:1"}},
		{"genre deleted", `DELETE FROM genres WHERE id = 1`, []string{"book:1", "genre:1-"}},
		{"tag deleted", `DELETE FROM tags WHERE id = 1`, []string{"book:1", "tag:1-"}},
		{"publisher deleted", `DELETE FROM publishers WHERE id = 1`, []string{"publisher:1-"}},
		{"new genre", `INSERT INTO genres (id, library_id, name) VALUES (2, 1, 'Romance')`, []string{"genre:2"}},
		{"rated", fmt.Sprintf(`INSERT INTO user_books (user_id, book_id, rating) VALUES (%d, 1, 18)`, userID), []string{"user_book:1"}},
		{"on To Read", fmt.Sprintf(`UPDATE user_books SET to_read_position = 1 WHERE user_id = %d`, userID), []string{"user_book:1"}},
		{"reference", fmt.Sprintf(`UPDATE user_books SET to_read_position = NULL, reference = TRUE WHERE user_id = %d`, userID), []string{"user_book:1"}},
		{"record cleared", fmt.Sprintf(`DELETE FROM user_books WHERE user_id = %d`, userID), []string{"user_book:1-"}},
		{"book deleted", `DELETE FROM books WHERE id = 2`, []string{"book:2-"}},
		{"person deleted", `DELETE FROM persons WHERE id = 1`, []string{"book:1", "person:1-"}},
		{"series deleted", `DELETE FROM series WHERE id = 1`, []string{"book:1", "series:1-"}},
	}
	cursor := f.changes(credential, 0, 0).Cursor
	for _, step := range steps {
		f.exec(step.write)
		resp := f.changes(credential, cursor, 0)
		assert.ElementsMatch(t, step.want, summary(resp), step.name)
		cursor = resp.Cursor
	}
}

func TestFeed_UserBookDocument(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addLibrary(1, "Fiction")
	f.addBook(1, 1, "Dune")
	userID := f.addUser()
	other := f.addOtherUser()
	f.exec(`INSERT INTO user_books (user_id, book_id, rating, to_read_position) VALUES (?, 1, 14, 2), (?, 1, 4, NULL)`, userID, other)
	credential := f.signIn()

	resp := f.changes(credential, 0, 0)
	entry := entryOf(resp, FeedKindUserBook, 1)
	require.NotNil(t, entry)
	require.NotNil(t, entry.UserBook)
	assert.Equal(t, 0, entry.LibraryID)
	rating, position := 14, 2
	assert.Equal(t, FeedUserBook{BookID: 1, Rating: &rating, ToReadPosition: &position}, *entry.UserBook)
	count := 0
	for _, e := range resp.Entries {
		if e.Kind == FeedKindUserBook {
			count++
		}
	}
	assert.Equal(t, 1, count, "another user's record stays theirs")
}

// A List reaches its owner and everyone it's shared with, each with their
// own permission, and nobody else.
func TestFeed_ListsReachTheirOwnerAndShares(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addLibrary(1, "Fiction")
	f.addBook(1, 1, "Dune")
	f.addBook(2, 1, "Emma")
	userID := f.addUser()
	other := f.addOtherUser()
	f.exec(`INSERT INTO lists (id, user_id, name, description, is_ordered, default_sort) VALUES (1, ?, 'Mine', 'Read soon', TRUE, 'manual')`, userID)
	f.exec(`INSERT INTO lists (id, user_id, name, default_sort) VALUES (2, ?, 'Shared', 'added_at_desc'), (3, ?, 'Private', 'added_at_desc')`, other, other)
	f.exec(`INSERT INTO list_books (list_id, book_id, added_at, sort_order) VALUES (1, 2, '2026-01-02 00:00:00', 1), (1, 1, '2026-01-01 00:00:00', 2)`)
	f.exec(`INSERT INTO list_shares (id, list_id, user_id, permission) VALUES (1, 2, ?, 'editor')`, userID)
	credential := f.signIn()

	resp := f.changes(credential, 0, 0)
	assert.Nil(t, entryOf(resp, FeedKindList, 3), "a List not shared with the user stays hidden")
	mine := entryOf(resp, FeedKindList, 1)
	require.NotNil(t, mine)
	require.NotNil(t, mine.List)
	assert.Equal(t, "Mine", mine.List.Name)
	assert.Equal(t, "owner", mine.List.Permission)
	assert.True(t, mine.List.IsOrdered)
	assert.Equal(t, "manual", mine.List.DefaultSort)
	assert.Equal(t, userID, mine.List.Owner.ID)
	require.Len(t, mine.List.Books, 2)
	assert.Equal(t, 2, mine.List.Books[0].BookID, "in sort order")
	shared := entryOf(resp, FeedKindList, 2)
	require.NotNil(t, shared)
	assert.Equal(t, "editor", shared.List.Permission)
	assert.Equal(t, "other", shared.List.Owner.Username)
	assert.ElementsMatch(t, []int{1, 2}, resp.Access.ListIDs)

	steps := []struct {
		name  string
		write string
		want  []string
	}{
		{"renamed", `UPDATE lists SET name = 'Mine!' WHERE id = 1`, []string{"list:1"}},
		{"book added", `INSERT INTO list_books (list_id, book_id) VALUES (2, 1)`, []string{"list:2"}},
		{"reordered", `UPDATE list_books SET sort_order = 3 WHERE list_id = 1 AND book_id = 2`, []string{"list:1"}},
		{"permission", `UPDATE list_shares SET permission = 'viewer' WHERE id = 1`, []string{"list:2"}},
		{"book deleted", `DELETE FROM books WHERE id = 1`, []string{"book:1-", "list:1", "list:2"}},
		{"unseen list", `UPDATE lists SET name = 'Still private' WHERE id = 3`, []string{}},
		{"deleted", `DELETE FROM lists WHERE id = 1`, []string{"list:1-"}},
	}
	cursor := resp.Cursor
	for _, step := range steps {
		f.exec(step.write)
		resp := f.changes(credential, cursor, 0)
		assert.ElementsMatch(t, step.want, summary(resp), step.name)
		cursor = resp.Cursor
	}

	// Unsharing is answered outside the cursor: the List leaves the access.
	f.exec(`DELETE FROM list_shares WHERE id = 1`)
	resp = f.changes(credential, cursor, 0)
	assert.Empty(t, resp.Access.ListIDs)
}

// Every page says which Libraries and Lists the user can see now, so the
// app drops what it lost and fetches what it gained (ADR 0023).
func TestFeed_AccessIsAnsweredOutsideTheCursor(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addLibrary(1, "Mine")
	f.addLibrary(2, "Theirs")
	f.addBook(1, 1, "Dune")
	f.addBook(2, 2, "Emma")
	userID := f.addUser(1)
	credential := f.signIn()

	first := f.changes(credential, 0, 0)
	assert.Equal(t, []int{1}, first.Access.LibraryIDs)

	f.exec(`INSERT INTO user_library_access (user_id, library_id) VALUES (?, 2)`, userID)
	gained := f.changes(credential, first.Cursor, 0)
	assert.Empty(t, gained.Entries, "a Library gained has no entries after the cursor")
	assert.Equal(t, []int{1, 2}, gained.Access.LibraryIDs)

	// The app fetches the Library it gained whole.
	whole := f.changesIn(credential, "library_id=2", 0)
	assert.Equal(t, []string{"library:2", "book:2"}, summary(whole))

	f.exec(`DELETE FROM user_library_access WHERE user_id = ? AND library_id = 1`, userID)
	lost := f.changes(credential, gained.Cursor, 0)
	assert.Equal(t, []int{2}, lost.Access.LibraryIDs)

	// A role with every Library lists every one.
	f.exec(`DELETE FROM user_library_access WHERE user_id = ?`, userID)
	f.exec(`INSERT INTO user_library_access (user_id, library_id) VALUES (?, NULL)`, userID)
	assert.Equal(t, []int{1, 2}, f.changes(credential, lost.Cursor, 0).Access.LibraryIDs)
}

func TestFeed_ScopedFetchNeedsAccess(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addLibrary(1, "Mine")
	f.addLibrary(2, "Theirs")
	userID := f.addUser(1)
	other := f.addOtherUser()
	f.exec(`INSERT INTO lists (id, user_id, name, default_sort) VALUES (1, ?, 'Theirs', 'added_at_desc')`, other)
	credential := f.signIn()

	rec := f.do(call{path: "/mobile/changes?cursor=0&library_id=2", credential: credential})
	assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	rec = f.do(call{path: "/mobile/changes?cursor=0&list_id=1", credential: credential})
	assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())

	f.exec(`INSERT INTO list_shares (list_id, user_id, permission) VALUES (1, ?, 'viewer')`, userID)
	assert.Equal(t, []string{"list:1"}, summary(f.changesIn(credential, "list_id=1", 0)))
}

// A Library's whole fetch pages like the feed, and leaves out deletions and
// the user's own records, which the feed itself carries.
func TestFeed_ScopedFetchPages(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addLibrary(1, "Fiction")
	for id := 1; id <= 3; id++ {
		f.addBook(id, 1, fmt.Sprintf("Book %d", id))
	}
	f.exec(`DELETE FROM books WHERE id = 2`)
	f.exec(`INSERT INTO genres (id, library_id, name) VALUES (1, 1, 'Drama')`)
	userID := f.addUser()
	f.exec(`INSERT INTO user_books (user_id, book_id, rating) VALUES (?, 1, 4)`, userID)
	credential := f.signIn()

	first := f.changesIn(credential, "library_id=1", 2)
	assert.True(t, first.HasMore)
	rest := f.changesIn(credential, fmt.Sprintf("library_id=1&cursor=%d", first.Cursor), 2)
	assert.False(t, rest.HasMore)
	assert.ElementsMatch(t, []string{"library:1", "book:1", "book:3", "genre:1"}, append(summary(first), summary(rest)...))
}

// A Book moved into a Library the user can't access leaves their copy.
func TestFeed_BookMovedOutOfReachLeaves(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addLibrary(1, "Mine")
	f.addLibrary(2, "Theirs")
	f.addBook(1, 1, "Dune")
	f.addUser(1)
	credential := f.signIn()

	cursor := f.changes(credential, 0, 0).Cursor
	f.exec(`UPDATE books SET library_id = 2 WHERE id = 1`)
	resp := f.changes(credential, cursor, 0)
	require.Equal(t, []string{"book_left:1-"}, summary(resp))
	assert.Equal(t, 1, resp.Entries[0].LibraryID, "it names the Library the Book left")
}

// changesIn reads one page of a scoped fetch, query naming the scope and
// any cursor.
func (f *fixture) changesIn(credential, query string, limit int) FeedResponse {
	f.t.Helper()
	path := "/mobile/changes?" + query
	if limit > 0 {
		path += fmt.Sprintf("&limit=%d", limit)
	}
	rec := f.do(call{path: path, credential: credential})
	require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	var resp FeedResponse
	require.NoError(f.t, decodeJSON(rec, &resp))
	return resp
}

// Each Library a Book left keeps its own departure, so a Book moved twice
// between syncs still leaves the first Library's copies.
func TestFeed_BookMovedTwiceLeavesBothLibraries(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addLibrary(1, "First")
	f.addLibrary(2, "Second")
	f.addLibrary(3, "Third")
	f.addBook(1, 1, "Dune")
	f.addUser(1)
	credential := f.signIn()

	cursor := f.changes(credential, 0, 0).Cursor
	f.exec(`UPDATE books SET library_id = 2 WHERE id = 1`)
	f.exec(`UPDATE books SET library_id = 3 WHERE id = 1`)
	resp := f.changes(credential, cursor, 0)
	require.Equal(t, []string{"book_left:1-"}, summary(resp))
	assert.Equal(t, 1, resp.Entries[0].LibraryID)
}

// A List's owner and its managers see who it's shared with, as on the web;
// anyone else it's shared with sees only their own permission.
func TestFeed_ListSharesReachThoseWhoManageThem(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	userID := f.addUser()
	other := f.addOtherUser()
	f.exec(`INSERT INTO lists (id, user_id, name, default_sort) VALUES (1, ?, 'Mine', 'added_at_desc'), (2, ?, 'Theirs', 'added_at_desc'), (3, ?, 'Managed', 'added_at_desc')`, userID, other, other)
	f.exec(`INSERT INTO list_shares (list_id, user_id, permission) VALUES (1, ?, 'viewer'), (2, ?, 'editor'), (3, ?, 'manager')`, other, userID, userID)
	credential := f.signIn()

	resp := f.changes(credential, 0, 0)
	mine := entryOf(resp, FeedKindList, 1)
	require.NotNil(t, mine)
	assert.Equal(t, []FeedListShare{{User: AppUser{ID: other, Username: "other"}, Permission: "viewer"}}, mine.List.Shares)
	theirs := entryOf(resp, FeedKindList, 2)
	require.NotNil(t, theirs)
	assert.Equal(t, []FeedListShare{}, theirs.List.Shares)
	managed := entryOf(resp, FeedKindList, 3)
	require.NotNil(t, managed)
	assert.Equal(t, []FeedListShare{{User: AppUser{ID: userID, Username: "reader"}, Permission: "manager"}}, managed.List.Shares)
}

func TestFeed_ScopedFetchNamesOneScope(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addLibrary(1, "Mine")
	f.addUser()
	credential := f.signIn()
	rec := f.do(call{path: "/mobile/changes?cursor=0&library_id=1&list_id=1", credential: credential})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
}

// A page whose documents take too long to build, as a Library of CBZs on a
// slow disk can, ends early and goes on from there, rather than outlast
// the app's request.
func TestFeed_SlowPageEndsEarly(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.h.feedChunk = 2
	f.h.feedBudget = -1
	f.addLibrary(1, "Fiction")
	for id := 1; id <= 4; id++ {
		f.addBook(id, 1, fmt.Sprintf("Book %d", id))
	}
	f.addUser()
	credential := f.signIn()

	first := f.changes(credential, 0, 0)
	assert.Equal(t, []string{"library:1", "book:1"}, summary(first))
	assert.True(t, first.HasMore)
	second := f.changes(credential, first.Cursor, 0)
	assert.Equal(t, []string{"book:2", "book:3"}, summary(second))
	require.NotNil(t, first.Remaining)
	assert.Equal(t, 3, *first.Remaining, "what remains is counted from where the page ended")
	third := f.changes(credential, second.Cursor, 0)
	assert.Equal(t, []string{"book:4"}, summary(third))
	assert.False(t, third.HasMore)
}

// Each page says how many entries the user can still see after it, so the
// app can show how far a long download has got. Entries of a Library the
// user can't access aren't counted, and a Library's whole fetch says
// nothing.
func TestFeed_PageSaysHowManyEntriesRemain(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addLibrary(1, "Mine")
	f.addLibrary(2, "Theirs")
	for id := 1; id <= 4; id++ {
		f.addBook(id, 1, fmt.Sprintf("Book %d", id))
	}
	f.addBook(5, 2, "Hidden")
	userID := f.addUser(1)
	f.exec(`INSERT INTO user_books (user_id, book_id, rating) VALUES (?, 4, 5)`, userID)
	credential := f.signIn()

	first := f.changes(credential, 0, 2)
	assert.Equal(t, []string{"library:1", "book:1"}, summary(first))
	require.NotNil(t, first.Remaining)
	assert.Equal(t, 4, *first.Remaining, "three Books and the user's own record")

	second := f.changes(credential, first.Cursor, 2)
	require.NotNil(t, second.Remaining)
	assert.Equal(t, 2, *second.Remaining)

	last := f.changes(credential, second.Cursor, 2)
	assert.False(t, last.HasMore)
	require.NotNil(t, last.Remaining)
	assert.Equal(t, 0, *last.Remaining)

	assert.Nil(t, f.changesIn(credential, "library_id=1", 2).Remaining)
}

// A page says which Libraries the user can see have records at or before
// its cursor, which the feed won't send again: only those, when the app
// gains them, need fetching whole. A Library made since arrives in the
// feed.
func TestFeed_AccessSaysWhichLibrariesAreBehindTheCursor(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addLibrary(1, "Old")
	f.addBook(1, 1, "Dune")
	f.addUser()
	credential := f.signIn()

	first := f.changes(credential, 0, 0)
	assert.Empty(t, first.Access.BehindLibraryIDs, "nothing is behind a cursor of 0")

	f.addLibrary(2, "New")
	f.addBook(2, 2, "Emma")
	next := f.changes(credential, first.Cursor, 0)
	assert.Equal(t, []int{1, 2}, next.Access.LibraryIDs)
	assert.Equal(t, []int{1}, next.Access.BehindLibraryIDs)
	assert.ElementsMatch(t, []string{"library:2", "book:2"}, summary(next))
}

// A File carries what the app's file details show, as the web's file
// details dialog does, and a change to any of it moves its Book.
func TestFeed_FileCarriesItsDetails(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addLibrary(1, "Audio")
	f.addBook(1, 1, "Dune")
	f.exec(`INSERT INTO files (id, library_id, book_id, filepath, file_type, filesize_bytes, audiobook_bitrate_bps, audiobook_codec,
		language, abridged, url, reading_direction, file_modified_at, created_at)
		VALUES (1, 1, 1, '/books/Dune/dune.m4b', 'm4b', 1, 64000, 'AAC', 'en', FALSE, 'https://example.com/dune', NULL,
		'2026-02-03 04:05:06', '2026-01-02 03:04:05')`)
	f.addUser()
	credential := f.signIn()

	resp := f.changes(credential, 0, 0)
	book := entryOf(resp, FeedKindBook, 1)
	require.NotNil(t, book)
	file := book.Book.Files[0]
	bitrate, codec, language, url := 64000, "AAC", "en", "https://example.com/dune"
	abridged := false
	modified := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	assert.Equal(t, &bitrate, file.AudiobookBitrateBps)
	assert.Equal(t, &codec, file.AudiobookCodec)
	assert.Equal(t, &language, file.Language)
	assert.Equal(t, &abridged, file.Abridged)
	assert.Equal(t, &url, file.URL)
	assert.Nil(t, file.ReadingDirection)
	assert.Equal(t, "/books/Dune/dune.m4b", file.Filepath)
	assert.Equal(t, &modified, file.FileModifiedAt)
	assert.Equal(t, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), file.CreatedAt)

	cursor := resp.Cursor
	for _, write := range []string{
		`UPDATE files SET audiobook_bitrate_bps = 128000`,
		`UPDATE files SET audiobook_codec = 'ALAC'`,
		`UPDATE files SET language = 'fr'`,
		`UPDATE files SET abridged = TRUE`,
		`UPDATE files SET url = NULL`,
		`UPDATE files SET reading_direction = 'rtl'`,
		`UPDATE files SET file_modified_at = '2026-03-01 00:00:00'`,
	} {
		f.exec(write)
		next := f.changes(credential, cursor, 0)
		assert.Equal(t, []string{"book:1"}, summary(next), write)
		cursor = next.Cursor
	}
}

// A Book carries where the server keeps it, which the app's search index
// holds as the server's does, and moving it sends the Book again.
func TestFeed_BookCarriesItsFilepath(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.addLibrary(1, "Fiction")
	f.addBook(1, 1, "Dune")
	f.addUser()
	credential := f.signIn()

	resp := f.changes(credential, 0, 0)
	book := entryOf(resp, FeedKindBook, 1)
	require.NotNil(t, book)
	assert.Equal(t, "/library/1", book.Book.Filepath)

	f.exec(`UPDATE books SET filepath = '/library/Frank Herbert/Dune' WHERE id = 1`)
	next := f.changes(credential, resp.Cursor, 0)
	assert.Equal(t, []string{"book:1"}, summary(next))
	assert.Equal(t, "/library/Frank Herbert/Dune", entryOf(next, FeedKindBook, 1).Book.Filepath)
}
