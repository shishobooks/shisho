// Package spreads finds the pages of a CBZ or PDF File that hold two printed
// pages side by side, as a manga's two-page spread stored as one image, so a
// table of contents page's Printed pages can be counted across them.
package spreads

import (
	"context"
	"fmt"
	"sync"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/cbz"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/pdf"
	"github.com/shishobooks/shisho/pkg/tocpage"
)

// capacity is how many Files' spreads a Finder keeps. Reading a CBZ's page
// sizes off a hard disk can take seconds, and a table of contents page is
// read a page or two at a time, so the answer is kept for the Files in use.
const capacity = 64

// Finder finds a File's spreads and keeps the answer for recent Files.
type Finder struct {
	mu      sync.Mutex
	entries map[int]entry
	// order holds the File ids in entries, oldest first.
	order []int
}

type entry struct {
	// version is what the answer was read from; a File that changed since
	// is read again.
	version string
	spreads []int
}

// NewFinder returns a Finder with nothing kept.
func NewFinder() *Finder {
	return &Finder{entries: map[int]entry{}}
}

// Find returns the 0-indexed pages of a CBZ or PDF File that are spreads.
func (f *Finder) Find(ctx context.Context, file *models.File) ([]int, error) {
	version := fmt.Sprintf("%s|%d|%d", file.Filepath, file.FilesizeBytes, file.UpdatedAt.UnixNano())
	f.mu.Lock()
	kept, ok := f.entries[file.ID]
	f.mu.Unlock()
	if ok && kept.version == version {
		return kept.spreads, nil
	}

	sizes, err := pageSizes(ctx, file)
	if err != nil {
		return nil, err
	}
	spreads := tocpage.Spreads(sizes)

	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.entries[file.ID]; !ok {
		f.order = append(f.order, file.ID)
	}
	f.entries[file.ID] = entry{version: version, spreads: spreads}
	for len(f.order) > capacity {
		delete(f.entries, f.order[0])
		f.order = f.order[1:]
	}
	return spreads, nil
}

func pageSizes(ctx context.Context, file *models.File) ([]tocpage.Size, error) {
	switch file.FileType {
	case models.FileTypeCBZ:
		points, err := cbz.PageSizes(ctx, file.Filepath)
		if err != nil {
			return nil, err
		}
		sizes := make([]tocpage.Size, len(points))
		for i, p := range points {
			sizes[i] = tocpage.Size{Width: float64(p.X), Height: float64(p.Y)}
		}
		return sizes, nil
	case models.FileTypePDF:
		pages, err := pdf.PageSizes(file.Filepath)
		if err != nil {
			return nil, err
		}
		sizes := make([]tocpage.Size, len(pages))
		for i, p := range pages {
			sizes[i] = tocpage.Size{Width: p.Width, Height: p.Height}
		}
		return sizes, nil
	}
	return nil, errors.Errorf("a %s file has no page sizes", file.FileType)
}
