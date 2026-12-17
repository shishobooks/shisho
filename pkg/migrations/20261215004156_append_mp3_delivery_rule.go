package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// MP3 Files are now delivered with Shisho's metadata, so every customized
	// Delivery Rules list gains "MP3 as MP3" at its end. Lists following the
	// built-in rules or a preset have no rows and pick MP3 up from code.
	// Kobo, Kindle, and KOReader Devices can't receive an MP3, and a list
	// that already names MP3 keeps its own rule, which also makes a second
	// run, after a server stopped before Bun recorded the first, add nothing.
	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, statement := range []string{
				`INSERT INTO user_delivery_rules (user_id, source_file_type, delivered_file_type, position)
				SELECT user_id, 'mp3', 'mp3', MAX(position) + 1
				FROM user_delivery_rules
				GROUP BY user_id
				HAVING SUM(source_file_type = 'mp3') = 0`,
				`INSERT INTO device_delivery_rules (device_id, source_file_type, delivered_file_type, position)
				SELECT r.device_id, 'mp3', 'mp3', MAX(r.position) + 1
				FROM device_delivery_rules r
				JOIN devices d ON d.id = r.device_id
				WHERE d.delivery_rules_mode = 'custom'
					AND d.device_type NOT IN ('kobo', 'kindle', 'koreader')
				GROUP BY r.device_id
				HAVING SUM(r.source_file_type = 'mp3') = 0`,
			} {
				if _, err := tx.ExecContext(ctx, statement); err != nil {
					return errors.Wrapf(err, "run %s", statement)
				}
			}
			return nil
		})
	}

	// The rule stays on rollback: the server before this migration already
	// knows MP3, and a rule the user added by hand looks the same.
	down := func(_ context.Context, _ *bun.DB) error {
		return nil
	}

	Migrations.MustRegister(up, down)
}
