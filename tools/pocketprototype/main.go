// Command pocketprototype makes the same disposable book for both host readers.
package main

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	if len(os.Args) < 2 {
		panic("provide the scratch directory from run.sh")
	}
	dir := os.Args[1]
	if len(os.Args) > 2 && os.Args[2] == "analyze" {
		analyze(dir)
		return
	}
	check(os.MkdirAll(dir, 0755))
	makeBook(dir, "fixture.epub", []string{"The Last Train"}, []string{fixture(dir)})
	makeBook(dir, "sample.epub", []string{"The last train", "Lost property", "The return"}, []string{
		`<p>At nine thirty every evening, the station clock stopped for eleven minutes. Nell knew this because it was her job to wind it.</p>
<p>She had taken the mechanism apart twice. She had cleaned every tooth of every wheel, changed the oil, and kept a notebook of the temperature in the tower.</p>
<p>On Thursday she took a chair up the stairs and sat down to watch.</p>
<p>At twenty-nine minutes past nine, a whistle sounded below. At half past, the pendulum swung to the left and stayed there.</p>
<p>There had been no trains on this line for sixteen years.</p>
<p>Nell stood up. A square of yellow light was moving across the ceiling. She put her face to the little round window, wiped a circle in the dust and looked down.</p>
<p>On the platform, a man in a green hat was holding out a suitcase.</p>`,
		`<p>“I thought nobody was coming,” he said when Nell reached the platform.</p>
<p>“Neither did I.”</p>
<p>He set the case down. It was blue, with a brass catch and one corner neatly mended in brown leather. Nell knew the stitch. She had been eight when her father taught it to her.</p>
<p>“Where did you get that?”</p>
<p>“Left luggage. The other end of the line. You’ll want to check the contents before you sign.”</p>
<p>Inside lay a folded map, a small green apple, and sixteen appointment books. Each was open to the same day in October. On every page, in her father’s tidy hand, was the same instruction.</p>
<p><em>Ask Nell to put the clock right.</em></p>`,
		`<p>From the tower came a single, resonant tick.</p>
<p>The man glanced up. “You have a minute if you want to come along.”</p>
<p>“And if I don’t?”</p>
<p>“Same time tomorrow.”</p>
<p>Nell went upstairs for her coat. She put the notebook in one pocket and the apple in the other. At the door she hesitated, went back for the clock key and left it on its hook.</p>
<p>For sixteen years she had kept the station running. It could manage eleven minutes on its own.</p>
<p>When the train crossed the river she was still standing at the window. Behind her, twelve miles away, the minute hand began to move.</p>`,
	})
}

func makeBook(dir, name string, titles, chapters []string) {
	f, err := os.Create(filepath.Join(dir, name))
	check(err)
	w := zip.NewWriter(f)
	add := func(name, body string) {
		part, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		check(err)
		_, err = part.Write([]byte(body))
		check(err)
	}
	add("mimetype", "application/epub+zip")
	add("META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	var manifest, spine, nav strings.Builder
	for i, body := range chapters {
		id := "chapter"
		if i > 0 {
			id += strconv.Itoa(i + 1)
		}
		fmt.Fprintf(&manifest, `<item id="%s" href="%s.xhtml" media-type="application/xhtml+xml"/>`, id, id)
		fmt.Fprintf(&spine, `<itemref idref="%s"/>`, id)
		fmt.Fprintf(&nav, `<li><a href="%s.xhtml">%s</a></li>`, id, titles[i])
		if name == "sample.epub" {
			body = `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>` + titles[i] + `</title></head><body><h2>` + titles[i] + `</h2>` + body + `</body></html>`
		}
		add("OEBPS/"+id+".xhtml", body)
	}
	add("OEBPS/book.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="bookid">shisho-probe</dc:identifier><dc:title>The Last Train</dc:title><dc:creator>Shisho</dc:creator><dc:language>en</dc:language><meta property="dcterms:modified">2026-12-24T00:00:00Z</meta></metadata><manifest>`+manifest.String()+`<item id="nav" href="nav.xhtml" properties="nav" media-type="application/xhtml+xml"/></manifest><spine>`+spine.String()+`</spine></package>`)
	add("OEBPS/nav.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><head><title>Contents</title></head><body><nav epub:type="toc"><ol>`+nav.String()+`</ol></nav></body></html>`)
	check(w.Close())
	check(f.Close())
}

func fixture(dir string) string {
	var chapter strings.Builder
	chapter.WriteString(`<?xml version="1.0" encoding="UTF-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>The Last Train</title></head><body>`)
	for n := 1; n <= 120; n++ {
		text := `The train slowed as it crossed the river. At the window, Nell could see the last of the evening light between the buildings. She folded her map and slipped it back into her coat.`
		switch n % 5 {
		case 1:
			text = `A whistle sounded from the next carriage. Down on the platform a man in a green hat was walking the length of the train, checking each window for a familiar face.`
		case 2:
			text = `The station clock had stopped at <em>half past nine</em>. A small sign above the ticket office said <strong>North &amp; West</strong>, with an arrow pointing up the stairs.`
		case 3:
			text = `Inside the café   two children were playing chess. The younger one had a bishop in each hand and no intention of giving either back.`
		case 4:
			text = `“Is this your stop?” asked the guard. Nell looked at the name on the ticket, then out at the empty road. The rain had almost stopped.`
		}
		fmt.Fprintf(&chapter, "<p>Stop%03d. %s</p>\n", n, text)
	}
	chapter.WriteString("</body></html>")
	check(os.WriteFile(filepath.Join(dir, "chapter.xhtml"), []byte(chapter.String()), 0600))
	return chapter.String()
}
