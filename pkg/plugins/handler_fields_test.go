package plugins

import (
	"context"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// failSecondFieldWrite makes the second insert into table fail, so a request
// that writes several field settings fails part way.
func failSecondFieldWrite(t *testing.T, svc *Service, table string) {
	t.Helper()
	_, err := svc.db.Exec(`CREATE TRIGGER fail_second_field_write BEFORE INSERT ON ` + table + `
		WHEN (SELECT COUNT(*) FROM ` + table + `) >= 1
		BEGIN SELECT RAISE(ABORT, 'injected field setting fault'); END`)
	require.NoError(t, err)
}

// The Series and Number switch writes both members in one transaction, so
// a failure part way leaves neither changed.
func TestSetFieldSettings_SeriesMembersRollBackTogether(t *testing.T) {
	t.Parallel()
	h, svc, _ := newSeriesFieldsHandler(t)
	failSecondFieldWrite(t, svc, "plugin_field_settings")

	c := newErrorTestContext(`{"fields":{"series":false}}`, "scope", "community", "id", "test-plugin")
	assertServerFault(t, h.setFieldSettings(c))

	settings, err := svc.GetFieldSettings(context.Background(), "community", "test-plugin")
	require.NoError(t, err)
	assert.Empty(t, settings)
}

func TestSetLibraryFieldSettings_SeriesMembersRollBackTogether(t *testing.T) {
	t.Parallel()
	h, svc, libraryID := newSeriesFieldsHandler(t)
	failSecondFieldWrite(t, svc, "library_plugin_field_settings")

	c := newErrorTestContext(`{"fields":{"series":false}}`,
		"id", strconv.Itoa(libraryID), "scope", "community", "pluginId", "test-plugin")
	assertServerFault(t, h.setLibraryFieldSettings(c))

	settings, err := svc.GetLibraryFieldSettings(context.Background(), libraryID, "community", "test-plugin")
	require.NoError(t, err)
	assert.Empty(t, settings)
}
