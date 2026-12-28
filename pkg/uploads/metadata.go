package uploads

import (
	"context"
	"slices"
	"time"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// How an Upload's Books get their metadata once they're added (ADR 0040).
// The user chooses Identify or Automatic for each Book, and for a File when
// needed. When a Book is added, each File it made is listed: one to
// identify waits in the page's list of matches until the user accepts,
// skips, or edits it, and an automatic one is filled in with the result a
// Scan would pick. Within a Book, Files to identify go first and ebooks
// before audiobooks, and an automatic File waits for those before it, or
// for the Upload to end, so it searches with the corrected title and
// authors.

// ErrMetadataSettled is a File whose metadata is no longer waiting for the
// user.
var ErrMetadataSettled = errors.New("the file's metadata is already settled")

// ErrCantIdentify is a user who can't read or edit Books choosing
// Identify. CantIdentifyError says which permission is missing.
var ErrCantIdentify = errors.New("the user can't identify books")

// CantIdentifyError is ErrCantIdentify for a user without Books Operation.
type CantIdentifyError struct{ Operation string }

func (e CantIdentifyError) Error() string {
	return ErrCantIdentify.Error() + ": no books " + e.Operation
}

func (e CantIdentifyError) Is(target error) bool { return target == ErrCantIdentify }

// ErrNotListed is a library File that isn't in the Upload's list of
// matches.
var ErrNotListed = errors.New("the file isn't in the upload's matches")

// EnrichOutcome is what filling in a File automatically came to: the
// plugin whose result was applied, with its score, or none, and the
// failures of plugins that couldn't search.
type EnrichOutcome struct {
	PluginScope string
	PluginID    string
	PluginName  string
	Confidence  *float64
	// Applied is true when a result was applied.
	Applied bool
	// Failures are the messages of the plugins whose search failed.
	Failures []string
}

// MetadataImporter is what an Upload needs of the worker to fill in the
// metadata of the Files it added.
type MetadataImporter interface {
	// IdentifiesInLibrary reports whether a Library has a metadata plugin
	// Identify would search, without which there's nothing to choose.
	IdentifiesInLibrary(ctx context.Context, libraryID int) (bool, error)
	// EnrichUploadedFile fills in a File's metadata as a Scan would for a
	// new File, from the one plugin result it would pick, searching with
	// its Book's title and authors as they are now.
	EnrichUploadedFile(ctx context.Context, fileID int) (EnrichOutcome, error)
}

// effectiveChoice is how a file of book gets its metadata as the user
// chose: its own choice, else its Book's.
func effectiveChoice(book *models.UploadBook, f *models.UploadFile) string {
	if f != nil && f.Metadata != nil {
		return *f.Metadata
	}
	if book != nil && book.Metadata != "" {
		return book.Metadata
	}
	return models.UploadMetadataIdentify
}

// identifyDenied is why user can't go through Identify, which reads the
// Books it lists and needs Books Write to apply a match, or nil.
func identifyDenied(user *models.User) error {
	for _, op := range []string{models.OperationRead, models.OperationWrite} {
		if user == nil || !user.HasPermission(models.ResourceBooks, op) {
			return CantIdentifyError{Operation: op}
		}
	}
	return nil
}

// canIdentify reports whether user can go through Identify.
func canIdentify(user *models.User) bool { return identifyDenied(user) == nil }

// SetMetadata chooses how every Book in the review, and the Books still to
// come, get their metadata, and makes it the user's last choice. Files
// with a choice of their own follow it.
func (s *Service) SetMetadata(ctx context.Context, user *models.User, payload SetMetadataPayload) (UploadResponse, error) {
	if err := identifyDenied(user); err != nil {
		return UploadResponse{}, err
	}
	return s.change(ctx, user, payload.ChangePayload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		var ids []int
		err := tx.NewSelect().Model((*models.UploadBook)(nil)).Column("id").
			Where("upload_id = ?", upload.ID).
			Where("status = ?", models.UploadBookStatusReview).
			Scan(ctx, &ids)
		if err != nil {
			return errors.WithStack(err)
		}
		return s.chooseMetadata(ctx, tx, upload, ids, payload.Metadata)
	})
}

