package reflowable

import (
	"archive/zip"
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// bookOf reads an EPUB of the given content documents, in spine order, as
// itself.
func bookOf(t *testing.T, docs ...string) *Book {
	t.Helper()
	data := epubBytes(t, docs...)
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	b, err := read(context.Background(), r, keepMarkup)
	require.NoError(t, err)
	return b
}

// epubBytes writes an EPUB 3 of the given content documents, in spine order.
func epubBytes(t *testing.T, docs ...string) []byte {
	t.Helper()
	typed := make([]spineDoc, len(docs))
	for i, doc := range docs {
		typed[i] = spineDoc{mediaType: "application/xhtml+xml", content: doc}
	}
	return epubOf(t, typed...)
}

// spineDoc is a spine item's content, and the media type the manifest gives
// it. An item, when set, is the manifest item as written, in place of the
// one epubOf writes; the item for the nth spine item has the id and the
// .html name of the nth letter.
type spineDoc struct {
	mediaType, content, item string
}

// epubOf writes an EPUB 3 of the given spine items, in spine order.
func epubOf(t *testing.T, docs ...spineDoc) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	add := func(name, content string) {
		w, err := z.Create(name)
		require.NoError(t, err)
		_, err = w.Write([]byte(content))
		require.NoError(t, err)
	}
	add("META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	var manifest, spine strings.Builder
	for i, doc := range docs {
		id := string(rune('a' + i))
		if doc.item != "" {
			manifest.WriteString(doc.item)
		} else {
			manifest.WriteString(`<item id="` + id + `" href="` + id + `.html" media-type="` + doc.mediaType + `"/>`)
		}
		spine.WriteString(`<itemref idref="` + id + `"/>`)
		add(id+".html", doc.content)
	}
	add("content.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata/><manifest>`+
		manifest.String()+`</manifest><spine>`+spine.String()+`</spine></package>`)
	require.NoError(t, z.Close())
	return buf.Bytes()
}

// KOReader names the start of a chapter that opens with an empty element,
// such as a heading's decorative div, by that element. In the browser the
// element's only text is whitespace it draws nothing for, so the CFI goes to
// the first text drawn after it, the chapter number, where foliate can find
// a page.
func TestCFIForAnXPointerToAnEmptyElement(t *testing.T) {
	t.Parallel()
	chapter := `<?xml version='1.0' encoding='utf-8'?>
<html xmlns="http://www.w3.org/1999/xhtml">
  <head><title>Chapter 11</title></head>
  <body class="content" id="body-id">
  <div id="chapter-11" class="title-page-contributor-primary-block">
    <div class="heading" id="chapter-11-heading">
      <div class="heading-contents">
        <div class="title-page-contributor-primary-block">
          <div class="element-number-block">
          </div>
          <div class="title-page-contributor-primary-block">
            <h1 class="title" id="calibre_pb_0">11</h1>
          </div>
        </div>
      </div>
    </div>
    <div class="title-page-contributor-primary-block" id="chapter-11-text">
      <p class="first3"><span class="first-phrase">I waited</span> a few moments.</p>
    </div>
  </div>
</body></html>`
	book := bookOf(t, `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>Before.</p></body></html>`, chapter)

	place, err := book.FromXPointer("/body/DocFragment[2]/body/div/div[1]/div/div/div[1].0")
	require.NoError(t, err)
	cfi := book.CFI(place)
	assert.Equal(t, "epubcfi(/6/4!/4[body-id]/2[chapter-11]/2[chapter-11-heading]/2/2/4/2[calibre_pb_0]/1:0)", cfi)
	back, err := book.FromCFI(cfi)
	require.NoError(t, err)
	assert.Equal(t, "/body/DocFragment[2]/body/div/div[1]/div/div/div[2]/h1/text().0", book.XPointer(back))
}

// cfiAt is the CFI for offset in b's second spine item, with the text it
// leads to.
func cfiAt(t *testing.T, b *Book, offset int) (string, string) {
	t.Helper()
	cfi := b.CFI(Place{Spine: 1, Offset: offset, Exact: true})
	place, err := b.FromCFI(cfi)
	require.NoError(t, err, cfi)
	return cfi, string(rawText(b, 1, place.Offset, place.Offset+1))
}

// A place in whitespace the browser draws nothing for moves on to the next
// character it draws: past trailing whitespace at the end of a paragraph, and
// past a space between inline elements, one character on. In a pre every
// character is drawn, and a place after the last drawn text goes to its last
// character. A chapter with no drawn text keeps its last text node.
func TestCFISkipsWhitespaceTheBrowserDoesNotDraw(t *testing.T) {
	t.Parallel()
	before := `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>Before.</p></body></html>`

	trailing := bookOf(t, before, `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>Hello.   </p>
<p>Next</p></body></html>`)
	// "Hello." is offsets 0 to 5, its trailing spaces 6 to 8.
	_, at := cfiAt(t, trailing, 7)
	assert.Equal(t, "N", at, "trailing whitespace moves to the next paragraph")
	_, at = cfiAt(t, trailing, 2)
	assert.Equal(t, "l", at, "drawn text is unchanged")

	inline := bookOf(t, before, `<html xmlns="http://www.w3.org/1999/xhtml"><body><p><em>a</em> <em>b</em></p></body></html>`)
	_, at = cfiAt(t, inline, 1)
	assert.Equal(t, "b", at, "a space between inline elements moves one character on")

	pre := bookOf(t, before, `<html xmlns="http://www.w3.org/1999/xhtml"><body><pre>  code  </pre></body></html>`)
	_, at = cfiAt(t, pre, 0)
	assert.Equal(t, " ", at, "a pre draws its whitespace")

	end := bookOf(t, before, `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>End.</p>
</body></html>`)
	cfi, _ := cfiAt(t, end, 5)
	place, err := end.FromCFI(cfi)
	require.NoError(t, err)
	assert.Equal(t, ".", string(rawText(end, 1, place.Offset-1, place.Offset)),
		"after the last drawn text, just after its last character")

	blank := bookOf(t, before, `<html xmlns="http://www.w3.org/1999/xhtml"><body>
  <div>   </div>
</body></html>`)
	cfi, _ = cfiAt(t, blank, 0)
	assert.NotEmpty(t, cfi, "a chapter with no drawn text still has a CFI")
}
