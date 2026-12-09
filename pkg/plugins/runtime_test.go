package plugins

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testdataRoot = "testdata"

func TestLoadPlugin_SimpleEnricher(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(testdataRoot, "simple-enricher")
	rt, err := LoadPlugin(dir, "official", "simple-enricher")
	require.NoError(t, err)
	require.NotNil(t, rt)

	hooks := rt.HookTypes()
	assert.Equal(t, []string{"metadataEnricher"}, hooks)
}

func TestLoadPlugin_MultiHook(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(testdataRoot, "multi-hook")
	rt, err := LoadPlugin(dir, "official", "multi-hook")
	require.NoError(t, err)
	require.NotNil(t, rt)

	hooks := rt.HookTypes()
	assert.Equal(t, []string{"fileParser", "inputConverter"}, hooks)
}

func TestLoadPlugin_UndeclaredHook(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(testdataRoot, "undeclared-hook")
	_, err := LoadPlugin(dir, "official", "undeclared")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "exports 'metadataEnricher' but manifest does not declare it")
}

func TestLoadPlugin_MissingMainJS(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(testdataRoot, "missing-mainjs")
	_, err := LoadPlugin(dir, "official", "missing-mainjs")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to read main.js")
}

func TestLoadPlugin_InvalidJS(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(testdataRoot, "invalid-js")
	_, err := LoadPlugin(dir, "official", "invalid-js")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to execute main.js")
}

func TestLoadPlugin_ManifestReturned(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(testdataRoot, "simple-enricher")
	rt, err := LoadPlugin(dir, "official", "simple-enricher")
	require.NoError(t, err)
	require.NotNil(t, rt)

	m := rt.Manifest()
	require.NotNil(t, m)
	assert.Equal(t, "simple-enricher", m.ID)
	assert.Equal(t, "Simple Enricher", m.Name)
	assert.Equal(t, "1.0.0", m.Version)
	assert.Equal(t, 1, m.ManifestVersion)
	require.NotNil(t, m.Capabilities.MetadataEnricher)
	assert.Equal(t, "Test enricher", m.Capabilities.MetadataEnricher.Description)
	assert.Equal(t, []string{"epub"}, m.Capabilities.MetadataEnricher.FileTypes)
}

func TestLoadPlugin_MetadataEnricherFieldValidation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		manifest    string
		mainJS      string
		wantErr     string
		wantFields  []string
		wantWarning string
	}{
		{
			name: "valid fields - should load successfully",
			manifest: `{
				"manifestVersion": 1,
				"id": "test-enricher",
				"name": "Test Enricher",
				"version": "1.0.0",
				"capabilities": {
					"metadataEnricher": {
						"fileTypes": ["epub"],
						"fields": ["title", "authors", "cover"]
					}
				}
			}`,
			mainJS: `var plugin = (function() {
				return { metadataEnricher: { enrich: function() { return { modified: false }; } } };
			})();`,
			wantFields: []string{"title", "authors", "cover"},
		},
		{
			name: "invalid field name - should fail with error",
			manifest: `{
				"manifestVersion": 1,
				"id": "test-enricher",
				"name": "Test Enricher",
				"version": "1.0.0",
				"capabilities": {
					"metadataEnricher": {
						"fileTypes": ["epub"],
						"fields": ["title", "invalid_field"]
					}
				}
			}`,
			mainJS: `var plugin = (function() {
				return { metadataEnricher: { enrich: function() { return { modified: false }; } } };
			})();`,
			wantErr: `invalid metadata field "invalid_field"`,
		},
		{
			name: "missing fields - enricher disabled with warning",
			manifest: `{
				"manifestVersion": 1,
				"id": "test-enricher",
				"name": "Test Enricher",
				"version": "1.0.0",
				"capabilities": {
					"metadataEnricher": {
						"fileTypes": ["epub"]
					}
				}
			}`,
			mainJS: `var plugin = (function() {
				return { metadataEnricher: { enrich: function() { return { modified: false }; } } };
			})();`,
			wantErr:     "",
			wantWarning: "metadataEnricher requires fields declaration",
		},
		{
			name: "empty fields array - enricher disabled with warning",
			manifest: `{
				"manifestVersion": 1,
				"id": "test-enricher",
				"name": "Test Enricher",
				"version": "1.0.0",
				"capabilities": {
					"metadataEnricher": {
						"fileTypes": ["epub"],
						"fields": []
					}
				}
			}`,
			mainJS: `var plugin = (function() {
				return { metadataEnricher: { enrich: function() { return { modified: false }; } } };
			})();`,
			wantErr:     "",
			wantWarning: "metadataEnricher requires fields declaration",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			// Create temp directory with plugin files
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(tt.manifest), 0644))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "main.js"), []byte(tt.mainJS), 0644))

			rt, err := LoadPlugin(dir, "test", "test-enricher")

			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}

			require.NoError(t, err)
			require.NotNil(t, rt)

			if len(tt.wantFields) > 0 {
				// Valid fields case: enricher should be enabled
				enricherCap := rt.Manifest().Capabilities.MetadataEnricher
				require.NotNil(t, enricherCap)
				assert.Equal(t, tt.wantFields, enricherCap.Fields)
				assert.Empty(t, rt.LoadWarning())
				assert.Contains(t, rt.HookTypes(), "metadataEnricher")
			}

			if tt.wantWarning != "" {
				// Missing fields case: enricher should be disabled with warning
				assert.Equal(t, tt.wantWarning, rt.LoadWarning())
				// Enricher hook should not be in the hook types
				assert.NotContains(t, rt.HookTypes(), "metadataEnricher")
			}
		})
	}
}

