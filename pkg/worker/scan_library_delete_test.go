package worker

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/joblogs"
	"github.com/shishobooks/shisho/pkg/jobs"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// createLibraryWithBooks creates a library named name holding count EPUBs,
// each in a book directory of its own, and returns its id and path. A scan of
// every library goes through them in name order.
func (tc *testContext) createLibraryWithBooks(name string, count int) (int, string) {
	tc.t.Helper()
	libraryPath := testgen.TempLibraryDir(tc.t)
	for i := range count {
		bookDir := testgen.CreateSubDir(tc.t, libraryPath, fmt.Sprintf("Book %d", i))
		testgen.GenerateEPUB(tc.t, bookDir, "book.epub", testgen.EPUBOptions{})
	}
	library := &models.Library{
		Name:             name,
		CoverAspectRatio: "book",
		LibraryPaths:     []*models.LibraryPath{{Filepath: libraryPath}},
	}
	require.NoError(tc.t, tc.libraryService.CreateLibrary(tc.ctx, library))
	return library.ID, libraryPath
}

// deleteLibraryMidScan makes the scan delete libraryID, as the delete
// handler does, when it starts on its first file under trigger. It returns
// the files the scan started on under each library path it is given.
// Starting other files waits for the delete, so a file started after the
// first is one the scan had already begun before the delete.
func (tc *testContext) deleteLibraryMidScan(trigger string, libraryID int) func(libraryPath string) int {
	tc.t.Helper()
	var mu sync.Mutex
	deleted := false
	var started []string
	tc.worker.beforeScanFile = func(path string) {
		mu.Lock()
		defer mu.Unlock()
		started = append(started, path)
		if deleted || !strings.HasPrefix(path, trigger+string(filepath.Separator)) {
			return
		}
		deleted = true
		// The scan's own goroutine, so no require.
		if err := tc.libraryService.DeleteLibrary(tc.ctx, libraryID); err != nil {
			tc.t.Errorf("delete library: %v", err)
		}
		tc.worker.StopLibraryJobs(libraryID)
	}
	return func(libraryPath string) int {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, path := range started {
			if strings.HasPrefix(path, libraryPath+string(filepath.Separator)) {
				n++
			}
		}
		return n
	}
}

// problemLogs returns the job's warning, error, and fatal log entries.
func (tc *testContext) problemLogs(jobID int) []string {
	tc.t.Helper()
	logs, err := tc.jobLogService.ListJobLogs(tc.ctx, joblogs.ListJobLogsOptions{
		JobID:  jobID,
		Levels: []string{models.LogLevelWarn, models.LogLevelError, models.LogLevelFatal},
	})
	require.NoError(tc.t, err)
	var messages []string
	for _, l := range logs {
		data := ""
		if l.Data != nil {
			data = *l.Data
		}
		messages = append(messages, l.Level+": "+l.Message+" "+data)
	}
	return messages
}

// Deleting a library while its scan runs stops the scan before it starts
// the library's remaining files, and the job stays failed.
func TestRunJob_StopsAScanWhoseLibraryIsDeleted(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	tc.initWorkerRuntime()
	tc.worker.processFuncs = map[string]func(context.Context, *models.Job, *joblogs.JobLogger) error{
		models.JobTypeScan: tc.worker.ProcessScanJob,
	}
	total := 2 * scanWorkerCount()
	libraryID, libraryPath := tc.createLibraryWithBooks("Library", total)
	startedUnder := tc.deleteLibraryMidScan(libraryPath, libraryID)

	created := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusPending, DataParsed: &models.JobScanData{}, LibraryID: &libraryID}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, created))

	tc.worker.runJob(tc.listJob())

	// Only the files the scan had begun before the delete, at most one per
	// file the scan processes at once.
	assert.LessOrEqual(t, startedUnder(libraryPath), scanWorkerCount())
	job, err := tc.jobService.RetrieveJob(tc.ctx, jobs.RetrieveJobOptions{ID: &created.ID})
	require.NoError(t, err)
	assert.Equal(t, models.JobStatusFailed, job.Status)
	assert.Empty(t, tc.listBooks())
	assert.Empty(t, tc.listFiles())
	assert.Empty(t, tc.problemLogs(created.ID))
}

// A scan of every library stops its work on one that is deleted while it is
// scanned, and goes on to scan the others.
func TestProcessScanJob_SkipsTheRestOfALibraryDeletedMidScan(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	total := 2 * scanWorkerCount()
	deletedID, deletedPath := tc.createLibraryWithBooks("A Deleted", total)
	keptID, _ := tc.createLibraryWithBooks("B Kept", 2)
	startedUnder := tc.deleteLibraryMidScan(deletedPath, deletedID)

	job := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, DataParsed: &models.JobScanData{}}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, job))
	require.NoError(t, tc.runScanJob(job))

	assert.LessOrEqual(t, startedUnder(deletedPath), scanWorkerCount())
	booksLeft := tc.listBooks()
	require.Len(t, booksLeft, 2)
	for _, b := range booksLeft {
		assert.Equal(t, keptID, b.LibraryID)
	}
	assert.Empty(t, tc.problemLogs(job.ID))
}

