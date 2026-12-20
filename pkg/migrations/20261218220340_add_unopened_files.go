package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// library_unopened_files: how many files of each extension Shisho can't
	// open a Library held at its last Scan, so the library page can say a
	// plugin opens them. Each Scan replaces a Library's rows. mime_type is
	// the type a file's contents were found to be when Shisho reads its
	// extension but the contents are another type, and '' otherwise.
	// unopened_file_dismissals: the extensions whose notice a user dismissed
	// on a Library's page.
	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			statements := []string{
				`CREATE TABLE IF NOT EXISTS library_unopened_files (
					library_id INTEGER REFERENCES libraries (id) ON DELETE CASCADE NOT NULL,
					extension TEXT NOT NULL,
					mime_type TEXT NOT NULL DEFAULT '',
					file_count INTEGER NOT NULL CHECK (file_count > 0),
					PRIMARY KEY (library_id, extension, mime_type)
				)`,
				`CREATE TABLE IF NOT EXISTS unopened_file_dismissals (
					user_id INTEGER REFERENCES users (id) ON DELETE CASCADE NOT NULL,
					library_id INTEGER REFERENCES libraries (id) ON DELETE CASCADE NOT NULL,
					extension TEXT NOT NULL,
					PRIMARY KEY (user_id, library_id, extension)
				)`,
				`CREATE INDEX IF NOT EXISTS ix_unopened_file_dismissals_library_id ON unopened_file_dismissals (library_id)`,
				// A Scan stores the counts, so one scan of every library
				// fills them in without waiting for the scheduled one. Bun
				// records a migration after it commits, so a server stopped
				// between the two runs this again: it queues nothing when
				// a scan of every library is already waiting or running.
				`INSERT INTO jobs (type, status, data, progress, created_at, updated_at)
					SELECT 'scan', 'pending', '{}', 0, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
					WHERE EXISTS (SELECT 1 FROM libraries)
					AND NOT EXISTS (SELECT 1 FROM jobs WHERE type = 'scan' AND status IN ('pending', 'in_progress') AND library_id IS NULL)`,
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
