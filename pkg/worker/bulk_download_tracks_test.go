package worker

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/pkg/downloadcache"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// bulkTrackFile stores a main audiobook File of fileType in book, made of
// Tracks written under the book's folder at the relative paths given, each
// holding its own path as its bytes.
func bulkTrackFile(t *testing.T, tc *testContext, book *models.Book, fileType string, rels ...string) *models.File {
	t.Helper()
	var tracks []*models.FileTrack
	for _, rel := range rels {
		path := filepath.Join(book.Filepath, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(rel), 0o644))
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

// A bulk download takes an MP3 File and a File of several Tracks as their
// Originals: the .mp3 under the File's download name, and the Tracks in
// play order in a folder named like the File's download.
func TestProcessBulkDownloadJob_IncludesTrackOriginals(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	tc.worker.downloadCache = downloadcache.NewCache(t.TempDir(), 1<<30)
	t.Cleanup(tc.worker.downloadCache.Wait)

	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})
	libraryID := tc.listLibraryIDs()[0]
	newBook := func(title string) *models.Book {
		book := &models.Book{
			LibraryID: libraryID, Title: title, TitleSource: models.DataSourceFilepath,
			SortTitle: title, SortTitleSource: models.DataSourceFilepath,
			AuthorSource: models.DataSourceFilepath, Filepath: filepath.Join(libDir, title),
		}
		_, err := tc.db.NewInsert().Model(book).Exec(tc.ctx)
		require.NoError(t, err)
		return book
	}
	single := bulkTrackFile(t, tc, newBook("Interview"), models.FileTypeMP3, "interview.mp3")
	// Stored out of name order, to show the zip follows the play order.
	multi := bulkTrackFile(t, tc, newBook("Long Book"), models.FileTypeM4B, "CD 2/01.m4b", "CD 1/01.m4b")

	job := &models.Job{
		Type:       models.JobTypeBulkDownload,
		Status:     models.JobStatusInProgress,
		DataParsed: &models.JobBulkDownloadData{FileIDs: []int{single.ID, multi.ID}},
	}
	require.NoError(t, tc.worker.jobService.CreateJob(tc.ctx, job))
	jobLog := tc.worker.jobLogService.NewJobLogger(tc.ctx, job.ID, tc.worker.log)
	require.NoError(t, tc.worker.ProcessBulkDownloadJob(tc.ctx, job, jobLog))

	data := job.DataParsed.(*models.JobBulkDownloadData)
	assert.Equal(t, 2, data.FileCount)
	archive, err := zip.OpenReader(filepath.Join(tc.worker.downloadCache.BulkZipDir(), data.ZipFilename))
	require.NoError(t, err)
	defer archive.Close()

	var entries [][2]string
	for _, entry := range archive.File {
		r, err := entry.Open()
		require.NoError(t, err)
		content, err := io.ReadAll(r)
		require.NoError(t, err)
		r.Close()
		entries = append(entries, [2]string{entry.Name, string(content)})
	}
	assert.Equal(t, [][2]string{
		{"Interview.mp3", "interview.mp3"},
		{"Long Book/CD 2/01.m4b", "CD 2/01.m4b"},
		{"Long Book/CD 1/01.m4b", "CD 1/01.m4b"},
	}, entries)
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
	require.NoError(t, os.WriteFile(filepath.Join(book.Filepath, "02.mp3"), []byte("a longer replacement"), 0o644))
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
