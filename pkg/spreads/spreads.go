// Package spreads finds the pages of a CBZ File that hold two printed pages
// side by side, as a manga's two-page spread stored as one image, so a table
// of contents page's Printed pages can be counted across them. A PDF's wide
// page is as likely a landscape page with one page number, so a PDF has
// none.
package spreads

import (
	"container/list"
	"context"
	"fmt"
	"os"
	"sync"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/cbz"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/tocpage"
)

// capacity is how many Files' spreads a Finder keeps. Reading a CBZ's page
// sizes off a hard disk can take seconds, and a table of contents page is
// read a page or two at a time, so the answer is kept for the Files in use.
const capacity = 64

// Finder finds a File's spreads and keeps the answer for the Files used
// most recently.
type Finder struct {
	mu      sync.Mutex
	entries map[int]*list.Element
	// recent holds an entry per File, most recently used first.
	recent *list.List
}

type entry struct {
	fileID int
	// version is the file on disk the answer was read from; a file that
	// changed since is read again.
	version string
	spreads []int
}

// NewFinder returns a Finder with nothing kept.
func NewFinder() *Finder {
	return &Finder{entries: map[int]*list.Element{}, recent: list.New()}
}

// Find returns the 0-indexed pages of a File that are spreads.
func (f *Finder) Find(ctx context.Context, file *models.File) ([]int, error) {
	if file.FileType != models.FileTypeCBZ {
		return nil, nil
	}
	info, err := os.Stat(file.Filepath)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	// The file on disk, not the File's row: saving chapters touches the row.
	version := fmt.Sprintf("%s|%d|%d", file.Filepath, info.Size(), info.ModTime().UnixNano())

	f.mu.Lock()
	if el, ok := f.entries[file.ID]; ok && el.Value.(*entry).version == version {
		f.recent.MoveToFront(el)
		spreads := el.Value.(*entry).spreads
		f.mu.Unlock()
		return spreads, nil
	}
	f.mu.Unlock()

	points, err := cbz.PageSizes(ctx, file.Filepath)
	if err != nil {
		return nil, err
	}
	sizes := make([]tocpage.Size, len(points))
	for i, p := range points {
		sizes[i] = tocpage.Size{Width: float64(p.X), Height: float64(p.Y)}
	}
	spreads := tocpage.Spreads(sizes)

	f.mu.Lock()
	defer f.mu.Unlock()
	if el, ok := f.entries[file.ID]; ok {
		f.recent.Remove(el)
	}
	f.entries[file.ID] = f.recent.PushFront(&entry{fileID: file.ID, version: version, spreads: spreads})
	for f.recent.Len() > capacity {
		oldest := f.recent.Back()
		f.recent.Remove(oldest)
		delete(f.entries, oldest.Value.(*entry).fileID)
	}
	return spreads, nil
}
