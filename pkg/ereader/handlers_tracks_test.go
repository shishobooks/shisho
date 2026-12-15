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

	"github.com/robinjoseph08/golib/pointerutil"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/ffmpeg"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp3"
	"github.com/shishobooks/shisho/pkg/mp4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// addTracks adds a main audiobook File of fileType made of Tracks written
// under the book's directory, named by rels, in play order: silent audio for
// an MP3, and its own name as bytes for an M4B.
func (f *downloadFixture) addTracks(fileType string, rels ...string) *models.File {
	f.t.Helper()
	ctx := context.Background()
	var tracks []*models.FileTrack
	for _, rel := range rels {
		path := filepath.Join(f.dir, rel)
		require.NoError(f.t, os.MkdirAll(filepath.Dir(path), 0o755))
		content := []byte(rel)
		if fileType == models.FileTypeMP3 {
			content = testgen.SilentMP3(20)
		}
		require.NoError(f.t, os.WriteFile(path, content, 0o600))
		tracks = append(tracks, &models.FileTrack{Filepath: path, FilesizeBytes: int64(len(rel)), DurationSeconds: 1})
	}
	file := f.addFile(fileType, models.FileRoleMain, tracks[0].Filepath)
	require.NoError(f.t, books.NewService(f.db, appsettings.NewService(f.db)).CreateFileTracks(ctx, file, tracks))
	return file
}

// zipEntries returns body's zip entries' names and bytes, in order.
func zipEntries(t *testing.T, body []byte) ([]string, [][]byte) {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	require.NoError(t, err)
	var names []string
	var contents [][]byte
	for _, entry := range r.File {
		rc, err := entry.Open()
		require.NoError(t, err)
		content, err := io.ReadAll(rc)
		require.NoError(t, rc.Close())
		require.NoError(t, err)
		names = append(names, entry.Name)
		contents = append(contents, content)
	}
	return names, contents
}

func mp3Title(t *testing.T, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "out.mp3")
	require.NoError(t, os.WriteFile(path, content, 0o600))
	meta, err := mp3.Parse(path)
	require.NoError(t, err)
	return meta.Title
}

// An MP3 File goes to the eReader browser with Shisho's metadata: the
// retagged .mp3, or for several Tracks a zip of them retagged.
func TestDownloadHandlers_MP3FilesAreRetagged(t *testing.T) {
	t.Parallel()
	f := newDownloadFixture(t, "Dune")
	single := f.addTracks(models.FileTypeMP3, "interview.mp3")
	multi := f.addTracks(models.FileTypeMP3, "Part 2.mp3", "Part 1.mp3")

	rec := f.serve(single, false)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "audio/mpeg", rec.Header().Get("Content-Type"))
	assert.Equal(t, `attachment; filename="Dune.mp3"`, rec.Header().Get("Content-Disposition"))
	assert.Equal(t, "Dune", mp3Title(t, rec.Body.Bytes()))

	rec = f.serve(multi, false)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "application/zip", rec.Header().Get("Content-Type"))
	assert.Equal(t, `attachment; filename="Dune.zip"`, rec.Header().Get("Content-Disposition"))
	names, contents := zipEntries(t, rec.Body.Bytes())
	assert.Equal(t, []string{"01 - Dune.mp3", "02 - Dune.mp3"}, names)
	for _, content := range contents {
		assert.Equal(t, "Dune", mp3Title(t, content))
	}
}

// An M4B File of several Tracks goes to the eReader browser joined into one
// M4B carrying Shisho's metadata.
func TestDownloadHandlers_M4BTracksAreJoined(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	f := newDownloadFixture(t, "Dune")
	multi := f.addTracks(models.FileTypeM4B, "Part 1.m4b", "Part 2.m4b")
	realM4BTracks(t, f.db, multi)

	rec := f.serve(multi, false)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "audio/mp4", rec.Header().Get("Content-Type"))
	assert.Equal(t, `attachment; filename="Dune.m4b"`, rec.Header().Get("Content-Disposition"))
	path := filepath.Join(t.TempDir(), "joined.m4b")
	require.NoError(t, os.WriteFile(path, rec.Body.Bytes(), 0o600))
	meta, err := mp4.ParseFull(path)
	require.NoError(t, err)
	assert.Equal(t, "Dune", meta.Title)
	assert.InDelta(t, 4, meta.Duration.Seconds(), 0.3)
}

// realM4BTracks replaces file's Tracks with two seconds of audio ffmpeg made
// and records their format, as a scan would.
func realM4BTracks(t *testing.T, db *bun.DB, file *models.File) {
	t.Helper()
	var tracks []*models.FileTrack
	require.NoError(t, db.NewSelect().Model(&tracks).Where("file_id = ?", file.ID).Scan(context.Background()))
	for _, track := range tracks {
		testgen.GenerateM4B(t, filepath.Dir(track.Filepath), filepath.Base(track.Filepath), testgen.M4BOptions{Duration: 2, SampleRate: 44100, Channels: 1})
		codec := "aac"
		track.Codec, track.SampleRateHz, track.Channels = &codec, pointerutil.Int(44100), pointerutil.Int(1)
		_, err := db.NewUpdate().Model(track).Column("codec", "sample_rate_hz", "channels").WherePK().Exec(context.Background())
		require.NoError(t, err)
	}
}

// Without ffmpeg, an M4B File of several Tracks goes to the eReader browser
// as its Original Track zip. It overrides ffmpeg for the whole process, so
// it doesn't run in parallel.
func TestDownloadHandlers_M4BTracksWithoutFFmpegAreTheirOriginal(t *testing.T) {
	defer ffmpeg.Override("shisho-no-such-ffmpeg")()
	f := newDownloadFixture(t, "Dune")
	multi := f.addTracks(models.FileTypeM4B, "Part 2.m4b", "Part 1.m4b")

	rec := f.serve(multi, false)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "application/zip", rec.Header().Get("Content-Type"))
	assert.Equal(t, `attachment; filename="Dune.zip"`, rec.Header().Get("Content-Disposition"))
	names, contents := zipEntries(t, rec.Body.Bytes())
	assert.Equal(t, []string{"Part 2.m4b", "Part 1.m4b"}, names, "in play order")
	assert.Equal(t, [][]byte{[]byte("Part 2.m4b"), []byte("Part 1.m4b")}, contents)
}
