package migrations

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

const matchChangeLogRecordIndexMigrationName = "20261211215530"

func changeLogTriggerSQL(ctx context.Context, t *testing.T, db *bun.DB) map[string]string {
	t.Helper()
	var rows []struct {
		Name string `bun:"name"`
		SQL  string `bun:"sql"`
	}
	require.NoError(t, db.NewRaw(`SELECT name, sql FROM sqlite_master
		WHERE type = 'trigger' AND name LIKE 'change\_log\_%' ESCAPE '\'`).Scan(ctx, &rows))
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.Name] = row.SQL
	}
	return out
}

// The migration rewrites the change log triggers that look up a user's
// entry, and the book_left one, to compare the unique index's expressions,
// and rolling back restores each as it was.
func TestMatchChangeLogRecordIndex(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, matchChangeLogRecordIndexMigrationName)
	before := changeLogTriggerSQL(ctx, t, db)

	_, err := migrator.Migrate(ctx)
	require.NoError(t, err)
	after := changeLogTriggerSQL(ctx, t, db)
	require.Len(t, after, len(before))
	var changed []string
	for name, sql := range after {
		if sql != before[name] {
			changed = append(changed, name)
		}
	}
	assert.ElementsMatch(t, []string{
		"change_log_bookmarks_delete", "change_log_bookmarks_insert", "change_log_bookmarks_update",
		"change_log_books_update_library",
		"change_log_read_throughs_delete", "change_log_read_throughs_insert", "change_log_read_throughs_update",
		"change_log_reading_positions_delete", "change_log_reading_positions_insert", "change_log_reading_positions_update",
		"change_log_user_books_delete", "change_log_user_books_insert", "change_log_user_books_update",
	}, changed)
	assert.Contains(t,
		queryPlan(ctx, t, db, `DELETE FROM change_log_entries WHERE kind = 'read_through' AND record_id = 1 AND IFNULL(user_id, 0) = 1`),
		"USING INDEX ux_change_log_entries_record (kind=? AND record_id=? AND <expr>=?)")

	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
	assert.Equal(t, before, changeLogTriggerSQL(ctx, t, db))
}
