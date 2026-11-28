package shishoapp

import (
	"archive/zip"
	"context"
	"time"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/cbz"
	"github.com/shishobooks/shisho/pkg/models"
)

// pageLists gives a feed page's CBZs their pages. The archives are read
// once the page's read-only transaction is done: opening one can take tens
// of milliseconds on a slow disk, and the server has one database
// connection, so reading a library of comics inside the transaction would
// hold up every other request.
type pageLists struct {
	// without leaves every CBZ's pages out, for an app that asks for them
	// when it downloads the File.
	without bool
	// unread is where each CBZ whose archive fill reads is, by File id.
	unread map[int]string
	open   func(path string) (*zip.ReadCloser, error)
}

// newPageLists reads archives with open, or none when without.
func newPageLists(open func(path string) (*zip.ReadCloser, error), without bool) *pageLists {
	return &pageLists{without: without, unread: map[int]string{}, open: open}
}

// later notes a CBZ for fill to read its pages into, unless the app asked
// for none, and returns none for now.
func (p *pageLists) later(file *models.File) []string {
	if file.FileType == models.FileTypeCBZ && !p.without {
		p.unread[file.ID] = file.Filepath
	}
	return []string{}
}

// fill reads the archives of entries' CBZs, in the order their Books are
// sent, and gives each File its pages. Once reading outlasts deadline it
// stops before the next Book with one to read, so a page ends early with
// every Book in it whole, and returns how many of entries are. The first
// Book is always read, so a page is never empty.
func (p *pageLists) fill(ctx context.Context, entries []FeedEntry, deadline time.Time) (int, error) {
	for i := range entries {
		book := entries[i].Book
		if book == nil {
			continue
		}
		for j := range book.Files {
			path, ok := p.unread[book.Files[j].ID]
			if !ok {
				continue
			}
			if err := ctx.Err(); err != nil {
				return 0, errors.WithStack(err)
			}
			if i > 0 && time.Now().After(deadline) {
				return i, nil
			}
			pages, err := readCBZPages(p.open, path)
			if err != nil {
				// The Book goes out without them; the app gets them when the
				// File next changes.
				logger.FromContext(ctx).Warn("CBZ pages not read for the Shisho app", logger.Data{"file_id": book.Files[j].ID, "error": err.Error()})
				continue
			}
			book.Files[j].Pages = pages
		}
	}
	return len(entries), nil
}

// readCBZPages reads a CBZ's pages, in the server's order (ADR 0025), from
// the archive at path.
func readCBZPages(open func(path string) (*zip.ReadCloser, error), path string) ([]string, error) {
	archive, err := open(path)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	defer archive.Close()
	pages := []string{}
	for _, page := range cbz.PageImages(&archive.Reader) {
		pages = append(pages, page.Name)
	}
	return pages, nil
}
