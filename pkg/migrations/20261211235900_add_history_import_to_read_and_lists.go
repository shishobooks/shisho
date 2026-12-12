package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	up := func(ctx context.Context, db *bun.DB) error {
		// A History Import also brings in To Read and shelves as Lists.
		// excluded_shelves holds the shelves the user unticked in the draft
		// (a JSON array of names, lowercased), and the counts say what an
		// applied import added.
		statements := []string{
			`ALTER TABLE history_imports ADD COLUMN excluded_shelves TEXT NOT NULL DEFAULT '[]'`,
			`ALTER TABLE history_imports ADD COLUMN to_read_added INTEGER NOT NULL DEFAULT 0`,
			`ALTER TABLE history_imports ADD COLUMN lists_created INTEGER NOT NULL DEFAULT 0`,
			`ALTER TABLE history_imports ADD COLUMN list_entries_added INTEGER NOT NULL DEFAULT 0`,
		}
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, statement := range statements {
				if _, err := tx.ExecContext(ctx, statement); err != nil {
					return errors.WithStack(err)
				}
			}
			return nil
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		statements := []string{
			`ALTER TABLE history_imports DROP COLUMN list_entries_added`,
			`ALTER TABLE history_imports DROP COLUMN lists_created`,
			`ALTER TABLE history_imports DROP COLUMN to_read_added`,
			`ALTER TABLE history_imports DROP COLUMN excluded_shelves`,
		}
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, statement := range statements {
				if _, err := tx.ExecContext(ctx, statement); err != nil {
					return errors.WithStack(err)
				}
			}
			return nil
		})
	}

	Migrations.MustRegister(up, down)
}
