package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/config"
	"github.com/shishobooks/shisho/pkg/joblogs"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/people"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/shishobooks/shisho/pkg/worker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// testContext holds all the dependencies needed for testing the file organizer.
type testContext struct {
	t              *testing.T
	ctx            context.Context
	db             *bun.DB
	worker         *worker.Worker
	bookService    *books.Service
	libraryService *libraries.Service
	personService  *people.Service
	fileOrganizer  *fileOrganizer
}

// newTestContext creates a new test context with an in-memory SQLite database
// and all necessary services initialized.
func newTestContext(t *testing.T) *testContext {
	t.Helper()

	db := testdb.New(t)

	// Create services
	bookService := books.NewService(db, appsettings.NewService(db))
	libraryService := libraries.NewService(db)
	personService := people.NewService(db)

	// Create worker for scanning
	cfg := &config.Config{
		WorkerProcesses:           1,
		SupplementExcludePatterns: []string{".*", ".DS_Store", "Thumbs.db", "desktop.ini"},
	}
	w := worker.New(cfg, db, nil, nil, nil, nil, nil, nil)

	// Create file organizer
	fo := &fileOrganizer{
		db:             db,
		bookService:    bookService,
		libraryService: libraryService,
	}

	// Create context with logger
	ctx := logger.New().WithContext(context.Background())

	tc := &testContext{
		t:              t,
		ctx:            ctx,
		db:             db,
		worker:         w,
		bookService:    bookService,
		libraryService: libraryService,
		personService:  personService,
		fileOrganizer:  fo,
	}

	return tc
}

// createLibraryWithOrganize creates a test library with OrganizeFileStructure enabled.
func (tc *testContext) createLibraryWithOrganize(paths []string) *models.Library {
	tc.t.Helper()

	libraryPaths := make([]*models.LibraryPath, len(paths))
	for i, p := range paths {
		libraryPaths[i] = &models.LibraryPath{
			Filepath: p,
		}
	}

	library := &models.Library{
		Name:                  "Test Library",
		OrganizeFileStructure: true,
		CoverAspectRatio:      "book",
		LibraryPaths:          libraryPaths,
	}

	err := tc.libraryService.CreateLibrary(tc.ctx, library)
	if err != nil {
		tc.t.Fatalf("failed to create library: %v", err)
	}

	return library
}

// runScan executes the scan job for all libraries.
func (tc *testContext) runScan() error {
	log := logger.FromContext(tc.ctx)
	jobLogService := joblogs.NewService(tc.db)
	jobLog := jobLogService.NewJobLogger(tc.ctx, 0, log)
	return tc.worker.ProcessScanJob(tc.ctx, nil, jobLog)
}

// listBooks returns all books in the database with authors loaded.
func (tc *testContext) listBooks() []*models.Book {
	tc.t.Helper()

	allBooks, err := tc.bookService.ListBooks(tc.ctx, books.ListBooksOptions{})
	if err != nil {
		tc.t.Fatalf("failed to list books: %v", err)
	}
	return allBooks
}

// listFiles returns all files in the database.
func (tc *testContext) listFiles() []*models.File {
	tc.t.Helper()

	files, err := tc.bookService.ListFiles(tc.ctx, books.ListFilesOptions{})
	if err != nil {
		tc.t.Fatalf("failed to list files: %v", err)
	}
	return files
}

