package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	up := func(ctx context.Context, db *bun.DB) error {
		// A Book a user said "Not this Book" to for an Unlinked Read-through
		// (ADR 0034). It's stored against the Read-through's identity, the
		// title, authors, and identifiers it kept (JSON arrays), rather than
		// the Read-through, so it holds for every Read-through of that
		// identity, rereads included, and outlives deleting one.
		statements := []string{
			`CREATE TABLE rejected_suggestions (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
				user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
				book_id INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
				title TEXT NOT NULL,
				authors TEXT NOT NULL,
				identifiers TEXT NOT NULL
			)`,
			// Saying "Not this Book" again for the same identity stores
			// nothing new. It also serves lookups by user.
			`CREATE UNIQUE INDEX ux_rejected_suggestions_user_id_book_id_identity ON rejected_suggestions (user_id, book_id, title, authors, identifiers)`,
			`CREATE INDEX ix_rejected_suggestions_book_id ON rejected_suggestions (book_id)`,
		}
		for _, statement := range statements {
			if _, err := db.ExecContext(ctx, statement); err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	}

	down := func(ctx context.Context, db *bun.DB) error {
		_, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS rejected_suggestions`)
		return errors.WithStack(err)
	}

	Migrations.MustRegister(up, down)
}
