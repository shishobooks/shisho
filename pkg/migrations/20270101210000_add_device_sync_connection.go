package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	up := func(ctx context.Context, db *bun.DB) error {
		// When a Device last reached Shisho through KOReader's progress sync.
		_, err := db.ExecContext(ctx, `ALTER TABLE devices ADD COLUMN sync_last_connected_at TIMESTAMP`)
		return errors.WithStack(err)
	}

	down := func(ctx context.Context, db *bun.DB) error {
		_, err := db.ExecContext(ctx, `ALTER TABLE devices DROP COLUMN sync_last_connected_at`)
		return errors.WithStack(err)
	}

	Migrations.MustRegister(up, down)
}
