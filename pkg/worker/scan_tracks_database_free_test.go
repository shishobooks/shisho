package worker

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// trackReadWatch records, for each audio file the worker reads, whether
// another query could use the database meanwhile.
type trackReadWatch struct {
	mu      sync.Mutex
	reads   int
	blocked []string
}

// watchTrackReads makes every Track read of tc's worker run a query of its
// own first. tc's database has one connection, as the server's does, so the
// query times out when the read happens inside a transaction, which would
// hold up every other request while the disk is read. The timeout is far
// past any short transaction another goroutine of the scan might hold, so a
// busy machine doesn't trip it.
func watchTrackReads(tc *testContext) *trackReadWatch {
	watch := &trackReadWatch{}
	tc.worker.beforeParseAudioTrack = func(path string) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var n int
		err := tc.db.NewSelect().Table("books").ColumnExpr("COUNT(*)").Scan(ctx, &n)
		watch.mu.Lock()
		defer watch.mu.Unlock()
		watch.reads++
		if err != nil {
			watch.blocked = append(watch.blocked, path+": "+err.Error())
		}
	}
	return watch
}

// take returns how many Tracks were read since the last call, and those read
// with the database held, and starts counting again.
func (w *trackReadWatch) take() (int, []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	reads, blocked := w.reads, w.blocked
	w.reads, w.blocked = 0, nil
	return reads, blocked
}

// A Scan that merges the Files of a split M4B into one reads the Tracks with
// no transaction open.
func TestScanTracks_MergeReadsTracksWithTheDatabaseFree(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContextWithOneConnection(t)
	watch := watchTrackReads(tc)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Split Book")
	// Different narrators keep the parts apart at first, as two Files.
	testgen.GenerateM4B(t, dir, "Part 1.m4b", testgen.M4BOptions{Title: "Split Book", Composer: "Narrator", Duration: 2})
	part2 := testgen.GenerateM4B(t, dir, "Part 2.m4b", testgen.M4BOptions{Title: "Split Book", Composer: "Someone Else", Duration: 2})
	require.NoError(t, tc.runScan())
	require.Len(t, tc.mainAudioFiles(), 2)
	reads, blocked := watch.take()
	assert.Positive(t, reads)
	assert.Empty(t, blocked, "Tracks read while a transaction held the database")

	// Now the second part names the same narrator, so the Files merge.
	require.NoError(t, os.Remove(part2))
	testgen.GenerateM4B(t, dir, "Part 2.m4b", testgen.M4BOptions{Title: "Split Book", Composer: "Narrator", Duration: 2})
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, []string{"Part 1.m4b", "Part 2.m4b"}, trackNames(files[0]))
	reads, blocked = watch.take()
	assert.Positive(t, reads, "the merge reads the changed Track")
	assert.Empty(t, blocked, "Tracks read while a transaction held the database")
}

// A Split and a Combine read the Tracks, to name the Files, to find a
// length never stored, and to scan them again, with no transaction open.
func TestSplitAndCombine_ReadTracksWithTheDatabaseFree(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContextWithOneConnection(t)
	e := newBooksServer(t, tc)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Free Book")
	for _, tr := range []string{"1", "2"} {
		testgen.GenerateMP3(t, dir, "0"+tr+".mp3", testgen.MP3Options{Album: "Free Book", Track: tr, Disc: "1", Duration: 1, HasCover: tr == "1"})
	}
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	file := files[0]
	watch := watchTrackReads(tc)

	rec := postJSON(tc.ctx, t, e, "/books/files/"+strconv.Itoa(file.ID)+"/split", nil)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	files = tc.mainAudioFiles()
	require.Len(t, files, 2)
	reads, blocked := watch.take()
	assert.Positive(t, reads, "the Split reads the Tracks")
	assert.Empty(t, blocked, "Tracks read while a transaction held the database")

	ids := []int{file.ID}
	for _, f := range files {
		if f.ID != file.ID {
			ids = append(ids, f.ID)
		}
	}
	// The first File's length is read from disk.
	tc.exec(`UPDATE file_tracks SET duration_seconds = 0 WHERE file_id = ?`, file.ID)
	tc.exec(`UPDATE files SET audiobook_duration_seconds = NULL WHERE id = ?`, file.ID)
	rec = postJSON(tc.ctx, t, e, "/books/"+strconv.Itoa(file.BookID)+"/combine-files", books.CombineFilesPayload{FileIDs: ids})
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	require.Len(t, tc.mainAudioFiles(), 1)
	reads, blocked = watch.take()
	assert.Positive(t, reads, "the Combine's scan reads the Tracks")
	assert.Empty(t, blocked, "Tracks read while a transaction held the database")
}
