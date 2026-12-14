package fileutils

import (
	"path/filepath"
	"regexp"
	"strings"
)

// discFolderRE matches a disc folder's name: CD, Disc or Disk, then an
// optional separator and a number, in any case (ADR 0035).
var discFolderRE = regexp.MustCompile(`(?i)^(?:cd|disc|disk)[\s._-]*\d+$`)

// IsDiscFolder reports whether a directory name is a disc folder's, whose
// audio files belong to the parent directory's Book.
func IsDiscFolder(name string) bool {
	return discFolderRE.MatchString(strings.TrimSpace(name))
}

// AudioBookDir returns the directory of the directory-based Book an audio
// file belongs to: its own directory, or the parent of a disc folder. A disc
// folder directly in a library root stays its own Book's directory, since
// the root holds no Book. roots may be nil when they aren't known.
func AudioBookDir(path string, roots []string) string {
	dir := filepath.Dir(path)
	if !IsDiscFolder(filepath.Base(dir)) {
		return dir
	}
	parent := filepath.Dir(dir)
	for _, root := range roots {
		if filepath.Clean(root) == parent {
			return dir
		}
	}
	return parent
}
