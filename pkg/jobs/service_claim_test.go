package jobs

import (
	"context"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// copyOf returns the job as a separate read of its row would.
func copyOf(job *models.Job) *models.Job {
	c := *job
	return &c
}

// Two reads of one pending row can both reach a worker; only the first
// claim wins.
func TestClaimJob_OnlyOneClaimOfARowWins(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	job := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusPending, DataParsed: &models.JobScanData{}}
	require.NoError(t, svc.CreateJob(ctx, job))
	first, second := copyOf(job), copyOf(job)

	claimed, err := svc.ClaimJob(ctx, first, "process-a")
	require.NoError(t, err)
	assert.True(t, claimed)

	claimed, err = svc.ClaimJob(ctx, second, "process-a")
	require.NoError(t, err)
	assert.False(t, claimed, "the second copy loses the claim")
	assert.Equal(t, models.JobStatusPending, second.Status)
}

// A job another process left in progress, as before a restart, can be
// claimed once.
func TestClaimJob_ClaimsAJobAnotherProcessLeftInProgress(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	earlier := "earlier-process"
	job := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, ProcessID: &earlier, DataParsed: &models.JobScanData{}}
	require.NoError(t, svc.CreateJob(ctx, job))
	first, second := copyOf(job), copyOf(job)

	claimed, err := svc.ClaimJob(ctx, first, "process-b")
	require.NoError(t, err)
	assert.True(t, claimed)
	require.NotNil(t, first.ProcessID)
	assert.Equal(t, "process-b", *first.ProcessID)

	claimed, err = svc.ClaimJob(ctx, second, "process-b")
	require.NoError(t, err)
	assert.False(t, claimed)
}

func TestFinishJob_WritesTheStatusOfAJobStillClaimed(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	job := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusPending, DataParsed: &models.JobScanData{}}
	require.NoError(t, svc.CreateJob(ctx, job))
	claimed, err := svc.ClaimJob(ctx, job, "process-a")
	require.NoError(t, err)
	require.True(t, claimed)

	finished, err := svc.FinishJob(ctx, job, "process-a", models.JobStatusCompleted)
	require.NoError(t, err)
	assert.True(t, finished)
	assert.Equal(t, models.JobStatusCompleted, job.Status)

	stored, err := svc.RetrieveJob(ctx, RetrieveJobOptions{ID: &job.ID})
	require.NoError(t, err)
	assert.Equal(t, models.JobStatusCompleted, stored.Status)
}

// A job failed after it was claimed, as deleting its library does, keeps
// that status when its run finishes.
func TestFinishJob_LeavesAJobFailedSinceItWasClaimed(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	job := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusPending, DataParsed: &models.JobScanData{}}
	require.NoError(t, svc.CreateJob(ctx, job))
	claimed, err := svc.ClaimJob(ctx, job, "process-a")
	require.NoError(t, err)
	require.True(t, claimed)
	_, err = db.NewUpdate().Model((*models.Job)(nil)).Set("status = ?", models.JobStatusFailed).Where("id = ?", job.ID).Exec(ctx)
	require.NoError(t, err)

	finished, err := svc.FinishJob(ctx, job, "process-a", models.JobStatusCompleted)
	require.NoError(t, err)
	assert.False(t, finished)
	assert.Equal(t, models.JobStatusInProgress, job.Status, "job is left as it was")

	stored, err := svc.RetrieveJob(ctx, RetrieveJobOptions{ID: &job.ID})
	require.NoError(t, err)
	assert.Equal(t, models.JobStatusFailed, stored.Status)
}

// A job another process has claimed since is that process's to finish.
func TestFinishJob_LeavesAJobAnotherProcessClaimed(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	job := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusPending, DataParsed: &models.JobScanData{}}
	require.NoError(t, svc.CreateJob(ctx, job))
	claimed, err := svc.ClaimJob(ctx, job, "process-a")
	require.NoError(t, err)
	require.True(t, claimed)
	_, err = db.NewUpdate().Model((*models.Job)(nil)).Set("process_id = ?", "process-b").Where("id = ?", job.ID).Exec(ctx)
	require.NoError(t, err)

	finished, err := svc.FinishJob(ctx, job, "process-a", models.JobStatusCompleted)
	require.NoError(t, err)
	assert.False(t, finished)

	stored, err := svc.RetrieveJob(ctx, RetrieveJobOptions{ID: &job.ID})
	require.NoError(t, err)
	assert.Equal(t, models.JobStatusInProgress, stored.Status)
}
