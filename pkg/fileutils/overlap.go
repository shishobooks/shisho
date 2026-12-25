package fileutils

import (
	"path/filepath"
	"strings"
)

// PathsOverlap reports whether a and b are the same folder or one is inside
// the other, following links.
func PathsOverlap(a, b string) bool {
	a, b = resolvePath(a), resolvePath(b)
	return a == b || isWithin(a, b) || isWithin(b, a)
}

// PathInside reports whether path is dir or inside it, following links.
func PathInside(path, dir string) bool {
	path, dir = resolvePath(path), resolvePath(dir)
	return path == dir || isWithin(path, dir)
}

// resolvePath is path made absolute with its links followed. A folder that
// doesn't exist yet, as upload_dir before the first upload, is resolved
// from the nearest folder above it that does.
func resolvePath(path string) string {
	path = filepath.Clean(path)
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	rest := ""
	for dir := path; ; dir = filepath.Dir(dir) {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(resolved, rest)
		}
		if parent := filepath.Dir(dir); parent == dir {
			return path
		}
		rest = filepath.Join(filepath.Base(dir), rest)
	}
}

// isWithin reports whether path is inside dir.
func isWithin(path, dir string) bool {
	return strings.HasPrefix(path, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}
