package books

import (
	"context"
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
	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// trackPathsOf returns the stored Track paths of a File, in play order.
func trackPathsOf(t *testing.T, db *bun.DB, fileID int) []string {
	t.Helper()
	var tracks []*models.FileTrack
	require.NoError(t, db.NewSelect().Model(&tracks).Where("ft.file_id = ?", fileID).Order("ft.sort_order ASC").Scan(context.Background()))
	return models.TrackPaths(tracks)
}

func assertGone(t *testing.T, path string) {
	t.Helper()
	_, err := os.Stat(path)
	assert.True(t, os.IsNotExist(err), "%s is deleted", path)
}

// Deleting a File of several Tracks deletes every Track, and the disc
// folders they leave empty, not only its first Track.
func TestDeleteFileAndCleanup_DeletesEveryTrack(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	library, book := setupTestLibraryAndBook(t, db)
	epub := testgen.WriteFile(t, book.Filepath, "book.epub", []byte("epub"))
	setupTestFile(t, db, book, models.FileTypeEPUB, epub)
	file := setupTrackFile(t, db, book, models.FileTypeMP3,
		testTrack{"CD 1/01.mp3", "one"},
		testTrack{"CD 2/01.mp3", "two"},
	)
	// Shisho's own files in a disc folder don't keep it.
	require.NoError(t, os.WriteFile(filepath.Join(book.Filepath, "CD 2", ".DS_Store"), nil, 0o644))

	result, err := NewService(db, appsettings.NewService(db)).DeleteFileAndCleanup(context.Background(), file.ID, library, map[string]struct{}{models.FileTypeEPUB: {}})
	require.NoError(t, err)
	assert.False(t, result.BookDeleted)

	assertGone(t, filepath.Join(book.Filepath, "CD 1", "01.mp3"))
	assertGone(t, filepath.Join(book.Filepath, "CD 2", "01.mp3"))
	assertGone(t, filepath.Join(book.Filepath, "CD 1"))
	assertGone(t, filepath.Join(book.Filepath, "CD 2"))
	assert.FileExists(t, epub, "the Book's other File stays")
}

// A Book deleted where Shisho doesn't own its folder deletes each File's
// Tracks one by one, every one of them.
func TestDeleteBookAndFiles_DeletesEveryTrack(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	library, book := setupTestLibraryAndBook(t, db)
	file := setupTrackFile(t, db, book, models.FileTypeMP3,
		testTrack{"01 First.mp3", "one"},
		testTrack{"02 Second.mp3", "two"},
	)
	other := testgen.WriteFile(t, book.Filepath, "notes.txt", []byte("not Shisho's"))

	_, err := NewService(db, appsettings.NewService(db)).DeleteBookAndFiles(context.Background(), book.ID, library)
	require.NoError(t, err)

	assertGone(t, filepath.Join(book.Filepath, "01 First.mp3"))
	assertGone(t, filepath.Join(book.Filepath, "02 Second.mp3"))
	assert.FileExists(t, other)
	assert.Empty(t, trackPathsOf(t, db, file.ID))
}

// organizedTrackFixture is a library that organizes its files, with a
// source Book and a target Book in their own folders.
type organizedTrackFixture struct {
	db      *bun.DB
	svc     *Service
	library *models.Library
	source  *models.Book
	target  *models.Book
}

func newOrganizedTrackFixture(t *testing.T) *organizedTrackFixture {
	t.Helper()
	ctx := context.Background()
	db := testdb.New(t)
	root := t.TempDir()
	library := &models.Library{Name: "Organized", CoverAspectRatio: "book", OrganizeFileStructure: true}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)
	_, err = db.NewInsert().Model(&models.LibraryPath{LibraryID: library.ID, Filepath: root}).Exec(ctx)
	require.NoError(t, err)
	newBook := func(title string) *models.Book {
		dir := filepath.Join(root, title)
		require.NoError(t, os.MkdirAll(dir, 0o755))
		book := &models.Book{
			LibraryID: library.ID, Title: title, TitleSource: models.DataSourceFilepath,
			SortTitle: title, SortTitleSource: models.DataSourceFilepath,
			AuthorSource: models.DataSourceFilepath, Filepath: dir,
		}
		_, err := db.NewInsert().Model(book).Exec(ctx)
		require.NoError(t, err)
		return book
	}
	f := &organizedTrackFixture{db: db, svc: NewService(db, appsettings.NewService(db)), library: library}
	f.source = newBook("Source")
	f.target = newBook("Target")
	// The source keeps a File, so the move leaves its folder in place.
	setupTestFile(t, db, f.source, models.FileTypeEPUB, testgen.WriteFile(t, f.source.Filepath, "book.epub", []byte("epub")))
	return f
}

