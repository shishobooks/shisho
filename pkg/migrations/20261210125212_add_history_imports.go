package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	up := func(ctx context.Context, db *bun.DB) error {
		// A History Import (ADR 0034): a user's upload of a Goodreads or
		// StoryGraph export. It's a draft while the user reviews its rows,
		// at most one per user, and once applied it keeps only the service,
		// when, and counts of what it created; its rows go.
		//
		// Each row is one book of the export, parsed (data, a JSON object),
		// with the Books it matched and the user's decisions: its target (a
		// Book, unlinked, joining the identity of an existing Unlinked
		// Read-through, or skipped), whether it's confirmed, and the choices
		// its conflicts need. The uploaded file isn't kept.
		statements := []string{
			`CREATE TABLE history_imports (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
				user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
				service TEXT NOT NULL,
				status TEXT NOT NULL,
				applied_at TIMESTAMPTZ,
				read_throughs_created INTEGER NOT NULL DEFAULT 0,
				unlinked_created INTEGER NOT NULL DEFAULT 0,
				read_throughs_updated INTEGER NOT NULL DEFAULT 0,
				read_throughs_linked INTEGER NOT NULL DEFAULT 0,
				ratings_set INTEGER NOT NULL DEFAULT 0,
				rows_skipped INTEGER NOT NULL DEFAULT 0
			)`,
			`CREATE INDEX ix_history_imports_user_id ON history_imports (user_id, applied_at)`,
			// A user has at most one draft.
			`CREATE UNIQUE INDEX ux_history_imports_user_id_draft ON history_imports (user_id) WHERE status = 'draft'`,
			`CREATE TABLE history_import_rows (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				history_import_id INTEGER NOT NULL REFERENCES history_imports (id) ON DELETE CASCADE,
				position INTEGER NOT NULL,
				data TEXT NOT NULL,
				match_group TEXT NOT NULL,
				candidate_book_ids TEXT NOT NULL,
				target TEXT,
				target_book_id INTEGER REFERENCES books (id) ON DELETE SET NULL,
				target_read_through_id INTEGER REFERENCES read_throughs (id) ON DELETE SET NULL,
				-- joins_unlinked keeps that the row was pointed at an Unlinked
				-- Read-through, which a delete clearing target_read_through_id
				-- would otherwise lose.
				joins_unlinked BOOLEAN NOT NULL DEFAULT FALSE,
				confirmed BOOLEAN NOT NULL DEFAULT FALSE,
				keep_days TEXT NOT NULL DEFAULT 'book',
				duplicate TEXT NOT NULL DEFAULT 'separate',
				reference TEXT
			)`,
			`CREATE UNIQUE INDEX ux_history_import_rows_history_import_id_position ON history_import_rows (history_import_id, position)`,
			`CREATE INDEX ix_history_import_rows_target_book_id ON history_import_rows (target_book_id)`,
			`CREATE INDEX ix_history_import_rows_target_read_through_id ON history_import_rows (target_read_through_id)`,
		}
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, statement := range statements {
				if _, err := tx.ExecContext(ctx, statement); err != nil {
					return errors.WithStack(err)
				}
			}
			return nil
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, statement := range []string{`DROP TABLE IF EXISTS history_import_rows`, `DROP TABLE IF EXISTS history_imports`} {
				if _, err := tx.ExecContext(ctx, statement); err != nil {
					return errors.WithStack(err)
				}
			}
			return nil
		})
	}

	Migrations.MustRegister(up, down)
}
