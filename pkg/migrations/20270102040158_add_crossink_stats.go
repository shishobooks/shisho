package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	up := func(ctx context.Context, db *bun.DB) error {
		for _, statement := range []string{
			// Each session a CrossInk Device's stats sync sent, and the
			// Reading Session it's part of. The reader sends a session again,
			// under the same id, until Shisho acknowledges it, and a
			// checkpoint of one still running again with more time. A session
			// the user deleted keeps its row, with no Reading Session, so a
			// retry doesn't bring it back. The reader splits a sitting into
			// several sessions, which make one Reading Session, so each
			// keeps the book it named, when it ran by the reader's clock as
			// Shisho corrected it, the seconds it counted, and how far
			// through the book it went.
			`CREATE TABLE crossink_sessions (
				device_id TEXT NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
				session_id TEXT NOT NULL,
				reading_session_id INTEGER REFERENCES reading_sessions (id) ON DELETE SET NULL,
				document TEXT NOT NULL,
				started_at TIMESTAMP NOT NULL,
				ended_at TIMESTAMP NOT NULL,
				seconds INTEGER NOT NULL,
				start_percentage REAL NOT NULL,
				end_percentage REAL NOT NULL,
				created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
				PRIMARY KEY (device_id, session_id)
			)`,
			`CREATE INDEX ix_crossink_sessions_reading_session_id ON crossink_sessions (reading_session_id)`,
			// The latest counters a CrossInk Device's stats sync sent for
			// each book, which tell a book the reader marked finished from
			// one it already was, and a stale snapshot from a newer one.
			// finish_seen_day is the day of the last finish seen, kept across
			// a reset of the counters, so it's never applied twice, and
			// unfinished_at when the reader's Mark as Unfinished of it came,
			// after which the same day's finish is new again. version
			// counts the row's writes, so two requests can't both decide from
			// the same counters.
			`CREATE TABLE crossink_book_counters (
				device_id TEXT NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
				document TEXT NOT NULL,
				counter_id TEXT NOT NULL,
				sessions INTEGER NOT NULL,
				seconds INTEGER NOT NULL,
				pages INTEGER NOT NULL,
				completed BOOLEAN NOT NULL,
				finish_seen_day TEXT,
				unfinished_at TIMESTAMP,
				observed_at TIMESTAMP NOT NULL,
				version INTEGER NOT NULL,
				PRIMARY KEY (device_id, document)
			)`,
		} {
			if _, err := db.ExecContext(ctx, statement); err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	}

	down := func(ctx context.Context, db *bun.DB) error {
		for _, table := range []string{"crossink_book_counters", "crossink_sessions"} {
			if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS `+table); err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	}

	Migrations.MustRegister(up, down)
}
