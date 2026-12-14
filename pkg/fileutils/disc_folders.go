package fileutils

import (
	"path/filepath"

	"github.com/shishobooks/shisho/pkg/models"
)

// AudioBookDir returns the directory of the directory-based Book an audio
// file belongs to: its own directory, or the parent of a disc folder. A disc
// folder directly in a library root stays its own Book's directory, since
// the root holds no Book. roots may be nil when they aren't known.
func AudioBookDir(path string, roots []string) string {
	dir := filepath.Dir(path)
	parent := filepath.Dir(dir)
	if !models.IsDiscFolder(filepath.Base(dir), filepath.Base(parent)) {
		return dir
	}
	for _, root := range roots {
		if filepath.Clean(root) == parent {
			return dir
		}
	}
	return parent
}
