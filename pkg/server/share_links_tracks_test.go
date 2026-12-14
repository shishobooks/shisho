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

	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// insertTracks adds a main audiobook File of fileType to book, made of
// Tracks written under its directory, named by rels and holding their own
// names as bytes, in play order.
func (f *shareLinksFixture) insertTracks(ctx context.Context, book *models.Book, fileType string, rels ...string) *models.File {
	f.t.Helper()
	var tracks []*models.FileTrack
	for _, rel := range rels {
		path := filepath.Join(book.Filepath, rel)
		require.NoError(f.t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(f.t, os.WriteFile(path, []byte(rel), 0o600))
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

// A Share Link sends an MP3 File, or a File of several Tracks, as its
// Original: the .mp3 itself, or a zip of its Tracks in play order, counted
// as a download like any other.
func TestShareLinks_TrackFilesDownloadAsTheirOriginal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newShareLinksFixture(t)
	f.setSharing(true, false)
	single := f.insertTracks(ctx, f.bookA, models.FileTypeMP3, "interview.mp3")
	multi := f.insertTracks(ctx, f.bookA, models.FileTypeM4B, "Part 2.m4b", "Part 1.m4b")
	link := f.mustCreate(f.admin, f.bookA, `{}`)

	rec := f.shareGet(link.Token, shareFilePath(single, "/download"))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "audio/mpeg", rec.Header().Get("Content-Type"))
	assert.Equal(t, `attachment; filename="Saga - Alpha.mp3"`, rec.Header().Get("Content-Disposition"))
	assert.Equal(t, "interview.mp3", rec.Body.String())

	for _, suffix := range []string{"/download", "/download/m4b"} {
		rec = f.shareGet(link.Token, shareFilePath(multi, suffix))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Equal(t, "application/zip", rec.Header().Get("Content-Type"), suffix)
		assert.Equal(t, `attachment; filename="Saga - Alpha.zip"`, rec.Header().Get("Content-Disposition"), suffix)
		r, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
		require.NoError(t, err, suffix)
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
		assert.Equal(t, []string{"Part 2.m4b", "Part 1.m4b"}, names, "in play order, %s", suffix)
	}
	assert.Equal(t, 3, f.listed(f.bookA)[link.ID].DownloadCount)
}
