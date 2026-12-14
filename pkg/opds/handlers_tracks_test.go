package opds

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// addTrackBook adds a book titled title with one main audiobook File of
// fileType made of Tracks written under a new directory, named by rels and
// holding their own names as bytes, in play order.
func (f *deliveryFixture) addTrackBook(title, fileType string, rels ...string) *models.File {
	f.t.Helper()
	ctx := context.Background()
	f.addBook(title, "")
	dir := f.t.TempDir()
	var tracks []*models.FileTrack
	for _, rel := range rels {
		path := filepath.Join(dir, rel)
		require.NoError(f.t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(f.t, os.WriteFile(path, []byte(rel), 0o600))
		tracks = append(tracks, &models.FileTrack{Filepath: path, FilesizeBytes: int64(len(rel)), DurationSeconds: 1})
	}
	file := &models.File{
		LibraryID: f.lib.ID, BookID: f.lastBook.ID, FileType: fileType, FileRole: models.FileRoleMain,
		Filepath: tracks[0].Filepath, FilesizeBytes: 1,
	}
	_, err := f.db.NewInsert().Model(file).Exec(ctx)
	require.NoError(f.t, err)
	require.NoError(f.t, books.NewService(f.db, appsettings.NewService(f.db)).CreateFileTracks(ctx, file, tracks))
	return file
}

// zipNames returns the names of body's zip entries in order, each with its
// bytes.
func zipNames(t *testing.T, body []byte) [][2]string {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	require.NoError(t, err)
	var out [][2]string
	for _, entry := range r.File {
		rc, err := entry.Open()
		require.NoError(t, err)
		content, err := io.ReadAll(rc)
		require.NoError(t, rc.Close())
		require.NoError(t, err)
		out = append(out, [2]string{entry.Name, string(content)})
	}
	return out
}

// An MP3 File, or a File of several Tracks, goes over OPDS as its
// Original, and its acquisition link says so: the .mp3 itself, or a zip of
// its Tracks in play order.
func TestOPDS_TrackFilesDownloadAsTheirOriginal(t *testing.T) {
	t.Parallel()
	f := newDeliveryFixture(t)
	single := f.addTrackBook("Interview", models.FileTypeMP3, "interview.mp3")
	multi := f.addTrackBook("Dune", models.FileTypeM4B, "CD 1/01.m4b", "CD 2/01.m4b")
	now := time.Now()
	list := &models.List{CreatedAt: now, UpdatedAt: now, UserID: userID(t, f.db, "reader"), Name: "Audio", DefaultSort: models.ListSortTitleAsc}
	_, err := f.db.NewInsert().Model(list).Exec(context.Background())
	require.NoError(t, err)
	_, err = f.db.NewInsert().Model(&models.ListBook{ListID: list.ID, BookID: multi.BookID, AddedAt: now}).Exec(context.Background())
	require.NoError(t, err)

	code, body := f.get(fmt.Sprintf("/opds/v1/libraries/%d/all", f.lib.ID))
	require.Equal(t, http.StatusOK, code, body)
	assert.Contains(t, body, acquisitionHref(single, "mp3")+` type="audio/mpeg"`)
	assert.Contains(t, body, acquisitionHref(multi, "m4b")+` type="application/zip"`)

	code, body = f.get(fmt.Sprintf("/opds/v1/lists/%d", list.ID))
	require.Equal(t, http.StatusOK, code, body)
	assert.Contains(t, body, acquisitionHref(multi, "m4b")+` type="application/zip"`, "a list's feed knows the File's Tracks too")

	rec := serveOPDS(t, f.db, "reader", http.MethodGet, fmt.Sprintf("/opds/download/%d.mp3", single.ID))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "audio/mpeg", rec.Header().Get("Content-Type"))
	assert.Contains(t, rec.Header().Get("Content-Disposition"), `filename="Interview.mp3"`)
	assert.Equal(t, "interview.mp3", rec.Body.String())

	for _, path := range []string{fmt.Sprintf("/opds/download/%d.m4b", multi.ID), fmt.Sprintf("/opds/download/%d", multi.ID)} {
		rec = serveOPDS(t, f.db, "reader", http.MethodGet, path)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Equal(t, "application/zip", rec.Header().Get("Content-Type"), path)
		assert.Contains(t, rec.Header().Get("Content-Disposition"), `filename="Dune.zip"`, path)
		assert.Equal(t, [][2]string{{"CD 1/01.m4b", "CD 1/01.m4b"}, {"CD 2/01.m4b", "CD 2/01.m4b"}}, zipNames(t, rec.Body.Bytes()), path)
	}
}
