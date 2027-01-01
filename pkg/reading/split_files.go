package reading

import (
	"context"
	"math"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// AudioFilePart is one of the Files an audiobook File is split into: it
// held the source's time from StartSeconds for DurationSeconds.
type AudioFilePart struct {
	FileID          int
	StartSeconds    float64
	DurationSeconds float64
}

// SplitAudioFile moves the reading record of an audiobook File split into
// parts, in play order, by time (ADR 0035): each Bookmark, Reading Session,
// Reading Position and logged position goes to the part it falls in,
// shifted to that part's start. A Session goes by where it started and is
// cut off at its part's end. A position kept only as a percentage is placed
// by it. The first part is normally the source File itself. Run it in the
// transaction that makes the parts.
//
// It writes the tables directly instead of through UpdatePosition, as
// MergeAudioFiles does: nobody moved, so no Read-through changes.
//
// With no duration known nothing can be placed, and the record stays on
// the source.
func SplitAudioFile(ctx context.Context, db bun.IDB, sourceFileID int, parts []AudioFilePart) error {
	if len(parts) == 0 {
		return nil
	}
	last := parts[len(parts)-1]
	total := last.StartSeconds + last.DurationSeconds
	if total <= 0 {
		return nil
	}
	partAt := func(seconds float64) int {
		for i := len(parts) - 1; i > 0; i-- {
			if seconds >= parts[i].StartSeconds-1e-6 {
				return i
			}
		}
		return 0
	}
	// within returns where seconds falls in part i, in seconds and as a
	// share of the part.
	within := func(i int, seconds float64) (float64, float64) {
		local := math.Max(0, seconds-parts[i].StartSeconds)
		if parts[i].DurationSeconds <= 0 {
			return local, 0
		}
		return local, math.Min(1, local/parts[i].DurationSeconds)
	}

	var bookmarks []struct {
		ID      int     `bun:"id"`
		Seconds float64 `bun:"seconds"`
	}
	if err := db.NewSelect().Table("annotations").Column("id", "seconds").Where("file_id = ? AND seconds IS NOT NULL", sourceFileID).Scan(ctx, &bookmarks); err != nil {
		return errors.WithStack(err)
	}
	for _, b := range bookmarks {
		i := partAt(b.Seconds)
		seconds, _ := within(i, b.Seconds)
		if _, err := db.ExecContext(ctx, `UPDATE annotations SET file_id = ?, seconds = ? WHERE id = ?`, parts[i].FileID, seconds, b.ID); err != nil {
			return errors.WithStack(err)
		}
	}

	var sessions []struct {
		ID    int     `bun:"id"`
		Start float64 `bun:"start_percentage"`
		End   float64 `bun:"end_percentage"`
	}
	if err := db.NewSelect().Table("reading_sessions").Column("id", "start_percentage", "end_percentage").Where("file_id = ?", sourceFileID).Scan(ctx, &sessions); err != nil {
		return errors.WithStack(err)
	}
	for _, s := range sessions {
		i := partAt(s.Start * total)
		_, start := within(i, s.Start*total)
		_, end := within(i, s.End*total)
		if _, err := db.ExecContext(ctx, `UPDATE reading_sessions SET file_id = ?, start_percentage = ?, end_percentage = ? WHERE id = ?`,
			parts[i].FileID, start, math.Max(start, end), s.ID); err != nil {
			return errors.WithStack(err)
		}
	}

	// place returns where a position goes: its part, its seconds there (nil
	// when it had none), and its share of the part.
	place := func(seconds *float64, percentage float64) (int, *float64, float64) {
		at := percentage * total
		if seconds != nil {
			at = *seconds
		}
		i := partAt(at)
		local, share := within(i, at)
		if seconds == nil {
			return i, nil, share
		}
		return i, &local, share
	}

	var updates []struct {
		ID         int      `bun:"id"`
		Seconds    *float64 `bun:"seconds"`
		Percentage float64  `bun:"percentage"`
	}
	if err := db.NewSelect().Table("reading_position_updates").Column("id", "seconds", "percentage").Where("file_id = ?", sourceFileID).Scan(ctx, &updates); err != nil {
		return errors.WithStack(err)
	}
	for _, u := range updates {
		i, seconds, share := place(u.Seconds, u.Percentage)
		if _, err := db.ExecContext(ctx, `UPDATE reading_position_updates SET file_id = ?, seconds = ?, percentage = ? WHERE id = ?`,
			parts[i].FileID, seconds, share, u.ID); err != nil {
			return errors.WithStack(err)
		}
	}

	// A position that moves to another File is deleted and made again
	// there, so the app feed records that the source File lost it.
	var positions []*models.ReadingPosition
	if err := db.NewSelect().Model(&positions).Where("rp.file_id = ?", sourceFileID).Scan(ctx); err != nil {
		return errors.WithStack(err)
	}
	for _, p := range positions {
		i, seconds, share := place(p.Seconds, p.Percentage)
		if parts[i].FileID == sourceFileID {
			if _, err := db.ExecContext(ctx, `UPDATE reading_positions SET seconds = ?, percentage = ? WHERE user_id = ? AND file_id = ?`,
				seconds, share, p.UserID, sourceFileID); err != nil {
				return errors.WithStack(err)
			}
			continue
		}
		if _, err := db.NewDelete().Model((*models.ReadingPosition)(nil)).
			Where("user_id = ? AND file_id = ?", p.UserID, sourceFileID).
			Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		p.FileID = parts[i].FileID
		p.Seconds = seconds
		p.Percentage = share
		if _, err := db.NewInsert().Model(p).Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
}
