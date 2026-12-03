package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			// Bun records a migration after it commits, so a server stopped
			// between the two runs it again on its next start.
			var n int
			if err := tx.NewRaw("SELECT COUNT(*) FROM pragma_table_info('files') WHERE name = 'drm_check_pending'").Scan(ctx, &n); err != nil {
				return errors.WithStack(err)
			}
			if n > 0 {
				return nil
			}
			for _, statement := range []string{
				// Whether a scan that skips the unchanged File still checks
				// it for DRM. New Files are checked as they're parsed.
				"ALTER TABLE files ADD COLUMN drm_check_pending BOOLEAN NOT NULL DEFAULT FALSE",
				// Earlier versions imported DRM-protected EPUBs and PDFs
				// (ADR 0031), so the first scan checks every one already in
				// a library. Supplements are never parsed.
				"UPDATE files SET drm_check_pending = TRUE WHERE file_role = 'main' AND file_type IN ('epub', 'pdf')",
			} {
				if _, err := tx.ExecContext(ctx, statement); err != nil {
					return errors.Wrapf(err, "run %s", statement)
				}
			}
			return nil
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		_, err := db.ExecContext(ctx, "ALTER TABLE files DROP COLUMN drm_check_pending")
		return errors.WithStack(err)
	}

	Migrations.MustRegister(up, down)
}
