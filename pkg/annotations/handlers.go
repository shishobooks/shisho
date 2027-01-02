package annotations

import (
	"database/sql"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/httputil"
	"github.com/shishobooks/shisho/pkg/models"
)

type handler struct {
	annotationService *Service
}

// rejections are the service errors a request can cause, with the 422 each
// is: invalid_state for what the File can't take, validation_error for a
// request the server rejects.
var rejections = []struct {
	err     error
	state   bool
	message string
}{
	{ErrNoHighlights, true, "This File's readers offer only Bookmarks."},
	{ErrAudiobook, true, "Audiobook Bookmarks are made in the player."},
	{ErrPlaceNeeded, false, "A Bookmark or Highlight needs its place in the File: a CFI in a book, or a page in a PDF or comic."},
	{ErrPlaceNotInFile, false, "That place isn't in this File."},
	{ErrNoText, false, "A Highlight needs some text to mark."},
	{ErrColorNeeded, false, "A Highlight needs a color."},
	{ErrBookmarkColor, false, "A Bookmark has no color."},
}

// rejection is the 422 a service error is, or the error itself when it's a
// server fault.
func rejection(err error) error {
	for _, r := range rejections {
		if !errors.Is(err, r.err) {
			continue
		}
		if r.state {
			return errcodes.InvalidState(r.message)
		}
		return errcodes.ValidationError(r.message)
	}
	return err
}

// requireFile returns the File the path names when the user can reach it.
func (h *handler) requireFile(c echo.Context) (*File, error) {
	id, err := httputil.ParamID(c, "id", "File")
	if err != nil {
		return nil, err
	}
	file, err := h.annotationService.RetrieveFile(c.Request().Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errcodes.NotFound("File")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.RequireLibraryAccessFor(c, file.LibraryID); err != nil {
		return nil, err
	}
	return file, nil
}

// requireAnnotation returns the signed-in user's Annotation the path names
// and its File, or ErrDeleted when it was theirs and was deleted. One of
// another user's is not found, so its existence isn't revealed.
func (h *handler) requireAnnotation(c echo.Context, userID int) (*models.Annotation, *File, error) {
	id, err := httputil.ParamID(c, "id", "Annotation")
	if err != nil {
		return nil, nil, err
	}
	ctx := c.Request().Context()
	annotation, err := h.annotationService.RetrieveFor(ctx, userID, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, errcodes.NotFound("Annotation")
	}
	if err != nil {
		return nil, nil, err
	}
	// The File's Annotations go with it, so it's there.
	file, err := h.annotationService.RetrieveFile(ctx, annotation.FileID)
	if err != nil {
		return nil, nil, errors.WithStack(err)
	}
	if err := auth.RequireLibraryAccessFor(c, file.LibraryID); err != nil {
		return nil, nil, err
	}
	return annotation, file, nil
}

func (h *handler) list(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	file, err := h.requireFile(c)
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	list, err := h.annotationService.List(ctx, user.ID, file.ID)
	if err != nil {
		return err
	}
	annotations, err := h.annotationService.Respond(ctx, file, list)
	if err != nil {
		return err
	}
	return errors.WithStack(c.JSON(http.StatusOK, FileAnnotationsResponse{
		Highlights:  HighlightsOffered(file.FileType),
		Annotations: annotations,
	}))
}

func (h *handler) create(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	file, err := h.requireFile(c)
	if err != nil {
		return err
	}
	params := CreateAnnotationPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	source := Source{Name: models.AnnotationSourceWeb}
	if params.ClientID != nil {
		source.ID = *params.ClientID
	}
	ctx := c.Request().Context()
	annotation, created, err := h.annotationService.Create(ctx, user.ID, file, source, Create{
		Kind: params.Kind, Color: params.Color, Note: params.Note, CFI: params.CFI, Page: params.Page,
		MadeAt: timeOrZero(params.MadeAt), Text: params.Text, Chapter: params.Chapter, Fraction: params.Fraction,
	})
	if err != nil {
		return rejection(err)
	}
	if annotation == nil {
		// Deleted after it was made: the delete wins, and the write is
		// taken in.
		return errors.WithStack(c.NoContent(http.StatusNoContent))
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	out, err := h.annotationService.RespondOne(ctx, file, annotation)
	if err != nil {
		return err
	}
	return errors.WithStack(c.JSON(status, out))
}

func (h *handler) update(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	params := UpdateAnnotationPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	annotation, file, err := h.requireAnnotation(c, user.ID)
	if errors.Is(err, ErrDeleted) {
		// A delete wins over every edit, so the edit is taken in and
		// ignored.
		return errors.WithStack(c.NoContent(http.StatusNoContent))
	}
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	annotation, err = h.annotationService.Apply(ctx, file, annotation, Edit{
		Note: params.Note, Color: params.Color, CFI: params.CFI, EditedAt: timeOrZero(params.EditedAt),
	})
	if errors.Is(err, ErrDeleted) {
		return errors.WithStack(c.NoContent(http.StatusNoContent))
	}
	if err != nil {
		return rejection(err)
	}
	out, err := h.annotationService.RespondOne(ctx, file, annotation)
	if err != nil {
		return err
	}
	return errors.WithStack(c.JSON(http.StatusOK, out))
}

func (h *handler) delete(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	annotation, _, err := h.requireAnnotation(c, user.ID)
	if errors.Is(err, ErrDeleted) {
		// Deleted already: a delete sent again changes nothing.
		return errors.WithStack(c.NoContent(http.StatusNoContent))
	}
	if err != nil {
		return err
	}
	if err := h.annotationService.Delete(c.Request().Context(), annotation); err != nil {
		return err
	}
	return errors.WithStack(c.NoContent(http.StatusNoContent))
}

func (h *handler) listForBook(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	id, err := httputil.ParamID(c, "id", "Book")
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	libraryID, err := h.annotationService.BookLibrary(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return errcodes.NotFound("Book")
	}
	if err != nil {
		return err
	}
	if err := auth.RequireLibraryAccessFor(c, libraryID); err != nil {
		return err
	}
	list, err := h.annotationService.ListForBook(ctx, user.ID, id)
	if err != nil {
		return err
	}
	return errors.WithStack(c.JSON(http.StatusOK, list))
}

func timeOrZero(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}
