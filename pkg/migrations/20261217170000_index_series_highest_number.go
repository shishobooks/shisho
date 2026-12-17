package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// Download names pad a series' numbers to its highest one, which every
	// book loaded with its series looks up (books.LoadBookSeries). With the
	// expression indexed, SQLite reads that maximum off the index instead of
	// walking the series for each membership loaded.
	up := func(ctx context.Context, db *bun.DB) error {
		_, err := db.ExecContext(ctx, `CREATE INDEX ix_book_series_series_id_highest_number ON book_series (series_id, COALESCE(series_number_end, series_number))`)
		return errors.WithStack(err)
	}

	down := func(ctx context.Context, db *bun.DB) error {
		_, err := db.ExecContext(ctx, `DROP INDEX IF EXISTS ix_book_series_series_id_highest_number`)
		return errors.WithStack(err)
	}

	Migrations.MustRegister(up, down)
}