func TestFileOrganizer_OrganizeBookFiles_AuthorNameChange(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	// Create a temp library directory
	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibraryWithOrganize([]string{libraryPath})

	// Create a book directory with original author name
	originalAuthor := "Original Author"
	bookDir := testgen.CreateSubDir(t, libraryPath, "["+originalAuthor+"] Test Book")

	// Generate an EPUB in the directory
	testgen.GenerateEPUB(t, bookDir, "["+originalAuthor+"] Test Book.epub", testgen.EPUBOptions{
		Title:   "Test Book",
		Authors: []string{originalAuthor},
	})

	// Run initial scan
	err := tc.runScan()
	require.NoError(t, err)

	// Verify initial state
	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	book := allBooks[0]

	require.Len(t, book.Authors, 1)
	require.NotNil(t, book.Authors[0].Person)
	assert.Equal(t, originalAuthor, book.Authors[0].Person.Name)

	originalBookPath := book.Filepath
	assert.Contains(t, originalBookPath, "[Original Author]")
	assert.True(t, testgen.FileExists(originalBookPath), "original book directory should exist")

	files := tc.listFiles()
	require.Len(t, files, 1)
	originalFilePath := files[0].Filepath
	assert.Contains(t, originalFilePath, "[Original Author]")
	assert.True(t, testgen.FileExists(originalFilePath), "original file should exist")

	// Get the person and update their name
	person := book.Authors[0].Person
	newAuthor := "New Author Name"
	person.Name = newAuthor
	err = tc.personService.UpdatePerson(tc.ctx, person, people.UpdatePersonOptions{
		Columns: []string{"name"},
	})
	require.NoError(t, err)

	// Now call OrganizeBookFiles to reorganize
	err = tc.fileOrganizer.OrganizeBookFiles(tc.ctx, book.ID)
	require.NoError(t, err)

	// Verify the folder was renamed
	expectedNewBookDir := filepath.Join(libraryPath, "[New Author Name] Test Book")
	assert.True(t, testgen.FileExists(expectedNewBookDir), "new book directory should exist")
	assert.False(t, testgen.FileExists(originalBookPath), "original book directory should not exist")

	// Verify the file was renamed (filenames don't include author prefix)
	expectedNewFilePath := filepath.Join(expectedNewBookDir, "Test Book.epub")
	assert.True(t, testgen.FileExists(expectedNewFilePath), "new file should exist")
	assert.False(t, testgen.FileExists(originalFilePath), "original file should not exist")

	// Verify database was updated
	updatedBook, err := tc.bookService.RetrieveBook(tc.ctx, books.RetrieveBookOptions{ID: &book.ID})
	require.NoError(t, err)
	assert.Equal(t, expectedNewBookDir, updatedBook.Filepath)

	updatedFiles := tc.listFiles()
	require.Len(t, updatedFiles, 1)
	assert.Equal(t, expectedNewFilePath, updatedFiles[0].Filepath)
}

func TestFileOrganizer_OrganizeBookFiles_DisabledLibrary(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	// Create a temp library directory with OrganizeFileStructure DISABLED
	libraryPath := testgen.TempLibraryDir(t)

	libraryPaths := []*models.LibraryPath{{Filepath: libraryPath}}
	library := &models.Library{
		Name:                  "Test Library",
		OrganizeFileStructure: false, // Disabled
		CoverAspectRatio:      "book",
		LibraryPaths:          libraryPaths,
	}
	err := tc.libraryService.CreateLibrary(tc.ctx, library)
	require.NoError(t, err)

	// Create a book directory
	bookDir := testgen.CreateSubDir(t, libraryPath, "[Original Author] Test Book")
	testgen.GenerateEPUB(t, bookDir, "[Original Author] Test Book.epub", testgen.EPUBOptions{
		Title:   "Test Book",
		Authors: []string{"Original Author"},
	})

	// Run initial scan
	err = tc.runScan()
	require.NoError(t, err)

	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	book := allBooks[0]
	originalBookPath := book.Filepath

	files := tc.listFiles()
	require.Len(t, files, 1)
	originalFilePath := files[0].Filepath

	// Update person name
	person := book.Authors[0].Person
	person.Name = "New Author Name"
	err = tc.personService.UpdatePerson(tc.ctx, person, people.UpdatePersonOptions{
		Columns: []string{"name"},
	})
	require.NoError(t, err)

	// Call OrganizeBookFiles - should not reorganize because library has it disabled
	err = tc.fileOrganizer.OrganizeBookFiles(tc.ctx, book.ID)
	require.NoError(t, err)

	// Verify files were NOT renamed (because OrganizeFileStructure is disabled)
	assert.True(t, testgen.FileExists(originalBookPath), "original book directory should still exist")
	assert.True(t, testgen.FileExists(originalFilePath), "original file should still exist")

	// New paths should not exist
	expectedNewBookDir := filepath.Join(libraryPath, "[New Author Name] Test Book")
	assert.False(t, testgen.FileExists(expectedNewBookDir), "new book directory should not exist")
}

