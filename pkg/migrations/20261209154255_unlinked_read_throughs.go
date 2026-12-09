package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// A Read-through with no Book is an Unlinked Read-through (ADR 0034),
	// which the user can link to a Book later. Besides the title and authors
	// a deleted Book already leaves on it, it keeps the identifiers of the
	// Book's Files (a JSON array of type and value pairs), and it can hold a
	// Rating in quarter stars, applied to the Book it's linked to when that
	// Book has none. Both stay NULL while it has a Book. Existing detached
	// Read-throughs are already unlinked ones, with no identifiers.
	hasColumn := func(ctx context.Context, tx bun.Tx) (bool, error) {
		var n int
		err := tx.NewRaw("SELECT COUNT(*) FROM pragma_table_info('read_throughs') WHERE name = 'book_identifiers'").Scan(ctx, &n)
		return n > 0, errors.WithStack(err)
	}
	exec := func(ctx context.Context, tx bun.Tx, statements ...string) error {
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return errors.Wrapf(err, "run %s", statement)
			}
		}
		return nil
	}

	// Bun records a migration, and a rollback, after it commits, so a server
	// stopped between the two runs it again.
	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if has, err := hasColumn(ctx, tx); err != nil || has {
				return err
			}
			return exec(ctx, tx,
				`ALTER TABLE read_throughs ADD COLUMN book_identifiers TEXT`,
				`ALTER TABLE read_throughs ADD COLUMN rating INTEGER CHECK (rating BETWEEN 1 AND 20)`,
			)
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if has, err := hasColumn(ctx, tx); err != nil || !has {
				return err
			}
			return exec(ctx, tx,
				`ALTER TABLE read_throughs DROP COLUMN rating`,
				`ALTER TABLE read_throughs DROP COLUMN book_identifiers`,
			)
		})
	}

	Migrations.MustRegister(up, down)
}
