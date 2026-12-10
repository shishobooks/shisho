package historyimport

import (
	"io"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/httputil"
	"github.com/shishobooks/shisho/pkg/reading"
)

// maxUploadBytes is the largest export accepted. Goodreads and StoryGraph
// exports of thousands of books are a few megabytes.
const maxUploadBytes = 50 << 20

type handler struct {
	service *Service
}

// refused maps the service's refusals to what the handlers answer.
func refused(err error) error {
	switch {
	case errors.Is(err, ErrNotAnExport):
		return errcodes.ValidationError("This file isn't a Goodreads or StoryGraph export. Upload the CSV from Goodreads' \"Import and export\" page, or from StoryGraph's \"Export StoryGraph Library\".")
	case errors.Is(err, ErrDraftExists):
		return errcodes.Conflict("You already have an import to review. Apply or discard it before uploading another.")
	case errors.Is(err, ErrNoDraft):
		return errcodes.NotFound("Import")
	case errors.Is(err, ErrRowNotFound):
		return errcodes.NotFound("Import row")
	case errors.Is(err, ErrUndecidedRows):
		return errcodes.InvalidState("Confirm or skip every row before applying the import.")
	case errors.Is(err, ErrRowNotReady):
		return errcodes.InvalidState("This row needs a choice first: a book, or what to do about a Reference book.")
	case errors.Is(err, ErrBookUnreachable):
		return errcodes.InvalidState("That book isn't in a library you can reach. Choose another book for the row.")
	case errors.Is(err, ErrNotUnlinked):
		return errcodes.InvalidState("That Read-through isn't one of your unlinked Read-throughs.")
	}
	return err
}

// upload parses the export in the "file" part and keeps it as the caller's
// draft, refusing one when they have a draft already.
func (h *handler) upload(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	today := c.FormValue("today")
	if err := reading.CheckDay(today); err != nil {
		return err
	}
	header, err := c.FormFile("file")
	if errors.Is(err, http.ErrMissingFile) {
		return errcodes.ValidationError("Choose a Goodreads or StoryGraph export to upload.")
	}
	if err != nil {
		return errors.WithStack(err)
	}
	file, err := header.Open()
	if err != nil {
		return errors.WithStack(err)
	}
	defer file.Close()
	ctx := c.Request().Context()
	if _, err := h.service.Upload(ctx, user, io.LimitReader(file, maxUploadBytes)); err != nil {
		return refused(err)
	}
	resp, err := h.service.Draft(ctx, user, today)
	if err != nil {
		return refused(err)
	}
	return errors.WithStack(c.JSON(http.StatusCreated, resp))
}

// retrieve returns the caller's draft, its plans worked out now.
func (h *handler) retrieve(c echo.Context) error {
	params := RetrieveHistoryImportQuery{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	if err := reading.CheckDay(params.Today); err != nil {
		return err
	}
	return h.respond(c, params.Today)
}

func (h *handler) respond(c echo.Context, today string) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	resp, err := h.service.Draft(c.Request().Context(), user, today)
	if err != nil {
		return refused(err)
	}
	return errors.WithStack(c.JSON(http.StatusOK, resp))
}

// updateRow changes one row of the caller's draft.
func (h *handler) updateRow(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	rowID, err := httputil.ParamID(c, "rowId", "Import row")
	if err != nil {
		return err
	}
	params := UpdateHistoryImportRowPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	if err := reading.CheckDay(params.Today); err != nil {
		return err
	}
	if err := h.service.UpdateRow(c.Request().Context(), user, rowID, params); err != nil {
		return refused(err)
	}
	return h.respond(c, params.Today)
}

// updateRows changes every row of a group of the caller's draft.
func (h *handler) updateRows(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	params := UpdateHistoryImportRowsPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	if err := reading.CheckDay(params.Today); err != nil {
		return err
	}
	if err := h.service.UpdateRows(c.Request().Context(), user, params); err != nil {
		return refused(err)
	}
	return h.respond(c, params.Today)
}

// apply applies the caller's draft and returns the applied record.
func (h *handler) apply(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	params := ApplyHistoryImportPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	if err := reading.CheckDay(params.Today); err != nil {
		return err
	}
	imp, err := h.service.Apply(c.Request().Context(), user, params.Today)
	if err != nil {
		return refused(err)
	}
	return errors.WithStack(c.JSON(http.StatusOK, imp))
}

// discard deletes the caller's draft.
func (h *handler) discard(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	if err := h.service.Discard(c.Request().Context(), user.ID); err != nil {
		return refused(err)
	}
	return errors.WithStack(c.NoContent(http.StatusNoContent))
}

// list returns the caller's applied imports, latest first.
func (h *handler) list(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	imports, err := h.service.ListApplied(c.Request().Context(), user.ID)
	if err != nil {
		return err
	}
	return errors.WithStack(c.JSON(http.StatusOK, imports))
}

// listUnlinked searches the caller's Unlinked Read-throughs, by identity,
// for the review's picker.
func (h *handler) listUnlinked(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	params := ListHistoryImportUnlinkedQuery{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	found, err := h.service.SearchUnlinked(c.Request().Context(), user.ID, params.Search)
	if err != nil {
		return err
	}
	return errors.WithStack(c.JSON(http.StatusOK, found))
}
