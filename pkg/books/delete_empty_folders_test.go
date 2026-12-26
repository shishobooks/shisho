package books

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Deleting a Book removes the folders it leaves empty, so the next Book of
// that name takes the folder's name rather than "Title (2)". A folder that
// still holds anything but Shisho's covers, sidecars, and OS junk stays, and
// so does every library root.

func writeTestFile(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
	require.NoError(t, os.WriteFile(path, []byte("x"), 0600))
}

func TestDeleteBookAndFiles_Unorganized_RemovesEmptiedFolders(t *testing.T) {
	t.Parallel()
	f := newUnorganizedFixture(t)

	author := filepath.Join(f.libDir, "Emily Henry")
	folder := filepath.Join(author, "Beach Read")
	book := f.addBook("Beach Read", folder)
	f.addFile(book, filepath.Join(folder, "Beach Read.epub"), true)
	writeTestFile(t, filepath.Join(folder, ".DS_Store"))
	writeTestFile(t, filepath.Join(folder, "Beach Read.epub.cover.jpg"))

	_, err := f.svc.DeleteBookAndFiles(f.ctx, book.ID, f.library)
	require.NoError(t, err)
	assert.NoDirExists(t, folder)
	assert.NoDirExists(t, author, "a parent the Book leaves empty goes too")
	assert.DirExists(t, f.libDir)
}

func TestDeleteBookAndFiles_Unorganized_KeepsFolderWithOtherFiles(t *testing.T) {
	t.Parallel()
	f := newUnorganizedFixture(t)

	folder := filepath.Join(f.libDir, "Folder")
	a := filepath.Join(folder, "a.epub")
	b := filepath.Join(folder, "b.epub")
	notes := filepath.Join(folder, "notes.txt")
	book := f.addBook("A", a)
	f.addFile(book, a, true)
	other := f.addBook("B", b)
	f.addFile(other, b, true)
	writeTestFile(t, notes)

	_, err := f.svc.DeleteBookAndFiles(f.ctx, book.ID, f.library)
	require.NoError(t, err)
	assert.NoFileExists(t, a)
	assert.FileExists(t, b, "another Book's file survives")
	assert.FileExists(t, notes, "a file Shisho didn't write survives")
}

func TestDeleteBookAndFiles_Unorganized_KeepsFolderWithUserFile(t *testing.T) {
	t.Parallel()
	f := newUnorganizedFixture(t)

	folder := filepath.Join(f.libDir, "Folder")
	book := f.addBook("A", folder)
	f.addFile(book, filepath.Join(folder, "a.epub"), true)
	notes := filepath.Join(folder, "notes.txt")
	writeTestFile(t, notes)

	_, err := f.svc.DeleteBookAndFiles(f.ctx, book.ID, f.library)
	require.NoError(t, err)
	assert.FileExists(t, notes)
}

func TestDeleteBookAndFiles_Unorganized_KeepsLibraryRoot(t *testing.T) {
	t.Parallel()
	f := newUnorganizedFixture(t)
	// A library path stored with a trailing slash is still a library root.
	_, err := f.db.NewUpdate().Model((*models.LibraryPath)(nil)).
		Set("filepath = ?", f.libDir+string(os.PathSeparator)).
		Where("library_id = ?", f.library.ID).
		Exec(f.ctx)
	require.NoError(t, err)

	a := filepath.Join(f.libDir, "a.epub")
	book := f.addBook("A", a)
	f.addFile(book, a, true)

	_, err = f.svc.DeleteBookAndFiles(f.ctx, book.ID, f.library)
	require.NoError(t, err)
	assert.NoFileExists(t, a)
	assert.DirExists(t, f.libDir, "an emptied library root survives")
}

func TestDeleteBooksAndFiles_Unorganized_RemovesFolderBothLeaveEmpty(t *testing.T) {
	t.Parallel()
	f := newUnorganizedFixture(t)

	folder := filepath.Join(f.libDir, "Folder")
	a := filepath.Join(folder, "a.epub")
	b := filepath.Join(folder, "b.epub")
	bookA := f.addBook("A", a)
	f.addFile(bookA, a, true)
	bookB := f.addBook("B", b)
	f.addFile(bookB, b, true)

	_, err := f.svc.DeleteBooksAndFiles(f.ctx, []int{bookA.ID, bookB.ID}, f.library)
	require.NoError(t, err)
	assert.NoDirExists(t, folder)
	assert.DirExists(t, f.libDir)
}

