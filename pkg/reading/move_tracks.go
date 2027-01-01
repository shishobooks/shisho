package reading

import (
	"context"
	"math"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

// AudioTrackMove is one Track of an audiobook File that plays somewhere
// else in it after its Tracks are reordered or new ones go in among them:
// its audio played from FromSeconds, until the next Track's, and now plays
// from ToSeconds.
type AudioTrackMove struct {
	FromSeconds float64
	ToSeconds   float64
}

// TrackMoveAt returns the move of the Track that the audio at seconds falls
// in: the one that starts last at or before it. A time up to a millisecond
// before a Track's start is at its start, since chapters keep whole
// milliseconds, cut down from where their Track starts. ok is false for a
// time before every Track.
func TrackMoveAt(moves []AudioTrackMove, seconds float64) (move AudioTrackMove, ok bool) {
	from := math.Inf(-1)
	for _, m := range moves {
		if m.FromSeconds <= seconds+0.001 && m.FromSeconds > from {
			move, ok, from = m, true, m.FromSeconds
		}
	}
	return move, ok
}

// TrackShift returns how far the audio at seconds moves: as far as the
// Track it falls in (see TrackMoveAt).
func TrackShift(moves []AudioTrackMove, seconds float64) float64 {
	if m, ok := TrackMoveAt(moves, seconds); ok {
		return m.ToSeconds - m.FromSeconds
	}
	return 0
}

// MoveAudioTracks moves the reading record of an audiobook File whose
// Tracks move within it (ADR 0035): each Bookmark, Reading Position and
// logged position moves with the Track it falls in, and each Reading
// Session with the Track it started in, keeping its length. A Session that
// would then run past the File's end ends there instead, starting as much
// earlier. A position at the very end stays there, so a finished listener
// stays finished, and one kept only as a percentage is placed by it and
// stays one. moves are every Track the File had, and oldDuration and
// newDuration its length before and after, which turn percentages into
// times and back. Run it in the transaction that moves the Tracks.
//
// It writes the tables directly instead of through UpdatePosition, as
// SplitAudioFile does: nobody moved, so no Read-through changes.
//
// With either duration unknown nothing can be placed, and the record stays
// as it is.
func MoveAudioTracks(ctx context.Context, db bun.IDB, fileID int, oldDuration, newDuration float64, moves []AudioTrackMove) error {
	if len(moves) == 0 || oldDuration <= 0 || newDuration <= 0 {
		return nil
	}
	shiftAt := func(seconds float64) float64 { return TrackShift(moves, seconds) }
	share := func(seconds float64) float64 {
		return math.Min(1, math.Max(0, seconds/newDuration))
	}
	// Rows whose values come out the same are left as they are, so the
	// Shisho app has nothing new to download for them.
	same := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	// place returns where a position goes: its seconds (nil when it had
	// none) and its share of the File. A position at the end, or one the
	// player saved as finished a moment short of the scanned length, stays
	// at the end, so a finished listener stays finished.
	place := func(seconds *float64, percentage float64) (*float64, float64) {
		at := percentage * oldDuration
		if seconds != nil {
			at = *seconds
		}
		moved := math.Max(0, at+shiftAt(at))
		if at >= oldDuration-1e-6 || percentage >= 1 {
			moved = newDuration
		}
		if seconds == nil {
			return nil, share(moved)
		}
		return &moved, share(moved)
	}

	var bookmarks []struct {
		ID      int     `bun:"id"`
		Seconds float64 `bun:"seconds"`
	}
	if err := db.NewSelect().Table("annotations").Column("id", "seconds").Where("file_id = ? AND seconds IS NOT NULL", fileID).Scan(ctx, &bookmarks); err != nil {
		return errors.WithStack(err)
	}
	for _, b := range bookmarks {
		seconds := math.Max(0, b.Seconds+shiftAt(b.Seconds))
		if same(seconds, b.Seconds) {
			continue
		}
		if _, err := db.ExecContext(ctx, `UPDATE annotations SET seconds = ? WHERE id = ?`, seconds, b.ID); err != nil {
			return errors.WithStack(err)
		}
	}

	var sessions []struct {
		ID    int     `bun:"id"`
		Start float64 `bun:"start_percentage"`
		End   float64 `bun:"end_percentage"`
	}
	if err := db.NewSelect().Table("reading_sessions").Column("id", "start_percentage", "end_percentage").Where("file_id = ?", fileID).Scan(ctx, &sessions); err != nil {
		return errors.WithStack(err)
	}
	for _, s := range sessions {
		// Both ends move as far as the Track the Session started in, so a
		// Session that went back keeps going back.
		shift := shiftAt(s.Start * oldDuration)
		from, to := s.Start*oldDuration+shift, s.End*oldDuration+shift
		if over := math.Max(from, to) - newDuration; over > 0 {
			from, to = from-over, to-over
		}
		if under := math.Min(from, to); under < 0 {
			from, to = from-under, to-under
		}
		start, end := share(from), share(to)
		if same(start, s.Start) && same(end, s.End) {
			continue
		}
		if _, err := db.ExecContext(ctx, `UPDATE reading_sessions SET start_percentage = ?, end_percentage = ? WHERE id = ?`, start, end, s.ID); err != nil {
			return errors.WithStack(err)
		}
	}

	for _, table := range []string{"reading_position_updates", "reading_positions"} {
		key := "id"
		if table == "reading_positions" {
			key = "user_id"
		}
		var rows []struct {
			Key        int      `bun:"key"`
			Seconds    *float64 `bun:"seconds"`
			Percentage float64  `bun:"percentage"`
		}
		if err := db.NewSelect().Table(table).ColumnExpr(key+" AS key").Column("seconds", "percentage").Where("file_id = ?", fileID).Scan(ctx, &rows); err != nil {
			return errors.WithStack(err)
		}
		for _, r := range rows {
			seconds, percentage := place(r.Seconds, r.Percentage)
			if same(percentage, r.Percentage) && (r.Seconds == nil || same(*seconds, *r.Seconds)) {
				continue
			}
			if _, err := db.ExecContext(ctx, `UPDATE `+table+` SET seconds = ?, percentage = ? WHERE file_id = ? AND `+key+` = ?`,
				seconds, percentage, fileID, r.Key); err != nil {
				return errors.WithStack(err)
			}
		}
	}
	return nil
}
