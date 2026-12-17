package worker

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/robinjoseph08/golib/pointerutil"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/downloadcache"
	"github.com/shishobooks/shisho/pkg/ffmpeg"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// bulkTrackFile stores a main audiobook File of fileType in book, made of
// Tracks written under the book's folder at the relative paths given: silent
// audio for an MP3, and its own path as its bytes for an M4B.
func bulkTrackFile(t *testing.T, tc *testContext, book *models.Book, fileType string, rels ...string) *models.File {
	t.Helper()
	var tracks []*models.FileTrack
	for _, rel := range rels {
		path := filepath.Join(book.Filepath, rel)
		content := []byte(rel)
		if fileType == models.FileTypeMP3 {
			content = testgen.SilentMP3(20)
		}
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, content, 0o644))
		tracks = append(tracks, &models.FileTrack{Filepath: path, FilesizeBytes: int64(len(rel)), DurationSeconds: 1})
	}
	file := &models.File{
		LibraryID: book.LibraryID, BookID: book.ID, FileType: fileType, FileRole: models.FileRoleMain,
		Filepath: tracks[0].Filepath, FilesizeBytes: 1,
	}
	_, err := tc.db.NewInsert().Model(file).Exec(tc.ctx)
	require.NoError(t, err)
	require.NoError(t, tc.bookService.CreateFileTracks(tc.ctx, file, tracks))
	return file
}

// newBulkBook stores a Book titled title in the test's library.
func newBulkBook(t *testing.T, tc *testContext, libDir, title string) *models.Book {
	t.Helper()
	book := &models.Book{
		LibraryID: tc.listLibraryIDs()[0], Title: title, TitleSource: models.DataSourceFilepath,
		SortTitle: title, SortTitleSource: models.DataSourceFilepath,
		AuthorSource: models.DataSourceFilepath, Filepath: filepath.Join(libDir, title),
	}
	_, err := tc.db.NewInsert().Model(book).Exec(tc.ctx)
	require.NoError(t, err)
	return book
}

// runBulkDownload runs a bulk download of files and returns the zip's
// entries' names and bytes, in order.
func runBulkDownload(t *testing.T, tc *testContext, files ...*models.File) ([]string, [][]byte) {
	t.Helper()
	var ids []int
	for _, f := range files {
		ids = append(ids, f.ID)
	}
	job := &models.Job{
		Type:       models.JobTypeBulkDownload,
		Status:     models.JobStatusInProgress,
		DataParsed: &models.JobBulkDownloadData{FileIDs: ids},
	}
	require.NoError(t, tc.worker.jobService.CreateJob(tc.ctx, job))
	jobLog := tc.worker.jobLogService.NewJobLogger(tc.ctx, job.ID, tc.worker.log)
	require.NoError(t, tc.worker.ProcessBulkDownloadJob(tc.ctx, job, jobLog))

	data := job.DataParsed.(*models.JobBulkDownloadData)
	assert.Equal(t, len(files), data.FileCount)
	archive, err := zip.OpenReader(filepath.Join(tc.worker.downloadCache.BulkZipDir(), data.ZipFilename))
	require.NoError(t, err)
	defer archive.Close()
	var names []string
	var contents [][]byte
	for _, entry := range archive.File {
		r, err := entry.Open()
		require.NoError(t, err)
		content, err := io.ReadAll(r)
		require.NoError(t, err)
		r.Close()
		names = append(names, entry.Name)
		contents = append(contents, content)
	}
	return names, contents
}

// A bulk download takes an MP3 File as its Generated File: the retagged
// .mp3 under the File's download name, and an MP3 File of several Tracks as
// a folder named like its zip download, holding its retagged Tracks.
func TestProcessBulkDownloadJob_IncludesGeneratedMP3s(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	tc.worker.downloadCache = downloadcache.NewCache(t.TempDir(), 1<<30)
	t.Cleanup(tc.worker.downloadCache.Wait)
	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})

	single := bulkTrackFile(t, tc, newBulkBook(t, tc, libDir, "Interview"), models.FileTypeMP3, "interview.mp3")
	multi := bulkTrackFile(t, tc, newBulkBook(t, tc, libDir, "Long Book"), models.FileTypeMP3, "CD 1/01.mp3", "CD 2/01.mp3")

	names, contents := runBulkDownload(t, tc, single, multi)
	assert.Equal(t, []string{"Interview.mp3", "Long Book/01 - Long Book.mp3", "Long Book/02 - Long Book.mp3"}, names)
	for i, content := range contents {
		meta := parseMP3(t, content)
		assert.Equal(t, []string{"Interview", "Long Book", "Long Book"}[i], meta.Title, "%s carries Shisho's metadata", names[i])
	}
}

