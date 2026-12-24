package migrations

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/pkg/errors"
	"github.com/uptrace/bun"
)

func init() {
	// Uploading is a permission of its own (ADR 0040), with only write. Only
	// the Admin role has it after an upgrade, so existing Editors and custom
	// roles don't gain it. The built-in Librarian role is an Editor who can
	// also upload.
	librarianDescription := "Everything an Editor can do, plus uploading books."

	// An Upload is one user's batch of files from the browser, open while
	// they review it, at most one per user. Its files are held in upload_dir
	// under storage_id until they're added. Once it's finished, what remains
	// is the record of who added what: the Upload, and its files that were
	// added, with their original names, sizes, hashes, and the File each
	// became. An Upload that added nothing leaves no record.
	statements := []string{
		`CREATE TABLE uploads (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
			user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
			status TEXT NOT NULL,
			-- revision counts the user's changes, so one made against an
			-- outdated copy, as from a second tab, is refused.
			revision INTEGER NOT NULL DEFAULT 0,
			-- active_at is the last transfer or change; an Upload idle for
			-- 7 days ends by itself.
			active_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
			finished_at TIMESTAMPTZ,
			-- Where new Books start: the library the user came from, or the
			-- last destination set for every Book.
			library_id INTEGER REFERENCES libraries (id) ON DELETE SET NULL,
			library_path_id INTEGER REFERENCES library_paths (id) ON DELETE SET NULL
		)`,
		`CREATE INDEX ix_uploads_user_id ON uploads (user_id, status)`,
		`CREATE UNIQUE INDEX ux_uploads_user_id_open ON uploads (user_id) WHERE status = 'open'`,
		`CREATE INDEX ix_uploads_library_id ON uploads (library_id)`,
		`CREATE INDEX ix_uploads_library_path_id ON uploads (library_path_id)`,
		`CREATE INDEX ix_uploads_status_active_at ON uploads (status, active_at)`,
		// A Book the Upload proposes, with where the user is sending it.
		`CREATE TABLE upload_books (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
			upload_id INTEGER NOT NULL REFERENCES uploads (id) ON DELETE CASCADE,
			title TEXT NOT NULL,
			authors TEXT NOT NULL DEFAULT '[]',
			status TEXT NOT NULL,
			library_id INTEGER REFERENCES libraries (id) ON DELETE SET NULL,
			library_path_id INTEGER REFERENCES library_paths (id) ON DELETE SET NULL,
			-- error is why the Book couldn't be added the last time.
			error TEXT,
			-- folder is the one made for the Book while it's added, so a
			-- restart partway can remove it.
			folder TEXT,
			book_id INTEGER REFERENCES books (id) ON DELETE SET NULL
		)`,
		`CREATE INDEX ix_upload_books_upload_id ON upload_books (upload_id, status)`,
		`CREATE INDEX ix_upload_books_library_id ON upload_books (library_id)`,
		`CREATE INDEX ix_upload_books_library_path_id ON upload_books (library_path_id)`,
		`CREATE INDEX ix_upload_books_book_id ON upload_books (book_id)`,
		`CREATE TABLE upload_files (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
			upload_id INTEGER NOT NULL REFERENCES uploads (id) ON DELETE CASCADE,
			upload_book_id INTEGER REFERENCES upload_books (id) ON DELETE SET NULL,
			position INTEGER NOT NULL,
			-- storage_id names the file in upload_dir, and the transfer.
			storage_id TEXT NOT NULL,
			-- name and folder are what the browser said, only information:
			-- a name is cleaned before it's used on disk.
			name TEXT NOT NULL,
			folder TEXT NOT NULL DEFAULT '',
			size INTEGER NOT NULL,
			modified_at TIMESTAMPTZ,
			status TEXT NOT NULL,
			problem TEXT,
			file_type TEXT,
			-- What the file's metadata says, which groups it into a Book.
			title TEXT,
			authors TEXT NOT NULL DEFAULT '[]',
			identifiers TEXT NOT NULL DEFAULT '[]',
			sha256 TEXT,
			-- placed_path is where the file was put in a Library while its
			-- Book is added, so a restart partway can take it back.
			placed_path TEXT,
			file_id INTEGER REFERENCES files (id) ON DELETE SET NULL
		)`,
		`CREATE UNIQUE INDEX ux_upload_files_storage_id ON upload_files (storage_id)`,
		`CREATE UNIQUE INDEX ux_upload_files_upload_id_position ON upload_files (upload_id, position)`,
		`CREATE INDEX ix_upload_files_upload_book_id ON upload_files (upload_book_id)`,
		`CREATE INDEX ix_upload_files_file_id ON upload_files (file_id)`,
	}

	up := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, statement := range statements {
				if _, err := tx.ExecContext(ctx, statement); err != nil {
					return errors.WithStack(err)
				}
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO permissions (role_id, resource, operation)
				SELECT id, 'uploads', 'write' FROM roles WHERE name = 'admin' AND is_system = TRUE
			`); err != nil {
				return errors.WithStack(err)
			}
			if err := renameCustomLibrarian(ctx, tx); err != nil {
				return err
			}
			res, err := tx.ExecContext(ctx,
				`INSERT INTO roles (name, description, is_system) VALUES ('librarian', ?, TRUE)`, librarianDescription)
			if err != nil {
				return errors.WithStack(err)
			}
			librarianID, err := res.LastInsertId()
			if err != nil {
				return errors.WithStack(err)
			}
			// Everything the Editor role has, as it stands, plus uploading.
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO permissions (role_id, resource, operation)
				SELECT ?, p.resource, p.operation FROM permissions AS p
				JOIN roles AS r ON r.id = p.role_id
				WHERE r.name = 'editor' AND r.is_system = TRUE
			`, librarianID); err != nil {
				return errors.WithStack(err)
			}
			_, err = tx.ExecContext(ctx,
				`INSERT INTO permissions (role_id, resource, operation) VALUES (?, 'uploads', 'write')`, librarianID)
			return errors.WithStack(err)
		})
	}

	down := func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, statement := range []string{
				`DROP TABLE IF EXISTS upload_files`,
				`DROP TABLE IF EXISTS upload_books`,
				`DROP TABLE IF EXISTS uploads`,
				`DELETE FROM permissions WHERE resource = 'uploads'`,
				// Users with the Librarian role become Editors.
				`UPDATE users SET role_id = (SELECT id FROM roles WHERE name = 'editor' AND is_system = TRUE)
					WHERE role_id = (SELECT id FROM roles WHERE name = 'librarian' AND is_system = TRUE)`,
				`DELETE FROM permissions WHERE role_id = (SELECT id FROM roles WHERE name = 'librarian' AND is_system = TRUE)`,
				`DELETE FROM roles WHERE name = 'librarian' AND is_system = TRUE`,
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

// renameCustomLibrarian renames a custom role already called "librarian",
// in any case, so the built-in one can take the name. It keeps its users
// and permissions, and becomes "<name> (custom)", numbered if that's taken.
func renameCustomLibrarian(ctx context.Context, tx bun.Tx) error {
	var id int
	var name string
	err := tx.QueryRowContext(ctx,
		`SELECT id, name FROM roles WHERE name = 'librarian' COLLATE NOCASE`).Scan(&id, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return errors.WithStack(err)
	}
	for n := 1; ; n++ {
		candidate := name + " (custom)"
		if n > 1 {
			candidate = fmt.Sprintf("%s (custom %d)", name, n)
		}
		var taken int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM roles WHERE name = ? COLLATE NOCASE`, candidate).Scan(&taken); err != nil {
			return errors.WithStack(err)
		}
		if taken == 0 {
			_, err := tx.ExecContext(ctx,
				`UPDATE roles SET name = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, candidate, id)
			return errors.WithStack(err)
		}
	}
}
