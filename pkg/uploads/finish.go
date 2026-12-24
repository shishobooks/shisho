package uploads

import (
	"context"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// End ends the user's open Upload. Finishing (discard false) needs nothing
// left to arrive or add; discarding drops whatever is still in the review.
// Neither can while Books are being added, and both keep the Books added.
func (s *Service) End(ctx context.Context, user *models.User, discard bool) error {
	s.ensureRecovered(ctx)
	upload, err := s.openUpload(ctx, s.db, user.ID)
	if err != nil {
		return err
	}
	unlock := s.lock(upload.ID)
	defer unlock()
	if _, adding := s.adding.Load(upload.ID); adding {
		return ErrAdding
	}
	if !discard {
		pending, err := s.hasPending(ctx, upload.ID)
		if err != nil {
			return err
		}
		if pending {
			return ErrPending
		}
	}
	return s.end(ctx, upload)
}

// end deletes what an Upload holds except the record of what it added: the
// files not added, held and listed, and the Books not added. An Upload that
// added nothing leaves nothing behind. Callers hold the Upload's lock.
func (s *Service) end(ctx context.Context, upload *models.Upload) error {
	var dropped []*models.UploadFile
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		err := tx.NewSelect().Model(&dropped).
			Where("uf.upload_id = ?", upload.ID).
			Where("uf.status != ?", models.UploadFileStatusAdded).
			Scan(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		if _, err := tx.NewDelete().Model((*models.UploadFile)(nil)).
			Where("upload_id = ?", upload.ID).
			Where("status != ?", models.UploadFileStatusAdded).
			Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		if _, err := tx.NewDelete().Model((*models.UploadBook)(nil)).
			Where("upload_id = ?", upload.ID).
			Where("status != ?", models.UploadBookStatusAdded).
			Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		added, err := tx.NewSelect().Model((*models.UploadBook)(nil)).Where("upload_id = ?", upload.ID).Count(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		if added == 0 {
			_, err := tx.NewDelete().Model(upload).WherePK().Exec(ctx)
			return errors.WithStack(err)
		}
		now := s.now()
		upload.Status, upload.FinishedAt, upload.UpdatedAt = models.UploadStatusFinished, &now, now
		_, err = tx.NewUpdate().Model(upload).Column("status", "finished_at", "updated_at").WherePK().Exec(ctx)
		return errors.WithStack(err)
	})
	if err != nil {
		return err
	}
	for _, f := range dropped {
		s.removeHeld(f)
	}
	s.publish(upload)
	return nil
}

// Expire ends every Upload idle for IdleLimit, keeping the Books it added.
func (s *Service) Expire(ctx context.Context) error {
	s.ensureRecovered(ctx)
	var idle []*models.Upload
	err := s.db.NewSelect().Model(&idle).
		Where("u.status = ?", models.UploadStatusOpen).
		Where("u.active_at < ?", s.now().Add(-IdleLimit)).
		Scan(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	for _, upload := range idle {
		if err := s.expire(ctx, upload.ID); err != nil {
			logger.FromContext(ctx).Err(err).Error("failed to end an idle upload", logger.Data{"upload_id": upload.ID})
		}
	}
	return nil
}

func (s *Service) expire(ctx context.Context, uploadID int) error {
	unlock := s.lock(uploadID)
	defer unlock()
	if _, adding := s.adding.Load(uploadID); adding {
		return nil
	}
	// Read again: a transfer or a change may have come in since.
	upload := &models.Upload{ID: uploadID}
	if err := s.db.NewSelect().Model(upload).WherePK().Scan(ctx); err != nil {
		if isNoRows(err) {
			return nil
		}
		return errors.WithStack(err)
	}
	if upload.Status != models.UploadStatusOpen || upload.ActiveAt.After(s.now().Add(-IdleLimit)) {
		return nil
	}
	return s.end(ctx, upload)
}

// Recover picks up after Shisho stopped: Books being added, or waiting
// their turn, go back to the review with nothing left in the Library, and
// files that had arrived are checked. It runs once, before the first use of
// the Service and before Scans run.
func (s *Service) Recover(ctx context.Context) {
	s.ensureRecovered(ctx)
}

func (s *Service) ensureRecovered(ctx context.Context) {
	s.recoverOnce.Do(func() {
		if err := s.recover(context.WithoutCancel(ctx)); err != nil {
			logger.FromContext(ctx).Err(err).Error("failed to recover uploads")
		}
	})
}

func (s *Service) recover(ctx context.Context) error {
	var books []*models.UploadBook
	err := s.db.NewSelect().Model(&books).
		Join("JOIN uploads AS u ON u.id = ub.upload_id").
		Where("u.status = ?", models.UploadStatusOpen).
		Where("ub.status IN (?)", bun.List([]string{models.UploadBookStatusQueued, models.UploadBookStatusAdding})).
		Scan(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	for _, book := range books {
		if err := s.rollback(ctx, book, interruptedError); err != nil {
			logger.FromContext(ctx).Err(err).Error("failed to take back an uploaded book", logger.Data{"upload_book_id": book.ID})
		}
	}

	var files []*models.UploadFile
	err = s.db.NewSelect().Model(&files).
		Join("JOIN uploads AS u ON u.id = uf.upload_id").
		Where("u.status = ?", models.UploadStatusOpen).
		Where("uf.status IN (?)", bun.List([]string{models.UploadFileStatusWaiting, models.UploadFileStatusChecking})).
		Scan(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	for _, f := range files {
		switch f.Status {
		case models.UploadFileStatusChecking:
			id := f.ID
			s.background(func(ctx context.Context) { s.check(ctx, id) })
		case models.UploadFileStatusWaiting:
			// Arrived, but Shisho stopped before it heard.
			if received, started, err := s.received(f); err == nil && started && received == f.Size {
				if err := s.markArrived(ctx, f); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
