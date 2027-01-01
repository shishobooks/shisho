package worker

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/sidecar"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// combineAcrossBooks scans parts that land in separate Books, moves every
// part's File into the first part's Book, as a user merging Books does, and
// combines them in that order. It returns the combined File's id and the
// first part's duration.
func combineAcrossBooks(t *testing.T, tc *testContext, paths []string) (int, float64) {
	t.Helper()
	e := newBooksServer(t, tc)
	require.NoError(t, tc.runScan())
	byPath := map[string]*models.File{}
	for _, f := range tc.mainAudioFiles() {
		byPath[f.Filepath] = f
	}
	ids := make([]int, len(paths))
	for i, p := range paths {
		require.NotNil(t, byPath[p], p)
		ids[i] = byPath[p].ID
	}
	bookID := byPath[paths[0]].BookID
	for _, p := range paths[1:] {
		require.NotEqual(t, bookID, byPath[p].BookID, "each part starts as a Book of its own")
	}
	for i, p := range paths[1:] {
		rec := postJSON(tc.ctx, t, e, "/books/"+strconv.Itoa(byPath[p].BookID)+"/move-files",
			books.MoveFilesPayload{FileIDs: []int{ids[i+1]}, TargetBookID: &bookID})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	}

	reader := tc.newReader()
	tc.exec(`INSERT INTO annotations (user_id, file_id, seconds, kind, source) VALUES (?, ?, 1, 'bookmark', 'web')`, reader.userID, ids[1])

	rec := postJSON(tc.ctx, t, e, "/books/"+strconv.Itoa(bookID)+"/combine-files", books.CombineFilesPayload{FileIDs: ids})
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	return ids[0], *byPath[paths[0]].AudiobookDurationSeconds
}

// assertCombinedHolds checks that the library has one main audiobook File,
// the combined one, with Tracks named names in order, and that the bookmark
// on the second part moved past the first part.
func assertCombinedHolds(t *testing.T, tc *testContext, id int, firstDuration float64, names []string) {
	t.Helper()
	files := tc.mainAudioFiles()
	require.Len(t, files, 1, "no part becomes a File of its own again")
	combined := files[0]
	assert.Equal(t, id, combined.ID)
	assert.Equal(t, models.FileGroupingCombined, combined.Grouping)
	assert.Equal(t, names, trackNames(combined))
	var bookmark models.Bookmark
	require.NoError(t, tc.db.NewSelect().Model(&bookmark).Scan(tc.ctx))
	assert.Equal(t, id, bookmark.FileID)
	assert.InDelta(t, firstDuration+1, bookmark.Seconds, 0.01)
}

// Parts in folders of their own, which a Scan makes separate Books, can be
// combined once the user puts them in one Book, and later Scans keep the
// File whole although its Tracks sit in two Book folders.
func TestCombineAudioFiles_AcrossBookFolders(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	one := testgen.GenerateM4B(t, testgen.CreateSubDir(t, libraryPath, "Saga Part 1"), "Saga Part 1.m4b", testgen.M4BOptions{Title: "Saga Part 1", Duration: 2})
	two := testgen.GenerateM4B(t, testgen.CreateSubDir(t, libraryPath, "Saga Part 2"), "Saga Part 2.m4b", testgen.M4BOptions{Title: "Saga Part 2", Duration: 2})

	id, first := combineAcrossBooks(t, tc, []string{one, two})
	names := []string{"Saga Part 1.m4b", "Saga Part 2.m4b"}
	assertCombinedHolds(t, tc, id, first, names)

	require.NoError(t, tc.runScan())
	assertCombinedHolds(t, tc, id, first, names)

	// A Track that changes in the second folder is read again, and the File
	// keeps both.
	testgen.GenerateM4B(t, filepath.Dir(two), "Saga Part 2.m4b", testgen.M4BOptions{Title: "Saga Part 2", Duration: 3})
	require.NoError(t, tc.runScan())
	assertCombinedHolds(t, tc, id, first, names)
	files := tc.mainAudioFiles()
	assert.InDelta(t, first+3, *files[0].AudiobookDurationSeconds, 0.6)

	// So does a rescan of the File alone.
	_, err := tc.worker.scanFileByID(tc.ctx, ScanOptions{FileID: id, ForceRefresh: true}, nil)
	require.NoError(t, err)
	assertCombinedHolds(t, tc, id, first, names)

	// And a rescan of the second Track's path, as the library monitor makes
	// when it changes, reads it again.
	testgen.GenerateM4B(t, filepath.Dir(two), "Saga Part 2.m4b", testgen.M4BOptions{Title: "Saga Part 2", Duration: 4})
	_, err = tc.worker.scanFileByPath(tc.ctx, ScanOptions{FilePath: two, LibraryID: 1}, nil)
	require.NoError(t, err)
	assertCombinedHolds(t, tc, id, first, names)
	files = tc.mainAudioFiles()
	assert.InDelta(t, first+4, *files[0].AudiobookDurationSeconds, 0.6)
}

