package uploads

import (
	"context"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// change runs one of the user's changes to their open Upload, refusing it
// when it was made against an outdated copy, then saves it as a new
// revision and answers with the Upload as it now is.
func (s *Service) change(ctx context.Context, user *models.User, at ChangePayload, fn func(ctx context.Context, tx bun.Tx, upload *models.Upload) error) (UploadResponse, error) {
	return s.changeAs(ctx, user, at, false, fn)
}

// errUnchanged is a change that leaves the Upload as it was, which keeps
// its revision.
var errUnchanged = errors.New("nothing to change")

// changeAs is change, recording whether it's an Add, which an Upload needs
// as its last change to be complete.
func (s *Service) changeAs(ctx context.Context, user *models.User, at ChangePayload, add bool, fn func(ctx context.Context, tx bun.Tx, upload *models.Upload) error) (UploadResponse, error) {
	s.ensureRecovered(ctx)
	upload, err := s.openUpload(ctx, s.db, user.ID)
	if err != nil {
		return UploadResponse{}, err
	}
	unlock := s.lock(upload.ID)
	defer unlock()
	// Read again under the lock, which another change may have held.
	upload, err = s.openUpload(ctx, s.db, user.ID)
	if err != nil {
		return UploadResponse{}, err
	}
	if upload.ID != at.UploadID || upload.Revision != at.Revision {
		return UploadResponse{}, ErrStale
	}
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := fn(ctx, tx, upload); err != nil {
			return err
		}
		if err := s.touch(ctx, tx, upload, true); err != nil {
			return err
		}
		if !add {
			return nil
		}
		upload.AddedLast = true
		_, err := tx.NewUpdate().Model(upload).Column("added_last").WherePK().Exec(ctx)
		return errors.WithStack(err)
	})
	if errors.Is(err, errUnchanged) {
		return s.buildUploadResponse(ctx, upload)
	}
	if err != nil {
		return UploadResponse{}, err
	}
	// On the review step, a change can add, drop, or change what the user
	// goes through Identify for. Made even if the request ends now, since
	// the change is kept.
	if err := s.syncMatches(context.WithoutCancel(ctx), upload); err != nil {
		return UploadResponse{}, err
	}
	s.publish(upload)
	return s.buildUploadResponse(ctx, upload)
}

