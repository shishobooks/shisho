package migrations

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// objectSQL is what sqlite_master holds for name, or "" when there's none.
func objectSQL(ctx context.Context, t *testing.T, db *bun.DB, name string) string {
	t.Helper()
	var sql []string
	require.NoError(t, db.NewRaw(`SELECT sql FROM sqlite_master WHERE name = ?`, name).Scan(ctx, &sql))
	if len(sql) == 0 {
		return ""
	}
	return sql[0]
}

// Audiobook Bookmarks become Annotations under the ids they had, so the
// Shisho app's journal links and its change-feed entries name the same
// records, and an id a deleted Bookmark had is never given to another.
// Rolling back keeps the audiobook Bookmarks and their journal links, and
// leaves the schema as it was.
func TestCreateAnnotations_MovesAudiobookBookmarksAndRollsBack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, "20270101143259")
	before := map[string]string{}
	for _, name := range []string{"bookmarks", "app_journal_bookmarks", "change_log_bookmarks_insert",
		"change_log_bookmarks_update", "change_log_bookmarks_delete", "ix_bookmarks_file_id", "ix_bookmarks_user_id_file_id",
		"ix_app_journal_bookmarks_bookmark_id"} {
		before[name] = objectSQL(ctx, t, db, name)
		require.NotEmpty(t, before[name], name)
	}
	for _, stmt := range []string{
		`INSERT INTO users (id, username, password_hash, role_id, is_active) VALUES (1, 'reader', 'x', 1, TRUE)`,
		`INSERT INTO libraries (id, name, cover_aspect_ratio) VALUES (1, 'L', 'book')`,
		`INSERT INTO books (id, library_id, filepath, title, title_source, sort_title, sort_title_source) VALUES (1, 1, '/b', 'B', 'file', 'B', 'file')`,
		`INSERT INTO files (id, library_id, book_id, filepath, file_type, filesize_bytes) VALUES (1, 1, 1, '/b/b.m4b', 'm4b', 1)`,
		`INSERT INTO bookmarks (id, user_id, file_id, seconds, note, created_at, updated_at) VALUES
			(3, 1, 1, 12.5, 'the duel', '2026-05-01 10:00:00', '2026-05-02 10:00:00'),
			(9, 1, 1, 40, NULL, '2026-05-03 10:00:00', '2026-05-03 10:00:00')`,
		// A deleted Bookmark's id, 12, was the highest given.
		`UPDATE sqlite_sequence SET seq = 12 WHERE name = 'bookmarks'`,
		`INSERT INTO app_journal_bookmarks (user_id, local_id, bookmark_id) VALUES (1, 'local-9', 9), (1, 'local-gone', NULL)`,
	} {
		_, err := db.ExecContext(ctx, stmt)
		require.NoError(t, err, stmt)
	}
	var entriesBefore []string
	require.NoError(t, db.NewRaw(`SELECT kind || ':' || record_id || ':' || deleted FROM change_log_entries WHERE kind = 'bookmark' ORDER BY seq`).Scan(ctx, &entriesBefore))

	_, err := migrator.Migrate(ctx)
	require.NoError(t, err)

	var moved []struct {
		ID           int     `bun:"id"`
		Kind         string  `bun:"kind"`
		Source       string  `bun:"source"`
		Seconds      float64 `bun:"seconds"`
		Note         *string `bun:"note"`
		NoteEditedAt string  `bun:"note_edited_at"`
	}
	require.NoError(t, db.NewRaw(`SELECT id, kind, source, seconds, note, CAST(note_edited_at AS TEXT) AS note_edited_at FROM annotations ORDER BY id`).Scan(ctx, &moved))
	require.Len(t, moved, 2)
	assert.Equal(t, 3, moved[0].ID)
	assert.Equal(t, "bookmark", moved[0].Kind)
	assert.Equal(t, "web", moved[0].Source, "a Bookmark with no journal link was made on the web")
	assert.InDelta(t, 12.5, moved[0].Seconds, 1e-9)
	require.NotNil(t, moved[0].Note)
	assert.Equal(t, "the duel", *moved[0].Note)
	assert.Equal(t, "2026-05-02 10:00:00", moved[0].NoteEditedAt, "the note was last edited when it last changed")
	assert.Equal(t, 9, moved[1].ID)
	assert.Equal(t, "app", moved[1].Source, "a Bookmark with a journal link was made in the app")

	var entriesAfter []string
	require.NoError(t, db.NewRaw(`SELECT kind || ':' || record_id || ':' || deleted FROM change_log_entries WHERE kind = 'bookmark' ORDER BY seq`).Scan(ctx, &entriesAfter))
	assert.Equal(t, entriesBefore, entriesAfter, "moving the rows writes nothing to the change log")

	// The next Annotation doesn't take the deleted Bookmark's id.
	_, err = db.ExecContext(ctx, `INSERT INTO annotations (user_id, file_id, kind, source, seconds) VALUES (1, 1, 'bookmark', 'web', 5)`)
	require.NoError(t, err)
	var newest int
	require.NoError(t, db.NewRaw(`SELECT MAX(id) FROM annotations`).Scan(ctx, &newest))
	assert.Equal(t, 13, newest)

	// The journal links name the Annotations, and let go of a deleted one.
	_, err = db.ExecContext(ctx, `DELETE FROM annotations WHERE id = 9`)
	require.NoError(t, err)
	var link *int
	require.NoError(t, db.NewRaw(`SELECT bookmark_id FROM app_journal_bookmarks WHERE local_id = 'local-9'`).Scan(ctx, &link))
	assert.Nil(t, link)

	// An ebook Highlight, which the old schema has no place for.
	_, err = db.ExecContext(ctx, `INSERT INTO files (id, library_id, book_id, filepath, file_type, filesize_bytes) VALUES (2, 1, 1, '/b/b.epub', 'epub', 1)`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO annotations (user_id, file_id, kind, color, source, locator) VALUES (1, 2, 'highlight', 'pink', 'web', 'epubcfi(/6/2!/4,/1:0,/1:5)')`)
	require.NoError(t, err)

	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
	for name, sql := range before {
		// A rebuilt table's name comes back quoted.
		got := strings.Replace(objectSQL(ctx, t, db, name), `"`+name+`"`, name, 1)
		assert.Equal(t, sql, got, "%s is as it was", name)
	}
	for _, name := range []string{"annotations", "annotation_sources", "annotation_deletions"} {
		assert.Empty(t, objectSQL(ctx, t, db, name), "%s is gone", name)
	}
	var kept []struct {
		ID      int     `bun:"id"`
		Seconds float64 `bun:"seconds"`
	}
	require.NoError(t, db.NewRaw(`SELECT id, seconds FROM bookmarks ORDER BY id`).Scan(ctx, &kept))
	require.Len(t, kept, 2, "the audiobook Bookmarks stay; the Highlight goes")
	assert.Equal(t, 3, kept[0].ID)
	assert.Equal(t, 13, kept[1].ID)
	var seq int
	require.NoError(t, db.NewRaw(`SELECT seq FROM sqlite_sequence WHERE name = 'bookmarks'`).Scan(ctx, &seq))
	assert.Equal(t, 14, seq, "the highest id given stays given")

	// And up again.
	_, err = migrator.Migrate(ctx)
	require.NoError(t, err)
	var count int
	require.NoError(t, db.NewRaw(`SELECT COUNT(*) FROM annotations`).Scan(ctx, &count))
	assert.Equal(t, 2, count)
}
