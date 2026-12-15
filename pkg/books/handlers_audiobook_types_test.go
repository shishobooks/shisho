package books

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// organizedAudioBook creates a library with Organize file structure on and a
// directory-backed Book by one author, for the audiobook organize tests.
func organizedAudioBook(t *testing.T, db *bun.DB) (*models.Library, *models.Book, string) {
	t.Helper()
	ctx := context.Background()

	libraryDir := t.TempDir()
	bookDir := filepath.Join(libraryDir, "Ann Author", "The Title")
	require.NoError(t, os.MkdirAll(bookDir, 0o755))

	library := &models.Library{Name: "Test Library", CoverAspectRatio: "audiobook", OrganizeFileStructure: true}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)
	_, err = db.NewInsert().Model(&models.LibraryPath{LibraryID: library.ID, Filepath: libraryDir}).Exec(ctx)
	require.NoError(t, err)

	book := &models.Book{
		LibraryID:       library.ID,
		Title:           "The Title",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "The Title",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        bookDir,
	}
	_, err = db.NewInsert().Model(book).Exec(ctx)
	require.NoError(t, err)
	author := &models.Person{Name: "Ann Author", LibraryID: library.ID, SortName: "Ann Author"}
	_, err = db.NewInsert().Model(author).Exec(ctx)
	require.NoError(t, err)
	_, err = db.NewInsert().Model(&models.Author{BookID: book.ID, PersonID: author.ID, SortOrder: 1}).Exec(ctx)
	require.NoError(t, err)

	return library, book, bookDir
}

// addTracks writes each path to disk and stores it as a Track of file, in
// order.
func addTracks(t *testing.T, db *bun.DB, file *models.File, paths ...string) {
	t.Helper()
	tracks := make([]*models.FileTrack, 0, len(paths))
	for i, path := range paths {
		require.NoError(t, os.WriteFile(path, []byte("mp3"), 0o644))
		tracks = append(tracks, &models.FileTrack{
			LibraryID:       file.LibraryID,
			FileID:          file.ID,
			SortOrder:       i + 1,
			Filepath:        path,
			FilesizeBytes:   3,
			DurationSeconds: 60,
		})
	}
	_, err := db.NewInsert().Model(&tracks).Exec(context.Background())
	require.NoError(t, err)
}

func postFileUpdate(t *testing.T, db *bun.DB, library *models.Library, fileID int, body string) {
	t.Helper()
	user := loadUserWithRole(t, db, setupTestUser(t, db, library.ID, true))
	req := httptest.NewRequest(http.MethodPost, "/books/files/"+strconv.Itoa(fileID), strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := executeRequestWithUser(t, setupTestServer(t, db), req, user)
	require.Equal(t, http.StatusOK, rr.Code, "response body: %s", rr.Body.String())
}

func TestUpdateFile_Narrators_MP3_OrganizesNarratorIntoName(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()

	library, book, bookDir := organizedAudioBook(t, db)
	mp3Path := filepath.Join(bookDir, "original.mp3")
	require.NoError(t, os.WriteFile(mp3Path, []byte("mp3"), 0o644))
	file := setupTestFile(t, db, book, models.FileTypeMP3, mp3Path)

	postFileUpdate(t, db, library, file.ID, `{"narrators": ["Nia Narrator"]}`)

	// An MP3 File takes narrators like an M4B, and organizing names it after
	// its narrator the same way.
	var updated models.File
	require.NoError(t, db.NewSelect().Model(&updated).Relation("Narrators").Where("f.id = ?", file.ID).Scan(ctx))
	require.Len(t, updated.Narrators, 1)
	assert.Equal(t, "The Title {Nia Narrator}.mp3", filepath.Base(updated.Filepath))
	_, err := os.Stat(updated.Filepath)
	require.NoError(t, err)
}

func TestUpdateFile_IsPreferredCover_MP3SharesTheAudiobookCategory(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()

	library, book := setupTestLibraryAndBook(t, db)
	dir := book.Filepath
	cover := func(name string) *string {
		filename := name + ".cover.jpg"
		require.NoError(t, os.WriteFile(filepath.Join(dir, filename), []byte("cover"), 0o644))
		return &filename
	}
	insert := func(fileType, name string, preferred bool) *models.File {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte("audio"), 0o644))
		file := &models.File{
			LibraryID: book.LibraryID, BookID: book.ID, FileType: fileType, FileRole: models.FileRoleMain,
			Filepath: path, FilesizeBytes: 5, CoverImageFilename: cover(name), IsPreferredCover: preferred,
		}
		_, err := db.NewInsert().Model(file).Exec(ctx)
		require.NoError(t, err)
		return file
	}
	m4b := insert(models.FileTypeM4B, "a.m4b", true)
	mp3 := insert(models.FileTypeMP3, "b.mp3", false)

	postFileUpdate(t, db, library, mp3.ID, `{"is_preferred_cover": true}`)

	// The MP3 and the M4B are both audiobook covers, so only one is preferred.
	var preferred []int
	require.NoError(t, db.NewSelect().Table("files").Column("id").Where("is_preferred_cover").Scan(ctx, &preferred))
	assert.Equal(t, []int{mp3.ID}, preferred)
	assert.NotContains(t, preferred, m4b.ID)
}

