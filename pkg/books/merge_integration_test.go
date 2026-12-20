package books

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

func TestMoveFilesToBook_WithOrganizeFileStructure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))

	// Create temp directories
	tmpDir := t.TempDir()
	sourceDir := filepath.Join(tmpDir, "source")
	targetDir := filepath.Join(tmpDir, "target")
	require.NoError(t, os.MkdirAll(sourceDir, 0755))
	require.NoError(t, os.MkdirAll(targetDir, 0755))

	// Create test file
	sourceFile := filepath.Join(sourceDir, "test.epub")
	require.NoError(t, os.WriteFile(sourceFile, []byte("test content"), 0644))

	// Create library with OrganizeFileStructure enabled
	library := &models.Library{
		Name:                  "Test Library",
		CoverAspectRatio:      "book",
		OrganizeFileStructure: true,
	}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)

	libraryPath := &models.LibraryPath{
		LibraryID: library.ID,
		Filepath:  tmpDir,
	}
	_, err = db.NewInsert().Model(libraryPath).Exec(ctx)
	require.NoError(t, err)

	// Create source book
	now := time.Now()
	sourceBook := &models.Book{
		LibraryID:       library.ID,
		Title:           "Source Book",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Source Book",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        sourceDir,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	_, err = db.NewInsert().Model(sourceBook).Exec(ctx)
	require.NoError(t, err)

	// Create file record for source book
	file := &models.File{
		LibraryID:     library.ID,
		BookID:        sourceBook.ID,
		FileType:      models.FileTypeEPUB,
		FileRole:      models.FileRoleMain,
		Filepath:      sourceFile,
		FilesizeBytes: 12, // Length of "test content"
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	_, err = db.NewInsert().Model(file).Exec(ctx)
	require.NoError(t, err)

	// Create target book
	targetBook := &models.Book{
		LibraryID:       library.ID,
		Title:           "Target Book",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Target Book",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        targetDir,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	_, err = db.NewInsert().Model(targetBook).Exec(ctx)
	require.NoError(t, err)

	// Move file
	result, err := svc.MoveFilesToBook(ctx, MoveFilesOptions{
		FileIDs:      []int{file.ID},
		TargetBookID: &targetBook.ID,
		LibraryID:    library.ID,
	})
	require.NoError(t, err)

	assert.Equal(t, 1, result.FilesMoved)

	// Verify file was physically moved
	newFilePath := filepath.Join(targetDir, "test.epub")
	_, err = os.Stat(newFilePath)
	require.NoError(t, err, "file should exist at new location")

	_, err = os.Stat(sourceFile)
	assert.True(t, os.IsNotExist(err), "file should not exist at old location")

	// Verify database record updated
	movedFile, err := svc.RetrieveFile(ctx, RetrieveFileOptions{ID: &file.ID})
	require.NoError(t, err)
	assert.Equal(t, newFilePath, movedFile.Filepath)
	assert.Equal(t, targetBook.ID, movedFile.BookID)
}

// Regression: when the target book has a synthetic organized-folder path
// that doesn't exist on disk (root-level book that hasn't been organized
// yet), MoveFilesToBook must create the destination directory before moving.
// Previously it would fail with "no such file or directory" because
// moveFile calls os.Rename on a non-existent target directory.
func TestMoveFilesToBook_TargetBookHasSyntheticPath_CreatesDirAndMoves(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))

	tmpDir := t.TempDir()
	sourceDir := filepath.Join(tmpDir, "source")
	require.NoError(t, os.MkdirAll(sourceDir, 0755))

	sourceFile := filepath.Join(sourceDir, "test.epub")
	require.NoError(t, os.WriteFile(sourceFile, []byte("test content"), 0644))

	library := &models.Library{
		Name:                  "Test Library",
		CoverAspectRatio:      "book",
		OrganizeFileStructure: true,
	}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)

	libraryPath := &models.LibraryPath{LibraryID: library.ID, Filepath: tmpDir}
	_, err = db.NewInsert().Model(libraryPath).Exec(ctx)
	require.NoError(t, err)

	now := time.Now()
	sourceBook := &models.Book{
		LibraryID:       library.ID,
		Title:           "Source Book",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Source Book",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        sourceDir,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	_, err = db.NewInsert().Model(sourceBook).Exec(ctx)
	require.NoError(t, err)

	file := &models.File{
		LibraryID:     library.ID,
		BookID:        sourceBook.ID,
		FileType:      models.FileTypeEPUB,
		FileRole:      models.FileRoleMain,
		Filepath:      sourceFile,
		FilesizeBytes: 12,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	_, err = db.NewInsert().Model(file).Exec(ctx)
	require.NoError(t, err)

	// Target book with synthetic (non-existent) path — matches what
	// scanFileCreateNew writes for root-level books before organize runs.
	syntheticTargetDir := filepath.Join(tmpDir, "Author Name", "Target Book")
	targetBook := &models.Book{
		LibraryID:       library.ID,
		Title:           "Target Book",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Target Book",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        syntheticTargetDir,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	_, err = db.NewInsert().Model(targetBook).Exec(ctx)
	require.NoError(t, err)

	// Sanity check: the synthetic target dir does not exist yet.
	_, err = os.Stat(syntheticTargetDir)
	require.True(t, os.IsNotExist(err))

	result, err := svc.MoveFilesToBook(ctx, MoveFilesOptions{
		FileIDs:      []int{file.ID},
		TargetBookID: &targetBook.ID,
		LibraryID:    library.ID,
	})
	require.NoError(t, err, "MoveFilesToBook should create missing target dir and succeed")
	assert.Equal(t, 1, result.FilesMoved)

	newFilePath := filepath.Join(syntheticTargetDir, "test.epub")
	_, err = os.Stat(newFilePath)
	require.NoError(t, err, "file should exist at new location")

	moved, err := svc.RetrieveFile(ctx, RetrieveFileOptions{ID: &file.ID})
	require.NoError(t, err)
	assert.Equal(t, newFilePath, moved.Filepath)
}

// Regression: when the target book has a synthetic path and the move fails
// after MkdirAll created the destination directory chain, the rollback path
// must remove the newly-created dirs so they don't accumulate as empty
// orphans under the library root.
func TestMoveFilesToBook_MoveFailure_CleansUpCreatedDestDirs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))

	tmpDir := t.TempDir()
	sourceDir := filepath.Join(tmpDir, "source")
	require.NoError(t, os.MkdirAll(sourceDir, 0755))

	sourceFile := filepath.Join(sourceDir, "test.epub")
	require.NoError(t, os.WriteFile(sourceFile, []byte("content"), 0644))

	library := &models.Library{
		Name:                  "Test Library",
		CoverAspectRatio:      "book",
		OrganizeFileStructure: true,
	}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)
	_, err = db.NewInsert().Model(&models.LibraryPath{LibraryID: library.ID, Filepath: tmpDir}).Exec(ctx)
	require.NoError(t, err)

	now := time.Now()
	sourceBook := &models.Book{
		LibraryID:       library.ID,
		Title:           "Source",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Source",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        sourceDir,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	_, err = db.NewInsert().Model(sourceBook).Exec(ctx)
	require.NoError(t, err)

	file := &models.File{
		LibraryID:     library.ID,
		BookID:        sourceBook.ID,
		FileType:      models.FileTypeEPUB,
		FileRole:      models.FileRoleMain,
		Filepath:      sourceFile,
		FilesizeBytes: 7,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	_, err = db.NewInsert().Model(file).Exec(ctx)
	require.NoError(t, err)

	syntheticTargetDir := filepath.Join(tmpDir, "NewAuthor", "NewTitle")
	targetBook := &models.Book{
		LibraryID:       library.ID,
		Title:           "NewTitle",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "NewTitle",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        syntheticTargetDir,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	_, err = db.NewInsert().Model(targetBook).Exec(ctx)
	require.NoError(t, err)

	// Remove the source file on disk so os.Rename fails when MoveFilesToBook
	// tries to move it, forcing the rollback path.
	require.NoError(t, os.Remove(sourceFile))

	_, err = svc.MoveFilesToBook(ctx, MoveFilesOptions{
		FileIDs:      []int{file.ID},
		TargetBookID: &targetBook.ID,
		LibraryID:    library.ID,
	})
	require.Error(t, err, "move should fail because source file is missing")

	// The created dir chain must be removed on failure so we don't leave
	// empty orphan directories in the library root.
	_, statErr := os.Stat(syntheticTargetDir)
	assert.True(t, os.IsNotExist(statErr),
		"expected synthetic target dir to be cleaned up on move failure: %v", statErr)
	_, statErr = os.Stat(filepath.Dir(syntheticTargetDir))
	assert.True(t, os.IsNotExist(statErr),
		"expected top-most created parent dir to also be cleaned up")
}

func TestMoveFilesToBook_WithoutOrganizeFileStructure_NoPhysicalMove(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))

	// Create temp directories
	tmpDir := t.TempDir()
	sourceDir := filepath.Join(tmpDir, "source")
	targetDir := filepath.Join(tmpDir, "target")
	require.NoError(t, os.MkdirAll(sourceDir, 0755))
	require.NoError(t, os.MkdirAll(targetDir, 0755))

	// Create test file
	sourceFile := filepath.Join(sourceDir, "test.epub")
	require.NoError(t, os.WriteFile(sourceFile, []byte("test content"), 0644))

	// Create library with OrganizeFileStructure DISABLED
	library := &models.Library{
		Name:                  "Test Library",
		CoverAspectRatio:      "book",
		OrganizeFileStructure: false,
	}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)

	// Create source book
	now := time.Now()
	sourceBook := &models.Book{
		LibraryID:       library.ID,
		Title:           "Source Book",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Source Book",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        sourceDir,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	_, err = db.NewInsert().Model(sourceBook).Exec(ctx)
	require.NoError(t, err)

	// Create file record for source book
	file := &models.File{
		LibraryID:     library.ID,
		BookID:        sourceBook.ID,
		FileType:      models.FileTypeEPUB,
		FileRole:      models.FileRoleMain,
		Filepath:      sourceFile,
		FilesizeBytes: 12,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	_, err = db.NewInsert().Model(file).Exec(ctx)
	require.NoError(t, err)

	// Create target book
	targetBook := &models.Book{
		LibraryID:       library.ID,
		Title:           "Target Book",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Target Book",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        targetDir,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	_, err = db.NewInsert().Model(targetBook).Exec(ctx)
	require.NoError(t, err)

	// Move file
	result, err := svc.MoveFilesToBook(ctx, MoveFilesOptions{
		FileIDs:      []int{file.ID},
		TargetBookID: &targetBook.ID,
		LibraryID:    library.ID,
	})
	require.NoError(t, err)

	assert.Equal(t, 1, result.FilesMoved)

	// Verify file was NOT physically moved (OrganizeFileStructure is disabled)
	_, err = os.Stat(sourceFile)
	require.NoError(t, err, "file should still exist at original location")

	// Verify database record updated (book_id changed, but filepath unchanged)
	movedFile, err := svc.RetrieveFile(ctx, RetrieveFileOptions{ID: &file.ID})
	require.NoError(t, err)
	assert.Equal(t, sourceFile, movedFile.Filepath, "filepath should be unchanged")
	assert.Equal(t, targetBook.ID, movedFile.BookID, "book_id should be updated")
}

func TestMoveFilesToBook_WithOrganizeFileStructure_HandlesDuplicateFilename(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))

	// Create temp directories
	tmpDir := t.TempDir()
	sourceDir := filepath.Join(tmpDir, "source")
	targetDir := filepath.Join(tmpDir, "target")
	require.NoError(t, os.MkdirAll(sourceDir, 0755))
	require.NoError(t, os.MkdirAll(targetDir, 0755))

	// Create source file
	sourceFile := filepath.Join(sourceDir, "book.epub")
	require.NoError(t, os.WriteFile(sourceFile, []byte("source content"), 0644))

	// Create existing file in target with same name
	existingFile := filepath.Join(targetDir, "book.epub")
	require.NoError(t, os.WriteFile(existingFile, []byte("existing content"), 0644))

	// Create library with OrganizeFileStructure enabled
	library := &models.Library{
		Name:                  "Test Library",
		CoverAspectRatio:      "book",
		OrganizeFileStructure: true,
	}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)

	libraryPath := &models.LibraryPath{
		LibraryID: library.ID,
		Filepath:  tmpDir,
	}
	_, err = db.NewInsert().Model(libraryPath).Exec(ctx)
	require.NoError(t, err)

	// Create source book with file
	now := time.Now()
	sourceBook := &models.Book{
		LibraryID:       library.ID,
		Title:           "Source Book",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Source Book",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        sourceDir,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	_, err = db.NewInsert().Model(sourceBook).Exec(ctx)
	require.NoError(t, err)

	file := &models.File{
		LibraryID:     library.ID,
		BookID:        sourceBook.ID,
		FileType:      models.FileTypeEPUB,
		FileRole:      models.FileRoleMain,
		Filepath:      sourceFile,
		FilesizeBytes: 14,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	_, err = db.NewInsert().Model(file).Exec(ctx)
	require.NoError(t, err)

	// Create target book with existing file
	targetBook := &models.Book{
		LibraryID:       library.ID,
		Title:           "Target Book",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Target Book",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        targetDir,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	_, err = db.NewInsert().Model(targetBook).Exec(ctx)
	require.NoError(t, err)

	existingFileRecord := &models.File{
		LibraryID:     library.ID,
		BookID:        targetBook.ID,
		FileType:      models.FileTypeEPUB,
		FileRole:      models.FileRoleMain,
		Filepath:      existingFile,
		FilesizeBytes: 16,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	_, err = db.NewInsert().Model(existingFileRecord).Exec(ctx)
	require.NoError(t, err)

	// Move file
	result, err := svc.MoveFilesToBook(ctx, MoveFilesOptions{
		FileIDs:      []int{file.ID},
		TargetBookID: &targetBook.ID,
		LibraryID:    library.ID,
	})
	require.NoError(t, err)

	assert.Equal(t, 1, result.FilesMoved)

	// Verify the file was moved with a unique name (not overwriting existing)
	movedFile, err := svc.RetrieveFile(ctx, RetrieveFileOptions{ID: &file.ID})
	require.NoError(t, err)

	// The moved file should have a different path than the existing file
	assert.NotEqual(t, existingFile, movedFile.Filepath, "moved file should have unique path")
	assert.Contains(t, movedFile.Filepath, targetDir, "moved file should be in target directory")

	// Both files should exist
	_, err = os.Stat(existingFile)
	require.NoError(t, err, "existing file should still exist")

	_, err = os.Stat(movedFile.Filepath)
	require.NoError(t, err, "moved file should exist at new location")

	// Original should not exist
	_, err = os.Stat(sourceFile)
	assert.True(t, os.IsNotExist(err), "source file should not exist at old location")
}

func TestMoveFilesToBook_MovesAssociatedFilesAndCleansUpDirectory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))

	// Create temp directories
	tmpDir := t.TempDir()
	sourceDir := filepath.Join(tmpDir, "source")
	targetDir := filepath.Join(tmpDir, "target")
	require.NoError(t, os.MkdirAll(sourceDir, 0755))
	require.NoError(t, os.MkdirAll(targetDir, 0755))

	// Create test file and associated files
	sourceFile := filepath.Join(sourceDir, "book.m4b")
	sourceCover := filepath.Join(sourceDir, "book.m4b.cover.jpg")
	sourceFileSidecar := filepath.Join(sourceDir, "book.m4b.metadata.json")
	sourceBookSidecar := filepath.Join(sourceDir, "source.metadata.json") // book sidecar uses directory name
	require.NoError(t, os.WriteFile(sourceFile, []byte("audiobook content"), 0644))
	require.NoError(t, os.WriteFile(sourceCover, []byte("cover image"), 0644))
	require.NoError(t, os.WriteFile(sourceFileSidecar, []byte(`{"version":1}`), 0644))
	require.NoError(t, os.WriteFile(sourceBookSidecar, []byte(`{"version":1,"title":"Source Book"}`), 0644))

	coverPath := "book.m4b.cover.jpg"

	// Create library with OrganizeFileStructure enabled
	library := &models.Library{
		Name:                  "Test Library",
		CoverAspectRatio:      "book",
		OrganizeFileStructure: true,
	}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)

	libraryPath := &models.LibraryPath{
		LibraryID: library.ID,
		Filepath:  tmpDir,
	}
	_, err = db.NewInsert().Model(libraryPath).Exec(ctx)
	require.NoError(t, err)

	// Create source book
	now := time.Now()
	sourceBook := &models.Book{
		LibraryID:       library.ID,
		Title:           "Source Book",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Source Book",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        sourceDir,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	_, err = db.NewInsert().Model(sourceBook).Exec(ctx)
	require.NoError(t, err)

	// Create file record with cover path
	file := &models.File{
		LibraryID:          library.ID,
		BookID:             sourceBook.ID,
		FileType:           models.FileTypeM4B,
		FileRole:           models.FileRoleMain,
		Filepath:           sourceFile,
		FilesizeBytes:      17,
		CoverImageFilename: &coverPath,
		CoverMimeType:      ptrString("image/jpeg"),
		CoverSource:        ptrString(models.DataSourceM4BMetadata),
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	_, err = db.NewInsert().Model(file).Exec(ctx)
	require.NoError(t, err)

	// Create target book
	targetBook := &models.Book{
		LibraryID:       library.ID,
		Title:           "Target Book",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Target Book",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        targetDir,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	_, err = db.NewInsert().Model(targetBook).Exec(ctx)
	require.NoError(t, err)

	// Move file
	result, err := svc.MoveFilesToBook(ctx, MoveFilesOptions{
		FileIDs:      []int{file.ID},
		TargetBookID: &targetBook.ID,
		LibraryID:    library.ID,
	})
	require.NoError(t, err)

	assert.Equal(t, 1, result.FilesMoved)

	// Verify main file was moved
	newFilePath := filepath.Join(targetDir, "book.m4b")
	_, err = os.Stat(newFilePath)
	require.NoError(t, err, "main file should exist at new location")

	// Verify cover was moved
	newCoverPath := filepath.Join(targetDir, "book.m4b.cover.jpg")
	_, err = os.Stat(newCoverPath)
	require.NoError(t, err, "cover should exist at new location")

	// Verify file sidecar was moved
	newFileSidecarPath := filepath.Join(targetDir, "book.m4b.metadata.json")
	_, err = os.Stat(newFileSidecarPath)
	require.NoError(t, err, "file sidecar should exist at new location")

	// Verify original files are gone
	_, err = os.Stat(sourceFile)
	assert.True(t, os.IsNotExist(err), "main file should not exist at old location")
	_, err = os.Stat(sourceCover)
	assert.True(t, os.IsNotExist(err), "cover should not exist at old location")
	_, err = os.Stat(sourceFileSidecar)
	assert.True(t, os.IsNotExist(err), "file sidecar should not exist at old location")

	// Verify book sidecar was deleted (not moved - it belongs to deleted source book)
	_, err = os.Stat(sourceBookSidecar)
	assert.True(t, os.IsNotExist(err), "book sidecar should be deleted with source book")

	// Verify book sidecar was NOT moved to target (it's book-level, not file-level)
	targetBookSidecar := filepath.Join(targetDir, "source.metadata.json")
	_, err = os.Stat(targetBookSidecar)
	assert.True(t, os.IsNotExist(err), "book sidecar should NOT be moved to target")

	// Verify source directory was cleaned up (should be deleted since it's now empty)
	_, err = os.Stat(sourceDir)
	assert.True(t, os.IsNotExist(err), "empty source directory should be cleaned up")

	// Verify database cover path was updated
	movedFile, err := svc.RetrieveFile(ctx, RetrieveFileOptions{ID: &file.ID})
	require.NoError(t, err)
	assert.Equal(t, newFilePath, movedFile.Filepath)
	require.NotNil(t, movedFile.CoverImageFilename)
	// The cover path should be the relative filename (not full path)
	// This matches how cover paths are stored in the database and used by handlers
	assert.Equal(t, "book.m4b.cover.jpg", *movedFile.CoverImageFilename)
}

func TestMoveFilesToBook_MovesSupplementFiles(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))

	// Create temp directory structure
	tempDir, err := os.MkdirTemp("", "merge-supplement-test-*")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(tempDir) })

	libraryPath := filepath.Join(tempDir, "library")
	sourceDir := filepath.Join(libraryPath, "source")
	targetDir := filepath.Join(libraryPath, "target")
	err = os.MkdirAll(sourceDir, 0755)
	require.NoError(t, err)
	err = os.MkdirAll(targetDir, 0755)
	require.NoError(t, err)

	// Create main file
	mainFile := filepath.Join(sourceDir, "book.m4b")
	err = os.WriteFile(mainFile, []byte("main audio content"), 0600)
	require.NoError(t, err)

	// Create supplement file (e.g., a PDF companion)
	supplementFile := filepath.Join(sourceDir, "companion.pdf")
	err = os.WriteFile(supplementFile, []byte("PDF content"), 0600)
	require.NoError(t, err)

	now := time.Now()

	// Create library with OrganizeFileStructure enabled
	library := &models.Library{
		Name:                  "Test Library",
		CoverAspectRatio:      "book",
		OrganizeFileStructure: true,
		CreatedAt:             now,
		UpdatedAt:             now,
	}
	_, err = db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)

	libraryPathRecord := &models.LibraryPath{
		LibraryID: library.ID,
		Filepath:  libraryPath,
		CreatedAt: now,
		UpdatedAt: now,
	}
	_, err = db.NewInsert().Model(libraryPathRecord).Exec(ctx)
	require.NoError(t, err)

	// Create source book
	sourceBook := &models.Book{
		LibraryID:       library.ID,
		Title:           "Source Book",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Source Book",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        sourceDir,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	_, err = db.NewInsert().Model(sourceBook).Exec(ctx)
	require.NoError(t, err)

	// Create main file record
	mainFileRecord := &models.File{
		LibraryID:     library.ID,
		BookID:        sourceBook.ID,
		FileType:      models.FileTypeM4B,
		FileRole:      models.FileRoleMain,
		Filepath:      mainFile,
		FilesizeBytes: 18,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	_, err = db.NewInsert().Model(mainFileRecord).Exec(ctx)
	require.NoError(t, err)

	// Create supplement file record
	supplementRecord := &models.File{
		LibraryID:     library.ID,
		BookID:        sourceBook.ID,
		FileType:      "pdf", // or whatever type supplements are
		FileRole:      models.FileRoleSupplement,
		Filepath:      supplementFile,
		FilesizeBytes: 11,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	_, err = db.NewInsert().Model(supplementRecord).Exec(ctx)
	require.NoError(t, err)

	// Create target book
	targetBook := &models.Book{
		LibraryID:       library.ID,
		Title:           "Target Book",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Target Book",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        targetDir,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	_, err = db.NewInsert().Model(targetBook).Exec(ctx)
	require.NoError(t, err)

	// Move both files (main + supplement)
	result, err := svc.MoveFilesToBook(ctx, MoveFilesOptions{
		FileIDs:      []int{mainFileRecord.ID, supplementRecord.ID},
		TargetBookID: &targetBook.ID,
		LibraryID:    library.ID,
	})
	require.NoError(t, err)

	assert.Equal(t, 2, result.FilesMoved, "both main and supplement files should be moved")

	// Verify main file was moved
	newMainPath := filepath.Join(targetDir, "book.m4b")
	_, err = os.Stat(newMainPath)
	require.NoError(t, err, "main file should exist at new location")

	// Verify supplement file was moved
	newSupplementPath := filepath.Join(targetDir, "companion.pdf")
	_, err = os.Stat(newSupplementPath)
	require.NoError(t, err, "supplement file should exist at new location")

	// Verify original files are gone
	_, err = os.Stat(mainFile)
	assert.True(t, os.IsNotExist(err), "main file should not exist at old location")
	_, err = os.Stat(supplementFile)
	assert.True(t, os.IsNotExist(err), "supplement file should not exist at old location")

	// Verify database records were updated
	movedMain, err := svc.RetrieveFile(ctx, RetrieveFileOptions{ID: &mainFileRecord.ID})
	require.NoError(t, err)
	assert.Equal(t, newMainPath, movedMain.Filepath)
	assert.Equal(t, targetBook.ID, movedMain.BookID)

	movedSupplement, err := svc.RetrieveFile(ctx, RetrieveFileOptions{ID: &supplementRecord.ID})
	require.NoError(t, err)
	assert.Equal(t, newSupplementPath, movedSupplement.Filepath)
	assert.Equal(t, targetBook.ID, movedSupplement.BookID)

	// Verify source directory was cleaned up
	_, err = os.Stat(sourceDir)
	assert.True(t, os.IsNotExist(err), "empty source directory should be cleaned up")
}

func ptrString(s string) *string {
	return &s
}

func TestMoveFilesToBook_CreateNewBook_WithOrganizeFileStructure_GeneratesUniqueDirectory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))

	// Create temp directory structure
	tmpDir := t.TempDir()
	sourceDir := filepath.Join(tmpDir, "BookDir")
	require.NoError(t, os.MkdirAll(sourceDir, 0755))

	// Create test files in the same directory
	file1Path := filepath.Join(sourceDir, "book1.epub")
	file2Path := filepath.Join(sourceDir, "book2.epub")
	require.NoError(t, os.WriteFile(file1Path, []byte("content1"), 0644))
	require.NoError(t, os.WriteFile(file2Path, []byte("content2"), 0644))

	// Create library with OrganizeFileStructure enabled
	library := &models.Library{
		Name:                  "Test Library",
		CoverAspectRatio:      "book",
		OrganizeFileStructure: true,
	}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)

	libraryPath := &models.LibraryPath{
		LibraryID: library.ID,
		Filepath:  tmpDir,
	}
	_, err = db.NewInsert().Model(libraryPath).Exec(ctx)
	require.NoError(t, err)

	// Create source book with two files
	now := time.Now()
	sourceBook := &models.Book{
		LibraryID:       library.ID,
		Title:           "BookDir",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "BookDir",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        sourceDir,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	_, err = db.NewInsert().Model(sourceBook).Exec(ctx)
	require.NoError(t, err)

	// Create an author for the source book (needed for folder naming)
	person := &models.Person{
		LibraryID: library.ID,
		Name:      "Test Author",
		SortName:  "Author, Test",
	}
	_, err = db.NewInsert().Model(person).Exec(ctx)
	require.NoError(t, err)

	author := &models.Author{
		BookID:    sourceBook.ID,
		PersonID:  person.ID,
		SortOrder: 1,
		Role:      nil, // nil for generic author
	}
	_, err = db.NewInsert().Model(author).Exec(ctx)
	require.NoError(t, err)

	file1 := &models.File{
		LibraryID:     library.ID,
		BookID:        sourceBook.ID,
		FileType:      models.FileTypeEPUB,
		FileRole:      models.FileRoleMain,
		Filepath:      file1Path,
		FilesizeBytes: 8,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	_, err = db.NewInsert().Model(file1).Exec(ctx)
	require.NoError(t, err)

	file2 := &models.File{
		LibraryID:     library.ID,
		BookID:        sourceBook.ID,
		FileType:      models.FileTypeEPUB,
		FileRole:      models.FileRoleMain,
		Filepath:      file2Path,
		FilesizeBytes: 8,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	_, err = db.NewInsert().Model(file2).Exec(ctx)
	require.NoError(t, err)

	// Move file2 to a NEW book (TargetBookID = nil)
	// This should create a new book in a unique directory using [Author] Title format
	result, err := svc.MoveFilesToBook(ctx, MoveFilesOptions{
		FileIDs:      []int{file2.ID},
		TargetBookID: nil, // Create new book
		LibraryID:    library.ID,
	})
	require.NoError(t, err)

	assert.True(t, result.NewBookCreated, "a new book should be created")
	assert.Equal(t, 1, result.FilesMoved)

	// The new book should have a directory using [Author] Title format
	// Title is derived from filename "book2.epub" -> "book2"
	expectedNewBookDir := filepath.Join(tmpDir, "[Test Author] book2")
	assert.Equal(t, expectedNewBookDir, result.TargetBook.Filepath, "new book should have [Author] Title format directory")

	// The file should be moved to the new directory
	expectedNewFilePath := filepath.Join(expectedNewBookDir, "book2.epub")
	movedFile, err := svc.RetrieveFile(ctx, RetrieveFileOptions{ID: &file2.ID})
	require.NoError(t, err)
	assert.Equal(t, expectedNewFilePath, movedFile.Filepath)
	assert.Equal(t, result.TargetBook.ID, movedFile.BookID)

	// Verify the physical file was moved
	_, err = os.Stat(expectedNewFilePath)
	require.NoError(t, err, "file should exist at new location")

	// Original file should not exist
	_, err = os.Stat(file2Path)
	assert.True(t, os.IsNotExist(err), "file should not exist at old location")
}

func TestMoveFilesToBook_CreateNewBook_WithoutOrganizeFileStructure_SharedDirectory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))

	tmpDir := t.TempDir()
	sourceDir := filepath.Join(tmpDir, "BookDir")
	require.NoError(t, os.MkdirAll(sourceDir, 0755))

	file1Path := filepath.Join(sourceDir, "book1.epub")
	file2Path := filepath.Join(sourceDir, "book2.epub")
	require.NoError(t, os.WriteFile(file1Path, []byte("content1"), 0644))
	require.NoError(t, os.WriteFile(file2Path, []byte("content2"), 0644))

	library := &models.Library{
		Name:                  "Test Library",
		CoverAspectRatio:      "book",
		OrganizeFileStructure: false,
	}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)
	_, err = db.NewInsert().Model(&models.LibraryPath{LibraryID: library.ID, Filepath: tmpDir}).Exec(ctx)
	require.NoError(t, err)

	sourceBook, file2 := insertBookWithTwoFiles(t, db, library, sourceDir, file1Path, file2Path)

	// The directory already belongs to the source book, so the new book is
	// keyed by the file itself, as a single-file book is.
	result, err := svc.MoveFilesToBook(ctx, MoveFilesOptions{
		FileIDs:   []int{file2.ID},
		LibraryID: library.ID,
	})
	require.NoError(t, err)
	assert.True(t, result.NewBookCreated)
	assert.NotEqual(t, sourceBook.ID, result.TargetBook.ID)
	assert.Equal(t, file2Path, result.TargetBook.Filepath)
	assert.Equal(t, "book2", result.TargetBook.Title)

	_, err = os.Stat(file2Path)
	require.NoError(t, err, "file should still exist at original location")
}

