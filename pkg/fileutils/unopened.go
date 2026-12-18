package fileutils

import (
	"path/filepath"
	"strings"
)

// maxUnopenedExtensionLength bounds the extensions counted for files Shisho
// can't open, so a name like "notes.from-the-meeting" isn't taken for a type.
const maxUnopenedExtensionLength = 16

// UnopenedExtension returns the extension, lowercase and without its dot,
// that a file Shisho can't open is counted under when Setup and the library
// page recommend plugins that open it. It reports false for a file that
// isn't counted: a hidden file (which includes macOS's "._" files), one of
// Shisho's own covers and sidecars, and a name whose extension isn't a
// short run of letters and digits with at least one letter. No file type is
// all digits, and the parts of a split archive (".001") or a rotated log
// (".1") would otherwise each be counted as a type. Callers check first that
// Shisho can't open the file.
func UnopenedExtension(path string) (string, bool) {
	name := filepath.Base(path)
	if strings.HasPrefix(name, ".") {
		return "", false
	}
	lower := strings.ToLower(name)
	for _, pattern := range ShishoSpecialFilePatterns {
		if matched, _ := filepath.Match(pattern, lower); matched {
			return "", false
		}
	}
	ext := strings.TrimPrefix(filepath.Ext(lower), ".")
	if ext == "" || len(ext) > maxUnopenedExtensionLength {
		return "", false
	}
	hasLetter := false
	for _, r := range ext {
		switch {
		case r >= 'a' && r <= 'z':
			hasLetter = true
		case r < '0' || r > '9':
			return "", false
		}
	}
	if !hasLetter {
		return "", false
	}
	return ext, true
}
