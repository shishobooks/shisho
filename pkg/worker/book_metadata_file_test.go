package worker

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
	f := newMetadataFileFixture(t, true)
	older := f.addEPUB(t, "Older", "Alice Older")
	newer := f.addEPUB(t, "Newer", "Bob Newer")
	olderFileID := older.Files[0].ID

	f.moveFiles(t, older.ID, &newer.ID, olderFileID)

	for _, mode := range resyncModes {
		book := f.resync(t, newer.ID, mode)
		assertKeepsNewer(t, f, book, newer.Filepath, olderFileID)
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
	f := newMetadataFileFixture(t, true)
	older := f.addEPUB(t, "Older", "Alice Older")
	newer := f.addEPUB(t, "Newer", "Bob Newer")
	olderFileID := older.Files[0].ID

	f.request(t, http.MethodPost, "/books/merge", books.MergeBooksPayload{
		SourceBookIDs: []int{older.ID}, TargetBookID: newer.ID,
	})

	for _, mode := range resyncModes {
		book := f.resync(t, newer.ID, mode)
		assertKeepsNewer(t, f, book, newer.Filepath, olderFileID)
	}
}

func TestBookMetadataFile_SupplementMadeMainAgainDoesNotTakeOver(t *testing.T) {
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
	for _, mode := range resyncModes {
		book = f.resync(t, older.ID, mode)
		assert.Equal(t, "Newer", book.Title, mode)
		assert.Equal(t, []string{"Bob Newer"}, authorNames(book), mode)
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

func TestBookMetadataFile_MoveAudioFileToBookDoesNotTakeOver(t *testing.T) {
	t.Parallel()
	// MoveAudioFileToBook doesn't look at the File's type, so EPUBs spare
	// the test ffmpeg.
	f := newMetadataFileFixture(t, false)
	older := f.addEPUB(t, "Older", "Alice Older")
	newer := f.addEPUB(t, "Newer", "Bob Newer")

	deleted, err := f.tc.bookService.MoveAudioFileToBook(f.tc.ctx, older.Files[0].ID, older.ID, newer.ID, false)
	require.NoError(t, err)
	require.NotNil(t, deleted)

	for _, mode := range resyncModes {
		book := f.resync(t, newer.ID, mode)
		assert.Equal(t, "Newer", book.Title, mode)
		assert.Equal(t, []string{"Bob Newer"}, authorNames(book), mode)
	}
}

// With Organize on, refreshing an audiobook Book that an older EPUB moved
// into keeps the audiobook's details and folder.
func TestBookMetadataFile_MovedOlderEPUBDoesNotTakeOverAnAudiobook(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	f := newMetadataFileFixture(t, true)
	older := f.addEPUB(t, "Older", "Alice Older")
	newerDir := testgen.CreateSubDir(t, f.libraryPath, "[Bob Newer] Newer")
	testgen.GenerateM4B(t, newerDir, "Newer.m4b", testgen.M4BOptions{Title: "Newer", Artist: "Bob Newer", Duration: 2})
	require.NoError(t, f.tc.runScan())
	newer := f.bookTitled(t, "Newer")
	olderFileID := older.Files[0].ID

	f.moveFiles(t, older.ID, &newer.ID, olderFileID)

	for _, mode := range resyncModes {
		book := f.resync(t, newer.ID, mode)
		assertKeepsNewer(t, f, book, newer.Filepath, olderFileID)
	}
}

// When the File that supplies a Book's details is gone from disk, refreshing
// the Book takes them from the oldest File left, which the refresh scanned
// before it found the other one gone.
func TestBookMetadataFile_RefreshAfterTheSupplyingFileIsGoneFromDisk(t *testing.T) {
	t.Parallel()
	f := newMetadataFileFixture(t, false)
	origin := f.addEPUB(t, "Origin", "Olive Origin")
	middle := f.addEPUB(t, "Middle", "Max Middle")
	last := f.addEPUB(t, "Last", "Lou Last")
	f.moveFiles(t, middle.ID, &origin.ID, middle.Files[0].ID)
	f.moveFiles(t, last.ID, &origin.ID, last.Files[0].ID)
	require.NoError(t, os.Remove(origin.Files[0].Filepath))

	book := f.resync(t, origin.ID, books.ResyncModeRefresh)

	require.Len(t, book.Files, 2)
	assert.Equal(t, "Middle", book.Title)
	assert.Equal(t, []string{"Max Middle"}, authorNames(book))
}

// A Book refresh still reindexes what each File brings, though the Book is
// organized once at the end: an author only another File names is
// searchable.
func TestBookMetadataFile_RefreshIndexesEachFilesNewPeople(t *testing.T) {
	t.Parallel()
	f := newMetadataFileFixture(t, false)
	originDir := testgen.CreateSubDir(t, f.libraryPath, "Origin")
	testgen.GenerateEPUB(t, originDir, "Origin.epub", testgen.EPUBOptions{Title: "Origin"})
	require.NoError(t, f.tc.runScan())
	origin := f.bookTitled(t, "Origin")
	second := f.addEPUB(t, "Second", "Sam Second")
	f.moveFiles(t, second.ID, &origin.ID, second.Files[0].ID)
	moved := f.file(t, second.Files[0].ID)
	testgen.GenerateEPUB(t, filepath.Dir(moved.Filepath), filepath.Base(moved.Filepath),
		testgen.EPUBOptions{Title: "Second", Authors: []string{"Zed Quill"}})

	book := f.resync(t, origin.ID, books.ResyncModeRefresh)

	require.Equal(t, []string{"Zed Quill"}, authorNames(book))
	people, _, err := f.tc.searchService.SearchPeople(f.tc.ctx, book.LibraryID, "Zed Quill", 10, 0)
	require.NoError(t, err)
	assert.Len(t, people, 1)
}

// A scan joins a disc folder that an older Shisho made a Book of with its
// parent's Book. When the disc's File comes first in play order it keeps its
// id and the parent's audiobook File, which supplied the parent's details,
// merges into it. The combined File then joins the parent's Book and
// supplies them, not an EPUB that was added after the audiobook.
func TestBookMetadataFile_DiscFolderJoinKeepsTheAudiobooksRole(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	f := newMetadataFileFixture(t, false)
	bookDir := testgen.CreateSubDir(t, f.libraryPath, "Saga")
	testgen.GenerateM4B(t, bookDir, "Epilogue.m4b", testgen.M4BOptions{Title: "Saga", Artist: "Ann Author", Composer: "Narrator", Duration: 2})
	require.NoError(t, f.tc.runScan())
	testgen.GenerateEPUB(t, bookDir, "Saga.epub", testgen.EPUBOptions{Title: "Saga: The Ebook", Authors: []string{"Eb Author"}})
	require.NoError(t, f.tc.runScan())
	parent := f.bookTitled(t, "Saga")
	require.Len(t, parent.Files, 2)

	// The state an older Shisho left: the disc folder is a Book of its own.
	cd1 := testgen.CreateSubDir(t, bookDir, "CD1")
	p := testgen.GenerateM4B(t, cd1, "Part.m4b", testgen.M4BOptions{Title: "Saga", Artist: "Ann Author", Composer: "Narrator", Duration: 2})
	stat, err := os.Stat(p)
	require.NoError(t, err)
	old := &models.Book{LibraryID: 1, Filepath: cd1, Title: "CD1", TitleSource: models.DataSourceFilepath, SortTitle: "CD1", SortTitleSource: models.DataSourceFilepath, AuthorSource: models.DataSourceFilepath}
	require.NoError(t, f.tc.bookService.CreateBook(f.tc.ctx, old))
	mod := stat.ModTime()
	duration := 2.0
	disc := &models.File{LibraryID: 1, BookID: old.ID, Filepath: p, FileType: models.FileTypeM4B, FileRole: models.FileRoleMain, FilesizeBytes: stat.Size(), FileModifiedAt: &mod, AudiobookDurationSeconds: &duration}
	require.NoError(t, f.tc.bookService.CreateFileWithTracks(f.tc.ctx, disc, []*models.FileTrack{{Filepath: p, FilesizeBytes: stat.Size(), FileModifiedAt: &mod, DurationSeconds: 2}}))

	require.NoError(t, f.tc.runScan())

	allBooks := f.tc.listBooks()
	require.Len(t, allBooks, 1)
	require.Equal(t, parent.ID, allBooks[0].ID)
	files := f.tc.mainAudioFiles()
	require.Len(t, files, 1)
	require.Equal(t, disc.ID, files[0].ID, "the disc's File comes first, so it keeps its id")
	assert.Equal(t, []string{"Part.m4b", "Epilogue.m4b"}, trackNames(files[0]))
	for _, mode := range resyncModes {
		book := f.resync(t, parent.ID, mode)
		assert.Equal(t, "Saga", book.Title, mode)
		assert.Equal(t, []string{"Ann Author"}, authorNames(book), mode)
	}
}

// A File a plugin's file parser reads doesn't replace the details of the
// File that supplies them either: its values are the File's embedded
// metadata, though stored with the plugin's source.
func TestBookMetadataFile_PluginParsedFileDoesNotTakeOver(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)
	installTestPlugin(t, tc, pluginDir, "newmeta-parser", newMetadataParserManifest, newMetadataParserMainJS)
	require.NoError(t, tc.worker.pluginManager.LoadAll(tc.ctx))
	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibraryWithOptions([]string{libraryPath}, false)
	f := &metadataFileFixture{tc: tc, e: newBooksServer(t, tc), libraryPath: libraryPath}
	book := f.addEPUB(t, "Older", "Alice Older")

	require.NoError(t, os.WriteFile(filepath.Join(book.Filepath, "Older.newmeta"), []byte("content"), 0o644))
	require.NoError(t, tc.runScan())
	book = f.book(t, book.ID)
	require.Len(t, book.Files, 2)
	assert.Equal(t, "Older", book.Title)
	assert.Equal(t, []string{"Alice Older"}, authorNames(book))

	book = f.resync(t, book.ID, books.ResyncModeScan)
	assert.Equal(t, "Older", book.Title)
	assert.Equal(t, []string{"Alice Older"}, authorNames(book))
}
