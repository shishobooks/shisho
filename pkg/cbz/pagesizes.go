package cbz

import (
	"archive/zip"
	"context"
	"image"
	_ "image/gif"  // Register GIF page sizes.
	_ "image/jpeg" // Register JPEG page sizes.
	_ "image/png"  // Register PNG page sizes.

	"github.com/pkg/errors"
	_ "golang.org/x/image/webp" // Register WebP page sizes.
)

// PageSizes returns each page's width and height in pixels, in PageImages
// order, read from the start of each image without decoding it. A page
// whose size can't be read, such as one in a format Go doesn't know, is
// zero.
func PageSizes(ctx context.Context, path string) ([]image.Point, error) {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	defer archive.Close()

	pages := PageImages(&archive.Reader)
	sizes := make([]image.Point, len(pages))
	for i, page := range pages {
		if err := ctx.Err(); err != nil {
			return nil, errors.WithStack(err)
		}
		sizes[i] = pageSize(page)
	}
	return sizes, nil
}

func pageSize(page *zip.File) image.Point {
	r, err := page.Open()
	if err != nil {
		return image.Point{}
	}
	defer r.Close()
	cfg, _, err := image.DecodeConfig(r)
	if err != nil {
		return image.Point{}
	}
	return image.Point{X: cfg.Width, Y: cfg.Height}
}
