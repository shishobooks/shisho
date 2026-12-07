package plugins

import (
	"context"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFieldGroupEnabled(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		field    string
		declared []string
		enabled  map[string]bool
		want     bool
	}{
		{
			name:     "an undeclared field is never enabled",
			field:    "title",
			declared: []string{"authors"},
			want:     false,
		},
		{
			name:     "a declared field with no setting is enabled",
			field:    "title",
			declared: []string{"title"},
			want:     true,
		},
		{
			name:     "a declared field set off is disabled",
			field:    "title",
			declared: []string{"title"},
			enabled:  map[string]bool{"title": false},
			want:     false,
		},
		{
			name:     "series is enabled when both members are on",
			field:    "series",
			declared: []string{"series", "seriesNumber"},
			enabled:  map[string]bool{"series": true, "seriesNumber": true},
			want:     true,
		},
		{
			name:     "a disabled series number turns off series when the members disagree",
			field:    "series",
			declared: []string{"series", "seriesNumber"},
			enabled:  map[string]bool{"series": true, "seriesNumber": false},
			want:     false,
		},
		{
			name:     "a disabled series turns off series number when the members disagree",
			field:    "seriesNumber",
			declared: []string{"series", "seriesNumber"},
			enabled:  map[string]bool{"series": false},
			want:     false,
		},
		{
			name:     "declaring only seriesNumber enables the series group",
			field:    "series",
			declared: []string{"seriesNumber"},
			want:     true,
		},
		{
			name:     "a setting for an undeclared member is ignored",
			field:    "series",
			declared: []string{"series"},
			enabled:  map[string]bool{"seriesNumber": false},
			want:     true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, FieldGroupEnabled(tt.field, tt.declared, tt.enabled))
		})
	}
}

func TestService_GetEffectiveFieldSettings_SeriesMembersDisagree(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	insertTestPlugin(t, db, "community", "test-plugin")
	library := insertTestLibrary(t, db, "Test Library")

	// A configuration saved before the two switches became one: Series is
	// on and Series Number is off.
	require.NoError(t, svc.SetFieldSetting(ctx, "community", "test-plugin", "seriesNumber", false))

	declared := []string{"title", "series", "seriesNumber"}
	effective, err := svc.GetEffectiveFieldSettings(ctx, library.ID, "community", "test-plugin", declared)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"title": true, "series": false, "seriesNumber": false}, effective)

	// A library that turns both members back on enables the group there.
	require.NoError(t, svc.SetLibraryFieldSetting(ctx, library.ID, "community", "test-plugin", "series", true))
	require.NoError(t, svc.SetLibraryFieldSetting(ctx, library.ID, "community", "test-plugin", "seriesNumber", true))
	effective, err = svc.GetEffectiveFieldSettings(ctx, library.ID, "community", "test-plugin", declared)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"title": true, "series": true, "seriesNumber": true}, effective)
}

// newSeriesFieldsHandler returns a handler backed by a real service whose
// manager holds community/test-plugin, an enricher declaring both series
// members.
func newSeriesFieldsHandler(t *testing.T) (*handler, *Service, int) {
	t.Helper()
	db := testdb.New(t)
	svc := NewService(db)
	insertTestPlugin(t, db, "community", "test-plugin")
	library := insertTestLibrary(t, db, "Test Library")

	m := NewManager(nil, "", "")
	m.plugins[pluginKey("community", "test-plugin")] = &Runtime{
		scope:    "community",
		pluginID: "test-plugin",
		manifest: &Manifest{Capabilities: Capabilities{MetadataEnricher: &MetadataEnricherCap{
			Fields: []string{"title", "series", "seriesNumber"},
		}}},
	}
	return NewHandler(svc, m, nil), svc, library.ID
}

func TestSetFieldSettings_WritesEverySeriesMember(t *testing.T) {
	t.Parallel()
	h, svc, _ := newSeriesFieldsHandler(t)
	ctx := context.Background()

	c := newErrorTestContext(`{"fields":{"seriesNumber":false}}`, "scope", "community", "id", "test-plugin")
	require.NoError(t, h.setFieldSettings(c))
	assert.Equal(t, http.StatusNoContent, c.Response().Status)

	settings, err := svc.GetFieldSettings(ctx, "community", "test-plugin")
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"series": false, "seriesNumber": false}, settings)

	// Turning the group on from one member clears both.
	c = newErrorTestContext(`{"fields":{"series":true}}`, "scope", "community", "id", "test-plugin")
	require.NoError(t, h.setFieldSettings(c))
	settings, err = svc.GetFieldSettings(ctx, "community", "test-plugin")
	require.NoError(t, err)
	assert.Empty(t, settings)
}

func TestSetFieldSettings_DisagreeingSeriesMembersDisableTheGroup(t *testing.T) {
	t.Parallel()
	h, svc, _ := newSeriesFieldsHandler(t)

	c := newErrorTestContext(`{"fields":{"series":true,"seriesNumber":false}}`, "scope", "community", "id", "test-plugin")
	require.NoError(t, h.setFieldSettings(c))

	settings, err := svc.GetFieldSettings(context.Background(), "community", "test-plugin")
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"series": false, "seriesNumber": false}, settings)
}

func TestSetLibraryFieldSettings_WritesEverySeriesMember(t *testing.T) {
	t.Parallel()
	h, svc, libraryID := newSeriesFieldsHandler(t)

	c := newErrorTestContext(`{"fields":{"series":false}}`,
		"id", strconv.Itoa(libraryID), "scope", "community", "pluginId", "test-plugin")
	require.NoError(t, h.setLibraryFieldSettings(c))

	settings, err := svc.GetLibraryFieldSettings(context.Background(), libraryID, "community", "test-plugin")
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"series": false, "seriesNumber": false}, settings)
}

// fieldGroupsTS is the frontend's copy of fieldGroups, which draws one
// switch per group on the settings page.
const fieldGroupsTS = "../../app/utils/pluginFieldGroups.ts"

var (
	tsFieldGroupsDecl   = regexp.MustCompile(`(?s)const FIELD_GROUPS\b.*?=\s*\[(.*?)\n\];`)
	tsFieldGroupMembers = regexp.MustCompile(`fields:\s*\[([^\]]*)\]`)
)

// The settings page and the server must group the same fields, or the page
// shows one switch for fields the server applies separately (or the
// reverse).
func TestFieldGroups_MatchTheFrontend(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(fieldGroupsTS)
	require.NoError(t, err)
	assert.Equal(t, fieldGroups, parseTSFieldGroups(t, string(data)),
		"fieldGroups and FIELD_GROUPS in %s differ; change both", fieldGroupsTS)
}

func parseTSFieldGroups(t *testing.T, src string) [][]string {
	t.Helper()
	decl := tsFieldGroupsDecl.FindStringSubmatch(src)
	require.NotNil(t, decl, "FIELD_GROUPS not found in %s", fieldGroupsTS)
	var groups [][]string
	for _, m := range tsFieldGroupMembers.FindAllStringSubmatch(decl[1], -1) {
		var members []string
		for _, lit := range tsStringLiteral.FindAllStringSubmatch(m[1], -1) {
			members = append(members, lit[1])
		}
		groups = append(groups, members)
	}
	require.NotEmpty(t, groups, "no fields lists found in FIELD_GROUPS in %s", fieldGroupsTS)
	return groups
}
