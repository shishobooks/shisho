package migrations

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

const addBookMetadataFileMigrationName = "20261218040241"

func bookMetadataFiles(ctx context.Context, t *testing.T, db *bun.DB) map[int]*int {
	t.Helper()
	var rows []struct {
		ID             int  `bun:"id"`
		MetadataFileID *int `bun:"metadata_file_id"`
	}
	require.NoError(t, db.NewRaw(`SELECT id, metadata_file_id FROM books ORDER BY id`).Scan(ctx, &rows))
	got := make(map[int]*int, len(rows))
	for _, r := range rows {
		got[r.ID] = r.MetadataFileID
	}
	return got
}

func intPtr(v int) *int { return &v }

// Each Book records its oldest main File, the one scans take its details
// from today. A Book with no main File records none.
func TestAddBookMetadataFile_FillsTheOldestMainFile(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, addBookMetadataFileMigrationName)
	for _, query := range []string{
		`INSERT INTO libraries (id, name, cover_aspect_ratio) VALUES (1, 'Library', 'book')`,
		`INSERT INTO books (id, library_id, filepath, title, title_source, sort_title, sort_title_source) VALUES
			(1, 1, '/a', 'A', 'file', 'A', 'file'),
			(2, 1, '/b', 'B', 'file', 'B', 'file'),
			(3, 1, '/c', 'C', 'file', 'C', 'file')`,
		// Book 1: a supplement older than its mains, which were added out
		// of id order. Book 2: only a supplement. Book 3: no Files.
		`INSERT INTO files (id, library_id, book_id, filepath, file_type, file_role, filesize_bytes) VALUES
			(1, 1, 1, '/a/notes.pdf', 'pdf', 'supplement', 1),
			(5, 1, 1, '/a/a.pdf', 'pdf', 'main', 1),
			(3, 1, 1, '/a/a.epub', 'epub', 'main', 1),
			(4, 1, 2, '/b/notes.pdf', 'pdf', 'supplement', 1)`,
	} {
		_, err := db.ExecContext(ctx, query)
		require.NoError(t, err, query)
	}

	_, err := migrator.Migrate(ctx)
	require.NoError(t, err)

	assert.Equal(t, map[int]*int{1: intPtr(3), 2: nil, 3: nil}, bookMetadataFiles(ctx, t, db))

	// It also rolls back and applies again.
	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
	_, err = migrator.Migrate(ctx)
	require.NoError(t, err)
	assert.Equal(t, map[int]*int{1: intPtr(3), 2: nil, 3: nil}, bookMetadataFiles(ctx, t, db))
}

// Bun records a migration, and a rollback, after it commits, so a server
// stopped between the two runs it again.
func TestAddBookMetadataFile_RunsAgainAfterAnInterruptedRecord(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, addBookMetadataFileMigrationName)
	_, err := migrator.Migrate(ctx)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, "DELETE FROM bun_migrations WHERE name = ?", addBookMetadataFileMigrationName)
	require.NoError(t, err)
	_, err = migrator.Migrate(ctx)
	require.NoError(t, err)

	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "INSERT INTO bun_migrations (name, group_id, migrated_at) VALUES (?, 1, CURRENT_TIMESTAMP)", addBookMetadataFileMigrationName)
	require.NoError(t, err)
	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
}

// Once recorded, the File stays until it leaves the Book, is deleted, or
// becomes a supplement; then the oldest main File left takes over.
func TestAddBookMetadataFile_KeepsTheRecordCurrent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, addBookMetadataFileMigrationName)
	_, err := migrator.Migrate(ctx)
	require.NoError(t, err)

	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, query, args...)
		require.NoError(t, err, query)
	}
	exec(`INSERT INTO libraries (id, name, cover_aspect_ratio) VALUES (1, 'Library', 'book')`)
	exec(`INSERT INTO books (id, library_id, filepath, title, title_source, sort_title, sort_title_source) VALUES
		(1, 1, '/a', 'A', 'file', 'A', 'file'),
		(2, 1, '/b', 'B', 'file', 'B', 'file')`)
	addFile := func(id, bookID int, role string) {
		t.Helper()
		exec(`INSERT INTO files (id, library_id, book_id, filepath, file_type, file_role, filesize_bytes) VALUES (?, 1, ?, ?, 'epub', ?, 1)`,
			id, bookID, "/f"+string(rune('0'+id)), role)
	}
	recorded := func(bookID int) *int {
		t.Helper()
		return bookMetadataFiles(ctx, t, db)[bookID]
	}

	// Book 2 has the oldest File; Book 1 gets its first main File later.
	addFile(1, 2, "main")
	addFile(2, 1, "supplement")
	assert.Nil(t, recorded(1), "a supplement doesn't supply the details")
	addFile(3, 1, "main")
	assert.Equal(t, intPtr(3), recorded(1), "the first main File does")
	addFile(4, 1, "main")

	exec(`UPDATE files SET book_id = 1 WHERE id = 1`)
	assert.Equal(t, intPtr(3), recorded(1), "an older File moving in doesn't take over")
	assert.Nil(t, recorded(2))

	exec(`UPDATE files SET file_role = 'main' WHERE id = 2`)
	assert.Equal(t, intPtr(3), recorded(1), "an older supplement made main doesn't take over")

	exec(`UPDATE files SET file_role = 'supplement' WHERE id = 3`)
	assert.Equal(t, intPtr(1), recorded(1), "the oldest main File left takes over")
	exec(`UPDATE files SET file_role = 'main' WHERE id = 3`)
	assert.Equal(t, intPtr(1), recorded(1), "and keeps the role")

	exec(`UPDATE files SET book_id = 2 WHERE id = 1`)
	assert.Equal(t, intPtr(2), recorded(1))
	assert.Equal(t, intPtr(1), recorded(2))

	exec(`DELETE FROM files WHERE id = 2`)
	assert.Equal(t, intPtr(3), recorded(1))

	// Deleting a Book deletes its Files with it.
	exec(`DELETE FROM books WHERE id = 1`)
	assert.Equal(t, map[int]*int{2: intPtr(1)}, bookMetadataFiles(ctx, t, db))
}
