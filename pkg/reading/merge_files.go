package reading

import (
	"context"
	"database/sql"
	"math"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// AudioFileMerge is an audiobook File merged into another by a Scan, which
// now starts ShiftSeconds into it. DurationSeconds is its duration before
// the merge, which turns its stored percentages back into times.
type AudioFileMerge struct {
	FileID          int
	ShiftSeconds    float64
	DurationSeconds float64
}

// MergeAudioFiles moves the reading record of Files merged into targetFileID
// onto it, shifted to where each now starts, and rescales the target's own
// percentages from oldDuration to newDuration (ADR 0035). A Read-through
// belongs to the Book, so it needs nothing here. Run it in the transaction
// that deletes the merged Files.
//
// It writes the tables directly instead of through UpdatePosition: nobody
// moved, so no Read-through starts, finishes, or resumes, and the position
// log keeps its history rather than gaining an entry.
//
// A duration that isn't known leaves percentages as they are, since there's
// nothing to convert them with; times still shift. With nothing merged in,
// a Track added or taken away still changes the duration the percentages
// describe.
func MergeAudioFiles(ctx context.Context, db bun.IDB, targetFileID int, oldDuration, newDuration float64, merges []AudioFileMerge) error {
	if len(merges) == 0 && math.Abs(oldDuration-newDuration) < 1e-6 {
		return nil
	}
	target := targetFileID

	if newDuration > 0 {
		// The target's percentages describe its old duration: a time keeps
		// its seconds, and a percentage alone is rescaled.
		if oldDuration > 0 {
			scale := oldDuration / newDuration
			statements := []string{
				`UPDATE reading_sessions SET start_percentage = MIN(1, start_percentage * ?), end_percentage = MIN(1, end_percentage * ?) WHERE file_id = ?`,
				`UPDATE reading_position_updates SET percentage = MIN(1, percentage * ?) WHERE file_id = ? AND seconds IS NULL AND ? > 0`,
				`UPDATE reading_positions SET percentage = MIN(1, percentage * ?) WHERE file_id = ? AND seconds IS NULL AND ? > 0`,
			}
			if _, err := db.ExecContext(ctx, statements[0], scale, scale, target); err != nil {
				return errors.WithStack(err)
			}
			for _, q := range statements[1:] {
				if _, err := db.ExecContext(ctx, q, scale, target, scale); err != nil {
					return errors.WithStack(err)
				}
			}
		}
		for _, table := range []string{"reading_position_updates", "reading_positions"} {
			if _, err := db.ExecContext(ctx,
				`UPDATE `+table+` SET percentage = MIN(1, seconds / ?) WHERE file_id = ? AND seconds IS NOT NULL`,
				newDuration, target); err != nil {
				return errors.WithStack(err)
			}
		}
	}

	for _, m := range merges {
		if err := mergeAudioFile(ctx, db, target, newDuration, m); err != nil {
			return err
		}
	}
	return nil
}

func mergeAudioFile(ctx context.Context, db bun.IDB, target int, duration float64, m AudioFileMerge) error {
	shift := m.ShiftSeconds
	old := m.DurationSeconds
	// rescale is 1 when both durations are known, so percentages move to
	// the merged File's place in the target; 0 leaves them as they are.
	rescale := 0
	if duration > 0 && old > 0 {
		rescale = 1
	}
	if _, err := db.ExecContext(ctx,
		`UPDATE annotations SET file_id = ?, seconds = seconds + ? WHERE file_id = ? AND seconds IS NOT NULL`,
		target, shift, m.FileID); err != nil {
		return errors.WithStack(err)
	}
	if _, err := db.ExecContext(ctx,
		`UPDATE reading_sessions SET file_id = ?,
			start_percentage = CASE WHEN ? = 1 THEN MIN(1, (start_percentage * ? + ?) / ?) ELSE start_percentage END,
			end_percentage = CASE WHEN ? = 1 THEN MIN(1, (end_percentage * ? + ?) / ?) ELSE end_percentage END
		WHERE file_id = ?`,
		target, rescale, old, shift, duration, rescale, old, shift, duration, m.FileID); err != nil {
		return errors.WithStack(err)
	}
	// A time is placed by its seconds whenever the new duration is known.
	positionSet := `percentage = CASE
			WHEN seconds IS NOT NULL AND ? > 0 THEN MIN(1, (seconds + ?) / ?)
			WHEN seconds IS NULL AND ? = 1 THEN MIN(1, (percentage * ? + ?) / ?)
			ELSE percentage END,
		seconds = CASE WHEN seconds IS NULL THEN NULL ELSE seconds + ? END`
	positionArgs := []any{duration, shift, duration, rescale, old, shift, duration, shift}
	if _, err := db.ExecContext(ctx,
		`UPDATE reading_position_updates SET file_id = ?, `+positionSet+` WHERE file_id = ?`,
		append(append([]any{target}, positionArgs...), m.FileID)...); err != nil {
		return errors.WithStack(err)
	}

	// Per user, the most recent position across the Files wins.
	var positions []*models.ReadingPosition
	if err := db.NewSelect().Model(&positions).Where("file_id = ?", m.FileID).Scan(ctx); err != nil {
		return errors.WithStack(err)
	}
	for _, p := range positions {
		var current models.ReadingPosition
		err := db.NewSelect().Model(&current).
			Where("user_id = ?", p.UserID).
			Where("file_id = ?", target).
			Scan(ctx)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return errors.WithStack(err)
		}
		hasCurrent := err == nil
		if hasCurrent && !p.OccurredAt.After(current.OccurredAt) {
			continue
		}
		if hasCurrent {
			if _, err := db.NewDelete().Model((*models.ReadingPosition)(nil)).
				Where("user_id = ?", p.UserID).
				Where("file_id = ?", target).
				Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		}
		if _, err := db.ExecContext(ctx,
			`UPDATE reading_positions SET file_id = ?, `+positionSet+` WHERE user_id = ? AND file_id = ?`,
			append(append([]any{target}, positionArgs...), p.UserID, m.FileID)...); err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
}
