package migrations

import (
	"context"
	"fmt"
	"strings"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// From app protocol 2 a File's Tracks are part of its Book's document in
	// the Shisho app's feed (ADR 0037), so a Track's change moves its Book's
	// entry, as a chapter's does. A Scan can give a Track a new row without
	// rewriting its File's, such as when a Track is renamed, and an app
	// holding the old row's id would stream a Track that's gone. Organize
	// moves a Track without a new row, and the app lists its path. A File's
	// delete cascades to its Tracks after the File's row is gone, so they
	// find no Book to move; the File's own trigger moved it.
	moveBook := func(row string) string {
		return fmt.Sprintf(`DELETE FROM change_log_entries WHERE kind = 'book' AND record_id IN (SELECT book_id FROM files WHERE id = %[1]s.file_id);
			INSERT INTO change_log_entries (kind, record_id, library_id, deleted, changed_at)
			SELECT 'book', id, library_id, FALSE, CURRENT_TIMESTAMP FROM books WHERE id IN (SELECT book_id FROM files WHERE id = %[1]s.file_id);`, row)
	}
	moveBooks := func() string {
		return `DELETE FROM change_log_entries WHERE kind = 'book' AND record_id IN (SELECT book_id FROM files WHERE id IN (OLD.file_id, NEW.file_id));
			INSERT INTO change_log_entries (kind, record_id, library_id, deleted, changed_at)
			SELECT 'book', id, library_id, FALSE, CURRENT_TIMESTAMP FROM books WHERE id IN (SELECT book_id FROM files WHERE id IN (OLD.file_id, NEW.file_id));`
	}
	var terms []string
	for _, column := range []string{"file_id", "sort_order", "filesize_bytes", "duration_seconds", "filepath", "title"} {
		terms = append(terms, fmt.Sprintf("OLD.%[1]s IS NOT NEW.%[1]s", column))
	}
	compared := strings.Join(terms, " OR ")

	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			statements := []string{
				`DROP TRIGGER IF EXISTS change_log_file_tracks_insert`,
				`DROP TRIGGER IF EXISTS change_log_file_tracks_update`,
				`DROP TRIGGER IF EXISTS change_log_file_tracks_delete`,
				`CREATE TRIGGER change_log_file_tracks_insert AFTER INSERT ON file_tracks BEGIN ` + moveBook("NEW") + ` END`,
				`CREATE TRIGGER change_log_file_tracks_update AFTER UPDATE ON file_tracks WHEN ` + compared + ` BEGIN ` + moveBooks() + ` END`,
				`CREATE TRIGGER change_log_file_tracks_delete AFTER DELETE ON file_tracks BEGIN ` + moveBook("OLD") + ` END`,
			}
			for _, statement := range statements {
				if _, err := tx.ExecContext(ctx, statement); err != nil {
					return errors.Wrapf(err, "run %s", statement)
				}
			}
			return nil
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, statement := range []string{
				`DROP TRIGGER IF EXISTS change_log_file_tracks_insert`,
				`DROP TRIGGER IF EXISTS change_log_file_tracks_update`,
				`DROP TRIGGER IF EXISTS change_log_file_tracks_delete`,
			} {
				if _, err := tx.ExecContext(ctx, statement); err != nil {
					return errors.WithStack(err)
				}
			}
			return nil
		})
	}

	Migrations.MustRegister(up, down)
}