// reviewBook is a Book of upload in the review.
func reviewBook(ctx context.Context, db bun.IDB, upload *models.Upload, bookID int) (*models.UploadBook, error) {
	book := &models.UploadBook{}
	err := db.NewSelect().Model(book).Where("ub.id = ?", bookID).Where("ub.upload_id = ?", upload.ID).Scan(ctx)
	if isNoRows(err) {
		return nil, ErrBookNotFound
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if book.Status != models.UploadBookStatusReview {
		return nil, ErrNotInReview
	}
	return book, nil
}

// SetBookDestination sends one Book in the review to a Library path.
func (s *Service) SetBookDestination(ctx context.Context, user *models.User, bookID int, payload SetDestinationPayload) (UploadResponse, error) {
	if _, _, err := s.destination(ctx, user, payload.LibraryID, payload.LibraryPathID); err != nil {
		return UploadResponse{}, err
	}
	resp, err := s.change(ctx, user, payload.ChangePayload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		book, err := reviewBook(ctx, tx, upload, bookID)
		if err != nil {
			return err
		}
		// What stopped the last Add is shown again only if it still does.
		book.LibraryID, book.LibraryPathID, book.Error, book.UpdatedAt = &payload.LibraryID, &payload.LibraryPathID, nil, s.now()
		if _, err = tx.NewUpdate().Model(book).Column("library_id", "library_path_id", "error", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		touched := map[int]bool{book.ID: true}
		if err := s.forgetLostTargets(ctx, tx, upload, touched); err != nil {
			return err
		}
		return s.rematch(ctx, tx, upload, user, touched)
	})
	return s.afterChange(ctx, user, resp, err, []int{bookID})
}

// afterChange converts again the files of bookIDs whose Library changed,
// and answers with the Upload as it then is.
func (s *Service) afterChange(ctx context.Context, user *models.User, resp UploadResponse, err error, bookIDs []int) (UploadResponse, error) {
	if err != nil {
		return resp, err
	}
	if err := s.reconvert(ctx, &resp.Upload, bookIDs); err != nil {
		return resp, err
	}
	return s.Current(ctx, user)
}

// SetDestination sends every Book in the review, and the Books still to
// come, to a Library path.
func (s *Service) SetDestination(ctx context.Context, user *models.User, payload SetDestinationPayload) (UploadResponse, error) {
	if _, _, err := s.destination(ctx, user, payload.LibraryID, payload.LibraryPathID); err != nil {
		return UploadResponse{}, err
	}
	var changed []int
	resp, err := s.change(ctx, user, payload.ChangePayload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		upload.LibraryID, upload.LibraryPathID = &payload.LibraryID, &payload.LibraryPathID
		if _, err := tx.NewUpdate().Model(upload).Column("library_id", "library_path_id").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		err := tx.NewSelect().Model((*models.UploadBook)(nil)).Column("id").
			Where("upload_id = ?", upload.ID).
			Where("status = ?", models.UploadBookStatusReview).
			Scan(ctx, &changed)
		if err != nil {
			return errors.WithStack(err)
		}
		_, err = tx.NewUpdate().Model((*models.UploadBook)(nil)).
			Set("library_id = ?", payload.LibraryID).
			Set("library_path_id = ?", payload.LibraryPathID).
			Set("error = NULL").
			Set("updated_at = ?", s.now()).
			Where("upload_id = ?", upload.ID).
			Where("status = ?", models.UploadBookStatusReview).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		touched := map[int]bool{}
		for _, id := range changed {
			touched[id] = true
		}
		if err := s.forgetLostTargets(ctx, tx, upload, touched); err != nil {
			return err
		}
		return s.rematch(ctx, tx, upload, user, touched)
	})
	return s.afterChange(ctx, user, resp, err, changed)
}

// forgetLostTargets makes each of bookIDs a new Book when it was to join
// one the user can no longer access: once the user chooses a Library for
// it instead, the choice holds even if the access comes back.
func (s *Service) forgetLostTargets(ctx context.Context, tx bun.Tx, upload *models.Upload, bookIDs map[int]bool) error {
	r, err := s.loadReview(ctx, tx, upload)
	if err != nil {
		return err
	}
	for _, b := range r.books {
		if !bookIDs[b.ID] || !r.targetLost(b) {
			continue
		}
		if err := s.clearTarget(ctx, tx, b, r.included(b.ID)); err != nil {
			return err
		}
	}
	return nil
}

// RemoveBook takes a Book in the review out of the Upload, with its files.
// Shisho keeps what they hold until the Upload ends, so they can be put
// back.
func (s *Service) RemoveBook(ctx context.Context, user *models.User, bookID int, payload ChangePayload) (UploadResponse, error) {
	return s.change(ctx, user, payload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		book, err := reviewBook(ctx, tx, upload, bookID)
		if err != nil {
			return err
		}
		book.Status, book.UpdatedAt = models.UploadBookStatusRemoved, s.now()
		if _, err := tx.NewUpdate().Model(book).Column("status", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		_, err = tx.NewUpdate().Model((*models.UploadFile)(nil)).
			Set("status = ?", models.UploadFileStatusRemoved).
			Set("updated_at = ?", s.now()).
			Where("upload_book_id = ?", book.ID).
			Where("status IN (?)", bun.List([]string{models.UploadFileStatusReady, models.UploadFileStatusConverting})).
			Exec(ctx)
		return errors.WithStack(err)
	})
}