// A scan of every library skips one deleted after the scan listed it but
// before the scan reached it.
func TestProcessScanJob_SkipsALibraryDeletedBeforeItsTurn(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	firstID, firstPath := tc.createLibraryWithBooks("A First", 2)
	deletedID, deletedPath := tc.createLibraryWithBooks("B Deleted", 2)
	startedUnder := tc.deleteLibraryMidScan(firstPath, deletedID)

	job := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, DataParsed: &models.JobScanData{}}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, job))
	require.NoError(t, tc.runScanJob(job))

	assert.Zero(t, startedUnder(deletedPath))
	booksLeft := tc.listBooks()
	require.Len(t, booksLeft, 2)
	for _, b := range booksLeft {
		assert.Equal(t, firstID, b.LibraryID)
	}
	assert.Empty(t, tc.problemLogs(job.ID))
}

// Deleting a library while its hash generation runs stops the job before it
// starts the library's remaining files, and the job stays failed.
func TestRunJob_StopsHashGenerationWhoseLibraryIsDeleted(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	tc.initWorkerRuntime()
	tc.worker.processFuncs = map[string]func(context.Context, *models.Job, *joblogs.JobLogger) error{
		models.JobTypeHashGeneration: tc.worker.ProcessHashGenerationJob,
	}
	total := 2 * hashGenWorkerCount()
	libraryID, _ := tc.createLibraryWithBooks("Library", total)
	scan := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, DataParsed: &models.JobScanData{}, LibraryID: &libraryID}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, scan))
	require.NoError(t, tc.runScanJob(scan))
	require.Len(t, tc.listFiles(), total)
	// The scan queues a hash generation job, but this test runs its own.
	_, err := tc.db.NewDelete().Model((*models.Job)(nil)).Where("type = ?", models.JobTypeHashGeneration).Exec(tc.ctx)
	require.NoError(t, err)

	var mu sync.Mutex
	started := 0
	tc.worker.beforeHashFile = func(int) {
		mu.Lock()
		defer mu.Unlock()
		started++
		if started > 1 {
			return
		}
		// The job's own goroutine, so no require.
		if err := tc.libraryService.DeleteLibrary(tc.ctx, libraryID); err != nil {
			t.Errorf("delete library: %v", err)
		}
		tc.worker.StopLibraryJobs(libraryID)
	}

	created := &models.Job{
		Type:       models.JobTypeHashGeneration,
		Status:     models.JobStatusPending,
		LibraryID:  &libraryID,
		DataParsed: &models.JobHashGenerationData{LibraryID: libraryID},
	}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, created))
	tc.worker.runJob(tc.listJobOfType(models.JobTypeHashGeneration))

	mu.Lock()
	assert.LessOrEqual(t, started, hashGenWorkerCount())
	mu.Unlock()
	job, err := tc.jobService.RetrieveJob(tc.ctx, jobs.RetrieveJobOptions{ID: &created.ID})
	require.NoError(t, err)
	assert.Equal(t, models.JobStatusFailed, job.Status)
	assert.Empty(t, tc.problemLogs(created.ID))
}

// A scan step's warning reaches the job log, except once the scan was
// stopped because its library was deleted: a file that was halfway through
// then fails, and that isn't a problem with the file.
func TestScanWarn_QuietOnceTheLibraryIsDeleted(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	job := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, DataParsed: &models.JobScanData{}}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, job))
	jobLog := tc.jobLogService.NewJobLogger(tc.ctx, job.ID, logger.FromContext(tc.ctx))

	live, cancelLive := context.WithCancelCause(tc.ctx)
	defer cancelLive(nil)
	scanWarn(live, logger.FromContext(live), jobLog)("running", nil)

	shutdown, cancelShutdown := context.WithCancelCause(tc.ctx)
	cancelShutdown(context.Canceled)
	scanWarn(shutdown, logger.FromContext(shutdown), jobLog)("shutting down", nil)

	deleted, cancelDeleted := context.WithCancelCause(tc.ctx)
	cancelDeleted(errLibraryDeleted)
	scanWarn(deleted, logger.FromContext(deleted), jobLog)("library deleted", nil)

	problems := tc.problemLogs(job.ID)
	require.Len(t, problems, 2)
	assert.Contains(t, problems[0], "running")
	assert.Contains(t, problems[1], "shutting down")
}

