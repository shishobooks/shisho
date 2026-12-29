package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// target_book_id is the Book in a library an Upload's Book joins, as it
	// was when the user's choice for the match was made, so joining another
	// drops that choice.
	statements := []string{
		`ALTER TABLE upload_matches ADD COLUMN target_book_id INTEGER REFERENCES books (id) ON DELETE SET NULL`,
		`CREATE INDEX ix_upload_matches_target_book_id ON upload_matches (target_book_id)`,
	}

	up := func(ctx context.Context, db *bun.DB) error {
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
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, statement := range []string{
				`DROP INDEX IF EXISTS ix_upload_matches_target_book_id`,
				`ALTER TABLE upload_matches DROP COLUMN target_book_id`,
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
