package books

import (
	"context"
	"net/http"
	"slices"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/httputil"
	"github.com/shishobooks/shisho/pkg/models"
)

// AudioRegrouper splits and combines audiobook Files (ADR 0035). The
// worker implements it alongside Scanner, since both read Tracks from disk
// and scan the Files they change.
type AudioRegrouper interface {
	SplitAudioFile(ctx context.Context, fileID int) ([]int, error)
	CombineAudioFiles(ctx context.Context, bookID int, fileIDs []int) error
}

func (h *handler) regrouper() (AudioRegrouper, error) {
	regrouper, ok := h.scanner.(AudioRegrouper)
	if !ok {
		return nil, errors.New("splitting and combining audiobook Files is not available")
	}
	return regrouper, nil
}

func (h *handler) splitFile(c echo.Context) error {
	ctx := c.Request().Context()

	id, err := httputil.ParamID(c, "id", "File")
	if err != nil {
		return err
	}
	file, err := h.bookService.RetrieveFile(ctx, RetrieveFileOptions{ID: &id})
	if err != nil {
		return errors.WithStack(err)
	}
	if err := auth.RequireLibraryAccessFor(c, file.LibraryID); err != nil {
		return err
	}
	regrouper, err := h.regrouper()
	if err != nil {
		return err
	}
	if _, err := regrouper.SplitAudioFile(ctx, id); err != nil {
		return regroupError(err)
	}
	return errors.WithStack(c.NoContent(http.StatusNoContent))
}

func (h *handler) combineFiles(c echo.Context) error {
	ctx := c.Request().Context()

	id, err := httputil.ParamID(c, "id", "Book")
	if err != nil {
		return err
	}
	book, err := h.bookService.RetrieveBook(ctx, RetrieveBookOptions{ID: &id})
	if err != nil {
		return errors.WithStack(err)
	}
	if err := auth.RequireLibraryAccessFor(c, book.LibraryID); err != nil {
		return err
	}

	params := CombineFilesPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	for i, fileID := range params.FileIDs {
		if slices.Contains(params.FileIDs[:i], fileID) {
			return errcodes.ValidationError("Each File can be listed only once.")
		}
		if !slices.ContainsFunc(book.Files, func(f *models.File) bool { return f.ID == fileID }) {
			return errFileNotInBook()
		}
	}

	regrouper, err := h.regrouper()
	if err != nil {
		return err
	}
	if err := regrouper.CombineAudioFiles(ctx, id, params.FileIDs); err != nil {
		return regroupError(err)
	}
	// The Files merged away may have held the only link to a narrator or
	// publisher. The Combine is done, so a client that leaves now doesn't stop
	// the cleanup.
	CleanupOrphanedEntities(context.WithoutCancel(ctx), logger.FromContext(ctx), h.orphanCleanupServices())
	return errors.WithStack(c.NoContent(http.StatusNoContent))
}

// regroupError maps a Split's or Combine's refusal to its 4xx, and anything
// else to a 500.
func regroupError(err error) error {
	refusals := []struct {
		err error
		msg string
	}{
		{ErrSplitNeedsTracks, "Only an audiobook File of several Tracks can be split."},
		{ErrCombineNotAudiobook, "Only audiobook Files can be combined."},
		{ErrCombineOtherBook, "Only Files of this Book can be combined."},
		{ErrCombineMixedTypes, "Only Files of one File Type can be combined."},
		{ErrCombineSeparateFolders, "Only Files in one Book folder can be combined."},
		{ErrCombineUnknownLength, "A File's length isn't known yet. Rescan it, then combine the Files."},
	}
	for _, r := range refusals {
		if errors.Is(err, r.err) {
			return errcodes.InvalidState(r.msg)
		}
	}
	if errors.Is(err, ErrStaleAudioRegroup) {
		return errcodes.Conflict("The Files changed while they were being regrouped. Try again.")
	}
	return errors.WithStack(err)
}

// errFileNotInBook is the refusal of a File the request names under a Book
// it isn't in.
func errFileNotInBook() error {
	return errcodes.ValidationError("File does not belong to this book.")
}