// A runtime's code hash covers its manifest and main.js, so new code under
// the same version gets a new hash.
func TestLoadPlugin_CodeHash(t *testing.T) {
	t.Parallel()
	write := func(mainJS string) string {
		dir := t.TempDir()
		manifest := `{"manifestVersion": 1, "id": "hashed", "name": "Hashed", "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["pdf"], "targetType": "epub"}}}`
		require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "main.js"), []byte(mainJS), 0o644))
		return dir
	}
	load := func(dir string) string {
		rt, err := LoadPlugin(dir, "test", "hashed")
		require.NoError(t, err)
		return rt.CodeHash()
	}
	v1 := `var plugin = {inputConverter: {convert: function() { return {success: false}; }}};`
	v2 := `var plugin = {inputConverter: {convert: function() { return {success: false, reason: "x"}; }}};`

	first := load(write(v1))
	assert.NotEmpty(t, first)
	assert.Equal(t, first, load(write(v1)))
	assert.NotEqual(t, first, load(write(v2)))
}

// writeParserPlugin writes a plugin that declares a fileParser and runs
// mainJS, returning its directory.
func writeParserPlugin(t *testing.T, mainJS string) string {
	t.Helper()
	dir := t.TempDir()
	manifest := `{"manifestVersion": 1, "id": "loader", "name": "Loader", "version": "1.0.0",
  "capabilities": {"fileParser": {"types": ["txt"]}}}`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.js"), []byte(mainJS), 0o644))
	return dir
}

func TestLoadPlugin_PanicInTopLevelCodeIsAnError(t *testing.T) {
	t.Parallel()
	dir := writeParserPlugin(t, `boom(); var plugin = {};`)
	prepare := func(rt *Runtime) error {
		return rt.vm.Set("boom", func() { panic("native failure") })
	}

	_, err := loadPlugin(dir, "test", "loader", prepare, time.Minute)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "native failure")
}

func TestLoadPlugin_PluginGetterIsCovered(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		getter string
		want   string
	}{
		"throws": {`throw new Error("no plugin today")`, "no plugin today"},
		"stalls": {`while (true) {}`, "took longer than"},
		"hook throws": {
			`return Object.defineProperty({}, "fileParser", {get: function() { throw new Error("no parser") }})`,
			"no parser",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := writeParserPlugin(t, `Object.defineProperty(globalThis, "plugin", {get: function() { `+tc.getter+` }});`)

			_, err := loadPlugin(dir, "test", "loader", nil, 200*time.Millisecond)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

// A prepare failure is the server's, kept apart from the plugin's own load
// errors, and main.js doesn't run after it.
func TestLoadPlugin_PrepareFailureIsAPrepareError(t *testing.T) {
	t.Parallel()
	dir := writeParserPlugin(t, `ran = true; var plugin = {};`)
	var rt *Runtime
	prepare := func(r *Runtime) error {
		rt = r
		return errors.New("no host APIs")
	}

	_, err := loadPlugin(dir, "test", "loader", prepare, time.Minute)
	var prepErr *prepareError
	require.ErrorAs(t, err, &prepErr)
	assert.Contains(t, err.Error(), "no host APIs")
	require.NotNil(t, rt)
	assert.Nil(t, rt.vm.Get("ran"), "main.js didn't run")
}

// Describing a thrown value runs its toString, which is plugin code, so it
// happens within the limit too.
func TestLoadPlugin_ThrownValueIsDescribedWithinTheLimit(t *testing.T) {
	t.Parallel()
	dir := writeParserPlugin(t, `throw {toString: function() { while (true) {} }};`)

	_, err := loadPlugin(dir, "test", "loader", nil, 200*time.Millisecond)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "took longer than")
}

// blockingConfig answers no config read until its context ends, like a
// read waiting for the database.
type blockingConfig struct{}

func (blockingConfig) GetConfigRaw(ctx context.Context, _, _, _ string) (*string, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func (blockingConfig) GetAllConfigRaw(ctx context.Context, _, _ string) (map[string]*string, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestLoadPlugin_ConfigReadsStopAtTheLimit(t *testing.T) {
	t.Parallel()
	for name, call := range map[string]string{"get": `shisho.config.get("key")`, "getAll": `shisho.config.getAll()`} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := writeParserPlugin(t, call+`; var plugin = {};`)
			prepare := func(rt *Runtime) error { return InjectHostAPIs(rt, blockingConfig{}) }

			_, err := loadPlugin(dir, "test", "loader", prepare, 200*time.Millisecond)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "took longer than")
		})
	}
}