func TestFileOrganizer_RenameNarratedFile_NarratorNameChange(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	// Create a temp library directory
	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibraryWithOrganize([]string{libraryPath})

	// Create a book directory with author and narrator
	originalAuthor := "Test Author"
	originalNarrator := "Original Narrator"
	bookDir := testgen.CreateSubDir(t, libraryPath, "["+originalAuthor+"] Audiobook Title")

	// Generate an M4B with narrator
	testgen.GenerateM4B(t, bookDir, "["+originalAuthor+"] Audiobook Title {"+originalNarrator+"}.m4b", testgen.M4BOptions{
		Title:    "Audiobook Title",
		Artist:   originalAuthor,
		Composer: originalNarrator, // Narrator is stored in Composer field
	})

	// Run initial scan
	err := tc.runScan()
	require.NoError(t, err)

	// Verify initial state
	files := tc.listFiles()
	require.Len(t, files, 1)
	file := files[0]

	require.Len(t, file.Narrators, 1)
	require.NotNil(t, file.Narrators[0].Person)
	assert.Equal(t, originalNarrator, file.Narrators[0].Person.Name)

	originalFilePath := file.Filepath
	assert.Contains(t, originalFilePath, "{Original Narrator}")
	assert.True(t, testgen.FileExists(originalFilePath), "original file should exist")

	// Update the narrator's name
	narratorPerson := file.Narrators[0].Person
	newNarrator := "New Narrator Name"
	narratorPerson.Name = newNarrator
	err = tc.personService.UpdatePerson(tc.ctx, narratorPerson, people.UpdatePersonOptions{
		Columns: []string{"name"},
	})
	require.NoError(t, err)

	// Call RenameNarratedFile to rename the file
	newPath, err := tc.fileOrganizer.RenameNarratedFile(tc.ctx, file.ID)
	require.NoError(t, err)

	// Verify the file was renamed
	assert.Contains(t, newPath, "{New Narrator Name}")
	assert.True(t, testgen.FileExists(newPath), "new file should exist")
	assert.False(t, testgen.FileExists(originalFilePath), "original file should not exist")

	// Verify database was updated
	updatedFile, err := tc.bookService.RetrieveFile(tc.ctx, books.RetrieveFileOptions{ID: &file.ID})
	require.NoError(t, err)
	assert.Equal(t, newPath, updatedFile.Filepath)
}

func TestFileOrganizer_GetLibraryOrganizeSetting(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	// Create library with OrganizeFileStructure enabled
	libraryPath := testgen.TempLibraryDir(t)
	library := tc.createLibraryWithOrganize([]string{libraryPath})

	enabled, err := tc.fileOrganizer.GetLibraryOrganizeSetting(tc.ctx, library.ID)
	require.NoError(t, err)
	assert.True(t, enabled)

	// Create another library with OrganizeFileStructure disabled
	libraryPath2 := testgen.TempLibraryDir(t)
	libraryPaths := []*models.LibraryPath{{Filepath: libraryPath2}}
	library2 := &models.Library{
		Name:                  "Disabled Library",
		OrganizeFileStructure: false,
		CoverAspectRatio:      "book",
		LibraryPaths:          libraryPaths,
	}
	err = tc.libraryService.CreateLibrary(tc.ctx, library2)
	require.NoError(t, err)

	enabled2, err := tc.fileOrganizer.GetLibraryOrganizeSetting(tc.ctx, library2.ID)
	require.NoError(t, err)
	assert.False(t, enabled2)
}

func TestFileOrganizer_OrganizeBookFiles_CoverImageFilenameUpdated(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	// Create a temp library directory
	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibraryWithOrganize([]string{libraryPath})

	// Create a book directory with original author name
	originalAuthor := "Original Author"
	bookDir := testgen.CreateSubDir(t, libraryPath, "["+originalAuthor+"] Test Book With Cover")

	// Generate an EPUB with a cover in the directory
	testgen.GenerateEPUB(t, bookDir, "["+originalAuthor+"] Test Book With Cover.epub", testgen.EPUBOptions{
		Title:    "Test Book With Cover",
		Authors:  []string{originalAuthor},
		HasCover: true,
	})

	// Run initial scan
	err := tc.runScan()
	require.NoError(t, err)

	// Verify initial state - file should have a cover
	files := tc.listFiles()
	require.Len(t, files, 1)
	file := files[0]

	// Verify cover was extracted
	require.NotNil(t, file.CoverImageFilename, "CoverImageFilename should be set after scan")
	originalCoverPath := *file.CoverImageFilename
	// Cover filename is based on file name, which doesn't include author prefix
	assert.Contains(t, originalCoverPath, "Test Book With Cover", "original cover path should contain title")

	// Verify the cover file exists on disk
	originalCoverFullPath := filepath.Join(bookDir, originalCoverPath)
	assert.True(t, testgen.FileExists(originalCoverFullPath), "original cover file should exist at %s", originalCoverFullPath)

	// Get the book and update the author's name
	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	book := allBooks[0]

	require.Len(t, book.Authors, 1)
	person := book.Authors[0].Person
	newAuthor := "New Author Name"
	person.Name = newAuthor
	err = tc.personService.UpdatePerson(tc.ctx, person, people.UpdatePersonOptions{
		Columns: []string{"name"},
	})
	require.NoError(t, err)

	// Call OrganizeBookFiles to reorganize
	err = tc.fileOrganizer.OrganizeBookFiles(tc.ctx, book.ID)
	require.NoError(t, err)

	// Verify the file was renamed (filenames don't include author prefix)
	expectedNewBookDir := filepath.Join(libraryPath, "[New Author Name] Test Book With Cover")
	expectedNewFilePath := filepath.Join(expectedNewBookDir, "Test Book With Cover.epub")
	assert.True(t, testgen.FileExists(expectedNewFilePath), "new file should exist at %s", expectedNewFilePath)

	// Verify the cover file was renamed on disk (cover filename follows file name, without author prefix)
	expectedNewCoverFilename := "Test Book With Cover.epub.cover.png"
	expectedNewCoverFullPath := filepath.Join(expectedNewBookDir, expectedNewCoverFilename)
	assert.True(t, testgen.FileExists(expectedNewCoverFullPath), "new cover file should exist at %s", expectedNewCoverFullPath)

	// THIS IS THE BUG: CoverImageFilename in database should be updated to match the new filename
	updatedFile, err := tc.bookService.RetrieveFile(tc.ctx, books.RetrieveFileOptions{ID: &file.ID})
	require.NoError(t, err)

	require.NotNil(t, updatedFile.CoverImageFilename, "CoverImageFilename should still be set")
	assert.Equal(t, expectedNewCoverFilename, *updatedFile.CoverImageFilename,
		"CoverImageFilename should be updated to match the new filename")
}

