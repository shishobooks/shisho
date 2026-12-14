package worker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCleanupOrphanedFiles_PartialOrphan(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	// Create library with temp path
	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})

	// Create a book dir with 2 EPUB files
	bookDir := testgen.CreateSubDir(t, libraryPath, "[Author] Two Files")
	testgen.GenerateEPUB(t, bookDir, "keep.epub", testgen.EPUBOptions{
		Title:   "Two Files",
		Authors: []string{"Author"},
	})
	testgen.GenerateEPUB(t, bookDir, "remove.epub", testgen.EPUBOptions{
		Title:   "Two Files",
		Authors: []string{"Author"},
	})

	// Run initial scan
	err := tc.runScan()
	require.NoError(t, err)

	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	files := tc.listFiles()
	require.Len(t, files, 2)

	// Identify which file to orphan
	var keepFile, removeFile *models.File
	for _, f := range files {
		if filepath.Base(f.Filepath) == "keep.epub" {
			keepFile = f
		} else {
			removeFile = f
		}
	}
	require.NotNil(t, keepFile)
	require.NotNil(t, removeFile)

	// Build existingFiles (what ListFilesForLibrary returns — main files)
	existingFiles, err := tc.bookService.ListFilesForLibrary(tc.ctx, 1)
	require.NoError(t, err)
	require.Len(t, existingFiles, 2)

	// Build scannedPaths — only include the file we're keeping (simulates remove.epub being deleted from disk)
	scannedPaths := map[string]struct{}{
		keepFile.Filepath: {},
	}

	// Get library for the method call
	library, err := tc.libraryService.RetrieveLibrary(tc.ctx, libraries.RetrieveLibraryOptions{ID: intPtr(1)})
	require.NoError(t, err)

	// Run orphan cleanup
	log := logger.FromContext(tc.ctx)
	jobLog := tc.jobLogService.NewJobLogger(tc.ctx, 0, log)
	tc.worker.cleanupOrphanedFiles(tc.ctx, existingFiles, scannedPaths, library, jobLog)

	// Verify: removed file is gone, kept file remains
	remainingFiles := tc.listFiles()
	require.Len(t, remainingFiles, 1)
	assert.Equal(t, keepFile.ID, remainingFiles[0].ID)

	// Verify: book still exists
	remainingBooks := tc.listBooks()
	require.Len(t, remainingBooks, 1)
}

func TestCleanupOrphanedFiles_FullOrphan_NoSupplements(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})

	bookDir := testgen.CreateSubDir(t, libraryPath, "[Author] Single File")
	testgen.GenerateEPUB(t, bookDir, "only.epub", testgen.EPUBOptions{
		Title:   "Single File",
		Authors: []string{"Author"},
	})

	err := tc.runScan()
	require.NoError(t, err)
	require.Len(t, tc.listBooks(), 1)
	require.Len(t, tc.listFiles(), 1)

	existingFiles, err := tc.bookService.ListFilesForLibrary(tc.ctx, 1)
	require.NoError(t, err)

	// No files in scannedPaths = all orphaned
	scannedPaths := map[string]struct{}{}

	library, err := tc.libraryService.RetrieveLibrary(tc.ctx, libraries.RetrieveLibraryOptions{ID: intPtr(1)})
	require.NoError(t, err)

	log := logger.FromContext(tc.ctx)
	jobLog := tc.jobLogService.NewJobLogger(tc.ctx, 0, log)
	tc.worker.cleanupOrphanedFiles(tc.ctx, existingFiles, scannedPaths, library, jobLog)

	// Book and file should both be deleted
	assert.Empty(t, tc.listBooks())
	assert.Empty(t, tc.listFiles())
}

