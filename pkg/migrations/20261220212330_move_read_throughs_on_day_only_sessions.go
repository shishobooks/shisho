package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// A Read-through's document in the Shisho app's feed carries when it was
	// last read, which a Reading Session that knows only its day (ADR 0039)
	// can be, since listening imported from Audible logs no position updates.
	// Adding, moving, laying out again, or deleting such a Session moves the
	// Read-throughs it was and is on, as a position update does. A Session
	// with a real time leaves them alone: its position updates carry it.
	// Read-throughs that already have such Sessions move once, so an app
	// that synced them before gets the new time.
	//
	// move moves the entries of the Read-throughs whose ids the expressions
	// list, when dayOnly holds, skipping any that no longer exist or are null.
	// An update trigger's WHEN only compares columns, so an update checks that
	// the Session knows only its day here.
	move := func(ids, dayOnly string) string {
		return `DELETE FROM change_log_entries WHERE kind = 'read_through' AND (` + dayOnly + `)
				AND record_id IN (SELECT id FROM read_throughs WHERE id IN (` + ids + `));
			INSERT INTO change_log_entries (kind, record_id, user_id, deleted, changed_at)
			SELECT 'read_through', id, user_id, FALSE, CURRENT_TIMESTAMP FROM read_throughs
				WHERE (` + dayOnly + `) AND id IN (` + ids + `);`
	}
	withDayOnly := `SELECT read_through_id FROM reading_sessions WHERE session_day IS NOT NULL AND read_through_id IS NOT NULL`

	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, stmt := range []string{
				`DROP TRIGGER IF EXISTS change_log_reading_sessions_insert`,
				`DROP TRIGGER IF EXISTS change_log_reading_sessions_update`,
				`DROP TRIGGER IF EXISTS change_log_reading_sessions_delete`,
				`CREATE TRIGGER change_log_reading_sessions_insert AFTER INSERT ON reading_sessions
					WHEN NEW.session_day IS NOT NULL AND NEW.read_through_id IS NOT NULL
					BEGIN ` + move("NEW.read_through_id", "TRUE") + ` END`,
				`CREATE TRIGGER change_log_reading_sessions_update AFTER UPDATE ON reading_sessions
					WHEN OLD.read_through_id IS NOT NEW.read_through_id OR OLD.file_id IS NOT NEW.file_id OR OLD.ended_at IS NOT NEW.ended_at OR OLD.session_day IS NOT NEW.session_day
					BEGIN ` + move("OLD.read_through_id, NEW.read_through_id", "OLD.session_day IS NOT NULL OR NEW.session_day IS NOT NULL") + ` END`,
				`CREATE TRIGGER change_log_reading_sessions_delete AFTER DELETE ON reading_sessions
					WHEN OLD.session_day IS NOT NULL AND OLD.read_through_id IS NOT NULL
					BEGIN ` + move("OLD.read_through_id", "TRUE") + ` END`,
				// The Last read of a Read-through reads its latest such Session
				// without going through its timed ones.
				`CREATE INDEX IF NOT EXISTS ix_reading_sessions_read_through_id_ended_at_day_only
					ON reading_sessions (read_through_id, ended_at) WHERE session_day IS NOT NULL`,
				`DELETE FROM change_log_entries WHERE kind = 'read_through' AND record_id IN (` + withDayOnly + `)`,
				`INSERT INTO change_log_entries (kind, record_id, user_id, deleted, changed_at)
					SELECT 'read_through', id, user_id, FALSE, CURRENT_TIMESTAMP FROM read_throughs WHERE id IN (` + withDayOnly + `)`,
			} {
				if _, err := tx.ExecContext(ctx, stmt); err != nil {
					return errors.Wrapf(err, "run %s", stmt)
				}
			}
			return nil
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, stmt := range []string{
				`DROP INDEX IF EXISTS ix_reading_sessions_read_through_id_ended_at_day_only`,
				`DROP TRIGGER IF EXISTS change_log_reading_sessions_delete`,
				`DROP TRIGGER IF EXISTS change_log_reading_sessions_update`,
				`DROP TRIGGER IF EXISTS change_log_reading_sessions_insert`,
			} {
				if _, err := tx.ExecContext(ctx, stmt); err != nil {
					return errors.WithStack(err)
				}
			}
			return nil
		})
	}

	Migrations.MustRegister(up, down)
}
