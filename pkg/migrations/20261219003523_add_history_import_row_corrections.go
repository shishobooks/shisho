package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// A draft row of an Audible History Import keeps the user's corrections
	// to what Shisho worked out: whether listening after a finish is a
	// Read-through of its own, whether a title too brief to count is left
	// out, and whether titles on one Book combine as parts of one book. Each
	// is NULL until the user chooses, which leaves it to Shisho.
	up := func(ctx context.Context, db *bun.DB) error {
		for _, stmt := range []string{
			`ALTER TABLE history_import_rows ADD COLUMN extra_pass BOOLEAN`,
			`ALTER TABLE history_import_rows ADD COLUMN left_out BOOLEAN`,
			`ALTER TABLE history_import_rows ADD COLUMN combine_parts BOOLEAN`,
		} {
			if _, err := db.ExecContext(ctx, stmt); err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	}

	down := func(ctx context.Context, db *bun.DB) error {
		for _, stmt := range []string{
			`ALTER TABLE history_import_rows DROP COLUMN combine_parts`,
			`ALTER TABLE history_import_rows DROP COLUMN left_out`,
			`ALTER TABLE history_import_rows DROP COLUMN extra_pass`,
		} {
			if _, err := db.ExecContext(ctx, stmt); err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	}

	Migrations.MustRegister(up, down)
}
