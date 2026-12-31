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
	"maps"
	"os"
	"path/filepath"
	"slices"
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

	ErrQuestionsOpen       = errors.New("questions are still unanswered")
	ErrNoQuestion          = errors.New("nothing is asked about this")
	ErrLibraryBookNotFound = errors.New("no such book in the user's libraries")
	ErrCantBeMain          = errors.New("the file can only be a supplement")
	ErrCantMove            = errors.New("the file can't be moved there")
	ErrCantMoveBook        = errors.New("the book's files can't be moved there")
	ErrAudiobookNotFound   = errors.New("no such audiobook in the upload")
	ErrCantCombine         = errors.New("the audiobooks can't be combined")
	ErrTracksTaken         = errors.New("another audiobook is already being added to the file")
	ErrStillArriving       = errors.New("files that could join the audiobook are still arriving")
	ErrFilesPending        = errors.New("some of the book's files are still arriving, being checked, or converting")
	ErrNoPages             = errors.New("only CBZ and PDF files have pages")
	// ErrMislabeled is a file whose contents aren't the type its name
	// says, such as a .cbz that is really a RAR, which only an input
	// converter makes a Book's file of.
	ErrMislabeled = errors.New("the file's contents aren't the type its name says")
)

// DisabledError is uploading turned off, with why.
type DisabledError struct{ Reason string }

func (e *DisabledError) Error() string { return e.Reason }

