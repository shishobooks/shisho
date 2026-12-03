package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// One record per input converter plugin and source path, so a scan can
	// skip a source the plugin already converted or declined. Deleted with
	// the plugin.
	up := func(ctx context.Context, db *bun.DB) error {
		_, err := db.ExecContext(ctx, `
			CREATE TABLE plugin_conversions (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				scope TEXT NOT NULL,
				plugin_id TEXT NOT NULL,
				source_path TEXT NOT NULL,
				source_size INTEGER NOT NULL,
				source_modified_at TIMESTAMP NOT NULL,
				plugin_version TEXT NOT NULL,
				settings_hash TEXT NOT NULL,
				outcome TEXT NOT NULL,
				output_path TEXT,
				created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
				updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
				FOREIGN KEY (scope, plugin_id) REFERENCES plugins(scope, id) ON DELETE CASCADE
			)
		`)
		if err != nil {
			return errors.WithStack(err)
		}
		_, err = db.ExecContext(ctx, `CREATE UNIQUE INDEX ux_plugin_conversions_plugin_source ON plugin_conversions (scope, plugin_id, source_path)`)
		if err != nil {
			return errors.WithStack(err)
		}
		// Organizing rewrites both paths when it moves a file or folder.
		_, err = db.ExecContext(ctx, `CREATE INDEX ix_plugin_conversions_source_path ON plugin_conversions (source_path)`)
		if err != nil {
			return errors.WithStack(err)
		}
		_, err = db.ExecContext(ctx, `CREATE INDEX ix_plugin_conversions_output_path ON plugin_conversions (output_path)`)
		return errors.WithStack(err)
	}

	down := func(ctx context.Context, db *bun.DB) error {
		_, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS plugin_conversions`)
		return errors.WithStack(err)
	}

	Migrations.MustRegister(up, down)
}
