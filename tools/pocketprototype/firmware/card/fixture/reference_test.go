package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"io"
	"strings"
	"testing"
)

func TestReference(t *testing.T) {
	t.Parallel()
	var data bytes.Buffer
	w := zip.NewWriter(&data)
	for name, content := range map[string]string{
		"META-INF/container.xml": "<container><rootfiles><rootfile full-path='OPS/package.opf'/></rootfiles></container>",
		"OPS/package.opf":        "<package><manifest><item id='toc' href='nav/toc.ncx'/><item id='last' href='z'/><item id='one' href='a'/><item id='two' href='b'/></manifest><spine toc='toc'><itemref idref='one'/><itemref idref='two'/><itemref idref='last'/></spine></package>",
		"OPS/nav/toc.ncx":        "<ncx><navMap><navPoint><content src='../a#top'/><navPoint><content src='../z'/></navPoint></navPoint></navMap></ncx>",
		"OPS/a":                  "<h1>A</h1>",
		"OPS/b":                  "<p>B <em>C</em>&amp;<br/>D</p>",
		"OPS/z":                  "<img/>",
	} {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(f, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	book, err := zip.NewReader(bytes.NewReader(data.Bytes()), int64(data.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var got, want bytes.Buffer
	if err := reference(book, &got); err != nil {
		t.Fatal(err)
	}
	for _, values := range []any{[]uint32{0, 2, 8}, []uint16{'A', '\n', 'B', ' ', 0x8043, '&', '\n', 'D'}, []uint32{2, 3, 7}, []uint16{'[', 'I', 'm', 'a', 'g', 'e', ']'}} {
		if err := binary.Write(&want, binary.LittleEndian, values); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(want.Bytes(), got.Bytes()) {
		t.Fatalf("wrong spine reference %x", got.Bytes())
	}
	if _, err := styledText(strings.NewReader("<p>unfinished")); err == nil {
		t.Fatal("accepted incomplete XML")
	}
}