// Without ffmpeg to join them, an M4B File of several Tracks goes in as its
// Original Tracks, in play order in a folder named like its zip download.
// It overrides ffmpeg for the whole process, so it doesn't run in parallel.
func TestProcessBulkDownloadJob_UnjoinableM4BIsItsOriginalTracks(t *testing.T) {
	defer ffmpeg.Override("shisho-no-such-ffmpeg")()
	tc := newTestContext(t)
	tc.worker.downloadCache = downloadcache.NewCache(t.TempDir(), 1<<30)
	t.Cleanup(tc.worker.downloadCache.Wait)
	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})

	// Stored out of name order, to show the folder follows the play order.
	multi := bulkTrackFile(t, tc, newBulkBook(t, tc, libDir, "Long Book"), models.FileTypeM4B, "CD 2/01.m4b", "CD 1/01.m4b")

	names, contents := runBulkDownload(t, tc, multi)
	assert.Equal(t, []string{"Long Book/CD 2/01.m4b", "Long Book/CD 1/01.m4b"}, names)
	assert.Equal(t, [][]byte{[]byte("CD 2/01.m4b"), []byte("CD 1/01.m4b")}, contents)
}

// A bulk zip made while ffmpeg was missing isn't reused once it's there:
// the M4B then goes in joined, not as its Original Tracks. It overrides
// ffmpeg for the whole process, so it doesn't run in parallel.
func TestProcessBulkDownloadJob_JoinsOnceFFmpegIsThere(t *testing.T) {
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	tc.worker.downloadCache = downloadcache.NewCache(t.TempDir(), 1<<30)
	t.Cleanup(tc.worker.downloadCache.Wait)
	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})
	multi := bulkTrackFile(t, tc, newBulkBook(t, tc, libDir, "Long Book"), models.FileTypeM4B, "01.m4b", "02.m4b")
	var tracks []*models.FileTrack
	require.NoError(t, tc.db.NewSelect().Model(&tracks).Where("file_id = ?", multi.ID).Scan(tc.ctx))
	for _, track := range tracks {
		testgen.GenerateM4B(t, filepath.Dir(track.Filepath), filepath.Base(track.Filepath), testgen.M4BOptions{Duration: 1, SampleRate: 44100, Channels: 1})
		codec := "aac"
		track.Codec, track.SampleRateHz, track.Channels = &codec, pointerutil.Int(44100), pointerutil.Int(1)
		_, err := tc.db.NewUpdate().Model(track).Column("codec", "sample_rate_hz", "channels").WherePK().Exec(tc.ctx)
		require.NoError(t, err)
	}

	restore := ffmpeg.Override("shisho-no-such-ffmpeg")
	names, _ := runBulkDownload(t, tc, multi)
	restore()
	assert.Equal(t, []string{"Long Book/01.m4b", "Long Book/02.m4b"}, names)

	names, _ = runBulkDownload(t, tc, multi)
	assert.Equal(t, []string{"Long Book.m4b"}, names)
}

func parseMP3(t *testing.T, content []byte) *mediafile.ParsedMetadata {
	t.Helper()
	path := filepath.Join(t.TempDir(), "entry.mp3")
	require.NoError(t, os.WriteFile(path, content, 0o600))
	meta, err := mp3.Parse(path)
	require.NoError(t, err)
	return meta
}

// A Track replaced on disk changes the bulk zip, though the File's first
// Track, which its fingerprint stats, is the same.
func TestProcessBulkDownloadJob_TrackChangeRebuildsTheZip(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	tc.worker.downloadCache = downloadcache.NewCache(t.TempDir(), 1<<30)
	t.Cleanup(tc.worker.downloadCache.Wait)

	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})
	book := &models.Book{
		LibraryID: tc.listLibraryIDs()[0], Title: "Parts", TitleSource: models.DataSourceFilepath,
		SortTitle: "Parts", SortTitleSource: models.DataSourceFilepath,
		AuthorSource: models.DataSourceFilepath, Filepath: filepath.Join(libDir, "Parts"),
	}
	_, err := tc.db.NewInsert().Model(book).Exec(tc.ctx)
	require.NoError(t, err)
	file := bulkTrackFile(t, tc, book, models.FileTypeMP3, "01.mp3", "02.mp3")

	run := func() string {
		job := &models.Job{
			Type:       models.JobTypeBulkDownload,
			Status:     models.JobStatusInProgress,
			DataParsed: &models.JobBulkDownloadData{FileIDs: []int{file.ID}},
		}
		require.NoError(t, tc.worker.jobService.CreateJob(tc.ctx, job))
		require.NoError(t, tc.worker.ProcessBulkDownloadJob(tc.ctx, job, tc.worker.jobLogService.NewJobLogger(tc.ctx, job.ID, tc.worker.log)))
		return job.DataParsed.(*models.JobBulkDownloadData).FingerprintHash
	}
	before := run()
	require.NoError(t, os.WriteFile(filepath.Join(book.Filepath, "02.mp3"), testgen.SilentMP3(30), 0o644))
	assert.NotEqual(t, before, run())
}

