package worker

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Book takes its details from the File it already takes them from, until
// that File leaves the Book, is deleted, or becomes a supplement. A File
// that arrives later, however old, never takes over.

type metadataFileFixture struct {
	tc          *testContext
	e           *echo.Echo
	libraryPath string
}

func newMetadataFileFixture(t *testing.T, organize bool) *metadataFileFixture {
	t.Helper()
	tc := newTestContext(t)
	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibraryWithOptions([]string{libraryPath}, organize)
	return &metadataFileFixture{tc: tc, e: newBooksServer(t, tc), libraryPath: libraryPath}
}

// addEPUB scans in a Book of its own with one EPUB, so each File added is
// newer than the ones before it, and returns the Book.
func (f *metadataFileFixture) addEPUB(t *testing.T, title, author string) *models.Book {
	t.Helper()
	dir := testgen.CreateSubDir(t, f.libraryPath, "["+author+"] "+title)
	testgen.GenerateEPUB(t, dir, title+".epub", testgen.EPUBOptions{Title: title, Authors: []string{author}})
	require.NoError(t, f.tc.runScan())
	return f.bookTitled(t, title)
}

func (f *metadataFileFixture) bookTitled(t *testing.T, title string) *models.Book {
	t.Helper()
	for _, b := range f.tc.listBooks() {
		if b.Title == title {
			return f.book(t, b.ID)
		}
	}
	require.FailNow(t, "no book titled "+title)
	return nil
}

func (f *metadataFileFixture) book(t *testing.T, id int) *models.Book {
	t.Helper()
	book, err := f.tc.bookService.RetrieveBook(f.tc.ctx, books.RetrieveBookOptions{ID: &id})
	require.NoError(t, err)
	return book
}

func (f *metadataFileFixture) file(t *testing.T, id int) *models.File {
	t.Helper()
	file, err := f.tc.bookService.RetrieveFile(f.tc.ctx, books.RetrieveFileOptions{ID: &id})
	require.NoError(t, err)
	return file
}

func (f *metadataFileFixture) request(t *testing.T, method, path string, body any) {
	t.Helper()
	payload := "{}"
	if body != nil {
		data, err := json.Marshal(body)
		require.NoError(t, err)
		payload = string(data)
	}
	req := httptest.NewRequestWithContext(f.tc.ctx, method, path, strings.NewReader(payload))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	f.e.ServeHTTP(rec, req)
	require.Less(t, rec.Code, 300, "%s %s: %s", method, path, rec.Body.String())
}

func (f *metadataFileFixture) moveFiles(t *testing.T, fromBookID int, targetBookID *int, fileIDs ...int) {
	t.Helper()
	f.request(t, http.MethodPost, "/books/"+strconv.Itoa(fromBookID)+"/move-files",
		books.MoveFilesPayload{FileIDs: fileIDs, TargetBookID: targetBookID})
}

func (f *metadataFileFixture) setRole(t *testing.T, fileID int, role string) {
	t.Helper()
	f.request(t, http.MethodPost, "/books/files/"+strconv.Itoa(fileID), books.UpdateFilePayload{FileRole: &role})
}

// resync runs Rescan book in mode ("scan" for Scan for new metadata,
// "refresh" for Refresh all metadata) and returns the Book after it.
func (f *metadataFileFixture) resync(t *testing.T, bookID int, mode string) *models.Book {
	t.Helper()
	f.request(t, http.MethodPost, "/books/"+strconv.Itoa(bookID)+"/resync", books.ResyncPayload{Mode: mode})
	return f.book(t, bookID)
}

func fileName(file *models.File) string {
	if file.Name == nil {
		return ""
	}
	return *file.Name
}

var resyncModes = []string{books.ResyncModeScan, books.ResyncModeRefresh}

// assertKeepsNewer checks that the Book "Newer" kept its details and its
// folder, and that the File moved in from "Older" kept its own title.
func assertKeepsNewer(t *testing.T, f *metadataFileFixture, book *models.Book, folder string, movedFileID int) {
	t.Helper()
	assert.Equal(t, "Newer", book.Title)
	assert.Equal(t, []string{"Bob Newer"}, authorNames(book))
	assert.Equal(t, folder, book.Filepath)
	assert.DirExists(t, folder)
	assert.Equal(t, "Older", fileName(f.file(t, movedFileID)))
}

func TestBookMetadataFile_MovedOlderFileDoesNotTakeOver(t *testing.T) {
	t.Parallel()
	for _, mode := range resyncModes {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newMetadataFileFixture(t, true)
			older := f.addEPUB(t, "Older", "Alice Older")
			newer := f.addEPUB(t, "Newer", "Bob Newer")
			olderFileID := older.Files[0].ID

			f.moveFiles(t, older.ID, &newer.ID, olderFileID)

			book := f.resync(t, newer.ID, mode)
			assertKeepsNewer(t, f, book, newer.Filepath, olderFileID)
		})
	}
}

