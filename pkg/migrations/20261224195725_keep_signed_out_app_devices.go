package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			statements := []string{
				// Signing out of the Shisho app keeps its Device, with
				// signed_out_at set and a credential nobody holds, so its
				// Reading Sessions keep naming it and the installation's next
				// sign-in takes it back. NULL is signed in, and for every
				// other Device type.
				`ALTER TABLE devices ADD COLUMN signed_out_at TIMESTAMP`,
				// Signing out used to delete the Device, which left its
				// Reading Sessions naming none. Name on each the Device its
				// installation signed in as since, the newest when it signed
				// in more than once. Sessions of an installation that never
				// came back keep naming none, until it signs in again.
				`UPDATE reading_sessions SET source_device_id = (
					SELECT d.id FROM app_journal_sessions AS ajs
					JOIN devices AS d ON d.user_id = ajs.user_id AND d.installation_id = ajs.installation_id
					WHERE ajs.reading_session_id = reading_sessions.id AND d.device_type = 'shisho_app'
					ORDER BY d.created_at DESC, d.id DESC LIMIT 1
				)
				WHERE source_device_id IS NULL AND id IN (
					SELECT ajs.reading_session_id FROM app_journal_sessions AS ajs
					JOIN devices AS d ON d.user_id = ajs.user_id AND d.installation_id = ajs.installation_id
					WHERE d.device_type = 'shisho_app'
				)`,
			}
			for _, stmt := range statements {
				if _, err := tx.ExecContext(ctx, stmt); err != nil {
					return errors.WithStack(err)
				}
			}
			return nil
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			statements := []string{
				// Older code would list a signed-out Device as signed in, so
				// it goes as signing out used to delete it, and its Reading
				// Sessions name none again. Sessions named again keep their
				// Device, which older code reads the same way.
				`DELETE FROM devices WHERE signed_out_at IS NOT NULL`,
				`ALTER TABLE devices DROP COLUMN signed_out_at`,
			}
			for _, stmt := range statements {
				if _, err := tx.ExecContext(ctx, stmt); err != nil {
					return errors.WithStack(err)
				}
			}
			return nil
		})
	}

	Migrations.MustRegister(up, down)
}
