package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// The Shisho app's feed now gives a KOReader or Kobo place in an EPUB as
	// a CFI, where it gave none before, so the app opens at that reader's
	// exact spot. An installation that already downloaded such a place
	// would keep the one without a CFI until that reader moves, so each is
	// moved to the end of the change log to be sent again. Run again after
	// an interrupted record, it only sends them once more.
	translatable := `SELECT rp.file_id, rp.user_id FROM reading_positions rp
		JOIN files f ON f.id = rp.file_id
		WHERE (rp.xpointer IS NOT NULL OR rp.kobo_span IS NOT NULL) AND f.file_type IN ('epub', 'kepub')`

	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, statement := range []string{
				`DELETE FROM change_log_entries WHERE kind = 'reading_position'
					AND (record_id, user_id) IN (` + translatable + `)`,
				`INSERT INTO change_log_entries (kind, record_id, user_id, deleted, changed_at)
					SELECT 'reading_position', t.file_id, t.user_id, FALSE, CURRENT_TIMESTAMP
					FROM (` + translatable + `) t
					JOIN reading_positions rp ON rp.file_id = t.file_id AND rp.user_id = t.user_id
					ORDER BY rp.occurred_at`,
			} {
				if _, err := tx.ExecContext(ctx, statement); err != nil {
					return errors.Wrapf(err, "run %s", statement)
				}
			}
			return nil
		})
	}

	// Going back sends nothing again: the places are the same, only later
	// in the log.
	down := func(context.Context, *bun.DB) error { return nil }

	Migrations.MustRegister(up, down)
}
