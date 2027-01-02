package reading

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// DeviceStatus is a Reading Status a device's own reader set on purpose, as
// KOReader's finished, On hold, and reading are (ADR 0016), dated by the day
// it was set.
type DeviceStatus struct {
	UserID int
	// FileID is the File the device holds a copy of.
	FileID int
	// Status is ReadingStatusRead, ReadingStatusPaused, or
	// ReadingStatusCurrentlyReading.
	Status string
	// Day is when the device set it, in the user's time zone.
	Day string
}

// SetDeviceStatus applies a status a device set on purpose:
//
//   - Read finishes the Read-through underway, ending on Day, or records a
//     finished one ending on Day when none is underway
//   - Paused pauses the Read-through underway, or starts one on Day and
//     pauses it
//   - Currently Reading resumes the Read-through underway, or starts one on
//     Day, which is a reread when the Book was read before
//
// Reading Sessions on no Read-through are then placed again by their time,
// since sessions a device sent before the status may now belong to the
// Read-through it started or finished. A supplement isn't the Book, and a
// Reference Book's status changes only by the user's choice (ADR 0028), so
// for either it changes nothing. The caller decides whether the status is
// new: a Read with nothing underway records another finished Read-through.
func (svc *Service) SetDeviceStatus(ctx context.Context, s DeviceStatus) error {
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		now := svc.now()
		bookID, err := statusBook(ctx, tx, s.UserID, s.FileID)
		if err != nil || bookID == 0 {
			return err
		}
		underway, err := retrieveUnderway(ctx, tx, s.UserID, bookID)
		if err != nil {
			return err
		}

		switch s.Status {
		case models.ReadingStatusRead:
			if underway == nil {
				if _, err := insertFinishedReadThrough(ctx, tx, s.UserID, bookID, s.Day, now, now); err != nil {
					return err
				}
				break
			}
			endDay := s.Day
			// Days are YYYY-MM-DD, so they compare as strings.
			if underway.BeginDay != nil && endDay < *underway.BeginDay {
				endDay = *underway.BeginDay
			}
			if err := finishReadThrough(ctx, tx, s.UserID, bookID, underway, endDay, now); err != nil {
				return err
			}
		case models.ReadingStatusPaused, models.ReadingStatusCurrentlyReading:
			paused := s.Status == models.ReadingStatusPaused
			if underway == nil {
				// The device's copy keeps its place: it's where the device is.
				underway, err = startReadThrough(ctx, tx, s.UserID, bookID, s.Day, now, now, s.FileID)
				if err != nil {
					return err
				}
			}
			if underway.Paused != paused {
				underway.Paused = paused
				underway.UpdatedAt = now
				underway.StateChangedAt = &now
				if _, err := tx.NewUpdate().Model(underway).Column("paused", "updated_at", "state_changed_at").WherePK().Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
			}
		default:
			return errors.Errorf("unknown device status %q", s.Status)
		}
		return placeBookSessions(ctx, tx, s.UserID, bookID)
	})
}

// DeviceFinish is a finish a device's reader recorded with no position to
// go with it, as CrossInk's Mark as Finished is, dated by the calendar day
// the reader gave it.
type DeviceFinish struct {
	UserID int
	// FileID is the File the device holds a copy of.
	FileID int
	// Day is the day the reader dated the finish, YYYY-MM-DD.
	Day string
	// After, when known, is the earliest the reader can have recorded the
	// finish, such as when Shisho last saw the book not finished on it.
	After time.Time
	// Claim, when set, runs first in FinishUnderway's transaction.
	Claim func(ctx context.Context, tx bun.Tx) error
}

