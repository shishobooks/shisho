package testutils

import (
	"archive/zip"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/internal/mobigen"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
)

// pageSpec is the pages a CBZ written for withFileOnDisk has.
type pageSpec struct {
	count, width, height int
	// images replace solid pages, by 0-indexed page.
	images map[int][]byte
}

// epubSpec is the kind of EPUB written for withFileOnDisk.
type epubSpec struct {
	paragraphs       int
	toc              bool
	sections         bool
	fixedLayout, rtl bool
	fixedPages       int
}

// writeFileOnDisk writes a small valid file of fileType for withFileOnDisk
// and returns its path without the extension, as books store it. Only the
// types the E2E tests open have a writer.
func writeFileOnDisk(root, fileType, title string, pages pageSpec, epub epubSpec) (string, error) {
	var write func(path, title string) error
	switch fileType {
	case models.FileTypeEPUB:
		write = func(path, title string) error {
			if epub.fixedLayout {
				pageCount := epub.fixedPages
				if pageCount == 0 {
					pageCount = defaultFixedLayoutPages
				}
				return writeFixedLayoutEPUB(path, title, pageCount, epub.rtl)
			}
			if epub.sections {
				return writeSectionsEPUB(path, title)
			}
			return writeMinimalEPUB(path, title, epub.paragraphs, epub.toc)
		}
	case models.FileTypeMOBI:
		write = writeMinimalMOBI
	case models.FileTypeCBZ:
		write = func(path, _ string) error { return writeMinimalCBZ(path, pages) }
	default:
		return "", errcodes.ValidationError("withFileOnDisk requires fileType epub, mobi, or cbz")
	}
	base, err := tempFilePath(root, title)
	if err != nil {
		return "", err
	}
	if err := write(base+"."+fileType, title); err != nil {
		return "", err
	}
	return base, nil
}

// writeMinimalMOBI writes a MOBI6 file with a title and one short chapter.
// foliate cannot open the KF8 files mobigen builds (they have no skeleton
// index), so this stays MOBI6.
func writeMinimalMOBI(path, title string) error {
	b, err := mobigen.Build(mobigen.Options{Kind: mobigen.KindMOBI6, Title: title})
	if err != nil {
		return errors.WithStack(err)
	}
	return errors.WithStack(os.WriteFile(path, b, 0o644)) //nolint:gosec // test-mode fixture, read by the server
}

var pageShades = []uint8{80, 120, 160, 200}

// writeMinimalCBZ writes a CBZ of solid PNG pages, each a different shade so
// a screenshot shows where one page ends, except the pages given as images.
func writeMinimalCBZ(path string, pages pageSpec) (err error) {
	out, err := os.Create(path) //nolint:gosec // test-mode fixture, read by the server
	if err != nil {
		return errors.WithStack(err)
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = errors.WithStack(cerr)
		}
	}()
	archive := zip.NewWriter(out)
	for i := range pages.count {
		w, err := archive.Create(fmt.Sprintf("page%03d.png", i+1))
		if err != nil {
			return errors.WithStack(err)
		}
		if given, ok := pages.images[i]; ok {
			if _, err := w.Write(given); err != nil {
				return errors.WithStack(err)
			}
			continue
		}
		img := image.NewGray(image.Rect(0, 0, pages.width, pages.height))
		shade := pageShades[i%len(pageShades)]
		for p := range img.Pix {
			img.Pix[p] = shade
		}
		if err := png.Encode(w, img); err != nil {
			return errors.WithStack(err)
		}
	}
	return errors.WithStack(archive.Close())
}

// tempFilePath returns the path, without extension, for a new file in a fresh
// directory under root. Path separators in the title are replaced so the file
// lands in that directory.
func tempFilePath(root, title string) (string, error) {
	if root == "" {
		return "", errors.New("no directory configured for withFileOnDisk")
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", errors.WithStack(err)
	}
	dir, err := os.MkdirTemp(root, "book-")
	if err != nil {
		return "", errors.WithStack(err)
	}
	name := strings.NewReplacer("/", "_", string(filepath.Separator), "_").Replace(title)
	return filepath.Join(dir, name), nil
}

type createMediaFolderBook struct {
	Title string `json:"title" validate:"required"`
	// cbr writes a file that only begins as a RAR does, which is all
	// detection and a scan without the CBR Converter look at.
	FileType string `json:"fileType" validate:"required,oneof=epub mobi cbz cbr"`
}

type createMediaFolderRequest struct {
	Books []createMediaFolderBook `json:"books" validate:"required,min=1,dive"`
}

type createMediaFolderResponse struct {
	Path string `json:"path"`
}

// createMediaFolder writes a fresh folder of small valid books, all side by
// side as a messy download folder would hold them, for a test to point a
// library at. DELETE /test/ereader removes it with the other files.
func (h *handler) createMediaFolder(c echo.Context) error {
	var req createMediaFolderRequest
	if err := c.Bind(&req); err != nil {
		return errors.WithStack(err)
	}
	if h.fileRoot == "" {
		return errors.New("no directory configured for test files")
	}
	if err := os.MkdirAll(h.fileRoot, 0o755); err != nil {
		return errors.WithStack(err)
	}
	dir, err := os.MkdirTemp(h.fileRoot, "media-")
	if err != nil {
		return errors.WithStack(err)
	}
	for _, book := range req.Books {
		name := strings.NewReplacer("/", "_", string(filepath.Separator), "_").Replace(book.Title)
		path := filepath.Join(dir, name+"."+book.FileType)
		var err error
		switch book.FileType {
		case models.FileTypeEPUB:
			err = writeMinimalEPUB(path, book.Title, 0, false)
		case models.FileTypeMOBI:
			err = writeMinimalMOBI(path, book.Title)
		case models.FileTypeCBZ:
			err = writeMinimalCBZ(path, pageSpec{count: 3, width: 600, height: 900})
		case "cbr":
			err = os.WriteFile(path, []byte("Rar!\x1a\x07\x01\x00"), 0o644) //nolint:gosec // test-mode fixture, read by the server
		default:
			return errcodes.ValidationError("fileType must be epub, mobi, cbz, or cbr")
		}
		if err != nil {
			return err
		}
	}
	return errors.WithStack(c.JSON(http.StatusCreated, createMediaFolderResponse{Path: dir}))
}
