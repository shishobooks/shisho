// Package pdftest writes small PDFs for tests: pages of text in a standard
// font, placed where a test needs it, and optionally page labels. The text
// is a real text layer, which PDFium reads as a born-digital PDF's.
package pdftest

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// PageWidth and PageHeight are every page's size in points, US Letter.
const (
	PageWidth  = 612.0
	PageHeight = 792.0
)

// Text is a run of text on a page. Left and Top are where it starts, as
// fractions of the page's width and height from its top left corner, as a
// table of contents line's box is. Size is the font size in points, 12
// when zero.
type Text struct {
	Text      string
	Left, Top float64
	Size      float64
}

// Page is one page's text. A page with none has no text layer, as a scanned
// page.
type Page []Text

// Doc is a PDF to write.
type Doc struct {
	Pages []Page
	// PageLabels is the catalog's /PageLabels number tree, as
	// "<< /Nums [0 << /S /r >> 4 << /S /D >>] >>", or empty for none.
	PageLabels string
	// Rotate is every page's /Rotate, in degrees.
	Rotate int
	// SecurityHandler, when set, adds an /Encrypt dictionary whose /Filter
	// names it, as a store's DRM does. The content is not encrypted, which
	// a check of the handler never needs.
	SecurityHandler string
	// XRefStream writes the cross-reference section as an uncompressed
	// cross-reference stream, whose dictionary holds the trailer's entries,
	// in place of a table and a trailer.
	XRefStream bool
}

// Write writes doc to path.
func Write(t *testing.T, path string, doc Doc) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, Bytes(doc), 0o600))
}

// Bytes returns doc as a PDF.
func Bytes(doc Doc) []byte {
	// Objects: 1 catalog, 2 page tree, 3 font, then a page and its content
	// stream for each page.
	n := len(doc.Pages)
	kids := make([]string, n)
	for i := range doc.Pages {
		kids[i] = fmt.Sprintf("%d 0 R", 4+2*i)
	}
	catalog := "<< /Type /Catalog /Pages 2 0 R"
	if doc.PageLabels != "" {
		catalog += " /PageLabels " + doc.PageLabels
	}
	catalog += " >>"
	objects := []string{
		catalog,
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d /MediaBox [0 0 %g %g] >>", strings.Join(kids, " "), n, PageWidth, PageHeight),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	}
	for i, page := range doc.Pages {
		var content strings.Builder
		for _, text := range page {
			size := text.Size
			if size == 0 {
				size = 12
			}
			// The baseline sits about four fifths of the font size below
			// the top of the text.
			x := text.Left * PageWidth
			y := PageHeight - text.Top*PageHeight - size*0.8
			fmt.Fprintf(&content, "BT /F1 %g Tf %g %g Td (%s) Tj ET\n", size, x, y, escape(text.Text))
		}
		page := fmt.Sprintf("<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R", 5+2*i)
		if doc.Rotate != 0 {
			page += fmt.Sprintf(" /Rotate %d", doc.Rotate)
		}
		objects = append(objects,
			page+" >>",
			fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", content.Len(), content.String()),
		)
	}

	trailer := "/Root 1 0 R"
	if doc.SecurityHandler != "" {
		objects = append(objects, fmt.Sprintf("<< /Filter /%s /V 2 /Length 128 >>", doc.SecurityHandler))
		trailer += fmt.Sprintf(" /Encrypt %d 0 R /ID [<0123456789abcdef0123456789abcdef> <0123456789abcdef0123456789abcdef>]", len(objects))
	}

	var b strings.Builder
	if doc.XRefStream {
		b.WriteString("%PDF-1.5\n")
	} else {
		b.WriteString("%PDF-1.4\n")
	}
	offsets := make([]int, len(objects))
	for i, o := range objects {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	if doc.XRefStream {
		// The stream is its own last object. Each entry is a type byte, a
		// four-byte offset, and a generation byte.
		size := len(objects) + 2
		offsets = append(offsets, xref)
		var entries []byte
		entries = append(entries, 0, 0, 0, 0, 0, 0xff)
		for _, off := range offsets {
			entries = append(entries, 1, byte(off>>24), byte(off>>16), byte(off>>8), byte(off), 0)
		}
		fmt.Fprintf(&b, "%d 0 obj\n<< /Type /XRef /Size %d /W [1 4 1] %s /Length %d >>\nstream\n%s\nendstream\nendobj\n",
			size-1, size, trailer, len(entries), entries)
	} else {
		fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
		for _, off := range offsets {
			fmt.Fprintf(&b, "%010d 00000 n \n", off)
		}
		fmt.Fprintf(&b, "trailer\n<< /Size %d %s >>\n", len(objects)+1, trailer)
	}
	fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", xref)
	return []byte(b.String())
}

func escape(s string) string {
	return strings.NewReplacer(`\`, `\\`, "(", `\(`, ")", `\)`).Replace(s)
}