// scanNarratedFile scans one M4B and renames its narrator, so the next
// RenameNarratedFile call moves it to a "{New Narrator}" name.
func (tc *testContext) scanNarratedFile() *models.File {
	tc.t.Helper()
	libraryPath := testgen.TempLibraryDir(tc.t)
	tc.createLibraryWithOrganize([]string{libraryPath})
	bookDir := testgen.CreateSubDir(tc.t, libraryPath, "[Test Author] Audiobook Title")
	testgen.GenerateM4B(tc.t, bookDir, "[Test Author] Audiobook Title {Old Narrator}.m4b", testgen.M4BOptions{
		Title:    "Audiobook Title",
		Artist:   "Test Author",
		Composer: "Old Narrator",
	})
	require.NoError(tc.t, tc.runScan())

	files := tc.listFiles()
	require.Len(tc.t, files, 1)
	narrator := files[0].Narrators[0].Person
	narrator.Name = "New Narrator"
	require.NoError(tc.t, tc.personService.UpdatePerson(tc.ctx, narrator, people.UpdatePersonOptions{Columns: []string{"name"}}))
	return files[0]
}

func TestFileOrganizer_RenameNarratedFile_SkipsPathClaimedByAnotherFile(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	file := tc.scanNarratedFile()

	dir := filepath.Dir(file.Filepath)
	claimed := filepath.Join(dir, "Audiobook Title {New Narrator}.m4b")
	_, err := tc.db.ExecContext(tc.ctx, `INSERT INTO files (library_id, book_id, filepath, file_type, file_role)
		VALUES (?, ?, ?, 'm4b', 'supplement')`, file.LibraryID, file.BookID, claimed)
	require.NoError(t, err)

	newPath, err := tc.fileOrganizer.RenameNarratedFile(tc.ctx, file.ID)
	require.NoError(t, err)

	assert.Equal(t, filepath.Join(dir, "Audiobook Title {New Narrator} (1).m4b"), newPath)
	assert.True(t, testgen.FileExists(newPath))
	updated, err := tc.bookService.RetrieveFile(tc.ctx, books.RetrieveFileOptions{ID: &file.ID})
	require.NoError(t, err)
	assert.Equal(t, newPath, updated.Filepath)
}

func TestFileOrganizer_RenameNarratedFile_UndoesRenameWhenDatabaseUpdateFails(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	file := tc.scanNarratedFile()

	_, err := tc.db.ExecContext(tc.ctx, `CREATE TRIGGER fail_filepath_update BEFORE UPDATE OF filepath ON files
		BEGIN SELECT RAISE(ABORT, 'forced filepath update failure'); END`)
	require.NoError(t, err)

	path, err := tc.fileOrganizer.RenameNarratedFile(tc.ctx, file.ID)
	require.Error(t, err)
	assert.Equal(t, file.Filepath, path)

	assert.True(t, testgen.FileExists(file.Filepath), "the file is moved back")
	assert.False(t, testgen.FileExists(filepath.Join(filepath.Dir(file.Filepath), "Audiobook Title {New Narrator}.m4b")))
	updated, err := tc.bookService.RetrieveFile(tc.ctx, books.RetrieveFileOptions{ID: &file.ID})
	require.NoError(t, err)
	assert.Equal(t, file.Filepath, updated.Filepath)
}

