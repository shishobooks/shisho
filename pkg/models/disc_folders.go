package models

import (
	"regexp"
	"strings"
)

// discFolderRE matches a disc folder's name: CD, Disc or Disk, then an
// optional separator and a number, in any case (ADR 0035).
var discFolderRE = regexp.MustCompile(`(?i)^(?:cd|disc|disk)[\s._-]*\d+$`)

// IsDiscFolder reports whether a directory name is a disc folder's, whose
// audio files belong to the parent directory's Book. It lives with the Track
// model so a Track can name itself within its Book folder;
// fileutils.AudioBookDir applies it to paths.
func IsDiscFolder(name string) bool {
	return discFolderRE.MatchString(strings.TrimSpace(name))
}
