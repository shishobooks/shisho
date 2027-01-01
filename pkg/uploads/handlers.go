package uploads

import (
	"context"
	"net/http"
	"os"
	"strconv"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/cbzpages"
	"github.com/shishobooks/shisho/pkg/covers"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/httputil"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/pdfpages"
)

type handler struct {
	service    *Service
	thumbnails *covers.ThumbnailCache
}

// refused maps the service's refusals to what the handlers answer.
func refused(err error) error {
	var disabled *DisabledError
	var cantAdd *addError
	switch {
	case errors.As(err, &disabled):
		return errcodes.InvalidState(disabled.Reason)
	case errors.As(err, &cantAdd):
		return errcodes.InvalidState(cantAdd.reason)
	case errors.Is(err, ErrNoUpload):
		return errcodes.NotFound("Upload")
	case errors.Is(err, ErrUploadOpen):
		return errcodes.Conflict("Finish your current upload first.")
	case errors.Is(err, ErrStale):
		return errcodes.Conflict("This upload changed since the page loaded, so your change wasn't saved. Check it and try again.")
	case errors.Is(err, ErrBookNotFound):
		return errcodes.NotFound("Upload book")
	case errors.Is(err, ErrFileNotFound):
		return errcodes.NotFound("Upload file")
	case errors.Is(err, ErrNotInReview):
		return errcodes.InvalidState("This is no longer in the review.")
	case errors.Is(err, ErrNothingReady):
		return errcodes.InvalidState("No book is ready to add yet. Books can be added once their files have arrived and they have somewhere to go.")
	case errors.Is(err, ErrAdding):
		return errcodes.InvalidState("Books are being added. Wait for them to finish first.")
	case errors.Is(err, ErrPending):
		return errcodes.InvalidState("Some books haven't been added yet. Add them or discard the upload.")
	case errors.Is(err, ErrDestination):
		return errcodes.ValidationError("Choose one of the library's folders.")
	case errors.Is(err, ErrNoLibraryAccess):
		return errcodes.LibraryAccessDenied()
	case errors.Is(err, ErrNotEnoughSpace):
		return errcodes.InvalidState("There isn't enough free space on the server for this file.")
	case errors.Is(err, ErrNoneUploadable):
		return errcodes.ValidationError("None of these files can be uploaded.")
	case errors.Is(err, ErrTransferDone):
		return errcodes.InvalidState("This file isn't waiting to be sent.")
	case errors.Is(err, ErrNotRemoved):
		return errcodes.InvalidState("This file is already in the upload.")
	case errors.Is(err, ErrQuestionsOpen):
		return errcodes.InvalidState("Answer every question first.")
	case errors.Is(err, ErrNoQuestion):
		return errcodes.InvalidState("Shisho isn't asking about this.")
	case errors.Is(err, ErrLibraryBookNotFound):
		return errcodes.NotFound("Book")
	case errors.Is(err, ErrCantBeMain):
		return errcodes.InvalidState("Shisho can't open this file, so it can only be a supplement.")
	case errors.Is(err, ErrCantMove):
		return errcodes.ValidationError("This file can't be moved there.")
	case errors.Is(err, ErrCantMoveBook):
		return errcodes.ValidationError("This book's files can't be moved there.")
	case errors.Is(err, ErrNotDetailsFile):
		return errcodes.ValidationError("Choose one of this book's main files to set its details.")
	case errors.Is(err, ErrAudiobookNotFound):
		return errcodes.NotFound("Upload audiobook")
	case errors.Is(err, ErrCantCombine):
		return errcodes.ValidationError("Only audiobooks of one book and file type can be combined.")
	case errors.Is(err, ErrStillArriving):
		return errcodes.InvalidState("Some files that could be Tracks of this audiobook are still arriving. Try again once they're in.")
	case errors.Is(err, ErrCantIdentify):
		denied := CantIdentifyError{Operation: models.OperationWrite}
		errors.As(err, &denied)
		return errcodes.PermissionDenied(models.ResourceBooks, denied.Operation)
	case errors.Is(err, ErrMatchNotFound):
		return errcodes.NotFound("Match")
	case errors.Is(err, ErrNotReady):
		return errcodes.InvalidState("Wait until every file has arrived, answer every question, and fix or take out each book that can't be added.")
	case errors.Is(err, ErrTracksTaken):
		return errcodes.InvalidState("Another audiobook in this upload is already being added as Tracks of that file. Combine the two first.")
	case errors.Is(err, ErrFilesPending):
		return errcodes.InvalidState("Some of this book's files are still arriving, being checked, or converting. Try again once they're ready.")
	case errors.Is(err, ErrNoPages):
		return errcodes.InvalidState("Only CBZ and PDF files have pages")
	}
	return err
}

