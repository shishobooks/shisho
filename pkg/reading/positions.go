package reading

import (
	"context"
	"database/sql"
	"math"
	"time"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reflowable"
	"github.com/uptrace/bun"
)

// RevertWindow is how soon after an automatic finish the next update for
// the File, back before the end, undoes the finish: someone who jumped to
// the end to check the back matter and went back hasn't finished.
const RevertWindow = 15 * time.Minute

const (
	// AudioStartSeconds is how much of one sitting of listening counts as real
	// progress: enough that pressing play by accident, or a seek to somewhere
	// later, doesn't start a read.
	AudioStartSeconds = 5.0
	// AudioEndSeconds is how close to an audiobook's end counts as reaching
	// it, so end credits don't stop it being marked read.
	AudioEndSeconds = 60.0
)

// sessionTrail is how long after a session ends the update its reader sent
// with it can arrive and still have happened during it.
const sessionTrail = time.Minute

// ErrFileNotFound is returned for a position update on a File that doesn't
// exist.
var ErrFileNotFound = errors.New("file not found")

// ErrNotAutoFinished is returned for undoing a finish that a position
// update didn't make, or that was already undone. A finish the user chose
// is never undone this way.
var ErrNotAutoFinished = errors.New("the read-through was not finished automatically")

// ReportedStatus is a status a source reports outright, as a Kobo does, rather
// than one Shisho infers from the position.
type ReportedStatus int

const (
	// ReportedNothing leaves the status to the position.
	ReportedNothing ReportedStatus = iota
	// ReportedReading is reading, wherever the position is: it starts or
	// resumes the Read-through as real progress would.
	ReportedReading
	// ReportedFinished is the Book finished. It ends the Read-through
	// underway, or records a finished one for a Book reading would start,
	// and unlike reaching the end, it's never undone.
	ReportedFinished
)

// PositionUpdate is one source reporting where a user is in a File. It is
// the single input of the position update service for every source: the
// web readers now, devices later.
type PositionUpdate struct {
	UserID int
	FileID int
	Source string
	// DeviceID is the Device that reported the update, when a Device did.
	DeviceID *string
	// ReportedDevice and ReportedDeviceID are how the source named itself,
	// kept with the position.
	ReportedDevice   *string
	ReportedDeviceID *string
	// Locator holds the position in the one form the source reads.
	Locator models.ReadingLocator
	// PercentageOnly is a position with no locator, only Percentage, from a
	// copy whose locators may not line up with the File's, such as one a
	// user linked to it (ADR 0017). Readers open it at its percentage.
	PercentageOnly bool
	// LocatorFileType is the File Type of the copy Locator points into, when
	// it isn't the File's own.
	LocatorFileType *string
	// Percentage is how far through the File the position is, from 0 to 1.
	Percentage float64
	// PercentageFromSeconds takes Percentage from Seconds and the File's
	// length now, when it has one, for a source that may have worked it out
	// against a length a Scan has since changed, as an app sending a place
	// it saved offline does. Otherwise it would undo the rescale the Scan
	// made (MergeAudioFiles).
	PercentageFromSeconds bool
	// ChapterPercentage is how far through its chapter the position is, from
	// 0 to 1, when the source says.
	ChapterPercentage *float64
	// ReportedStatus is a status the source reports outright.
	ReportedStatus ReportedStatus
	// AtEnd is the source reporting the end of the File, such as a
	// reflowable reader's final location or playback ending, which finishes
	// the Read-through underway. The last page and an audiobook's last
	// minute count as the end whether or not the source says so.
	AtEnd bool
	// ListenedSeconds is how long a source timing audio has played in this
	// sitting, including any session sent with the update. It's only for
	// deciding that this sitting starts or resumes a Read-through.
	ListenedSeconds float64
	// ListeningSince is when this sitting of listening or reading began, for
	// a source that knows. A sitting that starts a Read-through belongs to it
	// from here, its first seconds included, and dates its begin day.
	ListeningSince *time.Time
	// Opened is a reader opened at this place by a link, such as a page
	// thumbnail or a shared URL, which saves it as the place but isn't
	// reading: it starts, resumes, finishes, and undoes nothing.
	Opened bool
	// OccurredAt is when the source was at the position, for an update
	// sent later. Nil is now, and an instant after now counts as now.
	OccurredAt *time.Time

	// Session is a Reading Session the source finished, recorded with the
	// update.
	Session *SessionInput

	// Claim, when set, runs first in the update's transaction, so what the
	// caller records about the update, such as a journal event being taken
	// in, commits or rolls back with it. An error from it rolls back the
	// update and is returned.
	Claim func(ctx context.Context, tx bun.Tx) error
	// Made, when set, runs last in the update's transaction with the
	// Read-through the update made, if any, and whether starting it reset
	// the Book's other places, as LateEvent.Made does.
	Made func(ctx context.Context, tx bun.Tx, made Made) error
}

// SessionInput is a finished Reading Session handed in with an update.
type SessionInput struct {
	StartedAt       time.Time
	EndedAt         time.Time
	StartPercentage float64
	EndPercentage   float64
	// Measured is false for a session the source estimated.
	Measured bool
	// DeviceID is the Device that reported the session, when a Device did.
	// A session sent with a position update takes the update's.
	DeviceID *string
	// Duration is the seconds the source counted, when it counted less than
	// the span; more is taken as the span.
	Duration *int
	// Claim, when set, runs first in RecordSession's transaction, as
	// PositionUpdate.Claim does in UpdatePosition's.
	Claim func(ctx context.Context, tx bun.Tx) error
	// Recorded, when set, runs in RecordSession's transaction with the new
	// session's id, for a caller that links it to its own records.
	Recorded func(ctx context.Context, tx bun.Tx, sessionID int) error
}

