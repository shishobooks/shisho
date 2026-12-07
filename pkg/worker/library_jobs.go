package worker

import (
	"context"
	"sync"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/joblogs"
	"github.com/shishobooks/shisho/pkg/models"
)

// errLibraryDeleted is the cause StopLibraryJobs cancels a job's context
// for a library with.
var errLibraryDeleted = errors.New("library deleted")

// libraryJobs tracks the jobs working through each library: scans and hash
// generation. Its zero value is ready to use.
type libraryJobs struct {
	mu      sync.Mutex
	cancels map[int]map[*context.CancelCauseFunc]struct{}
}

func (s *libraryJobs) add(libraryID int, cancel *context.CancelCauseFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancels == nil {
		s.cancels = make(map[int]map[*context.CancelCauseFunc]struct{})
	}
	if s.cancels[libraryID] == nil {
		s.cancels[libraryID] = make(map[*context.CancelCauseFunc]struct{})
	}
	s.cancels[libraryID][cancel] = struct{}{}
}

func (s *libraryJobs) remove(libraryID int, cancel *context.CancelCauseFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.cancels[libraryID], cancel)
	if len(s.cancels[libraryID]) == 0 {
		delete(s.cancels, libraryID)
	}
}

func (s *libraryJobs) stop(libraryID int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for cancel := range s.cancels[libraryID] {
		(*cancel)(errLibraryDeleted)
	}
}

// StopLibraryJobs stops the jobs working through libraryID, which the
// caller has just deleted. Deleting the library fails its jobs, so the worker
// leaves them failed, but a scan or hash generation would otherwise go on
// through every file it had found. A scan of every library goes on to the
// next one.
//
// The caller stops the jobs after the delete commits, so a worker can still
// warn once about a file whose rows vanished in between. Stopping them
// before the commit would leave a stopped scan marked completed if the
// delete then rolled back.
func (w *Worker) StopLibraryJobs(libraryID int) {
	w.libraryJobs.stop(libraryID)
}

// startLibraryJob returns the context a job works through libraryID under,
// which StopLibraryJobs cancels with errLibraryDeleted, and a func that
// releases it once the job is done with the library. It reports false, with
// nothing to release, when the library was deleted after the job was queued
// or a scan listed it.
func (w *Worker) startLibraryJob(ctx context.Context, libraryID int) (context.Context, func(), bool, error) {
	libraryCtx, cancel := context.WithCancelCause(ctx)
	w.libraryJobs.add(libraryID, &cancel)
	release := func() {
		w.libraryJobs.remove(libraryID, &cancel)
		cancel(nil)
	}

	// The delete commits before StopLibraryJobs runs, so a delete this
	// check misses stops the job through the context registered above.
	exists, err := w.db.NewSelect().Model((*models.Library)(nil)).Where("id = ?", libraryID).Exists(ctx)
	if err != nil || !exists {
		release()
		return nil, nil, false, errors.WithStack(err)
	}
	return libraryCtx, release, true, nil
}

// libraryDeleted reports whether ctx, from startLibraryJob, was canceled
// because its library was deleted.
func libraryDeleted(ctx context.Context) bool {
	return errors.Is(context.Cause(ctx), errLibraryDeleted)
}

// scanWarn returns how a scan step logs a warning: once to the server through
// log, which carries the step's fields, and, when jobLog is set, once to the
// job log. It logs nothing once ctx was canceled because its library was
// deleted: a file the scan was halfway through then fails, and that isn't a
// problem with the file.
func scanWarn(ctx context.Context, log logger.Logger, jobLog *joblogs.JobLogger) func(msg string, data logger.Data) {
	return func(msg string, data logger.Data) {
		if libraryDeleted(ctx) {
			return
		}
		log.Warn(msg, data)
		if jobLog != nil {
			jobLog.Store(models.LogLevelWarn, msg, data)
		}
	}
}

// scanInfo returns how a scan step logs an info line: once to the server
// through log, which carries the step's fields, and, when jobLog is set,
// once to the job log.
func scanInfo(log logger.Logger, jobLog *joblogs.JobLogger) func(msg string, data logger.Data) {
	return func(msg string, data logger.Data) {
		log.Info(msg, data)
		if jobLog != nil {
			jobLog.Store(models.LogLevelInfo, msg, data)
		}
	}
}

// jobWarn returns jobLog.Warn for a step of a library job, quiet once ctx was
// canceled because its library was deleted, as scanWarn is.
func jobWarn(ctx context.Context, jobLog *joblogs.JobLogger) func(msg string, data logger.Data) {
	return func(msg string, data logger.Data) {
		if libraryDeleted(ctx) {
			return
		}
		jobLog.Warn(msg, data)
	}
}
