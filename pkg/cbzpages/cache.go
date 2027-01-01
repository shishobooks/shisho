package cbzpages

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/cbz"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/lrufiles"
)

// maxImageSize is the maximum size for a single page image (100 MB).
// This prevents decompression bombs from consuming excessive memory.
const maxImageSize = 100 * 1024 * 1024

// Cache manages extracted CBZ page images.
type Cache struct {
	dir string
	lru *lrufiles.Index

	// openEntry opens a page inside the archive. Tests replace it to pause an
	// extraction midway.
	openEntry func(*zip.File) (io.ReadCloser, error)
}

// NewCache creates a new Cache with the given directory.
func NewCache(dir string) *Cache {
	return &Cache{
		dir:       dir,
		lru:       lrufiles.New(filepath.Join(dir, "cbz")),
		openEntry: func(f *zip.File) (io.ReadCloser, error) { return f.Open() },
	}
}

// ErrPageOutOfRange is returned by GetPage for a page the CBZ does not have.
var ErrPageOutOfRange = errors.New("page out of range")

// GetPage returns the path to a cached page image, extracting if necessary.
// pageNum is 0-indexed.
func (c *Cache) GetPage(cbzPath string, fileID int, pageNum int) (cachedPath string, mimeType string, err error) {
	// Check if page is already cached
	cacheDir := c.pageDir(fileID)
	pattern := filepath.Join(cacheDir, pageFileName(pageNum, ".*"))
	matches, _ := filepath.Glob(pattern)
	if len(matches) > 0 && c.lru.Used(matches[0]) {
		return matches[0], mimeTypeFromPath(matches[0]), nil
	}

	// Extract the page from the CBZ
	return c.extractPage(cbzPath, fileID, pageNum)
}

// extractPage extracts a single page from a CBZ file and caches it.
func (c *Cache) extractPage(cbzPath string, fileID int, pageNum int) (cachedPath string, mimeType string, err error) {
	f, err := os.Open(cbzPath)
	if err != nil {
		return "", "", errors.WithStack(err)
	}
	defer f.Close()

	stats, err := f.Stat()
	if err != nil {
		return "", "", errors.WithStack(err)
	}

	zipReader, err := zip.NewReader(f, stats.Size())
	if err != nil {
		return "", "", errors.WithStack(err)
	}

	targetFile, err := pageEntry(zipReader, pageNum)
	if err != nil {
		return "", "", err
	}

	// Create cache directory
	cacheDir := c.pageDir(fileID)
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		return "", "", errors.WithStack(err)
	}

	// Extract the page
	ext := strings.ToLower(filepath.Ext(targetFile.Name))
	cachedPath = filepath.Join(cacheDir, pageFileName(pageNum, ext))

	r, err := c.openEntry(targetFile)
	if err != nil {
		return "", "", errors.WithStack(err)
	}
	defer r.Close()

	// Write to a temporary name that GetPage's glob cannot match, then rename
	// it into place. A concurrent request either misses and extracts its own
	// copy or finds the complete page; it never reads a partial one.
	outFile, err := fileutils.CreateTemp(cacheDir, tempPagePattern(pageNum), 0644)
	if err != nil {
		return "", "", errors.WithStack(err)
	}
	tmpPath := outFile.Name()
	defer os.Remove(tmpPath) // no-op once renamed

	// Use LimitReader to prevent decompression bombs
	if _, err := io.Copy(outFile, io.LimitReader(r, maxImageSize)); err != nil {
		outFile.Close()
		return "", "", errors.WithStack(err)
	}
	if err := outFile.Close(); err != nil {
		return "", "", errors.WithStack(err)
	}
	if err := os.Rename(tmpPath, cachedPath); err != nil {
		return "", "", errors.WithStack(err)
	}
	c.lru.Added(cachedPath)

	return cachedPath, mimeTypeFromPath(cachedPath), nil
}

