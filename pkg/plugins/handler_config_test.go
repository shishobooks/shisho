package plugins

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// secretSchema is a configSchema with one secret and one plain field.
var secretSchema = map[string]any{
	"apiKey": map[string]any{"type": "string", "label": "API Key", "secret": true},
	"region": map[string]any{"type": "string", "label": "Region"},
}

// getConfigResponse runs GET /plugins/installed/test/:id/config.
func getConfigResponse(t *testing.T, h *handler, id string) PluginConfigResponse {
	t.Helper()
	c, rec := pluginRequestContext("", "test", id)
	require.NoError(t, h.getConfig(c))
	require.Equal(t, http.StatusOK, rec.Code)
	var body PluginConfigResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return body
}

// A plugin with no runtime still masks its secrets: the schema comes from
// the manifest on disk, so config:read never sees a saved secret in plain
// text.
func TestGetConfig_PluginWithoutRuntimeMasksSecrets(t *testing.T) {
	t.Parallel()
	e := newLifecycleEnv(t)
	spec := lifecycleSpec{id: "en", version: "1.0.0", enricher: true, configSchema: secretSchema}
	e.install(t, spec, models.PluginStatusActive, "")

	c, _ := pluginRequestContext(`{"config":{"apiKey":"hunter2","region":"eu"}}`, "test", "en")
	require.NoError(t, e.h.update(c))
	c, _ = pluginRequestContext(`{"enabled":false}`, "test", "en")
	require.NoError(t, e.h.update(c))
	require.Nil(t, e.mgr.GetRuntime("test", "en"))

	body := getConfigResponse(t, e.h, "en")
	assert.Equal(t, map[string]any{"apiKey": ConfigSecretMask, "region": "eu"}, body.Values)
	require.Contains(t, body.Schema, "apiKey")
	assert.True(t, body.Schema["apiKey"].Secret)
	assert.Equal(t, []string{"title"}, body.DeclaredFields)

	// Malfunctioned and unsupported plugins have no runtime either.
	for _, status := range []models.PluginStatus{models.PluginStatusMalfunctioned, models.PluginStatusNotSupported} {
		e.install(t, lifecycleSpec{id: "other", version: "1.0.0", configSchema: secretSchema}, status, "")
		require.NoError(t, e.svc.SetConfig(context.Background(), "test", "other", "apiKey", "hunter2"))
		body := getConfigResponse(t, e.h, "other")
		assert.Equal(t, map[string]any{"apiKey": ConfigSecretMask}, body.Values, "status %d", status)
		require.NoError(t, e.svc.UninstallPlugin(context.Background(), "test", "other"))
	}
}

// Without a manifest the server cannot tell which values are secrets, so it
// returns none of them rather than guess.
func TestGetConfig_WithoutAManifestWithholdsValues(t *testing.T) {
	t.Parallel()
	e := newLifecycleEnv(t)
	for _, tt := range []struct {
		id     string
		damage func(dir string)
	}{
		{"unparsable", func(dir string) {
			require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), []byte("{"), 0o644))
		}},
		{"missing", func(dir string) { require.NoError(t, os.RemoveAll(dir)) }},
	} {
		e.install(t, lifecycleSpec{id: tt.id, version: "1.0.0", configSchema: secretSchema}, models.PluginStatusDisabled, "")
		require.NoError(t, e.svc.SetConfig(context.Background(), "test", tt.id, "apiKey", "hunter2"))
		tt.damage(filepath.Join(e.pluginDir, "test", tt.id))

		body := getConfigResponse(t, e.h, tt.id)
		assert.Empty(t, body.Values, tt.id)
		assert.Empty(t, body.Schema, tt.id)
	}
}

// A manifest the server cannot read for a reason other than its absence is
// a server fault, not a plugin with no secrets.
func TestGetConfig_UnreadableManifestIsServerError(t *testing.T) {
	t.Parallel()
	skipIfRoot(t)
	e := newLifecycleEnv(t)
	e.install(t, lifecycleSpec{id: "locked", version: "1.0.0", configSchema: secretSchema}, models.PluginStatusDisabled, "")
	require.NoError(t, e.svc.SetConfig(context.Background(), "test", "locked", "apiKey", "hunter2"))
	manifest := filepath.Join(e.pluginDir, "test", "locked", "manifest.json")
	require.NoError(t, os.Chmod(manifest, 0o000))
	t.Cleanup(func() { _ = os.Chmod(manifest, 0o644) })

	c, _ := pluginRequestContext("", "test", "locked")
	assertServerFault(t, e.h.getConfig(c))
}

// The route reads the plugin directory, so it rejects an unsafe scope or id.
func TestGetConfig_RejectsUnsafePluginRef(t *testing.T) {
	t.Parallel()
	e := newLifecycleEnv(t)
	c, _ := pluginRequestContext("", "..", "en")
	assertErrcodeFields(t, e.h.getConfig(c), http.StatusUnprocessableEntity, "validation_error")
}

