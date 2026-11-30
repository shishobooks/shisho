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

// bookOf reads an EPUB of the given content documents, in spine order.
func bookOf(t *testing.T, docs ...string) *Book {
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
		manifest.WriteString(`<item id="` + id + `" href="` + id + `.html" media-type="application/xhtml+xml"/>`)
		spine.WriteString(`<itemref idref="` + id + `"/>`)
		add(id+".html", doc)
	}
	add("content.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata/><manifest>`+
		manifest.String()+`</manifest><spine>`+spine.String()+`</spine></package>`)
	require.NoError(t, z.Close())
	r, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	require.NoError(t, err)
	b, err := read(context.Background(), r, false)
	require.NoError(t, err)
	return b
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
