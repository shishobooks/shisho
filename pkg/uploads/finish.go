package uploads

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// End ends the user's open Upload. Finishing (discard false) needs nothing
// left to arrive or add; discarding drops whatever is still in the review.
// Neither can while Books are being added, and both keep the Books added.
func (s *Service) End(ctx context.Context, user *models.User, at ChangePayload, discard bool) error {
	s.ensureRecovered(ctx)
	upload, err := s.openUpload(ctx, s.db, user.ID)
	if err != nil {
		return err
	}
	unlock := s.lock(upload.ID)
	defer unlock()
	// Read again under the lock, which a change may have held.
	upload, err = s.openUpload(ctx, s.db, user.ID)
	if err != nil {
		return err
	}
	if upload.ID != at.UploadID || upload.Revision != at.Revision {
		return ErrStale
	}
	if _, adding := s.adding.Load(upload.ID); adding {
		return ErrAdding
	}
	if !discard {
		pending, err := s.hasPending(ctx, upload)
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
		// The record names the File and Track each file became.
		if _, err := tx.NewDelete().Model((*models.UploadAudiobook)(nil)).
			Where("upload_id = ?", upload.ID).
			Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		// What was found for Books never added isn't part of the record.
		if _, err := tx.NewDelete().Model((*models.UploadMatch)(nil)).
			Where("upload_id = ?", upload.ID).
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
	s.startFilling(upload.ID)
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
	s.clearUnheld(ctx)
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
		Where("uf.status IN (?)", bun.List([]string{models.UploadFileStatusWaiting, models.UploadFileStatusChecking, models.UploadFileStatusConverting})).
		Scan(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	converting := map[int][]int{}
	for _, f := range files {
		switch f.Status {
		case models.UploadFileStatusConverting:
			if f.UploadBookID != nil {
				converting[f.UploadID] = append(converting[f.UploadID], *f.UploadBookID)
			}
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
	// Converting when Shisho stopped: converted again.
	for uploadID, bookIDs := range converting {
		upload := &models.Upload{ID: uploadID}
		if err := s.db.NewSelect().Model(upload).WherePK().Scan(ctx); err != nil {
			return errors.WithStack(err)
		}
		if err := s.reconvert(ctx, upload, bookIDs); err != nil {
			return err
		}
	}
	// Files that waited for their folder's Book, when Shisho stopped before
	// the adder placed them.
	var waiting []int
	err = s.db.NewSelect().Model((*models.UploadFile)(nil)).
		Join("JOIN uploads AS u ON u.id = uf.upload_id").
		Where("u.status = ?", models.UploadStatusOpen).
		Where("uf.status = ?", models.UploadFileStatusReady).
		Where("uf.upload_book_id IS NULL").
		Distinct().Column("uf.upload_id").
		Scan(ctx, &waiting)
	if err != nil {
		return errors.WithStack(err)
	}
	for _, uploadID := range waiting {
		// Read under the lock, so the event names its owner even when a
		// file checked meanwhile placed the rest.
		upload := &models.Upload{ID: uploadID}
		unlock := s.lock(uploadID)
		err := s.db.NewSelect().Model(upload).WherePK().Scan(ctx)
		var convert []int
		if err == nil {
			convert, err = s.placeWaiting(ctx, upload)
		}
		unlock()
		if err != nil {
			// The rest are still recovered.
			logger.FromContext(ctx).Err(err).Error("failed to place uploaded files that waited for their book", logger.Data{"upload_id": uploadID})
			continue
		}
		s.publish(upload)
		if err := s.reconvert(ctx, upload, convert); err != nil {
			logger.FromContext(ctx).Err(err).Error("failed to convert uploaded files that waited for their book", logger.Data{"upload_id": uploadID})
		}
	}
	if err := s.recoverSearches(ctx); err != nil {
		return err
	}
	return s.recoverFilling(ctx)
}

// recoverSearches searches again for the matches Shisho was searching for
// when it stopped.
func (s *Service) recoverSearches(ctx context.Context) error {
	var searching []int
	err := s.db.NewSelect().Model((*models.UploadMatch)(nil)).
		Join("JOIN uploads AS u ON u.id = uma.upload_id").
		Where("u.status = ?", models.UploadStatusOpen).
		Where("uma.status = ?", models.UploadMatchStatusSearching).
		Distinct().Column("uma.upload_id").
		Scan(ctx, &searching)
	if err != nil {
		return errors.WithStack(err)
	}
	for _, uploadID := range searching {
		unlock := s.lock(uploadID)
		s.startSearching(uploadID)
		unlock()
	}
	return nil
}

// clearUnheld deletes files Shisho made in upload_dir for files no Upload
// lists anymore, as when Shisho stopped between ending an Upload and
// deleting what it held. A file is deleted only beside the record of its
// transfer, which names it, so nothing Shisho didn't make is touched.
func (s *Service) clearUnheld(ctx context.Context) {
	log := logger.FromContext(ctx)
	if reason, err := s.DisabledReason(ctx); err != nil || reason != nil {
		// upload_dir may hold files Shisho didn't make.
		return
	}
	// Listed before the rows are read: a file's row is written before the
	// file, so a file listed here whose row is missing has no Upload.
	entries, err := os.ReadDir(s.dir())
	if err != nil {
		if !os.IsNotExist(err) {
			log.Warn("failed to list upload_dir", logger.Data{"error": err.Error()})
		}
		return
	}
	var rows []struct {
		StorageID          string  `bun:"storage_id"`
		ConvertedStorageID *string `bun:"converted_storage_id"`
	}
	err = s.db.NewSelect().Model((*models.UploadFile)(nil)).Column("storage_id", "converted_storage_id").Scan(ctx, &rows)
	if err != nil {
		log.Warn("failed to list uploaded files", logger.Data{"error": err.Error()})
		return
	}
	held := make(map[string]bool, len(rows))
	for _, row := range rows {
		held[row.StorageID] = true
		if row.ConvertedStorageID != nil {
			held[*row.ConvertedStorageID] = true
		}
	}
	for _, e := range entries {
		id, isInfo := strings.CutSuffix(e.Name(), ".info")
		if e.IsDir() || !isInfo || !storageIDPattern.MatchString(id) || held[id] {
			continue
		}
		infoPath := filepath.Join(s.dir(), e.Name())
		raw, err := os.ReadFile(infoPath)
		if err != nil {
			continue
		}
		var info struct{ ID string }
		if json.Unmarshal(raw, &info) != nil || info.ID != id {
			continue
		}
		// The file before its record, so a file is never left without one.
		for _, path := range []string{filepath.Join(s.dir(), id), infoPath} {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				log.Warn("failed to delete an uploaded file", logger.Data{"path": path, "error": err.Error()})
			}
		}
	}
}
