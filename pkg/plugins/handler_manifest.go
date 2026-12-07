package plugins

import (
	"database/sql"
	"net/http"
	"os"
	"path/filepath"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/errcodes"
)

// getManifest returns the raw manifest.json for an installed plugin.
func (h *handler) getManifest(c echo.Context) error {
	ctx := c.Request().Context()
	scope := c.Param("scope")
	id := c.Param("id")

	if err := validatePluginRef(scope, id); err != nil {
		return err
	}

	if _, err := h.service.RetrievePlugin(ctx, scope, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errcodes.NotFound("Plugin")
		}
		return errors.WithStack(err)
	}

	manifestPath := filepath.Join(h.installer.PluginDir(), scope, id, "manifest.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		if os.IsNotExist(err) {
			return errcodes.NotFound("Manifest")
		}
		return errors.WithStack(err)
	}

	return c.Blob(http.StatusOK, "application/json", data)
}

func (h *handler) getConfig(c echo.Context) error {
	ctx := c.Request().Context()
	scope := c.Param("scope")
	id := c.Param("id")

	if err := validatePluginRef(scope, id); err != nil {
		return err
	}

	// The manifest says which values are secrets. A plugin without a
	// runtime (disabled, unsupported, or failed to load) has its schema read
	// from disk, so its secrets stay masked too.
	manifest, err := h.installedManifest(scope, id)
	if err != nil {
		return err
	}
	schema := ConfigSchema{}
	declaredFields := []string{}
	values := map[string]interface{}{}
	// Without a manifest nothing says which values are secrets, so none
	// are returned.
	if manifest != nil {
		if manifest.ConfigSchema != nil {
			schema = manifest.ConfigSchema
		}
		if enricher := manifest.Capabilities.MetadataEnricher; enricher != nil && enricher.Fields != nil {
			declaredFields = enricher.Fields
		}
		values, err = h.service.GetConfig(ctx, scope, id, schema, false)
		if err != nil {
			return errors.WithStack(err)
		}
	}

	// Get field settings
	fieldSettings, err := h.service.GetFieldSettings(ctx, scope, id)
	if err != nil {
		return errors.WithStack(err)
	}

	// Get plugin for confidence threshold
	plugin, err := h.service.GetPlugin(ctx, scope, id)
	if err != nil {
		return errors.WithStack(err)
	}

	var confidenceThreshold *float64
	if plugin != nil {
		confidenceThreshold = plugin.ConfidenceThreshold
	}

	return c.JSON(http.StatusOK, PluginConfigResponse{
		Schema:              schema,
		Values:              values,
		DeclaredFields:      declaredFields,
		FieldSettings:       fieldSettings,
		ConfidenceThreshold: confidenceThreshold,
	})
}
