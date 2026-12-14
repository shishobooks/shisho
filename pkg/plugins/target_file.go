package plugins

import "github.com/shishobooks/shisho/pkg/models"

// resolveTargetFile picks the file a per-book plugin operation should target.
// When fileID is non-nil, the matching file is returned (or nil if absent).
// When fileID is nil, the first main file in the Book's order
// (models.CompareFilesInBookOrder) is returned, whatever order files are in:
// supplements never represent the book and must not be the implicit target
// for book-level operations like enrichment search or apply-metadata.
// Returns nil when nothing suitable is available.
func resolveTargetFile(files []*models.File, fileID *int) *models.File {
	if fileID != nil {
		for _, f := range files {
			if f.ID == *fileID {
				return f
			}
		}
		return nil
	}
	var target *models.File
	for _, f := range files {
		if f.FileRole == models.FileRoleMain && (target == nil || models.CompareFilesInBookOrder(f, target) < 0) {
			target = f
		}
	}
	return target
}
