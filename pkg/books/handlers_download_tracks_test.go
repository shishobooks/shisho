package books

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/ffmpeg"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp3"
	"github.com/shishobooks/shisho/pkg/mp4"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// testTrack is one Track written for a test: its path under the Book's
// directory and its bytes.
type testTrack struct {
	rel     string
	content string
}

// setupTrackFile writes tracks under book's directory and stores a main
// audiobook File of fileType made of them, in the order given. Its path is
// its first Track's and its size their sum, as a Scan stores it.
func setupTrackFile(t *testing.T, db *bun.DB, book *models.Book, fileType string, tracks ...testTrack) *models.File {
	t.Helper()
	ctx := context.Background()
	var rows []*models.FileTrack
	var size int64
	for _, track := range tracks {
		path := filepath.Join(book.Filepath, track.rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(track.content), 0o600))
		rows = append(rows, &models.FileTrack{Filepath: path, FilesizeBytes: int64(len(track.content)), DurationSeconds: 1})
		size += int64(len(track.content))
	}
	file := &models.File{
		LibraryID:     book.LibraryID,
		BookID:        book.ID,
		FileType:      fileType,
		FileRole:      models.FileRoleMain,
		Filepath:      rows[0].Filepath,
		FilesizeBytes: size,
	}
	_, err := db.NewInsert().Model(file).Exec(ctx)
	require.NoError(t, err)
	require.NoError(t, NewService(db, appsettings.NewService(db)).CreateFileTracks(ctx, file, rows))
	return file
}

// zipEntry is one entry of a downloaded zip: its name and its bytes.
type zipEntry struct {
	Name    string
	Content string
}

// readZip returns body's entries in the order they are stored, checking
// none is compressed.
func readZip(t *testing.T, body []byte) []zipEntry {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	require.NoError(t, err)
	var entries []zipEntry
	for _, f := range r.File {
		assert.Equal(t, zip.Store, f.Method, "%s is stored, not compressed", f.Name)
		rc, err := f.Open()
		require.NoError(t, err)
		content, err := io.ReadAll(rc)
		require.NoError(t, rc.Close())
		require.NoError(t, err)
		entries = append(entries, zipEntry{Name: f.Name, Content: string(content)})
	}
	return entries
}

// silentAudio is a few frames of silent MP3 audio: a Track the MP3
// generators accept.
var silentAudio = string(testgen.SilentMP3(20))

// parseMP3 reads back the tags of an MP3's bytes.
func parseMP3(t *testing.T, content []byte) *mediafile.ParsedMetadata {
	t.Helper()
	path := filepath.Join(t.TempDir(), "out.mp3")
	require.NoError(t, os.WriteFile(path, content, 0o600))
	meta, err := mp3.Parse(path)
	require.NoError(t, err)
	return meta
}

