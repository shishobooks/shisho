package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// A role's description says what it allows, so its name doesn't have to.
	// The built-in roles get one; custom roles start without, since only
	// their admin knows what they're for. Admins can edit every role's.
	builtIn := []struct{ name, description string }{
		{"admin", "Everything, including users, plugins, and server settings."},
		{"editor", "Edit, merge, and delete books, series, and people, and manage libraries."},
		{"viewer", "Browse, read, and listen, without changing the library."},
	}

	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if _, err := tx.ExecContext(ctx, `ALTER TABLE roles ADD COLUMN description TEXT`); err != nil {
				return errors.WithStack(err)
			}
			for _, role := range builtIn {
				if _, err := tx.ExecContext(ctx,
					`UPDATE roles SET description = ? WHERE name = ? AND is_system = TRUE`,
					role.description, role.name); err != nil {
					return errors.WithStack(err)
				}
			}
			return nil
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		_, err := db.ExecContext(ctx, `ALTER TABLE roles DROP COLUMN description`)
		return errors.WithStack(err)
	}

	Migrations.MustRegister(up, down)
}
