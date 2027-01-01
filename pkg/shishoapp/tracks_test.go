package shishoapp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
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
	f.exec(`UPDATE file_tracks SET title = 'The Interview' WHERE file_id = 13`)
}

// A Track in a disc folder is named with it, as the web names it, so CD1's
// "01" and CD2's "01" tell apart.
func TestFeed_ATrackInADiscFolderIsNamedWithIt(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	dir := filepath.Join(t.TempDir(), "Emma")
	for _, disc := range []string{"CD1", "CD2"} {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, disc), 0o755))
	}
	f.addLibrary(1, "Mine")
	f.addBook(1, 1, "Emma")
	f.exec(`INSERT INTO files (id, library_id, book_id, filepath, file_type, filesize_bytes) VALUES (11, 1, 1, ?, 'mp3', 2)`,
		filepath.Join(dir, "CD1", "01.mp3"))
	f.exec(`INSERT INTO file_tracks (library_id, file_id, sort_order, filepath, filesize_bytes, duration_seconds) VALUES
		(1, 11, 1, ?, 1, 1), (1, 11, 2, ?, 1, 1)`, filepath.Join(dir, "CD1", "01.mp3"), filepath.Join(dir, "CD2", "01.mp3"))
	f.addUser()
	credential := f.signIn()

	entry := entryOf(f.changes(credential, 0, 0), FeedKindBook, 1)
	require.NotNil(t, entry)
	require.NotNil(t, entry.Book)
	require.Len(t, entry.Book.Files, 1)
	var paths []string
	for _, track := range entry.Book.Files[0].Tracks {
		paths = append(paths, track.RelativePath)
	}
	assert.Equal(t, []string{"CD1/01.mp3", "CD2/01.mp3"}, paths)
}

// A Track in another Book folder than its File's first, as after the user
// combined parts that were Books of their own folders, is named after that
// folder.
func TestFeed_ATrackInAnotherBookFolderIsNamedWithIt(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	root := t.TempDir()
	f.addLibrary(1, "Mine")
	f.addBook(1, 1, "Saga")
	first := filepath.Join(root, "Saga Part 1", "Saga Part 1.m4b")
	f.exec(`INSERT INTO files (id, library_id, book_id, filepath, file_type, filesize_bytes) VALUES (11, 1, 1, ?, 'm4b', 2)`, first)
	f.exec(`INSERT INTO file_tracks (library_id, file_id, sort_order, filepath, filesize_bytes, duration_seconds) VALUES
		(1, 11, 1, ?, 1, 1), (1, 11, 2, ?, 1, 1)`, first, filepath.Join(root, "Saga Part 2", "Saga Part 2.m4b"))
	f.addUser()
	credential := f.signIn()

	entry := entryOf(f.changes(credential, 0, 0), FeedKindBook, 1)
	require.NotNil(t, entry)
	require.NotNil(t, entry.Book)
	require.Len(t, entry.Book.Files, 1)
	var paths []string
	for _, track := range entry.Book.Files[0].Tracks {
		paths = append(paths, track.RelativePath)
	}
	assert.Equal(t, []string{"Saga Part 1.m4b", "Saga Part 2/Saga Part 2.m4b"}, paths)
}

// Released apps speak protocol 1, which can't open a File of several
// Tracks (ADR 0037): its feed leaves them out of their Book, which stays
// with whatever else it has, and a single-Track MP3 goes out as it is.
func TestFeed_Protocol1LeavesOutMultiTrackFiles(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.protocol = "1"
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
	f.protocol = "1"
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
// audiobook. Its listening time still counts: a Reading Session is taken in,
// placed on the whole File as a merge places Part 1's own (ADR 0035), from
// the start of its first Track. A single-Track MP3 is taken in as it is.
func TestJournal_Protocol1RefusesMultiTrackFilesButCountsTheirTime(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.protocol = "1"
	f.trackLibrary()
	// Part 1 is a quarter of the whole File.
	f.exec(`UPDATE files SET audiobook_duration_seconds = 400 WHERE id = 11`)
	f.exec(`UPDATE file_tracks SET duration_seconds = CASE sort_order WHEN 1 THEN 100 ELSE 300 END WHERE file_id = 11`)
	userID := f.addUser()
	now := time.Now().UTC()
	f.accountSince(userID, now.Add(-time.Hour))
	f.exec(`INSERT INTO annotations (id, user_id, file_id, seconds, created_at, updated_at, kind, source) VALUES (7, ?, 11, 10, ?, ?, 'bookmark', 'web')`, userID, now.Add(-time.Hour), now.Add(-time.Hour))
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
		"end:" + JournalRefused, "sitting:" + JournalAccepted, "mark:" + JournalRefused,
		"note:" + JournalRefused, "unmark:" + JournalRefused, "clear:" + JournalRefused,
		"single:" + JournalAccepted,
	}, results(resp))
	assert.Zero(t, f.count(`SELECT COUNT(*) FROM read_throughs WHERE outcome = 'finished'`))
	assert.Zero(t, f.count(`SELECT COUNT(*) FROM reading_positions WHERE file_id = 11`))
	assert.Equal(t, 1, f.count(`SELECT COUNT(*) FROM annotations WHERE id = 7 AND note IS NULL`))
	assert.Equal(t, 1, f.count(`SELECT COUNT(*) FROM reading_sessions WHERE file_id = 11 AND duration = 300
		AND ABS(start_percentage - 0.025) < 1e-9 AND ABS(end_percentage - 0.05) < 1e-9`),
		"the time counts, from 10% to 20% of Part 1, which is 2.5% to 5% of the whole File")
}

