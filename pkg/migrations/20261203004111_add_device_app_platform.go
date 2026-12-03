package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// A Shisho app Device's platform, "ios" or "android", as the app
	// reports it, so the Device list can name the app. NULL until an app
	// that reports it signs in or syncs.
	up := func(ctx context.Context, db *bun.DB) error {
		_, err := db.ExecContext(ctx, `ALTER TABLE devices ADD COLUMN app_platform TEXT`)
		return errors.WithStack(err)
	}

	down := func(ctx context.Context, db *bun.DB) error {
		_, err := db.ExecContext(ctx, `ALTER TABLE devices DROP COLUMN app_platform`)
		return errors.WithStack(err)
	}

	Migrations.MustRegister(up, down)
}