// A scan of every library that shuts down after the delete of the library it
// is on still reports the shutdown, so the job isn't marked completed with a
// search index it never rebuilt.
func TestProcessScanJob_ReportsShutdownAfterTheLastLibraryIsDeleted(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	tc.createLibraryWithBooks("A Kept", 2)
	deletedID, deletedPath := tc.createLibraryWithBooks("B Deleted", 2*scanWorkerCount())

	ctx, shutdown := context.WithCancel(tc.ctx)
	defer shutdown()
	var once sync.Once
	tc.worker.beforeScanFile = func(path string) {
		if !strings.HasPrefix(path, deletedPath+string(filepath.Separator)) {
			return
		}
		once.Do(func() {
			// The scan's own goroutine, so no require.
			if err := tc.libraryService.DeleteLibrary(tc.ctx, deletedID); err != nil {
				t.Errorf("delete library: %v", err)
			}
			tc.worker.StopLibraryJobs(deletedID)
			shutdown()
		})
	}

	job := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, DataParsed: &models.JobScanData{}}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, job))
	jobLog := tc.jobLogService.NewJobLogger(tc.ctx, job.ID, logger.FromContext(tc.ctx))
	err := tc.worker.ProcessScanJob(ctx, job, jobLog)
	require.ErrorIs(t, err, context.Canceled)
}

// moveBooksAfterHashing scans the library at libraryPath, which holds count
// books from createLibraryWithBooks, records each file's sha256, and then
// renames every book directory, so the next scan's move reconciliation has a
// fingerprinted orphan and an unknown new path for each book. It returns the
// new paths.
func (tc *testContext) moveBooksAfterHashing(libraryID int, libraryPath string, count int) []string {
	tc.t.Helper()
	scan := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, DataParsed: &models.JobScanData{}, LibraryID: &libraryID}
	require.NoError(tc.t, tc.jobService.CreateJob(tc.ctx, scan))
	require.NoError(tc.t, tc.runScanJob(scan))
	files := tc.listFiles()
	require.Len(tc.t, files, count)
	for _, f := range files {
		hash, err := computeSHA256ForTest(f.Filepath)
		require.NoError(tc.t, err)
		require.NoError(tc.t, tc.fingerprintService.Insert(tc.ctx, f.ID, models.FingerprintAlgorithmSHA256, hash))
	}
	var moved []string
	for i := range count {
		newDir := filepath.Join(libraryPath, fmt.Sprintf("Moved %d", i))
		require.NoError(tc.t, os.Rename(filepath.Join(libraryPath, fmt.Sprintf("Book %d", i)), newDir))
		moved = append(moved, filepath.Join(newDir, "book.epub"))
	}
	return moved
}

// Deleting a library while its scan reconciles moves stops the
// reconciliation before it reads the library's other new files.
func TestProcessScanJob_StopsMoveReconciliationWhenTheLibraryIsDeleted(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	libraryID, libraryPath := tc.createLibraryWithBooks("Library", 4)
	tc.moveBooksAfterHashing(libraryID, libraryPath, 4)

	reconciled := 0
	tc.worker.beforeReconcilePath = func(string) {
		reconciled++
		if reconciled > 1 {
			return
		}
		require.NoError(t, tc.libraryService.DeleteLibrary(tc.ctx, libraryID))
		tc.worker.StopLibraryJobs(libraryID)
	}

	job := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, DataParsed: &models.JobScanData{}}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, job))
	require.NoError(t, tc.runScanJob(job))

	assert.Equal(t, 1, reconciled)
	assert.Empty(t, tc.problemLogs(job.ID))
}

// Move reconciliation stops before it looks up an orphan's fingerprint once
// its library is deleted.
func TestReconcileMoves_StopsOnceTheLibraryIsDeleted(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	libraryID, libraryPath := tc.createLibraryWithBooks("Library", 4)
	moved := tc.moveBooksAfterHashing(libraryID, libraryPath, 4)
	existing := tc.listFiles()
	cache := NewScanCache()
	cache.LoadKnownFiles(existing)

	job := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, DataParsed: &models.JobScanData{}}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, job))
	jobLog := tc.jobLogService.NewJobLogger(tc.ctx, job.ID, logger.FromContext(tc.ctx))
	ctx, cancel := context.WithCancelCause(tc.ctx)
	cancel(errLibraryDeleted)

	err := tc.worker.reconcileMoves(ctx, existing, moved, cache, jobLog)
	require.ErrorIs(t, err, context.Canceled)
	assert.Empty(t, tc.problemLogs(job.ID))
}