func (h *handler) options(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	resp, err := h.service.Options(c.Request().Context(), user)
	if err != nil {
		return refused(err)
	}
	return errors.WithStack(c.JSON(http.StatusOK, resp))
}

// current returns the caller's open Upload, or no content when there is
// none, which is the usual state rather than a failure.
func (h *handler) current(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	resp, err := h.service.Current(c.Request().Context(), user)
	if errors.Is(err, ErrNoUpload) {
		return errors.WithStack(c.NoContent(http.StatusNoContent))
	}
	if err != nil {
		return refused(err)
	}
	return errors.WithStack(c.JSON(http.StatusOK, resp))
}

func (h *handler) create(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	params := CreateUploadPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	resp, err := h.service.Create(c.Request().Context(), user, params)
	if err != nil {
		return refused(err)
	}
	return errors.WithStack(c.JSON(http.StatusCreated, resp))
}

// startTransfer makes the server ready for one file's pieces, refusing it
// when the disk would be left too full.
func (h *handler) startTransfer(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	fileID, err := httputil.ParamID(c, "fileId", "Upload file")
	if err != nil {
		return err
	}
	if err := h.service.StartTransfer(c.Request().Context(), user, fileID); err != nil {
		return refused(err)
	}
	return errors.WithStack(c.NoContent(http.StatusNoContent))
}

// transfer answers tus's HEAD and PATCH for one of the caller's files.
func (h *handler) transfer(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	if err := h.service.ServeTransfer(c.Response(), c.Request(), user, c.Param("storageId")); err != nil {
		return refused(err)
	}
	return nil
}

func (h *handler) setDestination(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	params := SetDestinationPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	return h.respond(c, func() (UploadResponse, error) {
		return h.service.SetDestination(c.Request().Context(), user, params)
	})
}

func (h *handler) setBookDestination(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	bookID, err := httputil.ParamID(c, "bookId", "Upload book")
	if err != nil {
		return err
	}
	params := SetDestinationPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	return h.respond(c, func() (UploadResponse, error) {
		return h.service.SetBookDestination(c.Request().Context(), user, bookID, params)
	})
}

func (h *handler) removeBook(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	bookID, err := httputil.ParamID(c, "bookId", "Upload book")
	if err != nil {
		return err
	}
	params := ChangePayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	return h.respond(c, func() (UploadResponse, error) {
		return h.service.RemoveBook(c.Request().Context(), user, bookID, params)
	})
}

func (h *handler) removeFile(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	fileID, err := httputil.ParamID(c, "fileId", "Upload file")
	if err != nil {
		return err
	}
	params := ChangePayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	return h.respond(c, func() (UploadResponse, error) {
		return h.service.RemoveFile(c.Request().Context(), user, fileID, params)
	})
}

// restoreFile puts back a file taken out of the Upload.
func (h *handler) restoreFile(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	fileID, err := httputil.ParamID(c, "fileId", "Upload file")
	if err != nil {
		return err
	}
	params := ChangePayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	return h.respond(c, func() (UploadResponse, error) {
		return h.service.RestoreFile(c.Request().Context(), user, fileID, params)
	})
}

func (h *handler) add(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	params := AddPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	return h.respond(c, func() (UploadResponse, error) {
		return h.service.Add(c.Request().Context(), user, params)
	})
}

// finish ends an Upload with nothing left to add, keeping the record of
// what it added.
func (h *handler) finish(c echo.Context) error {
	return h.end(c, false)
}

// discard ends an Upload, dropping what's still in the review. Added Books
// stay.
func (h *handler) discard(c echo.Context) error {
	return h.end(c, true)
}

func (h *handler) end(c echo.Context, discard bool) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	var params ChangePayload
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	if err := h.service.End(c.Request().Context(), user, params, discard); err != nil {
		return refused(err)
	}
	return errors.WithStack(c.NoContent(http.StatusNoContent))
}

func (h *handler) respond(c echo.Context, fn func() (UploadResponse, error)) error {
	resp, err := fn()
	if err != nil {
		return refused(err)
	}
	return errors.WithStack(c.JSON(http.StatusOK, resp))
}

