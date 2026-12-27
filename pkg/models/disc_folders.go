package models

import (
	"regexp"
	"strings"
	"unicode"
)

// discMarkerRE matches the disc marker that ends a disc folder's name: CD,
// Disc or Disk, then an optional separator and a number (and "of" a count),
// in any case (ADR 0035). The marker either is the whole name or follows a
// space, separator or bracket, so "CD1", "Skeleton Key (Disc 05)" and
// "Title - CD 2" all end in one, and "Discography" and "Disc 1 Extras" don't.
var discMarkerRE = regexp.MustCompile(`(?i)(?:^|[\s._\-(\[])(?:cd|disc|disk)[\s._-]*\d+(?:\s*of\s*\d+)?[)\]]?$`)

// IsDiscFolder reports whether a directory named name, in a directory named
// parentName, is a disc folder, whose audio files belong to the parent
// directory's Book. A name that is only the marker always is. A name with a
// title before the marker is one only when the parent's name holds that
// title, ignoring case, spaces and punctuation: "Skeleton Key (Disc 1)" in
// "Skeleton Key [Unabridged]" is, but in an author's folder it is a Book of
// its own, so two books' CD rips don't join. It lives with the Track model so
// a Track can name itself within its Book folder; fileutils.AudioBookDir
// applies it to paths.
func IsDiscFolder(name, parentName string) bool {
	name = strings.TrimSpace(name)
	loc := discMarkerRE.FindStringIndex(name)
	if loc == nil {
		return false
	}
	title := foldName(name[:loc[0]])
	return title == "" || strings.Contains(foldName(parentName), title)
}

// foldName keeps a name's letters and digits, in lower case.
func foldName(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// TrimDiscMarker is s without the disc marker it ends in, or the separator
// before it, as an album tagged per disc ("Skeleton Key (Disc 01)") names
// the whole book.
func TrimDiscMarker(s string) string {
	s = strings.TrimSpace(s)
	loc := discMarkerRE.FindStringIndex(s)
	if loc == nil {
		return s
	}
	return strings.TrimSpace(strings.TrimRight(s[:loc[0]], " \t-_.,:;"))
}
