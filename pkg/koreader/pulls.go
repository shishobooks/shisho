package koreader

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/uptrace/bun"
)

// pullStore keeps each Device's latest pull of each document, which the
// pushes that follow make a Reading Session from.
type pullStore struct {
	db             *bun.DB
	readingService *reading.Service
}

// record notes that deviceID pulled document, the copy of fileID, at now,
// finding the position at percentage, or none when it's nil. It starts a new
// sitting.
func (s *pullStore) record(ctx context.Context, deviceID, document string, fileID int, percentage *float64, now time.Time) error {
	_, err := s.db.NewInsert().
		Model(&models.KOReaderPull{DeviceID: deviceID, Document: document, FileID: fileID, PulledAt: now, Percentage: percentage}).
		On("CONFLICT (device_id, document) DO UPDATE").
		Set("file_id = EXCLUDED.file_id").
		Set("pulled_at = EXCLUDED.pulled_at").
		Set("percentage = EXCLUDED.percentage").
		Set("paired_at = NULL").
		Set("session_id = NULL").
		Set("ended_at = NULL").
		Set("end_percentage = NULL").
		Set("extended_at = NULL").
		Set("previous_ended_at = NULL").
		Set("previous_end_percentage = NULL").
		Set("last_pull_at = NULL").
		Set("prior_pull_at = NULL").
		Exec(ctx)
	return errors.WithStack(err)
}

// sitting records userID's push of document from deviceID, at percentage at
// at, arriving now, as the end of the sitting its pull began so far: the
// first push after the pull records an estimated Reading Session, and each
// later one, as KOReader pushes every few pages, moves its end, for up to
// sessionWindow after the pull. A push with no pull of the document before
// it records nothing, and neither does one dated before the session's end.
func (s *pullStore) sitting(ctx context.Context, userID int, deviceID, document string, fileID int, at time.Time, percentage float64, now time.Time) error {
	pull, err := s.find(ctx, deviceID, document)
	if err != nil || pull == nil {
		return err
	}
	// A pull that a replay used up, or whose session was deleted, starts no
	// sitting.
	if pull.PairedAt != nil && pull.SessionID == nil {
		return nil
	}
	if pull.FileID != fileID || !at.After(pull.PulledAt) || at.Sub(pull.PulledAt) > sessionWindow {
		return nil
	}
	update := s.db.NewUpdate().Model((*models.KOReaderPull)(nil)).
		Where("device_id = ? AND document = ?", deviceID, document).
		Set("ended_at = ?", at).
		Set("end_percentage = ?", percentage)

	if pull.SessionID != nil {
		if pull.EndedAt != nil && !at.After(*pull.EndedAt) {
			return nil
		}
		if err := s.readingService.SetEstimatedSessionEnd(ctx, userID, *pull.SessionID, at, percentage); err != nil {
			return err
		}
		_, err = update.
			Set("extended_at = ?", now).
			Set("previous_ended_at = ?", pull.EndedAt).
			Set("previous_end_percentage = ?", pull.EndPercentage).
			Exec(ctx)
		return errors.WithStack(err)
	}

	start := percentage
	if pull.Percentage != nil {
		start = *pull.Percentage
	}
	id, err := s.readingService.RecordEstimatedSession(ctx, userID, fileID, models.ReadingSourceKOReader, reading.SessionInput{
		StartedAt: pull.PulledAt, EndedAt: at, StartPercentage: start, EndPercentage: percentage, DeviceID: &deviceID,
	})
	if err != nil {
		return err
	}
	_, err = update.Set("session_id = ?", id).Set("paired_at = ?", now).Exec(ctx)
	return errors.WithStack(err)
}

