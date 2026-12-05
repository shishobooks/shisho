package plugins

import (
	"net/http"
	"os"
	"path/filepath"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
)

func (h *handler) listIdentifierTypes(c echo.Context) error {
	ctx := c.Request().Context()

	types, err := h.service.ListIdentifierTypes(ctx)
	if err != nil {
		return errors.WithStack(err)
	}

	return errors.WithStack(c.JSON(http.StatusOK, types))
}

func (h *handler) listInstalled(c echo.Context) error {
	ctx := c.Request().Context()

	plugins, err := h.service.ListPlugins(ctx)
	if err != nil {
		return errors.WithStack(err)
	}

	resp := make([]PluginResponse, 0, len(plugins))
	for _, p := range plugins {
		built, err := h.buildPluginResponse(p)
		if err != nil {
			return err
		}
		resp = append(resp, built)
	}

	return errors.WithStack(c.JSON(http.StatusOK, resp))
}

// buildPluginResponse adds to an installed plugin's row the capabilities
// its installed manifest declares. Every route returning an installed plugin
// builds its body here, or through pluginResponse with a manifest it read
// before writing.
func (h *handler) buildPluginResponse(p *models.Plugin) (PluginResponse, error) {
	manifest, err := h.installedManifest(p.Scope, p.ID)
	if err != nil {
		return PluginResponse{}, err
	}
	return pluginResponse(p, manifest), nil
}

// pluginResponse is p with the capabilities manifest declares, none when
// manifest is nil.
func pluginResponse(p *models.Plugin, manifest *Manifest) PluginResponse {
	resp := PluginResponse{Plugin: *p}
	if manifest != nil {
		caps := manifest.Capabilities
		resp.Capabilities = &caps
	}
	return resp
}

// installedManifest returns the installed plugin's manifest: the loaded
// runtime's, which is the version running, or for a plugin with no runtime
// (disabled, unsupported, or failed to load) the one on disk
// (manifestOnDisk).
func (h *handler) installedManifest(scope, id string) (*Manifest, error) {
	if h.manager != nil {
		if rt := h.manager.GetRuntime(scope, id); rt != nil {
			return rt.Manifest(), nil
		}
	}
	return h.manifestOnDisk(scope, id)
}

// manifestOnDisk reads the manifest in the plugin's installed directory. A
// manifest that is missing or does not parse is nil with no error, since
// that is the plugin's fault and its load error says so; callers treat it
// as declaring nothing. Any other read failure is the server's.
func (h *handler) manifestOnDisk(scope, id string) (*Manifest, error) {
	data, err := os.ReadFile(filepath.Join(h.installer.PluginDir(), scope, id, "manifest.json"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	manifest, err := ParseManifest(data)
	if err != nil {
		return nil, nil //nolint:nilerr // a manifest that does not parse declares nothing
	}
	return manifest, nil
}

// listAvailable aggregates plugins from all enabled repositories.
func (h *handler) listAvailable(c echo.Context) error {
	ctx := c.Request().Context()

	repos, err := h.service.ListRepositories(ctx)
	if err != nil {
		return errors.WithStack(err)
	}

	var result []AvailablePluginResponse

	for _, repo := range repos {
		if !repo.Enabled {
			continue
		}

		manifest, fetchErr := FetchRepository(repo.URL)
		if fetchErr != nil {
			continue
		}

		for _, p := range manifest.Plugins {
			compatible := FilterCompatibleVersions(p.Versions)
			if len(compatible) == 0 {
				continue
			}

			annotated := AnnotateVersionCompatibility(compatible)
			hasCompatible := false
			for _, v := range annotated {
				if v.Compatible {
					hasCompatible = true
					break
				}
			}

			result = append(result, AvailablePluginResponse{
				Scope:       manifest.Scope,
				ID:          p.ID,
				Name:        p.Name,
				Overview:    p.Overview,
				Description: p.Description,
				Homepage:    p.Homepage,
				ImageURL:    p.ImageURL,
				IsOfficial:  repo.IsOfficial,
				Versions:    annotated,
				Compatible:  hasCompatible,
			})
		}
	}

	if result == nil {
		result = []AvailablePluginResponse{}
	}

	return errors.WithStack(c.JSON(http.StatusOK, result))
}

// retrieveAvailable returns details for a specific available plugin.
func (h *handler) retrieveAvailable(c echo.Context) error {
	ctx := c.Request().Context()

	scope := c.Param("scope")
	id := c.Param("id")

	repos, err := h.service.ListRepositories(ctx)
	if err != nil {
		return errors.WithStack(err)
	}

	for _, repo := range repos {
		if !repo.Enabled || repo.Scope != scope {
			continue
		}

		manifest, fetchErr := FetchRepository(repo.URL)
		if fetchErr != nil {
			continue
		}

		for _, p := range manifest.Plugins {
			if p.ID != id {
				continue
			}

			compatible := FilterCompatibleVersions(p.Versions)
			if len(compatible) == 0 {
				continue
			}

			annotated := AnnotateVersionCompatibility(compatible)
			hasCompatible := false
			for _, v := range annotated {
				if v.Compatible {
					hasCompatible = true
					break
				}
			}

			return errors.WithStack(c.JSON(http.StatusOK, AvailablePluginResponse{
				Scope:       manifest.Scope,
				ID:          p.ID,
				Name:        p.Name,
				Overview:    p.Overview,
				Description: p.Description,
				Homepage:    p.Homepage,
				ImageURL:    p.ImageURL,
				IsOfficial:  repo.IsOfficial,
				Versions:    annotated,
				Compatible:  hasCompatible,
			}))
		}
	}

	return errcodes.NotFound("Plugin")
}
