package books

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/sidecar"
)

// The lookups here ask which Files sit beside a path. Each bounds the
// filepath on both sides, so SQLite searches the filepath index for the
// folder or name rather than reading every File, and none is limited to one
// library: the covers and sidecars on disk are shared by every library that
// reaches them.

// CoverNamedInFolder reports whether a File other than fileID in folder dir
// names the cover name as its own, as one can after a rename Shisho
// recognized kept the File's old cover name and a new file took that name.
func (svc *Service) CoverNamedInFolder(ctx context.Context, dir, name string, fileID int) (bool, error) {
	var paths []string
	// Paths from "dir/" up to "dir0", "0" being the byte after "/".
	err := svc.db.NewSelect().Model((*models.File)(nil)).Column("filepath").
		Where("filepath > ?", dir+"/").
		Where("filepath < ?", dir+"0").
		Where("id != ?", fileID).
		Where("cover_image_filename = ?", name).
		Scan(ctx, &paths)
	if err != nil {
		return true, errors.Wrap(err, "failed to look for another file naming a cover")
	}
	return slices.ContainsFunc(paths, func(path string) bool { return filepath.Dir(path) == dir }), nil
}

// OtherBookNamesSidecar reports whether a Book other than bookID resolves
// its sidecar to sidecarPath, "dir/name.metadata.json": a Book with the
// folder dir named name, or a Book with a main File in dir named name apart
// from its extension or keyed by a file so named, as two Books at a library
// path's top level, or a File split out of a Book folder named after it,
// share one. A failed lookup counts as named.
func (svc *Service) OtherBookNamesSidecar(ctx context.Context, sidecarPath string, bookID int) (bool, error) {
	dir := filepath.Dir(sidecarPath)
	name := strings.TrimSuffix(filepath.Base(sidecarPath), sidecar.SidecarSuffix)
	if filepath.Base(dir) == name {
		named, err := svc.db.NewSelect().Model((*models.Book)(nil)).
			Where("filepath = ?", dir).
			Where("id != ?", bookID).
			Exists(ctx)
		if err != nil || named {
			return true, errors.Wrap(err, "failed to look for another book with a sidecar's folder")
		}
	}
	// Paths from "dir/name." up to "dir/name/", "/" being the byte after ".".
	stemPath := filepath.Join(dir, name)
	namedAfter := func(path string) bool {
		base := filepath.Base(path)
		return filepath.Dir(path) == dir && strings.TrimSuffix(base, filepath.Ext(base)) == name
	}
	// A Book keyed by a file keeps its sidecar beside it, whatever the
	// file's role.
	var bookPaths []string
	err := svc.db.NewSelect().Model((*models.Book)(nil)).Column("filepath").
		Where("filepath >= ?", stemPath+".").
		Where("filepath < ?", stemPath+"/").
		Where("id != ?", bookID).
		Scan(ctx, &bookPaths)
	if err != nil {
		return true, errors.Wrap(err, "failed to look for another book keyed by a file named after a sidecar")
	}
	if slices.ContainsFunc(bookPaths, namedAfter) {
		return true, nil
	}
	var paths []string
	err = svc.db.NewSelect().Model((*models.File)(nil)).Column("filepath").
		Where("filepath >= ?", stemPath+".").
		Where("filepath < ?", stemPath+"/").
		Where("book_id != ?", bookID).
		Where("file_role = ?", models.FileRoleMain).
		Scan(ctx, &paths)
	if err != nil {
		return true, errors.Wrap(err, "failed to look for another book's file named after a sidecar")
	}
	return slices.ContainsFunc(paths, namedAfter), nil
}
