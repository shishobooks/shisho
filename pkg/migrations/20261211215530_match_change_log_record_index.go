package migrations

import (
	"context"
	"regexp"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// The change log triggers find a record's entry by
	// ux_change_log_entries_record, whose columns after kind and record_id
	// are expressions: IFNULL(user_id, 0), and library_id for book_left
	// entries only. A lookup that compares the plain user_id or library_id
	// leads SQLite to ix_change_log_entries_user_id or
	// ix_change_log_entries_library_id_seq instead, which reads every entry
	// of the user or Library, so each write of a user's Read-through, Book
	// record, Reading Position, or bookmark cost more the more the user had,
	// and an import of thousands slowed with each row. Comparing the
	// index's own expressions makes the lookup a search of the unique index.
	//
	// The triggers were written by several migrations, so this rewrites each
	// one's stored SQL rather than repeating it, and only the ones named, so
	// a rollback can't touch a trigger this didn't rewrite.
	triggers := []string{"change_log_books_update_library"}
	for _, table := range []string{"bookmarks", "read_throughs", "reading_positions", "user_books"} {
		for _, event := range []string{"insert", "update", "delete"} {
			triggers = append(triggers, "change_log_"+table+"_"+event)
		}
	}
	type rewrite struct {
		from *regexp.Regexp
		to   string
	}
	fixed := []rewrite{
		{regexp.MustCompile(`\bAND user_id = (NEW|OLD)\.user_id\b`), `AND IFNULL(user_id, 0) = $1.user_id`},
		{regexp.MustCompile(`\bAND library_id = OLD\.library_id;`), `AND CASE WHEN kind = 'book_left' THEN library_id ELSE 0 END = OLD.library_id;`},
	}
	plain := []rewrite{
		{regexp.MustCompile(`\bAND IFNULL\(user_id, 0\) = (NEW|OLD)\.user_id\b`), `AND user_id = $1.user_id`},
		{regexp.MustCompile(`\bAND CASE WHEN kind = 'book_left' THEN library_id ELSE 0 END = OLD\.library_id;`), `AND library_id = OLD.library_id;`},
	}

	// Bun records a migration, and a rollback, after it commits, so a server
	// stopped between the two runs it again, which rewrites nothing.
	rewriteTriggers := func(ctx context.Context, db *bun.DB, names []string, rewrites []rewrite) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			var found []struct {
				Name string `bun:"name"`
				SQL  string `bun:"sql"`
			}
			err := tx.NewRaw(`SELECT name, sql FROM sqlite_master WHERE type = 'trigger' AND name IN (?) ORDER BY name`,
				bun.List(names)).Scan(ctx, &found)
			if err != nil {
				return errors.WithStack(err)
			}
			for _, trigger := range found {
				sql := trigger.SQL
				for _, r := range rewrites {
					sql = r.from.ReplaceAllString(sql, r.to)
				}
				if sql == trigger.SQL {
					continue
				}
				if _, err := tx.ExecContext(ctx, `DROP TRIGGER `+trigger.Name); err != nil {
					return errors.Wrapf(err, "drop %s", trigger.Name)
				}
				if _, err := tx.ExecContext(ctx, sql); err != nil {
					return errors.Wrapf(err, "create %s", trigger.Name)
				}
			}
			return nil
		})
	}

	up := func(ctx context.Context, db *bun.DB) error {
		return rewriteTriggers(ctx, db, triggers, fixed)
	}

	down := func(ctx context.Context, db *bun.DB) error {
		return rewriteTriggers(ctx, db, triggers, plain)
	}

	Migrations.MustRegister(up, down)
}
