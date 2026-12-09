package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// code_hash: the hash of the plugin's manifest and main.js at the
	// attempt, so new code under the same version tries a declined source
	// again. Existing records get '', which matches no code, so each is
	// tried once more.
	// reason: why the converter declined or gave up, for the user.
	// timeouts: how many attempts in a row ran out of time.
	up := func(ctx context.Context, db *bun.DB) error {
		for _, stmt := range []string{
			`ALTER TABLE plugin_conversions ADD COLUMN code_hash TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE plugin_conversions ADD COLUMN reason TEXT`,
			`ALTER TABLE plugin_conversions ADD COLUMN timeouts INTEGER NOT NULL DEFAULT 0`,
		} {
			if _, err := db.ExecContext(ctx, stmt); err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	}

	down := func(ctx context.Context, db *bun.DB) error {
		for _, column := range []string{"timeouts", "reason", "code_hash"} {
			if _, err := db.ExecContext(ctx, `ALTER TABLE plugin_conversions DROP COLUMN `+column); err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	}

	Migrations.MustRegister(up, down)
}
