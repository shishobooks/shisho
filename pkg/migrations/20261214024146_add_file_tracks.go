package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// An audiobook File is one or more Tracks played in order (ADR 0035).
	// Every existing main M4B File becomes a File of one Track. Its tag
	// narrators are unknown until the next Scan reads them, which is also
	// the Scan that groups split audiobooks into one File.
	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			statements := []string{
				`CREATE TABLE file_tracks (
					id INTEGER PRIMARY KEY AUTOINCREMENT,
					created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
					updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
					library_id INTEGER REFERENCES libraries (id) ON DELETE CASCADE NOT NULL,
					file_id INTEGER REFERENCES files (id) ON DELETE CASCADE NOT NULL,
					sort_order INTEGER NOT NULL CHECK (sort_order >= 1),
					filepath TEXT NOT NULL,
					filesize_bytes INTEGER NOT NULL DEFAULT 0,
					file_modified_at TIMESTAMP,
					duration_seconds REAL NOT NULL DEFAULT 0 CHECK (duration_seconds >= 0),
					codec TEXT,
					bitrate_bps INTEGER,
					sample_rate_hz INTEGER,
					channels INTEGER,
					title TEXT,
					disc_number INTEGER,
					track_number INTEGER,
					narrators TEXT
				)`,
				`CREATE UNIQUE INDEX ux_file_tracks_library_id_filepath ON file_tracks (library_id, filepath)`,
				`CREATE INDEX ix_file_tracks_file_id_sort_order ON file_tracks (file_id, sort_order)`,
				`ALTER TABLE files ADD COLUMN grouping TEXT NOT NULL DEFAULT 'automatic'`,
				`ALTER TABLE files ADD COLUMN file_role_source TEXT`,
				`INSERT INTO file_tracks (created_at, updated_at, library_id, file_id, sort_order, filepath, filesize_bytes, file_modified_at, duration_seconds, codec, bitrate_bps)
					SELECT created_at, CURRENT_TIMESTAMP, library_id, id, 1, filepath, filesize_bytes, file_modified_at, MAX(COALESCE(audiobook_duration_seconds, 0), 0), audiobook_codec, audiobook_bitrate_bps
					FROM files WHERE file_type = 'm4b' AND file_role = 'main'`,
			}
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
			statements := []string{
				`DROP TABLE IF EXISTS file_tracks`,
				`ALTER TABLE files DROP COLUMN file_role_source`,
				`ALTER TABLE files DROP COLUMN grouping`,
			}
			for _, statement := range statements {
				if _, err := tx.ExecContext(ctx, statement); err != nil {
					return errors.WithStack(err)
				}
			}
			return nil
		})
	}

	Migrations.MustRegister(up, down)
}
