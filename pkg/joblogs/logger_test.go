package joblogs

import (
	"context"
	"testing"

	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/jobs"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// logAtEveryLevel writes one line per level through JobLogger.Log and
// returns the lines the job's log kept, by level.
func logAtEveryLevel(t *testing.T) map[string]*models.JobLog {
	t.Helper()
	db := testdb.New(t)
	ctx := context.Background()
	job := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, DataParsed: &models.JobScanData{}}
	require.NoError(t, jobs.NewService(db).CreateJob(ctx, job))

	svc := NewService(db)
	jobLog := svc.NewJobLogger(ctx, job.ID, logger.New())
	for _, level := range []string{models.LogLevelDebug, models.LogLevelInfo, models.LogLevelWarn, models.LogLevelError} {
		jobLog.Log(level, level+" line", logger.Data{"plugin": "example", "path": "/books/a.epub"})
	}

	logs, err := svc.ListJobLogs(ctx, ListJobLogsOptions{JobID: job.ID})
	require.NoError(t, err)
	byLevel := map[string]*models.JobLog{}
	for _, l := range logs {
		byLevel[l.Level] = l
	}
	return byLevel
}

// Not parallel: LOG_LEVEL is process-wide.
func TestJobLoggerLog_KeepsLevelAndPlugin(t *testing.T) {
	t.Setenv("LOG_LEVEL", "info")
	byLevel := logAtEveryLevel(t)

	for _, level := range []string{models.LogLevelInfo, models.LogLevelWarn, models.LogLevelError} {
		l := byLevel[level]
		require.NotNil(t, l, level)
		assert.Equal(t, level+" line", l.Message)
		require.NotNil(t, l.Plugin)
		assert.Equal(t, "example", *l.Plugin)
		require.NotNil(t, l.Data)
		assert.JSONEq(t, `{"path":"/books/a.epub"}`, *l.Data)
		assert.Nil(t, l.StackTrace, "a line passed on from elsewhere has no Go stack to show")
	}
	assert.Nil(t, byLevel[models.LogLevelDebug], "debug lines stay out of the job log unless the server logs debug")
}

// Not parallel: LOG_LEVEL is process-wide.
func TestJobLoggerLog_KeepsDebugWhenTheServerLogsDebug(t *testing.T) {
	t.Setenv("LOG_LEVEL", "debug")
	byLevel := logAtEveryLevel(t)

	require.NotNil(t, byLevel[models.LogLevelDebug])
	assert.Equal(t, "debug line", byLevel[models.LogLevelDebug].Message)
}

// Not parallel: LOG_LEVEL is process-wide.
func TestJobLoggerKeeps_MatchesWhatLogStores(t *testing.T) {
	for _, serverLevel := range []string{"info", "debug"} {
		t.Run(serverLevel, func(t *testing.T) {
			t.Setenv("LOG_LEVEL", serverLevel)
			stored := logAtEveryLevel(t)
			jobLog := NewService(testdb.New(t)).NewJobLogger(context.Background(), 1, logger.New())
			for _, level := range []string{models.LogLevelDebug, models.LogLevelInfo, models.LogLevelWarn, models.LogLevelError} {
				assert.Equal(t, stored[level] != nil, jobLog.Keeps(level), level)
			}
		})
	}
}