// Scan for new metadata across the library reads every File again, the
// moved one included.
func TestBookMetadataFile_MovedOlderFileDoesNotTakeOverOnLibraryScan(t *testing.T) {
	t.Parallel()
	f := newMetadataFileFixture(t, true)
	older := f.addEPUB(t, "Older", "Alice Older")
	newer := f.addEPUB(t, "Newer", "Bob Newer")
	olderFileID := older.Files[0].ID

	f.moveFiles(t, older.ID, &newer.ID, olderFileID)
	require.NoError(t, f.tc.runScanJob(&models.Job{
		Type:       models.JobTypeScan,
		LibraryID:  &newer.LibraryID,
		DataParsed: &models.JobScanData{ScanForNewMetadata: true},
	}))

	assertKeepsNewer(t, f, f.book(t, newer.ID), newer.Filepath, olderFileID)
}

func TestBookMetadataFile_MergedOlderBookDoesNotTakeOver(t *testing.T) {
	t.Parallel()
	for _, mode := range resyncModes {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newMetadataFileFixture(t, true)
			older := f.addEPUB(t, "Older", "Alice Older")
			newer := f.addEPUB(t, "Newer", "Bob Newer")
			olderFileID := older.Files[0].ID

			f.request(t, http.MethodPost, "/books/merge", books.MergeBooksPayload{
				SourceBookIDs: []int{older.ID}, TargetBookID: newer.ID,
			})

			book := f.resync(t, newer.ID, mode)
			assertKeepsNewer(t, f, book, newer.Filepath, olderFileID)
		})
	}
}

// Moving a newer File into an older Book changes nothing, as before.
func TestBookMetadataFile_MovedNewerFileDoesNotTakeOver(t *testing.T) {
	t.Parallel()
	f := newMetadataFileFixture(t, true)
	older := f.addEPUB(t, "Older", "Alice Older")
	newer := f.addEPUB(t, "Newer", "Bob Newer")

	f.moveFiles(t, newer.ID, &older.ID, newer.Files[0].ID)

	for _, mode := range resyncModes {
		book := f.resync(t, older.ID, mode)
		assert.Equal(t, "Older", book.Title, mode)
		assert.Equal(t, []string{"Alice Older"}, authorNames(book), mode)
	}
}

// A File that stops being a supplement doesn't take the role back from the
// File that took over from it.
func TestBookMetadataFile_SupplementMadeMainAgainDoesNotTakeOver(t *testing.T) {
	t.Parallel()
	for _, mode := range resyncModes {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newMetadataFileFixture(t, false)
			older := f.addEPUB(t, "Older", "Alice Older")
			newer := f.addEPUB(t, "Newer", "Bob Newer")
			olderFileID := older.Files[0].ID
			f.moveFiles(t, newer.ID, &older.ID, newer.Files[0].ID)

			f.setRole(t, olderFileID, models.FileRoleSupplement)
			book := f.resync(t, older.ID, books.ResyncModeRefresh)
			require.Equal(t, "Newer", book.Title)

			f.setRole(t, olderFileID, models.FileRoleMain)
			book = f.resync(t, older.ID, mode)
			assert.Equal(t, "Newer", book.Title)
			assert.Equal(t, []string{"Bob Newer"}, authorNames(book))
		})
	}
}

// When the File that supplies a Book's details leaves it, the oldest main
// File left takes over, and keeps the role when an older File then joins.
func TestBookMetadataFile_PassesToOldestRemainingFile(t *testing.T) {
	t.Parallel()
	leaves := map[string]func(t *testing.T, f *metadataFileFixture, book *models.Book, fileID int){
		"moved out": func(t *testing.T, f *metadataFileFixture, book *models.Book, fileID int) {
			f.moveFiles(t, book.ID, nil, fileID)
		},
		"deleted": func(t *testing.T, f *metadataFileFixture, _ *models.Book, fileID int) {
			f.request(t, http.MethodDelete, "/books/files/"+strconv.Itoa(fileID), nil)
		},
		"made a supplement": func(t *testing.T, f *metadataFileFixture, _ *models.Book, fileID int) {
			f.setRole(t, fileID, models.FileRoleSupplement)
		},
	}
	for name, leave := range leaves {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newMetadataFileFixture(t, false)
			wanderer := f.addEPUB(t, "Wanderer", "Wren Wanderer")
			origin := f.addEPUB(t, "Origin", "Olive Origin")
			middle := f.addEPUB(t, "Middle", "Max Middle")
			originFileID := origin.Files[0].ID
			f.moveFiles(t, middle.ID, &origin.ID, middle.Files[0].ID)

			leave(t, f, origin, originFileID)
			book := f.resync(t, origin.ID, books.ResyncModeRefresh)
			require.Equal(t, "Middle", book.Title)

			f.moveFiles(t, wanderer.ID, &origin.ID, wanderer.Files[0].ID)
			for _, mode := range resyncModes {
				book = f.resync(t, origin.ID, mode)
				assert.Equal(t, "Middle", book.Title, mode)
				assert.Equal(t, []string{"Max Middle"}, authorNames(book), mode)
			}
		})
	}
}

