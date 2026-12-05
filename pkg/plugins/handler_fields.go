package plugins

import (
	"context"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/httputil"
)

func (h *handler) getFieldSettings(c echo.Context) error {
	ctx := c.Request().Context()
	scope := c.Param("scope")
	id := c.Param("id")

	// Validate plugin exists and is a metadata enricher
	rt := h.manager.GetRuntime(scope, id)
	if rt == nil {
		return errcodes.NotFound("Plugin")
	}
	if rt.Manifest().Capabilities.MetadataEnricher == nil {
		// Not an enricher - return empty response
		return c.JSON(http.StatusOK, FieldSettingsResponse{Fields: nil})
	}

	settings, err := h.service.GetFieldSettings(ctx, scope, id)
	if err != nil {
		return errors.WithStack(err)
	}

	return c.JSON(http.StatusOK, FieldSettingsResponse{
		Fields: settings,
	})
}

// bindEnricherFields validates a field settings request for the enricher
// scope/id and returns the requested fields. The plugin must be loaded (404)
// and a metadata enricher (422 invalid_state), and every field must be one it
// declares (422). A field in a group is written to every declared member.
func (h *handler) bindEnricherFields(c echo.Context, scope, id string) (map[string]bool, error) {
	rt := h.manager.GetRuntime(scope, id)
	if rt == nil {
		return nil, errcodes.NotFound("Plugin")
	}

	enricherCap := rt.Manifest().Capabilities.MetadataEnricher
	if enricherCap == nil {
		return nil, errcodes.InvalidState("Plugin is not a metadata enricher.")
	}

	var payload SetFieldSettingsPayload
	if err := c.Bind(&payload); err != nil {
		return nil, errors.WithStack(err)
	}

	if payload.Fields == nil {
		return nil, errcodes.ValidationError("Fields are required.")
	}

	declared := make(map[string]bool, len(enricherCap.Fields))
	for _, f := range enricherCap.Fields {
		declared[f] = true
	}
	for field := range payload.Fields {
		if !declared[field] {
			return nil, errcodes.ValidationError("Unknown field: " + field)
		}
	}

	return expandFieldGroupWrites(enricherCap.Fields, payload.Fields), nil
}

func (h *handler) setFieldSettings(c echo.Context) error {
	ctx := c.Request().Context()
	scope := c.Param("scope")
	id := c.Param("id")

	fields, err := h.bindEnricherFields(c, scope, id)
	if err != nil {
		return err
	}

	if err := h.service.SetFieldSettings(ctx, scope, id, fields); err != nil {
		return errors.WithStack(err)
	}

	return c.NoContent(http.StatusNoContent)
}

func (h *handler) getLibraryFieldSettings(c echo.Context) error {
	ctx := c.Request().Context()

	libraryID, err := httputil.ParamID(c, "id", "Library")
	if err != nil {
		return err
	}
	scope := c.Param("scope")
	pluginID := c.Param("pluginId")

	// Validate plugin exists and is a metadata enricher
	rt := h.manager.GetRuntime(scope, pluginID)
	if rt == nil {
		return errcodes.NotFound("Plugin")
	}
	if rt.Manifest().Capabilities.MetadataEnricher == nil {
		// Not an enricher - return empty response
		return c.JSON(http.StatusOK, LibraryFieldSettingsResponse{Fields: nil, Customized: false})
	}

	settings, err := h.service.GetLibraryFieldSettings(ctx, libraryID, scope, pluginID)
	if err != nil {
		return errors.WithStack(err)
	}

	customized := len(settings) > 0

	return c.JSON(http.StatusOK, LibraryFieldSettingsResponse{
		Fields:     settings,
		Customized: customized,
	})
}

func (h *handler) setLibraryFieldSettings(c echo.Context) error {
	ctx := c.Request().Context()

	libraryID, err := httputil.ParamID(c, "id", "Library")
	if err != nil {
		return err
	}
	scope := c.Param("scope")
	pluginID := c.Param("pluginId")

	fields, err := h.bindEnricherFields(c, scope, pluginID)
	if err != nil {
		return err
	}
	if err := h.requireLibrary(ctx, libraryID); err != nil {
		return err
	}

	if err := h.service.SetLibraryFieldSettings(ctx, libraryID, scope, pluginID, fields); err != nil {
		return errors.WithStack(err)
	}

	return c.NoContent(http.StatusNoContent)
}

// requireLibrary answers a write for a library that doesn't exist (a page
// left open after it was deleted) with a 404 instead of a failed foreign
// key. Admins pass the library access check for any id.
func (h *handler) requireLibrary(ctx context.Context, libraryID int) error {
	exists, err := h.service.LibraryExists(ctx, libraryID)
	if err != nil {
		return err
	}
	if !exists {
		return errcodes.NotFound("Library")
	}
	return nil
}

func (h *handler) resetLibraryFieldSettings(c echo.Context) error {
	ctx := c.Request().Context()

	libraryID, err := httputil.ParamID(c, "id", "Library")
	if err != nil {
		return err
	}
	scope := c.Param("scope")
	pluginID := c.Param("pluginId")

	if err := h.service.ResetLibraryFieldSettings(ctx, libraryID, scope, pluginID); err != nil {
		return errors.WithStack(err)
	}

	return c.NoContent(http.StatusNoContent)
}
