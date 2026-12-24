package migrations

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Signing out used to delete a Shisho app Device, leaving its Reading
// Sessions naming none. An upgrade names on them the Device the same user's
// installation signed in as since, its newest when it signed in more than
// once, and leaves alone the sessions of installations that never came back.
func TestKeepSignedOutAppDevices_NamesTheInstallationsDeviceOnItsSessions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, "20261224195725")
	for _, stmt := range []string{
		`INSERT INTO users (id, username, password_hash, role_id, is_active) VALUES (1, 'reader', 'x', 1, TRUE), (2, 'other', 'x', 1, TRUE)`,
		`INSERT INTO devices (id, user_id, name, device_type, credential, installation_id, created_at, updated_at) VALUES
			('old', 1, 'iPhone', 'shisho_app', 'c1', 'install-1', '2026-01-01', '2026-01-01'),
			('new', 1, 'iPhone', 'shisho_app', 'c2', 'install-1', '2026-02-01', '2026-02-01'),
			('theirs', 2, 'iPhone', 'shisho_app', 'c3', 'install-1', '2026-02-01', '2026-02-01')`,
		`INSERT INTO reading_sessions (id, user_id, source, started_at, ended_at, start_percentage, end_percentage, measured, kind, duration) VALUES
			(1, 1, 'shisho_app', '2026-01-02 08:00:00', '2026-01-02 08:30:00', 0.1, 0.2, TRUE, 'listening', 1800),
			(2, 1, 'shisho_app', '2026-01-03 08:00:00', '2026-01-03 08:30:00', 0.2, 0.3, TRUE, 'listening', 1800),
			(3, 1, 'shisho_app', '2026-01-04 08:00:00', '2026-01-04 08:30:00', 0.3, 0.4, TRUE, 'listening', 1800)`,
		`UPDATE reading_sessions SET source_device_id = 'old' WHERE id = 3`,
		`INSERT INTO app_journal_sessions (user_id, installation_id, session_id, reading_session_id) VALUES
			(1, 'install-1', 's1', 1), (1, 'install-gone', 's2', 2), (1, 'install-1', 's3', 3)`,
	} {
		_, err := db.ExecContext(ctx, stmt)
		require.NoError(t, err, stmt)
	}

	_, err := migrator.Migrate(ctx)
	require.NoError(t, err)

	device := func(id int) sql.NullString {
		var deviceID sql.NullString
		require.NoError(t, db.QueryRowContext(ctx, `SELECT source_device_id FROM reading_sessions WHERE id = ?`, id).Scan(&deviceID))
		return deviceID
	}
	assert.Equal(t, sql.NullString{String: "new", Valid: true}, device(1), "the installation's newest Device")
	assert.Equal(t, sql.NullString{}, device(2), "an installation with no Device left")
	assert.Equal(t, sql.NullString{String: "old", Valid: true}, device(3), "a session naming a Device keeps it")

	_, err = db.ExecContext(ctx, `UPDATE devices SET signed_out_at = '2026-03-01' WHERE id = 'old'`)
	require.NoError(t, err)
	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
	var count int
	require.NoError(t, db.NewRaw(`SELECT COUNT(*) FROM pragma_table_info('devices') WHERE name = 'signed_out_at'`).Scan(ctx, &count))
	assert.Zero(t, count, "rolling back drops the column")
	var left []string
	require.NoError(t, db.NewRaw(`SELECT id FROM devices ORDER BY id`).Scan(ctx, &left))
	assert.Equal(t, []string{"new", "theirs"}, left, "rolling back deletes signed-out Devices, as signing out did")
}
