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
	columns := []struct{ name, definition string }{
		{"code_hash", "TEXT NOT NULL DEFAULT ''"},
		{"reason", "TEXT"},
		{"timeouts", "INTEGER NOT NULL DEFAULT 0"},
	}

	// The schema can be ahead of Bun's record of applied migrations when
	// the server stopped between the two, so each step checks first.
	hasColumn := func(ctx context.Context, db bun.IDB, column string) (bool, error) {
		var n int
		err := db.NewRaw("SELECT COUNT(*) FROM pragma_table_info('plugin_conversions') WHERE name = ?", column).Scan(ctx, &n)
		return n > 0, errors.WithStack(err)
	}

	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, column := range columns {
				has, err := hasColumn(ctx, tx, column.name)
				if err != nil {
					return err
				}
				if has {
					continue
				}
				if _, err := tx.ExecContext(ctx, `ALTER TABLE plugin_conversions ADD COLUMN `+column.name+` `+column.definition); err != nil {
					return errors.WithStack(err)
				}
			}
			return nil
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, column := range columns {
				has, err := hasColumn(ctx, tx, column.name)
				if err != nil {
					return err
				}
				if !has {
					continue
				}
				if _, err := tx.ExecContext(ctx, `ALTER TABLE plugin_conversions DROP COLUMN `+column.name); err != nil {
					return errors.WithStack(err)
				}
			}
			return nil
		})
	}

	Migrations.MustRegister(up, down)
}