func TestCleanupOrphanedFiles_FullOrphan_PromotesSupplement(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})

	bookDir := testgen.CreateSubDir(t, libraryPath, "[Author] With Supplement")
	testgen.GenerateEPUB(t, bookDir, "main.epub", testgen.EPUBOptions{
		Title:   "With Supplement",
		Authors: []string{"Author"},
	})

	err := tc.runScan()
	require.NoError(t, err)
	require.Len(t, tc.listBooks(), 1)

	allBooks := tc.listBooks()
	bookID := allBooks[0].ID

	// Manually add a supplement file in the DB (a CBZ supplement that can be
	// promoted). It is on disk, so supplement cleanup keeps it.
	supplementPath := filepath.Join(bookDir, "supplement.cbz")
	require.NoError(t, os.WriteFile(supplementPath, []byte("cbz"), 0o644))
	supplement := &models.File{
		LibraryID:     1,
		BookID:        bookID,
		Filepath:      supplementPath,
		FileType:      models.FileTypeCBZ,
		FileRole:      models.FileRoleSupplement,
		FilesizeBytes: 100,
	}
	err = tc.bookService.CreateFile(tc.ctx, supplement)
	require.NoError(t, err)

	existingFiles, err := tc.bookService.ListFilesForLibrary(tc.ctx, 1)
	require.NoError(t, err)
	require.Len(t, existingFiles, 1, "only main files are returned")

	// No main files in scannedPaths = all main files orphaned
	scannedPaths := map[string]struct{}{}

	library, err := tc.libraryService.RetrieveLibrary(tc.ctx, libraries.RetrieveLibraryOptions{ID: intPtr(1)})
	require.NoError(t, err)

	log := logger.FromContext(tc.ctx)
	jobLog := tc.jobLogService.NewJobLogger(tc.ctx, 0, log)
	tc.worker.cleanupOrphanedFiles(tc.ctx, existingFiles, scannedPaths, library, jobLog)

	// Book should still exist
	remainingBooks := tc.listBooks()
	require.Len(t, remainingBooks, 1)

	// Main file should be deleted, supplement should remain and be promoted
	remainingFiles := tc.listFiles()
	require.Len(t, remainingFiles, 1)
	assert.Equal(t, supplement.ID, remainingFiles[0].ID)
	assert.Equal(t, models.FileRoleMain, remainingFiles[0].FileRole)
}

func TestCleanupOrphanedFiles_NoOrphans(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})

	bookDir := testgen.CreateSubDir(t, libraryPath, "[Author] Healthy Book")
	testgen.GenerateEPUB(t, bookDir, "file.epub", testgen.EPUBOptions{
		Title:   "Healthy Book",
		Authors: []string{"Author"},
	})

	err := tc.runScan()
	require.NoError(t, err)

	existingFiles, err := tc.bookService.ListFilesForLibrary(tc.ctx, 1)
	require.NoError(t, err)

	// All files are in scannedPaths — no orphans
	scannedPaths := make(map[string]struct{})
	for _, f := range existingFiles {
		scannedPaths[f.Filepath] = struct{}{}
	}

	library, err := tc.libraryService.RetrieveLibrary(tc.ctx, libraries.RetrieveLibraryOptions{ID: intPtr(1)})
	require.NoError(t, err)

	log := logger.FromContext(tc.ctx)
	jobLog := tc.jobLogService.NewJobLogger(tc.ctx, 0, log)
	tc.worker.cleanupOrphanedFiles(tc.ctx, existingFiles, scannedPaths, library, jobLog)

	// Everything should remain unchanged
	assert.Len(t, tc.listBooks(), 1)
	assert.Len(t, tc.listFiles(), 1)
}