// SetBookMetadata chooses how one Book in the review gets its metadata, for
// every File of it, and makes it the user's last choice.
func (s *Service) SetBookMetadata(ctx context.Context, user *models.User, bookID int, payload SetMetadataPayload) (UploadResponse, error) {
	if err := identifyDenied(user); err != nil {
		return UploadResponse{}, err
	}
	return s.change(ctx, user, payload.ChangePayload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		if _, err := reviewBook(ctx, tx, upload, bookID); err != nil {
			return err
		}
		return s.chooseMetadata(ctx, tx, upload, []int{bookID}, payload.Metadata)
	})
}

// chooseMetadata gives the Books bookIDs one choice, for all of their files,
// and makes it the Upload's, which new Books and the next Upload start on.
func (s *Service) chooseMetadata(ctx context.Context, tx bun.Tx, upload *models.Upload, bookIDs []int, metadata string) error {
	now := s.now()
	if len(bookIDs) > 0 {
		if _, err := tx.NewUpdate().Model((*models.UploadBook)(nil)).
			Set("metadata = ?", metadata).
			Set("updated_at = ?", now).
			Where("id IN (?)", bun.List(bookIDs)).
			Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		if _, err := tx.NewUpdate().Model((*models.UploadFile)(nil)).
			Set("metadata = NULL").
			Set("updated_at = ?", now).
			Where("upload_book_id IN (?)", bun.List(bookIDs)).
			Where("status != ?", models.UploadFileStatusAdded).
			Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	upload.Metadata = metadata
	_, err := tx.NewUpdate().Model(upload).Column("metadata").WherePK().Exec(ctx)
	return errors.WithStack(err)
}

// SetFileMetadata chooses how one file of a Book in the review gets its
// metadata, or with null, has it follow its Book. An audiobook's Tracks
// share one choice.
func (s *Service) SetFileMetadata(ctx context.Context, user *models.User, fileID int, payload SetFileMetadataPayload) (UploadResponse, error) {
	if err := identifyDenied(user); err != nil {
		return UploadResponse{}, err
	}
	return s.change(ctx, user, payload.ChangePayload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		file, err := uploadFile(ctx, tx, upload, fileID)
		if err != nil {
			return err
		}
		if file.UploadBookID == nil || file.Status == models.UploadFileStatusAdded {
			return ErrNotInReview
		}
		book, err := reviewBook(ctx, tx, upload, *file.UploadBookID)
		if err != nil {
			return err
		}
		choice := payload.Metadata
		// The same as its Book's follows the Book's.
		if choice != nil && *choice == book.Metadata {
			choice = nil
		}
		q := tx.NewUpdate().Model((*models.UploadFile)(nil)).
			Set("metadata = ?", choice).
			Set("updated_at = ?", s.now())
		if file.UploadAudiobookID != nil {
			q = q.Where("upload_audiobook_id = ?", *file.UploadAudiobookID)
		} else {
			q = q.Where("id = ?", file.ID)
		}
		_, err = q.Exec(ctx)
		return errors.WithStack(err)
	})
}

