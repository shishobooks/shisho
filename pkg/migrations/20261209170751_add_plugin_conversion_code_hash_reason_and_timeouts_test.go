package migrations

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const addPluginConversionCodeHashMigrationName = "20261209170751"

// Existing records get no code hash, so each is tried once more, and the
// migration finishes the job when an earlier run stopped partway.
func TestAddPluginConversionCodeHashReasonAndTimeouts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, addPluginConversionCodeHashMigrationName)

	for _, query := range []string{
		`INSERT INTO plugins (scope, id, name, version) VALUES ('s', 'p', 'P', '1.0.0')`,
		`INSERT INTO plugin_conversions (scope, plugin_id, source_path, source_size, source_modified_at, plugin_version, settings_hash, outcome)
			VALUES ('s', 'p', '/one/a.qaw', 1, CURRENT_TIMESTAMP, '1.0.0', 'h', 'declined')`,
		// A run that stopped after its first column.
		`ALTER TABLE plugin_conversions ADD COLUMN code_hash TEXT NOT NULL DEFAULT ''`,
	} {
		_, err := db.ExecContext(ctx, query)
		require.NoError(t, err, query)
	}

	_, err := migrator.Migrate(ctx)
	require.NoError(t, err)

	var codeHash string
	var reason *string
	var timeouts int
	require.NoError(t, db.NewRaw("SELECT code_hash, reason, timeouts FROM plugin_conversions").Scan(ctx, &codeHash, &reason, &timeouts))
	assert.Empty(t, codeHash)
	assert.Nil(t, reason)
	assert.Zero(t, timeouts)

	// A rollback that stopped after its first column.
	_, err = db.ExecContext(ctx, `ALTER TABLE plugin_conversions DROP COLUMN timeouts`)
	require.NoError(t, err)
	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
	assert.NotContains(t, columnNames(ctx, t, db, "plugin_conversions"), "code_hash")
	assert.NotContains(t, columnNames(ctx, t, db, "plugin_conversions"), "reason")
}