// UpdatePosition is the position update service. In one transaction it:
//
//  1. ignores an update older than the stored position, recording only its
//     session
//  2. undoes the File's automatic finish when this is the next update back
//     before the end, within RevertWindow, from the reader that finished it,
//     unless the Book is Reference
//  3. starts a Read-through when none is underway, the update is real
//     progress, and the Book is unread or on To Read, taking it off To Read
//     and resetting its other positions. A Reference Book never starts one.
//  4. resumes a paused Read-through on real progress made since the pause
//  5. finishes the Read-through underway on reaching the end, or on a
//     reported finish, dated in the user's time zone
//  6. stores the position, logs the update, and records the session, both
//     on the Read-through underway or just finished
//
// An update with no locator, a status reported on its own, changes the
// Read-through and stores nothing else, unless it's PercentageOnly.
func (svc *Service) UpdatePosition(ctx context.Context, u PositionUpdate) (*UpdatePositionResponse, error) {
	result := &UpdatePositionResponse{}
	// A session sent with an update comes from the update's Device.
	if u.Session != nil {
		session := *u.Session
		session.DeviceID = u.DeviceID
		u.Session = &session
	}
	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) (err error) {
		if u.Claim != nil {
			if err := u.Claim(ctx, tx); err != nil {
				return err
			}
		}
		// What the update made, for u.Made, once it's applied.
		var outcome Made
		defer func() {
			if u.Made != nil && err == nil {
				err = u.Made(ctx, tx, outcome)
			}
		}()
		now := svc.now()
		occurredAt := now
		if u.OccurredAt != nil && u.OccurredAt.Before(now) {
			occurredAt = *u.OccurredAt
		}

		file := &models.File{}
		err = tx.NewSelect().
			Model(file).
			Column("f.book_id", "f.file_role", "f.page_count", "f.audiobook_duration_seconds").
			Where("f.id = ?", u.FileID).
			Scan(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrFileNotFound
		}
		if err != nil {
			return errors.WithStack(err)
		}
		bookID := file.BookID
		result.BookID = bookID
		if length := file.AudiobookDurationSeconds; u.PercentageFromSeconds && u.Locator.Seconds != nil && length != nil && *length > 0 {
			u.Percentage = math.Max(0, math.Min(1, *u.Locator.Seconds / *length))
		}

		stored, err := retrievePosition(ctx, tx, u.UserID, u.FileID)
		if err != nil {
			return err
		}
		underway, err := retrieveUnderway(ctx, tx, u.UserID, bookID)
		if err != nil {
			return err
		}

		if stored != nil && occurredAt.Before(stored.OccurredAt) {
			return recordSession(ctx, tx, u.UserID, u.FileID, u.Source, u.Session, underway, now)
		}
		result.Accepted = true

		percentageOnly := u.PercentageOnly && u.Locator.IsZero()
		hasLocator := !u.Locator.IsZero() || percentageOnly
		// Turning past the first screen is reading; reopening where the
		// reader already was is not. Going back all the way to the start is
		// still going back, so it can undo a finish.
		moved := hasLocator && (stored == nil || !stored.Equal(u.Locator) ||
			percentageOnly && stored.Percentage != u.Percentage)
		// A supplement keeps its own place but isn't the Book, and a place a
		// link opened isn't reading: neither changes any Read-through.
		reading := !u.Opened && file.FileRole != models.FileRoleSupplement
		atEnd := reading && hasLocator && (u.AtEnd || locatorAtEnd(file, u.Locator))
		reportedFinish := reading && u.ReportedStatus == ReportedFinished
		reported := reading && u.ReportedStatus != ReportedNothing

		// Only the user's own choices change a Reference Book's status (ADR
		// 0028), so nothing here reopens a Read-through in it. Marking it
		// Reference clears its automatic finishes, but a merge can bring in
		// another Book's. Nothing is underway in it to finish, and
		// startsOnProgress never starts one.
		if underway == nil && !atEnd && moved && reading && !reportedFinish {
			reference, err := isReference(ctx, tx, u.UserID, bookID)
			if err != nil {
				return err
			}
			var reverted *models.ReadThrough
			if !reference {
				reverted, err = revertAutoFinish(ctx, tx, u, occurredAt, now)
			}
			if err != nil {
				return err
			}
			if reverted != nil {
				underway = reverted
				result.Reverted = true
			}
		}

		// Staying at the end, as a reader closed there after Undo reports,
		// isn't reaching it, and neither is playing on through the last minute.
		// Playback ending still is.
		stayedAtEnd := stored != nil && !u.AtEnd && locatorAtEnd(file, stored.ReadingLocator)
		reachedEnd := atEnd && !stayedAtEnd
		// Playback ending finishes what's underway even at the place last
		// saved: a player can save once more as the audio stops, at the very
		// end, before it learns playback ended. Only audio's at-end means
		// playback ended; a reader's is where it was closed, which after
		// Undo is staying at the end.
		//
		// That place must have been saved since the Read-through last
		// changed. One saved before a pause, or before Undo reopened it, is
		// staying at the end, as a player reopened there reports, and an end
		// sent late from before the change is older still. An end reported
		// there that finishes nothing leaves the place as it was saved, so
		// reporting it again doesn't make the place newer.
		playbackEnded := u.AtEnd && u.Locator.Seconds != nil
		endedWhereLastSaved := playbackEnded && reachedEnd && stored != nil &&
			underway != nil && !stored.OccurredAt.Before(underway.StateChanged())
		keepPlace := playbackEnded && !moved && !endedWhereLastSaved
		// A source that reports its status says outright that this is reading.
		progress := reported || moved && reading && (reachedEnd || isRealProgress(u, underway)) ||
			endedWhereLastSaved

		starting := false
		if underway == nil && progress {
			starting, err = startsOnProgress(ctx, tx, u.UserID, bookID)
			if err != nil {
				return err
			}
		}
		finishing := (reachedEnd || reportedFinish) && progress
		var day string
		if starting || finishing && underway != nil {
			day, err = userDay(ctx, tx, u.UserID, occurredAt)
			if err != nil {
				return err
			}
		}
		// A finish from before the read underway last changed, sent late
		// from a device that was offline, ends nothing: one from before a
		// reread began belongs to the earlier read, and a pause or Undo since
		// is the later choice. Its day is checked too, since a read can be
		// dated a day earlier than the moment it began.
		if finishing && !starting && underway != nil &&
			(underway.BeginDay != nil && day < *underway.BeginDay || occurredAt.Before(underway.StateChanged())) {
			finishing = false
		}
		// A read that a sitting of listening started began when the sitting did.
		beginDay := day
		listeningSince := occurredAt
		if starting && u.ListeningSince != nil && u.ListeningSince.Before(occurredAt) {
			listeningSince = *u.ListeningSince
			beginDay, err = userDay(ctx, tx, u.UserID, listeningSince)
			if err != nil {
				return err
			}
		}

		switch {
		case starting && reportedFinish:
			// Reported finished before Shisho saw it begin, as a book read on
			// the device first: a finished read with no begin day, like Mark as
			// read with nothing underway, which leaves the other Files' places.
			finished, err := insertFinishedReadThrough(ctx, tx, u.UserID, bookID, day, now, occurredAt)
			if err != nil {
				return err
			}
			result.FinishedReadThroughID = &finished.ID
			outcome = made(finished, false)
			// The update and its session belong to the read they finished.
			underway = finished
			finishing = false
		case starting:
			// Dated when the reading began, not when it arrived, so a choice
			// the Shisho app made offline after it orders after it (ADR 0024).
			underway, err = startReadThrough(ctx, tx, u.UserID, bookID, beginDay, now, listeningSince, u.FileID)
			if err != nil {
				return err
			}
			outcome = made(underway, true)
			if err := claimSitting(ctx, tx, u, underway.ID, listeningSince); err != nil {
				return err
			}
			// Sessions the Device sent in the File before this update, from
			// the days the Read-through now covers, belong to it, as they
			// would sent after it. Other sessions off any Read-through, such
			// as ones marking the Book Reference took off, stay off.
			if u.DeviceID != nil {
				if err := placeDeviceSessions(ctx, tx, u.UserID, bookID, u.FileID, *u.DeviceID, underway, occurredAt); err != nil {
					return err
				}
			}
			result.Started = true
		// Reading from before the pause, sent late as a device's offline
		// queue does, saves the place but doesn't undo the pause.
		case underway != nil && underway.Paused && progress && !finishing && !occurredAt.Before(underway.StateChanged()):
			underway.Paused = false
			underway.UpdatedAt = now
			underway.StateChangedAt = &occurredAt
			if _, err := tx.NewUpdate().Model(underway).Column("paused", "updated_at", "state_changed_at").WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
			result.Resumed = true
		}

		autoFinished := false
		if underway != nil && finishing {
			underway.Outcome = models.ReadThroughOutcomeFinished
			underway.Paused = false
			underway.EndDay = &day
			underway.UpdatedAt = now
			underway.StateChangedAt = &occurredAt
			_, err := tx.NewUpdate().Model(underway).Column("outcome", "paused", "end_day", "updated_at", "state_changed_at").WherePK().Exec(ctx)
			if err != nil {
				return errors.WithStack(err)
			}
			if err := leaveToRead(ctx, tx, u.UserID, bookID, occurredAt); err != nil {
				return err
			}
			// A reported finish is the reader's own, so it's never undone.
			autoFinished = !reportedFinish
			result.FinishedReadThroughID = &underway.ID
		}

		if !hasLocator {
			return recordSession(ctx, tx, u.UserID, u.FileID, u.Source, u.Session, underway, now)
		}

		if !keepPlace {
			if err := savePosition(ctx, tx, u, occurredAt, now); err != nil {
				return err
			}
		}

		fileID := u.FileID
		_, err = tx.NewInsert().Model(&models.ReadingPositionUpdate{
			CreatedAt:      now,
			UserID:         u.UserID,
			FileID:         &fileID,
			ReadThroughID:  readThroughID(underway),
			ReadingLocator: u.Locator,
			Percentage:     u.Percentage,
			Source:         u.Source,
			SourceDeviceID: u.DeviceID,
			OccurredAt:     occurredAt,
			AtEnd:          atEnd,
			AutoFinished:   autoFinished,
			Opened:         u.Opened,
		}).Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		return recordSession(ctx, tx, u.UserID, u.FileID, u.Source, u.Session, underway, now)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// savePosition stores u's place as the user's place in its File, as of
// occurredAt.
func savePosition(ctx context.Context, tx bun.Tx, u PositionUpdate, occurredAt, now time.Time) error {
	position := &models.ReadingPosition{
		UserID:            u.UserID,
		FileID:            u.FileID,
		CreatedAt:         now,
		UpdatedAt:         now,
		ReadingLocator:    u.Locator,
		LocatorFileType:   u.LocatorFileType,
		Percentage:        u.Percentage,
		ChapterPercentage: u.ChapterPercentage,
		Source:            u.Source,
		SourceDeviceID:    u.DeviceID,
		ReportedDevice:    u.ReportedDevice,
		ReportedDeviceID:  u.ReportedDeviceID,
		OccurredAt:        occurredAt,
	}
	_, err := tx.NewInsert().
		Model(position).
		On("CONFLICT (user_id, file_id) DO UPDATE").
		Set("updated_at = EXCLUDED.updated_at").
		Set("cfi = EXCLUDED.cfi").
		Set("xpointer = EXCLUDED.xpointer").
		Set("page = EXCLUDED.page").
		Set("seconds = EXCLUDED.seconds").
		Set("kobo_span = EXCLUDED.kobo_span").
		Set("locator_file_type = EXCLUDED.locator_file_type").
		Set("percentage = EXCLUDED.percentage").
		Set("chapter_percentage = EXCLUDED.chapter_percentage").
		Set("source = EXCLUDED.source").
		Set("source_device_id = EXCLUDED.source_device_id").
		Set("reported_device = EXCLUDED.reported_device").
		Set("reported_device_id = EXCLUDED.reported_device_id").
		Set("occurred_at = EXCLUDED.occurred_at").
		Exec(ctx)
	return errors.WithStack(err)
}

// isRealProgress reports whether u's position is past where merely opening
// the File leaves a reader: past the first page or screen, or
// AudioStartSeconds of listening in one sitting. A Read-through already going
// needs no such seconds.
func isRealProgress(u PositionUpdate, underway *models.ReadThrough) bool {
	switch {
	case u.Locator.Seconds != nil:
		if underway != nil && !underway.Paused {
			return true
		}
		return u.ListenedSeconds >= AudioStartSeconds
	case u.Locator.Page != nil:
		return *u.Locator.Page > 0
	default:
		return u.Percentage > 0
	}
}

// sittingSlack widens what claimSitting takes. A device whose clock is off
// has each batch corrected by its own offset, which the network's delay
// varies, so a sitting's first session can land a little before its start
// as a later batch reports it. Another sitting can't start this close: one
// ends after a pause of five minutes.
const sittingSlack = time.Minute

// claimSitting puts what u's sitting already recorded, before it knew it would
// start a Read-through, on rtID, so its first seconds count toward the read.
func claimSitting(ctx context.Context, tx bun.Tx, u PositionUpdate, rtID int, since time.Time) error {
	if u.ListeningSince == nil {
		return nil
	}
	since = since.Add(-sittingSlack)
	_, err := tx.NewUpdate().
		Model((*models.ReadingPositionUpdate)(nil)).
		Set("read_through_id = ?", rtID).
		Where("user_id = ? AND file_id = ? AND read_through_id IS NULL AND occurred_at >= ?", u.UserID, u.FileID, since).
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	_, err = tx.NewUpdate().
		Model((*models.ReadingSession)(nil)).
		Set("read_through_id = ?", rtID).
		// A Session that knows only its day has placeholder times.
		Where("user_id = ? AND file_id = ? AND read_through_id IS NULL AND session_day IS NULL AND started_at >= ?", u.UserID, u.FileID, since).
		Exec(ctx)
	return errors.WithStack(err)
}

// locatorAtEnd reports whether the position is at the end of file, for the
// forms where the File's own length says so: its last page, or its last
// minute of audio. A length the scan didn't record leaves it to the source, as
// does audio no longer than that minute, which would be at its end throughout.
func locatorAtEnd(file *models.File, locator models.ReadingLocator) bool {
	switch {
	case locator.Page != nil:
		return file.PageCount != nil && *file.PageCount > 0 && *locator.Page >= *file.PageCount-1
	case locator.Seconds != nil:
		return file.AudiobookDurationSeconds != nil && *file.AudiobookDurationSeconds > AudioEndSeconds &&
			*locator.Seconds >= *file.AudiobookDurationSeconds-AudioEndSeconds
	default:
		return false
	}
}

func readThroughID(rt *models.ReadThrough) *int {
	if rt == nil {
		return nil
	}
	return &rt.ID
}

// RecordSession records a Reading Session a source finished without
// moving, such as a reader opened and closed where it was. It changes no
// Reading Position and no Read-through. It returns the File's Book.
func (svc *Service) RecordSession(ctx context.Context, userID, fileID int, source string, session SessionInput) (int, error) {
	var bookID int
	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		if session.Claim != nil {
			if err := session.Claim(ctx, tx); err != nil {
				return err
			}
		}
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
		id, err := insertSession(ctx, tx, userID, fileID, source, session, underway, svc.now())
		if err != nil {
			return err
		}
		if session.Recorded != nil {
			return session.Recorded(ctx, tx, id)
		}
		return nil
	})
	return bookID, err
}

