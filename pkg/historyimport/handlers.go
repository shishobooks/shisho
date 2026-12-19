package historyimport

import (
	"context"
	"fmt"
	"io/fs"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/httputil"
	"github.com/shishobooks/shisho/pkg/lists"
	"github.com/shishobooks/shisho/pkg/reading"
)

// maxUploadBytes is the largest upload accepted, the export and the form
// around it. Goodreads and StoryGraph exports of thousands of books are a
// few megabytes, and so is Audible's zip, which holds more than the
// listening history.
const maxUploadBytes = 50 << 20

type handler struct {
	service *Service
}

// refused maps the service's refusals to what the handlers answer.
func refused(err error) error {
	var readCount *ReadCountError
	switch {
	case errors.As(err, &readCount):
		return errcodes.ValidationError(fmt.Sprintf("%q has a Read Count of %d, more than the %d times Shisho imports for one book. Correct it where you exported from, then export again.", readCount.Title, readCount.Count, maxReadCount))
	case errors.Is(err, ErrTooManyPasses):
		return errcodes.ValidationError(fmt.Sprintf("This export stands for more than %d Read-throughs, more than Shisho imports at once.", maxPasses))
	case errors.Is(err, ErrNotAnExport):
		return errcodes.ValidationError("This file isn't a Goodreads, StoryGraph, or Audible export. Upload the CSV from Goodreads' \"Import and export\" page or StoryGraph's \"Export StoryGraph Library\", or the Audible.zip Amazon sent you.")
	case errors.Is(err, ErrNoListeningHistory):
		return errcodes.ValidationError("This zip has no Audible listening history. Upload the Audible.zip Amazon sent you as it came, or the Listening History.csv inside it.")
	case errors.Is(err, ErrTooManyStretches):
		return errcodes.ValidationError(fmt.Sprintf("This listening history logs more than %d stretches of listening, more than Shisho imports at once.", maxStretches))
	case errors.Is(err, ErrEntryTooLarge):
		return errcodes.ValidationError("A file in this zip is too large to import. Upload the Audible.zip Amazon sent you as it came.")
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
	case errors.Is(err, ErrBookRequired):
		return errcodes.ValidationError("Choose a book for the row.")
	case errors.Is(err, ErrPassInShisho):
		return errcodes.InvalidState("This Read-through is already in Shisho. Change how it ended in Reading History.")
	case errors.Is(err, ErrPassNotLast):
		return errcodes.ValidationError("Only the latest Read-through of a book can still be going.")
	case errors.Is(err, ErrUnderwayInShisho):
		return errcodes.InvalidState("Shisho already has a Read-through of this book that's still going. End it in Reading History first.")
	case errors.Is(err, ErrRowNotAudible):
		return errcodes.InvalidState("This entry has no listening history.")
	case errors.Is(err, ErrNotBrief):
		return errcodes.InvalidState("Only a title with under 5 minutes of listening can be left out.")
	case errors.Is(err, ErrNoParts):
		return errcodes.InvalidState("This book has no titles that can combine.")
	case errors.Is(err, ErrPartsNoCard):
		return errcodes.ValidationError("Choose the book whose titles combine.")
	case errors.Is(err, ErrPassNotFound):
		return errcodes.ValidationError("The row has no such Read-through.")
	case errors.Is(err, ErrBookNotFound):
		return errcodes.NotFound("Book")
	case errors.Is(err, ErrBookNoAccess):
		return errcodes.LibraryAccessDenied()
	case errors.Is(err, ErrNotUnlinked):
		return errcodes.NotFound("Read-through")
	case errors.Is(err, ErrRowsChanged):
		return errcodes.Conflict("The import changed while it was being applied, so nothing was applied. Check it and apply again.")
	case errors.Is(err, ErrCardChanged):
		return errcodes.Conflict("This book's entries changed somewhere else since the page loaded, so nothing changed. Check them and try again.")
	case errors.Is(err, ErrDraftChanged):
		return errcodes.Conflict("This import was discarded and another uploaded since this page loaded, so nothing changed. Check the new one.")
	case errors.Is(err, lists.ErrListNameTaken):
		return errcodes.Conflict("A List has the name a shelf would get, so nothing was applied. Rename that List or untick the shelf, then apply again.")
	case errors.Is(err, ErrShelfNotFound):
		return errcodes.NotFound("Shelf")
	case errors.Is(err, ErrShelfChanged):
		return errcodes.Conflict("Your shelf choices changed somewhere else since the page loaded, so this one wasn't saved. Check them and choose again.")
	case errors.Is(err, ErrRowChanged):
		return errcodes.Conflict("This book changed somewhere else since the page loaded, so your choice wasn't saved. Check it and choose again.")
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
	// The whole request is bounded before Echo parses it, so an oversized
	// upload is refused rather than spooled to disk or cut short.
	req := c.Request()
	req.Body = http.MaxBytesReader(c.Response(), req.Body, maxUploadBytes)
	header, err := c.FormFile("file")
	if err != nil {
		return uploadError(err)
	}
	today := c.FormValue("today")
	if err := reading.CheckDay(today); err != nil {
		return err
	}
	file, err := header.Open()
	if err != nil {
		return errors.WithStack(err)
	}
	defer file.Close()
	ctx := req.Context()
	if _, err := h.service.Upload(ctx, user, file); err != nil {
		return refused(err)
	}
	resp, err := h.service.Draft(ctx, user, today)
	if err != nil {
		return refused(err)
	}
	return errors.WithStack(c.JSON(http.StatusCreated, resp))
}

// uploadError maps a failure to read the upload's file part: a missing part
// or a request that isn't multipart is the caller's to fix, an oversized one
// is refused with the limit, a canceled request or a failure to spool the
// file is the server's, and anything else is a malformed body.
func uploadError(err error) error {
	var tooLarge *http.MaxBytesError
	var pathErr *fs.PathError
	switch {
	case errors.As(err, &tooLarge):
		return errcodes.ValidationError("This file is too large to be an export. Exports are at most 50 MB.")
	case errors.Is(err, http.ErrMissingFile), errors.Is(err, http.ErrNotMultipart), errors.Is(err, http.ErrMissingBoundary):
		return errcodes.ValidationError("Choose a Goodreads, StoryGraph, or Audible export to upload.")
	case errors.Is(err, context.Canceled), errors.As(err, &pathErr):
		return errors.WithStack(err)
	}
	return errcodes.MalformedPayload()
}

// retrieve returns the caller's draft, its plans worked out now, or no
// content when there is none.
func (h *handler) retrieve(c echo.Context) error {
	params := RetrieveHistoryImportQuery{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	if err := reading.CheckDay(params.Today); err != nil {
		return err
	}
	resp, err := h.draft(c, params.Today)
	if errors.Is(err, ErrNoDraft) {
		// Having no draft is the usual state, not a failure, so it isn't a
		// 404 the browser logs as one.
		return errors.WithStack(c.NoContent(http.StatusNoContent))
	}
	if err != nil {
		return refused(err)
	}
	return errors.WithStack(c.JSON(http.StatusOK, resp))
}

// respond answers a change with the draft as it now is. A draft gone since,
// as another tab discarded it, is a 404, which has the page fetch it again.
func (h *handler) respond(c echo.Context, today string) error {
	resp, err := h.draft(c, today)
	if err != nil {
		return refused(err)
	}
	return errors.WithStack(c.JSON(http.StatusOK, resp))
}

// draft is the caller's draft with its plans worked out for today.
func (h *handler) draft(c echo.Context, today string) (HistoryImportResponse, error) {
	user, err := auth.RequireUser(c)
	if err != nil {
		return HistoryImportResponse{}, err
	}
	return h.service.Draft(c.Request().Context(), user, today)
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

// rowSessions lists the stretches of listening of one row of the caller's
// draft.
func (h *handler) rowSessions(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	rowID, err := httputil.ParamID(c, "rowId", "Import row")
	if err != nil {
		return err
	}
	resp, err := h.service.RowSessions(c.Request().Context(), user.ID, rowID)
	if err != nil {
		return refused(err)
	}
	return errors.WithStack(c.JSON(http.StatusOK, resp))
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

// updateShelf ticks or unticks one shelf of the caller's draft.
func (h *handler) updateShelf(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	params := UpdateHistoryImportShelfPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	if err := reading.CheckDay(params.Today); err != nil {
		return err
	}
	if err := h.service.UpdateShelf(c.Request().Context(), user, params); err != nil {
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
	imp, err := h.service.Apply(c.Request().Context(), user, params)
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
