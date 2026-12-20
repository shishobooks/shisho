package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// The app protocol a Shisho app Device last spoke, from the header on
	// each of its requests, since what it can see of the catalog depends on
	// it (ADR 0037). NULL until it next signs in or syncs.
	up := func(ctx context.Context, db *bun.DB) error {
		_, err := db.ExecContext(ctx, `ALTER TABLE devices ADD COLUMN app_protocol INTEGER`)
		return errors.WithStack(err)
	}

	down := func(ctx context.Context, db *bun.DB) error {
		_, err := db.ExecContext(ctx, `ALTER TABLE devices DROP COLUMN app_protocol`)
		return errors.WithStack(err)
	}

	Migrations.MustRegister(up, down)
}
