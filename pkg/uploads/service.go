// Package uploads holds Uploads: files a user sends from the web app, which
// wait outside every Library while the user reviews the Books they'd make,
// and join a Library only when the user adds them (ADR 0040).
//
// Files travel over tus, behind Shisho's own routes and ownership checks,
// into upload_dir under ids Shisho gives them. Each is read when it has fully
// arrived, with the parsers a Scan uses, and ebooks and comics are grouped
// into proposed Books by title and author. Adding a Book places its files in
// a folder of its own in the Library and imports them through the Scan's own
// path with enrichers off, while the folder is kept from Scans and the folder
// monitor.
package uploads

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/config"
	"github.com/shishobooks/shisho/pkg/database"
	"github.com/shishobooks/shisho/pkg/events"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// IdleLimit is how long an Upload can go without a transfer or a change
// before it ends by itself.
const IdleLimit = 7 * 24 * time.Hour

// FreeSpaceReserve is the space a transfer or an added Book must leave free
// on its disk, so an upload can't fill the disk the database is on.
const FreeSpaceReserve int64 = 1 << 30

// Errors the handlers tell apart.
var (
	ErrNoUpload        = errors.New("the user has no open upload")
	ErrUploadOpen      = errors.New("the user has an upload open")
	ErrStale           = errors.New("the upload changed since the page loaded")
	ErrBookNotFound    = errors.New("no such book in the upload")
	ErrFileNotFound    = errors.New("no such file in the upload")
	ErrNotInReview     = errors.New("the book isn't in the review")
	ErrNothingReady    = errors.New("no book is ready to add")
	ErrAdding          = errors.New("books are being added")
	ErrPending         = errors.New("books are still in the review")
	ErrDestination     = errors.New("the destination isn't one of the library's paths")
	ErrNoLibraryAccess = errors.New("the user can't access the library")
	ErrNotEnoughSpace  = errors.New("not enough free space")
	ErrNoneUploadable  = errors.New("none of the files can be uploaded")
	ErrTransferDone    = errors.New("the file isn't waiting to arrive")
	ErrNotRemoved      = errors.New("the file isn't out of the upload")
)

// DisabledError is uploading turned off, with why.
type DisabledError struct{ Reason string }

func (e *DisabledError) Error() string { return e.Reason }

// Importer is what an Upload needs of the worker, which reads files as a
// Scan does and imports them through the Scan's own path.
type Importer interface {
	// ParseUpload reads a held file's metadata, with the title a Book of it
	// would get, from name when the metadata has none. A DRM-protected file
	// returns mediafile.ErrDRMProtected, and any other error means Shisho
	// can't read it.
	ParseUpload(ctx context.Context, path, name, fileType string) (*mediafile.ParsedMetadata, error)
	// UploadFileTypeSupported reports whether Shisho can open a file of
	// fileType as a Book's file.
	UploadFileTypeSupported(fileType string) bool
	// ImportUpload imports a file placed in a Library, without enrichers.
	ImportUpload(ctx context.Context, libraryID int, path string) (fileID, bookID int, err error)
	// OrganizeUploadedBook finishes a Book once its files are imported,
	// organizing it when organize is set.
	OrganizeUploadedBook(ctx context.Context, bookID int, organize bool) error
	// RemoveUploadedFile moves an imported file to heldPath and removes
	// its File, as when its Book can't be finished.
	RemoveUploadedFile(ctx context.Context, fileID int, heldPath string) error
	// ClaimUploadFolder keeps Scans and the monitor out of dir until
	// release is called.
	ClaimUploadFolder(dir string) (release func())
}

// Service runs Uploads. One is shared by the routes and the worker, since
// it holds the transfers and the Books being added.
type Service struct {
	db       *bun.DB
	cfg      *config.Config
	broker   *events.Broker
	importer Importer

	// now and freeSpace are replaced by tests.
	now       func() time.Time
	freeSpace func(path string) (int64, error)

	transfers     *transfers
	transfersOnce sync.Once
	transfersErr  error

	recoverOnce sync.Once

	locksMu sync.Mutex
	locks   map[int]*sync.Mutex
	// admitting is held while a transfer's space is checked and reserved.
	admitting sync.Mutex
	// adding holds the Uploads whose Books are being added.
	adding sync.Map

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	// checking limits how many arrived files are read at once.
	checking chan struct{}

	// beforeImport, when set, is called before each file of a Book is
	// imported. Tests set it to act partway through adding.
	beforeImport func(path string)
}

// NewService builds the Upload service. importer is the worker.
func NewService(db *bun.DB, cfg *config.Config, broker *events.Broker, importer Importer) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		db:        db,
		cfg:       cfg,
		broker:    broker,
		importer:  importer,
		now:       time.Now,
		freeSpace: freeSpace,
		locks:     map[int]*sync.Mutex{},
		ctx:       logger.New().WithContext(ctx),
		cancel:    cancel,
		checking:  make(chan struct{}, 2),
	}
}

// Close stops the Service's background work and waits for it. A Book that
// was being added is returned to the review on the next start.
func (s *Service) Close() {
	s.cancel()
	s.wg.Wait()
}