func (f *organizedTrackFixture) move(t *testing.T, file *models.File) {
	t.Helper()
	_, err := f.svc.MoveFilesToBook(context.Background(), MoveFilesOptions{
		FileIDs: []int{file.ID}, TargetBookID: &f.target.ID, LibraryID: f.library.ID,
	})
	require.NoError(t, err)
}

// A File of one Track that moves to another Book's folder takes its Track
// row with it, so playback and downloads find it there.
func TestMoveFilesToBook_Organized_SingleTrackFollowsItsFile(t *testing.T) {
	t.Parallel()
	f := newOrganizedTrackFixture(t)
	file := setupTrackFile(t, f.db, f.source, models.FileTypeMP3, testTrack{"interview.mp3", "mp3"})

	f.move(t, file)

	moved := filepath.Join(f.target.Filepath, "interview.mp3")
	assert.FileExists(t, moved)
	var stored models.File
	require.NoError(t, f.db.NewSelect().Model(&stored).Where("id = ?", file.ID).Scan(context.Background()))
	assert.Equal(t, moved, stored.Filepath)
	assert.Equal(t, []string{moved}, trackPathsOf(t, f.db, file.ID))
}

// A File of several Tracks moves to the target Book's folder with
// organized Track names, keeping its id, and the disc folders it leaves
// empty in the source Book are removed.
func TestMoveFilesToBook_Organized_SeveralTracksMoveWithOrganizedNames(t *testing.T) {
	t.Parallel()
	f := newOrganizedTrackFixture(t)
	file := setupTrackFile(t, f.db, f.source, models.FileTypeMP3,
		testTrack{"CD 1/01.mp3", "one"},
		testTrack{"CD 2/01.mp3", "two"},
	)
	addNarrator(t, f.db, file, "Nan Narrator")
	testgen.WriteFile(t, filepath.Join(f.source.Filepath, "CD 1"), "01.mp3.cover.jpg", []byte("cover"))
	testgen.WriteFile(t, filepath.Join(f.source.Filepath, "CD 1"), "01.mp3.metadata.json", []byte("{}"))
	setCover(t, f.db, file, "01.mp3.cover.jpg")

	f.move(t, file)

	want := []string{
		filepath.Join(f.target.Filepath, "Target {Nan Narrator} - 01.mp3"),
		filepath.Join(f.target.Filepath, "Target {Nan Narrator} - 02.mp3"),
	}
	assert.Equal(t, want, trackPathsOf(t, f.db, file.ID))
	for i, content := range []string{"one", "two"} {
		data, err := os.ReadFile(want[i])
		require.NoError(t, err)
		assert.Equal(t, content, string(data))
	}
	stored := storedFile(t, f.db, file.ID)
	assert.Equal(t, f.target.ID, stored.BookID)
	assert.Equal(t, want[0], stored.Filepath)
	require.NotNil(t, stored.CoverImageFilename)
	assert.Equal(t, "Target {Nan Narrator} - 01.mp3.cover.jpg", *stored.CoverImageFilename)
	assert.FileExists(t, want[0]+".cover.jpg")
	assert.FileExists(t, want[0]+".metadata.json")
	assertGone(t, filepath.Join(f.source.Filepath, "CD 1"))
	assertGone(t, filepath.Join(f.source.Filepath, "CD 2"))
	assert.FileExists(t, filepath.Join(f.source.Filepath, "book.epub"))
}

// Two Files of several Tracks that move together, as when two Books merge,
// never take the same names, so neither overwrites the other's audio.
func TestMoveFilesToBook_Organized_TwoFilesOfTracksKeepTheirAudio(t *testing.T) {
	t.Parallel()
	f := newOrganizedTrackFixture(t)
	first := setupTrackFile(t, f.db, f.source, models.FileTypeMP3,
		testTrack{"A/01.mp3", "a1"},
		testTrack{"A/02.mp3", "a2"},
	)
	second := setupTrackFile(t, f.db, f.source, models.FileTypeMP3,
		testTrack{"B/01.mp3", "b1"},
		testTrack{"B/02.mp3", "b2"},
	)

	_, err := f.svc.MoveFilesToBook(context.Background(), MoveFilesOptions{
		FileIDs: []int{first.ID, second.ID}, TargetBookID: &f.target.ID, LibraryID: f.library.ID,
	})
	require.NoError(t, err)

	seen := map[string]bool{}
	for _, tc := range []struct {
		file     *models.File
		contents []string
	}{{first, []string{"a1", "a2"}}, {second, []string{"b1", "b2"}}} {
		paths := trackPathsOf(t, f.db, tc.file.ID)
		require.Len(t, paths, 2)
		for i, p := range paths {
			assert.False(t, seen[p], "%s is taken twice", p)
			seen[p] = true
			data, err := os.ReadFile(p)
			require.NoError(t, err)
			assert.Equal(t, tc.contents[i], string(data))
		}
	}
}