// A save that sends the mask for a secret keeps the saved value, so a page
// left open across an upgrade, or a mask typed by hand, never overwrites it.
func TestUpdate_SecretMaskKeepsTheSavedValue(t *testing.T) {
	t.Parallel()
	for _, status := range []models.PluginStatus{models.PluginStatusActive, models.PluginStatusDisabled} {
		e := newLifecycleEnv(t)
		e.install(t, lifecycleSpec{id: "en", version: "1.0.0", configSchema: secretSchema}, status, "")
		require.NoError(t, e.svc.SetConfig(context.Background(), "test", "en", "apiKey", "hunter2"))

		c, _ := pluginRequestContext(`{"config":{"apiKey":"***","region":"***"}}`, "test", "en")
		require.NoError(t, e.h.update(c))

		raw, err := e.svc.GetAllConfigRaw(context.Background(), "test", "en")
		require.NoError(t, err)
		require.NotNil(t, raw["apiKey"])
		assert.Equal(t, "hunter2", *raw["apiKey"], "status %d", status)
		// The mask means nothing for a field that is not a secret.
		require.NotNil(t, raw["region"])
		assert.Equal(t, ConfigSecretMask, *raw["region"], "status %d", status)
	}
}

// Without a manifest the server cannot tell which fields are secrets, so it
// keeps the saved value of any field sent as the mask.
func TestUpdate_SecretMaskWithoutAManifestKeepsEverySavedValue(t *testing.T) {
	t.Parallel()
	e := newLifecycleEnv(t)
	e.install(t, lifecycleSpec{id: "en", version: "1.0.0", configSchema: secretSchema}, models.PluginStatusDisabled, "")
	require.NoError(t, e.svc.SetConfig(context.Background(), "test", "en", "apiKey", "hunter2"))
	require.NoError(t, os.WriteFile(filepath.Join(e.pluginDir, "test", "en", "manifest.json"), []byte("{"), 0o644))

	c, _ := pluginRequestContext(`{"config":{"apiKey":"***","region":"us"}}`, "test", "en")
	require.NoError(t, e.h.update(c))

	raw, err := e.svc.GetAllConfigRaw(context.Background(), "test", "en")
	require.NoError(t, err)
	require.NotNil(t, raw["apiKey"])
	assert.Equal(t, "hunter2", *raw["apiKey"])
	require.NotNil(t, raw["region"])
	assert.Equal(t, "us", *raw["region"])
}

// A PATCH that answers 500 has changed nothing: the manifest read the
// response needs happens before any write.
func TestUpdate_UnreadableManifestChangesNothing(t *testing.T) {
	t.Parallel()
	skipIfRoot(t)

	t.Run("settings of a disabled plugin", func(t *testing.T) {
		t.Parallel()
		e := newLifecycleEnv(t)
		e.install(t, lifecycleSpec{id: "en", version: "1.0.0", configSchema: secretSchema}, models.PluginStatusDisabled, "")
		manifest := filepath.Join(e.pluginDir, "test", "en", "manifest.json")
		require.NoError(t, os.Chmod(manifest, 0o000))
		t.Cleanup(func() { _ = os.Chmod(manifest, 0o644) })

		c, _ := pluginRequestContext(`{"auto_update":false,"confidence_threshold":0.5,"config":{"region":"us"}}`, "test", "en")
		assertServerFault(t, e.h.update(c))

		row := e.row(t, "en")
		assert.True(t, row.AutoUpdate)
		assert.Nil(t, row.ConfidenceThreshold)
		raw, err := e.svc.GetAllConfigRaw(context.Background(), "test", "en")
		require.NoError(t, err)
		assert.Empty(t, raw)
	})

	t.Run("disabling an active plugin", func(t *testing.T) {
		t.Parallel()
		e := newLifecycleEnv(t)
		e.install(t, lifecycleSpec{id: "en", version: "1.0.0", enricher: true}, models.PluginStatusActive, "")
		manifest := filepath.Join(e.pluginDir, "test", "en", "manifest.json")
		require.NoError(t, os.Chmod(manifest, 0o000))
		t.Cleanup(func() { _ = os.Chmod(manifest, 0o644) })

		c, _ := pluginRequestContext(`{"enabled":false}`, "test", "en")
		assertServerFault(t, e.h.update(c))

		assert.Equal(t, models.PluginStatusActive, e.row(t, "en").Status)
		assert.NotNil(t, e.mgr.GetRuntime("test", "en"))
	})
}

// renamedSecretSchema is secretSchema after a version renamed apiKey.
var renamedSecretSchema = map[string]any{
	"token":  map[string]any{"type": "string", "label": "Token", "secret": true},
	"region": map[string]any{"type": "string", "label": "Region"},
}

