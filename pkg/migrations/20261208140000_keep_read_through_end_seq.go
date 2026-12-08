package migrations

import (
	"context"
	"fmt"
	"strings"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// read_throughs.end_seq is the feed's seq for a Read-through when its end
	// (outcome or end day) last changed. Its entry moves for other changes
	// too, such as its Book being deleted, so the Shisho app compares this,
	// not the entry's seq, with the cursor a copy of Reading Stats reflects
	// to tell whether the copy counts the finish. The Read-through triggers
	// set it in the same body that moves the entry, so it's that entry's
	// seq. It stays out of models.ReadThrough, so no Bun write touches it.
	readThroughEntry := `(SELECT seq FROM change_log_entries
		WHERE kind = 'read_through' AND record_id = NEW.id AND user_id = NEW.user_id)`
	record := `DELETE FROM change_log_entries WHERE kind = 'read_through' AND record_id = NEW.id AND user_id = NEW.user_id;
		INSERT INTO change_log_entries (kind, record_id, user_id, deleted, changed_at)
		VALUES ('read_through', NEW.id, NEW.user_id, false, CURRENT_TIMESTAMP);`
	var terms []string
	for _, column := range []string{"user_id", "book_id", "begin_day", "end_day", "outcome", "paused"} {
		terms = append(terms, fmt.Sprintf("OLD.%[1]s IS NOT NEW.%[1]s", column))
	}
	compared := strings.Join(terms, " OR ")

	exec := func(ctx context.Context, tx bun.Tx, statements ...string) error {
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return errors.Wrapf(err, "run %s", statement)
			}
		}
		return nil
	}
	// Bun records a migration, and a rollback, after it commits, so a server
	// stopped between the two runs it again.
	hasColumn := func(ctx context.Context, tx bun.Tx) (bool, error) {
		var n int
		err := tx.NewRaw("SELECT COUNT(*) FROM pragma_table_info('read_throughs') WHERE name = 'end_seq'").Scan(ctx, &n)
		return n > 0, errors.WithStack(err)
	}

	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if has, err := hasColumn(ctx, tx); err != nil || has {
				return err
			}
			return exec(ctx, tx,
				`ALTER TABLE read_throughs ADD COLUMN end_seq INTEGER`,
				`DROP TRIGGER change_log_read_throughs_insert`,
				`DROP TRIGGER change_log_read_throughs_update`,
				`CREATE TRIGGER change_log_read_throughs_insert AFTER INSERT ON read_throughs BEGIN `+record+`
					UPDATE read_throughs SET end_seq = `+readThroughEntry+` WHERE id = NEW.id;
				END`,
				`CREATE TRIGGER change_log_read_throughs_update AFTER UPDATE ON read_throughs WHEN `+compared+` BEGIN `+record+`
					UPDATE read_throughs SET end_seq = `+readThroughEntry+` WHERE id = NEW.id
						AND (OLD.end_day IS NOT NEW.end_day OR OLD.outcome IS NOT NEW.outcome);
				END`,
				// The entries there are now are the best guess for those ended
				// before: as late as the end, or later.
				`UPDATE read_throughs SET end_seq = (SELECT seq FROM change_log_entries
					WHERE kind = 'read_through' AND record_id = read_throughs.id AND user_id = read_throughs.user_id)`,
			)
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if has, err := hasColumn(ctx, tx); err != nil || !has {
				return err
			}
			return exec(ctx, tx,
				`DROP TRIGGER change_log_read_throughs_insert`,
				`DROP TRIGGER change_log_read_throughs_update`,
				`CREATE TRIGGER change_log_read_throughs_insert AFTER INSERT ON read_throughs BEGIN `+record+` END`,
				`CREATE TRIGGER change_log_read_throughs_update AFTER UPDATE ON read_throughs WHEN `+compared+` BEGIN `+record+` END`,
				`ALTER TABLE read_throughs DROP COLUMN end_seq`,
			)
		})
	}

	Migrations.MustRegister(up, down)
}
