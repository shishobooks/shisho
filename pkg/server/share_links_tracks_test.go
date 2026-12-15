package server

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
)

// insertTracks adds a main audiobook File of fileType to book, made of
// Tracks written under its directory, named by rels, in play order: silent
// audio for an MP3, and its own name as bytes for an M4B.
func (f *shareLinksFixture) insertTracks(ctx context.Context, book *models.Book, fileType string, rels ...string) *models.File {
	f.t.Helper()
	var tracks []*models.FileTrack
	for _, rel := range rels {
		path := filepath.Join(book.Filepath, rel)
		require.NoError(f.t, os.MkdirAll(filepath.Dir(path), 0o755))
		content := []byte(rel)
		if fileType == models.FileTypeMP3 {
			content = testgen.SilentMP3(20)
		}
		require.NoError(f.t, os.WriteFile(path, content, 0o600))
		tracks = append(tracks, &models.FileTrack{Filepath: path, FilesizeBytes: int64(len(rel)), DurationSeconds: 1})
	}
	file := &models.File{
		LibraryID: book.LibraryID, BookID: book.ID, FileType: fileType, FileRole: models.FileRoleMain,
		Filepath: tracks[0].Filepath, FilesizeBytes: 1,
	}
	_, err := f.db.NewInsert().Model(file).Exec(ctx)
	require.NoError(f.t, err)
	require.NoError(f.t, books.NewService(f.db, appsettings.NewService(f.db)).CreateFileTracks(ctx, file, tracks))
	return file
}

// shareZip returns body's zip entries' names and bytes, in order.
func shareZip(t *testing.T, body []byte) ([]string, [][]byte) {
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

func sharedMP3Title(t *testing.T, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "out.mp3")
	require.NoError(t, os.WriteFile(path, content, 0o600))
	meta, err := mp3.Parse(path)
	require.NoError(t, err)
	return meta.Title
}

// A Share Link sends an MP3 File with Shisho's metadata: the retagged .mp3,
// or for several Tracks a zip of them retagged, counted as a download like
// any other.
func TestShareLinks_MP3FilesDownloadRetagged(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newShareLinksFixture(t)
	f.setSharing(true, false)
	single := f.insertTracks(ctx, f.bookA, models.FileTypeMP3, "interview.mp3")
	multi := f.insertTracks(ctx, f.bookA, models.FileTypeMP3, "Part 2.mp3", "Part 1.mp3")
	link := f.mustCreate(f.admin, f.bookA, `{}`)

	rec := f.shareGet(link.Token, shareFilePath(single, "/download"))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "audio/mpeg", rec.Header().Get("Content-Type"))
	assert.Equal(t, `attachment; filename="Saga - Alpha.mp3"`, rec.Header().Get("Content-Disposition"))
	assert.Equal(t, "Alpha", sharedMP3Title(t, rec.Body.Bytes()))

	for _, suffix := range []string{"/download", "/download/mp3"} {
		rec = f.shareGet(link.Token, shareFilePath(multi, suffix))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Equal(t, "application/zip", rec.Header().Get("Content-Type"), suffix)
		assert.Equal(t, `attachment; filename="Saga - Alpha.zip"`, rec.Header().Get("Content-Disposition"), suffix)
		names, contents := shareZip(t, rec.Body.Bytes())
		assert.Equal(t, []string{"01 - Alpha.mp3", "02 - Alpha.mp3"}, names, suffix)
		for _, content := range contents {
			assert.Equal(t, "Alpha", sharedMP3Title(t, content), suffix)
		}
	}
	assert.Equal(t, 3, f.listed(f.bookA)[link.ID].DownloadCount)
}

// A Share Link sends an M4B File of several Tracks joined into one M4B
// carrying Shisho's metadata, under /download and /download/m4b alike.
func TestShareLinks_M4BTracksDownloadJoined(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	ctx := context.Background()
	f := newShareLinksFixture(t)
	f.setSharing(true, false)
	multi := f.insertTracks(ctx, f.bookA, models.FileTypeM4B, "Part 1.m4b", "Part 2.m4b")
	var tracks []*models.FileTrack
	require.NoError(t, f.db.NewSelect().Model(&tracks).Where("file_id = ?", multi.ID).Scan(ctx))
	for _, track := range tracks {
		testgen.GenerateM4B(t, filepath.Dir(track.Filepath), filepath.Base(track.Filepath), testgen.M4BOptions{Duration: 2, SampleRate: 44100, Channels: 1})
		codec := "aac"
		track.Codec, track.SampleRateHz, track.Channels = &codec, pointerutil.Int(44100), pointerutil.Int(1)
		_, err := f.db.NewUpdate().Model(track).Column("codec", "sample_rate_hz", "channels").WherePK().Exec(ctx)
		require.NoError(t, err)
	}
	link := f.mustCreate(f.admin, f.bookA, `{}`)

	for _, suffix := range []string{"/download", "/download/m4b"} {
		rec := f.shareGet(link.Token, shareFilePath(multi, suffix))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Equal(t, "audio/mp4", rec.Header().Get("Content-Type"), suffix)
		assert.Equal(t, `attachment; filename="Saga - Alpha.m4b"`, rec.Header().Get("Content-Disposition"), suffix)
		path := filepath.Join(t.TempDir(), "joined.m4b")
		require.NoError(t, os.WriteFile(path, rec.Body.Bytes(), 0o600))
		meta, err := mp4.ParseFull(path)
		require.NoError(t, err, suffix)
		assert.Equal(t, "Alpha", meta.Title, suffix)
		assert.InDelta(t, 4, meta.Duration.Seconds(), 0.3, suffix)
	}
}

// Without ffmpeg, a Share Link sends an M4B File of several Tracks as its
// Original Track zip. It overrides ffmpeg for the whole process, so it
// doesn't run in parallel.
func TestShareLinks_M4BTracksWithoutFFmpegAreTheirOriginal(t *testing.T) {
	defer ffmpeg.Override("shisho-no-such-ffmpeg")()
	ctx := context.Background()
	f := newShareLinksFixture(t)
	f.setSharing(true, false)
	multi := f.insertTracks(ctx, f.bookA, models.FileTypeM4B, "Part 2.m4b", "Part 1.m4b")
	link := f.mustCreate(f.admin, f.bookA, `{}`)

	for _, suffix := range []string{"/download", "/download/m4b"} {
		rec := f.shareGet(link.Token, shareFilePath(multi, suffix))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Equal(t, "application/zip", rec.Header().Get("Content-Type"), suffix)
		assert.Equal(t, `attachment; filename="Saga - Alpha.zip"`, rec.Header().Get("Content-Disposition"), suffix)
		names, _ := shareZip(t, rec.Body.Bytes())
		assert.Equal(t, []string{"Part 2.m4b", "Part 1.m4b"}, names, "in play order, %s", suffix)
	}
}
