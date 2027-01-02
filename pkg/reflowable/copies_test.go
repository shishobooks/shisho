package reflowable

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/shishobooks/shisho/pkg/filegen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An EPUB that already carries Kobo's markup, as one converted for a Kobo
// somewhere else, is delivered with it, so every reader's place in it is in
// the markup: the web reader's or the app's CFI goes to the XPointer
// KOReader has for the same text, and back.
func TestAnEPUBWithKoboMarkupKeepsIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	words := loadJSON[harnessWord](t, "handoff-xpointers.json")
	_, marked := buildFixture(t, "handoff")
	// The marked EPUB as its readers have it, its bytes as they are.
	readers, err := Open(ctx, marked, models.FileTypeEPUB, models.FileTypeEPUB)
	require.NoError(t, err)

	for _, word := range words["kepub"] {
		xpointer := word.XPointer
		place, err := readers.FromXPointer(xpointer)
		require.NoError(t, err, xpointer)

		locator, err := Translate(ctx, marked, models.FileTypeEPUB, &models.ReadingPosition{
			ReadingLocator: models.ReadingLocator{XPointer: &xpointer},
		}, models.FileTypeEPUB, FormCFI)
		require.NoError(t, err)
		require.NotNil(t, locator.CFI)
		assert.Equal(t, readers.CFI(place), *locator.CFI, xpointer)

		locator, err = Translate(ctx, marked, models.FileTypeEPUB, &models.ReadingPosition{
			ReadingLocator: models.ReadingLocator{CFI: locator.CFI},
		}, models.FileTypeEPUB, FormXPointer)
		require.NoError(t, err)
		require.NotNil(t, locator.XPointer)
		assert.Equal(t, xpointer, *locator.XPointer)
	}
}

// Kobo's markup in only part of a book, or only part of a document: spans
// with no wrappers, wrappers with no spans, spans around some of the text,
// a span that keeps an attribute of its own, and spans a link goes to.
var partlyMarked = []string{
	`<html xmlns="http://www.w3.org/1999/xhtml"><head><title>One</title></head><body>
<h1>One</h1>
<p>Plain text, with <em>no markup</em> at all.</p>
</body></html>`,
	`<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Two</title></head><body>
<h1><span class="koboSpan" id="kobo.1.1">Two</span></h1>
<p><span class="koboSpan" id="kobo.2.1">Spans, </span><span class="koboSpan" id="kobo.2.2">but no wrappers.</span></p>
</body></html>`,
	`<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Three</title></head><body><div id="book-columns"><div id="book-inner">
<h1>Three</h1>
<p>Wrappers, but no spans.</p>
</div></div></body></html>`,
	`<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Four</title></head><body><div id="book-columns"><div id="book-inner">
<h1><span class="koboSpan" id="kobo.1.1">Four</span></h1>
<p><span class="koboSpan" id="kobo.2.1">Spans around some of the text, </span>and not the rest.</p>
<p>A paragraph with none.</p>
<p><span class="koboSpan" id="kobo.4.1" style="color: red">A span with a style of its own.</span></p>
<p><a href="b.html#kobo.2.2">A link to a span</a> and <a href="#kobo.2.1">another</a>.</p>
</div></div></body></html>`,
}

// mislabelled is a book whose second spine item is XHTML that the manifest
// gives another media type, as some older books do. A KePub conversion
// leaves it as it is.
var mislabelled = []spineDoc{
	{mediaType: "application/xhtml+xml", content: partlyMarked[0]},
	{mediaType: "text/x-oeb1-document", content: `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Old</title></head><body>
<h1>An older document</h1>
<p>Its manifest item says it isn't XHTML.</p>
</body></html>`},
}

