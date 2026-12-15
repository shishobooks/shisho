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

	"github.com/robinjoseph08/golib/pointerutil"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/ffmpeg"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp3"
	"github.com/shishobooks/shisho/pkg/mp4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// addTrackBook adds a book titled title with one main audiobook File of
// fileType made of Tracks written under a new directory, named by rels, in
// play order. An MP3 Track is silent audio, and an M4B one holds its own
// name as bytes, or, with realM4B, two seconds of audio ffmpeg made.
func (f *deliveryFixture) addTrackBook(title, fileType string, rels ...string) *models.File {
	return f.addTrackBookOf(title, fileType, false, rels...)
}

func (f *deliveryFixture) addTrackBookOf(title, fileType string, realM4B bool, rels ...string) *models.File {
	f.t.Helper()
	ctx := context.Background()
	f.addBook(title, "")
	dir := f.t.TempDir()
	var tracks []*models.FileTrack
	for _, rel := range rels {
		path := filepath.Join(dir, rel)
		require.NoError(f.t, os.MkdirAll(filepath.Dir(path), 0o755))
		track := &models.FileTrack{Filepath: path, DurationSeconds: 1}
		switch {
		case fileType == models.FileTypeMP3:
			require.NoError(f.t, os.WriteFile(path, testgen.SilentMP3(20), 0o600))
		case realM4B:
			testgen.GenerateM4B(f.t, filepath.Dir(path), filepath.Base(path), testgen.M4BOptions{Duration: 2, SampleRate: 44100, Channels: 1})
			codec := "aac"
			track.Codec, track.SampleRateHz, track.Channels = &codec, pointerutil.Int(44100), pointerutil.Int(1)
		default:
			require.NoError(f.t, os.WriteFile(path, []byte(rel), 0o600))
		}
		tracks = append(tracks, track)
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

// addAudioList adds a list of "reader"'s holding the book of file.
func (f *deliveryFixture) addAudioList(file *models.File) *models.List {
	f.t.Helper()
	now := time.Now()
	list := &models.List{CreatedAt: now, UpdatedAt: now, UserID: userID(f.t, f.db, "reader"), Name: "Audio", DefaultSort: models.ListSortTitleAsc}
	_, err := f.db.NewInsert().Model(list).Exec(context.Background())
	require.NoError(f.t, err)
	_, err = f.db.NewInsert().Model(&models.ListBook{ListID: list.ID, BookID: file.BookID, AddedAt: now}).Exec(context.Background())
	require.NoError(f.t, err)
	return list
}

func parseMP3Bytes(t *testing.T, content []byte) *mediafile.ParsedMetadata {
	t.Helper()
	path := filepath.Join(t.TempDir(), "out.mp3")
	require.NoError(t, os.WriteFile(path, content, 0o600))
	meta, err := mp3.Parse(path)
	require.NoError(t, err)
	return meta
}

// An MP3 File goes over OPDS with Shisho's metadata, and its acquisition
// link says what it is: a retagged .mp3, or for several Tracks a zip of
// them retagged.
func TestOPDS_MP3FilesDownloadRetagged(t *testing.T) {
	t.Parallel()
	f := newDeliveryFixture(t)
	single := f.addTrackBook("Interview", models.FileTypeMP3, "interview.mp3")
	multi := f.addTrackBook("Dune", models.FileTypeMP3, "CD 1/01.mp3", "CD 2/01.mp3")
	list := f.addAudioList(multi)

	code, body := f.get(fmt.Sprintf("/opds/v1/libraries/%d/all", f.lib.ID))
	require.Equal(t, http.StatusOK, code, body)
	assert.Contains(t, body, acquisitionHref(single, "mp3")+` type="audio/mpeg"`)
	assert.Contains(t, body, acquisitionHref(multi, "mp3")+` type="application/zip"`)

	code, body = f.get(fmt.Sprintf("/opds/v1/lists/%d", list.ID))
	require.Equal(t, http.StatusOK, code, body)
	assert.Contains(t, body, acquisitionHref(multi, "mp3")+` type="application/zip"`, "a list's feed knows the File's Tracks too")

	rec := serveOPDS(t, f.db, "reader", http.MethodGet, fmt.Sprintf("/opds/download/%d.mp3", single.ID))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "audio/mpeg", rec.Header().Get("Content-Type"))
	assert.Contains(t, rec.Header().Get("Content-Disposition"), `filename="Interview.mp3"`)
	assert.Equal(t, "Interview", parseMP3Bytes(t, rec.Body.Bytes()).Title)

	for _, path := range []string{fmt.Sprintf("/opds/download/%d.mp3", multi.ID), fmt.Sprintf("/opds/download/%d", multi.ID)} {
		rec = serveOPDS(t, f.db, "reader", http.MethodGet, path)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Equal(t, "application/zip", rec.Header().Get("Content-Type"), path)
		assert.Contains(t, rec.Header().Get("Content-Disposition"), `filename="Dune.zip"`, path)
		entries := zipNames(t, rec.Body.Bytes())
		require.Len(t, entries, 2, path)
		assert.Equal(t, "01 - Dune.mp3", entries[0][0])
		assert.Equal(t, "02 - Dune.mp3", entries[1][0])
		assert.Equal(t, "Dune", parseMP3Bytes(t, []byte(entries[1][1])).Title)
	}
}

// An M4B File of several Tracks goes over OPDS as one joined M4B.
func TestOPDS_M4BTracksDownloadJoined(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	f := newDeliveryFixture(t)
	multi := f.addTrackBookOf("Dune", models.FileTypeM4B, true, "CD 1/01.m4b", "CD 2/01.m4b")

	code, body := f.get(fmt.Sprintf("/opds/v1/libraries/%d/all", f.lib.ID))
	require.Equal(t, http.StatusOK, code, body)
	assert.Contains(t, body, acquisitionHref(multi, "m4b")+` type="audio/mp4"`)

	rec := serveOPDS(t, f.db, "reader", http.MethodGet, fmt.Sprintf("/opds/download/%d.m4b", multi.ID))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "audio/mp4", rec.Header().Get("Content-Type"))
	assert.Contains(t, rec.Header().Get("Content-Disposition"), `filename="Dune.m4b"`)
	path := filepath.Join(t.TempDir(), "joined.m4b")
	require.NoError(t, os.WriteFile(path, rec.Body.Bytes(), 0o600))
	meta, err := mp4.ParseFull(path)
	require.NoError(t, err)
	assert.InDelta(t, 4, meta.Duration.Seconds(), 0.3)
}

