package uploads

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/models"
)

// OverlapReason is why uploading is off when uploadDir and a Library path
// overlap, or nil when they don't.
func OverlapReason(uploadDir string, paths []*models.LibraryPath) *string {
	for _, p := range paths {
		if fileutils.PathsOverlap(uploadDir, p.Filepath) {
			reason := fmt.Sprintf("Uploading is off because the upload folder (%s) overlaps the library folder %s. Set upload_dir to a folder outside every library.", uploadDir, p.Filepath)
			return &reason
		}
	}
	return nil
}

// cacheReason is why uploading is off when uploadDir is in cacheDir, whose
// folders Shisho clears, anywhere but the "uploads" folder it defaults to.
func cacheReason(uploadDir, cacheDir string) *string {
	if cacheDir == "" || !fileutils.PathInside(uploadDir, cacheDir) || fileutils.PathInside(uploadDir, filepath.Join(cacheDir, "uploads")) {
		return nil
	}
	reason := fmt.Sprintf("Uploading is off because the upload folder (%s) is in cache_dir (%s), which Shisho clears. Set upload_dir to a folder outside cache_dir, or leave it unset.", uploadDir, cacheDir)
	return &reason
}

// DisabledReason says why uploading is off, or nil when it's on: upload_dir
// can't be inside a Library path or hold one, or a Scan would import files
// still being reviewed, and it can't be in a cache Shisho clears.
func (s *Service) DisabledReason(ctx context.Context) (*string, error) {
	if reason := cacheReason(s.dir(), s.cfg.CacheDir); reason != nil {
		return reason, nil
	}
	var paths []*models.LibraryPath
	if err := s.db.NewSelect().Model(&paths).Order("lp.id").Scan(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	return OverlapReason(s.dir(), paths), nil
}

// DisabledForUsers is why uploading is off, for a user who can't see the
// server's settings: the reason names its folders.
const DisabledForUsers = "Uploading is turned off on this server. An admin can see why in Server Settings."

// reasonFor is reason as user may see it.
func reasonFor(user *models.User, reason string) string {
	if user.HasPermission(models.ResourceConfig, models.OperationRead) {
		return reason
	}
	return DisabledForUsers
}

// disabledFor is DisabledReason as user may see it, as a DisabledError.
func (s *Service) disabledFor(ctx context.Context, user *models.User) error {
	reason, err := s.DisabledReason(ctx)
	if err != nil {
		return err
	}
	if reason != nil {
		return &DisabledError{Reason: reasonFor(user, *reason)}
	}
	return nil
}

// Options is what the upload page needs before an Upload.
func (s *Service) Options(ctx context.Context, user *models.User) (UploadOptionsResponse, error) {
	reason, err := s.DisabledReason(ctx)
	if err != nil {
		return UploadOptionsResponse{}, err
	}
	if reason != nil {
		reason = ptr(reasonFor(user, *reason))
	}
	destinations, err := s.destinations(ctx, user)
	if err != nil {
		return UploadOptionsResponse{}, err
	}
	return UploadOptionsResponse{DisabledReason: reason, Destinations: destinations}, nil
}

// destinations are the paths of every Library the user can access, with
// why Shisho can't add Books to any it can't.
func (s *Service) destinations(ctx context.Context, user *models.User) ([]UploadDestination, error) {
	libs, err := libraries.NewService(s.db).ListLibraries(ctx, libraries.ListLibrariesOptions{LibraryIDs: user.GetAccessibleLibraryIDs()})
	if err != nil {
		return nil, err
	}
	out := []UploadDestination{}
	for _, lib := range libs {
		identifies, err := s.importer.IdentifiesInLibrary(ctx, lib.ID)
		if err != nil {
			return nil, err
		}
		for _, p := range lib.LibraryPaths {
			out = append(out, UploadDestination{
				LibraryID:         lib.ID,
				LibraryName:       lib.Name,
				LibraryPathID:     p.ID,
				Path:              p.Filepath,
				OrganizesFiles:    lib.OrganizeFileStructure,
				Identifies:        identifies,
				UnavailableReason: pathProblem(p.Filepath),
			})
		}
	}
	return out, nil
}

// pathProblem is why Shisho can't add Books to a Library path, or nil.
func pathProblem(path string) *string {
	info, err := os.Stat(path)
	switch {
	case err != nil || !info.IsDir():
		return ptr("Shisho can't find this folder.")
	case !writable(path):
		return ptr("Shisho can't write to this folder.")
	}
	return nil
}

// startingDestination is where an Upload's new Books start: the first
// usable path of the Library the user came from, else the path the user
// last uploaded to, else the first usable path.
func (s *Service) startingDestination(ctx context.Context, user *models.User, libraryID *int) (*int, *int, error) {
	destinations, err := s.destinations(ctx, user)
	if err != nil {
		return nil, nil, err
	}
	usable := func(match func(d UploadDestination) bool) (*int, *int, bool) {
		for _, d := range destinations {
			if d.UnavailableReason == nil && match(d) {
				return ptr(d.LibraryID), ptr(d.LibraryPathID), true
			}
		}
		return nil, nil, false
	}
	if libraryID != nil {
		if lib, path, ok := usable(func(d UploadDestination) bool { return d.LibraryID == *libraryID }); ok {
			return lib, path, nil
		}
	}
	last := &models.Upload{}
	err = s.db.NewSelect().Model(last).
		Where("u.user_id = ?", user.ID).
		Where("u.library_path_id IS NOT NULL").
		Order("u.created_at DESC", "u.id DESC").
		Limit(1).
		Scan(ctx)
	if err != nil && !isNoRows(err) {
		return nil, nil, errors.WithStack(err)
	}
	if err == nil {
		if lib, path, ok := usable(func(d UploadDestination) bool { return d.LibraryPathID == *last.LibraryPathID }); ok {
			return lib, path, nil
		}
	}
	lib, path, _ := usable(func(UploadDestination) bool { return true })
	return lib, path, nil
}

// destination checks a Library path the user wants Books added to: it must
// be a path of a Library the user can access.
func (s *Service) destination(ctx context.Context, user *models.User, libraryID, libraryPathID int) (*models.Library, *models.LibraryPath, error) {
	if !user.HasLibraryAccess(libraryID) {
		return nil, nil, ErrNoLibraryAccess
	}
	lib := &models.Library{}
	err := s.db.NewSelect().Model(lib).Where("l.id = ?", libraryID).Scan(ctx)
	if isNoRows(err) {
		return nil, nil, ErrDestination
	}
	if err != nil {
		return nil, nil, errors.WithStack(err)
	}
	path := &models.LibraryPath{}
	err = s.db.NewSelect().Model(path).Where("lp.id = ?", libraryPathID).Where("lp.library_id = ?", libraryID).Scan(ctx)
	if isNoRows(err) {
		return nil, nil, ErrDestination
	}
	if err != nil {
		return nil, nil, errors.WithStack(err)
	}
	return lib, path, nil
}
