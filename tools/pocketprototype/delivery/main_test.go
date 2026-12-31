//go:build pocket

package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/require"
)

func edition(t *testing.T, chapters ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	add := func(name, text string) {
		t.Helper()
		f, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		require.NoError(t, err)
		_, err = io.WriteString(f, text)
		require.NoError(t, err)
	}
	add("mimetype", "application/epub+zip")
	add("META-INF/container.xml", `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	var manifest, spine strings.Builder
	for i, c := range chapters {
		fmt.Fprintf(&manifest, `<item id="c%d" href="c%d.xhtml" media-type="application/xhtml+xml"/>`, i, i)
		fmt.Fprintf(&spine, `<itemref idref="c%d"/>`, i)
		var text strings.Builder
		for j := 0; j < 100; j++ {
			fmt.Fprintf(&text, "<p>%s station %03d. The train rolled into town in the evening light.</p>", c, j)
		}
		add(fmt.Sprintf("c%d.xhtml", i), "<html><body>"+text.String()+"</body></html>")
	}
	add("book.opf", `<package xmlns="http://www.idpf.org/2007/opf" version="2.0"><metadata/><manifest>`+manifest.String()+"</manifest><spine>"+spine.String()+"</spine></package>")
	require.NoError(t, w.Close())
	return buf.Bytes()
}

func TestUpdate(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir := t.TempDir()
	reader, err := filepath.Abs("../../../tmp/pocket/reader")
	require.NoError(t, err)
	d := library{dir, reader}
	old := edition(t, "North", "River")
	fresh := edition(t, "Intro", "North", "River")
	install := func(data []byte, accept bool) error {
		t.Helper()
		return d.install(ctx, bytes.NewReader(data), fmt.Sprintf("%x", sha256.Sum256(data)), accept)
	}
	require.NoError(t, install(old, false))
	current := filepath.Join(dir, "current")
	original, err := filepath.EvalSymlinks(current)
	require.NoError(t, err)
	pos, err := d.run(ctx, current, "chapter 2\nsize 32\nnext\nwait 37\nfinish\ntext")
	require.NoError(t, err)
	require.True(t, pos.Pending)
	require.True(t, pos.Finished)
	require.Equal(t, 37, pos.Seconds)
	err = d.install(ctx, io.MultiReader(bytes.NewReader(fresh[:128]), iotest.ErrReader(io.ErrUnexpectedEOF)), "", false)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.ErrorContains(t, d.install(ctx, bytes.NewReader(fresh), fmt.Sprintf("%x", sha256.Sum256(old)), false), "digest")
	require.Error(t, install([]byte("broken EPUB"), false))
	checkCopy := func(path string, want []byte) {
		t.Helper()
		got, err := os.ReadFile(filepath.Join(path, "book.epub"))
		require.NoError(t, err)
		require.Equal(t, sha256.Sum256(want), sha256.Sum256(got))
	}
	checkCopy(current, old)
	require.NoError(t, install(fresh, false))
	checkCopy(current, fresh)
	next, err := d.run(ctx, current, "text")
	require.NoError(t, err)
	require.Equal(t, 3, next.Chapter)
	require.Equal(t, pos.Anchor, next.Anchor)
	require.Equal(t, 32, next.Size)
	require.True(t, next.Finished)
	require.False(t, next.Pending)
	require.Zero(t, next.Seconds)
	text := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(path, "state", "screen.txt"))
		require.NoError(t, err)
		return string(data)
	}
	require.Equal(t, text(original), text(current))
	saved, err := d.run(ctx, original, "state")
	require.NoError(t, err)
	require.Equal(t, pos, saved)
	uncertain := edition(t, "River", "River", "Other")
	require.ErrorIs(t, install(uncertain, false), errEstimate)
	checkCopy(current, fresh)
	require.NoError(t, install(uncertain, true))
	checkCopy(current, uncertain)
	checkCopy(original, old)
}

func TestEditedParagraph(t *testing.T) {
	t.Parallel()
	text := "The last train called at the station one more time before dawn."
	old := []page{{chapter: 1, number: 1, href: "old.xhtml", text: text}}
	next := []page{
		{chapter: 1, number: 1, href: "new.xhtml", text: "New introduction"},
		{chapter: 1, number: 2, first: 200, href: "new.xhtml", text: "A new paragraph. " + text[:24]},
		{chapter: 1, number: 3, first: 250, href: "new.xhtml", text: text[24:]},
	}
	p, anchor, exact := translate(old, next, state{Chapter: 1, Page: 1})
	require.False(t, exact)
	require.Equal(t, 2, p.number)
	require.Equal(t, 200, anchor)
}

func TestUnchangedDownload(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := library{dir, "../../../tmp/pocket/reader"}
	data := edition(t, "North")
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	install := func() string {
		t.Helper()
		require.NoError(t, d.install(t.Context(), bytes.NewReader(data), digest, false))
		link, err := os.Readlink(filepath.Join(dir, "current"))
		require.NoError(t, err)
		return link
	}
	first := install()
	require.Equal(t, first, install())
}
