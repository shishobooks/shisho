package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// Bun records a migration after it commits, so a server stopped between
	// the two runs it again on its next start, either way.
	hasColumn := func(ctx context.Context, db bun.IDB) (bool, error) {
		var n int
		err := db.NewRaw("SELECT COUNT(*) FROM pragma_table_info('files') WHERE name = 'drm_check_pending'").Scan(ctx, &n)
		return n > 0, errors.WithStack(err)
	}

	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if has, err := hasColumn(ctx, tx); err != nil || has {
				return err
			}
			for _, statement := range []string{
				// Whether a scan that skips the unchanged File still checks
				// it for DRM. New Files are checked as they're parsed.
				"ALTER TABLE files ADD COLUMN drm_check_pending BOOLEAN NOT NULL DEFAULT FALSE",
				// Earlier versions imported DRM-protected EPUBs (ADR 0031),
				// so the first scan checks every one already in a library.
				// Supplements are never parsed. No PDF needs it: one with a
				// store's security handler never parsed, so it was never
				// imported, and one that replaced an imported PDF left its
				// size and mtime stale, so every scan parses it again.
				"UPDATE files SET drm_check_pending = TRUE WHERE file_role = 'main' AND file_type = 'epub'",
			} {
				if _, err := tx.ExecContext(ctx, statement); err != nil {
					return errors.Wrapf(err, "run %s", statement)
				}
			}
			return nil
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		if has, err := hasColumn(ctx, db); err != nil || !has {
			return err
		}
		_, err := db.ExecContext(ctx, "ALTER TABLE files DROP COLUMN drm_check_pending")
		return errors.WithStack(err)
	}

	Migrations.MustRegister(up, down)
}
