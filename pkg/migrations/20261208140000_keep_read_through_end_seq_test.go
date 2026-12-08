package migrations

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const keepReadThroughEndSeqMigrationName = "20261208140000"

// A Read-through ended before the upgrade gets its entry's seq, the latest
// its end can have changed.
func TestKeepReadThroughEndSeq_FillsEachFromItsEntry(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, keepReadThroughEndSeqMigrationName)
	for _, query := range []string{
		`INSERT INTO libraries (id, name, cover_aspect_ratio) VALUES (1, 'One', 'book')`,
		`INSERT INTO users (id, username, password_hash, role_id) VALUES (1, 'reader', 'hash', 1)`,
		`INSERT INTO books (id, library_id, filepath, title, title_source, sort_title, sort_title_source)
			VALUES (1, 1, '/one/a', 'A', 'filepath', 'A', 'filepath')`,
		`INSERT INTO read_throughs (id, user_id, book_id, begin_day, end_day, outcome)
			VALUES (1, 1, 1, '2026-03-01', '2026-03-04', 'finished'),
			       (2, 1, 1, '2026-03-05', NULL, 'underway')`,
		// The first one's entry moves on.
		`UPDATE read_throughs SET end_day = '2026-03-03' WHERE id = 1`,
	} {
		_, err := db.ExecContext(ctx, query)
		require.NoError(t, err, query)
	}

	_, err := migrator.Migrate(ctx)
	require.NoError(t, err)

	var rows []struct {
		EndSeq   *int64 `bun:"end_seq"`
		EntrySeq int64  `bun:"entry_seq"`
	}
	require.NoError(t, db.NewRaw(`SELECT rt.end_seq, e.seq AS entry_seq FROM read_throughs rt
		JOIN change_log_entries e ON e.kind = 'read_through' AND e.record_id = rt.id ORDER BY rt.id`).Scan(ctx, &rows))
	require.Len(t, rows, 2)
	for _, row := range rows {
		require.NotNil(t, row.EndSeq)
		assert.Equal(t, row.EntrySeq, *row.EndSeq)
	}

	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
	assert.NotContains(t, columnNames(ctx, t, db, "read_throughs"), "end_seq")
}

// Bun records a migration, and a rollback, after it commits, so a server
// stopped between the two runs it again.
func TestKeepReadThroughEndSeq_RunsAgainAfterAnInterruptedRecord(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, keepReadThroughEndSeqMigrationName)
	_, err := migrator.Migrate(ctx)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, "DELETE FROM bun_migrations WHERE name = ?", keepReadThroughEndSeqMigrationName)
	require.NoError(t, err)
	_, err = migrator.Migrate(ctx)
	require.NoError(t, err)

	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "INSERT INTO bun_migrations (name, group_id, migrated_at) VALUES (?, 1, CURRENT_TIMESTAMP)", keepReadThroughEndSeqMigrationName)
	require.NoError(t, err)
	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
}
