package migrations

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Read-through an Audible import already gave Sessions that know only
// their day is sent again, so an app that synced it before gets its Last
// read, and from then on such a Session moves its Read-through. Its Last
// read sort reads them through an index of their own.
func TestMoveReadThroughsOnDayOnlySessions_SendsImportedReadThroughsAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, "20261220212330")
	for _, stmt := range []string{
		`INSERT INTO libraries (id, name, cover_aspect_ratio) VALUES (1, 'Library', 'book')`,
		`INSERT INTO books (id, library_id, filepath, title, title_source, sort_title, sort_title_source) VALUES (1, 1, '/b', 'Book', 'file', 'Book', 'file')`,
		`INSERT INTO users (id, username, password_hash, role_id, is_active) VALUES (1, 'reader', 'x', 1, TRUE)`,
		`INSERT INTO read_throughs (id, user_id, book_id, outcome, begin_day, paused) VALUES
			(1, 1, 1, 'finished', '2026-01-01', FALSE), (2, 1, 1, 'underway', '2026-02-01', FALSE)`,
		`INSERT INTO reading_sessions (user_id, read_through_id, source, started_at, ended_at, start_percentage, end_percentage, measured, kind, duration, session_day)
			VALUES (1, 2, 'audible', '2026-02-03 12:00:00', '2026-02-03 12:30:00', 0.1, 0.2, TRUE, 'listening', 1800, '2026-02-03')`,
		`INSERT INTO reading_sessions (user_id, read_through_id, source, started_at, ended_at, start_percentage, end_percentage, measured, kind, duration)
			VALUES (1, 1, 'web_reader', '2026-01-02 08:00:00', '2026-01-02 08:30:00', 0.1, 0.2, TRUE, 'listening', 1800)`,
	} {
		_, err := db.ExecContext(ctx, stmt)
		require.NoError(t, err, stmt)
	}
	seqs := func() map[int]int {
		var rows []struct {
			RecordID int `bun:"record_id"`
			Seq      int `bun:"seq"`
		}
		require.NoError(t, db.NewRaw(`SELECT record_id, seq FROM change_log_entries WHERE kind = 'read_through'`).Scan(ctx, &rows))
		out := map[int]int{}
		for _, row := range rows {
			out[row.RecordID] = row.Seq
		}
		return out
	}
	before := seqs()
	require.Len(t, before, 2)

	_, err := migrator.Migrate(ctx)
	require.NoError(t, err)

	after := seqs()
	require.Len(t, after, 2, "each Read-through keeps one entry")
	assert.Greater(t, after[2], before[1], "the one with imported listening is sent again")
	assert.Greater(t, after[2], before[2])
	assert.Equal(t, before[1], after[1], "one with only timed Sessions isn't")
	assert.True(t, indexExists(ctx, t, db, "ix_reading_sessions_read_through_id_ended_at_day_only"))

	_, err = db.ExecContext(ctx, `INSERT INTO reading_sessions (user_id, read_through_id, source, started_at, ended_at, start_percentage, end_percentage, measured, kind, duration, session_day)
		VALUES (1, 1, 'audible', '2026-01-03 12:00:00', '2026-01-03 12:30:00', 0.2, 0.3, TRUE, 'listening', 1800, '2026-01-03')`)
	require.NoError(t, err)
	assert.Greater(t, seqs()[1], after[2], "a new one moves its Read-through")
}
