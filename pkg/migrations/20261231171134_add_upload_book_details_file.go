package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// details_file_id is the file of an Upload's Book the user chose to set
	// the Book's details, null to leave it to Shisho.
	statements := []string{
		`ALTER TABLE upload_books ADD COLUMN details_file_id INTEGER REFERENCES upload_files (id) ON DELETE SET NULL`,
		`CREATE INDEX ix_upload_books_details_file_id ON upload_books (details_file_id)`,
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
				`DROP INDEX IF EXISTS ix_upload_books_details_file_id`,
				`ALTER TABLE upload_books DROP COLUMN details_file_id`,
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
