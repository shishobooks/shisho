package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// books.metadata_file_id is the main File whose embedded metadata
	// supplies the Book's title, subtitle, description, authors, series,
	// genres, and tags. Scans used to take the oldest main File every time,
	// so an older File moved or merged into a Book took its details over.
	//
	// Triggers on files keep it current wherever a File's Book or role
	// changes, or a File goes: a File arriving never takes the role, and
	// when the recorded File leaves, is deleted, or becomes a supplement, the
	// oldest main File left takes over. The BEFORE trigger records the
	// current File before an older one arrives, so a NULL (no main File
	// yet) never lets the newcomer win over Files already there. Combining
	// Files hands the role to the combined File in Go (applyTrackList),
	// before the merged Files are deleted.
	//
	// Filled with each Book's oldest main File, which is what scans use
	// today. A File moved in before this upgrade can't be told apart, and
	// Books already retitled by one stay as they are.
	ensure := func(bookID string) string {
		return `UPDATE books SET metadata_file_id = (
				SELECT f.id FROM files AS f WHERE f.book_id = books.id AND f.file_role = 'main' ORDER BY f.id LIMIT 1)
			WHERE books.id = ` + bookID + ` AND NOT EXISTS (
				SELECT 1 FROM files AS f WHERE f.id = books.metadata_file_id AND f.book_id = books.id AND f.file_role = 'main');`
	}
	changed := `WHEN OLD.book_id IS NOT NEW.book_id OR OLD.file_role IS NOT NEW.file_role`

	hasColumn := func(ctx context.Context, tx bun.Tx) (bool, error) {
		var n int
		err := tx.NewRaw("SELECT COUNT(*) FROM pragma_table_info('books') WHERE name = 'metadata_file_id'").Scan(ctx, &n)
		return n > 0, errors.WithStack(err)
	}
	exec := func(ctx context.Context, tx bun.Tx, statements ...string) error {
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return errors.Wrapf(err, "run %s", statement)
			}
		}
		return nil
	}

	// Bun records a migration, and a rollback, after it commits, so a server
	// stopped between the two runs it again.
	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if has, err := hasColumn(ctx, tx); err != nil || has {
				return err
			}
			return exec(ctx, tx,
				`ALTER TABLE books ADD COLUMN metadata_file_id INTEGER REFERENCES files (id) ON DELETE SET NULL`,
				`CREATE INDEX ix_books_metadata_file_id ON books (metadata_file_id)`,
				`UPDATE books SET metadata_file_id = (
					SELECT f.id FROM files AS f WHERE f.book_id = books.id AND f.file_role = 'main' ORDER BY f.id LIMIT 1)`,
				`CREATE TRIGGER book_metadata_file_before_update BEFORE UPDATE OF book_id, file_role ON files `+changed+` BEGIN `+
					ensure("OLD.book_id")+ensure("NEW.book_id")+` END`,
				`CREATE TRIGGER book_metadata_file_after_update AFTER UPDATE OF book_id, file_role ON files `+changed+` BEGIN `+
					ensure("OLD.book_id")+ensure("NEW.book_id")+` END`,
				`CREATE TRIGGER book_metadata_file_after_insert AFTER INSERT ON files BEGIN `+ensure("NEW.book_id")+` END`,
				`CREATE TRIGGER book_metadata_file_after_delete AFTER DELETE ON files BEGIN `+ensure("OLD.book_id")+` END`,
			)
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if has, err := hasColumn(ctx, tx); err != nil || !has {
				return err
			}
			return exec(ctx, tx,
				`DROP TRIGGER IF EXISTS book_metadata_file_before_update`,
				`DROP TRIGGER IF EXISTS book_metadata_file_after_update`,
				`DROP TRIGGER IF EXISTS book_metadata_file_after_insert`,
				`DROP TRIGGER IF EXISTS book_metadata_file_after_delete`,
				`DROP INDEX IF EXISTS ix_books_metadata_file_id`,
				`ALTER TABLE books DROP COLUMN metadata_file_id`,
			)
		})
	}

	Migrations.MustRegister(up, down)
}