// insertNarratedMP3 stores, without a scan, an MP3 File of the given Track
// names in an organized Book folder, narrated by "New Narrator".
func (tc *testContext) insertNarratedMP3(trackNames ...string) *models.File {
	tc.t.Helper()
	libraryPath := testgen.TempLibraryDir(tc.t)
	library := tc.createLibraryWithOrganize([]string{libraryPath})
	bookDir := testgen.CreateSubDir(tc.t, libraryPath, "[Test Author] Audiobook Title")

	book := &models.Book{
		LibraryID: library.ID, Title: "Audiobook Title", TitleSource: models.DataSourceFilepath,
		SortTitle: "Audiobook Title", SortTitleSource: models.DataSourceFilepath,
		AuthorSource: models.DataSourceFilepath, Filepath: bookDir,
	}
	_, err := tc.db.NewInsert().Model(book).Exec(tc.ctx)
	require.NoError(tc.t, err)

	paths := make([]string, 0, len(trackNames))
	for _, name := range trackNames {
		path := filepath.Join(bookDir, name)
		require.NoError(tc.t, os.WriteFile(path, []byte("mp3"), 0o644))
		paths = append(paths, path)
	}
	file := &models.File{
		LibraryID: library.ID, BookID: book.ID, FileType: models.FileTypeMP3, FileRole: models.FileRoleMain,
		Filepath: paths[0], FilesizeBytes: int64(3 * len(paths)),
	}
	_, err = tc.db.NewInsert().Model(file).Exec(tc.ctx)
	require.NoError(tc.t, err)
	tracks := make([]*models.FileTrack, 0, len(paths))
	for i, path := range paths {
		tracks = append(tracks, &models.FileTrack{LibraryID: library.ID, FileID: file.ID, SortOrder: i + 1, Filepath: path, FilesizeBytes: 3, DurationSeconds: 60})
	}
	_, err = tc.db.NewInsert().Model(&tracks).Exec(tc.ctx)
	require.NoError(tc.t, err)

	narrator := &models.Person{LibraryID: library.ID, Name: "New Narrator", SortName: "Narrator, New"}
	_, err = tc.db.NewInsert().Model(narrator).Exec(tc.ctx)
	require.NoError(tc.t, err)
	_, err = tc.db.NewInsert().Model(&models.Narrator{FileID: file.ID, PersonID: narrator.ID, SortOrder: 1}).Exec(tc.ctx)
	require.NoError(tc.t, err)
	return file
}

func TestFileOrganizer_RenameNarratedFile_RenamesAnMP3(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	file := tc.insertNarratedMP3("Audiobook Title {Old Narrator}.mp3")

	newPath, err := tc.fileOrganizer.RenameNarratedFile(tc.ctx, file.ID)
	require.NoError(t, err)

	assert.Equal(t, filepath.Join(filepath.Dir(file.Filepath), "Audiobook Title {New Narrator}.mp3"), newPath)
	assert.True(t, testgen.FileExists(newPath))
}

// A File of several Tracks renames every Track to its numbered name with the
// new narrator, never its first Track alone.
func TestFileOrganizer_RenameNarratedFile_RenamesEveryTrackOfAMultiTrackFile(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	file := tc.insertNarratedMP3("01.mp3", "02.mp3")
	dir := filepath.Dir(file.Filepath)

	path, err := tc.fileOrganizer.RenameNarratedFile(tc.ctx, file.ID)
	require.NoError(t, err)

	want := []string{
		filepath.Join(dir, "Audiobook Title {New Narrator} - 01.mp3"),
		filepath.Join(dir, "Audiobook Title {New Narrator} - 02.mp3"),
	}
	assert.Equal(t, want[0], path)
	updated, err := tc.bookService.RetrieveFile(tc.ctx, books.RetrieveFileOptions{ID: &file.ID})
	require.NoError(t, err)
	assert.Equal(t, want[0], updated.Filepath)
	assert.Equal(t, want, models.TrackPaths(updated.Tracks))
	for _, p := range want {
		assert.True(t, testgen.FileExists(p))
	}
}
