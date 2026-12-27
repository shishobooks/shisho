package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// Whether an Add left an Upload nothing to do (ADR 0040). Taking out
	// what's left doesn't complete it, so the user finishes that one.
	up := func(ctx context.Context, db *bun.DB) error {
		_, err := db.ExecContext(ctx, `ALTER TABLE uploads ADD COLUMN complete BOOLEAN NOT NULL DEFAULT FALSE`)
		return errors.WithStack(err)
	}

	down := func(ctx context.Context, db *bun.DB) error {
		_, err := db.ExecContext(ctx, `ALTER TABLE uploads DROP COLUMN complete`)
		return errors.WithStack(err)
	}

	Migrations.MustRegister(up, down)
}
