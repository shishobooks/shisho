package books

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/ffmpeg"
	"github.com/shishobooks/shisho/pkg/ffmpeg/ffmpegtest"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp3"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Download as M4B joins an MP3 File's Tracks into one M4B.
func TestDownloadFileAs_MP3AsM4B(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	db := testdb.New(t)
	library, book := setupTestLibraryAndBook(t, db)
	user := setupTestUser(t, db, library.ID, true)
	server := setupTestServer(t, db)
	file := setupTrackFile(t, db, book, models.FileTypeMP3,
		testTrack{"CD 1/01.mp3", silentAudio},
		testTrack{"CD 2/01.mp3", silentAudio},
	)

	rr := executeRequestWithUser(t, server, httptest.NewRequest(http.MethodGet, "/books/files/"+strconv.Itoa(file.ID)+"/download/m4b", nil), user)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.Equal(t, "audio/mp4", rr.Header().Get(echo.HeaderContentType))
	assert.Contains(t, rr.Header().Get(echo.HeaderContentDisposition), `filename="Test Book.m4b"`)
	assert.Equal(t, "ftyp", string(rr.Body.Bytes()[4:8]))
}

// Download as MP3 on an M4B is one MP3 with its chapters, never a zip.
func TestDownloadFileAs_M4BAsMP3(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	db := testdb.New(t)
	library, book := setupTestLibraryAndBook(t, db)
	user := setupTestUser(t, db, library.ID, true)
	server := setupTestServer(t, db)
	audio, err := os.ReadFile(testgen.GenerateM4B(t, t.TempDir(), "source.m4b", testgen.M4BOptions{Duration: 3}))
	require.NoError(t, err)
	file := setupTrackFile(t, db, book, models.FileTypeM4B, testTrack{"Book.m4b", string(audio)})
	for i, start := range []int64{0, 1500} {
		_, err := db.NewInsert().Model(&models.Chapter{
			FileID: file.ID, SortOrder: i, Title: []string{"Opening", "Ending"}[i], StartTimestampMs: &start,
		}).Exec(context.Background())
		require.NoError(t, err)
	}

	rr := executeRequestWithUser(t, server, httptest.NewRequest(http.MethodGet, "/books/files/"+strconv.Itoa(file.ID)+"/download/mp3", nil), user)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.Equal(t, "audio/mpeg", rr.Header().Get(echo.HeaderContentType))
	assert.Contains(t, rr.Header().Get(echo.HeaderContentDisposition), `filename="Test Book.mp3"`)
	path := filepath.Join(t.TempDir(), "converted.mp3")
	require.NoError(t, os.WriteFile(path, rr.Body.Bytes(), 0o600))
	meta, err := mp3.Parse(path)
	require.NoError(t, err)
	var titles []string
	for _, ch := range meta.Chapters {
		titles = append(titles, ch.Title)
	}
	assert.Equal(t, []string{"Opening", "Ending"}, titles)
}

// Without ffmpeg the audio Conversions aren't offered, and asking for one
// is refused like any File Type no Conversion reaches. It changes ffmpeg for
// the whole process, so it doesn't run in parallel.
func TestDownloadFileAs_AudioConversionsWithoutFFmpeg(t *testing.T) {
	ffmpegtest.Use(t, false)
	db := testdb.New(t)
	library, book := setupTestLibraryAndBook(t, db)
	user := setupTestUser(t, db, library.ID, true)
	server := setupTestServer(t, db)
	file := setupTrackFile(t, db, book, models.FileTypeMP3, testTrack{"01.mp3", silentAudio})

	assert.NotContains(t, models.ReachableFileTypes(models.FileTypeMP3), models.FileTypeM4B)
	rr := executeRequestWithUser(t, server, httptest.NewRequest(http.MethodGet, "/books/files/"+strconv.Itoa(file.ID)+"/download/m4b", nil), user)
	assert.Equal(t, http.StatusUnprocessableEntity, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), "MP3 files can't be downloaded as M4B on this server: converting audio needs ffmpeg, which isn't installed.")
}

// A download waiting for a transcode slot holds no database connection:
// the server's other requests go on meanwhile. It takes the process-wide
// transcode slots, so it doesn't run in parallel.
func TestDownloadFileAs_WaitingForATranscodeHoldsNoConnection(t *testing.T) {
	testgen.SkipIfNoFFmpeg(t)
	db := testdb.New(t)
	require.Equal(t, 1, db.DB.Stats().MaxOpenConnections)
	library, book := setupTestLibraryAndBook(t, db)
	user := setupTestUser(t, db, library.ID, true)
	server := setupTestServer(t, db)
	file := setupTrackFile(t, db, book, models.FileTypeMP3, testTrack{"01.mp3", silentAudio})

	var releases []func()
	for {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		release, err := ffmpeg.AcquireTranscode(ctx)
		if err != nil {
			break
		}
		// A failed assertion mustn't keep the slot from the tests after.
		release = sync.OnceFunc(release)
		t.Cleanup(release)
		releases = append(releases, release)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- executeRequestWithUser(t, server, httptest.NewRequest(http.MethodGet, "/books/files/"+strconv.Itoa(file.ID)+"/download/m4b", nil), user)
	}()
	require.Eventually(t, func() bool { return ffmpeg.TranscodesWaiting() == 1 }, 30*time.Second, 10*time.Millisecond)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	exists, err := db.NewSelect().Model((*models.Book)(nil)).Where("id = ?", book.ID).Exists(ctx)
	require.NoError(t, err, "a query runs while the download waits")
	assert.True(t, exists)

	for _, release := range releases {
		release()
	}
	select {
	case rr := <-done:
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		assert.Equal(t, "ftyp", string(rr.Body.Bytes()[4:8]))
	case <-time.After(30 * time.Second):
		t.Fatal("the download never finished once the slots freed")
	}
}
