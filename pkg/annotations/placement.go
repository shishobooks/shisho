package annotations

import (
	"context"
	"net/url"
	"path"
	"strings"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reflowable"
)

// chapters returns fileID's chapters in reading order, each after its
// parent.
func (svc *Service) chapters(ctx context.Context, fileID int) ([]*models.Chapter, error) {
	var list []*models.Chapter
	err := svc.db.NewSelect().Model(&list).Where("ch.file_id = ?", fileID).Order("ch.sort_order ASC", "ch.id ASC").Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	var flat []*models.Chapter
	var walk func(level []*models.Chapter)
	walk = func(level []*models.Chapter) {
		for _, ch := range level {
			flat = append(flat, ch)
			walk(ch.Children)
		}
	}
	walk(models.ChapterTree(list))
	return flat, nil
}

// pageChapter is the title of the chapter page is in: the last one starting
// at or before it.
func (svc *Service) pageChapter(ctx context.Context, fileID, page int) (*string, error) {
	list, err := svc.chapters(ctx, fileID)
	if err != nil {
		return nil, err
	}
	var title *string
	best := -1
	for _, ch := range list {
		if ch.StartPage != nil && *ch.StartPage <= page && *ch.StartPage >= best {
			best, title = *ch.StartPage, &ch.Title
		}
	}
	return title, nil
}

// timeChapter is the title of the chapter playing seconds into a File
// whose chapters, in reading order, are list: the last one starting at or
// before it.
func timeChapter(list []*models.Chapter, seconds float64) *string {
	var title *string
	best := int64(-1)
	for _, ch := range list {
		if ch.StartTimestampMs == nil {
			continue
		}
		start := *ch.StartTimestampMs
		// In seconds, as the player compares them.
		if float64(start)/1000 <= seconds && start >= best {
			best, title = start, &ch.Title
		}
	}
	return title
}

// textChapter is the title of the chapter p is in, in book: the last one
// whose link lands at or before it. A chapter's link is a content document,
// relative to the table of contents, and maybe an element in it.
func (svc *Service) textChapter(ctx context.Context, fileID int, book *reflowable.Book, p reflowable.Place) (*string, error) {
	list, err := svc.chapters(ctx, fileID)
	if err != nil {
		return nil, err
	}
	var title *string
	bestSpine, bestOffset := -1, -1
	for _, ch := range list {
		if ch.Href == nil {
			continue
		}
		spine, offset, ok := chapterStart(book, *ch.Href)
		if !ok || spine > p.Spine || spine == p.Spine && offset > p.Offset {
			continue
		}
		if spine > bestSpine || spine == bestSpine && offset >= bestOffset {
			bestSpine, bestOffset, title = spine, offset, &ch.Title
		}
	}
	return title, nil
}

// chapterStart is where a chapter's link lands in book.
func chapterStart(book *reflowable.Book, href string) (spine, offset int, ok bool) {
	target, fragment, _ := strings.Cut(href, "#")
	if unescaped, err := url.PathUnescape(target); err == nil {
		target = unescaped
	}
	target = path.Clean(target)
	for strings.HasPrefix(target, "../") {
		target = strings.TrimPrefix(target, "../")
	}
	for i := range book.ItemCount() {
		item := book.ItemPath(i)
		if item != target && !strings.HasSuffix(item, "/"+target) {
			continue
		}
		if at, found := book.IDOffset(i, fragment); found {
			return i, at, true
		}
		return i, 0, true
	}
	return 0, 0, false
}

// copies are the Books of one File opened while placing its Annotations.
type copies struct {
	file  *File
	books map[string]*reflowable.Book
	// failed holds the copies that couldn't be opened.
	failed map[string]bool
}

func (c *copies) open(ctx context.Context, copyType string) *reflowable.Book {
	if book, ok := c.books[copyType]; ok {
		return book
	}
	if c.failed[copyType] {
		return nil
	}
	book, err := reflowable.Open(ctx, c.file.Filepath, c.file.FileType, copyType)
	if err != nil {
		logger.FromContext(ctx).Warn("annotations not placed: the File couldn't be read", logger.Data{
			"file_id": c.file.ID, "copy": copyType, "error": err.Error(),
		})
		c.failed[copyType] = true
		return nil
	}
	c.books[copyType] = book
	return book
}

