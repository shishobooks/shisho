package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	up := func(ctx context.Context, db *bun.DB) error {
		// A CrossPoint or CrossInk Device's two latest pulls of a document
		// since its last push, which say when it opened the book again.
		for _, column := range []string{"last_pull_at", "prior_pull_at"} {
			if _, err := db.ExecContext(ctx, `ALTER TABLE koreader_pulls ADD COLUMN `+column+` TIMESTAMP`); err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	}

	down := func(ctx context.Context, db *bun.DB) error {
		for _, column := range []string{"prior_pull_at", "last_pull_at"} {
			if _, err := db.ExecContext(ctx, `ALTER TABLE koreader_pulls DROP COLUMN `+column); err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	}

	Migrations.MustRegister(up, down)
}
