package worker

import (
	"bytes"
	"strings"
	"testing"

	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/joblogs"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The tests in this file swap the global logger output to count server log
// lines, so none of them may run in parallel.

func captureServerLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	t.Setenv("LOG_LEVEL", "")
	original := logger.Output()
	buf := &bytes.Buffer{}
	logger.SetOutput(buf)
	t.Cleanup(func() { logger.SetOutput(original) })
	return buf
}

// newScanJobLog returns a job log for a new scan job. The logger reads the
// output when it is made, so call it after captureServerLog.
func newScanJobLog(t *testing.T, tc *testContext) (*models.Job, *joblogs.JobLogger) {
	t.Helper()
	job := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, DataParsed: &models.JobScanData{}}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, job))
	return job, tc.jobLogService.NewJobLogger(tc.ctx, job.ID, logger.New())
}

// A scan warning goes to the server log once, with the caller's fields, and
// to the job log once.
func TestScanWarn_LogsOnceToEach(t *testing.T) {
	tc := newTestContext(t)
	buf := captureServerLog(t)
	job, jobLog := newScanJobLog(t, tc)

	log := logger.New().Data(logger.Data{"file_id": 42})
	scanWarn(tc.ctx, log, jobLog)("could not read the cover", nil)

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	require.Len(t, lines, 1, buf.String())
	assert.Contains(t, lines[0], "could not read the cover")
	assert.Contains(t, lines[0], `"file_id":42`)
	assert.Len(t, tc.problemLogs(job.ID), 1)
}

// A scan step's info line goes to the server log once, with the caller's
// fields, and to the job log once.
func TestScanInfo_LogsOnceToEach(t *testing.T) {
	tc := newTestContext(t)
	buf := captureServerLog(t)
	job, jobLog := newScanJobLog(t, tc)

	log := logger.New().Data(logger.Data{"file_id": 42})
	scanInfo(log, jobLog)("saved the cover", nil)

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	require.Len(t, lines, 1, buf.String())
	assert.Contains(t, lines[0], "saved the cover")
	assert.Contains(t, lines[0], `"file_id":42`)
	logs, err := tc.jobLogService.ListJobLogs(tc.ctx, joblogs.ListJobLogsOptions{JobID: job.ID})
	require.NoError(t, err)
	require.Len(t, logs, 1)
	assert.Equal(t, models.LogLevelInfo, logs[0].Level)
}