// queueMetadata lists the Files a Book just added made, for Identify or to
// be filled in automatically, in their turn within the Book. A user who
// can't edit Books gets Automatic. Tracks that joined a
// File already in the library aren't listed: that File's metadata is set.
func (s *Service) queueMetadata(ctx context.Context, tx bun.Tx, user *models.User, book *models.UploadBook, newBook bool, files []*models.UploadFile, joined map[int]bool) error {
	type entry struct {
		fileID   int
		mode     string
		audio    bool
		position int
	}
	var entries []entry
	seen := map[int]bool{}
	for _, f := range files {
		if f.Supplement || f.FileID == nil || joined[f.ID] || seen[*f.FileID] {
			continue
		}
		seen[*f.FileID] = true
		mode := effectiveChoice(book, f)
		if !canIdentify(user) {
			mode = models.UploadMetadataAutomatic
		}
		entries = append(entries, entry{fileID: *f.FileID, mode: mode, audio: isAudio(f), position: f.Position})
	}
	// Files to identify first, then ebooks before audiobooks.
	slices.SortStableFunc(entries, func(a, b entry) int {
		if (a.mode == models.UploadMetadataIdentify) != (b.mode == models.UploadMetadataIdentify) {
			if a.mode == models.UploadMetadataIdentify {
				return -1
			}
			return 1
		}
		if a.audio != b.audio {
			if !a.audio {
				return -1
			}
			return 1
		}
		return a.position - b.position
	})
	now := s.now()
	rows := make([]*models.UploadMetadata, 0, len(entries))
	for i, e := range entries {
		state := models.UploadMetadataStateWaiting
		if e.mode == models.UploadMetadataIdentify {
			state = models.UploadMetadataStateIdentify
		}
		rows = append(rows, &models.UploadMetadata{
			CreatedAt:    now,
			UpdatedAt:    now,
			UploadID:     book.UploadID,
			UploadBookID: book.ID,
			FileID:       e.fileID,
			Position:     i + 1,
			Mode:         e.mode,
			State:        state,
			SetsBook:     newBook && i == 0,
		})
	}
	if len(rows) == 0 {
		return nil
	}
	_, err := tx.NewInsert().Model(&rows).On("CONFLICT (upload_id, file_id) DO NOTHING").Exec(ctx)
	return errors.WithStack(err)
}

// uploadMetadata is an Upload's listed Files, in their Books' order.
func (s *Service) uploadMetadata(ctx context.Context, db bun.IDB, uploadID int) ([]*models.UploadMetadata, error) {
	var rows []*models.UploadMetadata
	err := db.NewSelect().Model(&rows).
		Where("um.upload_id = ?", uploadID).
		Order("um.upload_book_id", "um.position").
		Scan(ctx)
	return rows, errors.WithStack(err)
}

// Settle records what the user did with a File waiting to be identified:
// accepted a match, skipped it, or edited it by hand. The automatic Files
// of its Book waiting on it then take their turn.
func (s *Service) Settle(ctx context.Context, user *models.User, fileID int, payload SettlePayload) (UploadResponse, error) {
	if err := identifyDenied(user); err != nil {
		return UploadResponse{}, err
	}
	return s.settle(ctx, user, payload.UploadID, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		row := &models.UploadMetadata{}
		err := tx.NewSelect().Model(row).
			Where("um.upload_id = ?", upload.ID).
			Where("um.file_id = ?", fileID).
			Scan(ctx)
		if isNoRows(err) {
			return ErrNotListed
		}
		if err != nil {
			return errors.WithStack(err)
		}
		if row.State != models.UploadMetadataStateIdentify {
			return ErrMetadataSettled
		}
		row.State, row.UpdatedAt = payload.Outcome, s.now()
		_, err = tx.NewUpdate().Model(row).Column("state", "updated_at").WherePK().Exec(ctx)
		return errors.WithStack(err)
	})
}

// SkipAll ends the list of matches: every File still in it that the user
// was shown keeps the metadata it came with. One listed since, as when
// another Book was added meanwhile, stays for the user to see.
func (s *Service) SkipAll(ctx context.Context, user *models.User, payload SkipAllPayload) (UploadResponse, error) {
	if err := identifyDenied(user); err != nil {
		return UploadResponse{}, err
	}
	return s.settle(ctx, user, payload.UploadID, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		return s.skipIdentify(ctx, tx, upload.ID, payload.FileIDs)
	})
}

