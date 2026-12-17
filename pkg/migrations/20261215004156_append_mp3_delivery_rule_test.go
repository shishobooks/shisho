package migrations

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const appendMP3DeliveryRuleMigrationName = "20261215004156"

// A customized Delivery Rules list, a user's or a Device's, gains "MP3 as
// MP3" at its end, unless it already names MP3 or its Device type can't
// receive one. A list following the built-in rules or a preset has no rows
// and is left alone.
func TestAppendMP3DeliveryRule_AppendsToCustomizedLists(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, appendMP3DeliveryRuleMigrationName)
	for _, query := range []string{
		`INSERT INTO users (id, username, password_hash, role_id) VALUES
			(1, 'custom', 'hash', 1), (2, 'builtin', 'hash', 1), (3, 'hasmp3', 'hash', 1)`,
		`INSERT INTO user_delivery_rules (user_id, source_file_type, delivered_file_type, position) VALUES
			(1, 'epub', 'kepub', 0), (1, 'm4b', 'm4b', 1),
			(3, 'mp3', 'mp3', 0), (3, 'm4b', 'm4b', 1)`,
		`INSERT INTO devices (id, user_id, name, device_type, credential, delivery_rules_mode, created_at, updated_at) VALUES
			('opds-custom', 1, 'OPDS', 'opds', 'c1', 'custom', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
			('browser-custom', 1, 'Browser', 'browser', 'c2', 'custom', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
			('opds-default', 1, 'OPDS default', 'opds', 'c3', 'default', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
			('kobo-custom', 1, 'Kobo', 'kobo', 'c4', 'custom', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
			('kindle-custom', 1, 'Kindle', 'kindle', 'c5', 'custom', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
			('koreader-custom', 1, 'KOReader', 'koreader', 'c6', 'custom', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`INSERT INTO device_delivery_rules (device_id, source_file_type, delivered_file_type, position) VALUES
			('opds-custom', 'm4b', 'm4b', 0), ('opds-custom', 'epub', 'epub', 4),
			('browser-custom', 'cbz', 'cbz', 0),
			('kobo-custom', 'epub', 'kepub', 0),
			('kindle-custom', 'epub', 'azw3', 0),
			('koreader-custom', 'epub', 'epub', 0)`,
	} {
		_, err := db.ExecContext(ctx, query)
		require.NoError(t, err, query)
	}

	type rule struct {
		Owner     string `bun:"owner"`
		Source    string `bun:"source_file_type"`
		Delivered string `bun:"delivered_file_type"`
		Position  int    `bun:"position"`
	}
	rules := func() []rule {
		var got []rule
		require.NoError(t, db.NewRaw(`
			SELECT CAST(user_id AS TEXT) AS owner, source_file_type, delivered_file_type, position FROM user_delivery_rules
			UNION ALL
			SELECT device_id, source_file_type, delivered_file_type, position FROM device_delivery_rules
			ORDER BY owner, position`).Scan(ctx, &got))
		return got
	}
	before := rules()

	_, err := migrator.Migrate(ctx)
	require.NoError(t, err)

	assert.Equal(t, []rule{
		{"1", "epub", "kepub", 0}, {"1", "m4b", "m4b", 1}, {"1", "mp3", "mp3", 2},
		{"3", "mp3", "mp3", 0}, {"3", "m4b", "m4b", 1},
		{"browser-custom", "cbz", "cbz", 0}, {"browser-custom", "mp3", "mp3", 1},
		{"kindle-custom", "epub", "azw3", 0},
		{"kobo-custom", "epub", "kepub", 0},
		{"koreader-custom", "epub", "epub", 0},
		{"opds-custom", "m4b", "m4b", 0}, {"opds-custom", "epub", "epub", 4}, {"opds-custom", "mp3", "mp3", 5},
	}, rules())

	// Bun records a migration after it commits, so a server stopped between
	// the two runs it again, and the second run adds nothing.
	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
	_, err = migrator.Migrate(ctx)
	require.NoError(t, err)
	assert.Len(t, rules(), len(before)+3)
}