// Wait waits for the background work started so far, for tests.
func (s *Service) Wait() {
	s.wg.Wait()
}

// dir is where files are held.
func (s *Service) dir() string {
	return s.cfg.UploadDirectory()
}

// heldPath is where an Upload's file is held while the Upload is open.
func (s *Service) heldPath(f *models.UploadFile) string {
	return filepath.Join(s.dir(), f.StorageID)
}

// lock serializes the changes to one Upload.
func (s *Service) lock(uploadID int) func() {
	s.locksMu.Lock()
	mu, ok := s.locks[uploadID]
	if !ok {
		mu = &sync.Mutex{}
		s.locks[uploadID] = mu
	}
	s.locksMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

// background runs fn after the request that started it, until Close.
func (s *Service) background(fn func(ctx context.Context)) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		if s.ctx.Err() != nil {
			return
		}
		fn(s.ctx)
	}()
}

// publish tells the Upload's user it changed.
func (s *Service) publish(upload *models.Upload) {
	if s.broker == nil || upload == nil {
		return
	}
	s.broker.Publish(events.NewUploadChangedEvent(upload.ID, upload.UserID))
}

// openUpload is the user's open Upload, or ErrNoUpload.
func (s *Service) openUpload(ctx context.Context, db bun.IDB, userID int) (*models.Upload, error) {
	upload := &models.Upload{}
	err := db.NewSelect().Model(upload).
		Where("u.user_id = ?", userID).
		Where("u.status = ?", models.UploadStatusOpen).
		Scan(ctx)
	if isNoRows(err) {
		return nil, ErrNoUpload
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return upload, nil
}

func (s *Service) uploadBooks(ctx context.Context, db bun.IDB, uploadID int) ([]*models.UploadBook, error) {
	var books []*models.UploadBook
	err := db.NewSelect().Model(&books).Where("ub.upload_id = ?", uploadID).Order("ub.id").Scan(ctx)
	return books, errors.WithStack(err)
}

func (s *Service) uploadFiles(ctx context.Context, db bun.IDB, uploadID int) ([]*models.UploadFile, error) {
	var files []*models.UploadFile
	err := db.NewSelect().Model(&files).Where("uf.upload_id = ?", uploadID).Order("uf.position").Scan(ctx)
	return files, errors.WithStack(err)
}

// Current is the user's open Upload, or ErrNoUpload.
func (s *Service) Current(ctx context.Context, user *models.User) (UploadResponse, error) {
	s.ensureRecovered(ctx)
	upload, err := s.openUpload(ctx, s.db, user.ID)
	if err != nil {
		return UploadResponse{}, err
	}
	return s.buildUploadResponse(ctx, upload)
}

// buildUploadResponse is an Upload with its Books and files, and how much
// of each file still arriving is held.
func (s *Service) buildUploadResponse(ctx context.Context, upload *models.Upload) (UploadResponse, error) {
	books, err := s.uploadBooks(ctx, s.db, upload.ID)
	if err != nil {
		return UploadResponse{}, err
	}
	files, err := s.uploadFiles(ctx, s.db, upload.ID)
	if err != nil {
		return UploadResponse{}, err
	}
	resp := UploadResponse{Upload: *upload, Books: books, Files: make([]UploadFileResponse, 0, len(files))}
	if resp.Books == nil {
		resp.Books = []*models.UploadBook{}
	}
	for _, f := range files {
		item := UploadFileResponse{UploadFile: *f}
		if f.Status == models.UploadFileStatusWaiting {
			received, started, err := s.received(f)
			if err != nil {
				return UploadResponse{}, err
			}
			if started {
				item.ReceivedBytes = &received
			}
		}
		resp.Files = append(resp.Files, item)
	}
	return resp, nil
}

// received is how much of a file still arriving is held, and whether its
// transfer has started.
func (s *Service) received(f *models.UploadFile) (int64, bool, error) {
	info, err := os.Stat(s.heldPath(f))
	if os.IsNotExist(err) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, errors.WithStack(err)
	}
	return info.Size(), true, nil
}

// removeHeld deletes the files Shisho holds for f: its bytes and the
// transfer's record. Nothing else in upload_dir is ever deleted.
func (s *Service) removeHeld(f *models.UploadFile) {
	for _, path := range []string{s.heldPath(f), s.heldPath(f) + ".info"} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			logger.New().Warn("failed to delete an uploaded file", logger.Data{"path": path, "error": err.Error()})
		}
	}
}

// touch records activity on an Upload and counts a change by the user.
func (s *Service) touch(ctx context.Context, db bun.IDB, upload *models.Upload, userChange bool) error {
	now := s.now()
	upload.ActiveAt = now
	upload.UpdatedAt = now
	columns := []string{"active_at", "updated_at"}
	if userChange {
		upload.Revision++
		columns = append(columns, "revision")
	}
	_, err := db.NewUpdate().Model(upload).Column(columns...).WherePK().Exec(ctx)
	return errors.WithStack(err)
}

func isUniqueViolation(err error) bool { return database.IsUniqueViolation(err) }

func isNoRows(err error) bool {
	return err != nil && errors.Is(err, sql.ErrNoRows)
}