// Files directly in a library folder are each a Book of their own; once
// the user puts them in one Book they can be combined, and later Scans
// neither split them nor make a File of the second.
func TestCombineAudioFiles_InALibraryFolder(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	one := testgen.GenerateM4B(t, libraryPath, "Saga Part 1.m4b", testgen.M4BOptions{Title: "Saga Part 1", Duration: 2})
	two := testgen.GenerateM4B(t, libraryPath, "Saga Part 2.m4b", testgen.M4BOptions{Title: "Saga Part 2", Duration: 2})

	id, first := combineAcrossBooks(t, tc, []string{one, two})
	names := []string{"Saga Part 1.m4b", "Saga Part 2.m4b"}
	assertCombinedHolds(t, tc, id, first, names)

	logs := tc.runScanWithJob()
	assert.Empty(t, warningsFor(logs, two), "the second Track isn't scanned as a File")
	assertCombinedHolds(t, tc, id, first, names)

	// A rescan of the second Track's path, as the library monitor makes,
	// scans the File rather than making the Track a File.
	_, err := tc.worker.scanFileByPath(tc.ctx, ScanOptions{FilePath: two, LibraryID: 1}, nil)
	require.NoError(t, err)
	assertCombinedHolds(t, tc, id, first, names)
}

// A File whose length was never stored is read from disk when combined, so
// the reading record of the Files after it lands where they start.
func TestCombineAudioFiles_ReadsAnUnknownLength(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Two Narrators")
	partA := testgen.GenerateM4B(t, dir, "A.m4b", testgen.M4BOptions{Title: "Two Narrators", Composer: "One Narrator", Duration: 3})
	partB := testgen.GenerateM4B(t, dir, "B.m4b", testgen.M4BOptions{Title: "Two Narrators", Composer: "Other Narrator", Duration: 2})
	require.NoError(t, tc.runScan())
	byPath := map[string]*models.File{}
	for _, f := range tc.mainAudioFiles() {
		byPath[f.Filepath] = f
	}
	a, b := byPath[partA], byPath[partB]
	require.NotNil(t, a)
	require.NotNil(t, b)
	aDuration := *a.AudiobookDurationSeconds
	tc.exec(`UPDATE file_tracks SET duration_seconds = 0 WHERE file_id = ?`, a.ID)
	tc.exec(`UPDATE files SET audiobook_duration_seconds = NULL WHERE id = ?`, a.ID)
	reader := tc.newReader()
	tc.exec(`INSERT INTO annotations (user_id, file_id, seconds, kind, source) VALUES (?, ?, 1, 'bookmark', 'web')`, reader.userID, b.ID)

	e := newBooksServer(t, tc)
	rec := postJSON(tc.ctx, t, e, "/books/"+strconv.Itoa(a.BookID)+"/combine-files", books.CombineFilesPayload{FileIDs: []int{a.ID, b.ID}})
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	var bookmark models.Bookmark
	require.NoError(t, tc.db.NewSelect().Model(&bookmark).Scan(tc.ctx))
	assert.Equal(t, a.ID, bookmark.FileID)
	assert.InDelta(t, aDuration+1, bookmark.Seconds, 0.1)
}