// FinishUnderway finishes the Read-through underway in the Book of f's
// File, ending on f.Day. It never makes a Read-through: with nothing
// underway, it only makes an automatic finish of the Book one the reader
// chose (keepFinishedBy), and with one that began more than a day after
// f.Day, which is a reread started since the reader's finish, it changes
// nothing. One that began the day after ends on its begin day, since the
// reader's day can be a time zone ahead of or behind the user's. Nor does
// it change anything once the user paused or resumed what's underway more
// than a day after f.Day, a later choice, or once another Read-through of
// the Book ended on f.Day or later, and not before f.After (endedSince):
// the user finished it since, elsewhere, and what's underway is a reread.
// It moves no Reading Position. A supplement or a Reference Book changes
// nothing either, as for SetDeviceStatus.
func (svc *Service) FinishUnderway(ctx context.Context, f DeviceFinish) error {
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		if f.Claim != nil {
			if err := f.Claim(ctx, tx); err != nil {
				return err
			}
		}
		bookID, err := statusBook(ctx, tx, f.UserID, f.FileID)
		if err != nil || bookID == 0 {
			return err
		}
		underway, err := retrieveUnderway(ctx, tx, f.UserID, bookID)
		if err != nil {
			return err
		}
		if underway == nil {
			return keepFinishedBy(ctx, tx, f.UserID, f.FileID, f.Day)
		}
		endDay := f.Day
		// Days are YYYY-MM-DD, so they compare as strings.
		if underway.BeginDay != nil && endDay < *underway.BeginDay {
			day, err := time.Parse(time.DateOnly, f.Day)
			if err != nil {
				return errors.WithStack(err)
			}
			if day.AddDate(0, 0, 1).Format(time.DateOnly) != *underway.BeginDay {
				return nil
			}
			endDay = *underway.BeginDay
		}
		if underway.StateChangedAt != nil {
			loc, err := userLocation(ctx, tx, f.UserID)
			if err != nil {
				return err
			}
			day, err := time.ParseInLocation(time.DateOnly, f.Day, loc)
			if err != nil {
				return errors.WithStack(err)
			}
			if !underway.StateChangedAt.Before(day.AddDate(0, 0, 2)) {
				return nil
			}
		}
		endedSince, err := endedSince(ctx, tx, f.UserID, bookID, underway.ID, f.Day, f.After)
		if err != nil || endedSince {
			return err
		}
		if err := finishReadThrough(ctx, tx, f.UserID, bookID, underway, endDay, svc.now()); err != nil {
			return err
		}
		return placeBookSessions(ctx, tx, f.UserID, bookID)
	})
}

// DeviceUnfinish is a device's reader taking back a finish it recorded, as
// CrossInk's Mark as Unfinished does, on Day, in the user's time zone.
type DeviceUnfinish struct {
	UserID int
	// FileID is the File the device holds a copy of.
	FileID int
	// Day is when Shisho heard of it, YYYY-MM-DD.
	Day string
	// Claim, when set, runs first in Unfinish's transaction.
	Claim func(ctx context.Context, tx bun.Tx) error
}

// Unfinish makes the Book of u's File a reread starting on u.Day when it's
// Read, as a device's reading status does for a Book finished before
// (SetDeviceStatus), leaving the finished Read-through in the history. A
// Book with any other status has no finish to take back, so it changes
// nothing, and nor does it for a supplement or a Reference Book.
func (svc *Service) Unfinish(ctx context.Context, u DeviceUnfinish) error {
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		if u.Claim != nil {
			if err := u.Claim(ctx, tx); err != nil {
				return err
			}
		}
		bookID, err := statusBook(ctx, tx, u.UserID, u.FileID)
		if err != nil || bookID == 0 {
			return err
		}
		var status sql.NullString
		err = tx.NewRaw("SELECT "+StatusExpr(u.UserID, strconv.Itoa(bookID))).Scan(ctx, &status)
		if err != nil {
			return errors.WithStack(err)
		}
		if status.String != models.ReadingStatusRead {
			return nil
		}
		now := svc.now()
		// The device's copy keeps its place: it's where the device is.
		if _, err := startReadThrough(ctx, tx, u.UserID, bookID, u.Day, now, now, u.FileID); err != nil {
			return err
		}
		return placeBookSessions(ctx, tx, u.UserID, bookID)
	})
}

