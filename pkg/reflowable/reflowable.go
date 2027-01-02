package reflowable

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/kepub"
	"github.com/shishobooks/shisho/pkg/models"
	"golang.org/x/sync/singleflight"
)

// ErrNotFound is returned for a position that names nothing in the book: a
// spine item it doesn't have, or a form it can't read.
var ErrNotFound = errors.New("position not found in the book")

// Book is one copy of a reflowable File, its content documents as Shisho
// delivers that copy, which is how its reader sees them.
//
// Copies of a File hold the same text, since Kobo's markup only wraps it, so
// a Place's offset means the same in each.
type Book struct {
	items []*item
	// spineSteps is the CFI path to the OPF's spine, and itemSteps each
	// itemref's step within it.
	spineSteps string
	itemSteps  []string
	// opf is the package document, for resolving a CFI's spine steps.
	opf *node
	// itemrefs are the spine's itemrefs, in order.
	itemrefs []*node

	fingerprintOnce sync.Once
	fingerprint     string
	collapsedOnce   sync.Once
	collapsed       []collapsed
}

// item is one spine item.
type item struct {
	// path is the content document's path in the archive.
	path string
	html *node
	body *node
}

func (it *item) length() int {
	if it.body == nil {
		return 0
	}
	return it.body.end
}

// Place is a position in a Book: a spine item, and how far through its text,
// as an offset in code points and as a fraction of the item's text, and,
// when it's at an image, which image there.
//
// An Exact place is where a position resolved to. An estimated place is only
// as precise as its fraction, which other copies and other forms read.
type Place struct {
	// Spine is the 0-based index of the spine item.
	Spine int `json:"spine"`
	// Offset is how many code points of the item's text come before the
	// place.
	Offset int `json:"offset"`
	// Fraction is how far through the item's text the place is, from 0 to 1.
	Fraction float64 `json:"fraction"`
	// Element is set for a place at an image, or another element the
	// browser draws with no text of its own: which of those at Offset it
	// is, from 1. A reader on a page that starts with an image names the
	// image, and Offset alone is the text after it, a page on. Forms that
	// can't name an element, and estimates, place it at that text.
	Element int  `json:"element,omitempty"`
	Exact   bool `json:"exact"`
}

// Estimate is p as a spine item and a fraction through its text, which
// every form can be made from, in any copy.
func (p Place) Estimate() Place {
	return Place{Spine: p.Spine, Offset: -1, Fraction: p.Fraction}
}

// markup is what a copy of a File does to the Kobo markup in its content
// documents, as pkg/filegen delivers the copy. Each is done by pkg/kepub's own
// code, never a model of it here, so a Book can't drift from what its reader
// reads (TestCopiesMatchWhatShishoDelivers).
type markup int

const (
	// keepMarkup is a File delivered as its own File Type: its content
	// documents as they are, with whatever markup they carry.
	keepMarkup markup = iota
	// addMarkup is an EPUB delivered as a KePub: pkg/kepub's conversion adds
	// the markup each document lacks.
	addMarkup
	// stripMarkup is a KePub delivered as an EPUB: pkg/kepub's Strip removes
	// it.
	stripMarkup
)

// copyMarkup is what the copy of a File of fileType delivered as copyType
// does to its markup. It returns ErrNotTranslatable for a pair that isn't
// two of EPUB and KePub.
func copyMarkup(fileType, copyType string) (markup, error) {
	switch {
	case !translatable(fileType) || !translatable(copyType):
		return 0, ErrNotTranslatable
	case fileType == copyType:
		return keepMarkup, nil
	case copyType == models.FileTypeKePub:
		return addMarkup, nil
	default:
		return stripMarkup, nil
	}
}

// Open reads the copy of the EPUB or KePub File at path, of fileType, that is
// delivered as copyType: a KOReader's copy, a Kobo's, or, as the web reader
// and the Shisho app read it, the File's own. A Book is never changed once
// read, so the few read most recently are kept for the next pull or reader
// opening the same file, until its size or modification time changes.
func Open(ctx context.Context, path, fileType, copyType string) (*Book, error) {
	m, err := copyMarkup(fileType, copyType)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	key := cacheKey{path: path, size: info.Size(), modified: info.ModTime(), markup: m}
	if book := books.get(key); book != nil {
		return book, nil
	}
	// Requests opening one book at once, as a reader's opening does, share
	// one read, which finishes for the others when one of them is canceled.
	// A canceled request stops waiting for it.
	if err := ctx.Err(); err != nil {
		return nil, errors.WithStack(err)
	}
	shared := reads.DoChan(fmt.Sprintf("%v", key), func() (any, error) {
		if book := books.get(key); book != nil {
			return book, nil
		}
		archive, err := zip.OpenReader(path)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		defer archive.Close()
		book, err := read(context.WithoutCancel(ctx), &archive.Reader, m)
		if err != nil {
			return nil, err
		}
		books.put(key, book)
		return book, nil
	})
	select {
	case <-ctx.Done():
		return nil, errors.WithStack(ctx.Err())
	case result := <-shared:
		if result.Err != nil {
			return nil, result.Err
		}
		return result.Val.(*Book), nil
	}
}

