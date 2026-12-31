//go:build pocket

package main

import (
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reflowable"
	"github.com/stretchr/testify/require"
)

// Read source offsets independently of FreeInk's layout. This experiment
// binds known places in Shisho to XHTML IDs in a generated copy.
func landmarks(t *testing.T, chapter string) map[int]string {
	t.Helper()
	ids := make(map[int]string)
	d := xml.NewDecoder(strings.NewReader(chapter))
	body, offset := false, 0
	for {
		token, err := d.Token()
		if err == io.EOF {
			return ids
		}
		require.NoError(t, err)
		switch tok := token.(type) {
		case xml.StartElement:
			if tok.Name.Local == "body" {
				body = true
			}
			for _, a := range tok.Attr {
				if body && a.Name.Local == "id" {
					ids[offset] = a.Value
				}
			}
		case xml.CharData:
			if body {
				offset += utf8.RuneCount(tok)
			}
		case xml.EndElement:
			if tok.Name.Local == "body" {
				body = false
			}
		}
	}
}

func TestPocketTranslation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var chapters, titles []string
	for i, format := range []string{
		"<p>  \tStation    &amp;   platform\n\t%s is the next stop.  </p>\n",
		`<section><blockquote><p>“Café” <strong>by <em>the river</em></strong> &#160; %s at sunset.</p></blockquote></section>`,
		`<p><span style="display:none">printer note never shown here</span>Departure<br/>%s at nine.</p>`,
		`<div><p>Zoë and Jose&#x301; left the train. &#x1f682; <a href="chapter.xhtml">%s</a> on foot.</p></div>`,
	} {
		var body strings.Builder
		body.WriteString(`<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Train</title></head><body><h2>Departures</h2>`)
		for j := 1; j <= 95; j++ {
			marker := fmt.Sprintf(`<span id="n%d">Z%dX%03d</span>`, j, i, j)
			fmt.Fprintf(&body, format, marker)
		}
		chapters = append(chapters, body.String()+"</body></html>")
		titles = append(titles, fmt.Sprintf("Part %d", i+1))
	}
	// The phone uses the original. Only the hypothetical generated copy for
	// the pocket reader has the added spans, with identical body text.
	wrapper := regexp.MustCompile(`<span id="n[0-9]+">(Z[0-9]X[0-9]+)</span>`)
	originals := make([]string, len(chapters))
	for i, chapter := range chapters {
		originals[i] = wrapper.ReplaceAllString(chapter, "$1")
	}
	makeBook(dir, "original.epub", titles, originals)
	makeBook(dir, "routes.epub", titles, chapters)
	path := filepath.Join(dir, "routes.epub")
	book, err := reflowable.Open(t.Context(), filepath.Join(dir, "original.epub"), models.FileTypeEPUB, models.FileTypeEPUB)
	require.NoError(t, err)
	download, err := reflowable.Open(t.Context(), path, models.FileTypeEPUB, models.FileTypeEPUB)
	require.NoError(t, err)
	var tested, overshoot int
	for spine, chapter := range chapters {
		ids := landmarks(t, chapter)
		require.Len(t, ids, 95)
		offsets := make(map[string]int)
		for raw, id := range ids {
			offsets[id] = raw
		}
		for _, j := range []int{1, 18, 39, 61, 84, 95} {
			raw := offsets[fmt.Sprintf("n%d", j)]
			p := reflowable.Place{Spine: spine, Offset: raw, Exact: true}
			require.NotEqual(t, book.CFI(p), download.CFI(p), "the phone copy should have a different DOM")
			fromPhone, err := book.FromCFI(book.CFI(p))
			require.NoError(t, err)
			fromKobo, err := download.FromXPointer(download.XPointer(p))
			require.NoError(t, err)
			for _, place := range []reflowable.Place{fromPhone, fromKobo} {
				require.True(t, place.Exact)
				require.Equal(t, spine, place.Spine)
				require.Equal(t, raw, place.Offset)
			}
			id := ids[fromPhone.Offset]
			require.NotEmpty(t, id)
			state := t.TempDir()
			var anchor int
			for _, size := range []int{24, 32, 24} {
				op := fmt.Sprintf("size %d\ntext", size)
				if anchor == 0 {
					op = fmt.Sprintf("chapter %d\nfragment %s\n", spine+1, id) + op
				}
				frames := drive(t, state, path, op)
				s := frames[len(frames)-1]
				if anchor == 0 {
					anchor = s.Anchor
				}
				require.Equal(t, spine+1, s.Chapter)
				require.Equal(t, anchor, s.Anchor)
				require.Equal(t, size, s.Size)
				text, err := os.ReadFile(filepath.Join(state, "screen.txt"))
				require.NoError(t, err)
				require.Contains(t, string(text), fmt.Sprintf("Z%dX%03d", spine, j), "spine %d target %d size %d", spine, j, size)
				if raw >= s.End {
					overshoot++
				}
				tested++
			}
		}
	}
	require.Positive(t, overshoot, "need a case where raw offsets would skip the target")
	t.Logf("%d visible passages across 4 spine items, %d raw offsets past the displayed page", tested, overshoot)
}

// An ID can be much earlier than the intended page. Start at the nearest
// preceding ID and translate within a single flowing text node.
func TestPocketBetweenLandmarks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	lead := "The river rose. "
	stretch := strings.Repeat("Café   windows\n\twere still lit. ", 86)
	// Distinct source and layout lengths. Treat the intervening XML spaces as
	// one, and count a code point once even if UTF-8 uses two bytes for it.
	normalized := strings.Join(strings.Fields(stretch), " ") + " "
	delta := utf8.RuneCountInString(normalized)
	start := utf8.RuneCountInString(lead)
	target := start + utf8.RuneCountInString(stretch)
	body := `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Night</title></head><body><p>` +
		lead + `<span id="station">` + stretch + `Clocks stopped.</span></p></body></html>`
	makeBook(dir, "night.epub", []string{"Night"}, []string{body})
	path := filepath.Join(dir, "night.epub")
	book, err := reflowable.Open(t.Context(), path, models.FileTypeEPUB, models.FileTypeEPUB)
	require.NoError(t, err)
	source := reflowable.Place{Spine: 0, Offset: target, Exact: true}
	p, err := book.FromXPointer(book.XPointer(source))
	require.NoError(t, err)
	require.Equal(t, target, p.Offset)
	require.Greater(t, p.Offset-start, delta)
	s := drive(t, dir, path, fmt.Sprintf("fragment station\nfragment station %d\ntext", delta))
	require.Greater(t, s[1].Page, s[0].Page)
	require.Equal(t, s[0].Anchor+delta, s[1].Anchor)
	for _, size := range []int{24, 34, 18} {
		page := drive(t, dir, path, fmt.Sprintf("size %d\ntext", size))[1]
		require.Equal(t, s[1].Anchor, page.Anchor)
		text, err := os.ReadFile(filepath.Join(dir, "screen.txt"))
		require.NoError(t, err)
		require.Contains(t, string(text), "Clocks")
	}
}
