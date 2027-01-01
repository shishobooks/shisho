package main

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

func TestCheapPasswordHashStillChecksThePassword(t *testing.T) {
	t.Parallel()
	hash, err := cheapPasswordHash("harness-password")
	require.NoError(t, err)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(hash), []byte("harness-password")))
	require.Error(t, bcrypt.CompareHashAndPassword([]byte(hash), []byte("wrong")))
	cost, err := bcrypt.Cost([]byte(hash))
	require.NoError(t, err)
	assert.Equal(t, bcrypt.MinCost, cost)
}

// The flows change the reader's access while the server runs, and the server
// writes its own changes, such as a sign-in's, at the same time. The change
// waits for the server's write to finish, however long a busy runner keeps
// it, rather than failing the flow with the database locked.
func TestSetReaderAccess_WaitsOutTheServersWrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "data.sqlite")
	server, err := sql.Open("sqlite", "file:"+path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = server.Close() })
	server.SetMaxOpenConns(1)
	for _, statement := range []string{
		"PRAGMA journal_mode=WAL",
		"CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT)",
		"CREATE TABLE libraries (id INTEGER PRIMARY KEY, name TEXT)",
		"CREATE TABLE user_library_access (user_id INTEGER, library_id INTEGER)",
		"INSERT INTO users (id, username) VALUES (1, '" + readerUsername + "')",
		"INSERT INTO libraries (id, name) VALUES (1, 'Harness Library')",
	} {
		_, err := server.ExecContext(ctx, statement)
		require.NoError(t, err)
	}

	// The server holds the write lock for longer than a short busy wait.
	tx, err := server.BeginTx(ctx, nil)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, "INSERT INTO libraries (id, name) VALUES (2, 'Other')")
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- setReaderAccess(ctx, path, true) }()
	time.Sleep(6 * time.Second)
	require.NoError(t, tx.Commit())

	require.NoError(t, <-done)
	var granted int
	require.NoError(t, server.QueryRowContext(ctx, "SELECT COUNT(*) FROM user_library_access").Scan(&granted))
	assert.Equal(t, 1, granted)
}

// A flow's script that throws fails the flow with no message in Maestro's
// output, so the harness says what a control request failed on.
func TestControl_SaysWhyARequestFailed(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	ctx := withLog(context.Background(), &out)
	// No database, so the access change fails.
	c, err := startControl(ctx, &server{dir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(c.Close)

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+"/reader-access?access=none", nil)
	require.NoError(t, err)
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	_ = response.Body.Close()

	assert.Equal(t, http.StatusInternalServerError, response.StatusCode)
	assert.Contains(t, out.String(), "/reader-access")
	assert.Contains(t, out.String(), "no such table")
}

// A temporary password signs in only once it's replaced, and going back
// to the seeded one clears that.
func TestSetReaderPassword_TemporaryAndBack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "data.sqlite")
	server, err := sql.Open("sqlite", "file:"+path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = server.Close() })
	_, err = server.ExecContext(ctx, "CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT, password_hash TEXT, must_change_password BOOLEAN NOT NULL DEFAULT FALSE)")
	require.NoError(t, err)
	_, err = server.ExecContext(ctx, "INSERT INTO users (id, username, password_hash) VALUES (1, ?, '')", readerUsername)
	require.NoError(t, err)

	read := func() (string, bool) {
		var hash string
		var temporary bool
		require.NoError(t, server.QueryRowContext(ctx, "SELECT password_hash, must_change_password FROM users").Scan(&hash, &temporary))
		return hash, temporary
	}
	require.NoError(t, setReaderPassword(ctx, path, "harness-temporary", true))
	hash, temporary := read()
	assert.True(t, temporary)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(hash), []byte("harness-temporary")))

	require.NoError(t, setReaderPassword(ctx, path, readerPassword, false))
	hash, temporary = read()
	assert.False(t, temporary)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(hash), []byte(readerPassword)))
}
