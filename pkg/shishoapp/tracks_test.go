package shishoapp

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// addTracks writes a File's Tracks under dir, each holding its own name,
// and stores them for file in play order.
func (f *fixture) addTracks(fileID, libraryID int, dir string, names ...string) {
	f.t.Helper()
	for i, name := range names {
		path := filepath.Join(dir, name)
		require.NoError(f.t, os.WriteFile(path, []byte(name), 0o600))
		f.exec(`INSERT INTO file_tracks (library_id, file_id, sort_order, filepath, filesize_bytes, duration_seconds) VALUES (?, ?, ?, ?, ?, 1)`,
			libraryID, fileID, i+1, path, len(name))
	}
}

// trackLibrary fills Library 1 with Dune, which has an EPUB and an M4B of
// two Tracks, Emma, whose only File is an MP3 of two Tracks, and an
// Interview, an MP3 of one Track.
func (f *fixture) trackLibrary() {
	f.t.Helper()
	dir := f.t.TempDir()
	f.addLibrary(1, "Mine")
	f.addBook(1, 1, "Dune")
	f.addBook(2, 1, "Emma")
	f.addBook(3, 1, "Interview")
	ebook := filepath.Join(dir, "dune.epub")
	require.NoError(f.t, os.WriteFile(ebook, []byte("epub bytes"), 0o600))
	f.exec(`INSERT INTO files (id, library_id, book_id, filepath, file_type, filesize_bytes) VALUES
		(10, 1, 1, ?, 'epub', 10), (11, 1, 1, ?, 'm4b', 2), (12, 1, 2, ?, 'mp3', 2), (13, 1, 3, ?, 'mp3', 13)`,
		ebook, filepath.Join(dir, "Part 1.m4b"), filepath.Join(dir, "01.mp3"), filepath.Join(dir, "interview.mp3"))
	f.addTracks(11, 1, dir, "Part 1.m4b", "Part 2.m4b")
	f.addTracks(12, 1, dir, "01.mp3", "02.mp3")
	f.addTracks(13, 1, dir, "interview.mp3")
}

// Released apps speak protocol 1, which can't open a File of several
// Tracks (ADR 0037): its feed leaves them out of their Book, which stays
// with whatever else it has, and a single-Track MP3 goes out as it is.
func TestFeed_Protocol1LeavesOutMultiTrackFiles(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.trackLibrary()
	f.addUser()
	credential := f.signIn()

	resp := f.changes(credential, 0, 0)

	fileIDs := func(id int) []int {
		t.Helper()
		entry := entryOf(resp, FeedKindBook, id)
		require.NotNil(t, entry, "book %d", id)
		require.NotNil(t, entry.Book)
		ids := []int{}
		for _, file := range entry.Book.Files {
			ids = append(ids, file.ID)
		}
		return ids
	}
	assert.Equal(t, []int{10}, fileIDs(1), "Dune keeps its EPUB")
	assert.Equal(t, []int{}, fileIDs(2), "Emma is still sent, as a Book with no Files")
	assert.Equal(t, []int{13}, fileIDs(3))
	interview := entryOf(resp, FeedKindBook, 3).Book.Files[0]
	assert.Equal(t, "mp3", interview.FileType)
}

// The download, stream, and share routes refuse a File of several Tracks
// to protocol 1 as missing, and serve a single-Track MP3 as it is.
func TestFiles_Protocol1RefusesMultiTrackFiles(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.trackLibrary()
	f.addUser()
	credential := f.signIn()

	for _, path := range []string{
		"/mobile/files/11/download", "/mobile/files/11/stream", "/mobile/files/11/share",
		"/mobile/files/12/download", "/mobile/files/12/stream", "/mobile/files/12/share",
	} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			rec := f.rangeCall(method, path, credential, "")
			assert.Equal(t, http.StatusNotFound, rec.Code, "%s %s", method, path)
			assert.Empty(t, rec.Header().Get("Content-Disposition"), "%s %s", method, path)
		}
	}

	for _, path := range []string{"/mobile/files/13/download", "/mobile/files/13/stream", "/mobile/files/13/share"} {
		rec := f.rangeCall(http.MethodGet, path, credential, "")
		require.Equal(t, http.StatusOK, rec.Code, "%s: %s", path, rec.Body.String())
		assert.Equal(t, "audio/mpeg", rec.Header().Get("Content-Type"), path)
		assert.Equal(t, "interview.mp3", rec.Body.String(), path)
	}
	rec := f.rangeCall(http.MethodGet, "/mobile/files/13/stream", credential, "bytes=10-")
	require.Equal(t, http.StatusPartialContent, rec.Code, rec.Body.String())
	assert.Equal(t, "mp3", rec.Body.String())
}

// A protocol 1 app never sees a File of several Tracks, so what it sends
// about one is refused: a phone that finished Part 1 offline, after a Scan
// made Parts 1 and 2 one File under Part 1's id, must not finish the whole
// audiobook. A single-Track MP3 is still taken in.
func TestJournal_Protocol1IsRefusedMultiTrackFiles(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.trackLibrary()
	userID := f.addUser()
	now := time.Now().UTC()
	f.accountSince(userID, now.Add(-time.Hour))
	f.exec(`INSERT INTO bookmarks (id, user_id, file_id, seconds, created_at, updated_at) VALUES (7, ?, 11, 10, ?, ?)`, userID, now.Add(-time.Hour), now.Add(-time.Hour))
	credential := f.signIn()
	at := now.Add(-time.Minute)

	end := position(11, 1, 1)
	end["at_end"] = true
	sitting := session(now.Add(-10*time.Minute), now.Add(-5*time.Minute))
	sitting["file_id"] = 11
	single := position(13, 1, 0.5)
	resp := f.journal(credential, now,
		event("end", JournalEventReadingPosition, at, end),
		event("sitting", JournalEventReadingSession, at, sitting),
		event("mark", JournalEventBookmarkCreate, at, createBookmark("local-1", 11, 5, nil)),
		event("note", JournalEventBookmarkNote, at, map[string]any{"bookmark_id": 7, "note": "changed"}),
		event("unmark", JournalEventBookmarkDelete, at, byID(7)),
		event("clear", JournalEventPositionClear, at, map[string]any{"file_id": 11}),
		event("single", JournalEventReadingPosition, at, single),
	)

	assert.Equal(t, []string{
		"end:" + JournalRefused, "sitting:" + JournalRefused, "mark:" + JournalRefused,
		"note:" + JournalRefused, "unmark:" + JournalRefused, "clear:" + JournalRefused,
		"single:" + JournalAccepted,
	}, results(resp))
	assert.Zero(t, f.count(`SELECT COUNT(*) FROM read_throughs WHERE outcome = 'finished'`))
	assert.Zero(t, f.count(`SELECT COUNT(*) FROM reading_positions WHERE file_id = 11`))
	assert.Equal(t, 1, f.count(`SELECT COUNT(*) FROM bookmarks WHERE id = 7 AND note IS NULL`))
}
