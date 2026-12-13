package migrations

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const rememberImportChoicesMigrationName = "20261212210236"

// A draft's row choices become one for each of the row's passes, in the
// form the service writes, so its guard on them still matches; rolling
// back keeps the first pass's.
func TestRememberImportChoices_GivesEachPassItsRowsChoice(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, rememberImportChoicesMigrationName)
	for _, query := range []string{
		`INSERT INTO users (id, username, password_hash, role_id) VALUES (1, 'reader', 'hash', 1)`,
		`INSERT INTO history_imports (id, user_id, service, status) VALUES (1, 1, 'storygraph', 'draft')`,
		`INSERT INTO history_import_rows (id, history_import_id, position, data, match_group, candidate_book_ids, keep_days, duplicate) VALUES
			(1, 1, 1, '{"title":"None","passes":[]}', 'unlinked', '[]', 'read_through', 'separate'),
			(2, 1, 2, '{"title":"One","passes":[{"outcome":"finished"}]}', 'unlinked', '[]', 'read_through', 'same_book_days'),
			(3, 1, 3, '{"title":"Two","passes":[{"outcome":"finished"},{"outcome":"finished"}]}', 'unlinked', '[]', 'book', 'same_imported_days')`,
	} {
		_, err := db.ExecContext(ctx, query)
		require.NoError(t, err, query)
	}

	_, err := migrator.Migrate(ctx)
	require.NoError(t, err)

	marshal := func(choices ...models.HistoryImportRowPassChoice) string {
		if choices == nil {
			choices = []models.HistoryImportRowPassChoice{}
		}
		raw, err := json.Marshal(choices)
		require.NoError(t, err)
		return string(raw)
	}
	var stored []string
	require.NoError(t, db.NewRaw(`SELECT pass_choices FROM history_import_rows ORDER BY id`).Scan(ctx, &stored))
	assert.Equal(t, []string{
		marshal(),
		marshal(models.HistoryImportRowPassChoice{KeepDays: "read_through", Duplicate: "same_book_days"}),
		marshal(
			models.HistoryImportRowPassChoice{KeepDays: "book", Duplicate: "same_imported_days"},
			models.HistoryImportRowPassChoice{KeepDays: "book", Duplicate: "same_imported_days"},
		),
	}, stored)
	assert.NotContains(t, columnNames(ctx, t, db, "history_import_rows"), "keep_days")
	assert.NotContains(t, columnNames(ctx, t, db, "history_import_rows"), "duplicate")
	for _, column := range []string{"known_as", "merged_passes", "outlives_copy"} {
		assert.Contains(t, columnNames(ctx, t, db, "read_throughs"), column)
	}

	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
	var rows []struct {
		KeepDays  string `bun:"keep_days"`
		Duplicate string `bun:"duplicate"`
	}
	require.NoError(t, db.NewRaw(`SELECT keep_days, duplicate FROM history_import_rows ORDER BY id`).Scan(ctx, &rows))
	require.Len(t, rows, 3)
	assert.Equal(t, "book", rows[0].KeepDays, "a row with no passes takes the defaults")
	assert.Equal(t, "separate", rows[0].Duplicate)
	assert.Equal(t, "read_through", rows[1].KeepDays)
	assert.Equal(t, "same_book_days", rows[1].Duplicate)
	assert.Equal(t, "book", rows[2].KeepDays)
	assert.Equal(t, "same_imported_days", rows[2].Duplicate)
	assert.NotContains(t, columnNames(ctx, t, db, "history_import_rows"), "pass_choices")
	assert.NotContains(t, columnNames(ctx, t, db, "read_throughs"), "outlives_copy")
}

// Bun records a migration, and a rollback, after it commits, so a server
// stopped between the two runs it again.
func TestRememberImportChoices_RunsAgainAfterAnInterruptedRecord(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigrationTestDB(t)
	migrator := migrateToBefore(ctx, t, db, rememberImportChoicesMigrationName)
	_, err := migrator.Migrate(ctx)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, "DELETE FROM bun_migrations WHERE name = ?", rememberImportChoicesMigrationName)
	require.NoError(t, err)
	_, err = migrator.Migrate(ctx)
	require.NoError(t, err)

	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "INSERT INTO bun_migrations (name, group_id, migrated_at) VALUES (?, 1, CURRENT_TIMESTAMP)", rememberImportChoicesMigrationName)
	require.NoError(t, err)
	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
}