// NameDevice names deviceID as the source of userID's Reading Sessions
// that sessionIDs selects and that name no Device, as a deleted Device
// leaves them, so a Device signing in again gathers its history. Reading
// Sessions' update triggers don't compare the Device, so the feed sends
// nothing.
func (svc *Service) NameDevice(ctx context.Context, userID int, deviceID string, sessionIDs *bun.SelectQuery) error {
	_, err := svc.db.NewUpdate().Model((*models.ReadingSession)(nil)).
		Set("source_device_id = ?", deviceID).
		Where("user_id = ? AND source_device_id IS NULL AND id IN (?)", userID, sessionIDs).
		Exec(ctx)
	return errors.WithStack(err)
}

// ExtendSession moves the end of userID's Reading Session sessionID to a
// later snapshot of it, as a source that sends a session so far on every
// pause does, keeping the Read-through it was placed on. A snapshot that
// isn't newer changes nothing. Newer means more time played when the
// snapshot says how much, since each batch from a device whose clock is off
// is corrected by its own offset and a later snapshot can come out ending
// earlier. snapshot.Claim, when set, runs first in the transaction.
func (svc *Service) ExtendSession(ctx context.Context, userID, sessionID int, snapshot SessionInput) error {
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		if snapshot.Claim != nil {
			if err := snapshot.Claim(ctx, tx); err != nil {
				return err
			}
		}
		stored := &models.ReadingSession{}
		err := tx.NewSelect().Model(stored).Where("rs.id = ? AND rs.user_id = ?", sessionID, userID).Scan(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return errors.WithStack(err)
		}
		newer := snapshot.EndedAt.After(stored.EndedAt)
		if snapshot.Duration != nil {
			newer = *snapshot.Duration > stored.Duration
		}
		if !newer {
			return nil
		}
		if snapshot.EndedAt.After(stored.EndedAt) {
			stored.EndedAt = snapshot.EndedAt
		}
		// Time played fits within the session's span, or the snapshot's own,
		// whose times one batch's correction keeps consistent.
		span := max(stored.EndedAt.Sub(stored.StartedAt), snapshot.EndedAt.Sub(snapshot.StartedAt))
		duration := int(span.Round(time.Second) / time.Second)
		if snapshot.Duration != nil && *snapshot.Duration < duration {
			duration = *snapshot.Duration
		}
		stored.EndPercentage = snapshot.EndPercentage
		stored.Duration = duration
		_, err = tx.NewUpdate().Model(stored).Column("ended_at", "end_percentage", "duration").WherePK().Exec(ctx)
		return errors.WithStack(err)
	})
}

