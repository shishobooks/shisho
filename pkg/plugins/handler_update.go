package plugins

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

func (h *handler) update(c echo.Context) error {
	ctx := c.Request().Context()

	scope := c.Param("scope")
	id := c.Param("id")
	if err := validatePluginRef(scope, id); err != nil {
		return err
	}

	var payload UpdatePluginPayload
	if err := c.Bind(&payload); err != nil {
		return errors.WithStack(err)
	}

	// Validate everything before changing anything.
	clearThreshold := payload.ClearConfidenceThreshold != nil && *payload.ClearConfidenceThreshold
	if !clearThreshold && payload.ConfidenceThreshold != nil &&
		(*payload.ConfidenceThreshold < 0 || *payload.ConfidenceThreshold > 1) {
		return errcodes.ValidationError("confidence_threshold must be between 0 and 1")
	}

	unlock := h.manager.lockPlugin(scope, id)
	defer unlock()

	plugin, err := h.service.RetrievePlugin(ctx, scope, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errcodes.NotFound("Plugin")
		}
		return errors.WithStack(err)
	}

	// Read the manifest on disk before writing anything, so a read failure
	// is a 500 that has changed nothing. The response declares it when the
	// plugin ends up without a runtime, and the config writes go by its
	// schema.
	onDisk, err := h.manifestOnDisk(scope, id)
	if err != nil {
		return err
	}

	now := time.Now()
	plugin.UpdatedAt = &now

	// Stage an enable or disable without changing any store: loading the
	// runtime reads the plugin directory, which must not happen inside the
	// transaction below. rt is the runtime to register once it commits.
	var (
		transition bool
		rt         *Runtime
		loadErr    error
	)
	if payload.Enabled != nil {
		wasActive := plugin.Status == models.PluginStatusActive
		if *payload.Enabled && !wasActive {
			transition = true
			rt, loadErr, err = h.manager.stageEnable(plugin)
			if err != nil {
				// A server fault, not the plugin's: its state is unchanged.
				return errors.WithStack(err)
			}
		} else if !*payload.Enabled && wasActive {
			transition = true
			plugin.Status = models.PluginStatusDisabled
			plugin.LoadError = nil
		}
	}

	// The config writes go by the schema of the version that is loaded once
	// this request is done.
	manifest := onDisk
	if rt != nil {
		manifest = rt.Manifest()
	} else if !transition {
		if current := h.manager.GetRuntime(scope, id); current != nil {
			manifest = current.Manifest()
		}
	}

	// The setting is Shisho's, offered only for a converter that says its
	// output can replace the source (ADR 0038). Turning it off is always
	// allowed.
	if payload.DeleteOriginals != nil && *payload.DeleteOriginals && !replacesSource(manifest) {
		return errcodes.ValidationError("Only an input converter whose output can replace the original can delete originals.")
	}

	if payload.AutoUpdate != nil {
		plugin.AutoUpdate = *payload.AutoUpdate
	}
	if clearThreshold {
		plugin.ConfidenceThreshold = nil
	} else if payload.ConfidenceThreshold != nil {
		plugin.ConfidenceThreshold = payload.ConfidenceThreshold
	}
	settingsColumns := []string{"auto_update", "updated_at"}
	if clearThreshold || payload.ConfidenceThreshold != nil {
		settingsColumns = append(settingsColumns, "confidence_threshold")
	}
	if payload.DeleteOriginals != nil {
		plugin.DeleteOriginals = *payload.DeleteOriginals
		settingsColumns = append(settingsColumns, "delete_originals")
	}

	// Every write commits together, so a PATCH that fails has changed
	// nothing, and the runtime and the event follow only a commit.
	err = h.service.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if transition {
			if err := writeVersion(ctx, tx, plugin, rt, false); err != nil {
				return err
			}
		}
		if _, err := tx.NewUpdate().Model(plugin).Column(settingsColumns...).WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		for key, value := range payload.Config {
			if keepsSavedSecret(manifest, key, value) {
				continue
			}
			if err := setConfig(ctx, tx, scope, id, key, value); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return errors.WithStack(err)
	}

	if transition {
		h.manager.publishVersion(plugin, rt)
		switch {
		case loadErr != nil:
			h.manager.emitEvent(PluginEventMalfunctioned, scope, id, nil)
		case rt != nil:
			h.manager.emitEvent(PluginEventEnabled, scope, id, rt.HookTypes())
		default:
			h.manager.emitEvent(PluginEventDisabled, scope, id, nil)
		}
	}

	// An enable that failed to load is a 422, reported after the other
	// writes, so a caller mixing enable and config in one payload still has
	// its config saved and sees the Malfunctioned state and its error.
	if loadErr != nil {
		return errcodes.PluginLoadFailure(loadErr.Error())
	}

	return errors.WithStack(c.JSON(http.StatusOK, pluginResponse(plugin, manifest)))
}

