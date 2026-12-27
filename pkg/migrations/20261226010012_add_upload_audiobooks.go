package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// Audiobooks in an Upload (ADR 0040): the audiobook Files it proposes,
	// each made of uploaded files as its Tracks, and what an audio file's
	// tags say, which decides the File it's a Track of and its place there.
	statements := []string{
		// An audiobook File an Upload proposes. Its Tracks are the
		// upload_files pointing at it. pinned marks one the user split,
		// combined, or reordered, which Shisho never regroups, and whose
		// Tracks play in their track_position order. order_confirmed is the
		// user's answer when Shisho asked them to check the order. answer
		// says what its Tracks do when its Book has an audiobook File of the
		// same File Type and narrators, join_file_id: "tracks" joins that
		// File, in track_order, and "separate" makes another File beside it.
		// join_grouping is that File's grouping as the join found it, which
		// taking the Tracks back restores.
		`CREATE TABLE upload_audiobooks (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
			upload_id INTEGER NOT NULL REFERENCES uploads (id) ON DELETE CASCADE,
			pinned BOOLEAN NOT NULL DEFAULT FALSE,
			order_confirmed BOOLEAN NOT NULL DEFAULT FALSE,
			answer TEXT,
			join_file_id INTEGER REFERENCES files (id) ON DELETE SET NULL,
			track_order TEXT NOT NULL DEFAULT '[]',
			join_grouping TEXT
		)`,
		`CREATE INDEX ix_upload_audiobooks_upload_id ON upload_audiobooks (upload_id)`,
		`CREATE INDEX ix_upload_audiobooks_join_file_id ON upload_audiobooks (join_file_id)`,
		`ALTER TABLE upload_files ADD COLUMN upload_audiobook_id INTEGER REFERENCES upload_audiobooks (id) ON DELETE SET NULL`,
		`ALTER TABLE upload_files ADD COLUMN track_position INTEGER`,
		// What an audio file's tags say: its album, narrators (or those
		// its name gives in braces), disc and track numbers, length, and
		// own title.
		`ALTER TABLE upload_files ADD COLUMN album TEXT`,
		`ALTER TABLE upload_files ADD COLUMN narrators TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE upload_files ADD COLUMN disc_number INTEGER`,
		`ALTER TABLE upload_files ADD COLUMN track_number INTEGER`,
		`ALTER TABLE upload_files ADD COLUMN duration_seconds REAL`,
		`ALTER TABLE upload_files ADD COLUMN track_title TEXT`,
		// The Track an added audio file became, for the record.
		`ALTER TABLE upload_files ADD COLUMN track_id INTEGER REFERENCES file_tracks (id) ON DELETE SET NULL`,
		// Every library File a file is an exact copy of, or of one of whose
		// Tracks, copy_of_file_id first, so an audiobook whose Tracks are
		// also in other Files can find the one File holding all of them.
		`ALTER TABLE upload_files ADD COLUMN copy_of_file_ids TEXT NOT NULL DEFAULT '[]'`,
		`CREATE INDEX ix_upload_files_upload_audiobook_id ON upload_files (upload_audiobook_id)`,
		`CREATE INDEX ix_upload_files_track_id ON upload_files (track_id)`,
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
				`DROP INDEX IF EXISTS ix_upload_files_track_id`,
				`DROP INDEX IF EXISTS ix_upload_files_upload_audiobook_id`,
				`ALTER TABLE upload_files DROP COLUMN copy_of_file_ids`,
				`ALTER TABLE upload_files DROP COLUMN track_id`,
				`ALTER TABLE upload_files DROP COLUMN track_title`,
				`ALTER TABLE upload_files DROP COLUMN duration_seconds`,
				`ALTER TABLE upload_files DROP COLUMN track_number`,
				`ALTER TABLE upload_files DROP COLUMN disc_number`,
				`ALTER TABLE upload_files DROP COLUMN narrators`,
				`ALTER TABLE upload_files DROP COLUMN album`,
				`ALTER TABLE upload_files DROP COLUMN track_position`,
				`ALTER TABLE upload_files DROP COLUMN upload_audiobook_id`,
				`DROP TABLE IF EXISTS upload_audiobooks`,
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
