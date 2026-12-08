package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// What each Shisho app journal event did (ADR 0033): the Read-through it
	// made, which a delete naming the event deletes, and whether it took the
	// Book's Reading Positions back to the start. Both are NULL for an event
	// taken in before they were kept. made_read_through_id has no foreign
	// key: read_throughs ids are AUTOINCREMENT, so one deleted since names
	// nothing rather than another Read-through.
	up := func(ctx context.Context, db *bun.DB) error {
		_, err := db.ExecContext(ctx, `ALTER TABLE app_journal_events ADD COLUMN made_read_through_id INTEGER`)
		if err != nil {
			return errors.WithStack(err)
		}
		_, err = db.ExecContext(ctx, `ALTER TABLE app_journal_events ADD COLUMN reset_positions BOOLEAN`)
		return errors.WithStack(err)
	}

	down := func(ctx context.Context, db *bun.DB) error {
		_, err := db.ExecContext(ctx, `ALTER TABLE app_journal_events DROP COLUMN reset_positions`)
		if err != nil {
			return errors.WithStack(err)
		}
		_, err = db.ExecContext(ctx, `ALTER TABLE app_journal_events DROP COLUMN made_read_through_id`)
		return errors.WithStack(err)
	}

	Migrations.MustRegister(up, down)
}
