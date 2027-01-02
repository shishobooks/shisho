package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/pkg/migrations"
	"github.com/shishobooks/shisho/pkg/sqliteconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// The flows read and clear a Book's audiobook Bookmarks in the server's own
// database, so the harness has to follow the schema the server migrates to:
// Bookmarks live among the Annotations, beside Highlights and page
// Bookmarks, which the audiobook flows neither read nor clear.
func TestBookmarks_ReadAndClearAnAudiobooksOwn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "data.sqlite")
	sqldb, err := openServerDB(path)
	require.NoError(t, err)
	db := bun.NewDB(sqldb, sqliteconn.NewDialect())
	t.Cleanup(func() { _ = db.Close() })
	_, err = migrations.BringUpToDate(ctx, db)
	require.NoError(t, err)

	for _, statement := range []string{
		`INSERT INTO users (id, username, password_hash, role_id, is_active) VALUES (1, 'reader', 'x', 2, 1)`,
		`INSERT INTO libraries (id, name, cover_aspect_ratio) VALUES (1, 'Harness Library', 'book')`,
		`INSERT INTO books (id, library_id, title, title_source, sort_title, sort_title_source, author_source, filepath)
			VALUES (1, 1, 'Tidewater', 'filepath', 'Tidewater', 'filepath', 'filepath', '/t/Tidewater'),
			       (2, 1, 'Dune', 'filepath', 'Dune', 'filepath', 'filepath', '/t/Dune')`,
		`INSERT INTO files (id, library_id, book_id, file_type, file_role, filepath, filesize_bytes)
			VALUES (1, 1, 1, 'm4b', 'main', '/t/Tidewater/a.m4b', 1),
			       (2, 1, 1, 'epub', 'main', '/t/Tidewater/a.epub', 1),
			       (3, 1, 2, 'm4b', 'main', '/t/Dune/a.m4b', 1)`,
		`INSERT INTO annotations (user_id, file_id, kind, source, seconds, note) VALUES
			(1, 1, 'bookmark', 'app', 90, 'the storm'),
			(1, 1, 'bookmark', 'web', 30, NULL),
			(1, 3, 'bookmark', 'web', 10, NULL)`,
		`INSERT INTO annotations (user_id, file_id, kind, source, page) VALUES (1, 2, 'bookmark', 'web', 4)`,
	} {
		_, err := db.ExecContext(ctx, statement)
		require.NoError(t, err, statement)
	}

	got, err := readBookmarks(ctx, path, "Tidewater")
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.InDelta(t, 30, got[0].Seconds, 0)
	assert.Empty(t, got[0].Note)
	assert.InDelta(t, 90, got[1].Seconds, 0)
	assert.Equal(t, "the storm", got[1].Note)

	require.NoError(t, clearBookmarks(ctx, path, "Tidewater"))
	got, err = readBookmarks(ctx, path, "Tidewater")
	require.NoError(t, err)
	assert.Empty(t, got)
	var left int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM annotations`).Scan(&left))
	assert.Equal(t, 2, left, "Dune's Bookmark and the ebook's page Bookmark stay")
}
