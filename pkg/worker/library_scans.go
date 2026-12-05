package worker

import (
	"context"
	"sync"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
)

// errLibraryDeleted is the cause StopLibraryScans cancels a scan's context
// for a library with.
var errLibraryDeleted = errors.New("library deleted")

// libraryScans tracks the scans working through each library. Its zero value
// is ready to use.
type libraryScans struct {
	mu      sync.Mutex
	cancels map[int]map[*context.CancelCauseFunc]struct{}
}

func (s *libraryScans) add(libraryID int, cancel *context.CancelCauseFunc) {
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

func (s *libraryScans) remove(libraryID int, cancel *context.CancelCauseFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.cancels[libraryID], cancel)
	if len(s.cancels[libraryID]) == 0 {
		delete(s.cancels, libraryID)
	}
}

func (s *libraryScans) stop(libraryID int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for cancel := range s.cancels[libraryID] {
		(*cancel)(errLibraryDeleted)
	}
}

// StopLibraryScans stops the scans working through libraryID, which the
// caller has just deleted. Deleting the library fails a scan job for it, so
// the worker leaves that job failed, but the scan would otherwise go on
// through every file it had found. A scan of every library goes on to the
// next one.
func (w *Worker) StopLibraryScans(libraryID int) {
	w.libraryScans.stop(libraryID)
}

// startLibraryScan returns the context a scan works through libraryID under,
// which StopLibraryScans cancels with errLibraryDeleted, and a func that
// releases it once the scan is done with the library. It reports false, with
// nothing to release, when the library was deleted after the scan listed it.
func (w *Worker) startLibraryScan(ctx context.Context, libraryID int) (context.Context, func(), bool, error) {
	libraryCtx, cancel := context.WithCancelCause(ctx)
	w.libraryScans.add(libraryID, &cancel)
	release := func() {
		w.libraryScans.remove(libraryID, &cancel)
		cancel(nil)
	}

	// The delete commits before StopLibraryScans runs, so a delete this
	// check misses stops the scan through the context registered above.
	exists, err := w.db.NewSelect().Model((*models.Library)(nil)).Where("id = ?", libraryID).Exists(ctx)
	if err != nil || !exists {
		release()
		return nil, nil, false, errors.WithStack(err)
	}
	return libraryCtx, release, true, nil
}

// libraryDeleted reports whether ctx, from startLibraryScan, was canceled
// because its library was deleted.
func libraryDeleted(ctx context.Context) bool {
	return errors.Is(context.Cause(ctx), errLibraryDeleted)
}