func TestDeleteFileAndCleanup_Unorganized_LastFileRemovesEmptiedFolders(t *testing.T) {
	t.Parallel()
	f := newUnorganizedFixture(t)

	author := filepath.Join(f.libDir, "Emily Henry")
	folder := filepath.Join(author, "Beach Read")
	book := f.addBook("Beach Read", folder)
	file := f.addFile(book, filepath.Join(folder, "Beach Read.epub"), true)
	writeTestFile(t, filepath.Join(folder, "Beach Read.metadata.json"))

	result, err := f.svc.DeleteFileAndCleanup(f.ctx, file.ID, map[string]struct{}{models.FileTypeEPUB: {}})
	require.NoError(t, err)
	require.True(t, result.BookDeleted)
	assert.NoDirExists(t, folder)
	assert.NoDirExists(t, author)
	assert.DirExists(t, f.libDir)
}

func TestDeleteFileAndCleanup_Unorganized_KeepsFolderWhileBookStays(t *testing.T) {
	t.Parallel()
	f := newUnorganizedFixture(t)

	folder := filepath.Join(f.libDir, "Folder")
	book := f.addBook("A", folder)
	file := f.addFile(book, filepath.Join(folder, "a.epub"), true)
	other := f.addFile(book, filepath.Join(folder, "b.epub"), true)

	result, err := f.svc.DeleteFileAndCleanup(f.ctx, file.ID, map[string]struct{}{models.FileTypeEPUB: {}})
	require.NoError(t, err)
	require.False(t, result.BookDeleted)
	assert.FileExists(t, other.Filepath)
}

func TestDeleteBookAndFiles_Unorganized_KeepsAnotherLibrarysRoot(t *testing.T) {
	t.Parallel()
	f := newUnorganizedFixture(t)
	comics := filepath.Join(f.libDir, "Comics")
	other := &models.Library{Name: "Comics", CoverAspectRatio: "book"}
	_, err := f.db.NewInsert().Model(other).Exec(f.ctx)
	require.NoError(t, err)
	_, err = f.db.NewInsert().Model(&models.LibraryPath{LibraryID: other.ID, Filepath: comics}).Exec(f.ctx)
	require.NoError(t, err)

	folder := filepath.Join(comics, "A")
	book := f.addBook("A", folder)
	f.addFile(book, filepath.Join(folder, "a.epub"), true)

	_, err = f.svc.DeleteBookAndFiles(f.ctx, book.ID, f.library)
	require.NoError(t, err)
	assert.NoDirExists(t, folder)
	assert.DirExists(t, comics, "another library's root survives")
}

func TestDeleteBookAndFiles_Unorganized_KeepsFoldersOutsideTheLibrary(t *testing.T) {
	t.Parallel()
	f := newUnorganizedFixture(t)

	// A Book whose files are under no library path, as when its path was
	// taken off the library.
	folder := filepath.Join(t.TempDir(), "Elsewhere")
	book := f.addBook("A", filepath.Join(folder, "a.epub"))
	f.addFile(book, filepath.Join(folder, "a.epub"), true)

	_, err := f.svc.DeleteBookAndFiles(f.ctx, book.ID, f.library)
	require.NoError(t, err)
	assert.DirExists(t, folder, "only folders in a library are cleaned up")
}

func TestDeleteBookAndFiles_Organized_KeepsAnotherLibraryInsideTheBookFolder(t *testing.T) {
	t.Parallel()
	f := newOrganizeFixture(t)
	folder := filepath.Join(f.libDir, "A")
	nested := filepath.Join(folder, "Comics")
	other := &models.Library{Name: "Comics", CoverAspectRatio: "book"}
	_, err := f.db.NewInsert().Model(other).Exec(f.ctx)
	require.NoError(t, err)
	_, err = f.db.NewInsert().Model(&models.LibraryPath{LibraryID: other.ID, Filepath: nested}).Exec(f.ctx)
	require.NoError(t, err)
	theirs := filepath.Join(nested, "B", "b.epub")
	writeTestFile(t, theirs)

	book := f.addBook("A", folder)
	f.addFile(book, filepath.Join(folder, "a.epub"), true)

	_, err = f.svc.DeleteBookAndFiles(f.ctx, book.ID, f.library)
	require.NoError(t, err)
	assert.NoFileExists(t, filepath.Join(folder, "a.epub"))
	assert.FileExists(t, theirs, "another library's files survive")
}