// recordSession records session, if there is one, on rt, the Read-through
// underway, when that was underway when the session started. Otherwise,
// such as for a session a device sends weeks late, it's placed by its time
// (ADR 0016): on the Read-through underway at its start, or on the one that
// was while it ran, such as one that finished during it, since a reader
// sends a session when it ends, after the update that finished the Book. Or
// on none, and it still counts toward time.
func recordSession(ctx context.Context, tx bun.Tx, userID, fileID int, source string, session *SessionInput, rt *models.ReadThrough, now time.Time) error {
	if session == nil {
		return nil
	}
	_, err := insertSession(ctx, tx, userID, fileID, source, *session, rt, now)
	return err
}

// insertSession records session as recordSession does, returning its id.
func insertSession(ctx context.Context, tx bun.Tx, userID, fileID int, source string, session SessionInput, rt *models.ReadThrough, now time.Time) (int, error) {
	file := &models.File{}
	err := tx.NewSelect().Model(file).Column("f.book_id", "f.file_type").Where("f.id = ?", fileID).Scan(ctx)
	if err != nil {
		return 0, errors.WithStack(err)
	}
	sessionReadThrough, err := spanReadThrough(ctx, tx, userID, fileID, file.BookID, session.StartedAt, session.EndedAt, rt)
	if err != nil {
		return 0, err
	}
	fileType := file.FileType
	duration := int(session.EndedAt.Sub(session.StartedAt).Round(time.Second) / time.Second)
	if session.Duration != nil && *session.Duration < duration {
		duration = *session.Duration
	}
	inserted := &models.ReadingSession{
		CreatedAt:       now,
		UserID:          userID,
		FileID:          &fileID,
		ReadThroughID:   sessionReadThrough,
		Source:          source,
		StartedAt:       session.StartedAt,
		EndedAt:         session.EndedAt,
		StartPercentage: session.StartPercentage,
		EndPercentage:   session.EndPercentage,
		Measured:        session.Measured,
		Kind:            models.ReadingKindForFileType(fileType),
		SourceDeviceID:  session.DeviceID,
		Duration:        duration,
	}
	_, err = tx.NewInsert().Model(inserted).Exec(ctx)
	return inserted.ID, errors.WithStack(err)
}

