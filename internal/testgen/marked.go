package testgen

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// MarkedEPUBTitle is the title of the EPUB GenerateMarkedEPUB writes.
const MarkedEPUBTitle = "The Last Train"

// MarkedEPUBChapters are the chapter titles of the EPUB GenerateMarkedEPUB
// writes, in order, as its table of contents names them.
var MarkedEPUBChapters = []string{
	"The Station", "Platform Nine", "The Night Porter", "Crossing the River", "The Last Stop", "Morning",
}

// MarkedEPUBParagraphs is how many paragraphs each chapter of the marked
// EPUB has.
const MarkedEPUBParagraphs = 40

// MarkedParagraph is the marker the paragraph-th paragraph of chapter
// begins with in the marked EPUB, both counted from 1, such as "[3.14]".
func MarkedParagraph(chapter, paragraph int) string {
	return fmt.Sprintf("[%d.%d]", chapter, paragraph)
}

// GenerateMarkedEPUB writes an EPUB 3 to dir as filename for checking by eye
// that two readers show the same passage: chapters named in both a
// navigation document and an NCX, each of paragraphs that open with a marker
// naming the chapter and paragraph (MarkedParagraph), long enough that every
// chapter fills several pages on a small screen. Its text is made up here, so
// it can be shared and put on any device. The same call always writes the
// same bytes.
func GenerateMarkedEPUB(t TB, dir, filename string) string {
	t.Helper()
	dest := filepath.Join(dir, filename)
	out, err := os.Create(dest)
	if err != nil {
		t.Fatalf("failed to create EPUB file: %v", err)
	}
	defer out.Close()
	zw := zip.NewWriter(out)
	write := func(name, content string, method uint16) {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			t.Fatalf("failed to add %s: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("failed to write %s: %v", name, err)
		}
	}
	write("mimetype", "application/epub+zip", zip.Store)
	write("META-INF/container.xml", `<?xml version="1.0" encoding="UTF-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>
`, zip.Deflate)

	var manifest, spine, nav, ncx strings.Builder
	for i, name := range MarkedEPUBChapters {
		n := i + 1
		fmt.Fprintf(&manifest, "    <item id=\"c%d\" href=\"c%d.xhtml\" media-type=\"application/xhtml+xml\"/>\n", n, n)
		fmt.Fprintf(&spine, "    <itemref idref=\"c%d\"/>\n", n)
		fmt.Fprintf(&nav, "      <li><a href=\"c%d.xhtml\">%d. %s</a></li>\n", n, n, name)
		fmt.Fprintf(&ncx, "    <navPoint id=\"n%d\" playOrder=\"%d\"><navLabel><text>%d. %s</text></navLabel><content src=\"c%d.xhtml\"/></navPoint>\n", n, n, n, name, n)
	}
	write("OEBPS/content.opf", fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="id">urn:uuid:5e0b0a3c-6c1e-4f5b-9d7a-2a1f3c4b5d6e</dc:identifier>
    <dc:title>%s</dc:title>
    <dc:creator>Shisho Fixtures</dc:creator>
    <dc:language>en</dc:language>
    <dc:rights>Written for Shisho's tests. Free to copy, change, and share.</dc:rights>
    <meta property="dcterms:modified">2027-01-01T00:00:00Z</meta>
  </metadata>
  <manifest>
    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
    <item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>
%s  </manifest>
  <spine toc="ncx">
%s  </spine>
</package>
`, MarkedEPUBTitle, manifest.String(), spine.String()), zip.Deflate)
	write("OEBPS/nav.xhtml", fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
  <head><title>Contents</title></head>
  <body>
    <nav epub:type="toc"><h1>Contents</h1><ol>
%s    </ol></nav>
  </body>
</html>
`, nav.String()), zip.Deflate)
	write("OEBPS/toc.ncx", fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1">
  <head><meta name="dtb:uid" content="urn:uuid:5e0b0a3c-6c1e-4f5b-9d7a-2a1f3c4b5d6e"/></head>
  <docTitle><text>%s</text></docTitle>
  <navMap>
%s  </navMap>
</ncx>
`, MarkedEPUBTitle, ncx.String()), zip.Deflate)

	for i, name := range MarkedEPUBChapters {
		n := i + 1
		var body strings.Builder
		for p := 1; p <= MarkedEPUBParagraphs; p++ {
			fmt.Fprintf(&body, "    <p id=\"p%d-%d\"><b>%s</b> %s</p>\n", n, p, MarkedParagraph(n, p), markedText(n, p))
		}
		write(fmt.Sprintf("OEBPS/c%d.xhtml", n), fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<html xmlns="http://www.w3.org/1999/xhtml">
  <head><title>%s</title></head>
  <body>
    <h1>%d. %s</h1>
%s  </body>
</html>
`, name, n, name, body.String()), zip.Deflate)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("failed to finish the marked EPUB: %v", err)
	}
	return dest
}

// markedText is the paragraph-th paragraph of chapter: sentences from a small
// stock, picked by both numbers so neighbouring paragraphs differ.
func markedText(chapter, paragraph int) string {
	sentences := []string{
		"The train waited at the platform with its doors open and its lamps turned low.",
		"A porter walked the length of the carriages, tapping each wheel with a small hammer.",
		"Somewhere behind the station a dog barked twice and then thought better of it.",
		"Rain had left the rails shining, and the signal at the far end glowed a steady green.",
		"She counted the coins in her pocket again, as if the number might have changed.",
		"The clock above the ticket office was four minutes fast, as it had been for years.",
		"Steam drifted under the roof and gathered there like a second, softer ceiling.",
		"He folded the newspaper in half, then in half again, and kept it on his knee.",
		"Beyond the river the lights of the town went out one window at a time.",
		"Nobody spoke, but everyone in the carriage seemed to be listening for the whistle.",
	}
	var b strings.Builder
	for k := range 6 {
		if k > 0 {
			b.WriteString(" ")
		}
		b.WriteString(sentences[(chapter*7+paragraph*3+k*5)%len(sentences)])
	}
	return b.String()
}