// reads are the Books being read now.
var reads singleflight.Group

func read(ctx context.Context, archive *zip.Reader, m markup) (*Book, error) {
	files := map[string]*zip.File{}
	for _, f := range archive.File {
		files[f.Name] = f
	}
	raw := func(name string) ([]byte, error) {
		f, ok := files[name]
		if !ok {
			return nil, errors.Errorf("%s is missing", name)
		}
		r, err := f.Open()
		if err != nil {
			return nil, errors.WithStack(err)
		}
		defer r.Close()
		data, err := io.ReadAll(r)
		return data, errors.WithStack(err)
	}
	entry := func(name string) (*node, error) {
		data, err := raw(name)
		if err != nil {
			return nil, err
		}
		return parse(data)
	}
	content, err := copyContent(ctx, archive, m, raw)
	if err != nil {
		return nil, err
	}

	container, err := entry("META-INF/container.xml")
	if err != nil {
		return nil, err
	}
	rootfile := container.find(func(n *node) bool { return n.name == "rootfile" })
	if rootfile == nil || rootfile.attrs["full-path"] == "" {
		return nil, errors.New("container.xml names no package document")
	}
	opfPath := rootfile.attrs["full-path"]
	opfRoot, err := entry(opfPath)
	if err != nil {
		return nil, err
	}
	pkg := opfRoot.find(func(n *node) bool { return n.name == "package" })
	if pkg == nil {
		return nil, errors.New("the package document has no package")
	}
	spine := pkg.find(func(n *node) bool { return n.name == "spine" })
	if spine == nil {
		return nil, errors.New("the package document has no spine")
	}
	hrefs := map[string]string{}
	if manifest := pkg.find(func(n *node) bool { return n.name == "manifest" }); manifest != nil {
		for _, it := range manifest.elements() {
			hrefs[it.attrs["id"]] = it.attrs["href"]
		}
	}

	b := &Book{opf: pkg, spineSteps: elementStep(spine)}
	for _, itemref := range spine.elements() {
		if itemref.name != "itemref" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, errors.WithStack(err)
		}
		b.itemrefs = append(b.itemrefs, itemref)
		b.itemSteps = append(b.itemSteps, elementStep(itemref))
		href := hrefs[itemref.attrs["idref"]]
		if unescaped, err := url.PathUnescape(href); err == nil {
			href = unescaped
		}
		it := &item{path: path.Join(path.Dir(opfPath), strings.SplitN(href, "#", 2)[0])}
		b.items = append(b.items, it)
		// A spine item that's missing or can't be read, such as one whose
		// zip entry is damaged, still counts, as crengine and foliate count
		// it; it just has no text, and the rest of the book still reads.
		if files[it.path] == nil {
			continue
		}
		data, err := content(it.path)
		if err != nil {
			continue
		}
		doc, err := parse(data)
		if err != nil {
			continue
		}
		it.html, it.body = documentParts(doc)
	}
	for _, it := range b.items {
		if it.body != nil {
			measure(it.body, 0)
		}
	}
	return b, nil
}

func documentParts(doc *node) (htmlEl, body *node) {
	htmlEl = doc.find(func(n *node) bool { return n.name == "html" })
	if htmlEl == nil {
		return nil, nil
	}
	return htmlEl, htmlEl.find(func(n *node) bool { return n.name == "body" })
}

// copyContent returns what reads a content document as the copy m names
// holds it, given raw, which reads it as the File holds it.
func copyContent(ctx context.Context, archive *zip.Reader, m markup, raw func(string) ([]byte, error)) (func(string) ([]byte, error), error) {
	switch m {
	case addMarkup:
		// Which documents a conversion transforms is the manifest's say.
		converted, err := kepub.PrepareConvert(zipEntries(archive))
		if err != nil {
			return nil, err
		}
		return converted.Document, nil
	case stripMarkup:
		// Stripping a document needs the whole book: which of its spans
		// links elsewhere go to, whose ids move to what's left.
		strip, err := kepub.PrepareStrip(ctx, zipEntries(archive))
		if err != nil {
			return nil, err
		}
		return strip.Document, nil
	case keepMarkup:
	}
	return raw, nil
}

// zipEntries is archive's entries, as pkg/kepub reads a book.
func zipEntries(archive *zip.Reader) []kepub.Entry {
	entries := make([]kepub.Entry, 0, len(archive.File))
	for _, f := range archive.File {
		entries = append(entries, kepub.Entry{Name: f.Name, File: f})
	}
	return entries
}