// endedSince reports whether a Read-through of userID's bookID other than
// exceptID ended on day or later, by its end day or by when it ended, in the
// user's time zone: finishing by hand dates the end by the last activity,
// which can be days before the user chose it. One that ended before after,
// when after is set, ended before the finish it's compared with.
func endedSince(ctx context.Context, tx bun.Tx, userID, bookID, exceptID int, day string, after time.Time) (bool, error) {
	loc, err := userLocation(ctx, tx, userID)
	if err != nil {
		return false, err
	}
	start, err := time.ParseInLocation(time.DateOnly, day, loc)
	if err != nil {
		return false, errors.WithStack(err)
	}
	q := tx.NewSelect().Model((*models.ReadThrough)(nil)).
		Where("rt.user_id = ? AND rt.book_id = ? AND rt.id != ? AND rt.outcome != ?", userID, bookID, exceptID, models.ReadThroughOutcomeUnderway).
		Where("rt.end_day >= ? OR rt.state_changed_at >= ?", day, start.UTC())
	if !after.IsZero() {
		q = q.Where("rt.state_changed_at IS NULL OR rt.state_changed_at >= ?", after.UTC())
	}
	ended, err := q.Exists(ctx)
	return ended, errors.WithStack(err)
}

// finishReadThrough finishes underway, userID's Read-through of bookID,
// ending on endDay.
func finishReadThrough(ctx context.Context, tx bun.Tx, userID, bookID int, underway *models.ReadThrough, endDay string, now time.Time) error {
	underway.Outcome = models.ReadThroughOutcomeFinished
	underway.Paused = false
	underway.EndDay = &endDay
	underway.UpdatedAt = now
	underway.StateChangedAt = &now
	_, err := tx.NewUpdate().Model(underway).Column("outcome", "paused", "end_day", "updated_at", "state_changed_at").WherePK().Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	return leaveToRead(ctx, tx, userID, bookID, now)
}

// statusBook is the Book a device's status for its copy of fileID is about,
// or 0 when the status changes nothing: for a supplement, which isn't the
// Book, or a Book userID marked Reference, whose status only their own choice
// changes.
func statusBook(ctx context.Context, tx bun.Tx, userID, fileID int) (int, error) {
	file := &models.File{}
	err := tx.NewSelect().Model(file).Column("f.book_id", "f.file_role").Where("f.id = ?", fileID).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrFileNotFound
	}
	if err != nil {
		return 0, errors.WithStack(err)
	}
	if file.FileRole == models.FileRoleSupplement {
		return 0, nil
	}
	reference, err := isReference(ctx, tx, userID, file.BookID)
	if err != nil || reference {
		return 0, err
	}
	return file.BookID, nil
}

// placeBookSessions places each of userID's Reading Sessions of bookID that
// are on no Read-through by its time, or its day when it knows only that, on
// the Read-through underway then.
func placeBookSessions(ctx context.Context, tx bun.Tx, userID, bookID int) error {
	return placeSessions(ctx, tx, userID, bookID, func(q *bun.SelectQuery) *bun.SelectQuery {
		return q.Where("rs.file_id IN (SELECT id FROM files WHERE book_id = ?)", bookID)
	}, nil)
}

// placeDeviceSessions is placeBookSessions for only the sessions deviceID
// sent in fileID, a File of bookID, once an update made at `at` started rt. A
// session the update came during, or within sessionTrail after, goes on rt
// even when it began the day before, as insertSession places one arriving
// after the update. So does a session that began the day before rt and
// ended on the day rt began, such as a CrossInk sitting across midnight,
// which joinSitting places by its pieces' days.
func placeDeviceSessions(ctx context.Context, tx bun.Tx, userID, bookID, fileID int, deviceID string, rt *models.ReadThrough, at time.Time) error {
	loc, err := userLocation(ctx, tx, userID)
	if err != nil {
		return err
	}
	return placeSessions(ctx, tx, userID, bookID, func(q *bun.SelectQuery) *bun.SelectQuery {
		return q.Where("rs.file_id = ? AND rs.source_device_id = ?", fileID, deviceID)
	}, func(session *models.ReadingSession) *models.ReadThrough {
		if session.Day != nil {
			return nil
		}
		if !at.Before(session.StartedAt) && !at.After(session.EndedAt.Add(sessionTrail)) {
			return rt
		}
		if rt.BeginDay != nil && session.EndedAt.In(loc).Format(time.DateOnly) == *rt.BeginDay {
			return rt
		}
		return nil
	})
}

