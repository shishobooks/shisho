package libraries

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/httputil"
	"github.com/shishobooks/shisho/pkg/jobs"
	"github.com/shishobooks/shisho/pkg/models"
)

type handler struct {
	libraryService   *Service
	jobService       *jobs.Service
	onLibraryChanged func()       // optional callback when libraries are created/updated
	onLibraryDeleted func(id int) // optional callback after a library is deleted
	uploadDir        string
}

// checkUploadDir refuses a library path that overlaps the folder Uploads
// hold files in.
func (h *handler) checkUploadDir(paths []string) error {
	if h.uploadDir == "" {
		return nil
	}
	for _, path := range paths {
		if fileutils.PathsOverlap(path, h.uploadDir) {
			return errcodes.ValidationError(fmt.Sprintf("%s overlaps the upload folder (%s). Choose a folder outside it, or set upload_dir to a folder outside every library.", path, h.uploadDir))
		}
	}
	return nil
}

func (h *handler) create(c echo.Context) error {
	ctx := c.Request().Context()

	// Bind params.
	params := CreateLibraryPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}

	organizeFileStructure := true
	if params.OrganizeFileStructure != nil {
		organizeFileStructure = *params.OrganizeFileStructure
	}
	tagNamespaces, err := tagNamespacesFromPayload(params.TagNamespaces)
	if err != nil {
		return err
	}
	if err := h.checkUploadDir(params.LibraryPaths); err != nil {
		return err
	}

	library := &models.Library{
		Name:                  params.Name,
		OrganizeFileStructure: organizeFileStructure,
		CoverAspectRatio:      params.CoverAspectRatio,
		TagNamespaces:         tagNamespaces,
		LibraryPaths:          make([]*models.LibraryPath, 0, len(params.LibraryPaths)),
	}
	for _, path := range params.LibraryPaths {
		library.LibraryPaths = append(library.LibraryPaths, &models.LibraryPath{
			Filepath: path,
		})
	}

	err = h.libraryService.CreateLibrary(ctx, library)
	if err != nil {
		return errors.WithStack(err)
	}

	// Trigger a scan job after creating the library if one isn't already running
	hasActive, err := h.jobService.HasActiveJob(ctx, models.JobTypeScan, nil)
	if err != nil {
		c.Logger().Errorf("failed to check for active scan job: %v", err)
	} else if hasActive {
		c.Logger().Info("skipping scan job creation: a scan job is already running or pending")
	} else {
		scanJob := &models.Job{
			Type:       models.JobTypeScan,
			Status:     models.JobStatusPending,
			DataParsed: &models.JobScanData{},
		}
		if err := h.jobService.CreateJob(ctx, scanJob); err != nil {
			// Log the error but don't fail the library creation
			c.Logger().Errorf("failed to create scan job after library creation: %v", err)
		}
	}

	library, err = h.libraryService.RetrieveLibrary(ctx, RetrieveLibraryOptions{
		ID: &library.ID,
	})
	if err != nil {
		return errors.WithStack(err)
	}

	if h.onLibraryChanged != nil {
		h.onLibraryChanged()
	}

	return errors.WithStack(c.JSON(http.StatusOK, library))
}

func (h *handler) retrieve(c echo.Context) error {
	ctx := c.Request().Context()
	id, err := httputil.ParamID(c, "id", "Library")
	if err != nil {
		return err
	}

	library, err := h.libraryService.RetrieveLibrary(ctx, RetrieveLibraryOptions{
		ID: &id,
	})
	if err != nil {
		return errors.WithStack(err)
	}

	return errors.WithStack(c.JSON(http.StatusOK, library))
}

func (h *handler) list(c echo.Context) error {
	ctx := c.Request().Context()

	// Bind params.
	params := ListLibrariesQuery{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}

	opts := ListLibrariesOptions{
		Limit:  &params.Limit,
		Offset: &params.Offset,
	}

	// Filter by the user's library access. A user with no library access
	// gets an empty (non-nil) list, which lists nothing.
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	opts.LibraryIDs = user.GetAccessibleLibraryIDs()

	libraries, total, err := h.libraryService.ListLibrariesWithTotal(ctx, opts)
	if err != nil {
		return errors.WithStack(err)
	}

	resp := ListLibrariesResponse{Items: libraries, Total: total}

	return errors.WithStack(c.JSON(http.StatusOK, resp))
}

// listForUser returns every library the caller can access, sorted by name,
// as a bare array of summaries. It is unpaginated: a user reaches few
// libraries and the reader pages need all of them.
func (h *handler) listForUser(c echo.Context) error {
	ctx := c.Request().Context()

	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}

	libraries, err := h.libraryService.ListLibraries(ctx, ListLibrariesOptions{
		LibraryIDs:   user.GetAccessibleLibraryIDs(),
		WithoutPaths: true,
	})
	if err != nil {
		return errors.WithStack(err)
	}
	summaries := make([]LibrarySummary, 0, len(libraries))
	for _, library := range libraries {
		summaries = append(summaries, LibrarySummary{
			ID:                    library.ID,
			Name:                  library.Name,
			CoverAspectRatio:      library.CoverAspectRatio,
			OrganizeFileStructure: library.OrganizeFileStructure,
			TagNamespaces:         library.TagNamespaces,
		})
	}

	return errors.WithStack(c.JSON(http.StatusOK, summaries))
}

