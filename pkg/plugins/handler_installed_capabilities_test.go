package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// listInstalledResponse runs GET /plugins/installed and indexes the response
// by plugin id.
func listInstalledResponse(t *testing.T, h *handler) map[string]PluginResponse {
	t.Helper()
	c, rec := pluginRequestContext("", "", "")
	require.NoError(t, h.listInstalled(c))
	var body []PluginResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	byID := make(map[string]PluginResponse, len(body))
	for _, p := range body {
		byID[p.ID] = p
	}
	return byID
}

// The installed list carries the capabilities each plugin's own installed
// manifest declares, whether or not it is loaded, so a plugin installed from
// a URL or a local folder, which no repository lists, shows them too.
func TestListInstalled_CapabilitiesComeFromTheInstalledManifest(t *testing.T) {
	t.Parallel()
	e := newLifecycleEnv(t)
	e.install(t, lifecycleSpec{id: "active", version: "1.0.0", enricher: true}, models.PluginStatusActive, "")
	e.install(t, lifecycleSpec{id: "off", version: "1.0.0", parser: true}, models.PluginStatusDisabled, "")
	e.install(t, lifecycleSpec{id: "broken", version: "1.0.0", enricher: true}, models.PluginStatusMalfunctioned, "")
	require.NoError(t, os.WriteFile(filepath.Join(e.pluginDir, "test", "broken", "manifest.json"), []byte("{"), 0o644))
	e.install(t, lifecycleSpec{id: "gone", version: "1.0.0", enricher: true}, models.PluginStatusDisabled, "")
	require.NoError(t, os.RemoveAll(filepath.Join(e.pluginDir, "test", "gone")))

	byID := listInstalledResponse(t, e.h)

	require.NotNil(t, byID["active"].Capabilities)
	require.NotNil(t, byID["active"].Capabilities.MetadataEnricher)
	assert.Equal(t, []string{"epub"}, byID["active"].Capabilities.MetadataEnricher.FileTypes)
	assert.Nil(t, byID["active"].Capabilities.FileParser)

	require.NotNil(t, byID["off"].Capabilities)
	require.NotNil(t, byID["off"].Capabilities.FileParser)
	assert.Equal(t, []string{"lcx"}, byID["off"].Capabilities.FileParser.Types)

	assert.Nil(t, byID["broken"].Capabilities, "a manifest that does not parse declares nothing")
	assert.Nil(t, byID["gone"].Capabilities, "a missing manifest declares nothing")
}

// The key is always present, null when the manifest declares nothing.
func TestListInstalled_CapabilitiesKeyIsAlwaysPresent(t *testing.T) {
	t.Parallel()
	e := newLifecycleEnv(t)
	e.install(t, lifecycleSpec{id: "gone", version: "1.0.0"}, models.PluginStatusDisabled, "")
	require.NoError(t, os.RemoveAll(filepath.Join(e.pluginDir, "test", "gone")))

	c, rec := pluginRequestContext("", "", "")
	require.NoError(t, e.h.listInstalled(c))
	var body []map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Len(t, body, 1)
	assert.JSONEq(t, "null", string(body[0]["capabilities"]))
}

// A manifest the server cannot read for a reason other than its absence is
// a server fault, not a plugin that declares nothing.
func TestListInstalled_UnreadableManifestIsServerError(t *testing.T) {
	t.Parallel()
	skipIfRoot(t)
	e := newLifecycleEnv(t)
	e.install(t, lifecycleSpec{id: "locked", version: "1.0.0", enricher: true}, models.PluginStatusDisabled, "")
	manifest := filepath.Join(e.pluginDir, "test", "locked", "manifest.json")
	require.NoError(t, os.Chmod(manifest, 0o000))
	t.Cleanup(func() { _ = os.Chmod(manifest, 0o644) })

	c, _ := pluginRequestContext("", "", "")
	assertServerFault(t, e.h.listInstalled(c))
}

// Mutations return the same shape as the list, so the page that made them
// sees the plugin's capabilities without refetching.
func TestUpdate_ReturnsInstalledCapabilities(t *testing.T) {
	t.Parallel()
	e := newLifecycleEnv(t)
	e.install(t, lifecycleSpec{id: "en", version: "1.0.0", enricher: true}, models.PluginStatusDisabled, "")

	c, rec := pluginRequestContext(`{"enabled":true}`, "test", "en")
	require.NoError(t, e.h.update(c))
	var body PluginResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "en", body.ID)
	require.NotNil(t, body.Capabilities)
	assert.NotNil(t, body.Capabilities.MetadataEnricher)
}
