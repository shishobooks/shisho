//go:build pocketbooks

package main

import (
	"archive/zip"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"unicode"

	"github.com/shishobooks/shisho/pkg/kepub"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reflowable"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"
	"golang.org/x/text/unicode/norm"
)

// Search the original XHTML independently. Save a source code point for
// every normalized byte so that a multibyte match remains addressable.
func chapterText(t *testing.T, z *zip.ReadCloser, href string) (string, []int) {
	t.Helper()
	f, err := z.Open(href)
	require.NoError(t, err)
	defer f.Close()
	tokens := html.NewTokenizer(f)
	var text strings.Builder
	var offsets []int
	offset := 0
	body := false
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			require.ErrorIs(t, tokens.Err(), io.EOF)
			return text.String(), offsets
		case html.StartTagToken, html.EndTagToken:
			if kepub.TagName(tokens) == "body" {
				body = !body
			}
		case html.SelfClosingTagToken, html.CommentToken, html.DoctypeToken:
			continue
		case html.TextToken:
			if !body {
				continue
			}
			for _, r := range string(tokens.Text()) {
				if unicode.IsLetter(r) || unicode.IsDigit(r) {
					text.WriteRune(r)
					for len(offsets) < text.Len() {
						offsets = append(offsets, offset)
					}
				}
				offset++
			}
		}
	}
}

func letters(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, norm.NFKC.String(text))
}

func crossesBoundary(left, right, key string) bool {
	for i := 1; i < len(key); i++ {
		if strings.HasSuffix(left, key[:i]) && strings.HasPrefix(right, key[i:]) {
			return true
		}
	}
	return false
}

type results struct {
	Spines, Small, Large, Missing, Visible, Split, Earlier, Missed, Short, Sampled, Unique, Both int
}

func (r *results) measure(t *testing.T, path string, small, large []page) {
	t.Helper()
	book, err := reflowable.Open(t.Context(), path, models.FileTypeEPUB, models.FileTypeEPUB)
	require.NoError(t, err)
	z, err := zip.OpenReader(path)
	require.NoError(t, err)
	defer z.Close()
	r.Small += len(small)
	r.Large += len(large)
	chapters := map[int][]page{}
	for _, p := range large {
		r.Missing += p.missing
		p.text = letters(p.text)
		chapters[p.chapter] = append(chapters[p.chapter], p)
	}
	var raw string
	var offsets []int
	var n int
	for _, p := range small {
		dest := chapters[p.chapter]
		require.NotEmpty(t, dest)
		r.Missing += p.missing
		if p.number == 1 {
			r.Spines++
			raw, offsets = chapterText(t, z, p.href)
			n = 0
		}
		quote := []rune(letters(p.text))
		if len(quote) < 16 {
			r.Short++
			continue
		}
		i := sort.Search(len(dest), func(i int) bool { return dest[i].end > p.first })
		// The reader chooses the earliest page when image pages share a start.
		i = min(i, len(dest)-1)
		for i > 0 && dest[i-1].first == dest[i].first {
			i--
		}
		key := string(quote[:16])
		switch {
		case strings.Contains(dest[i].text, key):
			r.Visible++
		case i+1 < len(dest) && crossesBoundary(dest[i].text, dest[i+1].text, key):
			r.Split++
		case i+1 < len(dest) && strings.HasPrefix(dest[i+1].text, key):
			r.Earlier++
		default:
			r.Missed++
		}
		if n >= 3 || len(quote) < 32 {
			continue
		}
		n++
		r.Sampled++
		key = string(quote[:32])
		j := strings.Index(raw, key)
		if j < 0 || j != strings.LastIndex(raw, key) {
			continue
		}
		r.Unique++
		source := reflowable.Place{Spine: p.chapter - 1, Offset: offsets[j], Exact: true}
		cfi, err := book.FromCFI(book.CFI(source))
		xp, xe := book.FromXPointer(book.XPointer(source))
		if err == nil && xe == nil && cfi.Exact && xp.Exact && cfi.Spine == source.Spine && xp.Spine == source.Spine && cfi.Offset == source.Offset && xp.Offset == source.Offset {
			r.Both++
		}
	}
}

func TestGutenberg(t *testing.T) {
	t.Parallel()
	base := "../../../tmp/pocket"
	var r, reverse results
	for _, id := range strings.Fields("11 1342 1513 1661 174 17989 2000 2600 2701 345 84 98") {
		dir := filepath.Join(base, "corpus", id)
		small, err := readLayout(filepath.Join(dir, "layout-24.tsv"))
		require.NoError(t, err)
		large, err := readLayout(filepath.Join(dir, "layout-32.tsv"))
		require.NoError(t, err)
		prev := r
		reverse.measure(t, filepath.Join(base, "books", id+".epub"), large, small)
		r.measure(t, filepath.Join(base, "books", id+".epub"), small, large)
		t.Logf("PG%s pages %d/%d, visible %d, split %d, missed %d, both locators %d/%d unique", id, len(small), len(large), r.Visible-prev.Visible, r.Split-prev.Split, r.Missed-prev.Missed, r.Both-prev.Both, r.Unique-prev.Unique)
	}
	t.Logf("24 to 32 %+v", r)
	t.Logf("32 to 24 %+v", reverse)
	for _, r := range []results{r, reverse} {
		require.Zero(t, r.Missing)
		require.Equal(t, r.Small, r.Short+r.Visible+r.Split+r.Earlier+r.Missed)
		require.Greater(t, r.Visible, r.Small*9/10)
		require.Greater(t, r.Both, r.Sampled*9/10)
		require.Zero(t, r.Missed)
		require.Equal(t, r.Unique, r.Both)
	}
}