// A File combined from files directly in a library folder keeps its other
// Tracks when its first one is deleted, whether a Scan of the library or a
// rescan of the File finds it gone.
func TestCombineAudioFiles_InALibraryFolderLosesItsFirstTrack(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)

	for _, rescan := range []string{"library", "file"} {
		t.Run(rescan, func(t *testing.T) {
			t.Parallel()
			tc := newTestContext(t)
			libraryPath := testgen.TempLibraryDir(t)
			tc.createLibrary([]string{libraryPath})
			one := testgen.GenerateM4B(t, libraryPath, "Saga Part 1.m4b", testgen.M4BOptions{Title: "Saga Part 1", Duration: 2})
			two := testgen.GenerateM4B(t, libraryPath, "Saga Part 2.m4b", testgen.M4BOptions{Title: "Saga Part 2", Duration: 2})
			three := testgen.GenerateM4B(t, libraryPath, "Saga Part 3.m4b", testgen.M4BOptions{Title: "Saga Part 3", Duration: 2})
			id, _ := combineAcrossBooks(t, tc, []string{one, two, three})

			require.FileExists(t, sidecar.BookSidecarPath(one))
			require.NoError(t, os.Remove(one))
			if rescan == "library" {
				require.NoError(t, tc.runScan())
			} else {
				_, err := tc.worker.scanFileByID(tc.ctx, ScanOptions{FileID: id}, nil)
				require.NoError(t, err)
			}

			files := tc.mainAudioFiles()
			require.Len(t, files, 1)
			assert.Equal(t, id, files[0].ID)
			assert.Equal(t, two, files[0].Filepath)
			assert.Equal(t, []string{"Saga Part 2.m4b", "Saga Part 3.m4b"}, trackNames(files[0]))
			// The Book's sidecar, kept beside its File, moves with it.
			assert.FileExists(t, sidecar.BookSidecarPath(two))
			assert.NoFileExists(t, sidecar.BookSidecarPath(one))

			// The next Scan leaves it as it is.
			require.NoError(t, tc.runScan())
			files = tc.mainAudioFiles()
			require.Len(t, files, 1)
			assert.Equal(t, id, files[0].ID)
			assert.Equal(t, []string{"Saga Part 2.m4b", "Saga Part 3.m4b"}, trackNames(files[0]))
		})
	}
}

// A Scan regroups the Book folders of a File combined across them each on
// its own, at once. The folder regrouped after another stored the File's
// changed Track sees nothing changed, and must not hide from the File's
// scan that it did.
func TestCombineAudioFiles_AcrossBookFoldersStaysChangedForItsScan(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	one := testgen.GenerateM4B(t, testgen.CreateSubDir(t, libraryPath, "Saga Part 1"), "Saga Part 1.m4b", testgen.M4BOptions{Title: "Saga Part 1", Duration: 2})
	two := testgen.GenerateM4B(t, testgen.CreateSubDir(t, libraryPath, "Saga Part 2"), "Saga Part 2.m4b", testgen.M4BOptions{Title: "Saga Part 2", Duration: 2})
	id, _ := combineAcrossBooks(t, tc, []string{one, two})

	testgen.GenerateM4B(t, filepath.Dir(two), "Saga Part 2.m4b", testgen.M4BOptions{Title: "Saga Part 2", Duration: 3})
	library, err := tc.libraryService.RetrieveLibrary(tc.ctx, libraries.RetrieveLibraryOptions{ID: &[]int{1}[0]})
	require.NoError(t, err)
	ctx := withAudioPlans(tc.ctx)
	var mu sync.Mutex
	noLog := func(string, logger.Data) {}
	for _, dir := range []string{filepath.Dir(one), filepath.Dir(two)} {
		_, err := tc.worker.regroupAudioBookDir(ctx, library, dir, nil, nil, &mu, noLog, noLog)
		require.NoError(t, err)
	}

	plan := audioPlansFrom(ctx).forFile(id)
	require.NotNil(t, plan)
	assert.True(t, plan.changed)
}

