package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// Importing the same history again adds only what isn't there (ADR
	// 0034), so a Read-through keeps what the user decided about it by hand:
	//
	//   - known_as: the identities (JSON objects of title, authors, and
	//     identifiers) of import rows and Unlinked Read-throughs the user
	//     matched to it themselves, which a later import of the same book
	//     finds it by.
	//   - merged_passes: passes (JSON objects of outcome, begin_day, and
	//     end_day) the user said are this one but whose days it didn't
	//     keep, which a later import pairs with it rather than adding again.
	//   - outlives_copy: a KOReader copy's Read-through that also holds a
	//     pass from somewhere else, such as a History Import, which deleting
	//     the copy's reading history unties from the copy rather than
	//     deleting.
	//
	// A draft History Import's day and duplicate choices move from one per
	// row to one per pass of the row: pass_choices is a JSON array of
	// {keep_days, duplicate}, one for each of the row's passes, taking the
	// row's choice for each.
	hasColumn := func(ctx context.Context, tx bun.Tx) (bool, error) {
		var n int
		err := tx.NewRaw("SELECT COUNT(*) FROM pragma_table_info('history_import_rows') WHERE name = 'pass_choices'").Scan(ctx, &n)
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

	// Bun records a migration, and a rollback, after it commits, so a server
	// stopped between the two runs it again.
	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if has, err := hasColumn(ctx, tx); err != nil || has {
				return err
			}
			return exec(ctx, tx,
				`ALTER TABLE read_throughs ADD COLUMN known_as TEXT`,
				`ALTER TABLE read_throughs ADD COLUMN merged_passes TEXT`,
				`ALTER TABLE read_throughs ADD COLUMN outlives_copy BOOLEAN NOT NULL DEFAULT false`,
				`ALTER TABLE history_import_rows ADD COLUMN pass_choices TEXT NOT NULL DEFAULT '[]'`,
				// The row's choices are selected as columns of the inner query,
				// or SQLite takes the aggregate for the UPDATE's own.
				`UPDATE history_import_rows SET pass_choices = (
					SELECT json_group_array(json_object('keep_days', k, 'duplicate', d))
					FROM (SELECT history_import_rows.keep_days AS k, history_import_rows.duplicate AS d
						FROM json_each(history_import_rows.data, '$.passes'))
				)`,
				`ALTER TABLE history_import_rows DROP COLUMN keep_days`,
				`ALTER TABLE history_import_rows DROP COLUMN duplicate`,
			)
		})
	}

	// A row keeps the choice of its first pass.
	down := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if has, err := hasColumn(ctx, tx); err != nil || !has {
				return err
			}
			return exec(ctx, tx,
				`ALTER TABLE history_import_rows ADD COLUMN keep_days TEXT NOT NULL DEFAULT 'book'`,
				`ALTER TABLE history_import_rows ADD COLUMN duplicate TEXT NOT NULL DEFAULT 'separate'`,
				`UPDATE history_import_rows SET
					keep_days = COALESCE(json_extract(pass_choices, '$[0].keep_days'), 'book'),
					duplicate = COALESCE(json_extract(pass_choices, '$[0].duplicate'), 'separate')`,
				`ALTER TABLE history_import_rows DROP COLUMN pass_choices`,
				`ALTER TABLE read_throughs DROP COLUMN outlives_copy`,
				`ALTER TABLE read_throughs DROP COLUMN merged_passes`,
				`ALTER TABLE read_throughs DROP COLUMN known_as`,
			)
		})
	}

	Migrations.MustRegister(up, down)
}