// replacesSource reports whether manifest declares an input converter whose
// output can replace its source.
func replacesSource(manifest *Manifest) bool {
	return manifest != nil && manifest.Capabilities.InputConverter != nil && manifest.Capabilities.InputConverter.ReplacesSource
}

// countDeletableOriginals returns how many originals the next Scans would
// delete if the plugin's "Delete originals after converting" setting were
// on, so the admin can confirm the number before turning it on.
func (h *handler) countDeletableOriginals(c echo.Context) error {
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
	count, err := h.manager.CountDeletableOriginals(ctx, scope, id)
	if err != nil {
		return err
	}
	return errors.WithStack(c.JSON(http.StatusOK, DeletableOriginalsResponse{Count: count}))
}

// keepsSavedSecret reports whether a config write of value to key stands
// for the saved value rather than replacing it: the mask the config read
// returns for a saved secret, sent back by a page that predates the field
// loading empty or by one left open across an update, or typed by hand.
// Only a field the manifest declares as not secret takes the mask as its
// value; a key it doesn't declare, or any key when there is no manifest,
// may hold a secret, so the mask keeps its saved value.
func keepsSavedSecret(manifest *Manifest, key, value string) bool {
	if value != ConfigSecretMask {
		return false
	}
	if manifest == nil {
		return true
	}
	field, ok := manifest.ConfigSchema[key]
	return !ok || field.Secret
}

// reload loads an Active plugin again from its directory, which is how a
// local plugin under development picks up changes. A version that fails to
// load is a 422 with its error stored on the plugin, and the previous
// runtime keeps running.
func (h *handler) reload(c echo.Context) error {
	ctx := c.Request().Context()
	scope := c.Param("scope")
	id := c.Param("id")
	if err := validatePluginRef(scope, id); err != nil {
		return err
	}

	plugin, loadErr, err := h.manager.reload(ctx, scope, id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return errcodes.NotFound("Plugin")
	case errors.Is(err, ErrNotActive):
		return errcodes.InvalidState("Plugin must be active to reload.")
	case err != nil:
		return errors.WithStack(err)
	case loadErr != nil:
		return errcodes.PluginLoadFailure(loadErr.Error())
	}

	resp, err := h.buildPluginResponse(plugin)
	if err != nil {
		return err
	}
	return errors.WithStack(c.JSON(http.StatusOK, resp))
}

// updateVersion installs the version the update check found. The package
// is staged and loaded before anything installed changes, so a package
// that is invalid or does not load is a 422 that leaves the installed
// version in place and running.
func (h *handler) updateVersion(c echo.Context) error {
	ctx := c.Request().Context()
	scope := c.Param("scope")
	id := c.Param("id")
	if err := validatePluginRef(scope, id); err != nil {
		return err
	}

	// 1. Get the installed plugin
	plugin, err := h.service.RetrievePlugin(ctx, scope, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errcodes.NotFound("Plugin")
		}
		return errors.WithStack(err)
	}

	// 2. Check if an update is available
	if plugin.UpdateAvailableVersion == nil || *plugin.UpdateAvailableVersion == "" {
		return errcodes.InvalidState("No update available for this plugin.")
	}

	targetVersion := *plugin.UpdateAvailableVersion

	// 3. Find the download URL and SHA256 from repositories
	downloadURL, sha256Hash, repoURL, imageURL, err := h.findPluginInRepos(c, scope, id, targetVersion)
	if err != nil {
		return errors.WithStack(err)
	}

	// 4. Download, verify, and extract the package next to the installed one
	pkg, err := h.installer.stagePackage(ctx, scope, id, packageSource{indexURL: repoURL, downloadURL: downloadURL, sha256: sha256Hash})
	if err != nil {
		return installerError(err)
	}

	// Download the updated plugin icon into the package (non-fatal)
	if imageURL != "" {
		_ = h.installer.DownloadPluginImage(ctx, pkg.dir, repoURL, imageURL)
	}

	// 5. Load the new version, then swap it in
	updated, err := h.manager.updateStaged(ctx, scope, id, pkg)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return errcodes.NotFound("Plugin")
	case err != nil && asLoadError(err):
		return errcodes.PluginLoadFailure(err.Error())
	case err != nil:
		return errors.WithStack(err)
	}

	var hooks []string
	if rt := h.manager.GetRuntime(scope, id); rt != nil {
		hooks = rt.HookTypes()
	}
	h.manager.emitEvent(PluginEventUpdated, scope, id, hooks)

	resp, err := h.buildPluginResponse(updated)
	if err != nil {
		return err
	}
	return errors.WithStack(c.JSON(http.StatusOK, resp))
}