// Importer is what an Upload needs of the worker, which reads files as a
// Scan does and imports them through the Scan's own path.
type Importer interface {
	Converter
	AudioImporter
	MetadataImporter
	Reader
	// ImportUpload imports a file placed in a Library, without enrichers,
	// into the Book opts names or else the one a Scan would put it in. An
	// audio file joins a File of its folder as a Track, as a Scan groups
	// them, except the Files opts keeps.
	ImportUpload(ctx context.Context, libraryID int, path string, opts ImportOptions) (fileID, bookID int, err error)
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

// AudioImporter is what an Upload needs of the worker to add audiobooks:
// to group the Tracks of the Files it made, add Tracks to a File already
// in a library, and take them back.
type AudioImporter interface {
	// ArrangeUploadedAudio makes the audiobook Files of a Book hold the
	// Tracks in groups, by id, each group one File in the order given, and
	// pins each File a Scan would group or order otherwise.
	ArrangeUploadedAudio(ctx context.Context, bookID int, groups [][]int) error
	// JoinUploadedTracks adds the audio files placed at order's paths to an
	// audiobook File as Tracks, in order with its own, which listed names
	// as the user saw them. stored is given the new Tracks' ids in order as
	// soon as they're stored, before they're renamed on disk, so taking
	// them back can find them.
	JoinUploadedTracks(ctx context.Context, fileID int, listed []int, order []TrackSlot, stored func(trackIDs []int) error) ([]int, error)
	// RemoveUploadedTracks moves Tracks of a File, by id, to their held
	// paths and drops them from it, removing the File when none is left.
	// A File that keeps Tracks gets grouping, when it's set, in the same
	// change.
	RemoveUploadedTracks(ctx context.Context, fileID int, held map[int]string, grouping string) error
}

// Reader is what an Upload needs of the worker to read held files as a
// Scan reads files in a Library, without changing anything.
type Reader interface {
	// ParseUpload reads a held file's metadata, with the title a Book of it
	// would get, from name when the metadata has none, and an audio file's
	// narrators from name when its tags have none. A DRM-protected file
	// returns mediafile.ErrDRMProtected, a mislabeled one ErrMislabeled,
	// and any other error means Shisho can't read it.
	ParseUpload(ctx context.Context, path, name, fileType string) (*mediafile.ParsedMetadata, error)
	// UploadFileTypeSupported reports whether Shisho can open a file of
	// fileType as a Book's file.
	UploadFileTypeSupported(fileType string) bool
	// PreviewUpload is the Book adding req's files would make, or the
	// library's Book as adding them would leave it, read as importing them
	// reads them, without writing anything to the database or to disk.
	PreviewUpload(ctx context.Context, req PreviewRequest) (*models.Book, error)
	// UploadCover is the cover importing req would give its File fileID,
	// read into memory, with its mime type. It's nil when the File would
	// have none.
	UploadCover(ctx context.Context, req PreviewRequest, fileID int) (data []byte, mimeType string, err error)
}

// Converter is what an Upload needs of the worker to convert files with a
// Library's input converters before the review, as a Scan converts them.
type Converter interface {
	// UploadConverters names the input converters of a Library that a held
	// file named name, at path, is offered to, in their order there, empty
	// when there are none. A file of a built-in type is offered only to
	// those that read what its contents really are, since it's converted
	// only when they aren't what its name says.
	UploadConverters(ctx context.Context, libraryID int, name, path string) ([]string, error)
	// ConvertUpload offers the file at source to a Library's input
	// converters in order, as a Scan does, and moves what the first to
	// convert it made into a folder in dir. It returns that file's path and the
	// converter, or "" for both when none converted it.
	ConvertUpload(ctx context.Context, libraryID int, source, dir string) (output, converter string, err error)
	// RecordUploadConversion records that converter made output from
	// source, both placed in a Library, as a Scan records a conversion it
	// made, so no later Scan converts source again.
	RecordUploadConversion(ctx context.Context, converter, source, output string) error
	// DeletesConvertedOriginals reports whether converter's originals are
	// deleted once converted.
	DeletesConvertedOriginals(ctx context.Context, converter string) (bool, error)
}

// ImportOptions say which Book an imported file joins and as what.
type ImportOptions struct {
	// IntoBookID is the Book the file joins, 0 for the one a Scan would
	// put it in.
	IntoBookID int
	// Supplement imports the file as a supplement of IntoBookID.
	Supplement bool
	// KeepFileIDs are audiobook Files an audio file never joins as a
	// Track, as the other recordings of its Book.
	KeepFileIDs []int
	// OneOfTracks marks an audio file that's one of several Tracks of its
	// audiobook, so the Book it makes isn't titled by its own title tag, as
	// a File of one Track is, but as a Scan titles the whole.
	OneOfTracks bool
	// ReadFolderAs is the name the file's Book folder would have had when
	// it was numbered to keep it apart from another: a file naming no
	// title is titled after it, not after the numbered folder.
	ReadFolderAs string
}

// TrackSlot is one Track of an audiobook File an Upload adds Tracks to:
// one it has, by TrackID, or a file placed at Path.
type TrackSlot struct {
	TrackID int
	Path    string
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
	// placing is held while a file is placed beside an existing Book's
	// files and imported, so two Uploads never take the same free name.
	placing sync.Mutex
	// admitting is held while a transfer's space is checked and reserved.
	admitting sync.Mutex
	// adding holds the Uploads whose Books are being added, and filling
	// those whose Files are being filled in automatically.
	adding  sync.Map
	filling sync.Map
	// searching holds the Uploads whose matches are being searched for.
	searching sync.Map

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	// checking limits how many arrived files are read at once.
	checking chan struct{}

	// beforeImport, when set, is called before each file of a Book is
	// imported. Tests set it to act partway through adding.
	beforeImport func(path string)
	// afterSearch, when set, is called once a match's search is done and
	// before what it found is kept. Tests set it to act meanwhile.
	afterSearch func()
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

// buildUploadResponse is an Upload with its Books and files, how much of
// each file still arriving is held, what Shisho asks, and the Books in
// libraries those are about.
func (s *Service) buildUploadResponse(ctx context.Context, upload *models.Upload) (UploadResponse, error) {
	r, err := s.loadReview(ctx, s.db, upload)
	if err != nil {
		return UploadResponse{}, err
	}
	resp := UploadResponse{
		Upload:        *upload,
		Books:         make([]UploadBookResponse, 0, len(r.books)),
		Files:         make([]UploadFileResponse, 0, len(r.files)),
		Audiobooks:    []UploadAudiobookResponse{},
		LibraryBooks:  []UploadLibraryBook{},
		Outcomes:      []UploadMetadataResponse{},
		QuestionsLeft: r.questionsLeft(),
		ReviewReady:   r.reviewReady(),
		Pending:       r.pending(),
		Complete:      r.complete(),
	}
	ids := map[int]bool{}
	if upload.BookID != nil {
		ids[*upload.BookID] = true
	}
	for _, b := range r.books {
		question, asking := r.question(b)
		// A choice that no longer stands isn't shown as one.
		shown := *b
		shown.DetailsFileID = r.chosenDetails(b)
		details := r.detailsFiles(b)
		slices.SortStableFunc(details, r.metadataOrder(b))
		order := make([]int, 0, len(details))
		for _, f := range details {
			order = append(order, f.ID)
		}
		resp.Books = append(resp.Books, UploadBookResponse{
			UploadBook:   shown,
			Question:     question,
			Asking:       asking,
			LeftOut:      r.bookLeftOut(b),
			Converting:   r.converting(b),
			Blocked:      r.blocked(b),
			Addable:      r.addable(b),
			TargetLost:   b.Status == models.UploadBookStatusReview && r.targetLost(b),
			TakesCopies:  r.takesCopies(b),
			DetailsOrder: order,
		})
		for _, id := range []*int{b.MatchBookID, b.TargetBookID, b.BookID} {
			if id != nil {
				ids[*id] = true
			}
		}
	}
	var copied []int
	for _, f := range r.files {
		if f.CopyOfFileID != nil && !r.lostCopies[*f.CopyOfFileID] {
			copied = append(copied, *f.CopyOfFileID)
		}
	}
	copyBooks := map[int]int{}
	if len(copied) > 0 {
		var rows []struct {
			ID     int `bun:"id"`
			BookID int `bun:"book_id"`
		}
		if err := s.db.NewSelect().Model((*models.File)(nil)).Column("id", "book_id").
			Where("id IN (?)", bun.List(copied)).Scan(ctx, &rows); err != nil {
			return UploadResponse{}, errors.WithStack(err)
		}
		for _, row := range rows {
			copyBooks[row.ID] = row.BookID
			ids[row.BookID] = true
		}
	}
	deletes := map[string]bool{}
	for _, f := range r.files {
		item := UploadFileResponse{UploadFile: *f, CanBeMain: r.canBeMain(f), AskingCopy: r.askingCopy(f)}
		if f.ConvertedStorageID != nil {
			with := withOf(f)
			name := withExtension(f.Name, *f.ConvertedStorageID)
			item.ConvertedName, item.ConvertedFrom = &name, &with.From
			gone, ok := deletes[with.By]
			if !ok {
				gone, err = s.importer.DeletesConvertedOriginals(ctx, with.By)
				if err != nil {
					return UploadResponse{}, err
				}
				deletes[with.By] = gone
			}
			item.KeepsOriginal = !gone
		}
		// An audiobook's Tracks name what they're a copy of only when the
		// whole audiobook is one, on its first file.
		if f.CopyOfFileID != nil && r.copyAsker(f) != nil {
			if bookID, ok := copyBooks[*f.CopyOfFileID]; ok {
				item.CopyOfBookID = &bookID
			}
		}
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
	for _, a := range r.audiobooks {
		if item, ok := r.audiobookResponse(a); ok {
			resp.Audiobooks = append(resp.Audiobooks, item)
		}
	}
	if len(r.metadata) > 0 {
		fileIDs := make([]int, len(r.metadata))
		for i, m := range r.metadata {
			fileIDs[i] = m.FileID
		}
		var rows []struct {
			ID     int `bun:"id"`
			BookID int `bun:"book_id"`
		}
		if err := s.db.NewSelect().Model((*models.File)(nil)).Column("id", "book_id").
			Where("id IN (?)", bun.List(fileIDs)).Scan(ctx, &rows); err != nil {
			return UploadResponse{}, errors.WithStack(err)
		}
		bookOf := map[int]int{}
		for _, row := range rows {
			bookOf[row.ID] = row.BookID
		}
		for _, m := range r.metadata {
			resp.Outcomes = append(resp.Outcomes, UploadMetadataResponse{UploadMetadata: *m, BookID: bookOf[m.FileID]})
		}
	}
	if resp.ReviewReady {
		identifies, err := s.identifyingLibraries(ctx, r)
		if err != nil {
			return UploadResponse{}, err
		}
		resp.NeedsReview = len(r.matchUnits(identifies)) > 0
	}
	list := make([]int, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	books, err := libraryBooks(ctx, s.db, list)
	if err != nil {
		return UploadResponse{}, err
	}
	// Only Books in libraries the user can still access are shown.
	user, err := s.uploadUser(ctx, upload)
	if err != nil {
		return UploadResponse{}, err
	}
	for _, id := range slices.Sorted(maps.Keys(books)) {
		b := books[id]
		if user == nil || !user.HasLibraryAccess(b.LibraryID) {
			continue
		}
		item := UploadLibraryBook{ID: b.ID, Title: b.Title, Authors: authorNames(b), LibraryID: b.LibraryID, FileTypes: mainFileTypes(b)}
		if b.Library != nil {
			item.LibraryName = b.Library.Name
		}
		resp.LibraryBooks = append(resp.LibraryBooks, item)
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

// removeHeld deletes the files Shisho holds for f: its bytes, the
// transfer's record, and what it was converted to. Nothing else in
// upload_dir is ever deleted.
func (s *Service) removeHeld(f *models.UploadFile) {
	if f.ConvertedStorageID != nil {
		s.removeConverted(*f.ConvertedStorageID)
	}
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
		// An Add sets it again after this.
		upload.Revision++
		upload.AddedLast = false
		columns = append(columns, "revision", "added_last")
	}
	_, err := db.NewUpdate().Model(upload).Column(columns...).WherePK().Exec(ctx)
	return errors.WithStack(err)
}

func isUniqueViolation(err error) bool { return database.IsUniqueViolation(err) }

func isNoRows(err error) bool {
	return err != nil && errors.Is(err, sql.ErrNoRows)
}