// place makes the Place at offset in spine item i.
func (b *Book) place(i, offset int, exact bool) Place {
	length := b.items[i].length()
	offset = max(0, min(offset, length))
	fraction := 0.0
	if length > 0 {
		fraction = float64(offset) / float64(length)
	}
	return Place{Spine: i, Offset: offset, Fraction: fraction, Exact: exact}
}

// atElement places el, where a reader's path ends, at the first thing drawn
// from el on. A reader on a page that starts with an image, or with an
// element that leads with one, names that element, so the place is at the
// image. Otherwise it's el's start, in the text.
func (b *Book) atElement(i int, el *node) Place {
	it := b.items[i]
	if it.body == nil {
		return b.place(i, el.start, true)
	}
	// A path into an svg, or an object's fallback, is at the element drawn.
	el = outermostReplaced(el)
	if first := firstDrawn(it.body, el); first != nil && first.isReplaced() {
		p := b.place(i, first.start, true)
		p.Element = slices.Index(it.body.replacedAt(first.start), first) + 1
		return p
	}
	return b.place(i, el.start, true)
}

// element returns the replaced element exact place p is at in it, whose
// offset resolve gave, or nil for a place in text.
func element(it *item, offset int, p Place) *node {
	if !p.Exact || p.Element <= 0 || it.body == nil {
		return nil
	}
	if at := it.body.replacedAt(offset); p.Element <= len(at) {
		return at[p.Element-1]
	}
	return nil
}

// resolve returns p's spine item and offset in b: the offset an exact place
// holds, or the one its fraction estimates. It returns nil for a spine item b
// doesn't have.
func (b *Book) resolve(p Place) (*item, int) {
	if p.Spine < 0 || p.Spine >= len(b.items) {
		return nil, 0
	}
	it := b.items[p.Spine]
	length := it.length()
	if !p.Exact || p.Offset < 0 {
		return it, int(math.Round(p.Fraction * float64(length)))
	}
	return it, min(p.Offset, length)
}

// TextLengths is how much text each spine item's content document holds,
// in code points, by its path in the archive. Shisho's readers measure how
// far through the book a place is by it, as AtPercentage does, so their
// percentages line up with each other's and nearly with KOReader's.
func (b *Book) TextLengths() map[string]int {
	lengths := map[string]int{}
	for _, it := range b.items {
		lengths[it.path] = it.length()
	}
	return lengths
}

// AtPercentage estimates the place percentage of the way through the book's
// text.
func (b *Book) AtPercentage(percentage float64) Place {
	total := 0
	for _, it := range b.items {
		total += it.length()
	}
	target := int(math.Round(max(0, min(1, percentage)) * float64(total)))
	last := 0
	for i, it := range b.items {
		if it.length() == 0 {
			continue
		}
		last = i
		if target < it.length() {
			p := b.place(i, target, false)
			return p
		}
		target -= it.length()
	}
	if len(b.items) == 0 {
		return Place{}
	}
	return b.place(last, b.items[last].length(), false)
}

// Locate places a stored position in b: exactly when its form resolves here,
// and otherwise by the estimate, falling back on how far through the book it
// is.
func (b *Book) Locate(locator models.ReadingLocator, percentage float64) Place {
	return b.locate(locator, nil, percentage)
}

// locatePosition places position in b as Locate does, using how far through
// its chapter it is, when its source said, to place a Kobo span.
func (b *Book) locatePosition(position *models.ReadingPosition) Place {
	return b.locate(position.ReadingLocator, position.ChapterPercentage, position.Percentage)
}

func (b *Book) locate(locator models.ReadingLocator, chapterFraction *float64, percentage float64) Place {
	var p Place
	var err error
	switch {
	case locator.CFI != nil:
		p, err = b.FromCFI(*locator.CFI)
	case locator.XPointer != nil:
		p, err = b.FromXPointer(*locator.XPointer)
	case locator.KoboSpan != nil:
		span, ok := ParseKoboSpan(*locator.KoboSpan)
		if !ok {
			return b.AtPercentage(percentage)
		}
		return b.LocateKoboSpan(span, chapterFraction, percentage)
	default:
		err = ErrNotFound
	}
	if err != nil {
		return b.AtPercentage(percentage)
	}
	return p
}

// textAt is up to n code points of text from p, with whitespace collapsed.
func (b *Book) textAt(p Place, n int) string {
	it, offset := b.resolve(p)
	if it == nil || it.body == nil {
		return ""
	}
	var out []rune
	space := false
	it.body.walk(func(t *node) {
		if !t.isText() || t.end <= offset {
			return
		}
		for _, r := range t.text[max(0, offset-t.start):] {
			if unicode.IsSpace(r) {
				space = true
				continue
			}
			if space && len(out) > 0 {
				out = append(out, ' ')
			}
			space = false
			out = append(out, r)
		}
	})
	if len(out) > n {
		out = out[:n]
	}
	return string(out)
}
