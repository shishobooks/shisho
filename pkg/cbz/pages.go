package cbz

import (
	"archive/zip"
	"path/filepath"
	"slices"
	"strings"

	"github.com/shishobooks/shisho/pkg/natsort"
)

// PageImages returns the archive's pages in reading order. Every stored page
// number (cover page, chapter start pages) is a 0-indexed position in this
// list, and every consumer that turns a page number into an archive entry (the
// reader's page cache, scan cover extraction, KePub conversion, the ComicInfo
// FrontCover index) must use it, or they disagree on which image is page N.
//
// Pages are the image entries in natural order: digit runs compare as numbers,
// so "page2" comes before "page10", and zero-padded names keep their byte
// order. macOS metadata is not a page: dot-files such as the "._page1.jpg"
// resource forks, and anything under "__MACOSX/".
//
// Changing which entries are pages, or their order, changes which image a
// stored page number names: bump cbzpages.CBZPageKey with it, so cached pages
// in the old order are not served.
func PageImages(zipReader *zip.Reader) []*zip.File {
	var pages []*zip.File
	for _, f := range zipReader.File {
		if IsPageImage(f.Name) {
			pages = append(pages, f)
		}
	}
	slices.SortStableFunc(pages, func(a, b *zip.File) int {
		return natsort.Compare(a.Name, b.Name)
	})
	return pages
}

// IsPageImage reports whether an archive entry name is a page image, using
// the same rules as PageImages.
func IsPageImage(name string) bool {
	if strings.HasPrefix(filepath.Base(name), ".") {
		return false
	}
	if slices.Contains(strings.Split(name, "/"), "__MACOSX") {
		return false
	}
	return HasImageExt(name)
}

// HasImageExt reports whether an archive entry name has a page image's
// extension, macOS metadata files included.
func HasImageExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp":
		return true
	}
	return false
}