func TestUpdateFile_FileRole_DemotingMultiTrackFile_IsManualAndDeletesTracks(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()

	library, book := setupTestLibraryAndBook(t, db)
	first := filepath.Join(book.Filepath, "01.mp3")
	require.NoError(t, os.WriteFile(first, []byte("mp3"), 0o644))
	file := setupTestFile(t, db, book, models.FileTypeMP3, first)
	addTracks(t, db, file, first, filepath.Join(book.Filepath, "02.mp3"))
	_, err := db.NewUpdate().Model((*models.File)(nil)).Set("filesize_bytes = 6").Where("id = ?", file.ID).Exec(ctx)
	require.NoError(t, err)

	postFileUpdate(t, db, library, file.ID, `{"file_role": "supplement"}`)

	var updated models.File
	require.NoError(t, db.NewSelect().Model(&updated).Where("id = ?", file.ID).Scan(ctx))
	assert.Equal(t, models.FileRoleSupplement, updated.FileRole)
	require.NotNil(t, updated.FileRoleSource, "a role the user set is recorded as manual")
	assert.Equal(t, models.DataSourceManual, *updated.FileRoleSource)

	// A supplement has no Tracks; the File keeps only its first Track's
	// path, and its size and modification time, and the next Scan picks up
	// the rest.
	count, err := db.NewSelect().Model((*models.FileTrack)(nil)).Where("file_id = ?", file.ID).Count(ctx)
	require.NoError(t, err)
	assert.Zero(t, count)
	assert.Equal(t, int64(3), updated.FilesizeBytes)
	stat, err := os.Stat(first)
	require.NoError(t, err)
	require.NotNil(t, updated.FileModifiedAt)
	assert.WithinDuration(t, stat.ModTime(), *updated.FileModifiedAt, time.Second)
}

// A File of one file keeps the size and time it was scanned with when it
// becomes a supplement, so the next Scan still sees whether it changed.
func TestUpdateFile_FileRole_DemotingSingleFileKeepsScannedSize(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()

	library, book := setupTestLibraryAndBook(t, db)
	path := filepath.Join(book.Filepath, "book.pdf")
	require.NoError(t, os.WriteFile(path, []byte("pdf, since changed"), 0o644))
	file := setupTestFile(t, db, book, models.FileTypePDF, path)
	_, err := db.NewUpdate().Model((*models.File)(nil)).Set("filesize_bytes = 3").Where("id = ?", file.ID).Exec(ctx)
	require.NoError(t, err)

	postFileUpdate(t, db, library, file.ID, `{"file_role": "supplement"}`)

	var updated models.File
	require.NoError(t, db.NewSelect().Model(&updated).Where("id = ?", file.ID).Scan(ctx))
	assert.Equal(t, models.FileRoleSupplement, updated.FileRole)
	assert.Equal(t, int64(3), updated.FilesizeBytes)
}

func TestUpdateFile_FileRole_PromotingIsManual(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()

	library, book := setupTestLibraryAndBook(t, db)
	path := filepath.Join(book.Filepath, "interview.mp3")
	require.NoError(t, os.WriteFile(path, []byte("mp3"), 0o644))
	file := setupTestFile(t, db, book, models.FileTypeMP3, path)
	_, err := db.NewUpdate().Model(file).Set("file_role = ?", models.FileRoleSupplement).WherePK().Exec(ctx)
	require.NoError(t, err)

	postFileUpdate(t, db, library, file.ID, `{"file_role": "main"}`)

	var updated models.File
	require.NoError(t, db.NewSelect().Model(&updated).Where("id = ?", file.ID).Scan(ctx))
	assert.Equal(t, models.FileRoleMain, updated.FileRole)
	require.NotNil(t, updated.FileRoleSource)
	assert.Equal(t, models.DataSourceManual, *updated.FileRoleSource)
}

// A File of several Tracks renames every Track, never its first Track alone.
func TestUpdateFile_Name_MultiTrackFile_RenamesEveryTrack(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()

	library, book, bookDir := organizedAudioBook(t, db)
	first := filepath.Join(bookDir, "01.mp3")
	second := filepath.Join(bookDir, "02.mp3")
	require.NoError(t, os.WriteFile(first, []byte("mp3"), 0o644))
	file := setupTestFile(t, db, book, models.FileTypeMP3, first)
	addTracks(t, db, file, first, second)

	postFileUpdate(t, db, library, file.ID, `{"name": "New Name", "narrators": ["Nia Narrator"]}`)

	var updated models.File
	require.NoError(t, db.NewSelect().Model(&updated).Where("id = ?", file.ID).Scan(ctx))
	require.NotNil(t, updated.Name)
	assert.Equal(t, "New Name", *updated.Name)
	want := []string{
		filepath.Join(bookDir, "New Name {Nia Narrator} - 01.mp3"),
		filepath.Join(bookDir, "New Name {Nia Narrator} - 02.mp3"),
	}
	assert.Equal(t, want[0], updated.Filepath)
	for _, path := range want {
		_, err := os.Stat(path)
		require.NoError(t, err, "Track %s is renamed", path)
	}
	var paths []string
	require.NoError(t, db.NewSelect().Model((*models.FileTrack)(nil)).Column("filepath").Where("file_id = ?", file.ID).Order("sort_order").Scan(ctx, &paths))
	assert.Equal(t, want, paths)
}
