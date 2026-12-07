package joblogs

import (
	"context"
	"os"
	"runtime/debug"

	"github.com/robinjoseph08/golib/logger"
	"github.com/segmentio/encoding/json"
	"github.com/shishobooks/shisho/pkg/models"
)

const maxDataValueLen = 1024

// JobLogger wraps logging to both stdout and database.
type JobLogger struct {
	jobID   int
	service *Service
	log     logger.Logger
	ctx     context.Context
	// keepDebug is whether debug lines are stored, which they are only when
	// the server logs debug lines too.
	keepDebug bool
}

// NewJobLogger creates a new JobLogger for a specific job.
func (svc *Service) NewJobLogger(ctx context.Context, jobID int, log logger.Logger) *JobLogger {
	return &JobLogger{
		jobID:   jobID,
		service: svc,
		log:     log.Data(logger.Data{"job_id": jobID}),
		ctx:     ctx,
		// logger.New reads the same variable to pick the server's level.
		keepDebug: os.Getenv("LOG_LEVEL") == models.LogLevelDebug,
	}
}

// Info logs an info-level message.
func (l *JobLogger) Info(msg string, data logger.Data) {
	l.log.Info(msg, data)
	l.persist(models.LogLevelInfo, msg, data, nil)
}

// Warn logs a warning-level message.
func (l *JobLogger) Warn(msg string, data logger.Data) {
	l.log.Warn(msg, data)
	l.persist(models.LogLevelWarn, msg, data, nil)
}

// Error logs an error-level message with automatic stack trace.
func (l *JobLogger) Error(msg string, err error, data logger.Data) {
	l.log.Err(err).Error(msg, data)
	stack := string(debug.Stack())
	l.persist(models.LogLevelError, msg, data, &stack)
}

// Fatal logs a fatal-level message with automatic stack trace (for panics).
func (l *JobLogger) Fatal(msg string, err error, data logger.Data) {
	if data == nil {
		data = logger.Data{}
	}
	if err != nil {
		data["error"] = err.Error()
	}
	l.log.Error(msg, data)
	stack := string(debug.Stack())
	l.persist(models.LogLevelFatal, msg, data, &stack)
}

// Keeps reports whether Log does anything with a line at level: every
// level but debug, which it keeps only when the server logs debug lines.
func (l *JobLogger) Keeps(level string) bool {
	return level != models.LogLevelDebug || l.keepDebug
}

// Log logs msg at level, one of the models.LogLevel values below fatal,
// without a stack trace: it is for lines that come from elsewhere, such as
// a plugin's shisho.log calls, where a Go stack says nothing. A debug line
// is stored only when the server logs debug lines.
func (l *JobLogger) Log(level, msg string, data logger.Data) {
	switch level {
	case models.LogLevelDebug:
		l.log.Debug(msg, data)
		if !l.keepDebug {
			return
		}
	case models.LogLevelWarn:
		l.log.Warn(msg, data)
	case models.LogLevelError:
		l.log.Error(msg, data)
	default:
		level = models.LogLevelInfo
		l.log.Info(msg, data)
	}
	l.persist(level, msg, data, nil)
}

// Store keeps msg in the job's log at level, one of the models.LogLevel
// values below error, without a stack trace and without writing it to the
// server log: it is for a caller that already logged the line to the server
// with fields of its own, such as the file it was working on.
func (l *JobLogger) Store(level, msg string, data logger.Data) {
	if !l.Keeps(level) {
		return
	}
	l.persist(level, msg, data, nil)
}

func (l *JobLogger) persist(level, msg string, data logger.Data, stackTrace *string) {
	// Extract "plugin" from data into dedicated column
	var plugin *string
	if len(data) > 0 {
		if p, ok := data["plugin"]; ok {
			if ps, ok := p.(string); ok && ps != "" {
				plugin = &ps
			}
		}
	}

	var dataStr *string
	if len(data) > 0 {
		truncatedData := make(logger.Data)
		for k, v := range data {
			if k == "plugin" {
				continue // stored in dedicated column
			}
			s, ok := v.(string)
			if ok && len(s) > maxDataValueLen {
				truncatedData[k] = truncateMiddle(s, maxDataValueLen)
			} else {
				truncatedData[k] = v
			}
		}
		if len(truncatedData) > 0 {
			jsonBytes, err := json.Marshal(truncatedData)
			if err == nil {
				s := string(jsonBytes)
				dataStr = &s
			}
		}
	}

	jobLog := &models.JobLog{
		JobID:      l.jobID,
		Level:      level,
		Message:    msg,
		Plugin:     plugin,
		Data:       dataStr,
		StackTrace: stackTrace,
	}

	_ = l.service.CreateJobLog(l.ctx, jobLog)
}

func truncateMiddle(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	half := (maxLen - 5) / 2
	return s[:half] + " ... " + s[len(s)-half:]
}