// placeSessions places userID's Reading Sessions of bookID that are on no
// Read-through and that which picks out, by placeBookSessions' rule, or by
// during when it gives a Read-through.
func placeSessions(ctx context.Context, tx bun.Tx, userID, bookID int, which func(*bun.SelectQuery) *bun.SelectQuery, during func(*models.ReadingSession) *models.ReadThrough) error {
	var sessions []*models.ReadingSession
	err := which(tx.NewSelect().
		Model(&sessions).
		Where("rs.user_id = ? AND rs.read_through_id IS NULL", userID)).
		Scan(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	for _, session := range sessions {
		var rt *models.ReadThrough
		if during != nil {
			rt = during(session)
		}
		if rt == nil {
			rt, err = sessionReadThrough(ctx, tx, userID, bookID, session)
			if err != nil {
				return err
			}
		}
		if rt == nil {
			continue
		}
		session.ReadThroughID = &rt.ID
		if _, err := tx.NewUpdate().Model(session).Column("read_through_id").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
}

// ChangedSince returns userID's Books whose Read-throughs, Rating, or
// explicit status choice changed after since. A deleted Read-through leaves
// nothing to find, but marking Reference, which deletes one, is a choice.
func (svc *Service) ChangedSince(ctx context.Context, userID int, since time.Time) ([]int, error) {
	var bookIDs []int
	err := svc.db.NewSelect().
		ColumnExpr("rt.book_id").
		TableExpr("read_throughs AS rt").
		Where("rt.user_id = ? AND rt.book_id IS NOT NULL AND rt.updated_at > ?", userID, since).
		Union(svc.db.NewSelect().
			ColumnExpr("ub.book_id").
			TableExpr("user_books AS ub").
			// The Shisho app's late changes stamp the rating and choice with
			// when they happened, so updated_at, the server's clock, finds
			// them.
			Where("ub.user_id = ? AND (ub.rating_updated_at > ? OR ub.status_chosen_at > ? OR ub.updated_at > ?)", userID, since, since, since)).
		Scan(ctx, &bookIDs)
	return bookIDs, errors.WithStack(err)
}

// Location is userID's time zone, which their days are in, or UTC when they
// have none.
func (svc *Service) Location(ctx context.Context, userID int) (*time.Location, error) {
	return userLocation(ctx, svc.db, userID)
}

// KeepFinished makes a finish of the Book fileID belongs to that a position
// update made automatically one the reader chose, as when a device reports
// it finished after reaching the end, so going back no longer undoes it.
func (svc *Service) KeepFinished(ctx context.Context, userID, fileID int) error {
	return keepFinished(ctx, svc.db, userID, fileID)
}

// keepFinished is KeepFinished in db.
func keepFinished(ctx context.Context, db bun.IDB, userID, fileID int) error {
	_, err := keepFinishedQuery(db, userID, fileID).Exec(ctx)
	return errors.WithStack(err)
}

// keepFinishedBy is keepFinished in tx for a reader's finish dated day,
// YYYY-MM-DD: only a finish that ended by the day after, since the reader's
// day can be a time zone ahead of the user's. One that ended later came
// after the reader's, which says nothing of it.
func keepFinishedBy(ctx context.Context, tx bun.Tx, userID, fileID int, day string) error {
	parsed, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return errors.WithStack(err)
	}
	_, err = keepFinishedQuery(tx, userID, fileID).
		Where("read_through_id IN (SELECT id FROM read_throughs WHERE end_day <= ?)", parsed.AddDate(0, 0, 1).Format(time.DateOnly)).
		Exec(ctx)
	return errors.WithStack(err)
}

// keepFinishedQuery clears the automatic finishes of the Book fileID belongs to.
func keepFinishedQuery(db bun.IDB, userID, fileID int) *bun.UpdateQuery {
	return db.NewUpdate().
		Model((*models.ReadingPositionUpdate)(nil)).
		Set("auto_finished = FALSE").
		Where("user_id = ? AND auto_finished", userID).
		Where("file_id IN (SELECT id FROM files WHERE book_id = (SELECT book_id FROM files WHERE id = ?))", fileID)
}
