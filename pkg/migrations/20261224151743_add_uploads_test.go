package migrations

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

func rolePermissions(ctx context.Context, t *testing.T, db *bun.DB, name string) []string {
	t.Helper()
	var perms []string
	require.NoError(t, db.NewRaw(`
		SELECT p.resource || ':' || p.operation FROM permissions AS p
		JOIN roles AS r ON r.id = p.role_id WHERE r.name = ? ORDER BY 1`, name).Scan(ctx, &perms))
	return perms
}

// After an upgrade only Admin and the new Librarian can upload. Librarian
// has everything Editor has plus uploading, and Editors and custom roles
// gain nothing.
func TestAddUploads_GivesUploadingOnlyToAdminAndLibrarian(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, "20261224151743")
	_, err := db.ExecContext(ctx, `INSERT INTO roles (name, is_system) VALUES ('Archivist', FALSE)`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO permissions (role_id, resource, operation)
		SELECT id, 'books', 'write' FROM roles WHERE name = 'Archivist'`)
	require.NoError(t, err)
	editorBefore := rolePermissions(ctx, t, db, "editor")

	_, err = migrator.Migrate(ctx)
	require.NoError(t, err)

	assert.Contains(t, rolePermissions(ctx, t, db, "admin"), "uploads:write")
	assert.Equal(t, editorBefore, rolePermissions(ctx, t, db, "editor"))
	assert.Equal(t, []string{"books:write"}, rolePermissions(ctx, t, db, "Archivist"))
	assert.Equal(t, append(append([]string{}, editorBefore...), "uploads:write"), rolePermissions(ctx, t, db, "librarian"))
	var librarian struct {
		Description string `bun:"description"`
		IsSystem    bool   `bun:"is_system"`
	}
	require.NoError(t, db.NewRaw(`SELECT description, is_system FROM roles WHERE name = 'librarian'`).Scan(ctx, &librarian))
	assert.Equal(t, "Everything an Editor can do, plus uploading books.", librarian.Description)
	assert.True(t, librarian.IsSystem)

	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
	var count int
	require.NoError(t, db.NewRaw(`SELECT COUNT(*) FROM roles WHERE name = 'librarian'`).Scan(ctx, &count))
	assert.Zero(t, count)
	require.NoError(t, db.NewRaw(`SELECT COUNT(*) FROM permissions WHERE resource = 'uploads'`).Scan(ctx, &count))
	assert.Zero(t, count)
	require.NoError(t, db.NewRaw(`SELECT COUNT(*) FROM sqlite_master WHERE name LIKE 'upload%'`).Scan(ctx, &count))
	assert.Zero(t, count)
}

// A custom role already named "librarian", in any case, is renamed so the
// built-in role can take the name, and keeps its users and permissions.
func TestAddUploads_RenamesCustomLibrarian(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, "20261224151743")
	for _, query := range []string{
		`INSERT INTO roles (id, name, is_system) VALUES (50, 'LibrariaN', FALSE)`,
		// The plain rename is taken, so it gets a number.
		`INSERT INTO roles (id, name, is_system) VALUES (51, 'librarian (Custom)', FALSE)`,
		`INSERT INTO permissions (role_id, resource, operation) VALUES (50, 'books', 'read'), (50, 'series', 'write')`,
		`INSERT INTO users (id, username, password_hash, role_id) VALUES (7, 'kept', 'x', 50)`,
	} {
		_, err := db.ExecContext(ctx, query)
		require.NoError(t, err, query)
	}

	_, err := migrator.Migrate(ctx)
	require.NoError(t, err)

	var renamed struct {
		Name     string `bun:"name"`
		IsSystem bool   `bun:"is_system"`
	}
	require.NoError(t, db.NewRaw(`SELECT name, is_system FROM roles WHERE id = 50`).Scan(ctx, &renamed))
	assert.Equal(t, "LibrariaN (custom 2)", renamed.Name)
	assert.False(t, renamed.IsSystem)
	assert.Equal(t, []string{"books:read", "series:write"}, rolePermissions(ctx, t, db, "LibrariaN (custom 2)"))
	var roleID int
	require.NoError(t, db.NewRaw(`SELECT role_id FROM users WHERE id = 7`).Scan(ctx, &roleID))
	assert.Equal(t, 50, roleID)
	require.NoError(t, db.NewRaw(`SELECT COUNT(*) FROM roles WHERE name = 'librarian' AND is_system = TRUE`).Scan(ctx, &roleID))
	assert.Equal(t, 1, roleID)
}
