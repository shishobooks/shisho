package books

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/models"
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

// An MP3 File, or a File of several Tracks, has no Generated File yet, so
// both download routes serve its Original: the .mp3 itself, or a zip of
// the Tracks in play order under their own names.
func TestDownloadFile_TrackOriginals(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	library, book := setupTestLibraryAndBook(t, db)
	user := setupTestUser(t, db, library.ID, true)
	server := setupTestServer(t, db)

	single := setupTrackFile(t, db, book, models.FileTypeMP3, testTrack{"interview.mp3", "mp3 bytes"})
	// Stored out of name order, to show the zip follows the play order.
	multi := setupTrackFile(t, db, book, models.FileTypeMP3,
		testTrack{"02 Second.mp3", "second"},
		testTrack{"01 First.mp3", "first"},
	)
	// Disc folders repeat a Track's file name, so each keeps its folder.
	discs := setupTrackFile(t, db, book, models.FileTypeM4B,
		testTrack{"CD 1/01.m4b", "disc one"},
		testTrack{"CD 2/01.m4b", "disc two"},
	)

	get := func(method, path string) *httptest.ResponseRecorder {
		return executeRequestWithUser(t, server, httptest.NewRequest(method, path, nil), user)
	}

	for _, route := range []string{"/download", "/download/original", "/download/mp3"} {
		t.Run("an MP3 of one Track is the .mp3 at "+route, func(t *testing.T) {
			rr := get(http.MethodGet, "/books/files/"+strconv.Itoa(single.ID)+route)
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			assert.Equal(t, "audio/mpeg", rr.Header().Get(echo.HeaderContentType))
			assert.Contains(t, rr.Header().Get(echo.HeaderContentDisposition), `filename="Test Book.mp3"`)
			assert.Equal(t, "mp3 bytes", rr.Body.String())
		})
	}

	for _, route := range []string{"/download", "/download/original", "/download/mp3"} {
		t.Run("Tracks are a zip in play order at "+route, func(t *testing.T) {
			rr := get(http.MethodGet, "/books/files/"+strconv.Itoa(multi.ID)+route)
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			assert.Equal(t, "application/zip", rr.Header().Get(echo.HeaderContentType))
			assert.Contains(t, rr.Header().Get(echo.HeaderContentDisposition), `filename="Test Book.zip"`)
			assert.Equal(t, "private, no-store", rr.Header().Get("Cache-Control"))
			assert.Equal(t, []zipEntry{{"02 Second.mp3", "second"}, {"01 First.mp3", "first"}}, readZip(t, rr.Body.Bytes()))
		})
	}

	t.Run("an M4B of several Tracks is a zip, never a Generated File of its first", func(t *testing.T) {
		rr := get(http.MethodGet, "/books/files/"+strconv.Itoa(discs.ID)+"/download")
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		assert.Equal(t, "application/zip", rr.Header().Get(echo.HeaderContentType))
		assert.Equal(t, []zipEntry{{"CD 1/01.m4b", "disc one"}, {"CD 2/01.m4b", "disc two"}}, readZip(t, rr.Body.Bytes()))
	})

	t.Run("HEAD sends the zip's headers alone", func(t *testing.T) {
		rr := get(http.MethodHead, "/books/files/"+strconv.Itoa(multi.ID)+"/download")
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		assert.Equal(t, "application/zip", rr.Header().Get(echo.HeaderContentType))
		assert.Empty(t, rr.Body.Bytes())
	})

	t.Run("a File of Tracks goes as no other File Type", func(t *testing.T) {
		rr := get(http.MethodGet, "/books/files/"+strconv.Itoa(discs.ID)+"/download/epub")
		assert.Equal(t, http.StatusUnprocessableEntity, rr.Code, rr.Body.String())
	})

	t.Run("a Track missing from disk is a 404 before anything is sent", func(t *testing.T) {
		gone := setupTrackFile(t, db, book, models.FileTypeMP3,
			testTrack{"Gone/01.mp3", "one"},
			testTrack{"Gone/02.mp3", "two"},
		)
		require.NoError(t, os.Remove(filepath.Join(book.Filepath, "Gone/02.mp3")))
		rr := get(http.MethodGet, "/books/files/"+strconv.Itoa(gone.ID)+"/download")
		assert.Equal(t, http.StatusNotFound, rr.Code, rr.Body.String())
		assert.Empty(t, rr.Header().Get(echo.HeaderContentDisposition))
	})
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