// spanReadThrough is the Read-through a session in fileID from start to end
// goes on, placed as recordSession describes, with rt the one underway, or
// nil for none.
func spanReadThrough(ctx context.Context, tx bun.Tx, userID, fileID, bookID int, start, end time.Time, rt *models.ReadThrough) (*int, error) {
	day, err := userDay(ctx, tx, userID, start)
	if err != nil {
		return nil, err
	}
	if rt != nil && coversDay(rt, day) {
		return &rt.ID, nil
	}
	// An update sent during the session, such as the one it came with, says
	// which read it was part of, even when that read began after midnight.
	var ranDuring int
	err = tx.NewSelect().
		Model((*models.ReadingPositionUpdate)(nil)).
		Column("rpu.read_through_id").
		Where("rpu.user_id = ? AND rpu.file_id = ? AND rpu.read_through_id IS NOT NULL", userID, fileID).
		Where("rpu.occurred_at >= ? AND rpu.occurred_at <= ?", start, end.Add(sessionTrail)).
		OrderExpr("rpu.id DESC").
		Limit(1).
		Scan(ctx, &ranDuring)
	if err == nil {
		return &ranDuring, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, errors.WithStack(err)
	}
	placed, err := readThroughAt(ctx, tx, userID, bookID, start)
	if err != nil {
		return nil, err
	}
	return readThroughID(placed), nil
}