// pageEntry is page pageNum of a CBZ, 0-indexed.
func pageEntry(zipReader *zip.Reader, pageNum int) (*zip.File, error) {
	imageFiles := cbz.PageImages(zipReader)
	if pageNum < 0 || pageNum >= len(imageFiles) {
		return nil, errors.Wrapf(ErrPageOutOfRange, "page %d (0-%d)", pageNum, len(imageFiles)-1)
	}
	return imageFiles[pageNum], nil
}

// ReadPage reads page pageNum of the CBZ at cbzPath, 0-indexed, into memory
// with its mime type, without caching it, for a file no File is made of yet,
// as one held for an Upload.
func ReadPage(cbzPath string, pageNum int) ([]byte, string, error) {
	zipReader, err := zip.OpenReader(cbzPath)
	if err != nil {
		return nil, "", errors.WithStack(err)
	}
	defer zipReader.Close()
	targetFile, err := pageEntry(&zipReader.Reader, pageNum)
	if err != nil {
		return nil, "", err
	}
	r, err := targetFile.Open()
	if err != nil {
		return nil, "", errors.WithStack(err)
	}
	defer r.Close()
	// Limited, as extracted pages are, against decompression bombs.
	data, err := io.ReadAll(io.LimitReader(r, maxImageSize))
	if err != nil {
		return nil, "", errors.WithStack(err)
	}
	return data, mimeTypeFromPath(targetFile.Name), nil
}

// pageFileName names a cached page. It carries CBZPageKey, so GetPage never
// finds a page cached under a previous key; Invalidate and Clear still remove
// those files.
func pageFileName(pageNum int, ext string) string {
	return fmt.Sprintf("page_%d_v%s%s", pageNum, CBZPageKey, ext)
}

// tempPagePattern is the fileutils.CreateTemp pattern for a page being extracted. It
// must never match the pageFileName glob that GetPage treats as a cache hit.
func tempPagePattern(pageNum int) string {
	return fmt.Sprintf(".extracting-page_%d-*", pageNum)
}

// pageDir returns the cache directory for a file's pages.
func (c *Cache) pageDir(fileID int) string {
	return filepath.Join(c.dir, "cbz", strconv.Itoa(fileID))
}

// Invalidate removes all cached pages for a file.
func (c *Cache) Invalidate(fileID int) error {
	if err := os.RemoveAll(c.pageDir(fileID)); err != nil {
		return errors.WithStack(err)
	}
	c.lru.Forget(c.pageDir(fileID))
	return nil
}

// SetMaxBytes changes the disk budget, lrufiles.Unlimited for none, and
// evicts the least recently used pages down to it now.
func (c *Cache) SetMaxBytes(maxBytes int64) error {
	return c.lru.SetMaxBytes(maxBytes)
}

// rootDir returns the directory this cache owns.
func (c *Cache) rootDir() string {
	return filepath.Join(c.dir, "cbz")
}

// SizeBytes returns the total bytes and file count under the cache root.
// A missing root is treated as empty.
func (c *Cache) SizeBytes() (int64, int, error) {
	var totalBytes int64
	var totalCount int

	root := c.rootDir()
	err := filepath.Walk(root, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if info.IsDir() {
			return nil
		}
		totalBytes += info.Size()
		totalCount++
		return nil
	})
	if err != nil {
		return 0, 0, errors.Wrap(err, "failed to walk cache")
	}
	return totalBytes, totalCount, nil
}

// Clear removes the cache root directory entirely. Safe when missing.
//
// A concurrent GetPage call may race the removal and fail with ENOENT as its
// MkdirAll/CreateTemp/Rename sequence hits the deleted tree; the next attempt recreates
// the directory and succeeds. Acceptable for admin-initiated clears; callers
// should not assume Clear is transparent to in-flight readers.
func (c *Cache) Clear() error {
	if err := os.RemoveAll(c.rootDir()); err != nil {
		return errors.Wrap(err, "failed to clear cache")
	}
	c.lru.Reset()
	return nil
}

// mimeTypeFromPath returns the MIME type based on file extension.
func mimeTypeFromPath(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}
