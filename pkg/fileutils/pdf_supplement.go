package fileutils

import (
	"path/filepath"
	"strings"
)

// LooksLikePDFSupplement returns true if filename has a .pdf extension and its
// basename (without extension, trimmed, lowercased) is an exact case-insensitive
// match for any entry in names. Returns false when names is empty/nil. A
// Scan makes such a PDF a supplement of the Book in its folder when the
// folder has a main file that isn't a PDF, and an Upload does the same.
func LooksLikePDFSupplement(filename string, names []string) bool {
	if len(names) == 0 {
		return false
	}
	filename = filepath.Base(filename)
	rawExt := filepath.Ext(filename)
	if strings.ToLower(rawExt) != ".pdf" {
		return false
	}
	basename := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(filename, rawExt)))
	if basename == "" {
		return false
	}
	for _, name := range names {
		if strings.ToLower(strings.TrimSpace(name)) == basename {
			return true
		}
	}
	return false
}