// Without ffmpeg, an M4B File of several Tracks goes over OPDS as its
// Original Track zip, and its acquisition link says so. It overrides ffmpeg
// for the whole process, so it doesn't run in parallel.
func TestOPDS_M4BTracksWithoutFFmpegAreTheirOriginal(t *testing.T) {
	defer ffmpeg.Override("shisho-no-such-ffmpeg")()
	f := newDeliveryFixture(t)
	multi := f.addTrackBook("Dune", models.FileTypeM4B, "CD 1/01.m4b", "CD 2/01.m4b")
	list := f.addAudioList(multi)

	for _, feed := range []string{fmt.Sprintf("/opds/v1/libraries/%d/all", f.lib.ID), fmt.Sprintf("/opds/v1/lists/%d", list.ID)} {
		code, body := f.get(feed)
		require.Equal(t, http.StatusOK, code, body)
		assert.Contains(t, body, acquisitionHref(multi, "m4b")+` type="application/zip"`, feed)
	}

	for _, path := range []string{fmt.Sprintf("/opds/download/%d.m4b", multi.ID), fmt.Sprintf("/opds/download/%d", multi.ID)} {
		rec := serveOPDS(t, f.db, "reader", http.MethodGet, path)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Equal(t, "application/zip", rec.Header().Get("Content-Type"), path)
		assert.Contains(t, rec.Header().Get("Content-Disposition"), `filename="Dune.zip"`, path)
		assert.Equal(t, [][2]string{{"CD 1/01.m4b", "CD 1/01.m4b"}, {"CD 2/01.m4b", "CD 2/01.m4b"}}, zipNames(t, rec.Body.Bytes()), path)
	}
}

// Under the built-in rules, a Book with an M4B and an MP3 File delivers the
// M4B.
func TestOPDS_M4BWinsOverMP3(t *testing.T) {
	t.Parallel()
	f := newDeliveryFixture(t)
	files := f.addBook("Both", "", models.FileTypeM4B, models.FileTypeMP3)

	code, body := f.get(fmt.Sprintf("/opds/v1/libraries/%d/all", f.lib.ID))
	require.Equal(t, http.StatusOK, code, body)
	assert.Contains(t, body, acquisitionHref(files[models.FileTypeM4B], "m4b"))
	assert.NotContains(t, body, acquisitionHref(files[models.FileTypeMP3], "mp3"))
}
