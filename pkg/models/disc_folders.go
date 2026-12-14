package models

import (
	"regexp"
	"strings"
)

// discFolderRE matches a disc folder's name: CD, Disc or Disk, then an
// optional separator and a number (and "of" a count), in any case (ADR 0035).
// The marker ends the name and either is the whole name or follows a space,
// separator or bracket, so "CD1", "Skeleton Key (Disc 05)" and "Title - CD 2"
// all match, and "Discography" and "Disc 1 Extras" don't.
var discFolderRE = regexp.MustCompile(`(?i)(?:^|[\s._\-(\[])(?:cd|disc|disk)[\s._-]*\d+(?:\s*of\s*\d+)?[)\]]?$`)

// IsDiscFolder reports whether a directory name is a disc folder's, whose
// audio files belong to the parent directory's Book. It lives with the Track
// model so a Track can name itself within its Book folder;
// fileutils.AudioBookDir applies it to paths.
func IsDiscFolder(name string) bool {
	return discFolderRE.MatchString(strings.TrimSpace(name))
}