// trackIDs are fileID's Tracks' ids, in play order.
func (f *fixture) trackIDs(fileID int) []int {
	f.t.Helper()
	ids := []int{}
	require.NoError(f.t, f.db.NewSelect().Table("file_tracks").Column("id").
		Where("file_id = ?", fileID).Order("sort_order ASC").Scan(f.ctx, &ids))
	return ids
}

// Protocol 2 folds every protocol 1 capability into its baseline (ADR
// 0020), so it lists none of them, while protocol 1 still hears its full
// list.
func TestContract_CapabilitiesForEachProtocol(t *testing.T) {
	t.Parallel()
	contract, err := NewContract("")
	require.NoError(t, err)
	assert.Equal(t, []int{1, 2}, []int{contract.Min, contract.Max})
	assert.Equal(t, []string{CapabilityPageLists, CapabilityJournalOutcomes}, contract.Capabilities(1))
	assert.Equal(t, []string{CapabilityEarlierCredentials, CapabilityPasswordReset}, contract.Capabilities(2))

	f := newFixture(t)
	for protocol, want := range map[string]string{"1": "page_lists,journal_outcomes", "2": "earlier_credentials,password_reset"} {
		rec := f.do(call{path: "/mobile/server", protocol: protocol})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Equal(t, want, rec.Header().Get(HeaderCapabilities), protocol)
		var info ServerInfo
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &info))
		assert.Equal(t, []int{1, 2}, []int{info.ProtocolMin, info.ProtocolMax}, protocol)
		assert.NotNil(t, info.Capabilities, "an empty list, not null: %s", protocol)
	}
}