// skipIdentify settles as skipped the Files of an Upload still waiting to
// be identified, or only those fileIDs names when it names any.
func (s *Service) skipIdentify(ctx context.Context, db bun.IDB, uploadID int, fileIDs []int) error {
	q := db.NewUpdate().Model((*models.UploadMetadata)(nil)).
		Set("state = ?", models.UploadMetadataStateSkipped).
		Set("updated_at = ?", s.now()).
		Where("upload_id = ?", uploadID).
		Where("state = ?", models.UploadMetadataStateIdentify)
	if len(fileIDs) > 0 {
		q = q.Where("file_id IN (?)", bun.List(fileIDs))
	}
	_, err := q.Exec(ctx)
	return errors.WithStack(err)
}

// settle runs a change to an open Upload's list of matches, which isn't a
// review change: it's recorded as activity, and the automatic Files it
// frees take their turn.
func (s *Service) settle(ctx context.Context, user *models.User, uploadID int, fn func(ctx context.Context, tx bun.Tx, upload *models.Upload) error) (UploadResponse, error) {
	s.ensureRecovered(ctx)
	upload, err := s.openUpload(ctx, s.db, user.ID)
	if err != nil {
		return UploadResponse{}, err
	}
	if upload.ID != uploadID {
		return UploadResponse{}, ErrStale
	}
	unlock := s.lock(upload.ID)
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := fn(ctx, tx, upload); err != nil {
			return err
		}
		return s.touch(ctx, tx, upload, false)
	})
	if err == nil {
		s.startFilling(upload.ID)
	}
	unlock()
	if err != nil {
		return UploadResponse{}, err
	}
	s.publish(upload)
	return s.buildUploadResponse(ctx, upload)
}

// startFilling fills in the Upload's automatic Files in their turn, in
// the background, unless that's running already. Callers hold the
// Upload's lock, which the runner takes to stop.
func (s *Service) startFilling(uploadID int) {
	if _, running := s.filling.LoadOrStore(uploadID, true); running {
		return
	}
	s.background(func(ctx context.Context) { s.runFiller(ctx, uploadID) })
}

