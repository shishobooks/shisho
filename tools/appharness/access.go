package main

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/sqliteconn"
	"golang.org/x/crypto/bcrypt"
)

// The second account the flows sign in to: a viewer who can access the
// harness's Library until a flow takes that away, to switch accounts to and
// to see access answered (ADR 0023).
const (
	readerUsername = "harnessreader"
	readerPassword = "harness-reader-password"
)

// setReaderAccess gives the reader access to the harness's first Library,
// as it's seeded, or to none, writing the server's database as the web
// app's user editor would.
func setReaderAccess(ctx context.Context, path string, access bool) error {
	db, err := openServerDB(path)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return errors.WithStack(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_library_access WHERE user_id = (SELECT id FROM users WHERE username = ?)`, readerUsername); err != nil {
		return errors.WithStack(err)
	}
	if access {
		_, err := tx.ExecContext(ctx, `INSERT INTO user_library_access (user_id, library_id)
			SELECT u.id, l.id FROM users u, libraries l WHERE u.username = ? AND l.name = 'Harness Library'`, readerUsername)
		if err != nil {
			return errors.WithStack(err)
		}
	}
	return errors.WithStack(tx.Commit())
}

// setReaderPassword gives the reader password, as an admin would on the web.
// A temporary one signs in only once it's replaced, which the app does at
// sign-in from a server that lists the capability. The hash is cheap, as
// cheapenPasswords makes it.
func setReaderPassword(ctx context.Context, path, password string, temporary bool) error {
	hash, err := cheapPasswordHash(password)
	if err != nil {
		return err
	}
	db, err := openServerDB(path)
	if err != nil {
		return err
	}
	defer db.Close()
	result, err := db.ExecContext(ctx, `UPDATE users SET password_hash = ?, must_change_password = ? WHERE username = ?`,
		hash, temporary, readerUsername)
	if err != nil {
		return errors.WithStack(err)
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return errors.Errorf("set %s's password: no such user", readerUsername)
	}
	return nil
}

// cheapenPasswords re-hashes the given accounts' passwords, by username, at
// bcrypt's lowest cost, in the server's database. The server reads the cost
// from the hash, so signing in still checks the password, but in a
// millisecond rather than the quarter second the server's own cost takes
// here, which a CI runner short of CPU stretches past the app's 30 s request
// timeout.
func cheapenPasswords(ctx context.Context, path string, passwords map[string]string) error {
	db, err := openServerDB(path)
	if err != nil {
		return err
	}
	defer db.Close()
	for username, password := range passwords {
		hash, err := cheapPasswordHash(password)
		if err != nil {
			return err
		}
		result, err := db.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE username = ?`, hash, username)
		if err != nil {
			return errors.WithStack(err)
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return errors.Errorf("re-hash %s's password: no such user", username)
		}
	}
	return nil
}

// cheapPasswordHash hashes password at bcrypt's lowest cost.
func cheapPasswordHash(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	return string(hash), errors.WithStack(err)
}

// openServerDB opens the run's server database for the harness to write, as
// an admin's change on the web would. The server runs meanwhile, writing
// its own changes, such as a sign-in's and the app's syncs, which a busy
// runner can stretch past a few seconds; a flow's change waits them out
// rather than failing with the database locked. A transaction takes the
// write lock as it begins: in WAL mode, one that read first and then wrote
// would fail at once, without waiting, if the server wrote in between.
func openServerDB(path string) (*sql.DB, error) {
	connector, err := sqliteconn.NewConnector("file:"+path+"?_txlock=immediate", "PRAGMA busy_timeout = 30000", "PRAGMA foreign_keys = ON")
	if err != nil {
		return nil, err
	}
	return sql.OpenDB(connector), nil
}

// bookTimeLayout is how the server writes a Book's created_at.
const bookTimeLayout = "2006-01-02 15:04:05.999999999-07:00"

// dateBehind moves the page reader's comics a day back in the order Books
// were added, and the audiobooks of several Tracks two. The Library lists
// the newest first, and the scan adds Books in no set order, so without
// this one could push a Book the other flows expect on a phone's first
// screen, as The Harness Novel, below it. Only Books in found move.
func dateBehind(ctx context.Context, path string, found []Fixture) error {
	db, err := openServerDB(path)
	if err != nil {
		return err
	}
	defer db.Close()
	for _, f := range found {
		days := 0
		switch {
		case f.Comic != 0:
			days = 1
		case f.multiTrack():
			days = 2
		default:
			continue
		}
		var created string
		if err := db.QueryRowContext(ctx, `SELECT created_at FROM books WHERE title = ?`, f.Title).Scan(&created); err != nil {
			return errors.Wrapf(err, "find %s", f.Title)
		}
		at, err := time.Parse(bookTimeLayout, created)
		if err != nil {
			return errors.WithStack(err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE books SET created_at = ? WHERE title = ?`,
			at.Add(-time.Duration(days)*24*time.Hour).Format(bookTimeLayout), f.Title); err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
}