// spaced is a book whose manifest writes its attributes with spaces around
// the equals sign, which Shisho's delivered copies write without.
var spaced = []spineDoc{
	{content: partlyMarked[0], item: `<item id = 'a' href = 'a.html' media-type = 'application/xhtml+xml'/>`},
	{content: partlyMarked[2], item: `<item id = 'b' href = 'b.html' media-type = 'application/xhtml+xml'/>`},
}

// tangled is a book whose manifest an XML parser reads differently from the
// item tags as written: another attribute's value that reads like an href,
// a media type written with a character reference, and one with a prefix.
// Shisho's delivered copies write each plainly.
var tangled = []spineDoc{
	{content: partlyMarked[0], item: `<item xmlns:ex="urn:example" ex:note="unlike href = 'b.html'" id="a" href="a.html" media-type="application/xhtml+xml"/>`},
	{content: partlyMarked[1], item: `<item id="b" href="b.html" media-type="application/xhtml&#43;xml"/>`},
	{content: partlyMarked[2], item: `<item id="c" href="c.html" opf:media-type="application/xhtml+xml" xmlns:opf="http://www.idpf.org/2007/opf"/>`},
}

// Each copy of a File that Shisho delivers is modelled as Shisho writes it:
// a reader's place in the delivered file is a place in the model of that
// copy, opened from the File. The copies here come from filegen, so a change
// to how a copy is written that the model doesn't follow fails here.
func TestCopiesMatchWhatShishoDelivers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	partly := filepath.Join(dir, "partly.epub")
	require.NoError(t, os.WriteFile(partly, epubBytes(t, partlyMarked...), 0o644))
	older := filepath.Join(dir, "mislabelled.epub")
	require.NoError(t, os.WriteFile(older, epubOf(t, mislabelled...), 0o644))
	loose := filepath.Join(dir, "spaced.epub")
	require.NoError(t, os.WriteFile(loose, epubOf(t, spaced...), 0o644))
	knotted := filepath.Join(dir, "tangled.epub")
	require.NoError(t, os.WriteFile(knotted, epubOf(t, tangled...), 0o644))

	type source struct {
		name, path, fileType string
	}
	var sources []source
	for fixture := range fixtures {
		epubPath, kepubPath := buildFixture(t, fixture)
		sources = append(sources,
			source{fixture + " EPUB", epubPath, models.FileTypeEPUB},
			source{fixture + " EPUB with Kobo markup", kepubPath, models.FileTypeEPUB},
			source{fixture + " KePub", kepubPath, models.FileTypeKePub},
		)
	}
	sources = append(sources,
		source{"partly marked EPUB", partly, models.FileTypeEPUB},
		source{"partly marked KePub", partly, models.FileTypeKePub},
		source{"EPUB with a mislabelled document", older, models.FileTypeEPUB},
		source{"EPUB with a spaced manifest", loose, models.FileTypeEPUB},
		source{"KePub with a spaced manifest", loose, models.FileTypeKePub},
		source{"EPUB with a tangled manifest", knotted, models.FileTypeEPUB},
		source{"KePub with a tangled manifest", knotted, models.FileTypeKePub},
	)

	for _, src := range sources {
		for _, copyType := range []string{models.FileTypeEPUB, models.FileTypeKePub} {
			if !slices.Contains(models.ReachableFileTypes(src.fileType), copyType) {
				continue
			}
			t.Run(src.name+" as "+copyType, func(t *testing.T) {
				t.Parallel()
				gen, err := filegen.GeneratorFor(src.fileType, copyType)
				require.NoError(t, err)
				delivered := filepath.Join(t.TempDir(), "delivered."+copyType)
				require.NoError(t, gen.Generate(ctx, src.path, delivered,
					&models.Book{Title: "Book"}, &models.File{FileType: src.fileType}))

				written, err := Open(ctx, delivered, copyType, copyType)
				require.NoError(t, err)
				modelled, err := Open(ctx, src.path, src.fileType, copyType)
				require.NoError(t, err)
				assert.Equal(t, describe(written), describe(modelled))
			})
		}
	}
}

