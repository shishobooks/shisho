package migrations

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const addPluginConversionDuplicateTypeMigrationName = "20261210033202"

// Existing records get no duplicate type, and the migration still finishes
// when an earlier run added the column before Bun recorded it.
func TestAddPluginConversionDuplicateType(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, addPluginConversionDuplicateTypeMigrationName)

	for _, query := range []string{
		`INSERT INTO plugins (scope, id, name, version) VALUES ('s', 'p', 'P', '1.0.0')`,
		`INSERT INTO plugin_conversions (scope, plugin_id, source_path, source_size, source_modified_at, plugin_version, settings_hash, outcome)
			VALUES ('s', 'p', '/one/a.epub', 1, CURRENT_TIMESTAMP, '1.0.0', 'h', 'declined')`,
		`ALTER TABLE plugin_conversions ADD COLUMN duplicate_type TEXT`,
	} {
		_, err := db.ExecContext(ctx, query)
		require.NoError(t, err, query)
	}

	_, err := migrator.Migrate(ctx)
	require.NoError(t, err)
	var duplicateType *string
	require.NoError(t, db.NewRaw("SELECT duplicate_type FROM plugin_conversions").Scan(ctx, &duplicateType))
	assert.Nil(t, duplicateType)

	// A rollback that dropped the column before Bun recorded it.
	_, err = db.ExecContext(ctx, `ALTER TABLE plugin_conversions DROP COLUMN duplicate_type`)
	require.NoError(t, err)
	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
	assert.NotContains(t, columnNames(ctx, t, db, "plugin_conversions"), "duplicate_type")
}
