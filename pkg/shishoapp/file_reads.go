package shishoapp

import (
	"archive/zip"
	"context"
	"time"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/cbz"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reflowable"
)

// fileReads are the reads of Files on disk a feed page needs: each CBZ's
// pages, and a CFI for each Reading Position another reader wrote. They're
// done once the page's read-only transaction is: opening a File can take
// tens of milliseconds on a slow disk, and the server has one database
// connection, so reading a library's Files inside the transaction would
// hold up every other request.
type fileReads struct {
	// withoutPages leaves every CBZ's pages out, for an app that asks for
	// them when it downloads the File.
	withoutPages bool
	// unreadPages is where each CBZ whose archive fill reads is, by File id.
	unreadPages map[int]string
	// untranslated are the positions whose CFIs fill reads, by File id.
	untranslated map[int]untranslatedPosition
	open         func(path string) (*zip.ReadCloser, error)
}

// untranslatedPosition is a position in a form the app's reader can't go
// to, in the File at path of fileType.
type untranslatedPosition struct {
	path     string
	fileType string
	position *models.ReadingPosition
}

// newFileReads reads archives with open, and no CBZ's pages when
// withoutPages.
func newFileReads(open func(path string) (*zip.ReadCloser, error), withoutPages bool) *fileReads {
	return &fileReads{
		withoutPages: withoutPages, unreadPages: map[int]string{},
		untranslated: map[int]untranslatedPosition{}, open: open,
	}
}

// pagesLater notes a CBZ for fill to read its pages into, unless the app
// asked for none, and returns none for now.
func (r *fileReads) pagesLater(file *models.File) []string {
	if file.FileType == models.FileTypeCBZ && !r.withoutPages {
		r.unreadPages[file.ID] = file.Filepath
	}
	return []string{}
}

// translatable reports whether position's source wrote it in a form other
// than a CFI that fill can translate, as KOReader and Kobo do. The app's
// reader opens a position without a CFI at its percentage, which another
// reader measures differently, so it would open pages away from where that
// reader left off.
func translatable(position *models.ReadingPosition) bool {
	return position.XPointer != nil || position.KoboSpan != nil
}

// translateLater notes a translatable position, in the File at path of
// fileType, for fill to give a CFI.
func (r *fileReads) translateLater(position *models.ReadingPosition, path, fileType string) {
	r.untranslated[position.FileID] = untranslatedPosition{path: path, fileType: fileType, position: position}
}

// fill does the reads entries need, in the order they're sent. Once reading
// outlasts deadline it stops before the next entry with one to do, so a
// page ends early with every entry in it whole, and returns how many of
// entries are. The first entry is always read, so a page is never empty.
func (r *fileReads) fill(ctx context.Context, entries []FeedEntry, deadline time.Time) (int, error) {
	for i := range entries {
		var reads []func()
		if book := entries[i].Book; book != nil {
			for j := range book.Files {
				if path, ok := r.unreadPages[book.Files[j].ID]; ok {
					reads = append(reads, func() { r.readPages(ctx, &book.Files[j], path) })
				}
			}
		}
		if feedPosition := entries[i].ReadingPosition; feedPosition != nil {
			if untranslated, ok := r.untranslated[feedPosition.FileID]; ok {
				reads = append(reads, func() { translate(ctx, feedPosition, untranslated) })
			}
		}
		for _, read := range reads {
			if err := ctx.Err(); err != nil {
				return 0, errors.WithStack(err)
			}
			if i > 0 && time.Now().After(deadline) {
				return i, nil
			}
			read()
		}
	}
	return len(entries), nil
}

// readPages gives file the pages of the CBZ at path.
func (r *fileReads) readPages(ctx context.Context, file *FeedFile, path string) {
	pages, err := readCBZPages(r.open, path)
	if err != nil {
		// The Book goes out without them; the app gets them when the File
		// next changes.
		logger.FromContext(ctx).Warn("CBZ pages not read for the Shisho app", logger.Data{"file_id": file.ID, "error": err.Error()})
		return
	}
	file.Pages = pages
}

// translate gives feedPosition the CFI of untranslated in the File's own
// copy, which the app downloads, as the web reader gets it.
func translate(ctx context.Context, feedPosition *FeedReadingPosition, untranslated untranslatedPosition) {
	locator, err := reflowable.Translate(ctx, untranslated.path, untranslated.fileType, untranslated.position,
		untranslated.fileType, reflowable.FormCFI)
	if errors.Is(err, reflowable.ErrNotTranslatable) {
		return
	}
	if err != nil {
		// The position goes out without one, and the app opens it at its
		// percentage.
		logger.FromContext(ctx).Warn("reading position not translated for the Shisho app", logger.Data{
			"file_id": feedPosition.FileID, "error": err.Error(),
		})
		return
	}
	feedPosition.CFI = locator.CFI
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
