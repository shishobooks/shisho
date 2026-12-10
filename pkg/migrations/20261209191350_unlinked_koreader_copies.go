package migrations

import (
	"context"
	"fmt"
	"strings"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// A KOReader copy the user dismissed keeps its reading as Unlinked
	// Read-throughs (ADR 0034), and its Reading Sessions, which have no File,
	// tied to the copy by its document hash, so what KOReader sends for it
	// later lands on them and linking the copy to a File links them. NULL
	// for every other Read-through and session, and cleared once one has a
	// Book or a File.
	//
	// What KOReader knows of the copy can arrive after its Read-throughs do,
	// which changes their title and authors with no change of Book, so the
	// Shisho app's feed now compares those too.
	hasColumn := func(ctx context.Context, tx bun.Tx) (bool, error) {
		var n int
		err := tx.NewRaw("SELECT COUNT(*) FROM pragma_table_info('read_throughs') WHERE name = 'koreader_document'").Scan(ctx, &n)
		return n > 0, errors.WithStack(err)
	}
	exec := func(ctx context.Context, tx bun.Tx, statements ...string) error {
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return errors.Wrapf(err, "run %s", statement)
			}
		}
		return nil
	}

	// The Read-through update trigger as 20261208140000 made it, comparing
	// columns.
	readThroughEntry := `(SELECT seq FROM change_log_entries
		WHERE kind = 'read_through' AND record_id = NEW.id AND user_id = NEW.user_id)`
	record := `DELETE FROM change_log_entries WHERE kind = 'read_through' AND record_id = NEW.id AND user_id = NEW.user_id;
		INSERT INTO change_log_entries (kind, record_id, user_id, deleted, changed_at)
		VALUES ('read_through', NEW.id, NEW.user_id, false, CURRENT_TIMESTAMP);`
	updateTrigger := func(columns ...string) string {
		var terms []string
		for _, column := range columns {
			terms = append(terms, fmt.Sprintf("OLD.%[1]s IS NOT NEW.%[1]s", column))
		}
		return `CREATE TRIGGER change_log_read_throughs_update AFTER UPDATE ON read_throughs WHEN ` + strings.Join(terms, " OR ") + ` BEGIN ` + record + `
			UPDATE read_throughs SET end_seq = ` + readThroughEntry + ` WHERE id = NEW.id
				AND (OLD.end_day IS NOT NEW.end_day OR OLD.outcome IS NOT NEW.outcome);
		END`
	}
	compared := []string{"user_id", "book_id", "begin_day", "end_day", "outcome", "paused"}

	// Bun records a migration, and a rollback, after it commits, so a server
	// stopped between the two runs it again.
	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if has, err := hasColumn(ctx, tx); err != nil || has {
				return err
			}
			return exec(ctx, tx,
				`ALTER TABLE read_throughs ADD COLUMN koreader_document TEXT`,
				`CREATE INDEX ix_read_throughs_koreader_document ON read_throughs (user_id, koreader_document) WHERE koreader_document IS NOT NULL`,
				`ALTER TABLE reading_sessions ADD COLUMN koreader_document TEXT`,
				`CREATE INDEX ix_reading_sessions_koreader_document ON reading_sessions (user_id, koreader_document) WHERE koreader_document IS NOT NULL`,
				// Every upload looks for a dismissed copy's rows still to group.
				`CREATE INDEX ix_koreader_page_rows_held ON koreader_page_rows (device_id, document) WHERE file_id IS NULL AND NOT grouped`,
				`DROP TRIGGER change_log_read_throughs_update`,
				updateTrigger(append(compared, "book_title", "book_authors")...),
			)
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if has, err := hasColumn(ctx, tx); err != nil || !has {
				return err
			}
			return exec(ctx, tx,
				`DROP TRIGGER change_log_read_throughs_update`,
				updateTrigger(compared...),
				`DROP INDEX IF EXISTS ix_koreader_page_rows_held`,
				`DROP INDEX IF EXISTS ix_reading_sessions_koreader_document`,
				`ALTER TABLE reading_sessions DROP COLUMN koreader_document`,
				`DROP INDEX IF EXISTS ix_read_throughs_koreader_document`,
				`ALTER TABLE read_throughs DROP COLUMN koreader_document`,
			)
		})
	}

	Migrations.MustRegister(up, down)
}
