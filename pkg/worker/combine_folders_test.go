package worker

import (
	"net/http"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/models"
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
	rec := postJSON(tc.ctx, t, e, "/books/"+strconv.Itoa(byPath[paths[1]].BookID)+"/move-files",
		books.MoveFilesPayload{FileIDs: ids[1:], TargetBookID: &bookID})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	reader := tc.newReader()
	tc.exec(`INSERT INTO bookmarks (user_id, file_id, seconds) VALUES (?, ?, 1)`, reader.userID, ids[1])

	rec = postJSON(tc.ctx, t, e, "/books/"+strconv.Itoa(bookID)+"/combine-files", books.CombineFilesPayload{FileIDs: ids})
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
	tc.exec(`INSERT INTO bookmarks (user_id, file_id, seconds) VALUES (?, ?, 1)`, reader.userID, b.ID)

	e := newBooksServer(t, tc)
	rec := postJSON(tc.ctx, t, e, "/books/"+strconv.Itoa(a.BookID)+"/combine-files", books.CombineFilesPayload{FileIDs: []int{a.ID, b.ID}})
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	var bookmark models.Bookmark
	require.NoError(t, tc.db.NewSelect().Model(&bookmark).Scan(tc.ctx))
	assert.Equal(t, a.ID, bookmark.FileID)
	assert.InDelta(t, aDuration+1, bookmark.Seconds, 0.1)
}