func (h *handler) answer(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	bookID, err := httputil.ParamID(c, "bookId", "Upload book")
	if err != nil {
		return err
	}
	params := AnswerPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	return h.respond(c, func() (UploadResponse, error) {
		return h.service.Answer(c.Request().Context(), user, bookID, params)
	})
}

func (h *handler) answerCopy(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	fileID, err := httputil.ParamID(c, "fileId", "Upload file")
	if err != nil {
		return err
	}
	params := CopyAnswerPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	return h.respond(c, func() (UploadResponse, error) {
		return h.service.AnswerCopy(c.Request().Context(), user, fileID, params)
	})
}

func (h *handler) moveFile(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	fileID, err := httputil.ParamID(c, "fileId", "Upload file")
	if err != nil {
		return err
	}
	params := MovePayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	return h.respond(c, func() (UploadResponse, error) {
		return h.service.Move(c.Request().Context(), user, fileID, params)
	})
}

func (h *handler) moveBook(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	bookID, err := httputil.ParamID(c, "bookId", "Upload book")
	if err != nil {
		return err
	}
	params := MoveBookPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	return h.respond(c, func() (UploadResponse, error) {
		return h.service.MoveBook(c.Request().Context(), user, bookID, params)
	})
}

func (h *handler) setRole(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	fileID, err := httputil.ParamID(c, "fileId", "Upload file")
	if err != nil {
		return err
	}
	params := RolePayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	return h.respond(c, func() (UploadResponse, error) {
		return h.service.SetRole(c.Request().Context(), user, fileID, params)
	})
}

func (h *handler) setDetailsFile(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	bookID, err := httputil.ParamID(c, "bookId", "Upload book")
	if err != nil {
		return err
	}
	params := DetailsFilePayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	return h.respond(c, func() (UploadResponse, error) {
		return h.service.SetDetailsFile(c.Request().Context(), user, bookID, params)
	})
}

// audiobookChange binds payload P and runs a change to the audiobook the
// route names.
func audiobookChange[P any](h *handler, c echo.Context, run func(ctx context.Context, user *models.User, audiobookID int, params P) (UploadResponse, error)) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	audiobookID, err := httputil.ParamID(c, "audiobookId", "Upload audiobook")
	if err != nil {
		return err
	}
	var params P
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	return h.respond(c, func() (UploadResponse, error) {
		return run(c.Request().Context(), user, audiobookID, params)
	})
}

func (h *handler) splitAudiobook(c echo.Context) error {
	return audiobookChange(h, c, h.service.SplitAudiobook)
}

func (h *handler) combineAudiobooks(c echo.Context) error {
	return audiobookChange(h, c, h.service.CombineAudiobooks)
}

func (h *handler) orderAudiobook(c echo.Context) error {
	return audiobookChange(h, c, h.service.OrderAudiobook)
}

func (h *handler) answerAudiobook(c echo.Context) error {
	return audiobookChange(h, c, h.service.AnswerAudiobook)
}

func (h *handler) removeAudiobook(c echo.Context) error {
	return audiobookChange(h, c, h.service.RemoveAudiobook)
}

func (h *handler) setMetadata(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	params := SetMetadataPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	return h.respond(c, func() (UploadResponse, error) {
		return h.service.SetMetadata(c.Request().Context(), user, params)
	})
}

func (h *handler) setBookMetadata(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	bookID, err := httputil.ParamID(c, "bookId", "Upload book")
	if err != nil {
		return err
	}
	params := SetMetadataPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	return h.respond(c, func() (UploadResponse, error) {
		return h.service.SetBookMetadata(c.Request().Context(), user, bookID, params)
	})
}

func (h *handler) setFileMetadata(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	fileID, err := httputil.ParamID(c, "fileId", "Upload file")
	if err != nil {
		return err
	}
	params := SetFileMetadataPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	return h.respond(c, func() (UploadResponse, error) {
		return h.service.SetFileMetadata(c.Request().Context(), user, fileID, params)
	})
}

// startReview goes to the step where the user goes through the matches.
func (h *handler) startReview(c echo.Context) error {
	return h.changeWith(c, h.service.StartReview)
}

// endReview goes back to arranging the Upload.
func (h *handler) endReview(c echo.Context) error {
	return h.changeWith(c, h.service.EndReview)
}

func (h *handler) changeWith(c echo.Context, run func(ctx context.Context, user *models.User, payload ChangePayload) (UploadResponse, error)) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	params := ChangePayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	return h.respond(c, func() (UploadResponse, error) {
		return run(c.Request().Context(), user, params)
	})
}

