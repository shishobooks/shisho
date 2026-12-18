package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// library_unopened_files: how many files of each extension Shisho can't
	// open a Library held at its last Scan, so the library page can say a
	// plugin opens them. Each Scan replaces a Library's rows.
	// unopened_file_dismissals: the extensions whose notice a user dismissed
	// on a Library's page.
	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			statements := []string{
				`CREATE TABLE IF NOT EXISTS library_unopened_files (
					library_id INTEGER REFERENCES libraries (id) ON DELETE CASCADE NOT NULL,
					extension TEXT NOT NULL,
					file_count INTEGER NOT NULL CHECK (file_count > 0),
					PRIMARY KEY (library_id, extension)
				)`,
				`CREATE TABLE IF NOT EXISTS unopened_file_dismissals (
					user_id INTEGER REFERENCES users (id) ON DELETE CASCADE NOT NULL,
					library_id INTEGER REFERENCES libraries (id) ON DELETE CASCADE NOT NULL,
					extension TEXT NOT NULL,
					PRIMARY KEY (user_id, library_id, extension)
				)`,
				`CREATE INDEX IF NOT EXISTS ix_unopened_file_dismissals_library_id ON unopened_file_dismissals (library_id)`,
			}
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
				`DROP TABLE IF EXISTS unopened_file_dismissals`,
				`DROP TABLE IF EXISTS library_unopened_files`,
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