// nextToFill is the automatic File of an Upload whose turn it is: one
// waiting in a Book where no File before it is still waiting, being filled
// in, or, while the Upload is open, waiting to be identified. Files are
// grouped by the Book in the library they joined, since two of the
// Upload's Books can join the same one. Only the runner calls it, between
// Files, so a File it finds being filled in was left so by a write that
// failed, and it's filled in again.
func (s *Service) nextToFill(ctx context.Context, uploadID int) (*models.UploadMetadata, error) {
	upload := &models.Upload{ID: uploadID}
	if err := s.db.NewSelect().Model(upload).WherePK().Scan(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	rows, err := s.uploadMetadata(ctx, s.db, uploadID)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	fileIDs := make([]int, len(rows))
	for i, row := range rows {
		fileIDs[i] = row.FileID
	}
	var files []*models.File
	if err := s.db.NewSelect().Model(&files).Column("id", "book_id", "file_type").
		Where("id IN (?)", bun.List(fileIDs)).Scan(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	bookOf, audio := map[int]int{}, map[int]bool{}
	for _, f := range files {
		bookOf[f.ID] = f.BookID
		audio[f.ID] = models.IsAudiobookFileType(f.FileType)
	}
	blocked := map[int]bool{}
	for _, row := range rows {
		if row.State == models.UploadMetadataStateIdentify && upload.Status == models.UploadStatusOpen {
			blocked[bookOf[row.FileID]] = true
		}
	}
	// The first Book with a File whose turn it is, and in it an ebook before
	// an audiobook, though they joined through different Upload Books.
	var next *models.UploadMetadata
	for _, row := range rows {
		if blocked[bookOf[row.FileID]] ||
			(row.State != models.UploadMetadataStateWaiting && row.State != models.UploadMetadataStateFilling) {
			continue
		}
		if next == nil {
			next = row
		} else if bookOf[row.FileID] == bookOf[next.FileID] && audio[next.FileID] && !audio[row.FileID] {
			next = row
		}
	}
	return next, nil
}

// recordAttempts is how many times the runner tries to record a File's
// outcome.
const recordAttempts = 3

// wait waits for d, or reports false when ctx ends first.
func (s *Service) wait(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// runFiller fills in an Upload's automatic Files one at a time until none
// has its turn.
func (s *Service) runFiller(ctx context.Context, uploadID int) {
	log := logger.FromContext(ctx)
	for {
		unlock := s.lock(uploadID)
		row, err := s.nextToFill(ctx, uploadID)
		if err == nil && row != nil {
			row.State, row.UpdatedAt = models.UploadMetadataStateFilling, s.now()
			_, err = s.db.NewUpdate().Model(row).Column("state", "updated_at").WherePK().Exec(ctx)
		}
		if err != nil || row == nil {
			s.filling.Delete(uploadID)
			unlock()
			if err != nil && !isNoRows(err) && ctx.Err() == nil {
				log.Err(err).Error("failed to find the next uploaded file to fill in")
			}
			return
		}
		unlock()
		s.publishID(ctx, uploadID)

		outcome, fillErr := s.importer.EnrichUploadedFile(ctx, row.FileID)
		if ctx.Err() != nil {
			// Shisho is stopping. The next start fills it in again.
			s.filling.Delete(uploadID)
			return
		}
		row.State, row.UpdatedAt = models.UploadMetadataStateNoMatch, s.now()
		switch {
		case fillErr != nil:
			log.Err(fillErr).Error("failed to fill in an uploaded file's metadata", logger.Data{"file_id": row.FileID})
			row.State, row.Error = models.UploadMetadataStateFailed, ptr("Shisho couldn't fill in this file's metadata. The server log says why.")
		case outcome.Applied:
			row.State = models.UploadMetadataStateFilled
			row.PluginScope, row.PluginID, row.PluginName = &outcome.PluginScope, &outcome.PluginID, &outcome.PluginName
			row.Confidence = outcome.Confidence
		case len(outcome.Failures) > 0:
			row.State, row.Error = models.UploadMetadataStateFailed, &outcome.Failures[0]
		}
		// Tried a few times: a File left being filled in keeps its Upload
		// open until something starts the runner again.
		for attempt := 1; ; attempt++ {
			unlock = s.lock(uploadID)
			_, err = s.db.NewUpdate().Model(row).
				Column("state", "plugin_scope", "plugin_id", "plugin_name", "confidence", "error", "updated_at").
				WherePK().Exec(ctx)
			unlock()
			if err == nil || attempt == recordAttempts || !s.wait(ctx, time.Duration(attempt)*time.Second) {
				break
			}
		}
		if err != nil {
			s.filling.Delete(uploadID)
			log.Err(err).Error("failed to record an uploaded file's metadata", logger.Data{"file_id": row.FileID})
			return
		}
		s.publishID(ctx, uploadID)
	}
}

// publishID tells an Upload's user it changed, by the Upload's id.
func (s *Service) publishID(ctx context.Context, uploadID int) {
	upload := &models.Upload{ID: uploadID}
	if err := s.db.NewSelect().Model(upload).WherePK().Scan(ctx); err != nil {
		return
	}
	s.publish(upload)
}

// recoverFilling puts back in their turn the Files Shisho was filling in
// when it stopped, and starts filling in every Upload's waiting Files.
func (s *Service) recoverFilling(ctx context.Context) error {
	if _, err := s.db.NewUpdate().Model((*models.UploadMetadata)(nil)).
		Set("state = ?", models.UploadMetadataStateWaiting).
		Where("state = ?", models.UploadMetadataStateFilling).
		Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	var ids []int
	if err := s.db.NewSelect().Model((*models.UploadMetadata)(nil)).
		ColumnExpr("DISTINCT upload_id").
		Where("state = ?", models.UploadMetadataStateWaiting).
		Scan(ctx, &ids); err != nil {
		return errors.WithStack(err)
	}
	for _, id := range ids {
		unlock := s.lock(id)
		s.startFilling(id)
		unlock()
	}
	return nil
}