// TestMoveFilesToBook_CreateNewBook_WithoutOrganizeFileStructure_RootLevel
// covers root-level files the scan grouped under one synthetic path because
// their metadata matched. Splitting each of them out must work, and no new
// book may be keyed by the library root.
func TestMoveFilesToBook_CreateNewBook_WithoutOrganizeFileStructure_RootLevel(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))

	libraryDir := t.TempDir()
	file1Path := filepath.Join(libraryDir, "Dune (2005).epub")
	file2Path := filepath.Join(libraryDir, "Dune (2021).epub")
	file3Path := filepath.Join(libraryDir, "Dune (2024).epub")
	for _, p := range []string{file1Path, file2Path, file3Path} {
		require.NoError(t, os.WriteFile(p, []byte("content"), 0644))
	}

	library := &models.Library{
		Name:                  "Test Library",
		CoverAspectRatio:      "book",
		OrganizeFileStructure: false,
	}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)
	_, err = db.NewInsert().Model(&models.LibraryPath{LibraryID: library.ID, Filepath: libraryDir}).Exec(ctx)
	require.NoError(t, err)

	syntheticPath := filepath.Join(libraryDir, "[Frank Herbert] Dune")
	sourceBook, file2 := insertBookWithTwoFiles(t, db, library, syntheticPath, file1Path, file2Path)
	file3 := &models.File{
		LibraryID:     library.ID,
		BookID:        sourceBook.ID,
		FileType:      models.FileTypeEPUB,
		FileRole:      models.FileRoleMain,
		Filepath:      file3Path,
		FilesizeBytes: 7,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}
	_, err = db.NewInsert().Model(file3).Exec(ctx)
	require.NoError(t, err)

	for _, f := range []*models.File{file2, file3} {
		result, err := svc.MoveFilesToBook(ctx, MoveFilesOptions{
			FileIDs:   []int{f.ID},
			LibraryID: library.ID,
		})
		require.NoError(t, err)
		assert.True(t, result.NewBookCreated)
		assert.Equal(t, f.Filepath, result.TargetBook.Filepath)
	}
}