func TestCleanupOrphanedFiles_FullOrphan_NewMainFileAddedDuringScan(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})

	bookDir := testgen.CreateSubDir(t, libraryPath, "[Author] Replaced File")
	testgen.GenerateEPUB(t, bookDir, "original.epub", testgen.EPUBOptions{
		Title:   "Replaced File",
		Authors: []string{"Author"},
	})

	err := tc.runScan()
	require.NoError(t, err)
	require.Len(t, tc.listBooks(), 1)
	require.Len(t, tc.listFiles(), 1)

	allBooks := tc.listBooks()
	bookID := allBooks[0].ID

	// Snapshot existingFiles BEFORE the parallel scan adds a new file.
	// This simulates the pre-scan ListFilesForLibrary call.
	existingFiles, err := tc.bookService.ListFilesForLibrary(tc.ctx, 1)
	require.NoError(t, err)
	require.Len(t, existingFiles, 1)

	// Simulate what the parallel scan does: add a new main file to the same book.
	// In production, this happens when a user replaces original.epub with replacement.epub on disk.
	newFile := &models.File{
		LibraryID:     1,
		BookID:        bookID,
		Filepath:      filepath.Join(bookDir, "replacement.epub"),
		FileType:      models.FileTypeEPUB,
		FileRole:      models.FileRoleMain,
		FilesizeBytes: 200,
	}
	err = tc.bookService.CreateFile(tc.ctx, newFile)
	require.NoError(t, err)

	// Original file is NOT in scannedPaths (deleted from disk).
	// replacement.epub IS on disk but was not in existingFiles (added during scan).
	scannedPaths := map[string]struct{}{
		newFile.Filepath: {},
	}

	library, err := tc.libraryService.RetrieveLibrary(tc.ctx, libraries.RetrieveLibraryOptions{ID: intPtr(1)})
	require.NoError(t, err)

	log := logger.FromContext(tc.ctx)
	jobLog := tc.jobLogService.NewJobLogger(tc.ctx, 0, log)
	tc.worker.cleanupOrphanedFiles(tc.ctx, existingFiles, scannedPaths, library, jobLog)

	// Book should survive — it gained a new main file during the scan
	remainingBooks := tc.listBooks()
	require.Len(t, remainingBooks, 1)

	// Original file deleted, new file remains
	remainingFiles := tc.listFiles()
	require.Len(t, remainingFiles, 1)
	assert.Equal(t, newFile.ID, remainingFiles[0].ID)
	assert.Equal(t, models.FileRoleMain, remainingFiles[0].FileRole)
}

func TestCleanupOrphanedFiles_MissingBookRow(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})

	// Create a book directory with one EPUB (so we get a book, file, and author)
	bookDir := testgen.CreateSubDir(t, libraryPath, "[Author] Ghost Book")
	testgen.GenerateEPUB(t, bookDir, "ghost.epub", testgen.EPUBOptions{
		Title:   "Ghost Book",
		Authors: []string{"Author"},
	})

	// Run initial scan to populate book, file, author rows
	err := tc.runScan()
	require.NoError(t, err)

	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	bookID := allBooks[0].ID

	files := tc.listFiles()
	require.Len(t, files, 1)
	fileID := files[0].ID

	// Verify authors exist for this book
	var authorCount int64
	authorCount, err = tc.db.NewSelect().TableExpr("authors").Where("book_id = ?", bookID).Count(tc.ctx)
	require.NoError(t, err)
	require.Positive(t, authorCount, "book should have authors after scan")

	// Simulate the orphaned state: delete the book row WITHOUT cascade
	// (FK off prevents cascade from firing, leaving file and author rows orphaned)
	_, err = tc.db.Exec("PRAGMA foreign_keys = OFF")
	require.NoError(t, err)
	_, err = tc.db.NewDelete().Model((*models.Book)(nil)).Where("id = ?", bookID).Exec(tc.ctx)
	require.NoError(t, err)
	_, err = tc.db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)

	// Verify the orphaned state: file still exists, book is gone
	remainingFiles := tc.listFiles()
	require.Len(t, remainingFiles, 1, "file should remain after non-cascading book delete")
	remainingBooks := tc.listBooks()
	require.Empty(t, remainingBooks, "book should be gone")

	// Build existingFiles from the orphaned file row
	existingFiles := []*models.File{remainingFiles[0]}

	// No files in scannedPaths = all orphaned (simulates file deleted from disk)
	scannedPaths := map[string]struct{}{}

	library, err := tc.libraryService.RetrieveLibrary(tc.ctx, libraries.RetrieveLibraryOptions{ID: intPtr(1)})
	require.NoError(t, err)

	log := logger.FromContext(tc.ctx)
	jobLog := tc.jobLogService.NewJobLogger(tc.ctx, 0, log)
	tc.worker.cleanupOrphanedFiles(tc.ctx, existingFiles, scannedPaths, library, jobLog)

	// Assert: orphaned file row should be deleted
	afterFiles := tc.listFiles()
	assert.Empty(t, afterFiles, "orphaned file row should be deleted when parent book is missing")

	// Assert: file-scoped children should also be gone (narrators, identifiers cascade from file delete)
	var narratorCount int64
	narratorCount, err = tc.db.NewSelect().TableExpr("narrators").Where("file_id = ?", fileID).Count(tc.ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(0), narratorCount, "narrators for orphaned file should be gone")

	// Assert: book-scoped children should also be gone
	authorCount, err = tc.db.NewSelect().TableExpr("authors").Where("book_id = ?", bookID).Count(tc.ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(0), authorCount, "authors for missing book should be cleaned up")
}