// A book joining a series renames its other books' downloads, which pad
// their numbers to the series' highest (downloadcache), so the bulk zip of
// files that didn't change is made again with the new names.
func TestProcessBulkDownloadJob_SeriesGrowthRenamesTheEntries(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	tc.worker.downloadCache = downloadcache.NewCache(t.TempDir(), 1<<30)
	t.Cleanup(tc.worker.downloadCache.Wait)

	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})
	libraryID := tc.listLibraryIDs()[0]
	series := &models.Series{
		LibraryID: libraryID, Name: "Saga", NameSource: models.DataSourceManual,
		SortName: "Saga", SortNameSource: models.DataSourceManual,
	}
	_, err := tc.db.NewInsert().Model(series).Exec(tc.ctx)
	require.NoError(t, err)
	join := func(title string, number float64) *models.Book {
		book := &models.Book{
			LibraryID: libraryID, Title: title, TitleSource: models.DataSourceFilepath,
			SortTitle: title, SortTitleSource: models.DataSourceFilepath,
			AuthorSource: models.DataSourceFilepath, Filepath: filepath.Join(libDir, title),
		}
		_, err := tc.db.NewInsert().Model(book).Exec(tc.ctx)
		require.NoError(t, err)
		_, err = tc.db.NewInsert().Model(&models.BookSeries{BookID: book.ID, SeriesID: series.ID, SeriesNumber: &number, SortOrder: 1}).Exec(tc.ctx)
		require.NoError(t, err)
		return book
	}
	file := bulkTrackFile(t, tc, join("Second", 2), models.FileTypeMP3, "second.mp3")

	entries := func() []string {
		job := &models.Job{
			Type:       models.JobTypeBulkDownload,
			Status:     models.JobStatusInProgress,
			DataParsed: &models.JobBulkDownloadData{FileIDs: []int{file.ID}},
		}
		require.NoError(t, tc.worker.jobService.CreateJob(tc.ctx, job))
		require.NoError(t, tc.worker.ProcessBulkDownloadJob(tc.ctx, job, tc.worker.jobLogService.NewJobLogger(tc.ctx, job.ID, tc.worker.log)))
		archive, err := zip.OpenReader(filepath.Join(tc.worker.downloadCache.BulkZipDir(), job.DataParsed.(*models.JobBulkDownloadData).ZipFilename))
		require.NoError(t, err)
		defer archive.Close()
		var names []string
		for _, entry := range archive.File {
			names = append(names, entry.Name)
		}
		return names
	}
	assert.Equal(t, []string{"Saga 2 - Second.mp3"}, entries())
	join("Twelfth", 12)
	assert.Equal(t, []string{"Saga 02 - Second.mp3"}, entries())
}

// A Track zip's ASCII entries put under a non-ASCII folder are marked
// UTF-8, so a zip reader doesn't read the folder's name as CP437.
func TestAddZipToBulkZip_MarksNonASCIINamesUTF8(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "tracks.zip")
	out, err := os.Create(src)
	require.NoError(t, err)
	zw := zip.NewWriter(out)
	w, err := zw.CreateHeader(&zip.FileHeader{Name: "01 - Title.mp3", Method: zip.Store})
	require.NoError(t, err)
	_, err = w.Write([]byte("audio"))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	require.NoError(t, out.Close())

	var buf bytes.Buffer
	bulk := zip.NewWriter(&buf)
	require.NoError(t, addZipToBulkZip(t.Context(), bulk, "宮沢 - Title", src))
	require.NoError(t, bulk.Close())

	r, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	require.NoError(t, err)
	require.Len(t, r.File, 1)
	assert.Equal(t, "宮沢 - Title/01 - Title.mp3", r.File[0].Name)
	assert.NotZero(t, r.File[0].Flags&0x800, "the UTF-8 flag")
}

// An entry carries its file's modification time, which an unzip tool
// otherwise shows as 1 January 1980, the earliest date a zip can hold.
func TestAddToBulkZip_DatesTheEntry(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "Book.m4b")
	require.NoError(t, os.WriteFile(path, []byte("audio"), 0o600))
	modified := time.Date(2024, 5, 6, 7, 8, 10, 0, time.UTC)
	require.NoError(t, os.Chtimes(path, modified, modified))

	var buf bytes.Buffer
	bulk := zip.NewWriter(&buf)
	require.NoError(t, addToBulkZip(bulk, "Book.m4b", path))
	require.NoError(t, bulk.Close())

	r, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	require.NoError(t, err)
	require.Len(t, r.File, 1)
	assert.True(t, modified.Equal(r.File[0].Modified), "dated %s", r.File[0].Modified)
}