// A File whose length was read only when combined, and one only of whose
// Tracks has a known length, are handled by what is on disk: a position
// kept as a percentage alone lands where it was, and a File before the last
// one whose length can't be read is refused.
func TestCombineAudioFiles_UnknownLengths(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)

	setup := func(t *testing.T) (*testContext, *models.File, *models.File) {
		t.Helper()
		tc := newTestContext(t)
		libraryPath := testgen.TempLibraryDir(t)
		tc.createLibrary([]string{libraryPath})
		dir := testgen.CreateSubDir(t, libraryPath, "Two Narrators")
		partA := testgen.GenerateM4B(t, dir, "A.m4b", testgen.M4BOptions{Title: "Two Narrators", Composer: "One Narrator", Duration: 3})
		partB := testgen.GenerateM4B(t, dir, "B.m4b", testgen.M4BOptions{Title: "Two Narrators", Composer: "Other Narrator", Duration: 2})
		require.NoError(t, tc.runScan())
		byPath := map[string]*models.File{}
		for _, f := range tc.mainAudioFiles() {
			byPath[f.Filepath] = f
		}
		require.NotNil(t, byPath[partA])
		require.NotNil(t, byPath[partB])
		return tc, byPath[partA], byPath[partB]
	}
	forget := func(tc *testContext, ids ...int) {
		for _, id := range ids {
			tc.exec(`UPDATE file_tracks SET duration_seconds = 0 WHERE file_id = ?`, id)
			tc.exec(`UPDATE files SET audiobook_duration_seconds = NULL WHERE id = ?`, id)
		}
	}
	combine := func(t *testing.T, tc *testContext, a, b *models.File) *httptest.ResponseRecorder {
		t.Helper()
		e := newBooksServer(t, tc)
		return postJSON(tc.ctx, t, e, "/books/"+strconv.Itoa(a.BookID)+"/combine-files", books.CombineFilesPayload{FileIDs: []int{a.ID, b.ID}})
	}

	for _, on := range []string{"first", "second"} {
		t.Run("a percentage on the "+on+" File", func(t *testing.T) {
			t.Parallel()
			tc, a, b := setup(t)
			aDuration, bDuration := *a.AudiobookDurationSeconds, *b.AudiobookDurationSeconds
			forget(tc, a.ID, b.ID)
			reader := tc.newReader()
			at, want := a.ID, 0.5*aDuration/(aDuration+bDuration)
			if on == "second" {
				at, want = b.ID, (aDuration+0.5*bDuration)/(aDuration+bDuration)
			}
			tc.exec(`INSERT INTO reading_positions (user_id, file_id, percentage, source, occurred_at) VALUES (?, ?, 0.5, 'web', ?)`,
				reader.userID, at, time.Now().UTC())

			rec := combine(t, tc, a, b)
			require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

			var position models.ReadingPosition
			require.NoError(t, tc.db.NewSelect().Model(&position).Scan(tc.ctx))
			assert.Equal(t, a.ID, position.FileID)
			assert.InDelta(t, want, position.Percentage, 0.02)
		})
	}

	t.Run("a Track of unknown length in a File before the last", func(t *testing.T) {
		t.Parallel()
		tc, a, b := setup(t)
		// The File gains a second Track no one can read.
		broken := filepath.Join(filepath.Dir(a.Filepath), "A2.m4b")
		require.NoError(t, os.WriteFile(broken, []byte("not audio"), 0o600))
		tc.exec(`INSERT INTO file_tracks (file_id, library_id, filepath, sort_order, filesize_bytes, duration_seconds, created_at, updated_at) VALUES (?, 1, ?, 1, 9, 0, ?, ?)`,
			a.ID, broken, time.Now().UTC(), time.Now().UTC())

		rec := combine(t, tc, a, b)
		assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	})
}

// A Track in a folder taken out of the library leaves the File combined
// across folders, as a File in that folder would leave the library.
func TestCombineAudioFiles_AcrossBookFoldersDropsATrackOutsideTheLibrary(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	kept := testgen.TempLibraryDir(t)
	removed := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{kept, removed})
	one := testgen.GenerateM4B(t, testgen.CreateSubDir(t, kept, "Saga Part 1"), "Saga Part 1.m4b", testgen.M4BOptions{Title: "Saga Part 1", Duration: 2})
	two := testgen.GenerateM4B(t, testgen.CreateSubDir(t, removed, "Saga Part 2"), "Saga Part 2.m4b", testgen.M4BOptions{Title: "Saga Part 2", Duration: 2})
	id, _ := combineAcrossBooks(t, tc, []string{one, two})

	tc.exec(`DELETE FROM library_paths WHERE filepath = ?`, removed)
	require.NoError(t, tc.runScan())

	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, id, files[0].ID)
	assert.Equal(t, []string{"Saga Part 1.m4b"}, trackNames(files[0]))
}