// A new Book made by moving a File out takes its details from that File,
// though an older File moves in with it.
func TestBookMetadataFile_NewBookTakesTheFileItWasMadeFrom(t *testing.T) {
	t.Parallel()
	f := newMetadataFileFixture(t, false)
	older := f.addEPUB(t, "Older", "Alice Older")
	newer := f.addEPUB(t, "Newer", "Bob Newer")
	extra := f.addEPUB(t, "Extra", "Eve Extra")
	f.moveFiles(t, older.ID, &extra.ID, older.Files[0].ID)
	f.moveFiles(t, newer.ID, &extra.ID, newer.Files[0].ID)

	f.moveFiles(t, extra.ID, nil, newer.Files[0].ID, older.Files[0].ID)

	var made *models.Book
	for _, b := range f.tc.listBooks() {
		if b.ID != extra.ID && b.ID != older.ID && b.ID != newer.ID {
			made = f.book(t, b.ID)
		}
	}
	require.NotNil(t, made)
	require.Len(t, made.Files, 2)
	for _, mode := range resyncModes {
		book := f.resync(t, made.ID, mode)
		assert.Equal(t, "Newer", book.Title, mode)
		assert.Equal(t, []string{"Bob Newer"}, authorNames(book), mode)
	}
}

// A user's edit to the title stays when an older File moves in.
func TestBookMetadataFile_EditedTitleStays(t *testing.T) {
	t.Parallel()
	f := newMetadataFileFixture(t, true)
	older := f.addEPUB(t, "Older", "Alice Older")
	newer := f.addEPUB(t, "Newer", "Bob Newer")
	title := "My Title"
	f.request(t, http.MethodPost, "/books/"+strconv.Itoa(newer.ID), books.UpdateBookPayload{Title: &title})

	f.moveFiles(t, older.ID, &newer.ID, older.Files[0].ID)

	book := f.resync(t, newer.ID, books.ResyncModeScan)
	assert.Equal(t, "My Title", book.Title)
}

// Combining Files with a newer one first keeps the Book's details with the
// combined File, though an EPUB added between them is older than it.
func TestBookMetadataFile_CombinedFileKeepsTheRole(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	f := newMetadataFileFixture(t, false)
	dir := testgen.CreateSubDir(t, f.libraryPath, "Tidewater")
	partA := testgen.GenerateM4B(t, dir, "A.m4b", testgen.M4BOptions{Title: "Tidewater", Artist: "Tess Tide", Composer: "One Narrator", Duration: 4})
	require.NoError(t, f.tc.runScan())
	testgen.GenerateEPUB(t, dir, "Companion.epub", testgen.EPUBOptions{Title: "Companion", Authors: []string{"Carl Companion"}})
	require.NoError(t, f.tc.runScan())
	// Another narrator keeps the scan from making the two one File.
	partB := testgen.GenerateM4B(t, dir, "B.m4b", testgen.M4BOptions{Title: "Tidewater", Artist: "Tess Tide", Composer: "Other Narrator", Duration: 4})
	require.NoError(t, f.tc.runScan())

	book := f.bookTitled(t, "Tidewater")
	require.Len(t, book.Files, 3)
	byPath := map[string]*models.File{}
	for _, file := range book.Files {
		byPath[file.Filepath] = file
	}
	a, b := byPath[partA], byPath[partB]
	require.NotNil(t, a)
	require.NotNil(t, b)

	f.request(t, http.MethodPost, "/books/"+strconv.Itoa(book.ID)+"/combine-files",
		books.CombineFilesPayload{FileIDs: []int{b.ID, a.ID}})

	for _, mode := range resyncModes {
		got := f.resync(t, book.ID, mode)
		assert.Equal(t, "Tidewater", got.Title, mode)
		assert.Equal(t, []string{"Tess Tide"}, authorNames(got), mode)
	}
}

// A scan moves an audiobook File into its parent folder's Book with
// MoveAudioFileToBook; an older one doesn't take that Book over either.
func TestBookMetadataFile_MoveAudioFileToBookDoesNotTakeOver(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	f := newMetadataFileFixture(t, false)
	olderDir := testgen.CreateSubDir(t, f.libraryPath, "Older")
	testgen.GenerateM4B(t, olderDir, "Older.m4b", testgen.M4BOptions{Title: "Older", Artist: "Alice Older", Duration: 2})
	require.NoError(t, f.tc.runScan())
	newerDir := testgen.CreateSubDir(t, f.libraryPath, "Newer")
	testgen.GenerateM4B(t, newerDir, "Newer.m4b", testgen.M4BOptions{Title: "Newer", Artist: "Bob Newer", Duration: 2})
	require.NoError(t, f.tc.runScan())
	older := f.bookTitled(t, "Older")
	newer := f.bookTitled(t, "Newer")

	deleted, err := f.tc.bookService.MoveAudioFileToBook(f.tc.ctx, older.Files[0].ID, older.ID, newer.ID)
	require.NoError(t, err)
	require.NotNil(t, deleted)

	for _, mode := range resyncModes {
		book := f.resync(t, newer.ID, mode)
		assert.Equal(t, "Newer", book.Title, mode)
		assert.Equal(t, []string{"Bob Newer"}, authorNames(book), mode)
	}
}
