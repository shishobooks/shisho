package plugins

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
)

func (h *handler) install(c echo.Context) error {
	ctx := c.Request().Context()

	var payload InstallPluginPayload
	if err := c.Bind(&payload); err != nil {
		return errors.WithStack(err)
	}

	if payload.Scope == "" || payload.ID == "" {
		return errcodes.ValidationError("Scope and ID are required.")
	}
	if err := validatePluginRef(payload.Scope, payload.ID); err != nil {
		return err
	}

	// Refuse an installed id before downloading anything. installStaged
	// checks again under the plugin's lock.
	if _, err := h.service.RetrievePlugin(ctx, payload.Scope, payload.ID); err == nil {
		return alreadyInstalledError()
	} else if !errors.Is(err, sql.ErrNoRows) {
		return errors.WithStack(err)
	}

	plugin := &models.Plugin{
		Scope:       payload.Scope,
		ID:          payload.ID,
		InstalledAt: time.Now(),
	}

	var pkg *stagedPackage
	if payload.DownloadURL != "" && payload.SHA256 != "" {
		// Install from provided download URL
		staged, err := h.installer.stagePackage(ctx, payload.Scope, payload.ID, packageSource{downloadURL: payload.DownloadURL, sha256: payload.SHA256})
		if err != nil {
			logger.FromContext(ctx).Warn("plugin install failed", LogData(payload.Scope, payload.ID, logger.Data{"url": redactURL(payload.DownloadURL), "error": err.Error()}))
			return installerError(err)
		}
		pkg = staged
	} else if payload.DownloadURL == "" && payload.SHA256 == "" {
		// Look up the plugin in repositories
		downloadURL, sha256Hash, repoURL, imageURL, err := h.findPluginInRepos(c, payload.Scope, payload.ID, payload.Version)
		if err != nil {
			return errors.WithStack(err)
		}

		staged, err := h.installer.stagePackage(ctx, payload.Scope, payload.ID, packageSource{indexURL: repoURL, downloadURL: downloadURL, sha256: sha256Hash})
		if err != nil {
			logger.FromContext(ctx).Warn("plugin install failed", LogData(payload.Scope, payload.ID, logger.Data{"url": redactURL(downloadURL), "error": err.Error()}))
			return installerError(err)
		}
		pkg = staged

		// Download plugin icon into the package (non-fatal)
		if imageURL != "" {
			_ = h.installer.DownloadPluginImage(ctx, pkg.dir, repoURL, imageURL)
		}

		plugin.RepositoryScope = &payload.Scope
		plugin.RepositoryURL = &repoURL
	} else {
		return errcodes.ValidationError("Both download_url and sha256 must be provided together, or neither (to install from repository).")
	}

	if err := h.manager.installStaged(ctx, plugin, pkg); err != nil {
		switch {
		case errors.Is(err, ErrAlreadyInstalled):
			return alreadyInstalledError()
		case errors.Is(err, ErrDirectoryExists):
			return errcodes.InvalidState("A plugin directory for this scope and ID already exists. Remove it, or use Scan for Local Plugins to add it.")
		}
		return errors.WithStack(err)
	}

	if plugin.Status != models.PluginStatusActive {
		h.manager.emitEvent(PluginEventMalfunctioned, plugin.Scope, plugin.ID, nil)
	} else {
		var hooks []string
		if rt := h.manager.GetRuntime(plugin.Scope, plugin.ID); rt != nil {
			hooks = rt.HookTypes()
		}
		h.manager.emitEvent(PluginEventInstalled, plugin.Scope, plugin.ID, hooks)
	}

	resp, err := h.buildPluginResponse(plugin)
	if err != nil {
		return err
	}
	return errors.WithStack(c.JSON(http.StatusCreated, resp))
}

// alreadyInstalledError is the 422 for installing a scope and id that is
// already installed. Updating is how an installed plugin changes version.
func alreadyInstalledError() error {
	return errcodes.InvalidState("Plugin is already installed.")
}

