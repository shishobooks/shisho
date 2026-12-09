package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// A KOReader copy the user dismissed keeps its reading as Unlinked
	// Read-throughs (ADR 0034), tied to the copy by its document hash, so
	// what KOReader sends for it later lands on them and linking the copy to
	// a File links them. NULL for every other Read-through, and cleared
	// once one has a Book.
	hasColumn := func(ctx context.Context, tx bun.Tx) (bool, error) {
		var n int
		err := tx.NewRaw("SELECT COUNT(*) FROM pragma_table_info('read_throughs') WHERE name = 'koreader_document'").Scan(ctx, &n)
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
				`ALTER TABLE read_throughs ADD COLUMN koreader_document TEXT`,
				`CREATE INDEX ix_read_throughs_koreader_document ON read_throughs (user_id, koreader_document) WHERE koreader_document IS NOT NULL`,
			)
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if has, err := hasColumn(ctx, tx); err != nil || !has {
				return err
			}
			return exec(ctx, tx,
				`DROP INDEX IF EXISTS ix_read_throughs_koreader_document`,
				`ALTER TABLE read_throughs DROP COLUMN koreader_document`,
			)
		})
	}

	Migrations.MustRegister(up, down)
}
