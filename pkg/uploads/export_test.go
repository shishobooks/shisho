package uploads

import (
	"context"
	"time"

	"github.com/shishobooks/shisho/pkg/models"
)

// SetBeforeImport sets the hook called before each file of a Book is
// imported, for tests that act partway through adding.
func (s *Service) SetBeforeImport(fn func(path string)) { s.beforeImport = fn }

// SetAfterSearch sets the hook called once a match's search is done and
// before what it found is kept, for tests that act meanwhile.
func (s *Service) SetAfterSearch(fn func()) { s.afterSearch = fn }

// SetNow replaces the clock.
func (s *Service) SetNow(now func() time.Time) { s.now = now }

// SetFreeSpace replaces how free space is measured.
func (s *Service) SetFreeSpace(fn func(path string) (int64, error)) { s.freeSpace = fn }

// Stop cancels the Service's background work without waiting for it, as
// Shisho stopping partway through does.
func (s *Service) Stop() { s.cancel() }

// Ctx is the Service's background context.
func (s *Service) Ctx() context.Context { return s.ctx }

// HoldChecks keeps arrived files from being checked until release is
// called.
func (s *Service) HoldChecks() (release func()) {
	for range cap(s.checking) {
		s.checking <- struct{}{}
	}
	return func() {
		for range cap(s.checking) {
			<-s.checking
		}
	}
}

// HeldPath is where f is kept while the Upload is open.
func (s *Service) HeldPath(f *models.UploadFile) string { return s.heldPath(f) }