func TestCleanupOrphanedFiles_MissingBookRow_SubsequentScanIsClean(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})

	// Create a book with a file
	bookDir := testgen.CreateSubDir(t, libraryPath, "[Author] Vanished Book")
	testgen.GenerateEPUB(t, bookDir, "vanished.epub", testgen.EPUBOptions{
		Title:   "Vanished Book",
		Authors: []string{"Author"},
	})

	err := tc.runScan()
	require.NoError(t, err)
	require.Len(t, tc.listBooks(), 1)
	require.Len(t, tc.listFiles(), 1)

	bookID := tc.listBooks()[0].ID

	// Delete book row without cascade, AND remove the file from disk
	// (simulates the state where a previous scan or bug deleted the book row
	// but left the file row, and the file is also no longer on disk)
	_, err = tc.db.Exec("PRAGMA foreign_keys = OFF")
	require.NoError(t, err)
	_, err = tc.db.NewDelete().Model((*models.Book)(nil)).Where("id = ?", bookID).Exec(tc.ctx)
	require.NoError(t, err)
	_, err = tc.db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)

	// Remove the file from disk so the scan doesn't try to recreate it
	require.NoError(t, os.RemoveAll(bookDir))

	// First scan should clean up the orphan
	err = tc.runScan()
	require.NoError(t, err)

	assert.Empty(t, tc.listFiles(), "orphaned file should be cleaned up by scan")

	// Second scan should be completely clean (no orphans to process)
	err = tc.runScan()
	require.NoError(t, err)

	assert.Empty(t, tc.listFiles(), "no files should remain after second scan")

	// Verify no FK violations remain
	var authorCount int64
	authorCount, err = tc.db.NewSelect().TableExpr("authors").Where("book_id = ?", bookID).Count(tc.ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(0), authorCount, "no orphaned authors should remain")
}

func intPtr(i int) *int {
	return &i
}