func (h *handler) update(c echo.Context) error {
	ctx := c.Request().Context()
	id, err := httputil.ParamID(c, "id", "Library")
	if err != nil {
		return err
	}

	// Bind params.
	params := UpdateLibraryPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}

	// Fetch the library.
	library, err := h.libraryService.RetrieveLibrary(ctx, RetrieveLibraryOptions{
		ID: &id,
	})
	if err != nil {
		return errors.WithStack(err)
	}

	// Keep track of what's been changed.
	opts := UpdateLibraryOptions{Columns: []string{}}

	if params.Name != nil && *params.Name != library.Name {
		library.Name = *params.Name
		opts.Columns = append(opts.Columns, "name")
	}
	if params.OrganizeFileStructure != nil && *params.OrganizeFileStructure != library.OrganizeFileStructure {
		library.OrganizeFileStructure = *params.OrganizeFileStructure
		opts.Columns = append(opts.Columns, "organize_file_structure")
	}
	if params.CoverAspectRatio != nil && *params.CoverAspectRatio != library.CoverAspectRatio {
		library.CoverAspectRatio = *params.CoverAspectRatio
		opts.Columns = append(opts.Columns, "cover_aspect_ratio")
	}
	if params.TagNamespaces != nil {
		tagNamespaces, err := tagNamespacesFromPayload(params.TagNamespaces)
		if err != nil {
			return err
		}
		if !slices.Equal(tagNamespaces, library.TagNamespaces) {
			library.TagNamespaces = tagNamespaces
			opts.Columns = append(opts.Columns, "tag_namespaces")
		}
	}
	if params.LibraryPaths != nil {
		if err := h.checkUploadDir(params.LibraryPaths); err != nil {
			return err
		}
		library.LibraryPaths = make([]*models.LibraryPath, 0, len(params.LibraryPaths))
		for _, path := range params.LibraryPaths {
			library.LibraryPaths = append(library.LibraryPaths, &models.LibraryPath{
				Filepath: path,
			})
		}
		opts.UpdateLibraryPaths = true
	}

	// Update the model.
	err = h.libraryService.UpdateLibrary(ctx, library, opts)
	if err != nil {
		return errors.WithStack(err)
	}

	// Reload the model.
	library, err = h.libraryService.RetrieveLibrary(ctx, RetrieveLibraryOptions{
		ID: &id,
	})
	if err != nil {
		return errors.WithStack(err)
	}

	if h.onLibraryChanged != nil && opts.UpdateLibraryPaths {
		h.onLibraryChanged()
	}

	return errors.WithStack(c.JSON(http.StatusOK, library))
}

// tagNamespacesFromPayload rejects a blank namespace, one with a colon (which
// ends a namespace in a tag name), and a repeat. Repeats compare with ASCII
// letters folded, as tag names match namespaces. The binder has trimmed each.
func tagNamespacesFromPayload(in []string) (models.StringList, error) {
	out := make(models.StringList, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, ns := range in {
		if ns == "" {
			return nil, errcodes.ValidationError("Tag namespaces cannot be blank.")
		}
		if strings.Contains(ns, ":") {
			return nil, errcodes.ValidationError(fmt.Sprintf("Tag namespace %q cannot contain a colon.", ns))
		}
		key := asciiLower(ns)
		if seen[key] {
			return nil, errcodes.ValidationError(fmt.Sprintf("Tag namespace %q is listed more than once.", ns))
		}
		seen[key] = true
		out = append(out, ns)
	}
	return out, nil
}

// asciiLower lowercases A to Z only, as SQLite's LIKE compares.
func asciiLower(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, s)
}

func (h *handler) delete(c echo.Context) error {
	ctx := c.Request().Context()
	id, err := httputil.ParamID(c, "id", "Library")
	if err != nil {
		return err
	}

	if err := h.libraryService.DeleteLibrary(ctx, id); err != nil {
		return errors.WithStack(err)
	}

	if h.onLibraryDeleted != nil {
		h.onLibraryDeleted(id)
	}
	if h.onLibraryChanged != nil {
		h.onLibraryChanged()
	}

	return c.NoContent(http.StatusNoContent)
}

func (h *handler) listUnopenedFiles(c echo.Context) error {
	libraryID, err := httputil.ParamID(c, "id", "Library")
	if err != nil {
		return err
	}
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	counts, err := h.libraryService.ListUnopenedFiles(c.Request().Context(), libraryID, user.ID)
	if err != nil {
		return err
	}
	return errors.WithStack(c.JSON(http.StatusOK, counts))
}

func (h *handler) dismissUnopenedFiles(c echo.Context) error {
	libraryID, err := httputil.ParamID(c, "id", "Library")
	if err != nil {
		return err
	}
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	given := c.Param("extension")
	extension, ok := fileutils.UnopenedExtension("file." + given)
	if !ok || extension != strings.ToLower(given) {
		return errcodes.ValidationError("extension must be a file extension without its dot")
	}
	if err := h.libraryService.DismissUnopenedFiles(c.Request().Context(), user.ID, libraryID, extension); err != nil {
		return err
	}
	return errors.WithStack(c.NoContent(http.StatusNoContent))
}