// A File edited while its regroup reads its Tracks keeps them all: the
// regroup is refused as stale, and the File's scan stops there rather than
// deleting the File for its first Track being gone.
func TestCombineAudioFiles_InALibraryFolderEditedWhileRegrouped(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	one := testgen.GenerateM4B(t, libraryPath, "Saga Part 1.m4b", testgen.M4BOptions{Title: "Saga Part 1", Duration: 2})
	two := testgen.GenerateM4B(t, libraryPath, "Saga Part 2.m4b", testgen.M4BOptions{Title: "Saga Part 2", Duration: 2})
	id, _ := combineAcrossBooks(t, tc, []string{one, two})

	require.NoError(t, os.Remove(one))
	// A changed Track is read, and the File is edited meanwhile.
	testgen.GenerateM4B(t, libraryPath, "Saga Part 2.m4b", testgen.M4BOptions{Title: "Saga Part 2", Duration: 3})
	var once sync.Once
	tc.worker.beforeParseAudioTrack = func(string) {
		once.Do(func() { tc.exec(`UPDATE files SET updated_at = ? WHERE id = ?`, time.Now().Add(time.Minute).UTC(), id) })
	}
	_, err := tc.worker.scanFileByID(tc.ctx, ScanOptions{FileID: id}, nil)
	require.Error(t, err)

	files := tc.mainAudioFiles()
	require.Len(t, files, 1, "the File is kept")
	assert.Equal(t, id, files[0].ID)

	// The next scan finishes the regroup.
	tc.worker.beforeParseAudioTrack = nil
	_, err = tc.worker.scanFileByID(tc.ctx, ScanOptions{FileID: id}, nil)
	require.NoError(t, err)
	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, []string{"Saga Part 2.m4b"}, trackNames(files[0]))
}

// A File combined from a file in a library folder and one in a Book folder
// moves to the second when the first is deleted, and its Book's sidecar,
// kept beside the first, moves with it.
func TestCombineAudioFiles_FromALibraryFolderAndABookFolderLosesItsFirstTrack(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	one := testgen.GenerateM4B(t, libraryPath, "Saga Part 1.m4b", testgen.M4BOptions{Title: "Saga Part 1", Duration: 2})
	two := testgen.GenerateM4B(t, testgen.CreateSubDir(t, libraryPath, "Saga Part 2"), "Saga Part 2.m4b", testgen.M4BOptions{Title: "Saga Part 2", Duration: 2})
	id, _ := combineAcrossBooks(t, tc, []string{one, two})
	require.FileExists(t, sidecar.BookSidecarPath(one))

	require.NoError(t, os.Remove(one))
	require.NoError(t, tc.runScan())

	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, id, files[0].ID)
	assert.Equal(t, []string{"Saga Part 2.m4b"}, trackNames(files[0]))
	assert.NoFileExists(t, sidecar.BookSidecarPath(one))
}

// A File combined from files directly in two library folders keeps only
// the Track of the folder left when the other is taken out of the library,
// whichever held its first Track.
func TestCombineAudioFiles_InTwoLibraryFoldersLosesOne(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)

	for _, removed := range []int{0, 1} {
		t.Run("taking out folder "+strconv.Itoa(removed+1), func(t *testing.T) {
			t.Parallel()
			tc := newTestContext(t)
			roots := []string{testgen.TempLibraryDir(t), testgen.TempLibraryDir(t)}
			tc.createLibrary(roots)
			one := testgen.GenerateM4B(t, roots[0], "Saga Part 1.m4b", testgen.M4BOptions{Title: "Saga Part 1", Duration: 2})
			two := testgen.GenerateM4B(t, roots[1], "Saga Part 2.m4b", testgen.M4BOptions{Title: "Saga Part 2", Duration: 2})
			id, _ := combineAcrossBooks(t, tc, []string{one, two})

			tc.exec(`DELETE FROM library_paths WHERE filepath = ?`, roots[removed])
			require.NoError(t, tc.runScan())

			kept := []string{"Saga Part 2.m4b", "Saga Part 1.m4b"}[removed]
			files := tc.mainAudioFiles()
			require.Len(t, files, 1)
			assert.Equal(t, id, files[0].ID)
			assert.Equal(t, []string{kept}, trackNames(files[0]))
		})
	}
}