// RemoveFile takes a file out of the Upload: one still arriving, one that
// can't be added, or one of a Book in the review. A Book left with no files
// is taken out too. Shisho keeps what the file holds until the Upload ends,
// so it can be put back.
func (s *Service) RemoveFile(ctx context.Context, user *models.User, fileID int, payload ChangePayload) (UploadResponse, error) {
	return s.change(ctx, user, payload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		file := &models.UploadFile{}
		err := tx.NewSelect().Model(file).Where("uf.id = ?", fileID).Where("uf.upload_id = ?", upload.ID).Scan(ctx)
		if isNoRows(err) {
			return ErrFileNotFound
		}
		if err != nil {
			return errors.WithStack(err)
		}
		switch file.Status {
		case models.UploadFileStatusRemoved, models.UploadFileStatusAdded:
			return ErrNotInReview
		case models.UploadFileStatusReady, models.UploadFileStatusConverting:
			if file.UploadBookID != nil {
				if _, err := reviewBook(ctx, tx, upload, *file.UploadBookID); err != nil {
					return err
				}
			}
		}
		file.Status, file.UpdatedAt = models.UploadFileStatusRemoved, s.now()
		if _, err := tx.NewUpdate().Model(file).Column("status", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		if file.UploadBookID != nil {
			if err := s.removeIfEmpty(ctx, tx, *file.UploadBookID); err != nil {
				return err
			}
		}
		// Files waiting for the rest of their folder may not be anymore.
		return s.regroup(ctx, tx, upload, user)
	})
}

// RestoreFile puts back a file taken out of the Upload. One that had been
// checked goes back to its Book, which comes back with it, or joins
// another when its Book has been added since. One taken out before it had
// fully arrived carries on from what had arrived.
func (s *Service) RestoreFile(ctx context.Context, user *models.User, fileID int, payload ChangePayload) (UploadResponse, error) {
	var arrived *models.UploadFile
	var back []int
	resp, err := s.change(ctx, user, payload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		file := &models.UploadFile{}
		err := tx.NewSelect().Model(file).Where("uf.id = ?", fileID).Where("uf.upload_id = ?", upload.ID).Scan(ctx)
		if isNoRows(err) {
			return ErrFileNotFound
		}
		if err != nil {
			return errors.WithStack(err)
		}
		if file.Status != models.UploadFileStatusRemoved {
			return ErrNotRemoved
		}
		switch {
		case file.Problem != nil:
			file.Status = models.UploadFileStatusProblem
		case file.Sha256 != nil:
			file.Status = models.UploadFileStatusReady
		default:
			file.Status = models.UploadFileStatusWaiting
			received, started, err := s.received(file)
			if err != nil {
				return err
			}
			if started && received == file.Size {
				arrived = file
			}
		}
		if file.Status == models.UploadFileStatusReady && file.UploadBookID != nil {
			book := &models.UploadBook{}
			if err := tx.NewSelect().Model(book).Where("ub.id = ?", *file.UploadBookID).Scan(ctx); err != nil {
				return errors.WithStack(err)
			}
			switch book.Status {
			case models.UploadBookStatusRemoved:
				book.Status, book.UpdatedAt = models.UploadBookStatusReview, s.now()
				if _, err := tx.NewUpdate().Model(book).Column("status", "updated_at").WherePK().Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
			case models.UploadBookStatusReview:
			default:
				// Added, or being added, since: the file is grouped again,
				// and joins an audiobook still in the review.
				file.UploadBookID, file.UploadAudiobookID = nil, nil
			}
		}
		file.UpdatedAt = s.now()
		if _, err := tx.NewUpdate().Model(file).Column("status", "upload_book_id", "upload_audiobook_id", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		if file.Status == models.UploadFileStatusReady {
			if err := s.regroup(ctx, tx, upload, user); err != nil {
				return err
			}
			// Taken out while converting, it's converted again.
			if err := tx.NewSelect().Model((*models.UploadFile)(nil)).Column("upload_book_id").Where("id = ?", file.ID).Scan(ctx, &file.UploadBookID); err != nil {
				return errors.WithStack(err)
			}
			if file.Convertible && file.UploadBookID != nil {
				back = []int{*file.UploadBookID}
			}
		}
		return nil
	})
	if arrived == nil {
		return s.afterChange(ctx, user, resp, err, back)
	}
	// It had all arrived, but not been checked, when it was taken out.
	// Marked even when the request is canceled or its answer fails once
	// the file is back: nothing else would, since the browser has nothing
	// left to send. It's a no-op when the file didn't come back.
	if markErr := s.markArrived(context.WithoutCancel(ctx), arrived); markErr != nil {
		return resp, markErr
	}
	if err != nil {
		return resp, err
	}
	return s.Current(ctx, user)
}