// An MP3 File downloads with Shisho's metadata: the retagged .mp3, sent with
// its size, and for several Tracks a zip of them retagged and named
// "NN - Title.mp3". Download unmodified file gives the Originals.
func TestDownloadFile_MP3Tracks(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	library, book := setupTestLibraryAndBook(t, db)
	user := setupTestUser(t, db, library.ID, true)
	server := setupTestServer(t, db)

	single := setupTrackFile(t, db, book, models.FileTypeMP3, testTrack{"interview.mp3", silentAudio})
	multi := setupTrackFile(t, db, book, models.FileTypeMP3,
		testTrack{"CD1/01.mp3", silentAudio},
		testTrack{"CD2/01.mp3", silentAudio},
	)

	get := func(method, path string) *httptest.ResponseRecorder {
		return executeRequestWithUser(t, server, httptest.NewRequest(method, path, nil), user)
	}

	for _, route := range []string{"/download", "/download/mp3"} {
		t.Run("an MP3 of one Track is retagged at "+route, func(t *testing.T) {
			rr := get(http.MethodGet, "/books/files/"+strconv.Itoa(single.ID)+route)
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			assert.Equal(t, "audio/mpeg", rr.Header().Get(echo.HeaderContentType))
			assert.Contains(t, rr.Header().Get(echo.HeaderContentDisposition), `filename="Test Book.mp3"`)
			assert.Equal(t, strconv.Itoa(rr.Body.Len()), rr.Header().Get(echo.HeaderContentLength))
			assert.Equal(t, "Test Book", parseMP3(t, rr.Body.Bytes()).Title)
		})

		t.Run("Tracks are a zip of retagged MP3s at "+route, func(t *testing.T) {
			rr := get(http.MethodGet, "/books/files/"+strconv.Itoa(multi.ID)+route)
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			assert.Equal(t, "application/zip", rr.Header().Get(echo.HeaderContentType))
			assert.Contains(t, rr.Header().Get(echo.HeaderContentDisposition), `filename="Test Book.zip"`)
			assert.Equal(t, "private, no-store", rr.Header().Get("Cache-Control"))
			entries := readZip(t, rr.Body.Bytes())
			require.Len(t, entries, 2)
			assert.Equal(t, "01 - Test Book.mp3", entries[0].Name)
			assert.Equal(t, "02 - Test Book.mp3", entries[1].Name)
			for _, entry := range entries {
				assert.Equal(t, "Test Book", parseMP3(t, []byte(entry.Content)).Title, entry.Name)
			}
		})
	}

	t.Run("Download unmodified file is the Originals", func(t *testing.T) {
		rr := get(http.MethodGet, "/books/files/"+strconv.Itoa(single.ID)+"/download/original")
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		assert.Equal(t, silentAudio, rr.Body.String())

		rr = get(http.MethodGet, "/books/files/"+strconv.Itoa(multi.ID)+"/download/original")
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		assert.Equal(t, "application/zip", rr.Header().Get(echo.HeaderContentType))
		assert.Equal(t, []zipEntry{{"CD1/01.mp3", silentAudio}, {"CD2/01.mp3", silentAudio}}, readZip(t, rr.Body.Bytes()))
	})

	t.Run("HEAD sends the zip's headers alone", func(t *testing.T) {
		rr := get(http.MethodHead, "/books/files/"+strconv.Itoa(multi.ID)+"/download")
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		assert.Equal(t, "application/zip", rr.Header().Get(echo.HeaderContentType))
		assert.Empty(t, rr.Body.Bytes())
	})

	t.Run("a File of Tracks goes as no other File Type", func(t *testing.T) {
		rr := get(http.MethodGet, "/books/files/"+strconv.Itoa(multi.ID)+"/download/epub")
		assert.Equal(t, http.StatusUnprocessableEntity, rr.Code, rr.Body.String())
	})

	t.Run("a Track missing from disk is a 404 before anything is sent", func(t *testing.T) {
		gone := setupTrackFile(t, db, book, models.FileTypeMP3,
			testTrack{"Gone/01.mp3", silentAudio},
			testTrack{"Gone/02.mp3", silentAudio},
		)
		require.NoError(t, os.Remove(filepath.Join(book.Filepath, "Gone/02.mp3")))
		for _, route := range []string{"/download", "/download/original"} {
			rr := get(http.MethodGet, "/books/files/"+strconv.Itoa(gone.ID)+route)
			assert.Equal(t, http.StatusNotFound, rr.Code, rr.Body.String())
			assert.Empty(t, rr.Header().Get(echo.HeaderContentDisposition))
		}
	})
}

