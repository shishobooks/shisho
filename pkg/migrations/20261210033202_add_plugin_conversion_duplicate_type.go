package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// duplicate_type: the File Type of an output dropped because another
	// converter already made that type from the source. The drop is
	// remembered only while that type still is.
	hasColumn := func(ctx context.Context, db bun.IDB) (bool, error) {
		var n int
		err := db.NewRaw("SELECT COUNT(*) FROM pragma_table_info('plugin_conversions') WHERE name = 'duplicate_type'").Scan(ctx, &n)
		return n > 0, errors.WithStack(err)
	}

	// Bun records a migration after it commits, so a server stopped between
	// the two runs it again on its next start, either way.
	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if has, err := hasColumn(ctx, tx); err != nil || has {
				return err
			}
			_, err := tx.ExecContext(ctx, `ALTER TABLE plugin_conversions ADD COLUMN duplicate_type TEXT`)
			return errors.WithStack(err)
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if has, err := hasColumn(ctx, tx); err != nil || !has {
				return err
			}
			_, err := tx.ExecContext(ctx, `ALTER TABLE plugin_conversions DROP COLUMN duplicate_type`)
			return errors.WithStack(err)
		})
	}

	Migrations.MustRegister(up, down)
}