// With Organize file structure off, a File of several Tracks changes Book
// and stays where it is on disk.
func TestMoveFilesToBook_NotOrganized_SeveralTracksStayOnDisk(t *testing.T) {
	t.Parallel()
	f := newOrganizedTrackFixture(t)
	_, err := f.db.NewUpdate().Model(f.library).Set("organize_file_structure = ?", false).WherePK().Exec(context.Background())
	require.NoError(t, err)
	file := setupTrackFile(t, f.db, f.source, models.FileTypeMP3,
		testTrack{"CD 1/01.mp3", "one"},
		testTrack{"CD 2/01.mp3", "two"},
	)
	before := trackPathsOf(t, f.db, file.ID)

	f.move(t, file)

	for _, path := range before {
		assert.FileExists(t, path)
	}
	stored := storedFile(t, f.db, file.ID)
	assert.Equal(t, f.target.ID, stored.BookID)
	assert.Equal(t, before[0], stored.Filepath)
	assert.Equal(t, before, trackPathsOf(t, f.db, file.ID))
}

// mergingScanner stands in for the scan of a promoted audio supplement that
// joins the File beside it: the promoted File's row goes, and the scan
// returns the File it joined.
type mergingScanner struct {
	db   *bun.DB
	into *models.File
}

func (s *mergingScanner) Scan(ctx context.Context, opts ScanOptions) (*ScanResult, error) {
	if _, err := s.db.NewDelete().Model((*models.File)(nil)).Where("id = ?", opts.FileID).Exec(ctx); err != nil {
		return nil, err
	}
	return &ScanResult{File: s.into}, nil
}

// A promoted supplement whose scan merges it into another File answers with
// that File, not an error for the id that's gone.
func TestUpdateFile_PromotedFileMergedByItsScan(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	library, book := setupTestLibraryAndBook(t, db)
	first := setupTrackFile(t, db, book, models.FileTypeMP3, testTrack{"01.mp3", "one"})
	second := setupTestFile(t, db, book, models.FileTypeMP3, testgen.WriteFile(t, book.Filepath, "02.mp3", []byte("two")))
	second.FileRole = models.FileRoleSupplement
	_, err := db.NewUpdate().Model(second).Column("file_role").WherePK().Exec(t.Context())
	require.NoError(t, err)
	user := loadUserWithRole(t, db, setupTestUser(t, db, library.ID, true))

	req := httptest.NewRequest(http.MethodPost, "/books/files/"+strconv.Itoa(second.ID), strings.NewReader(`{"file_role":"main"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rr := executeRequestWithUser(t, setupTestServerWithScanner(t, db, &mergingScanner{db: db, into: first}), req, user)

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	var got models.File
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &got))
	assert.Equal(t, first.ID, got.ID)
}

// Deleting a Book in an organized library deletes the Tracks of a File moved
// to it that stayed in another Book's folder, not only its own folder.
func TestDeleteBookAndFiles_Organized_DeletesTracksOutsideItsFolder(t *testing.T) {
	t.Parallel()
	f := newOrganizedTrackFixture(t)
	file := setupTrackFile(t, f.db, f.source, models.FileTypeMP3,
		testTrack{"CD 1/01.mp3", "one"},
		testTrack{"CD 2/01.mp3", "two"},
	)
	paths := trackPathsOf(t, f.db, file.ID)
	f.move(t, file)

	_, err := f.svc.DeleteBookAndFiles(context.Background(), f.target.ID, f.library)
	require.NoError(t, err)

	for _, path := range paths {
		assertGone(t, path)
	}
	assert.FileExists(t, filepath.Join(f.source.Filepath, "book.epub"))
}

// A library root named like a disc folder is never removed when the last
// Track in it is deleted.
func TestDeleteFileFromDisk_KeepsLibraryRootNamedLikeADisc(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := testdb.New(t)
	root := filepath.Join(t.TempDir(), "Disk 1")
	require.NoError(t, os.MkdirAll(root, 0o755))
	library := &models.Library{Name: "Discs", CoverAspectRatio: "book"}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)
	_, err = db.NewInsert().Model(&models.LibraryPath{LibraryID: library.ID, Filepath: root}).Exec(ctx)
	require.NoError(t, err)
	path := testgen.WriteFile(t, root, "Loose.mp3", []byte("mp3"))
	book := &models.Book{
		LibraryID: library.ID, Title: "Loose", TitleSource: models.DataSourceFilepath,
		SortTitle: "Loose", SortTitleSource: models.DataSourceFilepath,
		AuthorSource: models.DataSourceFilepath, Filepath: path,
	}
	_, err = db.NewInsert().Model(book).Exec(ctx)
	require.NoError(t, err)
	file := setupTestFile(t, db, book, models.FileTypeMP3, path)

	require.NoError(t, NewService(db, appsettings.NewService(db)).deleteFileFromDisk(ctx, file))

	assertGone(t, path)
	assert.DirExists(t, root)
}
