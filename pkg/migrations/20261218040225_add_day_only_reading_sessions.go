package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// A Reading Session from an Audible History Import knows only its day
	// (ADR 0039), which session_day holds; its started_at and ended_at are
	// placeholders. import_key names the stretch of listening it came from,
	// so importing the same export again skips it. A draft row keeps its
	// title's stretches until it's applied, and an applied import counts the
	// Reading Sessions it added.
	up := func(ctx context.Context, db *bun.DB) error {
		for _, stmt := range []string{
			`ALTER TABLE reading_sessions ADD COLUMN session_day TEXT`,
			`ALTER TABLE reading_sessions ADD COLUMN import_key TEXT`,
			`CREATE UNIQUE INDEX ux_reading_sessions_user_id_import_key ON reading_sessions (user_id, import_key) WHERE import_key IS NOT NULL`,
			`CREATE INDEX ix_reading_sessions_user_id_session_day ON reading_sessions (user_id, session_day) WHERE session_day IS NOT NULL`,
			`ALTER TABLE history_import_rows ADD COLUMN stretches TEXT NOT NULL DEFAULT '[]'`,
			`ALTER TABLE history_imports ADD COLUMN sessions_created INTEGER NOT NULL DEFAULT 0`,
		} {
			if _, err := db.ExecContext(ctx, stmt); err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	}

	down := func(ctx context.Context, db *bun.DB) error {
		for _, stmt := range []string{
			`DROP INDEX IF EXISTS ix_reading_sessions_user_id_session_day`,
			`DROP INDEX IF EXISTS ux_reading_sessions_user_id_import_key`,
			`ALTER TABLE reading_sessions DROP COLUMN import_key`,
			`ALTER TABLE reading_sessions DROP COLUMN session_day`,
			`ALTER TABLE history_import_rows DROP COLUMN stretches`,
			`ALTER TABLE history_imports DROP COLUMN sessions_created`,
		} {
			if _, err := db.ExecContext(ctx, stmt); err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	}

	Migrations.MustRegister(up, down)
}
