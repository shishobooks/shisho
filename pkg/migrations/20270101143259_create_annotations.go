package migrations

import (
	"context"
	"database/sql"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// An Annotation is a Bookmark or a Highlight one user made in one File
	// (ADR 0042). Audiobook Bookmarks become Annotations of the Bookmark kind
	// under the ids they had, so the Shisho app's journal links
	// (app_journal_bookmarks), its change-feed entries of the bookmark kind,
	// and the Bookmark routes name the same records.
	//
	// An Annotation keeps what applies to its File Type of:
	//
	//   - the place exactly as its source sent it (locator), with the File
	//     Type of the copy it pointed into (locator_copy) and that copy's
	//     content fingerprint; a page for a Page-based File, and seconds for
	//     an audiobook;
	//   - Shisho's anchor, start_place and end_place, as JSON places in the
	//     File's text, which waits (NULL) where the translator can't read the
	//     File;
	//   - the text it marks, with some text before and after;
	//   - the chapter title and how far through the File it is.
	//
	// note_edited_at, color_edited_at, and range_edited_at are when each
	// field was last edited, by the edit's own time, so the latest edit of
	// each wins (ADR 0042). updated_at is when anything in the row last
	// changed, which the app's Bookmark note events compare.
	annotations := `CREATE TABLE annotations (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
		user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
		file_id INTEGER NOT NULL REFERENCES files (id) ON DELETE CASCADE,
		kind TEXT NOT NULL CHECK (kind IN ('bookmark', 'highlight')),
		color TEXT CHECK (color IN ('yellow', 'pink', 'blue', 'green')),
		note TEXT,
		note_edited_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
		color_edited_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
		range_edited_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
		source TEXT NOT NULL,
		locator TEXT,
		locator_copy TEXT,
		locator_fingerprint TEXT,
		page INTEGER CHECK (page >= 0),
		seconds REAL CHECK (seconds >= 0),
		start_place TEXT,
		end_place TEXT,
		text TEXT,
		text_before TEXT,
		text_after TEXT,
		chapter TEXT,
		fraction REAL CHECK (fraction >= 0 AND fraction <= 1),
		CHECK ((kind = 'highlight') = (color IS NOT NULL)),
		CHECK (kind = 'bookmark' OR (page IS NULL AND seconds IS NULL))
	)`

	// The app's journal links name Annotations now.
	journalBookmarks := func(parent string) string {
		return `CREATE TABLE app_journal_bookmarks_new (
			user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
			local_id TEXT NOT NULL,
			bookmark_id INTEGER REFERENCES ` + parent + ` (id) ON DELETE SET NULL,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (user_id, local_id)
		)`
	}

	upStatements := []string{
		// A source's own id for a record, per user, per Device or install
		// (device_id, NULL for the web reader), and per File, beside the
		// Annotation it names, so a source sending a record again changes
		// nothing and its later edits find it. annotation_id is NULL once the
		// Annotation was deleted; deleted_at is when, by the delete's own
		// time, so a create the source sends again after it makes a new
		// Annotation only when it's newer. created_at is when the Annotation
		// the id names now was made. fields are the source's own fields,
		// kept as it sent them and returned only to it.
		`CREATE TABLE annotation_sources (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
			file_id INTEGER NOT NULL REFERENCES files (id) ON DELETE CASCADE,
			device_id INTEGER REFERENCES devices (id) ON DELETE CASCADE,
			source TEXT NOT NULL,
			source_id TEXT NOT NULL,
			annotation_id INTEGER REFERENCES annotations (id) ON DELETE SET NULL,
			fields TEXT,
			created_at TIMESTAMP NOT NULL,
			deleted_at TIMESTAMP
		)`,
		`CREATE UNIQUE INDEX ux_annotation_sources_record ON annotation_sources (user_id, source, IFNULL(device_id, 0), file_id, source_id)`,
		`CREATE INDEX ix_annotation_sources_file_id ON annotation_sources (file_id)`,
		`CREATE INDEX ix_annotation_sources_device_id ON annotation_sources (device_id)`,
		`CREATE INDEX ix_annotation_sources_annotation_id ON annotation_sources (annotation_id)`,

		// A deleted Annotation leaves a record kept for good, so a reader
		// that syncs from any point learns of the delete, unlike the change
		// feed's deletion entries, which go after 90 days (ADR 0023).
		// annotation_id names a row that's gone, so it's no foreign key.
		`CREATE TABLE annotation_deletions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			annotation_id INTEGER NOT NULL UNIQUE,
			user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
			file_id INTEGER REFERENCES files (id) ON DELETE SET NULL,
			deleted_at TIMESTAMP NOT NULL
		)`,
		`CREATE INDEX ix_annotation_deletions_user_id ON annotation_deletions (user_id)`,
		`CREATE INDEX ix_annotation_deletions_file_id ON annotation_deletions (file_id)`,

		`CREATE INDEX ix_annotations_user_id_file_id ON annotations (user_id, file_id)`,
		`CREATE INDEX ix_annotations_file_id ON annotations (file_id)`,

		// The app receives audiobook Bookmarks, those with seconds, as it did
		// from the bookmarks table, under the bookmark kind and the same
		// compared columns. Other Annotations reach it with the app's own
		// ticket, under a kind of their own.
		`CREATE TRIGGER change_log_annotations_insert AFTER INSERT ON annotations BEGIN
			DELETE FROM change_log_entries WHERE NEW.seconds IS NOT NULL AND kind = 'bookmark' AND record_id = NEW.id AND IFNULL(user_id, 0) = NEW.user_id;
			INSERT INTO change_log_entries (kind, record_id, user_id, deleted, changed_at)
			SELECT 'bookmark', NEW.id, NEW.user_id, false, CURRENT_TIMESTAMP WHERE NEW.seconds IS NOT NULL; END`,
		`CREATE TRIGGER change_log_annotations_update AFTER UPDATE ON annotations WHEN OLD.user_id IS NOT NEW.user_id OR OLD.file_id IS NOT NEW.file_id OR OLD.seconds IS NOT NEW.seconds OR OLD.note IS NOT NEW.note OR OLD.created_at IS NOT NEW.created_at BEGIN
			DELETE FROM change_log_entries WHERE NEW.seconds IS NOT NULL AND kind = 'bookmark' AND record_id = NEW.id AND IFNULL(user_id, 0) = NEW.user_id;
			INSERT INTO change_log_entries (kind, record_id, user_id, deleted, changed_at)
			SELECT 'bookmark', NEW.id, NEW.user_id, false, CURRENT_TIMESTAMP WHERE NEW.seconds IS NOT NULL; END`,
		`CREATE TRIGGER change_log_annotations_delete AFTER DELETE ON annotations BEGIN
			DELETE FROM change_log_entries WHERE OLD.seconds IS NOT NULL AND kind = 'bookmark' AND record_id = OLD.id AND IFNULL(user_id, 0) = OLD.user_id;
			INSERT INTO change_log_entries (kind, record_id, user_id, deleted, changed_at)
			SELECT 'bookmark', OLD.id, OLD.user_id, true, CURRENT_TIMESTAMP WHERE OLD.seconds IS NOT NULL; END`,
	}

	// The bookmarks table as it was, with its change log triggers as the
	// record index migration left them.
	bookmarks := `CREATE TABLE bookmarks (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
				updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
				user_id INTEGER REFERENCES users (id) ON DELETE CASCADE NOT NULL,
				file_id INTEGER REFERENCES files (id) ON DELETE CASCADE NOT NULL,
				seconds REAL NOT NULL CHECK (seconds >= 0),
				note TEXT
			)`
	downStatements := []string{
		`CREATE INDEX ix_bookmarks_user_id_file_id ON bookmarks (user_id, file_id)`,
		`CREATE INDEX ix_bookmarks_file_id ON bookmarks (file_id)`,
		`CREATE TRIGGER change_log_bookmarks_delete AFTER DELETE ON bookmarks  BEGIN DELETE FROM change_log_entries WHERE kind = 'bookmark' AND record_id = OLD.id AND IFNULL(user_id, 0) = OLD.user_id;
			INSERT INTO change_log_entries (kind, record_id, user_id, deleted, changed_at)
			VALUES ('bookmark', OLD.id, OLD.user_id, true, CURRENT_TIMESTAMP); END`,
		`CREATE TRIGGER change_log_bookmarks_insert AFTER INSERT ON bookmarks  BEGIN DELETE FROM change_log_entries WHERE kind = 'bookmark' AND record_id = NEW.id AND IFNULL(user_id, 0) = NEW.user_id;
			INSERT INTO change_log_entries (kind, record_id, user_id, deleted, changed_at)
			VALUES ('bookmark', NEW.id, NEW.user_id, false, CURRENT_TIMESTAMP); END`,
		`CREATE TRIGGER change_log_bookmarks_update AFTER UPDATE ON bookmarks WHEN OLD.user_id IS NOT NEW.user_id OR OLD.file_id IS NOT NEW.file_id OR OLD.seconds IS NOT NEW.seconds OR OLD.note IS NOT NEW.note OR OLD.created_at IS NOT NEW.created_at BEGIN DELETE FROM change_log_entries WHERE kind = 'bookmark' AND record_id = NEW.id AND IFNULL(user_id, 0) = NEW.user_id;
			INSERT INTO change_log_entries (kind, record_id, user_id, deleted, changed_at)
			VALUES ('bookmark', NEW.id, NEW.user_id, false, CURRENT_TIMESTAMP); END`,
	}

	run := func(ctx context.Context, tx bun.Tx, statements ...string) error {
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return errors.Wrapf(err, "run %s", statement)
			}
		}
		return nil
	}
	tableExists := func(ctx context.Context, tx bun.Tx, name string) (bool, error) {
		var n int
		err := tx.NewRaw("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?", name).Scan(ctx, &n)
		return n > 0, errors.WithStack(err)
	}
	up := func(ctx context.Context, db *bun.DB) error {
		return withForeignKeysOff(ctx, db, func(ctx context.Context, tx bun.Tx) error {
			// Bun records a migration after it commits, so a server stopped
			// between the two runs it again.
			if exists, err := tableExists(ctx, tx, "annotations"); err != nil || exists {
				return err
			}
			var seq sql.NullInt64
			if err := tx.QueryRowContext(ctx, "SELECT seq FROM sqlite_sequence WHERE name = 'bookmarks'").Scan(&seq); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return errors.WithStack(err)
			}
			err := run(ctx, tx,
				annotations,
				// A Bookmark a Shisho app made has a journal link.
				`INSERT INTO annotations (id, created_at, updated_at, user_id, file_id, kind, note,
					note_edited_at, color_edited_at, range_edited_at, source, seconds)
				SELECT b.id, b.created_at, b.updated_at, b.user_id, b.file_id, 'bookmark', b.note,
					b.updated_at, b.created_at AS color_edited_at, b.created_at AS range_edited_at,
					CASE WHEN EXISTS (SELECT 1 FROM app_journal_bookmarks j WHERE j.bookmark_id = b.id) THEN 'app' ELSE 'web' END,
					b.seconds
				FROM bookmarks b ORDER BY b.id`,
			)
			if err != nil {
				return err
			}
			if err := rebuildTableInTx(ctx, tx, "app_journal_bookmarks", journalBookmarks("annotations")); err != nil {
				return err
			}
			if err := run(ctx, tx,
				`DROP TRIGGER change_log_bookmarks_insert`,
				`DROP TRIGGER change_log_bookmarks_update`,
				`DROP TRIGGER change_log_bookmarks_delete`,
				`DROP TABLE bookmarks`,
			); err != nil {
				return err
			}
			if err := run(ctx, tx, upStatements...); err != nil {
				return err
			}
			if seq.Valid {
				if err := run(ctx, tx, `DELETE FROM sqlite_sequence WHERE name = 'annotations'`); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO sqlite_sequence (name, seq) VALUES ('annotations', MAX(?, IFNULL((SELECT MAX(id) FROM annotations), 0)))`, seq.Int64); err != nil {
					return errors.WithStack(err)
				}
			}
			return checkForeignKeys(ctx, tx, []string{"annotations", "app_journal_bookmarks"})
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		return withForeignKeysOff(ctx, db, func(ctx context.Context, tx bun.Tx) error {
			if exists, err := tableExists(ctx, tx, "annotations"); err != nil || !exists {
				return err
			}
			var seq sql.NullInt64
			if err := tx.QueryRowContext(ctx, "SELECT seq FROM sqlite_sequence WHERE name = 'annotations'").Scan(&seq); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return errors.WithStack(err)
			}
			// Only audiobook Bookmarks had a table before; every other
			// Annotation goes, with its journal links' Annotation.
			err := run(ctx, tx,
				bookmarks,
				`INSERT INTO bookmarks (id, created_at, updated_at, user_id, file_id, seconds, note)
				SELECT id, created_at, updated_at, user_id, file_id, seconds, note
				FROM annotations WHERE seconds IS NOT NULL ORDER BY id`,
				`UPDATE app_journal_bookmarks SET bookmark_id = NULL
				WHERE bookmark_id IS NOT NULL AND bookmark_id NOT IN (SELECT id FROM bookmarks)`,
			)
			if err != nil {
				return err
			}
			if err := rebuildTableInTx(ctx, tx, "app_journal_bookmarks", journalBookmarks("bookmarks")); err != nil {
				return err
			}
			if err := run(ctx, tx,
				`DROP TRIGGER change_log_annotations_insert`,
				`DROP TRIGGER change_log_annotations_update`,
				`DROP TRIGGER change_log_annotations_delete`,
				`DROP TABLE annotation_deletions`,
				`DROP TABLE annotation_sources`,
				`DROP TABLE annotations`,
			); err != nil {
				return err
			}
			if err := run(ctx, tx, downStatements...); err != nil {
				return err
			}
			if seq.Valid {
				if err := run(ctx, tx, `DELETE FROM sqlite_sequence WHERE name = 'bookmarks'`); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO sqlite_sequence (name, seq) VALUES ('bookmarks', MAX(?, IFNULL((SELECT MAX(id) FROM bookmarks), 0)))`, seq.Int64); err != nil {
					return errors.WithStack(err)
				}
			}
			return checkForeignKeys(ctx, tx, []string{"bookmarks", "app_journal_bookmarks"})
		})
	}

	Migrations.MustRegister(up, down)
}
