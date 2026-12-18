package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// plugins.delete_originals: the admin's choice to have Shisho delete a
	// converter's sources once their outputs are imported (ADR 0038). Off
	// for every plugin.
	// plugin_conversions.output_placed: whether Shisho moved the output into
	// place itself (true) or found a file of that name already there
	// (false). Existing records get NULL, unknown, so their sources are
	// never deleted.
	// plugin_conversions.output_size and output_modified_at: the output as
	// Shisho placed it, so a different file put at its path later never
	// counts as the copy.
	columns := []struct{ table, name, definition string }{
		{"plugins", "delete_originals", "BOOLEAN NOT NULL DEFAULT false"},
		{"plugin_conversions", "output_placed", "BOOLEAN"},
		{"plugin_conversions", "output_size", "INTEGER"},
		{"plugin_conversions", "output_modified_at", "TIMESTAMP"},
	}

	// The schema can be ahead of Bun's record of applied migrations when
	// the server stopped between the two, so each step checks first.
	hasColumn := func(ctx context.Context, db bun.IDB, table, column string) (bool, error) {
		var n int
		err := db.NewRaw("SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?", table, column).Scan(ctx, &n)
		return n > 0, errors.WithStack(err)
	}

	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, column := range columns {
				has, err := hasColumn(ctx, tx, column.table, column.name)
				if err != nil {
					return err
				}
				if has {
					continue
				}
				if _, err := tx.ExecContext(ctx, `ALTER TABLE `+column.table+` ADD COLUMN `+column.name+` `+column.definition); err != nil {
					return errors.WithStack(err)
				}
			}
			return nil
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, column := range columns {
				has, err := hasColumn(ctx, tx, column.table, column.name)
				if err != nil {
					return err
				}
				if !has {
					continue
				}
				if _, err := tx.ExecContext(ctx, `ALTER TABLE `+column.table+` DROP COLUMN `+column.name); err != nil {
					return errors.WithStack(err)
				}
			}
			return nil
		})
	}

	Migrations.MustRegister(up, down)
}
