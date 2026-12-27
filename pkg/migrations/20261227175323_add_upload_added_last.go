package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// Whether the user's last change to an Upload was an Add. An Upload is
	// complete only once an Add leaves it nothing to do, so taking out what's
	// left never completes it, and the user finishes that one.
	up := func(ctx context.Context, db *bun.DB) error {
		_, err := db.ExecContext(ctx, `ALTER TABLE uploads ADD COLUMN added_last BOOLEAN NOT NULL DEFAULT FALSE`)
		return errors.WithStack(err)
	}

	down := func(ctx context.Context, db *bun.DB) error {
		_, err := db.ExecContext(ctx, `ALTER TABLE uploads DROP COLUMN added_last`)
		return errors.WithStack(err)
	}

	Migrations.MustRegister(up, down)
}