// revertAutoFinish undoes the automatic finish on u's File for u, an update
// back before the end at occurredAt, returning the Read-through it made
// underway again, or nil when there's nothing to undo. Only the update
// after the finish undoes it, only within RevertWindow, and only from the
// reader that finished it: another reader's update going back is one sent
// from where it was before, such as a device's queued while offline.
// Updates still at the end in between keep the window open. The caller
// checks that nothing is underway, since a Book has only one Read-through
// underway.
func revertAutoFinish(ctx context.Context, tx bun.Tx, u PositionUpdate, occurredAt, now time.Time) (*models.ReadThrough, error) {
	userID, fileID := u.UserID, u.FileID
	finish := &models.ReadingPositionUpdate{}
	err := tx.NewSelect().
		Model(finish).
		Where("rpu.user_id = ? AND rpu.file_id = ? AND rpu.auto_finished", userID, fileID).
		// Another reader's updates in between neither undo it nor use up the
		// finishing reader's chance to.
		Where("NOT EXISTS (SELECT 1 FROM reading_position_updates AS later WHERE later.user_id = rpu.user_id AND later.file_id = rpu.file_id AND later.id > rpu.id AND NOT later.at_end AND later.source = rpu.source AND later.source_device_id IS rpu.source_device_id)").
		// A newer Read-through, such as a Mark as read since, stands.
		Where("NOT EXISTS (SELECT 1 FROM read_throughs AS this JOIN read_throughs AS newer ON newer.user_id = this.user_id AND newer.book_id = this.book_id AND newer.id > this.id WHERE this.id = rpu.read_through_id)").
		OrderExpr("rpu.id DESC").
		Limit(1).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	sameReader := finish.Source == u.Source &&
		(finish.SourceDeviceID == nil) == (u.DeviceID == nil) &&
		(finish.SourceDeviceID == nil || *finish.SourceDeviceID == *u.DeviceID)
	if !sameReader {
		return nil, nil
	}
	if finish.ReadThroughID == nil || occurredAt.Sub(finish.OccurredAt) > RevertWindow {
		return nil, nil
	}
	return reopenAutoFinished(ctx, tx, *finish.ReadThroughID, occurredAt, now)
}

