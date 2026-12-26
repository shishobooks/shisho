package migrations

import (
	"context"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// What an Upload asks and what the user answers, the Books in a library
	// its files join, its supplements, and the files it converted before
	// the review (ADR 0040).
	statements := []string{
		// book_id is the Book "Add files" was chosen on: every file goes to
		// it.
		`ALTER TABLE uploads ADD COLUMN book_id INTEGER REFERENCES books (id) ON DELETE SET NULL`,
		`CREATE INDEX ix_uploads_book_id ON uploads (book_id)`,
		// target_book_id is the Book in a library the files join, null for
		// a new Book. match_book_id is the Book in a library Shisho found it
		// to be, which it asks about, and answer is the user's: "existing"
		// to add to it, "new" for a new Book.
		`ALTER TABLE upload_books ADD COLUMN target_book_id INTEGER REFERENCES books (id) ON DELETE SET NULL`,
		`ALTER TABLE upload_books ADD COLUMN match_book_id INTEGER REFERENCES books (id) ON DELETE SET NULL`,
		`ALTER TABLE upload_books ADD COLUMN answer TEXT`,
		`CREATE INDEX ix_upload_books_target_book_id ON upload_books (target_book_id)`,
		`CREATE INDEX ix_upload_books_match_book_id ON upload_books (match_book_id)`,
		// supplement marks a file its Book keeps beside its main files.
		`ALTER TABLE upload_files ADD COLUMN supplement BOOLEAN NOT NULL DEFAULT FALSE`,
		// An exact copy of a library's File, or of an earlier file of the
		// Upload, and the user's answer: "leave_out" or "add".
		`ALTER TABLE upload_files ADD COLUMN copy_of_file_id INTEGER REFERENCES files (id) ON DELETE SET NULL`,
		`ALTER TABLE upload_files ADD COLUMN copy_of_upload_file_id INTEGER REFERENCES upload_files (id) ON DELETE SET NULL`,
		`ALTER TABLE upload_files ADD COLUMN copy_answer TEXT`,
		`CREATE INDEX ix_upload_files_copy_of_file_id ON upload_files (copy_of_file_id)`,
		`CREATE INDEX ix_upload_files_copy_of_upload_file_id ON upload_files (copy_of_upload_file_id)`,
		// A file of a type only an input converter makes a Book's file
		// (convertible), and what its Book's Library's converters made of
		// it: held under converted_storage_id, by the converters in
		// converted_with, so a Library with the same ones doesn't convert
		// it again. original_placed_path is where the original was put
		// beside its copy while the Book was added, and original_file_id
		// the File it became.
		`ALTER TABLE upload_files ADD COLUMN convertible BOOLEAN NOT NULL DEFAULT FALSE`,
		`ALTER TABLE upload_files ADD COLUMN converted_storage_id TEXT`,
		`ALTER TABLE upload_files ADD COLUMN converted_file_type TEXT`,
		`ALTER TABLE upload_files ADD COLUMN converted_size INTEGER`,
		`ALTER TABLE upload_files ADD COLUMN converted_with TEXT`,
		`ALTER TABLE upload_files ADD COLUMN original_placed_path TEXT`,
		`ALTER TABLE upload_files ADD COLUMN original_file_id INTEGER REFERENCES files (id) ON DELETE SET NULL`,
		`CREATE INDEX ix_upload_files_original_file_id ON upload_files (original_file_id)`,
		`CREATE UNIQUE INDEX ux_upload_files_converted_storage_id ON upload_files (converted_storage_id)`,
	}

	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, statement := range statements {
				if _, err := tx.ExecContext(ctx, statement); err != nil {
					return errors.WithStack(err)
				}
			}
			return nil
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, statement := range []string{
				`DROP INDEX IF EXISTS ix_upload_files_original_file_id`,
				`DROP INDEX IF EXISTS ux_upload_files_converted_storage_id`,
				`DROP INDEX IF EXISTS ix_upload_files_copy_of_upload_file_id`,
				`DROP INDEX IF EXISTS ix_upload_files_copy_of_file_id`,
				`DROP INDEX IF EXISTS ix_upload_books_match_book_id`,
				`DROP INDEX IF EXISTS ix_upload_books_target_book_id`,
				`DROP INDEX IF EXISTS ix_uploads_book_id`,
				`ALTER TABLE upload_files DROP COLUMN original_file_id`,
				`ALTER TABLE upload_files DROP COLUMN original_placed_path`,
				`ALTER TABLE upload_files DROP COLUMN converted_with`,
				`ALTER TABLE upload_files DROP COLUMN converted_size`,
				`ALTER TABLE upload_files DROP COLUMN converted_file_type`,
				`ALTER TABLE upload_files DROP COLUMN converted_storage_id`,
				`ALTER TABLE upload_files DROP COLUMN convertible`,
				`ALTER TABLE upload_files DROP COLUMN copy_answer`,
				`ALTER TABLE upload_files DROP COLUMN copy_of_upload_file_id`,
				`ALTER TABLE upload_files DROP COLUMN copy_of_file_id`,
				`ALTER TABLE upload_files DROP COLUMN supplement`,
				`ALTER TABLE upload_books DROP COLUMN answer`,
				`ALTER TABLE upload_books DROP COLUMN match_book_id`,
				`ALTER TABLE upload_books DROP COLUMN target_book_id`,
				`ALTER TABLE uploads DROP COLUMN book_id`,
			} {
				if _, err := tx.ExecContext(ctx, statement); err != nil {
					return errors.WithStack(err)
				}
			}
			return nil
		})
	}

	Migrations.MustRegister(up, down)
}