// installerError renders an Installer failure for the install and update
// version routes. A download URL the installer refuses, a checksum
// mismatch, or a package that is not a valid plugin is a 422. A download host
// that cannot be reached or answers with an error is a 502, because the
// request was fine and the upstream failed. Anything else, such as a plugin
// directory that cannot be written, is a server fault.
func installerError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return err
	case errors.Is(err, ErrInvalidDownloadURL), errors.Is(err, ErrChecksumMismatch), errors.Is(err, ErrInvalidPackage):
		return errcodes.ValidationError(err.Error())
	case errors.Is(err, ErrDownloadFailed):
		return errcodes.UpstreamError(err.Error())
	}
	return errors.WithStack(err)
}

// findPluginInRepos searches enabled repositories for a plugin by scope and ID.
// If version is empty, it returns the latest compatible version. When no
// repository for the scope answered, it returns a 502 naming the last fetch
// failure instead of a 404, since the plugin may well be listed.
func (h *handler) findPluginInRepos(c echo.Context, scope, pluginID, version string) (downloadURL, sha256Hash, repoURL, imageURL string, err error) {
	repos, err := h.service.ListRepositories(c.Request().Context())
	if err != nil {
		return "", "", "", "", errors.WithStack(err)
	}

	var answered bool
	var fetchErr error
	for _, repo := range repos {
		if !repo.Enabled || repo.Scope != scope {
			continue
		}

		manifest, err := FetchRepository(repo.URL)
		if err != nil {
			logger.FromContext(c.Request().Context()).Warn("plugin repository fetch failed", logger.Data{"url": repo.URL, "error": err.Error()})
			fetchErr = err
			continue
		}
		answered = true

		for _, p := range manifest.Plugins {
			if p.ID != pluginID {
				continue
			}

			compatible := FilterVersionCompatibleVersions(FilterCompatibleVersions(p.Versions))
			if len(compatible) == 0 {
				continue
			}

			if version != "" {
				// Find specific version
				for _, v := range compatible {
					if v.Version == version {
						return v.DownloadURL, v.SHA256, repo.URL, p.ImageURL, nil
					}
				}
			} else {
				// Return the first (latest) compatible version
				v := compatible[0]
				return v.DownloadURL, v.SHA256, repo.URL, p.ImageURL, nil
			}
		}

		// A version hidden for its download URL explains itself when asked for
		// by name and the index lists no installable copy of it, such as an
		// update recorded before the index moved it.
		if skipped, ok := manifest.skippedVersion(pluginID, version); ok && version != "" {
			return "", "", "", "", errcodes.ValidationError(fmt.Sprintf("%s %s can't be installed: %s", pluginID, version, skipped.Reason))
		}
	}

	if !answered && fetchErr != nil {
		return "", "", "", "", errcodes.UpstreamError("Could not reach the plugin repository: " + fetchErr.Error())
	}
	return "", "", "", "", errcodes.NotFound("Plugin in repositories")
}

func (h *handler) uninstall(c echo.Context) error {
	ctx := c.Request().Context()

	scope := c.Param("scope")
	id := c.Param("id")
	if err := validatePluginRef(scope, id); err != nil {
		return err
	}

	if err := h.manager.uninstall(ctx, scope, id, c.QueryParam("delete_data") == "true"); err != nil {
		return errors.WithStack(err)
	}

	h.manager.emitEvent(PluginEventUninstalled, scope, id, nil)

	return c.NoContent(http.StatusNoContent)
}

