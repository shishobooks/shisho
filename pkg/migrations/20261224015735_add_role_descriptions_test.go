package migrations

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An upgrade describes the built-in roles and leaves custom ones without a
// description, since only their admin knows what they're for.
func TestAddRoleDescriptions_DescribesBuiltInRoles(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, "20261224015735")
	_, err := db.ExecContext(ctx, `INSERT INTO roles (name, is_system) VALUES ('Archivist', FALSE)`)
	require.NoError(t, err)

	_, err = migrator.Migrate(ctx)
	require.NoError(t, err)

	var rows []struct {
		Name        string         `bun:"name"`
		Description sql.NullString `bun:"description"`
	}
	require.NoError(t, db.NewRaw(`SELECT name, description FROM roles`).Scan(ctx, &rows))
	got := map[string]sql.NullString{}
	for _, row := range rows {
		got[row.Name] = row.Description
	}
	assert.Equal(t, map[string]sql.NullString{
		"admin":     {String: "Everything, including users, plugins, and server settings.", Valid: true},
		"editor":    {String: "Edit, merge, and delete books, series, and people, and manage libraries.", Valid: true},
		"viewer":    {String: "Browse, read, and listen, without changing the library.", Valid: true},
		"Archivist": {},
	}, got)

	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
	var count int
	require.NoError(t, db.NewRaw(`SELECT COUNT(*) FROM pragma_table_info('roles') WHERE name = 'description'`).Scan(ctx, &count))
	assert.Zero(t, count, "rolling back drops the column")
}