// Deleting a library while its scan cleans up orphaned files stops the
// cleanup and the organizing after it: a book directory holding only
// Shisho's sidecars stays on disk, since a deleted library's files are left
// alone, and nothing warns about the books that are gone.
func TestProcessScanJob_StopsOrphanCleanupWhenTheLibraryIsDeleted(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	libraryPath := testgen.TempLibraryDir(t)
	keptDir := testgen.CreateSubDir(t, libraryPath, "[Author] Kept")
	testgen.GenerateEPUB(t, keptDir, "book.epub", testgen.EPUBOptions{Title: "Kept", Authors: []string{"Author"}})
	goneDir := testgen.CreateSubDir(t, libraryPath, "[Author] Gone")
	testgen.GenerateEPUB(t, goneDir, "book.epub", testgen.EPUBOptions{Title: "Gone", Authors: []string{"Author"}})
	require.NoError(t, os.WriteFile(filepath.Join(goneDir, "notes.txt"), []byte("notes"), 0o644))
	library := &models.Library{
		Name:                  "Library",
		CoverAspectRatio:      "book",
		OrganizeFileStructure: true,
		LibraryPaths:          []*models.LibraryPath{{Filepath: libraryPath}},
	}
	require.NoError(t, tc.libraryService.CreateLibrary(tc.ctx, library))
	first := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, DataParsed: &models.JobScanData{}}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, first))
	require.NoError(t, tc.runScanJob(first))

	// The Gone book's main file and supplement disappear, leaving its
	// directory holding only what Shisho wrote there.
	var gonePaths []string
	for _, f := range tc.listFiles() {
		if strings.Contains(f.Filepath, "Gone") {
			gonePaths = append(gonePaths, f.Filepath)
		}
	}
	require.Len(t, gonePaths, 2)
	bookDir := filepath.Dir(gonePaths[0])
	for _, p := range gonePaths {
		require.NoError(t, os.Remove(p))
	}
	left, err := os.ReadDir(bookDir)
	require.NoError(t, err)
	require.NotEmpty(t, left)

	// Orphan cleanup stats the missing supplement first.
	var once sync.Once
	tc.worker.statFile = func(name string) (fs.FileInfo, error) {
		once.Do(func() {
			require.NoError(t, tc.libraryService.DeleteLibrary(tc.ctx, library.ID))
			tc.worker.StopLibraryJobs(library.ID)
		})
		return os.Stat(name)
	}
	job := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, DataParsed: &models.JobScanData{}}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, job))
	require.NoError(t, tc.runScanJob(job))

	after, err := os.ReadDir(bookDir)
	require.NoError(t, err)
	assert.Len(t, after, len(left))
	assert.Empty(t, tc.problemLogs(job.ID))
}

// A shutdown isn't a library delete, so a file a scan was halfway through
// when the worker shut down is still warned about, as scanWarn does.
func TestProcessScanJob_WarnsAboutAFileStoppedByShutdown(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	tc.createLibraryWithBooks("Library", 1)
	ctx, shutdown := context.WithCancel(tc.ctx)
	defer shutdown()
	tc.worker.beforeScanFile = func(string) { shutdown() }

	job := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, DataParsed: &models.JobScanData{}}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, job))
	jobLog := tc.jobLogService.NewJobLogger(tc.ctx, job.ID, logger.FromContext(tc.ctx))
	require.ErrorIs(t, tc.worker.ProcessScanJob(ctx, job, jobLog), context.Canceled)

	assert.Contains(t, strings.Join(tc.problemLogs(job.ID), "\n"), "failed to scan file")
}

// A file hash generation was halfway through when the worker shut down is
// still warned about, as it is for a scan.
func TestProcessHashGenerationJob_WarnsAboutAFileStoppedByShutdown(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	libraryID, _ := tc.createLibraryWithBooks("Library", 1)
	scan := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, DataParsed: &models.JobScanData{}, LibraryID: &libraryID}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, scan))
	require.NoError(t, tc.runScanJob(scan))

	ctx, shutdown := context.WithCancel(tc.ctx)
	defer shutdown()
	tc.worker.beforeHashFile = func(int) { shutdown() }
	job := &models.Job{
		Type:       models.JobTypeHashGeneration,
		Status:     models.JobStatusInProgress,
		LibraryID:  &libraryID,
		DataParsed: &models.JobHashGenerationData{LibraryID: libraryID},
	}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, job))
	jobLog := tc.jobLogService.NewJobLogger(tc.ctx, job.ID, logger.FromContext(tc.ctx))
	require.ErrorIs(t, tc.worker.ProcessHashGenerationJob(ctx, job, jobLog), context.Canceled)

	assert.Contains(t, strings.Join(tc.problemLogs(job.ID), "\n"), "hash generation failed for file")
}