// replay handles a push of document from deviceID that came seconds after
// another, as KOReader sends what it queued offline: a replay is no sitting.
// It undoes what the replay's first push, which arrived before the rest
// showed it was one, did to a session since since: deleting one it started,
// and putting back the end of one it moved. And it uses up the pulls of the
// replay's documents, so a push hours later can't make a sitting of the time
// spent offline.
func (s *pullStore) replay(ctx context.Context, userID int, deviceID, document string, since, now time.Time) error {
	var touched []*models.KOReaderPull
	err := s.db.NewSelect().
		Model(&touched).
		Where("kp.device_id = ? AND kp.session_id IS NOT NULL", deviceID).
		Where("kp.paired_at >= ? OR kp.extended_at >= ?", since, since).
		Scan(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	for _, pull := range touched {
		switch {
		case !pull.PairedAt.Before(since):
			_, err = s.readingService.DeleteSession(ctx, userID, *pull.SessionID)
		case pull.PreviousEndedAt != nil && pull.PreviousEndPercentage != nil:
			err = s.readingService.SetEstimatedSessionEnd(ctx, userID, *pull.SessionID, *pull.PreviousEndedAt, *pull.PreviousEndPercentage)
		}
		if err != nil {
			return err
		}
	}
	_, err = s.db.NewUpdate().
		Model((*models.KOReaderPull)(nil)).
		Set("session_id = NULL").
		Set("paired_at = COALESCE(paired_at, ?)", now).
		Where("device_id = ?", deviceID).
		Where("document = ? OR (session_id IS NOT NULL AND (paired_at >= ? OR extended_at >= ?))", document, since, since).
		Exec(ctx)
	return errors.WithStack(err)
}

// betweenSyncs records userID's push of document, the copy of fileID, from
// deviceID at percentage, at at, for a Device whose sync pulls moments
// before it pushes, such as CrossPoint. The sitting it ends started at the
// Device's last push of the document, or when it opened the book again
// since (reopened), and is recorded as an estimated Reading Session under
// source when the place moved on, was still the one the Device left
// (ownPlace), and the sitting lasted at most syncGapWindow. A Device reads
// one book at a time, so the sitting starts no earlier than its last push of
// any other book, and needs shortestSyncGap left after that. A CrossInk that
// sent the document's stats since its last push, or a measured session over
// the sitting, measures its reading, which records the sitting instead
// (crossInkMeasured). Either way this push starts the next sitting, and only
// the push that moves the last one on records it, so a retried push can't
// count the same time twice.
func (s *pullStore) betweenSyncs(ctx context.Context, userID int, deviceID, source, document string, fileID int, at time.Time, percentage float64, ownPlace bool) error {
	previous, err := s.find(ctx, deviceID, document)
	if err != nil {
		return err
	}
	if previous == nil {
		return s.record(ctx, deviceID, document, fileID, &percentage, at)
	}
	moved, err := s.advance(ctx, previous, fileID, percentage, at)
	if err != nil || !moved {
		return err
	}
	if !ownPlace || previous.FileID != fileID || previous.Percentage == nil || percentage <= *previous.Percentage {
		return nil
	}
	start := previous.PulledAt
	if opened := reopened(previous, at); opened != nil && opened.After(start) {
		start = *opened
	}
	if at.Sub(start) > syncGapWindow {
		return nil
	}
	otherPush, err := s.lastOtherPush(ctx, deviceID, document)
	if err != nil {
		return err
	}
	if otherPush.After(start) {
		start = otherPush
	}
	if at.Sub(start) < shortestSyncGap {
		return nil
	}
	// A CrossInk measuring its reading sends the sitting's sessions, which
	// an estimate would count again, even where a clock that's off keeps
	// them from overlapping it.
	if source == models.ReadingSourceCrossInk {
		measured, err := crossInkMeasured(ctx, s.db, deviceID, document, fileID, previous.PulledAt, start, at)
		if err != nil || measured {
			return err
		}
	}
	_, err = s.readingService.RecordEstimatedSession(ctx, userID, fileID, source, reading.SessionInput{
		StartedAt: start, EndedAt: at, StartPercentage: *previous.Percentage, EndPercentage: percentage, DeviceID: &deviceID,
	})
	if err != nil {
		// Put the last push back, so the next push can still record the
		// sitting.
		if restoreErr := s.restore(ctx, previous, at); restoreErr != nil {
			return errors.Wrapf(err, "and putting back the last push: %v", restoreErr)
		}
		return err
	}
	return nil
}

// reopened is when the Device last synced document without pushing after
// pull, the sync's push at at, which is when it opened the book again: its
// latest pull since its last push, unless that is this sync's own, moments
// before at, and then the one before.
func reopened(pull *models.KOReaderPull, at time.Time) *time.Time {
	if pull.LastPullAt != nil && at.Sub(*pull.LastPullAt) >= shortestSyncGap {
		return pull.LastPullAt
	}
	return pull.PriorPullAt
}

// advance moves previous, a Device's last push of a document, to this one of
// fileID at percentage at at, reporting false when another request moved it
// first.
func (s *pullStore) advance(ctx context.Context, previous *models.KOReaderPull, fileID int, percentage float64, at time.Time) (bool, error) {
	result, err := s.db.NewUpdate().Model((*models.KOReaderPull)(nil)).
		Set("file_id = ?", fileID).
		Set("pulled_at = ?", at).
		Set("percentage = ?", percentage).
		Set("last_pull_at = NULL").
		Set("prior_pull_at = NULL").
		Where("device_id = ? AND document = ?", previous.DeviceID, previous.Document).
		Where("pulled_at = ?", previous.PulledAt).
		Exec(ctx)
	if err != nil {
		return false, errors.WithStack(err)
	}
	rows, err := result.RowsAffected()
	return rows > 0, errors.WithStack(err)
}

// restore puts previous back in place of the push, dated at, that advance moved
// it to.
func (s *pullStore) restore(ctx context.Context, previous *models.KOReaderPull, at time.Time) error {
	_, err := s.db.NewUpdate().Model((*models.KOReaderPull)(nil)).
		Set("file_id = ?", previous.FileID).
		Set("pulled_at = ?", previous.PulledAt).
		Set("percentage = ?", previous.Percentage).
		Set("last_pull_at = ?", previous.LastPullAt).
		Set("prior_pull_at = ?", previous.PriorPullAt).
		Where("device_id = ? AND document = ?", previous.DeviceID, previous.Document).
		Where("pulled_at = ?", at).
		Exec(ctx)
	return errors.WithStack(err)
}

// notePull notes a pull of document, the copy of fileID, from deviceID at
// now, for a Device whose sync pulls before it pushes. A sync that finds the
// place unchanged uploads nothing, as opening a book and syncing does, so a
// pull with no push after it says when the Device opened the book again.
// Until a push shows which, the latest two are kept. A document the Device
// never pushed has nothing to start from, so its pull notes nothing.
func (s *pullStore) notePull(ctx context.Context, deviceID, document string, fileID int, now time.Time) error {
	_, err := s.db.NewUpdate().Model((*models.KOReaderPull)(nil)).
		Set("prior_pull_at = last_pull_at").
		Set("last_pull_at = ?", now).
		Where("device_id = ? AND document = ? AND file_id = ?", deviceID, document, fileID).
		Exec(ctx)
	return errors.WithStack(err)
}

// lastOtherPush is when deviceID last pushed a document other than
// document, or the zero time when it hasn't.
func (s *pullStore) lastOtherPush(ctx context.Context, deviceID, document string) (time.Time, error) {
	pull := &models.KOReaderPull{}
	err := s.db.NewSelect().Model(pull).Column("kp.pulled_at").
		Where("kp.device_id = ? AND kp.document != ?", deviceID, document).
		OrderExpr("kp.pulled_at DESC").Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	return pull.PulledAt, errors.WithStack(err)
}

func (s *pullStore) find(ctx context.Context, deviceID, document string) (*models.KOReaderPull, error) {
	pull := &models.KOReaderPull{}
	err := s.db.NewSelect().Model(pull).Where("kp.device_id = ? AND kp.document = ?", deviceID, document).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return pull, errors.WithStack(err)
}