func (h *handler) scan(c echo.Context) error {
	ctx := c.Request().Context()
	log := logger.FromContext(ctx)

	// Walk the plugin directory for scope "local"
	localDir := filepath.Join(h.installer.PluginDir(), "local")
	resp := ScanLocalPluginsResponse{
		Discovered: []PluginResponse{},
		Skipped:    []ScanSkippedPlugin{},
	}

	entries, err := os.ReadDir(localDir)
	if err != nil {
		if os.IsNotExist(err) {
			return c.JSON(http.StatusOK, resp)
		}
		return errors.WithStack(err)
	}

	// A directory that can't be added is reported with its reason, so a
	// plugin author sees why their plugin didn't appear.
	skip := func(dir, reason string, data logger.Data) {
		if data == nil {
			data = logger.Data{}
		}
		data["directory"] = dir
		data["reason"] = reason
		log.Warn("skipped local plugin directory", data)
		resp.Skipped = append(resp.Skipped, ScanSkippedPlugin{Directory: dir, Reason: reason})
	}
	for _, entry := range entries {
		name := entry.Name()
		symlink := entry.Type()&fs.ModeSymlink != 0
		switch {
		case strings.HasPrefix(name, "."):
			continue // Hidden directories, including staging and trash
		case !entry.IsDir() && !symlink:
			continue // Plain files, such as a plugin's zip
		case !validPathSegment(name):
			skip(name, "the folder name isn't a valid plugin id", nil)
			continue
		case symlink:
			skip(name, "symlinks aren't followed; copy the plugin folder here instead", nil)
			continue
		}

		plugin, skipped, err := h.addLocalPlugin(ctx, localDir, name)
		if err != nil {
			return err
		}
		if skipped != nil {
			skip(name, skipped.reason, skipped.data)
		} else if plugin != nil {
			built, err := h.buildPluginResponse(plugin)
			if err != nil {
				return err
			}
			resp.Discovered = append(resp.Discovered, built)
		}
	}

	return c.JSON(http.StatusOK, resp)
}

// scanSkip is why the local scan couldn't add a directory, with log-only
// detail kept out of the response.
type scanSkip struct {
	reason string
	data   logger.Data
}

// addLocalPlugin adds the local plugin in dir as a disabled plugin. It holds
// the plugin's lock from the installed check through the insert, so it can't
// race an install or update of the same id that is swapping the directory.
// It returns nil for a plugin that is already installed: the scan only adds
// unknown directories, so one whose manifest broke later isn't reported.
func (h *handler) addLocalPlugin(ctx context.Context, localDir, dir string) (*models.Plugin, *scanSkip, error) {
	unlock := h.manager.lockPlugin("local", dir)
	defer unlock()
	installed, err := h.pluginInstalled(ctx, "local", dir)
	if err != nil || installed {
		return nil, nil, err
	}

	manifestData, err := os.ReadFile(filepath.Join(localDir, dir, "manifest.json"))
	if os.IsNotExist(err) {
		// An uninstall that held the lock may have removed the folder since
		// the scan listed it.
		if _, statErr := os.Stat(filepath.Join(localDir, dir)); os.IsNotExist(statErr) {
			return nil, nil, nil
		}
		return nil, &scanSkip{reason: "no manifest.json"}, nil
	}
	if err != nil {
		// The error names the server's path, so it stays in the log.
		return nil, &scanSkip{reason: "manifest.json can't be read", data: logger.Data{"error": err.Error()}}, nil
	}
	manifest, err := ParseManifest(manifestData)
	if err != nil {
		return nil, &scanSkip{reason: err.Error()}, nil
	}
	if manifest.ID != dir {
		return nil, &scanSkip{reason: fmt.Sprintf("manifest id %q does not match the directory name", manifest.ID)}, nil
	}

	plugin := &models.Plugin{
		Scope:       "local",
		ID:          manifest.ID,
		Name:        manifest.Name,
		Version:     manifest.Version,
		Status:      models.PluginStatusDisabled,
		InstalledAt: time.Now(),
	}
	if manifest.Description != "" {
		plugin.Description = &manifest.Description
	}
	if err := h.service.InstallPlugin(ctx, plugin); err != nil {
		return nil, nil, errors.WithStack(err)
	}
	return plugin, nil, nil
}

// pluginInstalled reports whether a plugin row exists. A failed lookup is an
// error, not a missing plugin.
func (h *handler) pluginInstalled(ctx context.Context, scope, id string) (bool, error) {
	_, err := h.service.RetrievePlugin(ctx, scope, id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, errors.WithStack(err)
	}
	return true, nil
}
