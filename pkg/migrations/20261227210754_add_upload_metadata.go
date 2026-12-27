package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// How an Upload's Books get their metadata once they're added: Identify,
	// where the user goes through the matches, or Automatic, which applies
	// the result a Scan would pick (ADR 0040).
	statements := []string{
		// The user's last choice, which new Books of the Upload, and the
		// next Upload, start on.
		`ALTER TABLE uploads ADD COLUMN metadata TEXT NOT NULL DEFAULT 'identify'`,
		`ALTER TABLE upload_books ADD COLUMN metadata TEXT NOT NULL DEFAULT 'identify'`,
		// A File's own choice, null when it follows its Book's.
		`ALTER TABLE upload_files ADD COLUMN metadata TEXT`,
		// Each File an Upload added, from when its Book is added until its
		// metadata is settled: listed for Identify, or waiting for its turn
		// to be filled in automatically, and then what happened.
		`CREATE TABLE upload_metadata (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
			upload_id INTEGER NOT NULL REFERENCES uploads (id) ON DELETE CASCADE,
			upload_book_id INTEGER NOT NULL REFERENCES upload_books (id) ON DELETE CASCADE,
			file_id INTEGER NOT NULL REFERENCES files (id) ON DELETE CASCADE,
			-- position is its turn within its Book: Files to identify
			-- first, ebooks before audiobooks.
			position INTEGER NOT NULL,
			mode TEXT NOT NULL,
			state TEXT NOT NULL,
			-- sets_book marks the first File of a new Book, which can set
			-- the Book's fields; the others change only their own.
			sets_book BOOLEAN NOT NULL DEFAULT FALSE,
			-- The plugin whose result filled it in automatically, with its
			-- score, or why it couldn't be.
			plugin_scope TEXT,
			plugin_id TEXT,
			plugin_name TEXT,
			confidence REAL,
			error TEXT
		)`,
		`CREATE UNIQUE INDEX ux_upload_metadata_upload_id_file_id ON upload_metadata (upload_id, file_id)`,
		`CREATE INDEX ix_upload_metadata_upload_book_id ON upload_metadata (upload_book_id)`,
		`CREATE INDEX ix_upload_metadata_file_id ON upload_metadata (file_id)`,
		`CREATE INDEX ix_upload_metadata_state ON upload_metadata (state)`,
	}

	up := func(ctx context.Context, db *bun.DB) error {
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
			for _, statement := range []string{
				`DROP TABLE upload_metadata`,
				`ALTER TABLE upload_files DROP COLUMN metadata`,
				`ALTER TABLE upload_books DROP COLUMN metadata`,
				`ALTER TABLE uploads DROP COLUMN metadata`,
			} {
				if _, err := tx.ExecContext(ctx, statement); err != nil {
					return errors.WithStack(err)
				}
			}
			return nil
		})
	}

	Migrations.MustRegister(up, down)
}
