package sqliteconn

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// uintCases is how the uint collation orders pairs, as SQLite's own
// ext/misc/uint.c does. The apps register the same collation and test the
// same cases: UintCollationTests.swift on iOS, and UintCollationTest.kt,
// which loads the uint.c the Android app ships, on Android.
var uintCases = []struct {
	a, b string
	want int // the sign of the comparison
}{
	{"Naruto v2", "Naruto v10", -1},
	{"Naruto v10", "Naruto v2", 1},
	{"Naruto v1", "Naruto v001", 0},
	{"Naruto v001", "Naruto v2", -1},
	{"Naruto v1.5", "Naruto v2", -1},
	{"Naruto v1.5", "Naruto v1.10", -1},
	{"Naruto v9", "Naruto v9 Extra", -1},
	{"Naruto", "Naruto v1", -1},
	{"x00123y", "x123y", 0},
	{"Catch-22", "Catch-3", 1},
	{"1984", "2001", -1},
	{"99 Bottles", "100 Bottles", -1},
	{"Book 2", "Book B", -1},
	{"Book", "book", -1},
	{"Zebra", "apple", -1},
	{"Saga 12345678901234567890", "Saga 9", 1},
	{"", "a", -1},
	{"same", "same", 0},
}

func TestCompareUint(t *testing.T) {
	t.Parallel()
	for _, tc := range uintCases {
		assert.Equal(t, tc.want, sign(CompareUint(tc.a, tc.b)), "%q vs %q", tc.a, tc.b)
	}
}

// Every connection NewConnector opens has the uint collation.
func TestNewConnector_RegistersTheUintCollation(t *testing.T) {
	t.Parallel()

	connector, err := NewConnector("file::memory:")
	require.NoError(t, err)
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	_, err = db.ExecContext(t.Context(), `CREATE TABLE titles (title TEXT NOT NULL); INSERT INTO titles VALUES ('Saga v10'), ('Saga v2'), ('Saga v1')`)
	require.NoError(t, err)
	rows, err := db.QueryContext(t.Context(), `SELECT title FROM titles ORDER BY title COLLATE `+UintCollation)
	require.NoError(t, err)
	defer rows.Close()
	var got []string
	for rows.Next() {
		var title string
		require.NoError(t, rows.Scan(&title))
		got = append(got, title)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{"Saga v1", "Saga v2", "Saga v10"}, got)
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}