// reopenAutoFinished makes the finished Read-through rtID underway again and
// clears its update's automatic finish, so it's undone only once. at is when
// the reader went back or chose Undo, which is before now for an update sent
// late, so an end they reached after it still finishes the Read-through. A
// Book added to To Read since leaves it, as a Book underway can't be on To
// Read. It returns nil when rtID is no longer finished, or its Book is
// Reference, which never has a Read-through underway (ADR 0028), whichever
// Book the File that finished it is in now.
func reopenAutoFinished(ctx context.Context, tx bun.Tx, rtID int, at, now time.Time) (*models.ReadThrough, error) {
	rt := &models.ReadThrough{}
	err := tx.NewSelect().Model(rt).Where("rt.id = ? AND rt.outcome = ?", rtID, models.ReadThroughOutcomeFinished).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if rt.BookID != nil {
		reference, err := isReference(ctx, tx, rt.UserID, *rt.BookID)
		if err != nil || reference {
			return nil, err
		}
	}
	rt.Outcome = models.ReadThroughOutcomeUnderway
	rt.EndDay = nil
	rt.UpdatedAt = now
	rt.StateChangedAt = &at
	if _, err := tx.NewUpdate().Model(rt).Column("outcome", "end_day", "updated_at", "state_changed_at").WherePK().Exec(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	_, err = tx.NewUpdate().
		Model((*models.ReadingPositionUpdate)(nil)).
		Set("auto_finished = FALSE").
		Where("read_through_id = ? AND auto_finished", rtID).
		Exec(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if rt.BookID == nil {
		return rt, nil
	}
	return rt, leaveToRead(ctx, tx, rt.UserID, *rt.BookID, at)
}

// UndoAutoFinish undoes the automatic finish of rt, for Undo on the finish
// toast, refusing with ErrUndoOnReference once the Book is marked
// Reference, the later choice, with ErrNotAutoFinished a finish no position
// update made, and with ErrAlreadyUnderway when another Read-through is
// underway.
func (svc *Service) UndoAutoFinish(ctx context.Context, rt *models.ReadThrough) error {
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		// rt may have changed since it was loaded, such as by a merge moving
		// it to another Book.
		if err := tx.NewSelect().Model(rt).WherePK().Scan(ctx); errors.Is(err, sql.ErrNoRows) {
			return ErrNotAutoFinished
		} else if err != nil {
			return errors.WithStack(err)
		}
		// An Unlinked Read-through's finish has no Book to read again.
		if rt.Outcome != models.ReadThroughOutcomeFinished || rt.BookID == nil {
			return ErrNotAutoFinished
		}
		reference, err := isReference(ctx, tx, rt.UserID, *rt.BookID)
		if err != nil {
			return err
		}
		if reference {
			return ErrUndoOnReference
		}
		exists, err := tx.NewSelect().
			Model((*models.ReadingPositionUpdate)(nil)).
			Where("read_through_id = ? AND auto_finished", rt.ID).
			Exists(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		if !exists {
			return ErrNotAutoFinished
		}
		underway, err := retrieveUnderway(ctx, tx, rt.UserID, *rt.BookID)
		if err != nil {
			return err
		}
		if underway != nil {
			return ErrAlreadyUnderway
		}
		now := svc.now()
		_, err = reopenAutoFinished(ctx, tx, rt.ID, now, now)
		return err
	})
}

// RetrieveWebReaderPosition loads userID's Reading Position in fileID as the
// web reader reads it, or nil when there is none. A reflowable position
// another reader wrote, such as KOReader's XPointer, comes as a CFI in the
// File's own copy, which is the one the web reader opens. One that can't be
// translated, as when the File can't be read, comes as it was stored.
func (svc *Service) RetrieveWebReaderPosition(ctx context.Context, userID, fileID int) (*models.ReadingPosition, error) {
	position, err := retrievePosition(ctx, svc.db, userID, fileID)
	if err != nil || position == nil || position.XPointer == nil && position.KoboSpan == nil {
		return position, err
	}
	file := &models.File{}
	err = svc.db.NewSelect().Model(file).Column("f.file_type", "f.filepath").Where("f.id = ?", fileID).Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	locator, err := reflowable.Translate(ctx, file.Filepath, file.FileType, position, file.FileType, reflowable.FormCFI)
	if errors.Is(err, reflowable.ErrNotTranslatable) {
		return position, nil
	}
	if err != nil {
		logger.FromContext(ctx).Warn("reading position not translated for the web reader", logger.Data{
			"file_id": fileID, "error": err.Error(),
		})
		return position, nil
	}
	position.ReadingLocator = locator
	position.LocatorFileType = nil
	return position, nil
}

// RetrieveTextLengths counts the text in each content document of fileID,
// by its path in the archive, or returns nil for a File that isn't an EPUB
// or KePub. One that can't be read also gets nil, and its reader measures
// by the documents' sizes instead, as foliate does by default.
func (svc *Service) RetrieveTextLengths(ctx context.Context, fileID int) (map[string]int, error) {
	file := &models.File{}
	err := svc.db.NewSelect().Model(file).Column("f.file_type", "f.filepath").Where("f.id = ?", fileID).Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if file.FileType != models.FileTypeEPUB && file.FileType != models.FileTypeKePub {
		return nil, nil
	}
	book, err := reflowable.Open(ctx, file.Filepath, file.FileType, file.FileType)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, errors.WithStack(ctxErr)
	}
	if err != nil {
		logger.FromContext(ctx).Warn("text not counted for the web reader", logger.Data{
			"file_id": fileID, "error": err.Error(),
		})
		return nil, nil
	}
	return book.TextLengths(), nil
}

// DeviceUpdatedSince reports whether deviceID sent an update that arrived at
// or after since.
func (svc *Service) DeviceUpdatedSince(ctx context.Context, deviceID string, since time.Time) (bool, error) {
	exists, err := svc.db.NewSelect().
		Model((*models.ReadingPositionUpdate)(nil)).
		Where("rpu.source_device_id = ? AND rpu.created_at >= ?", deviceID, since).
		Exists(ctx)
	return exists, errors.WithStack(err)
}

// RecordEstimatedSession records session, which source estimated, for
// userID in fileID, returning its id.
func (svc *Service) RecordEstimatedSession(ctx context.Context, userID, fileID int, source string, session SessionInput) (int, error) {
	var id int
	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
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
		session.Measured = false
		id, err = insertSession(ctx, tx, userID, fileID, source, session, underway, svc.now())
		return err
	})
	return id, err
}

// SetEstimatedSessionEnd moves the end of userID's estimated Reading Session
// id, as its source learns more of it. Its duration stays its span.
func (svc *Service) SetEstimatedSessionEnd(ctx context.Context, userID, id int, endedAt time.Time, endPercentage float64) error {
	_, err := svc.db.NewUpdate().
		Model((*models.ReadingSession)(nil)).
		Set("ended_at = ?", endedAt).
		Set("end_percentage = ?", endPercentage).
		Set("duration = MAX(0, CAST(ROUND((julianday(?) - julianday(started_at)) * 86400) AS INTEGER))", endedAt).
		Where("id = ? AND user_id = ? AND NOT measured", id, userID).
		Exec(ctx)
	return errors.WithStack(err)
}

// DeleteSession deletes userID's Reading Session id for good, one that
// turned out not to be reading, and reports whether there was one: another
// user's is never deleted. It's a plain delete, which KOReader sync relies
// on to keep a deleted Session from coming back.
func (svc *Service) DeleteSession(ctx context.Context, userID, id int) (bool, error) {
	res, err := svc.db.NewDelete().Model((*models.ReadingSession)(nil)).Where("id = ? AND user_id = ?", id, userID).Exec(ctx)
	if err != nil {
		return false, errors.WithStack(err)
	}
	n, err := res.RowsAffected()
	return n > 0, errors.WithStack(err)
}