// A value saved for a key the installed version no longer declares stays
// out of the config read: nothing says whether it is a secret, so it is
// never returned in plain text.
func TestGetConfig_OmitsKeysTheManifestNoLongerDeclares(t *testing.T) {
	t.Parallel()
	for _, status := range []models.PluginStatus{models.PluginStatusActive, models.PluginStatusDisabled} {
		e := newLifecycleEnv(t)
		e.install(t, lifecycleSpec{id: "en", version: "1.0.0", configSchema: secretSchema}, status, "")
		ctx := context.Background()
		require.NoError(t, e.svc.SetConfig(ctx, "test", "en", "apiKey", "hunter2"))
		require.NoError(t, e.svc.SetConfig(ctx, "test", "en", "region", "eu"))

		writeLive(t, e.pluginDir, lifecycleSpec{id: "en", version: "2.0.0", configSchema: renamedSecretSchema})
		if status == models.PluginStatusActive {
			c, _ := pluginRequestContext("", "test", "en")
			require.NoError(t, e.h.reload(c))
		}

		body := getConfigResponse(t, e.h, "en")
		assert.Equal(t, map[string]any{"region": "eu"}, body.Values, "status %d", status)
	}
}

// The mask sent for a key the installed version doesn't declare keeps the
// saved value: only a declared field that isn't a secret takes the mask as
// its value.
func TestUpdate_SecretMaskKeepsAnUndeclaredKeysSavedValue(t *testing.T) {
	t.Parallel()
	e := newLifecycleEnv(t)
	e.install(t, lifecycleSpec{id: "en", version: "1.0.0", configSchema: secretSchema}, models.PluginStatusDisabled, "")
	require.NoError(t, e.svc.SetConfig(context.Background(), "test", "en", "apiKey", "hunter2"))
	writeLive(t, e.pluginDir, lifecycleSpec{id: "en", version: "2.0.0", configSchema: renamedSecretSchema})

	c, _ := pluginRequestContext(`{"config":{"apiKey":"***"}}`, "test", "en")
	require.NoError(t, e.h.update(c))

	raw, err := e.svc.GetAllConfigRaw(context.Background(), "test", "en")
	require.NoError(t, err)
	require.NotNil(t, raw["apiKey"])
	assert.Equal(t, "hunter2", *raw["apiKey"])
}

// A PATCH whose late write fails answers 500 and has changed nothing: the
// enable or disable, auto_update, the config, and the threshold commit
// together, and the runtime and its event follow only that commit.
func TestUpdate_FailedLateWriteChangesNothing(t *testing.T) {
	t.Parallel()

	t.Run("config write fails while enabling", func(t *testing.T) {
		t.Parallel()
		e := newLifecycleEnv(t)
		e.install(t, lifecycleSpec{id: "en", version: "1.0.0", enricher: true, configSchema: secretSchema}, models.PluginStatusDisabled, "")
		var events []PluginEvent
		e.mgr.SetEventCallback(func(ev PluginEvent) { events = append(events, ev) })
		_, err := e.db.Exec(`CREATE TRIGGER fail_config BEFORE INSERT ON plugin_configs BEGIN SELECT RAISE(ABORT, 'injected'); END`)
		require.NoError(t, err)

		c, _ := pluginRequestContext(`{"enabled":true,"auto_update":false,"config":{"region":"us"}}`, "test", "en")
		assertServerFault(t, e.h.update(c))

		row := e.row(t, "en")
		assert.Equal(t, models.PluginStatusDisabled, row.Status)
		assert.True(t, row.AutoUpdate)
		assert.Nil(t, e.mgr.GetRuntime("test", "en"))
		assert.Zero(t, e.count(t, "plugin_hook_configs", "en"))
		assert.Empty(t, events)
	})

	t.Run("threshold write fails while disabling", func(t *testing.T) {
		t.Parallel()
		e := newLifecycleEnv(t)
		e.install(t, lifecycleSpec{id: "en", version: "1.0.0", enricher: true, configSchema: secretSchema}, models.PluginStatusActive, "")
		var events []PluginEvent
		e.mgr.SetEventCallback(func(ev PluginEvent) { events = append(events, ev) })
		_, err := e.db.Exec(`CREATE TRIGGER fail_threshold BEFORE UPDATE OF confidence_threshold ON plugins BEGIN SELECT RAISE(ABORT, 'injected'); END`)
		require.NoError(t, err)

		c, _ := pluginRequestContext(`{"enabled":false,"auto_update":false,"confidence_threshold":0.5,"config":{"region":"us"}}`, "test", "en")
		assertServerFault(t, e.h.update(c))

		row := e.row(t, "en")
		assert.Equal(t, models.PluginStatusActive, row.Status)
		assert.True(t, row.AutoUpdate)
		assert.Nil(t, row.ConfidenceThreshold)
		assert.NotNil(t, e.mgr.GetRuntime("test", "en"))
		raw, err := e.svc.GetAllConfigRaw(context.Background(), "test", "en")
		require.NoError(t, err)
		assert.Empty(t, raw)
		assert.Empty(t, events)
	})
}
