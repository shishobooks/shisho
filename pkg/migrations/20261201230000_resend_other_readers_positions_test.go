package migrations

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A KOReader or Kobo place an installation already downloaded came without
// a CFI, which the server now gives it, so each such place in an EPUB is
// sent again; the rest stay where they are in the log.
func TestResendOtherReadersPositions_SendsEPUBPlacesWithoutACFIAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, "20261201230000")
	for _, stmt := range []string{
		`INSERT INTO libraries (id, name, cover_aspect_ratio) VALUES (1, 'Library', 'book')`,
		`INSERT INTO books (id, library_id, filepath, title, title_source, sort_title, sort_title_source) VALUES (1, 1, '/b', 'Book', 'file', 'Book', 'file')`,
		`INSERT INTO files (id, library_id, book_id, filepath, file_type, filesize_bytes) VALUES
			(1, 1, 1, '/b/koreader.epub', 'epub', 10), (2, 1, 1, '/b/kobo.kepub.epub', 'kepub', 10),
			(3, 1, 1, '/b/web.epub', 'epub', 10), (4, 1, 1, '/b/comic.cbz', 'cbz', 10)`,
		`INSERT INTO users (id, username, password_hash, role_id, is_active) VALUES (1, 'reader', 'x', 1, TRUE)`,
		`INSERT INTO reading_positions (user_id, file_id, xpointer, percentage, source, occurred_at)
			VALUES (1, 1, '/body/DocFragment[2]/body/p[1]/text().0', 0.1, 'koreader', '2026-01-01 00:00:00')`,
		`INSERT INTO reading_positions (user_id, file_id, kobo_span, percentage, source, occurred_at)
			VALUES (1, 2, 'kobo.2.1', 0.2, 'kobo', '2026-01-01 00:00:01')`,
		`INSERT INTO reading_positions (user_id, file_id, cfi, percentage, source, occurred_at)
			VALUES (1, 3, 'epubcfi(/6/2)', 0.3, 'web_reader', '2026-01-01 00:00:02')`,
		`INSERT INTO reading_positions (user_id, file_id, page, percentage, source, occurred_at)
			VALUES (1, 4, 3, 0.4, 'koreader', '2026-01-01 00:00:03')`,
	} {
		_, err := db.ExecContext(ctx, stmt)
		require.NoError(t, err, stmt)
	}
	seqs := func() map[int]int {
		var rows []struct {
			RecordID int `bun:"record_id"`
			Seq      int `bun:"seq"`
		}
		require.NoError(t, db.NewRaw(`SELECT record_id, seq FROM change_log_entries WHERE kind = 'reading_position'`).Scan(ctx, &rows))
		out := map[int]int{}
		for _, row := range rows {
			out[row.RecordID] = row.Seq
		}
		return out
	}
	before := seqs()
	require.Len(t, before, 4)

	_, err := migrator.Migrate(ctx)
	require.NoError(t, err)

	after := seqs()
	require.Len(t, after, 4, "each place keeps one entry")
	var last int
	require.NoError(t, db.NewRaw(`SELECT MAX(seq) FROM change_log_entries`).Scan(ctx, &last))
	assert.Greater(t, after[1], before[4], "the KOReader place is sent again")
	assert.Greater(t, after[2], before[4], "the Kobo place is sent again")
	assert.Equal(t, before[3], after[3], "a place with a CFI isn't")
	assert.Equal(t, before[4], after[4], "a comic's page isn't")
	assert.Equal(t, last, max(after[1], after[2]))
}