// Protocol 2 sends every File, those of several Tracks included, and lists
// each audiobook File's Tracks in play order with what the app needs to
// play and download them. Every File says what it requires, nothing yet.
func TestFeed_Protocol2ListsTracksAndRequires(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.trackLibrary()
	f.addUser()
	credential := f.signIn()

	resp := f.changes(credential, 0, 0)

	files := map[int]FeedFile{}
	for _, id := range []int{1, 2, 3} {
		entry := entryOf(resp, FeedKindBook, id)
		require.NotNil(t, entry, "book %d", id)
		require.NotNil(t, entry.Book)
		for _, file := range entry.Book.Files {
			files[file.ID] = file
		}
	}
	require.Len(t, files, 4)
	dune := f.trackIDs(11)
	require.Len(t, dune, 2)
	assert.Equal(t, []FeedTrack{
		{ID: dune[0], SortOrder: 1, DurationSeconds: 1, SizeBytes: int64(len("Part 1.m4b")), RelativePath: "Part 1.m4b"},
		{ID: dune[1], SortOrder: 2, DurationSeconds: 1, SizeBytes: int64(len("Part 2.m4b")), RelativePath: "Part 2.m4b"},
	}, files[11].Tracks)
	assert.Len(t, files[12].Tracks, 2)
	title := "The Interview"
	assert.Equal(t, []FeedTrack{{ID: f.trackIDs(13)[0], SortOrder: 1, DurationSeconds: 1, SizeBytes: 13, RelativePath: "interview.mp3", Title: &title}}, files[13].Tracks)
	assert.Empty(t, files[10].Tracks, "an EPUB has no Tracks")
	for id, file := range files {
		assert.Equal(t, []string{}, file.Requires, "file %d", id)
	}

	// The wire form: an empty list, not null, so an app reads "nothing
	// required" rather than a server that doesn't say.
	rec := f.do(call{path: "/mobile/changes?cursor=0", credential: credential})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"requires":[]`)
	// Each Track's keys, as the apps decode them.
	assert.Contains(t, rec.Body.String(),
		fmt.Sprintf(`"tracks":[{"id":%d,"sort_order":1,"duration_seconds":1,"size_bytes":13,"relative_path":"interview.mp3","title":"The Interview"}]`, f.trackIDs(13)[0]))
	assert.Contains(t, rec.Body.String(), `"relative_path":"Part 1.m4b","title":null}`, "a Track without a title tag")
}

// Protocol 1's feed is #1100's: no Tracks and no requires on any File.
func TestFeed_Protocol1SendsNoTracksOrRequires(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.protocol = "1"
	f.trackLibrary()
	f.addUser()
	credential := f.signIn()

	resp := f.changes(credential, 0, 0)
	for _, id := range []int{1, 3} {
		for _, file := range entryOf(resp, FeedKindBook, id).Book.Files {
			assert.Nil(t, file.Tracks, "file %d", file.ID)
			assert.Nil(t, file.Requires, "file %d", file.ID)
		}
	}
}

// Each Track downloads and streams on its own under its File, with Range
// support and the stream's cookies, only from the user's Libraries, and
// only as a Track of the File the path names.
func TestFiles_Protocol2ServesEachTrack(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.trackLibrary()
	f.addLibrary(2, "Theirs")
	f.addBook(4, 2, "Hidden")
	hidden := filepath.Join(t.TempDir(), "hidden.mp3")
	require.NoError(t, os.WriteFile(hidden, []byte("hidden"), 0o600))
	f.exec(`INSERT INTO files (id, library_id, book_id, filepath, file_type, filesize_bytes) VALUES (14, 2, 4, ?, 'mp3', 6)`, hidden)
	f.addTracks(14, 2, filepath.Dir(hidden), "hidden.mp3")
	f.addUser(1)
	credential := f.signIn()
	dune, emma, interview := f.trackIDs(11), f.trackIDs(12), f.trackIDs(13)
	path := func(fileID, trackID int, route string) string {
		return fmt.Sprintf("/mobile/files/%d/tracks/%d/%s", fileID, trackID, route)
	}

	for _, route := range []string{"download", "stream"} {
		for i, name := range []string{"Part 1.m4b", "Part 2.m4b"} {
			rec := f.rangeCall(http.MethodGet, path(11, dune[i], route), credential, "")
			require.Equal(t, http.StatusOK, rec.Code, "%s: %s", route, rec.Body.String())
			assert.Equal(t, name, rec.Body.String(), route)
			assert.Equal(t, "audio/mp4", rec.Header().Get("Content-Type"), route)
			assert.Equal(t, "bytes", rec.Header().Get("Accept-Ranges"), route)
		}
		rec := f.rangeCall(http.MethodGet, path(12, emma[1], route), credential, "bytes=3-")
		require.Equal(t, http.StatusPartialContent, rec.Code, "%s: %s", route, rec.Body.String())
		assert.Equal(t, "mp3", rec.Body.String(), route)
		assert.Equal(t, "audio/mpeg", rec.Header().Get("Content-Type"), route)
		head := f.rangeCall(http.MethodHead, path(13, interview[0], route), credential, "")
		require.Equal(t, http.StatusOK, head.Code, route)
		assert.Equal(t, "13", head.Header().Get("Content-Length"), route)

		for _, missing := range []string{
			path(11, emma[0], route),           // another File's Track
			path(11, 999, route),               // no such Track
			path(10, dune[0], route),           // an EPUB has none
			path(14, f.trackIDs(14)[0], route), // a Library the user can't reach
		} {
			rec := f.rangeCall(http.MethodGet, missing, credential, "")
			assert.Equal(t, http.StatusNotFound, rec.Code, missing)
		}
	}
	assert.Contains(t, f.rangeCall(http.MethodGet, path(11, dune[0], "download"), credential, "").Header().Get("Content-Disposition"), "Part 1.m4b")

	// A Track gone from disk is missing too.
	gone := f.trackIDs(12)
	var trackPath string
	require.NoError(t, f.db.NewSelect().Table("file_tracks").Column("filepath").Where("id = ?", gone[0]).Scan(f.ctx, &trackPath))
	require.NoError(t, os.Remove(trackPath))
	assert.Equal(t, http.StatusNotFound, f.rangeCall(http.MethodGet, path(12, gone[0], "stream"), credential, "").Code)

	// The system player streams with cookies, not headers.
	req := httptest.NewRequest(http.MethodGet, path(11, dune[1], "stream"), nil)
	req.Header.Set("Range", "bytes=5-")
	req.AddCookie(&http.Cookie{Name: CookieCredential, Value: credential})
	req.AddCookie(&http.Cookie{Name: CookieProtocol, Value: "2"})
	rec := httptest.NewRecorder()
	f.e.ServeHTTP(rec, req)
	require.Equal(t, http.StatusPartialContent, rec.Code, rec.Body.String())
	assert.Equal(t, "2.m4b", rec.Body.String())

	// A File of several Tracks has no single stream: the app streams its
	// Tracks.
	assert.Equal(t, http.StatusNotFound, f.rangeCall(http.MethodGet, "/mobile/files/11/stream", credential, "").Code)
}

// Protocol 1 never reaches a File of several Tracks, through its Tracks'
// routes either.
func TestFiles_Protocol1RefusesMultiTrackFilesTracks(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.protocol = "1"
	f.trackLibrary()
	f.addUser()
	credential := f.signIn()

	for _, route := range []string{"download", "stream"} {
		rec := f.rangeCall(http.MethodGet, fmt.Sprintf("/mobile/files/11/tracks/%d/%s", f.trackIDs(11)[0], route), credential, "")
		assert.Equal(t, http.StatusNotFound, rec.Code, route)
	}
}

// Protocol 2 opens a File of several Tracks, so what the app sends about
// one is taken in, at File-wide times.
func TestJournal_Protocol2TakesInMultiTrackFiles(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.trackLibrary()
	userID := f.addUser()
	now := time.Now().UTC()
	f.accountSince(userID, now.Add(-time.Hour))
	credential := f.signIn()
	at := now.Add(-time.Minute)

	resp := f.journal(credential, now,
		event("place", JournalEventReadingPosition, at, position(11, 1.5, 0.75)),
		event("mark", JournalEventBookmarkCreate, at, createBookmark("local-1", 11, 1.5, nil)),
	)

	assert.Equal(t, []string{"place:" + JournalAccepted, "mark:" + JournalAccepted}, results(resp))
	assert.Equal(t, 1, f.count(`SELECT COUNT(*) FROM reading_positions WHERE file_id = 11`))
	assert.Equal(t, 1, f.count(`SELECT COUNT(*) FROM annotations WHERE file_id = 11 AND seconds = 1.5`))
}

// A Track's id, order, size, duration, path, or title reaches the app with
// its Book, even when its File's row stays the same, as when a Scan finds a
// renamed Track and gives it a new row, or Organize moves it.
func TestFeed_ATrackChangeMovesItsBook(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.trackLibrary()
	f.addUser()
	credential := f.signIn()
	cursor := f.changes(credential, 0, 0).Cursor
	emma := f.trackIDs(12)

	f.exec(`UPDATE file_tracks SET filepath = filepath || '.moved' WHERE id = ?`, emma[0])
	resp := f.changes(credential, cursor, 0)
	assert.Equal(t, []string{"book:2"}, summary(resp), "a moved Track")
	cursor = resp.Cursor

	f.exec(`UPDATE file_tracks SET title = 'Chapter One' WHERE id = ?`, emma[0])
	resp = f.changes(credential, cursor, 0)
	assert.Equal(t, []string{"book:2"}, summary(resp), "a Track's title")
	cursor = resp.Cursor

	f.exec(`UPDATE file_tracks SET codec = 'mp3' WHERE id = ?`, emma[0])
	resp = f.changes(credential, cursor, 0)
	assert.Empty(t, summary(resp), "what the app isn't sent")
	cursor = resp.Cursor

	f.exec(`UPDATE file_tracks SET filesize_bytes = 99 WHERE id = ?`, emma[0])
	resp = f.changes(credential, cursor, 0)
	assert.Equal(t, []string{"book:2"}, summary(resp), "a Track's size")
	cursor = resp.Cursor

	f.exec(`DELETE FROM file_tracks WHERE id = ?`, emma[1])
	f.exec(`INSERT INTO file_tracks (library_id, file_id, sort_order, filepath, filesize_bytes, duration_seconds) VALUES (1, 12, 2, '/renamed.mp3', 6, 1)`)
	resp = f.changes(credential, cursor, 0)
	assert.Equal(t, []string{"book:2"}, summary(resp), "a renamed Track's new row")
	require.NotNil(t, resp.Entries[0].Book)
	assert.Equal(t, int64(6), resp.Entries[0].Book.Files[0].Tracks[1].SizeBytes)
	assert.NotEqual(t, emma[1], resp.Entries[0].Book.Files[0].Tracks[1].ID)
}