// A user's supplement_exclude_patterns only hide files from supplement
// discovery. Directory cleanup deletes a fixed junk list instead, so a
// pattern such as "*.txt" never deletes the user's files from disk.
func TestCleanupOrphanedFiles_UserExcludePatternsNeverDeleteFiles(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	tc.worker.config.SupplementExcludePatterns = append(tc.worker.config.SupplementExcludePatterns, "*.txt")

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})

	keptDir := testgen.CreateSubDir(t, libraryPath, "[Author] Has Notes")
	keptEPUB := testgen.GenerateEPUB(t, keptDir, "book.epub", testgen.EPUBOptions{Title: "Has Notes", Authors: []string{"Author"}})
	junkDir := testgen.CreateSubDir(t, libraryPath, "[Author] Only Junk")
	junkEPUB := testgen.GenerateEPUB(t, junkDir, "book.epub", testgen.EPUBOptions{Title: "Only Junk", Authors: []string{"Author"}})

	require.NoError(t, tc.runScan())
	require.Len(t, tc.listBooks(), 2)

	// Both books disappear from disk. One directory keeps a user's text file
	// that matches the exclude pattern; the other keeps only OS junk.
	require.NoError(t, os.Remove(keptEPUB))
	require.NoError(t, os.Remove(junkEPUB))
	notesPath := filepath.Join(keptDir, "notes.txt")
	require.NoError(t, os.WriteFile(notesPath, []byte("mine"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(keptDir, ".DS_Store"), []byte("junk"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(junkDir, ".DS_Store"), []byte("junk"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(junkDir, "Thumbs.db"), []byte("junk"), 0o644))

	existingFiles, err := tc.bookService.ListFilesForLibrary(tc.ctx, 1)
	require.NoError(t, err)
	library, err := tc.libraryService.RetrieveLibrary(tc.ctx, libraries.RetrieveLibraryOptions{ID: intPtr(1)})
	require.NoError(t, err)
	jobLog := tc.jobLogService.NewJobLogger(tc.ctx, 0, logger.FromContext(tc.ctx))
	tc.worker.cleanupOrphanedFiles(tc.ctx, existingFiles, map[string]struct{}{}, library, jobLog)

	assert.Empty(t, tc.listBooks())
	assert.FileExists(t, notesPath, "a file matching a user exclude pattern must not be deleted")
	assert.NoDirExists(t, junkDir, "a directory holding only OS junk is still removed")
}

// A File the Scan's list holds at a path it no longer has, because a scan
// of its Book directory moved it to its next Track meanwhile, isn't an
// orphan.
func TestCleanupOrphanedFiles_FileMovedDuringScanIsKept(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Moving On")
	first, second := filepath.Join(dir, "01.mp3"), filepath.Join(dir, "02.mp3")
	book := &models.Book{LibraryID: 1, Filepath: dir, Title: "Moving On", TitleSource: models.DataSourceFilepath, SortTitle: "Moving On", SortTitleSource: models.DataSourceFilepath, AuthorSource: models.DataSourceFilepath}
	require.NoError(t, tc.bookService.CreateBook(tc.ctx, book))
	file := &models.File{LibraryID: 1, BookID: book.ID, Filepath: first, FileType: models.FileTypeMP3, FileRole: models.FileRoleMain, FilesizeBytes: 2}
	require.NoError(t, tc.bookService.CreateFileWithTracks(tc.ctx, file, []*models.FileTrack{{Filepath: first, FilesizeBytes: 1}, {Filepath: second, FilesizeBytes: 1}}))

	existingFiles, err := tc.bookService.ListFilesForLibrary(tc.ctx, 1)
	require.NoError(t, err)
	require.Len(t, existingFiles, 1)
	// Meanwhile 01.mp3 went, and the File moved to 02.mp3.
	_, err = tc.db.ExecContext(tc.ctx, `DELETE FROM file_tracks WHERE filepath = ?`, first)
	require.NoError(t, err)
	_, err = tc.db.ExecContext(tc.ctx, `UPDATE files SET filepath = ? WHERE id = ?`, second, file.ID)
	require.NoError(t, err)

	library, err := tc.libraryService.RetrieveLibrary(tc.ctx, libraries.RetrieveLibraryOptions{ID: intPtr(1)})
	require.NoError(t, err)
	jobLog := tc.jobLogService.NewJobLogger(tc.ctx, 0, logger.FromContext(tc.ctx))
	tc.worker.cleanupOrphanedFiles(tc.ctx, existingFiles, map[string]struct{}{second: {}}, library, jobLog)

	files := tc.listFiles()
	require.Len(t, files, 1)
	assert.Equal(t, file.ID, files[0].ID)
	assert.Len(t, tc.listBooks(), 1)
}
