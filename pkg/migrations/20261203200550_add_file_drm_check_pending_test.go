package migrations

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const addFileDRMCheckPendingMigrationName = "20261203200550"

// Earlier versions imported DRM-protected EPUBs and PDFs, and a scan skips
// an unchanged File, so every EPUB and PDF main File already in a library
// awaits one check. New Files are checked as they're parsed.
func TestAddFileDRMCheckPending(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, addFileDRMCheckPendingMigrationName)

	for _, query := range []string{
		`INSERT INTO libraries (id, name, cover_aspect_ratio) VALUES (1, 'One', 'book')`,
		`INSERT INTO books (id, library_id, filepath, title, title_source, sort_title, sort_title_source)
			VALUES (1, 1, '/one/book', 'Book', 'filepath', 'Book', 'filepath')`,
		`INSERT INTO files (id, library_id, book_id, filepath, file_type, file_role)
			VALUES (1, 1, 1, '/one/book/a.epub', 'epub', 'main'),
			       (2, 1, 1, '/one/book/b.pdf', 'pdf', 'main'),
			       (3, 1, 1, '/one/book/c.pdf', 'pdf', 'supplement'),
			       (4, 1, 1, '/one/book/d.kepub.epub', 'kepub', 'main'),
			       (5, 1, 1, '/one/book/e.cbz', 'cbz', 'main')`,
	} {
		_, err := db.ExecContext(ctx, query)
		require.NoError(t, err, query)
	}
	var before, after int
	require.NoError(t, db.NewRaw("SELECT COALESCE(MAX(seq), 0) FROM change_log_entries").Scan(ctx, &before))

	_, err := migrator.Migrate(ctx)
	require.NoError(t, err)

	var pending []int
	require.NoError(t, db.NewRaw("SELECT id FROM files WHERE drm_check_pending ORDER BY id").Scan(ctx, &pending))
	assert.Equal(t, []int{1, 2}, pending)
	require.NoError(t, db.NewRaw("SELECT COALESCE(MAX(seq), 0) FROM change_log_entries").Scan(ctx, &after))
	assert.Equal(t, before, after, "awaiting the check is no change the Shisho app sees")

	_, err = db.ExecContext(ctx, `INSERT INTO files (id, library_id, book_id, filepath, file_type, file_role)
		VALUES (6, 1, 1, '/one/book/f.epub', 'epub', 'main')`)
	require.NoError(t, err)
	var newPending bool
	require.NoError(t, db.NewRaw("SELECT drm_check_pending FROM files WHERE id = 6").Scan(ctx, &newPending))
	assert.False(t, newPending)

	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
	assert.NotContains(t, columnNames(ctx, t, db, "files"), "drm_check_pending")
}

// Bun records a rollback after it runs, so one interrupted before the
// record runs again on a table without the column.
func TestAddFileDRMCheckPending_RollsBackAgainAfterAnInterruptedRecord(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, addFileDRMCheckPendingMigrationName)
	_, err := migrator.Migrate(ctx)
	require.NoError(t, err)
	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, "INSERT INTO bun_migrations (name, group_id, migrated_at) VALUES (?, 1, CURRENT_TIMESTAMP)", addFileDRMCheckPendingMigrationName)
	require.NoError(t, err)
	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
}