// matches returns the caller's open Upload's matches.
func (h *handler) matches(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	resp, err := h.service.Matches(c.Request().Context(), user)
	if err != nil {
		return refused(err)
	}
	return errors.WithStack(c.JSON(http.StatusOK, resp))
}

// saveMatch keeps what the user chose for a File's match, by the upload
// file's id.
func (h *handler) saveMatch(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	fileID, err := httputil.ParamID(c, "fileId", "Upload file")
	if err != nil {
		return err
	}
	params := SaveMatchPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	resp, err := h.service.SaveMatch(c.Request().Context(), user, fileID, params)
	if err != nil {
		return refused(err)
	}
	return errors.WithStack(c.JSON(http.StatusOK, resp))
}

// searchMatch searches again for a File's match, by the upload file's id.
func (h *handler) searchMatch(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	fileID, err := httputil.ParamID(c, "fileId", "Upload file")
	if err != nil {
		return err
	}
	params := SearchMatchPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	resp, err := h.service.SearchMatch(c.Request().Context(), user, fileID, params)
	if err != nil {
		return refused(err)
	}
	return errors.WithStack(c.JSON(http.StatusOK, resp))
}

// skipMatches skips, or takes again, every match of the Upload.
func (h *handler) skipMatches(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	params := SkipMatchesPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	return h.respond(c, func() (UploadResponse, error) {
		return h.service.SkipMatches(c.Request().Context(), user, params)
	})
}

// preview returns the Book adding a Book in the review would make.
func (h *handler) preview(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	bookID, err := httputil.ParamID(c, "bookId", "Upload book")
	if err != nil {
		return err
	}
	resp, err := h.service.Preview(c.Request().Context(), user, bookID)
	if err != nil {
		return refused(err)
	}
	return errors.WithStack(c.JSON(http.StatusOK, resp))
}

// fileCover serves the cover adding a file would give its File. It's read
// from the held file on each request, which changes when the file is
// converted again or the Book changes, so it isn't cached.
func (h *handler) fileCover(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	fileID, err := httputil.ParamID(c, "fileId", "Upload file")
	if err != nil {
		return err
	}
	// A size asks for a thumbnail, as the library's cover route takes one.
	size, err := covers.ThumbnailSizeParam(c)
	if err != nil {
		return err
	}
	aspect, err := covers.ThumbnailAspectParam(c)
	if err != nil {
		return err
	}
	data, mimeType, err := h.service.FileCover(c.Request().Context(), user, fileID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errcodes.NotFound("Cover")
		}
		return refused(err)
	}
	if data == nil {
		return errcodes.NotFound("Cover")
	}
	if size > 0 {
		thumb, err := h.thumbnails.Resize(c.Request().Context(), data, size, aspect)
		switch {
		case err == nil:
			data, mimeType = thumb, "image/jpeg"
		case !errors.Is(err, covers.ErrUnsupportedThumbnail):
			return err
		}
	}
	c.Response().Header().Set("Cache-Control", "private, no-store")
	return errors.WithStack(c.Blob(http.StatusOK, mimeType, data))
}

// filePage serves a page of a CBZ or PDF held for the Upload, as the
// library's page route serves a File's: a size asks a PDF for a
// thumbnail, and a CBZ's page is served whole. The held file is the
// user's own until it's added, so nothing is cached.
func (h *handler) filePage(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	fileID, err := httputil.ParamID(c, "fileId", "Upload file")
	if err != nil {
		return err
	}
	page, err := strconv.Atoi(c.Param("page"))
	if err != nil {
		return errcodes.ValidationError("Invalid page number")
	}
	if page < 0 {
		return errcodes.NotFound("Page")
	}
	size, err := covers.ThumbnailSizeParam(c)
	if err != nil {
		return err
	}
	data, mimeType, err := h.service.FilePage(c.Request().Context(), user, fileID, page, size)
	switch {
	case errors.Is(err, cbzpages.ErrPageOutOfRange) || errors.Is(err, pdfpages.ErrPageOutOfRange):
		return errcodes.NotFound("Page")
	case err != nil && errors.Is(err, os.ErrNotExist):
		return errcodes.NotFound("Page")
	case err != nil:
		return refused(err)
	}
	c.Response().Header().Set("Cache-Control", "private, no-store")
	return errors.WithStack(c.Blob(http.StatusOK, mimeType, data))
}
