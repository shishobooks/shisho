package worker

import (
	"context"
	"testing"

	"github.com/shishobooks/shisho/pkg/joblogs"
	"github.com/shishobooks/shisho/pkg/jobs"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordRun returns a process function that only notes that it ran.
func recordRun(ran *bool) func(context.Context, *models.Job, *joblogs.JobLogger) error {
	return func(ctx context.Context, _ *models.Job, _ *joblogs.JobLogger) error {
		*ran = true
		return ctx.Err()
	}
}

// A job the worker read before its library was deleted is not run once the
// delete has failed it. Claiming it anyway would put it back in progress
// with its library_id nulled by the delete, which a restarted worker would
// resume as a scan of every library.
func TestRunJob_SkipsAJobFailedSinceItWasListed(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	tc.initWorkerRuntime()
	tc.createLibrary([]string{t.TempDir()})
	libraryID := tc.listLibraryIDs()[0]

	ran := false
	tc.worker.processFuncs = map[string]func(context.Context, *models.Job, *joblogs.JobLogger) error{
		models.JobTypeScan: recordRun(&ran),
	}

	created := &models.Job{
		Type:       models.JobTypeScan,
		Status:     models.JobStatusPending,
		DataParsed: &models.JobScanData{},
		LibraryID:  &libraryID,
	}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, created))

	// The worker lists the job, then the library is deleted before it runs.
	scan := models.JobTypeScan
	listed, err := tc.jobService.ListJobs(tc.ctx, jobs.ListJobsOptions{
		Statuses: []string{models.JobStatusPending, models.JobStatusInProgress},
		Type:     &scan,
	})
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.NoError(t, tc.libraryService.DeleteLibrary(tc.ctx, libraryID))

	tc.worker.runJob(listed[0])

	assert.False(t, ran, "the job does not run")
	job, err := tc.jobService.RetrieveJob(tc.ctx, jobs.RetrieveJobOptions{ID: &created.ID})
	require.NoError(t, err)
	assert.Equal(t, models.JobStatusFailed, job.Status)
	assert.Nil(t, job.ProcessID)
}

func TestRunJob_RunsAPendingJob(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	tc.initWorkerRuntime()

	ran := false
	tc.worker.processFuncs = map[string]func(context.Context, *models.Job, *joblogs.JobLogger) error{
		models.JobTypeScan: recordRun(&ran),
	}
	created := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusPending, DataParsed: &models.JobScanData{}}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, created))
	scan := models.JobTypeScan
	listed, err := tc.jobService.ListJobs(tc.ctx, jobs.ListJobsOptions{Statuses: []string{models.JobStatusPending}, Type: &scan})
	require.NoError(t, err)
	require.Len(t, listed, 1)

	tc.worker.runJob(listed[0])

	assert.True(t, ran)
	job, err := tc.jobService.RetrieveJob(tc.ctx, jobs.RetrieveJobOptions{ID: &created.ID})
	require.NoError(t, err)
	assert.Equal(t, models.JobStatusCompleted, job.Status)
	require.NotNil(t, job.ProcessID)
	assert.Equal(t, processID, *job.ProcessID)
}