// RetrievePosition loads userID's Reading Position in fileID, or nil when
// there is none, in the form and copy its source wrote: a reader given it
// gets it through reflowable.Translate, as RetrieveWebReaderPosition does.
func (svc *Service) RetrievePosition(ctx context.Context, userID, fileID int) (*models.ReadingPosition, error) {
	return retrievePosition(ctx, svc.db, userID, fileID)
}

func retrievePosition(ctx context.Context, db bun.IDB, userID, fileID int) (*models.ReadingPosition, error) {
	position := &models.ReadingPosition{}
	err := db.NewSelect().
		Model(position).
		Where("rp.user_id = ? AND rp.file_id = ?", userID, fileID).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return position, nil
}

// ClearPosition deletes userID's Reading Position in fileID, so its readers
// open at the start, and returns the File's Book. The Read-through and the
// update log stay, as they do when a reset deletes positions; clearing a File
// with no position does nothing. An automatic finish in the File stands from
// then on: reading from the start after clearing is starting over, not going
// back, so it mustn't undo the finish within RevertWindow.
func (svc *Service) ClearPosition(ctx context.Context, userID, fileID int) (int, error) {
	var bookID int
	// The writes come first, so the transaction takes SQLite's write lock
	// before it reads; a missing File rolls them back.
	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		_, err := tx.NewDelete().
			Model((*models.ReadingPosition)(nil)).
			Where("user_id = ? AND file_id = ?", userID, fileID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		_, err = tx.NewUpdate().
			Model((*models.ReadingPositionUpdate)(nil)).
			Set("auto_finished = FALSE").
			Where("user_id = ? AND file_id = ? AND auto_finished", userID, fileID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		err = tx.NewSelect().Model((*models.File)(nil)).Column("f.book_id").Where("f.id = ?", fileID).Scan(ctx, &bookID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrFileNotFound
		}
		return errors.WithStack(err)
	})
	if err != nil {
		return 0, err
	}
	return bookID, nil
}

// resetPositions deletes userID's Reading Positions in bookID's main Files
// except keepFileID (0 keeps none), so their readers open at the start. A
// supplement's place has nothing to do with the Read-through, so it stays. The
// update log keeps its history. Only places reached by now are deleted, so a
// change the Shisho app sends late, dated now, keeps a place saved since.
func resetPositions(ctx context.Context, db bun.IDB, userID, bookID, keepFileID int, now time.Time) error {
	_, err := db.NewDelete().
		Model((*models.ReadingPosition)(nil)).
		Where("user_id = ? AND file_id != ?", userID, keepFileID).
		Where("occurred_at <= ?", now).
		Where("file_id IN (SELECT id FROM files WHERE book_id = ? AND file_role = ?)", bookID, models.FileRoleMain).
		Exec(ctx)
	return errors.WithStack(err)
}

// userDay is the day of instant in userID's time zone at the moment, or in
// UTC when the user has none, as automatic Read-through days are dated.
func userDay(ctx context.Context, db bun.IDB, userID int, instant time.Time) (string, error) {
	location, err := userLocation(ctx, db, userID)
	if err != nil {
		return "", err
	}
	return instant.In(location).Format(time.DateOnly), nil
}

// userLocation is userID's time zone at the moment, or UTC when the user has
// none.
func userLocation(ctx context.Context, db bun.IDB, userID int) (*time.Location, error) {
	location, _, err := userZone(ctx, db, userID)
	return location, err
}

// userZone is userLocation, and whether the user chose a zone: without one,
// lateDay dates the Shisho app's status changes by the phone's own day.
func userZone(ctx context.Context, db bun.IDB, userID int) (*time.Location, bool, error) {
	var zone *string
	err := db.NewSelect().
		Model((*models.UserSettings)(nil)).
		Column("us.time_zone").
		Where("us.user_id = ?", userID).
		Scan(ctx, &zone)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, false, errors.WithStack(err)
	}
	if zone != nil {
		// The settings handler validates the zone, so one that fails to
		// load here means the server's zone database lost it: fall back
		// rather than refuse the reading.
		if loaded, err := time.LoadLocation(*zone); err == nil {
			return loaded, true, nil
		}
	}
	return time.UTC, zone != nil, nil
}

// startsOnProgress reports whether reading userID's bookID, with nothing
// underway, starts a Read-through: for a Book never read, or one on To Read,
// which plans a reread. Opening a Book already read or abandoned is looking
// something up until the user chooses Read again, and so is every visit to a
// Reference Book (ADR 0028).
func startsOnProgress(ctx context.Context, db bun.IDB, userID, bookID int) (bool, error) {
	var starts bool
	err := db.NewSelect().
		ColumnExpr(`NOT EXISTS (SELECT 1 FROM user_books WHERE user_id = ? AND book_id = ? AND reference)
			AND (NOT EXISTS (SELECT 1 FROM read_throughs WHERE user_id = ? AND book_id = ?)
				OR EXISTS (SELECT 1 FROM user_books WHERE user_id = ? AND book_id = ? AND to_read_position IS NOT NULL))`,
			userID, bookID, userID, bookID, userID, bookID).
		Scan(ctx, &starts)
	return starts, errors.WithStack(err)
}
