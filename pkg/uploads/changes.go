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
		return s.touch(ctx, tx, upload, true)
	})
	if err != nil {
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
	return s.change(ctx, user, payload.ChangePayload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		book, err := reviewBook(ctx, tx, upload, bookID)
		if err != nil {
			return err
		}
		book.LibraryID, book.LibraryPathID, book.UpdatedAt = &payload.LibraryID, &payload.LibraryPathID, s.now()
		_, err = tx.NewUpdate().Model(book).Column("library_id", "library_path_id", "updated_at").WherePK().Exec(ctx)
		return errors.WithStack(err)
	})
}

// SetDestination sends every Book in the review, and the Books still to
// come, to a Library path.
func (s *Service) SetDestination(ctx context.Context, user *models.User, payload SetDestinationPayload) (UploadResponse, error) {
	if _, _, err := s.destination(ctx, user, payload.LibraryID, payload.LibraryPathID); err != nil {
		return UploadResponse{}, err
	}
	return s.change(ctx, user, payload.ChangePayload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		upload.LibraryID, upload.LibraryPathID = &payload.LibraryID, &payload.LibraryPathID
		if _, err := tx.NewUpdate().Model(upload).Column("library_id", "library_path_id").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		_, err := tx.NewUpdate().Model((*models.UploadBook)(nil)).
			Set("library_id = ?", payload.LibraryID).
			Set("library_path_id = ?", payload.LibraryPathID).
			Set("updated_at = ?", s.now()).
			Where("upload_id = ?", upload.ID).
			Where("status = ?", models.UploadBookStatusReview).
			Exec(ctx)
		return errors.WithStack(err)
	})
}

// RemoveBook takes a Book in the review out of the Upload, with its files.
func (s *Service) RemoveBook(ctx context.Context, user *models.User, bookID int, payload ChangePayload) (UploadResponse, error) {
	var removed []*models.UploadFile
	resp, err := s.change(ctx, user, payload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		book, err := reviewBook(ctx, tx, upload, bookID)
		if err != nil {
			return err
		}
		book.Status, book.UpdatedAt = models.UploadBookStatusRemoved, s.now()
		if _, err := tx.NewUpdate().Model(book).Column("status", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		err = tx.NewSelect().Model(&removed).
			Where("uf.upload_book_id = ?", book.ID).
			Where("uf.status = ?", models.UploadFileStatusReady).
			Scan(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		_, err = tx.NewUpdate().Model((*models.UploadFile)(nil)).
			Set("status = ?", models.UploadFileStatusRemoved).
			Set("updated_at = ?", s.now()).
			Where("upload_book_id = ?", book.ID).
			Where("status = ?", models.UploadFileStatusReady).
			Exec(ctx)
		return errors.WithStack(err)
	})
	if err != nil {
		return resp, err
	}
	for _, f := range removed {
		s.removeHeld(f)
	}
	return resp, nil
}

// RemoveFile takes a file out of the Upload: one still arriving, one that
// can't be added, or one of a Book in the review. A Book left with no files
// is taken out too.
func (s *Service) RemoveFile(ctx context.Context, user *models.User, fileID int, payload ChangePayload) (UploadResponse, error) {
	var removed *models.UploadFile
	resp, err := s.change(ctx, user, payload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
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
		case models.UploadFileStatusReady:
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
		removed = file
		if file.UploadBookID == nil {
			return nil
		}
		left, err := tx.NewSelect().Model((*models.UploadFile)(nil)).
			Where("upload_book_id = ?", *file.UploadBookID).
			Where("status = ?", models.UploadFileStatusReady).
			Count(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		if left > 0 {
			return nil
		}
		_, err = tx.NewUpdate().Model((*models.UploadBook)(nil)).
			Set("status = ?", models.UploadBookStatusRemoved).
			Set("updated_at = ?", s.now()).
			Where("id = ?", *file.UploadBookID).
			Exec(ctx)
		return errors.WithStack(err)
	})
	if err != nil {
		return resp, err
	}
	s.removeHeld(removed)
	return resp, nil
}