// insertBookWithTwoFiles inserts a book at bookPath holding two main EPUB
// files, and returns the book and its second file.
func insertBookWithTwoFiles(t *testing.T, db *bun.DB, library *models.Library, bookPath, file1Path, file2Path string) (*models.Book, *models.File) {
	t.Helper()
	ctx := context.Background()
	now := time.Now()
	book := &models.Book{
		LibraryID:       library.ID,
		Title:           filepath.Base(bookPath),
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       filepath.Base(bookPath),
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        bookPath,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	_, err := db.NewInsert().Model(book).Exec(ctx)
	require.NoError(t, err)

	var second *models.File
	for _, p := range []string{file1Path, file2Path} {
		f := &models.File{
			LibraryID:     library.ID,
			BookID:        book.ID,
			FileType:      models.FileTypeEPUB,
			FileRole:      models.FileRoleMain,
			Filepath:      p,
			FilesizeBytes: 8,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		_, err = db.NewInsert().Model(f).Exec(ctx)
		require.NoError(t, err)
		second = f
	}
	return book, second
}

// A Book of a file directly in a library folder, keyed by a path with no
// folder behind it, has its Sidecar beside its file. Merging it into another
// Book removes that Sidecar with it.
func TestMoveFilesToBook_MergeRemovesSidecarOfABookInALibraryFolder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))

	libraryDir := t.TempDir()
	library := &models.Library{Name: "Test Library", CoverAspectRatio: "book"}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)
	_, err = db.NewInsert().Model(&models.LibraryPath{LibraryID: library.ID, Filepath: libraryDir}).Exec(ctx)
	require.NoError(t, err)

	onePath := filepath.Join(libraryDir, "Part 1.epub")
	twoPath := filepath.Join(libraryDir, "Part 2.epub")
	for _, p := range []string{onePath, twoPath} {
		require.NoError(t, os.WriteFile(p, []byte("content"), 0o644))
	}
	target, _ := insertBookWithOneFile(t, db, library, filepath.Join(libraryDir, "Part 1"), onePath)
	source, moved := insertBookWithOneFile(t, db, library, filepath.Join(libraryDir, "Part 2"), twoPath)
	sidecarPath := filepath.Join(libraryDir, "Part 2.metadata.json")
	require.NoError(t, os.WriteFile(sidecarPath, []byte("{}"), 0o644))

	result, err := svc.MoveFilesToBook(ctx, MoveFilesOptions{FileIDs: []int{moved.ID}, TargetBookID: &target.ID, LibraryID: library.ID})
	require.NoError(t, err)
	require.Equal(t, []int{source.ID}, result.DeletedBookIDs)
	assert.NoFileExists(t, sidecarPath)
}

// insertBookWithOneFile inserts a book at bookPath holding one main EPUB at
// filePath.
func insertBookWithOneFile(t *testing.T, db *bun.DB, library *models.Library, bookPath, filePath string) (*models.Book, *models.File) {
	t.Helper()
	ctx := context.Background()
	book := &models.Book{
		LibraryID: library.ID, Title: filepath.Base(bookPath), TitleSource: models.DataSourceFilepath,
		SortTitle: filepath.Base(bookPath), SortTitleSource: models.DataSourceFilepath,
		AuthorSource: models.DataSourceFilepath, Filepath: bookPath,
	}
	_, err := db.NewInsert().Model(book).Exec(ctx)
	require.NoError(t, err)
	file := &models.File{
		LibraryID: library.ID, BookID: book.ID, FileType: models.FileTypeEPUB,
		FileRole: models.FileRoleMain, Filepath: filePath, FilesizeBytes: 7,
	}
	_, err = db.NewInsert().Model(file).Exec(ctx)
	require.NoError(t, err)
	return book, file
}
