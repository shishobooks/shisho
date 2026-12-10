package koreaderplugin

import (
	"context"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
)

// lookup answers what the server knows of each copy the plugin asks about,
// so it reports a copy as unrecognized only when no server it signed in to
// recognizes it (ADR 0017).
func (h *handler) lookup(c echo.Context) error {
	ctx := c.Request().Context()
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	device, err := devices.RequireDevice(c)
	if err != nil {
		return err
	}
	var payload LookupPayload
	if err := c.Bind(&payload); err != nil {
		return errors.WithStack(err)
	}
	documents := make([]DocumentLookedUp, 0, len(payload.Documents))
	for _, document := range payload.Documents {
		state, err := h.lookUp(ctx, user, device, document)
		if err != nil {
			return err
		}
		documents = append(documents, DocumentLookedUp{Document: document, State: state})
	}
	undescribed, err := h.undescribed(ctx, user, device)
	if err != nil {
		return err
	}
	if err := h.connections.RecordPluginConnection(ctx, device, reportedVersion(c)); err != nil {
		return errors.WithStack(err)
	}
	return errors.WithStack(c.JSON(http.StatusOK, LookupResponse{Server: h.serverInfo(), Documents: documents, Undescribed: undescribed}))
}

// ownDevice is the signed-in user and their Device the request's :id
// names, which must be a KOReader Device. Another user's Device is not
// found.
func (h *handler) ownDevice(c echo.Context) (*models.User, *devices.Device, error) {
	user, err := auth.RequireUser(c)
	if err != nil {
		return nil, nil, err
	}
	device, err := h.devices.Retrieve(c.Request().Context(), user.ID, c.Param("id"))
	if errors.Is(err, devices.ErrNotFound) {
		return nil, nil, errcodes.NotFound("Device")
	}
	if err != nil {
		return nil, nil, errors.WithStack(err)
	}
	if !device.HasConnection(devices.ConnectionKOReaderPlugin) {
		return nil, nil, errcodes.InvalidState("Only a KOReader Device can use the KOReader plugin.")
	}
	return user, device, nil
}

// unrecognized lists a KOReader Device's unrecognized copies, with Files
// to link each to.
func (h *handler) unrecognized(c echo.Context) error {
	user, device, err := h.ownDevice(c)
	if err != nil {
		return err
	}
	books, err := h.listUnrecognized(c.Request().Context(), user, device)
	if err != nil {
		return err
	}
	return errors.WithStack(c.JSON(http.StatusOK, books))
}

// linkCandidates searches the Files the Device reaches for one to link a
// copy to.
func (h *handler) linkCandidates(c echo.Context) error {
	user, device, err := h.ownDevice(c)
	if err != nil {
		return err
	}
	var query LinkCandidatesQuery
	if err := c.Bind(&query); err != nil {
		return errors.WithStack(err)
	}
	ctx := c.Request().Context()
	scope, err := h.linkScope(ctx, user, device)
	if err != nil {
		return err
	}
	files, err := h.searchFiles(ctx, scope, query.Q, maxCandidates)
	if err != nil {
		return err
	}
	candidates, err := h.candidates(ctx, files, LinkMatchSearch)
	if err != nil {
		return err
	}
	return errors.WithStack(c.JSON(http.StatusOK, candidates))
}

// linkUnrecognized links an unrecognized copy to a File, applying what was
// held for it at once.
func (h *handler) linkUnrecognized(c echo.Context) error {
	user, device, err := h.ownDevice(c)
	if err != nil {
		return err
	}
	var payload LinkPayload
	if err := c.Bind(&payload); err != nil {
		return errors.WithStack(err)
	}
	err = h.link(c.Request().Context(), user, device, c.Param("document"), payload.FileID)
	switch {
	case errors.Is(err, errCopyNotFound):
		return errcodes.NotFound("Unrecognized book")
	case errors.Is(err, errFileNotFound):
		return errcodes.NotFound("File")
	case errors.Is(err, errFileNotLinkable):
		return errcodes.InvalidState("A KOReader copy can only be linked to a book's main ebook or comic file.")
	case err != nil:
		return err
	}
	return errors.WithStack(c.NoContent(http.StatusNoContent))
}

// unlinkUnrecognized undoes a link, so the copy is one to link again.
func (h *handler) unlinkUnrecognized(c echo.Context) error {
	user, device, err := h.ownDevice(c)
	if err != nil {
		return err
	}
	err = h.unlink(c.Request().Context(), user, device, c.Param("document"))
	if errors.Is(err, errCopyNotFound) {
		return errcodes.NotFound("Linked book")
	}
	if err != nil {
		return err
	}
	return errors.WithStack(c.NoContent(http.StatusNoContent))
}

// dismissAllUnrecognized dismisses the copies still to link that the
// Device's page listed.
func (h *handler) dismissAllUnrecognized(c echo.Context) error {
	user, device, err := h.ownDevice(c)
	if err != nil {
		return err
	}
	var payload DismissAllPayload
	if err := c.Bind(&payload); err != nil {
		return errors.WithStack(err)
	}
	ctx := c.Request().Context()
	dismissed, err := h.dismissAll(ctx, user, device, payload.Documents)
	if err != nil {
		return err
	}
	return h.respondDismissed(c, user, dismissed)
}

// respondDismissed tells the page what dismissing documents made of their
// reading.
// The copies are dismissed by then, so a failed count is logged and
// answered as none rather than as a failed dismiss.
func (h *handler) respondDismissed(c echo.Context, user *models.User, documents []string) error {
	ctx := c.Request().Context()
	response, err := h.dismissedReading(ctx, user, documents)
	if err != nil {
		logger.FromContext(ctx).Err(err).Warn("koreader dismissed reading not counted", logger.Data{"documents": len(documents)})
		response = DismissResponse{}
	}
	return errors.WithStack(c.JSON(http.StatusOK, response))
}

// copyAction runs action on the copy the request's :document names, on the
// user's own Device, answering not found for a copy it doesn't apply to,
// and respond's answer otherwise.
func (h *handler) copyAction(
	c echo.Context,
	action func(context.Context, *models.User, *devices.Device, string) error,
	respond func(echo.Context, *models.User, string) error,
) error {
	user, device, err := h.ownDevice(c)
	if err != nil {
		return err
	}
	document := c.Param("document")
	err = action(c.Request().Context(), user, device, document)
	if errors.Is(err, errCopyNotFound) {
		return errcodes.NotFound("Unrecognized book")
	}
	if err != nil {
		return err
	}
	return respond(c, user, document)
}

// noContent answers a copy action with nothing to say.
func noContent(c echo.Context, _ *models.User, _ string) error {
	return errors.WithStack(c.NoContent(http.StatusNoContent))
}

// dismissUnrecognized sets an unrecognized copy aside, its reading made
// Unlinked Read-throughs.
func (h *handler) dismissUnrecognized(c echo.Context) error {
	return h.copyAction(c, h.dismiss, func(c echo.Context, user *models.User, document string) error {
		return h.respondDismissed(c, user, []string{document})
	})
}

// restoreUnrecognized puts a dismissed copy back to link.
func (h *handler) restoreUnrecognized(c echo.Context) error {
	return h.copyAction(c, h.restore, noContent)
}

// deleteUnrecognizedReading deletes what was held for an unrecognized copy
// and drops its data from then on.
func (h *handler) deleteUnrecognizedReading(c echo.Context) error {
	return h.copyAction(c, h.deleteReading, noContent)
}
