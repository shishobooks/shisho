package testutils

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp3"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The player e2e test needs a multi-Track MP3 audiobook with real audio,
// made without ffmpeg, which the e2e job doesn't have.
func TestCreateAudiobookWritesPlayableTracks(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	root := t.TempDir()

	e := echo.New()
	RegisterRoutes(e.Group("/api"), db, nil, nil, root)
	do := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	rec := do("/api/test/libraries", `{"name":"Lib"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var lib createLibraryResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &lib))

	rec = do("/api/test/audiobooks", `{"libraryId":`+strconv.Itoa(lib.ID)+`,"title":"Two Discs","tracks":[{"title":"One","seconds":3},{"title":"Two","seconds":4}]}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var book createBookResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &book))

	ctx := context.Background()
	file := &models.File{}
	require.NoError(t, db.NewSelect().Model(file).Relation("Tracks").Where("f.id = ?", book.FileID).Scan(ctx))
	assert.Equal(t, models.FileTypeMP3, file.FileType)
	require.Len(t, file.Tracks, 2)
	models.SortTracks(file.Tracks)
	assert.Equal(t, file.Tracks[0].Filepath, file.Filepath)
	assert.Equal(t, "CD1", filepath.Base(filepath.Dir(file.Tracks[0].Filepath)))
	assert.Equal(t, "CD2", filepath.Base(filepath.Dir(file.Tracks[1].Filepath)))
	require.NotNil(t, file.AudiobookDurationSeconds)

	var total float64
	for i, track := range file.Tracks {
		md, err := mp3.Parse(track.Filepath)
		require.NoError(t, err)
		assert.InDelta(t, []float64{3, 4}[i], md.Duration.Seconds(), 0.05)
		assert.InDelta(t, md.Duration.Seconds(), track.DurationSeconds, 0.001)
		total += track.DurationSeconds
	}
	assert.InDelta(t, total, *file.AudiobookDurationSeconds, 0.001)

	var chapters []*models.Chapter
	require.NoError(t, db.NewSelect().Model(&chapters).Where("file_id = ?", file.ID).Order("sort_order").Scan(ctx))
	require.Len(t, chapters, 2)
	assert.Equal(t, "Two", chapters[1].Title)
	require.NotNil(t, chapters[1].StartTimestampMs)
	assert.InDelta(t, file.Tracks[0].DurationSeconds*1000, float64(*chapters[1].StartTimestampMs), 1)
}
