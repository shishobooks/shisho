package books

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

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
