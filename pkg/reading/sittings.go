package reading

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// RecordSessionPiece takes in piece, a session userID's CrossInk Device
// measured in fileID, and reports whether it's kept. CrossInk starts a new
// session whenever more than a moment passes between the pages it counts,
// such as on opening a menu, so one sitting arrives in pieces. Pieces from
// the Device in the File with no more than SessionGap between them make one
// measured Reading Session, as the KOReader plugin's page rows do, whatever
// order they arrive in: it spans them, counts each one's seconds once, goes
// from where the first began to where the last ended, and is placed as one
// session of that span would be. A piece joins the sessions it's near, and
// one near a sitting the user deleted is the rest of that sitting, so it's
// deleted too. The sitting replaces the estimates the Device recorded in
// the File that it overlaps, which estimated the same time.
//
// The piece's id names it on the Device, so a retry changes nothing, a
// later checkpoint with more time adds that time, and one in a deleted
// sitting stays deleted but still reaches as far as the sitting went. A
// checkpoint counts only in the File the piece began in.
func (svc *Service) RecordSessionPiece(ctx context.Context, userID, fileID int, piece *models.CrossInkSession) (bool, error) {
	kept := true
	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		var stored struct {
			ReadingSessionID *int   `bun:"reading_session_id"`
			FileID           *int   `bun:"file_id"`
			Document         string `bun:"document"`
			Seconds          int    `bun:"seconds"`
		}
		err := tx.NewSelect().Model((*models.CrossInkSession)(nil)).
			ColumnExpr("cis.reading_session_id, cis.document, cis.seconds, rs.file_id").
			Join("LEFT JOIN reading_sessions AS rs ON rs.id = cis.reading_session_id").
			Where("cis.device_id = ? AND cis.session_id = ?", piece.DeviceID, piece.SessionID).
			Scan(ctx, &stored)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return svc.addPiece(ctx, tx, userID, fileID, piece)
		case err != nil:
			return errors.WithStack(err)
		case stored.ReadingSessionID != nil && (stored.FileID == nil || *stored.FileID != fileID):
			kept = false
			return nil
		case piece.Seconds <= stored.Seconds, stored.ReadingSessionID == nil && stored.Document != piece.Document:
			return nil
		}
		piece.ReadingSessionID = stored.ReadingSessionID
		_, err = tx.NewUpdate().Model(piece).
			Column("started_at", "ended_at", "seconds", "start_percentage", "end_percentage").
			WherePK().
			Exec(ctx)
		if err != nil || stored.ReadingSessionID == nil {
			return errors.WithStack(err)
		}
		return measureSitting(ctx, tx, userID, piece.DeviceID, fileID, *stored.ReadingSessionID)
	})
	if errors.Is(err, ErrFileNotFound) {
		return false, nil
	}
	return kept && err == nil, err
}