// setupM4BTrackFile stores an M4B File of real, two-second Tracks, each
// one generated at rel under the Book's directory.
func setupM4BTrackFile(t *testing.T, db *bun.DB, book *models.Book, rels ...string) *models.File {
	t.Helper()
	var tracks []testTrack
	for _, rel := range rels {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(book.Filepath, rel)), 0o755))
		path := testgen.GenerateM4B(t, filepath.Dir(filepath.Join(book.Filepath, rel)), filepath.Base(rel), testgen.M4BOptions{Duration: 2, SampleRate: 44100, Channels: 1})
		content, err := os.ReadFile(path)
		require.NoError(t, err)
		tracks = append(tracks, testTrack{rel, string(content)})
	}
	file := setupTrackFile(t, db, book, models.FileTypeM4B, tracks...)
	codec := "aac"
	_, err := db.NewUpdate().Model((*models.FileTrack)(nil)).
		Set("codec = ?", codec).Set("sample_rate_hz = 44100").Set("channels = 1").
		Where("file_id = ?", file.ID).Exec(context.Background())
	require.NoError(t, err)
	return file
}

// An M4B File of several Tracks downloads as one joined .m4b.
func TestDownloadFile_M4BTracksJoin(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	db := testdb.New(t)
	library, book := setupTestLibraryAndBook(t, db)
	user := setupTestUser(t, db, library.ID, true)
	server := setupTestServer(t, db)
	file := setupM4BTrackFile(t, db, book, "CD 1/01.m4b", "CD 2/01.m4b")

	rr := executeRequestWithUser(t, server, httptest.NewRequest(http.MethodGet, "/books/files/"+strconv.Itoa(file.ID)+"/download", nil), user)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.Equal(t, "audio/mp4", rr.Header().Get(echo.HeaderContentType))
	assert.Contains(t, rr.Header().Get(echo.HeaderContentDisposition), `filename="Test Book.m4b"`)
	path := filepath.Join(t.TempDir(), "joined.m4b")
	require.NoError(t, os.WriteFile(path, rr.Body.Bytes(), 0o600))
	meta, err := mp4.ParseFull(path)
	require.NoError(t, err)
	assert.Equal(t, "Test Book", meta.Title)
	assert.InDelta(t, 4, meta.Duration.Seconds(), 0.3, "both Tracks play")

	rr = executeRequestWithUser(t, server, httptest.NewRequest(http.MethodGet, "/books/files/"+strconv.Itoa(file.ID)+"/download/original", nil), user)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.Equal(t, "application/zip", rr.Header().Get(echo.HeaderContentType), "Download unmodified file stays the Tracks")
}

// Without ffmpeg, an M4B File of several Tracks downloads as its Original
// Track zip and nothing errors. It overrides ffmpeg for the whole process,
// so it doesn't run in parallel.
func TestDownloadFile_M4BTracksWithoutFFmpegAreTheirOriginal(t *testing.T) {
	defer ffmpeg.Override("shisho-no-such-ffmpeg")()
	db := testdb.New(t)
	library, book := setupTestLibraryAndBook(t, db)
	user := setupTestUser(t, db, library.ID, true)
	server := setupTestServer(t, db)
	discs := setupTrackFile(t, db, book, models.FileTypeM4B,
		testTrack{"CD 1/01.m4b", "disc one"},
		testTrack{"CD 2/01.m4b", "disc two"},
	)

	for _, method := range []string{http.MethodHead, http.MethodGet} {
		rr := executeRequestWithUser(t, server, httptest.NewRequest(method, "/books/files/"+strconv.Itoa(discs.ID)+"/download", nil), user)
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		assert.Equal(t, "application/zip", rr.Header().Get(echo.HeaderContentType), method)
		assert.Contains(t, rr.Header().Get(echo.HeaderContentDisposition), `filename="Test Book.zip"`, method)
		if method == http.MethodGet {
			assert.Equal(t, []zipEntry{{"CD 1/01.m4b", "disc one"}, {"CD 2/01.m4b", "disc two"}}, readZip(t, rr.Body.Bytes()))
		}
	}
}

// trackStreamURL is the stream route of one of a File's Tracks.
func trackStreamURL(fileID, trackID int) string {
	return "/books/files/" + strconv.Itoa(fileID) + "/tracks/" + strconv.Itoa(trackID) + "/stream"
}

