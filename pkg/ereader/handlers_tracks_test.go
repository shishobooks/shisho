package ereader

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// addTracks adds a main audiobook File of fileType made of Tracks written
// under the book's directory, named by rels and holding their own names as
// bytes, in play order.
func (f *downloadFixture) addTracks(fileType string, rels ...string) *models.File {
	f.t.Helper()
	ctx := context.Background()
	var tracks []*models.FileTrack
	for _, rel := range rels {
		path := filepath.Join(f.dir, rel)
		require.NoError(f.t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(f.t, os.WriteFile(path, []byte(rel), 0o600))
		tracks = append(tracks, &models.FileTrack{Filepath: path, FilesizeBytes: int64(len(rel)), DurationSeconds: 1})
	}
	file := f.addFile(fileType, models.FileRoleMain, tracks[0].Filepath)
	require.NoError(f.t, books.NewService(f.db, appsettings.NewService(f.db)).CreateFileTracks(ctx, file, tracks))
	return file
}

// An MP3 File, or a File of several Tracks, goes to the eReader browser as
// its Original: the .mp3 itself, or a zip of its Tracks in play order.
func TestDownloadHandlers_TrackFilesServeTheirOriginal(t *testing.T) {
	t.Parallel()
	f := newDownloadFixture(t, "Dune")
	single := f.addTracks(models.FileTypeMP3, "interview.mp3")
	multi := f.addTracks(models.FileTypeMP3, "Part 2.mp3", "Part 1.mp3")

	rec := f.serve(single, false)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "audio/mpeg", rec.Header().Get("Content-Type"))
	assert.Equal(t, `attachment; filename="Dune.mp3"`, rec.Header().Get("Content-Disposition"))
	assert.Equal(t, "interview.mp3", rec.Body.String())

	rec = f.serve(multi, false)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "application/zip", rec.Header().Get("Content-Type"))
	assert.Equal(t, `attachment; filename="Dune.zip"`, rec.Header().Get("Content-Disposition"))
	r, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	require.NoError(t, err)
	var names []string
	for _, entry := range r.File {
		rc, err := entry.Open()
		require.NoError(t, err)
		content, err := io.ReadAll(rc)
		require.NoError(t, rc.Close())
		require.NoError(t, err)
		assert.Equal(t, entry.Name, string(content))
		names = append(names, entry.Name)
	}
	assert.Equal(t, []string{"Part 2.mp3", "Part 1.mp3"}, names, "in play order")
}