// describe writes out what of b a reader's place depends on: the spine's
// CFI steps, and each spine item's path and body, every element with its
// attributes and every text node.
func describe(b *Book) string {
	var out strings.Builder
	fmt.Fprintf(&out, "spine %s %v\n", b.spineSteps, b.itemSteps)
	var write func(n *node, depth int)
	write = func(n *node, depth int) {
		indent := strings.Repeat("  ", depth)
		if n.isText() {
			fmt.Fprintf(&out, "%s%q\n", indent, string(n.text))
			return
		}
		names := make([]string, 0, len(n.attrs))
		for name := range n.attrs {
			names = append(names, name)
		}
		slices.Sort(names)
		fmt.Fprintf(&out, "%s<%s", indent, n.name)
		for _, name := range names {
			fmt.Fprintf(&out, " %s=%q", name, n.attrs[name])
		}
		out.WriteString(">\n")
		for _, c := range n.children {
			write(c, depth+1)
		}
	}
	for _, it := range b.items {
		fmt.Fprintf(&out, "item %s\n", it.path)
		if it.html != nil {
			write(it.html, 1)
		}
	}
	return out.String()
}

// A content document that can't be read, such as one whose zip entry is
// damaged, has no text, and the rest of the book still translates, its
// documents still counted from the start of the spine.
func TestADamagedDocumentLeavesTheRestReadable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	data := epubBytes(t, partlyMarked[0], partlyMarked[2])
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	for _, f := range r.File {
		if f.Name != "a.html" {
			continue
		}
		offset, err := f.DataOffset()
		require.NoError(t, err)
		data[offset+int64(f.CompressedSize64)/2] ^= 0xff
	}
	path := filepath.Join(t.TempDir(), "damaged.epub")
	require.NoError(t, os.WriteFile(path, data, 0o644))

	xpointer := "/body/DocFragment[2]/body/p/text().6"
	for _, copyType := range []string{models.FileTypeEPUB, models.FileTypeKePub} {
		locator, err := Translate(ctx, path, models.FileTypeEPUB, &models.ReadingPosition{
			ReadingLocator: models.ReadingLocator{XPointer: &xpointer},
		}, copyType, FormCFI)
		require.NoError(t, err, copyType)
		require.NotNil(t, locator.CFI)
		assert.True(t, strings.HasPrefix(*locator.CFI, "epubcfi(/6/4!"), *locator.CFI)
	}
}

// Only EPUB and KePub copies are modelled; anything else says so rather than
// guessing at what its delivery does to the markup.
func TestOpenRefusesACopyItCantModel(t *testing.T) {
	t.Parallel()
	epubPath, _ := buildFixture(t, "handoff")
	for _, pair := range [][2]string{
		{models.FileTypeEPUB, models.FileTypePDF},
		{models.FileTypePDF, models.FileTypeEPUB},
	} {
		_, err := Open(context.Background(), epubPath, pair[0], pair[1])
		assert.ErrorIs(t, err, ErrNotTranslatable, "%s as %s", pair[0], pair[1])
	}
}

// Requests opening one book at once get the same Book from one read, and a
// request already canceled gets its error without holding up the others.
func TestOpenSharesOneReadAndHonorsCancellation(t *testing.T) {
	t.Parallel()
	epubPath, _ := buildFixture(t, "handoff")
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Open(canceled, epubPath, models.FileTypeEPUB, models.FileTypeEPUB)
	require.ErrorIs(t, err, context.Canceled)

	var wg sync.WaitGroup
	got := make([]*Book, 4)
	for i := range got {
		wg.Go(func() {
			book, err := Open(context.Background(), epubPath, models.FileTypeEPUB, models.FileTypeEPUB)
			assert.NoError(t, err)
			got[i] = book
		})
	}
	wg.Wait()
	for _, book := range got {
		assert.Same(t, got[0], book)
	}
}