// trackIDs returns the ids of a File's Tracks, in play order.
func trackIDs(t *testing.T, db *bun.DB, fileID int) []int {
	t.Helper()
	var tracks []*models.FileTrack
	require.NoError(t, db.NewSelect().Model(&tracks).Where("ft.file_id = ?", fileID).Order("ft.sort_order ASC").Scan(context.Background()))
	ids := make([]int, len(tracks))
	for i, track := range tracks {
		ids[i] = track.ID
	}
	return ids
}

// Each Track streams on its own, with Range, and only through its own File.
func TestStreamFileTrack(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	library, book := setupTestLibraryAndBook(t, db)
	server := setupTestServer(t, db)
	file := setupTrackFile(t, db, book, models.FileTypeMP3,
		testTrack{"01.mp3", "first track"},
		testTrack{"02.mp3", "second track"},
	)
	other := setupTrackFile(t, db, book, models.FileTypeMP3, testTrack{"other.mp3", "other"})
	ids := trackIDs(t, db, file.ID)
	otherIDs := trackIDs(t, db, other.ID)

	get := func(user *models.User, path string, headers ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		return executeRequestWithUser(t, server, req, user)
	}
	reader := setupTestUser(t, db, library.ID, true)

	t.Run("a Track streams with Range", func(t *testing.T) {
		t.Parallel()
		rr := get(reader, trackStreamURL(file.ID, ids[1]), "Range", "bytes=0-5")
		require.Equal(t, http.StatusPartialContent, rr.Code, rr.Body.String())
		assert.Equal(t, "audio/mpeg", rr.Header().Get(echo.HeaderContentType))
		assert.Equal(t, "second", rr.Body.String())
	})

	t.Run("another File's Track is not found", func(t *testing.T) {
		t.Parallel()
		rr := get(reader, trackStreamURL(file.ID, otherIDs[0]))
		assert.Equal(t, http.StatusNotFound, rr.Code, rr.Body.String())
		assert.NotContains(t, rr.Body.String(), "other")
	})

	t.Run("a Track missing from disk is not found", func(t *testing.T) {
		t.Parallel()
		gone := setupTrackFile(t, db, book, models.FileTypeMP3, testTrack{"Gone Track/01.mp3", "gone"})
		require.NoError(t, os.Remove(filepath.Join(book.Filepath, "Gone Track/01.mp3")))
		rr := get(reader, trackStreamURL(gone.ID, trackIDs(t, db, gone.ID)[0]))
		assert.Equal(t, http.StatusNotFound, rr.Code, rr.Body.String())
	})
}

// A user who can't open the File's library gets none of its Tracks.
func TestStreamFileTrack_WithoutLibraryAccess(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	library, book := setupTestLibraryAndBook(t, db)
	file := setupTrackFile(t, db, book, models.FileTypeMP3, testTrack{"01.mp3", "first track"})
	outsider := setupTestUser(t, db, library.ID, false)

	req := httptest.NewRequest(http.MethodGet, trackStreamURL(file.ID, trackIDs(t, db, file.ID)[0]), nil)
	rr := executeRequestWithUser(t, setupTestServer(t, db), req, outsider)

	assert.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
	assert.NotContains(t, rr.Body.String(), "first track")
}

// A request canceled while the Tracks are checked stops checking them.
func TestServeTrackZip_StopsCheckingWhenCanceled(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var tracks []zipTrack
	for i := range 3 {
		path := filepath.Join(dir, fmt.Sprintf("%02d.mp3", i+1))
		require.NoError(t, os.WriteFile(path, []byte("mp3"), 0o600))
		tracks = append(tracks, zipTrack{path: path, name: filepath.Base(path)})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		rec := httptest.NewRecorder()
		c := echo.New().NewContext(httptest.NewRequest(method, "/", nil).WithContext(ctx), rec)
		require.ErrorIs(t, serveTrackZip(c, tracks), context.Canceled, method)
		assert.Empty(t, rec.Body.Bytes(), method)
	}
}
