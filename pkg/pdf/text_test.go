package pdf

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/shishobooks/shisho/pkg/pdf/pdftest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pageString is a page's text, its characters in the order PDFium gives
// them, whitespace included.
func pageString(chars []Char) string {
	var b strings.Builder
	for _, c := range chars {
		b.WriteRune(c.Rune)
	}
	return b.String()
}

// charBox returns the box of the first char of text on the page.
func charBox(t *testing.T, chars []Char, text string) Char {
	t.Helper()
	runes := []rune(text)
	for i := range chars {
		if i+len(runes) > len(chars) {
			break
		}
		match := true
		for j, r := range runes {
			if chars[i+j].Rune != r {
				match = false
				break
			}
		}
		if match {
			return chars[i]
		}
	}
	require.Failf(t, "text not found", "%q not on the page %q", text, pageString(chars))
	return Char{}
}

func TestReadText_ReadsCharactersWithBoxesFromTheTopLeft(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "book.pdf")
	pdftest.Write(t, path, pdftest.Doc{Pages: []pdftest.Page{
		{{Text: "Cover", Left: 0.4, Top: 0.5}},
		{
			{Text: "The Storm", Left: 0.1, Top: 0.2},
			{Text: "Ashes", Left: 0.6, Top: 0.7},
		},
		{},
	}})

	read, err := ReadText(path, []int{1, 2}, InteractivePdfiumTimeout)
	require.NoError(t, err)
	pages := read.Pages
	require.Len(t, pages, 2)

	assert.InDelta(t, pdftest.PageWidth, pages[0].Width, 0.5)
	assert.InDelta(t, pdftest.PageHeight, pages[0].Height, 0.5)
	assert.Contains(t, pageString(pages[0].Chars), "The Storm")
	assert.Contains(t, pageString(pages[0].Chars), "Ashes")
	storm := charBox(t, pages[0].Chars, "The Storm")
	assert.InDelta(t, 0.1, storm.Left, 0.01)
	assert.InDelta(t, 0.2, storm.Top, 0.01)
	assert.Greater(t, storm.Bottom, storm.Top)
	assert.Greater(t, storm.Right, storm.Left)
	ashes := charBox(t, pages[0].Chars, "Ashes")
	assert.InDelta(t, 0.6, ashes.Left, 0.01)
	assert.InDelta(t, 0.7, ashes.Top, 0.01)

	assert.Empty(t, strings.TrimSpace(pageString(pages[1].Chars)), "a page with no text layer has no characters")
}

// The page's size is its size as rendered, rotation applied.
func TestReadText_SizeFollowsAQuarterTurn(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "book.pdf")
	pdftest.Write(t, path, pdftest.Doc{Rotate: 90, Pages: []pdftest.Page{{{Text: "Storm", Left: 0.1, Top: 0.2}}}})

	read, err := ReadText(path, []int{0}, InteractivePdfiumTimeout)
	require.NoError(t, err)
	pages := read.Pages
	assert.InDelta(t, pdftest.PageHeight, pages[0].Width, 0.5)
	assert.InDelta(t, pdftest.PageWidth, pages[0].Height, 0.5)
}

// Boxes are where the text shows once the page's rotation is applied, as
// a rendered page and a client's text recognition see it.
func TestReadText_BoxesFollowThePageRotation(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "book.pdf")
	pdftest.Write(t, path, pdftest.Doc{Rotate: 180, Pages: []pdftest.Page{
		{{Text: "The Storm", Left: 0.1, Top: 0.2}},
	}})

	read, err := ReadText(path, []int{0}, InteractivePdfiumTimeout)
	require.NoError(t, err)
	pages := read.Pages
	storm := charBox(t, pages[0].Chars, "T")
	// Turned upside down, the text's first letter sits near the right edge
	// and the bottom.
	assert.Greater(t, storm.Left, 0.8)
	assert.Greater(t, storm.Top, 0.7)
}

func TestReadText_RejectsAPagePastTheEnd(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "book.pdf")
	pdftest.Write(t, path, pdftest.Doc{Pages: []pdftest.Page{{}}})

	_, err := ReadText(path, []int{1}, InteractivePdfiumTimeout)
	assert.Error(t, err)
}

func TestReadText_PageLabels(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "book.pdf")
	pdftest.Write(t, path, pdftest.Doc{
		Pages:      make([]pdftest.Page, 6),
		PageLabels: "<< /Nums [0 << /P (Cover) >> 1 << /S /r >> 3 << /S /D >>] >>",
	})

	read, err := ReadText(path, nil, InteractivePdfiumTimeout)
	require.NoError(t, err)
	assert.Equal(t, []string{"Cover", "i", "ii", "1", "2", "3"}, read.Labels)
}

func TestReadText_NoPageLabels(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "book.pdf")
	pdftest.Write(t, path, pdftest.Doc{Pages: make([]pdftest.Page, 3)})

	read, err := ReadText(path, nil, InteractivePdfiumTimeout)
	require.NoError(t, err)
	assert.Nil(t, read.Labels)
}