// Respond places each of annotations in file's own copy, which the web
// reader opens, as a reader receives them (ADR 0042). A place is exact
// only in the content it was made in, as its copy's fingerprint shows. In
// content that changed, a passage is found again by its text and the text
// around it, only where that occurs once; a Highlight that isn't is listed
// as not found, and a Bookmark goes where its fraction of the File falls,
// as an estimate. An audiobook Bookmark is given the chapter playing at
// its time, from the File's chapters as they are now, so it follows a
// chapter edit. Nothing stored changes because of a placement.
func (svc *Service) Respond(ctx context.Context, file *File, annotations []*models.Annotation) ([]*AnnotationResponse, error) {
	c := &copies{file: file, books: map[string]*reflowable.Book{}, failed: map[string]bool{}}
	var chapters []*models.Chapter
	if models.IsAudiobookFileType(file.FileType) && len(annotations) > 0 {
		var err error
		if chapters, err = svc.chapters(ctx, file.ID); err != nil {
			return nil, err
		}
	}
	out := make([]*AnnotationResponse, 0, len(annotations))
	for _, a := range annotations {
		r := c.respond(ctx, a)
		if a.Seconds != nil && r.Chapter == nil {
			r.Chapter = timeChapter(chapters, *a.Seconds)
		}
		out = append(out, r)
	}
	return out, nil
}

// RespondOne is Respond for one Annotation.
func (svc *Service) RespondOne(ctx context.Context, file *File, annotation *models.Annotation) (*AnnotationResponse, error) {
	out, err := svc.Respond(ctx, file, []*models.Annotation{annotation})
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

func (c *copies) respond(ctx context.Context, a *models.Annotation) *AnnotationResponse {
	out := &AnnotationResponse{Annotation: *a}
	if a.Page != nil || a.Seconds != nil || !models.IsReflowableFileType(c.file.FileType) {
		return out
	}
	placed := func(cfi, placement string) *AnnotationResponse {
		out.CFI, out.Placement = &cfi, &placement
		return out
	}
	notFound := func() *AnnotationResponse {
		placement := PlacementNotFound
		out.Placement = &placement
		return out
	}
	if !translatable(c.file.FileType) {
		// The anchor waits for the translator, so the Annotation goes back
		// only to its source, as it sent it.
		if a.Locator == nil || a.Source != models.AnnotationSourceWeb {
			return notFound()
		}
		return placed(*a.Locator, PlacementExact)
	}
	target := c.open(ctx, c.file.FileType)
	if target == nil {
		if a.Locator != nil && a.LocatorCopy != nil && *a.LocatorCopy == c.file.FileType {
			return placed(*a.Locator, PlacementExact)
		}
		return notFound()
	}
	highlight := a.Kind == models.AnnotationKindHighlight
	if anchor, ok := anchorOf(a); ok && a.LocatorCopy != nil && a.LocatorFingerprint != nil {
		if made := c.open(ctx, *a.LocatorCopy); made != nil && made.Fingerprint() == *a.LocatorFingerprint {
			if !highlight {
				placement := PlacementExact
				if !anchor.Start.Exact {
					placement = PlacementEstimated
				}
				return placed(target.CFI(anchor.Start), placement)
			}
			if anchor.Exact() {
				return placed(target.CFIRange(anchor), PlacementExact)
			}
		}
	}
	if a.Text != nil {
		if found, ok := target.Find(*a.Text, value(a.TextBefore), value(a.TextAfter)); ok {
			if highlight {
				return placed(target.CFIRange(found), PlacementFound)
			}
			return placed(target.CFI(found.Start), PlacementFound)
		}
	}
	if highlight || a.Fraction == nil {
		return notFound()
	}
	return placed(target.CFI(target.AtPercentage(*a.Fraction)), PlacementEstimated)
}