// addPiece stores piece, new from its Device, in fileID: as part of a
// deleted sitting when it's near one, or of the Reading Sessions it's near,
// or as a new one.
func (svc *Service) addPiece(ctx context.Context, tx bun.Tx, userID, fileID int, piece *models.CrossInkSession) error {
	deleted, err := tx.NewSelect().Model((*models.CrossInkSession)(nil)).
		Where("cis.device_id = ? AND cis.document = ? AND cis.reading_session_id IS NULL", piece.DeviceID, piece.Document).
		Where("cis.started_at <= ? AND cis.ended_at >= ?", piece.EndedAt.Add(SessionGap), piece.StartedAt.Add(-SessionGap)).
		Exists(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if deleted {
		_, err := tx.NewInsert().Model(piece).Exec(ctx)
		return errors.WithStack(err)
	}

	near, err := sittingsNear(ctx, tx, userID, piece.DeviceID, fileID, piece.StartedAt, piece.EndedAt, nil)
	if err != nil {
		return err
	}
	var sessionID int
	if len(near) > 0 {
		sessionID = near[0]
	} else {
		var bookID int
		err := tx.NewSelect().Model((*models.File)(nil)).Column("f.book_id").Where("f.id = ?", fileID).Scan(ctx, &bookID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrFileNotFound
		}
		if err != nil {
			return errors.WithStack(err)
		}
		underway, err := retrieveUnderway(ctx, tx, userID, bookID)
		if err != nil {
			return err
		}
		deviceID := piece.DeviceID
		seconds := piece.Seconds
		sessionID, err = insertSession(ctx, tx, userID, fileID, models.ReadingSourceCrossInk, SessionInput{
			StartedAt:       piece.StartedAt,
			EndedAt:         piece.EndedAt,
			StartPercentage: piece.StartPercentage,
			EndPercentage:   piece.EndPercentage,
			Measured:        true,
			DeviceID:        &deviceID,
			Duration:        &seconds,
		}, underway, svc.now())
		if err != nil {
			return err
		}
	}
	piece.ReadingSessionID = &sessionID
	if _, err := tx.NewInsert().Model(piece).Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	return measureSitting(ctx, tx, userID, piece.DeviceID, fileID, sessionID)
}

// measureSitting makes sessionID the whole of its sitting, first joining
// to it the measured CrossInk sessions from deviceID in fileID near its
// pieces, and the ones near those, whose pieces move to it.
func measureSitting(ctx context.Context, tx bun.Tx, userID int, deviceID string, fileID, sessionID int) error {
	var others []int
	for {
		var pieces []*models.CrossInkSession
		err := tx.NewSelect().Model(&pieces).
			Where("cis.reading_session_id = ?", sessionID).
			OrderExpr("cis.started_at ASC, cis.session_id ASC").
			Scan(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		if len(pieces) == 0 {
			return nil
		}
		start, end := pieces[0].StartedAt, pieces[0].EndedAt
		for _, piece := range pieces {
			if piece.EndedAt.After(end) {
				end = piece.EndedAt
			}
		}
		near, err := sittingsNear(ctx, tx, userID, deviceID, fileID, start, end, append([]int{sessionID}, others...))
		if err != nil {
			return err
		}
		if len(near) == 0 {
			return joinSitting(ctx, tx, userID, fileID, sessionID, others, pieces)
		}
		// Moved first, so deleting their sessions doesn't leave the pieces
		// looking deleted.
		_, err = tx.NewUpdate().Model((*models.CrossInkSession)(nil)).
			Set("reading_session_id = ?", sessionID).
			Where("reading_session_id IN (?)", bun.List(near)).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		others = append(others, near...)
	}
}

// joinSitting makes userID's Reading Session sessionID span pieces, all of
// its sitting's, earliest first, and deletes others, the sessions whose
// pieces moved to it. It keeps its Read-through, or takes the first of
// theirs, or, with none, is placed as a session of the sitting's span would
// be, or by the start of any of its pieces, so pieces arriving in any order
// place it the same way.
func joinSitting(ctx context.Context, tx bun.Tx, userID, fileID, sessionID int, others []int, pieces []*models.CrossInkSession) error {
	session := &models.ReadingSession{}
	err := tx.NewSelect().Model(session).Where("rs.id = ? AND rs.user_id = ?", sessionID, userID).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return errors.WithStack(err)
	}
	if len(others) > 0 {
		var joined []*models.ReadingSession
		err := tx.NewSelect().Model(&joined).
			Where("rs.id IN (?) AND rs.user_id = ?", bun.List(others), userID).
			OrderExpr("rs.started_at ASC, rs.id ASC").
			Scan(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		for _, other := range joined {
			if session.ReadThroughID == nil {
				session.ReadThroughID = other.ReadThroughID
			}
		}
		_, err = tx.NewDelete().Model((*models.ReadingSession)(nil)).
			Where("id IN (?) AND user_id = ?", bun.List(others), userID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
	}

	last := pieces[0]
	seconds := 0
	for _, piece := range pieces {
		if !piece.EndedAt.Before(last.EndedAt) {
			last = piece
		}
		seconds += piece.Seconds
	}
	session.StartedAt, session.EndedAt = pieces[0].StartedAt, last.EndedAt
	session.StartPercentage, session.EndPercentage = pieces[0].StartPercentage, last.EndPercentage
	// Pieces don't overlap, unless a clock correction moved one onto
	// another, so the span is the most they can have counted.
	session.Duration = min(seconds, int(session.EndedAt.Sub(session.StartedAt).Round(time.Second)/time.Second))
	if session.ReadThroughID == nil {
		if session.ReadThroughID, err = sittingReadThrough(ctx, tx, userID, fileID, session, pieces); err != nil {
			return err
		}
	}
	_, err = tx.NewUpdate().Model(session).
		Column("started_at", "ended_at", "duration", "start_percentage", "end_percentage", "read_through_id").
		WherePK().
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if session.SourceDeviceID != nil {
		return replaceEstimates(ctx, tx, userID, *session.SourceDeviceID, fileID, session)
	}
	return nil
}

// sittingReadThrough is the Read-through session, a sitting of pieces, goes
// on: the one a session of its span would (spanReadThrough), or the first
// one a piece's start would put it on, or nil.
func sittingReadThrough(ctx context.Context, tx bun.Tx, userID, fileID int, session *models.ReadingSession, pieces []*models.CrossInkSession) (*int, error) {
	var bookID int
	err := tx.NewSelect().Model((*models.File)(nil)).Column("f.book_id").Where("f.id = ?", fileID).Scan(ctx, &bookID)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	underway, err := retrieveUnderway(ctx, tx, userID, bookID)
	if err != nil {
		return nil, err
	}
	starts := []time.Time{session.StartedAt}
	for _, piece := range pieces[1:] {
		starts = append(starts, piece.StartedAt)
	}
	for _, start := range slices.Compact(starts) {
		rt, err := spanReadThrough(ctx, tx, userID, fileID, bookID, start, session.EndedAt, underway)
		if err != nil || rt != nil {
			return rt, err
		}
	}
	return nil, nil
}

// sittingsNear is the ids of userID's measured CrossInk Reading Sessions
// from deviceID in fileID, other than except's, with no more than
// SessionGap between them and the span from start to end, earliest first.
func sittingsNear(ctx context.Context, tx bun.Tx, userID int, deviceID string, fileID int, start, end time.Time, except []int) ([]int, error) {
	var ids []int
	q := tx.NewSelect().Model((*models.ReadingSession)(nil)).
		Column("rs.id").
		Where("rs.user_id = ? AND rs.source_device_id = ? AND rs.file_id = ?", userID, deviceID, fileID).
		Where("rs.measured AND rs.source = ?", models.ReadingSourceCrossInk).
		Where("rs.started_at <= ? AND rs.ended_at >= ?", end.Add(SessionGap), start.Add(-SessionGap)).
		OrderExpr("rs.started_at ASC, rs.id ASC")
	if len(except) > 0 {
		q = q.Where("rs.id NOT IN (?)", bun.List(except))
	}
	err := q.Scan(ctx, &ids)
	return ids, errors.WithStack(err)
}
