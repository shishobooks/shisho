package reflowable

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"slices"
	"strings"
	"unicode"

	"github.com/pkg/errors"
)

// Range is a passage in a Book, from Start to End, as a Highlight marks one.
// A point, such as a Bookmark's place, is a Range whose ends are the same.
type Range struct {
	Start Place `json:"start"`
	End   Place `json:"end"`
}

// Exact reports whether both ends of r resolved where they were made: a
// Highlight is drawn where it's stored only then (ADR 0042).
func (r Range) Exact() bool {
	return r.Start.Exact && r.End.Exact
}

// FromCFIRange places a range CFI foliate wrote, or a point CFI as a Range
// whose ends are the point. Each end is placed as FromCFI places a point, so
// an end that doesn't resolve all the way is an estimate.
func (b *Book) FromCFIRange(cfi string) (Range, error) {
	cfi = strings.TrimSpace(cfi)
	if !strings.HasPrefix(cfi, "epubcfi(") || !strings.HasSuffix(cfi, ")") {
		return Range{}, errors.Errorf("%q isn't a CFI", cfi)
	}
	pieces := splitUnescaped(cfi[len("epubcfi("):len(cfi)-1], ',')
	switch len(pieces) {
	case 1:
		p, err := b.FromCFI(cfi)
		return Range{Start: p, End: p}, err
	case 3:
		start, err := b.FromCFI("epubcfi(" + pieces[0] + pieces[1] + ")")
		if err != nil {
			return Range{}, err
		}
		end, err := b.FromCFI("epubcfi(" + pieces[0] + pieces[2] + ")")
		if err != nil {
			return Range{}, err
		}
		return Range{Start: start, End: end}, nil
	default:
		return Range{}, errors.Errorf("%q isn't a point or a range", cfi)
	}
}

// CFIRange is the range CFI foliate writes for r: the steps both ends share
// as the parent, then each end's steps below it, as epubcfi.js's buildRange
// writes them. A Range whose ends are the same is a point CFI.
func (b *Book) CFIRange(r Range) string {
	start := b.cfiAt(r.Start, false)
	end := b.cfiAt(r.End, true)
	if start == end || start == "" || end == "" {
		return start
	}
	inner := func(cfi string) string { return cfi[len("epubcfi(") : len(cfi)-1] }
	from, to := inner(start), inner(end)
	fromOuter, fromLocal := splitLastIndirection(from)
	toOuter, toLocal := splitLastIndirection(to)
	if fromOuter != toOuter {
		// Ends in two documents, which foliate doesn't select: the parent is
		// the steps they share before either document.
		a, c := cfiTokens(from), cfiTokens(to)
		n := 0
		for n < len(a)-1 && n < len(c)-1 && a[n] == c[n] && !strings.Contains(a[n], "!") {
			n++
		}
		return "epubcfi(" + strings.Join(a[:n], "") + "," + strings.Join(a[n:], "") + "," + strings.Join(c[n:], "") + ")"
	}
	a, c := cfiTokens(fromLocal), cfiTokens(toLocal)
	n := 0
	for n < len(a) && n < len(c) && stepIndex(a[n]) == stepIndex(c[n]) && !hasOffset(a[n]) && !hasOffset(c[n]) {
		n++
	}
	return "epubcfi(" + fromOuter + "!" + strings.Join(a[:n], "") + "," + strings.Join(a[n:], "") + "," + strings.Join(c[n:], "") + ")"
}

// splitLastIndirection splits a CFI's inner text at its last indirection,
// into the steps to the document and the steps within it.
func splitLastIndirection(cfi string) (outer, local string) {
	parts := splitUnescaped(cfi, '!')
	if len(parts) < 2 {
		return "", cfi
	}
	return strings.Join(parts[:len(parts)-1], "!"), parts[len(parts)-1]
}

// cfiTokens splits a CFI path into its steps, each starting at a slash, an
// indirection staying with the step after it.
func cfiTokens(path string) []string {
	var tokens []string
	var current strings.Builder
	escape, inBracket := false, false
	for _, r := range path {
		switch {
		case escape:
			escape = false
		case r == '^':
			escape = true
		case r == '[':
			inBracket = true
		case r == ']':
			inBracket = false
		case (r == '/' || r == '!') && !inBracket:
			if current.Len() > 0 && !strings.HasSuffix(current.String(), "!") {
				tokens = append(tokens, current.String())
				current.Reset()
			}
		}
		current.WriteRune(r)
	}
	if current.Len() > 0 {
		tokens = append(tokens, current.String())
	}
	return tokens
}

// stepIndex is a step's index, the number after its slash.
func stepIndex(token string) string {
	token = strings.TrimPrefix(token, "!")
	token = strings.TrimPrefix(token, "/")
	end := strings.IndexFunc(token, func(r rune) bool { return r < '0' || r > '9' })
	if end < 0 {
		return token
	}
	return token[:end]
}

// hasOffset reports whether a step carries a character offset.
func hasOffset(token string) bool {
	depth := 0
	for _, r := range token {
		switch r {
		case '[':
			depth++
		case ']':
			depth--
		case ':':
			if depth == 0 {
				return true
			}
		}
	}
	return false
}

// collapsed is a spine item's text with each run of whitespace read as one
// space, as a reader shows it, and where each of its characters is in the
// item's text. Where one block ends and another starts, as a heading and
// the paragraph after it, it reads a space even with none in the text; that
// space is at the same place as the character after it.
type collapsed struct {
	text []rune
	at   []int
}

// collapse reads text with breaks, the offsets where a block starts or ends.
func collapse(text []rune, breaks map[int]bool) collapsed {
	var c collapsed
	space := false
	for i, r := range text {
		if breaks[i] && !space && len(c.text) > 0 {
			c.text = append(c.text, ' ')
			c.at = append(c.at, i)
			space = true
		}
		if unicode.IsSpace(r) {
			if space {
				continue
			}
			space = true
			r = ' '
		} else {
			space = false
		}
		c.text = append(c.text, r)
		c.at = append(c.at, i)
	}
	return c
}

// index is the first of c's characters at or after offset in the item's
// text, or len(c.text) when none is.
func (c collapsed) index(offset int) int {
	i, _ := slices.BinarySearch(c.at, offset)
	return i
}

// startIndex is index for where a passage starts: after the space a block's
// start reads, which belongs to the text before it.
func (c collapsed) startIndex(offset int) int {
	i := c.index(offset)
	if i+1 < len(c.at) && c.at[i+1] == c.at[i] {
		return i + 1
	}
	return i
}

// endOffset is where c's character k ends in the item's text. The space a
// block's start reads takes up none of it.
func (c collapsed) endOffset(k int) int {
	if k+1 < len(c.at) && c.at[k+1] == c.at[k] {
		return c.at[k]
	}
	return c.at[k] + 1
}

// collapseItem is spine item i's text collapsed, with its blocks apart.
func (b *Book) collapseItem(i int) collapsed {
	it := b.items[i]
	breaks := map[int]bool{}
	if it.body != nil {
		it.body.walk(func(n *node) {
			// crengine's blocks (xpointer.go), and a line break.
			if blockElements[n.name] || n.name == "br" {
				breaks[n.start], breaks[n.end] = true, true
			}
		})
	}
	return collapse(b.itemText(i), breaks)
}

// collapsedItems is each spine item's text collapsed, made once per Book, the
// first time Find needs it: each Highlight in a list that changed edition
// looks for its text.
func (b *Book) collapsedItems() []collapsed {
	b.collapsedOnce.Do(func() {
		b.collapsed = make([]collapsed, len(b.items))
		for i := range b.items {
			b.collapsed[i] = b.collapseItem(i)
		}
	})
	return b.collapsed
}

// itemText is spine item i's text, every text node in order.
func (b *Book) itemText(i int) []rune {
	it := b.items[i]
	if it.body == nil {
		return nil
	}
	out := make([]rune, 0, it.length())
	it.body.walk(func(n *node) {
		if n.isText() {
			out = append(out, n.text...)
		}
	})
	return out
}

// Passage is the text r marks, and up to n characters of the text before
// and after it in the same spine items, each with whitespace read as a
// reader shows it. They join into text as it appears in the book, so Find
// can look for the three together. Context stops at the spine item's edge.
func (b *Book) Passage(r Range, n int) (text, before, after string) {
	if r.Start.Spine < 0 || r.End.Spine >= len(b.items) || r.Start.Spine > r.End.Spine {
		return "", "", ""
	}
	_, startOffset := b.resolve(r.Start)
	_, endOffset := b.resolve(r.End)
	var parts []string
	for i := r.Start.Spine; i <= r.End.Spine; i++ {
		c := b.collapseItem(i)
		from, to := 0, len(c.text)
		if i == r.Start.Spine {
			from = c.startIndex(startOffset)
			if from > 0 || n == 0 {
				start := max(0, from-n)
				before = string(c.text[start:from])
				if start == 0 {
					before = strings.TrimLeftFunc(before, unicode.IsSpace)
				}
			}
		}
		if i == r.End.Spine {
			to = max(from, c.index(endOffset))
			end := min(len(c.text), to+n)
			after = string(c.text[to:end])
			if end == len(c.text) {
				after = strings.TrimRightFunc(after, unicode.IsSpace)
			}
		}
		parts = append(parts, string(c.text[from:to]))
	}
	return strings.Join(parts, " "), before, after
}

// Find places the passage text, with before and after around it, where that
// occurs exactly once in the book: it is how a Highlight is found again in a
// copy its place can't be trusted in (ADR 0042). It reports false for no
// match, more than one, or nothing to find, and never guesses.
func (b *Book) Find(text, before, after string) (Range, bool) {
	if strings.TrimSpace(text) == "" {
		return Range{}, false
	}
	rawBefore, rawText := []rune(before), []rune(text)
	needle := collapse(append(append(append([]rune{}, rawBefore...), rawText...), []rune(after)...), nil)
	textStart := needle.index(len(rawBefore))
	textEnd := needle.index(len(rawBefore) + len(rawText))
	if textEnd <= textStart {
		return Range{}, false
	}
	var found Range
	matches := 0
	for i, c := range b.collapsedItems() {
		for at := 0; at+len(needle.text) <= len(c.text); at++ {
			if !slices.Equal(c.text[at:at+len(needle.text)], needle.text) {
				continue
			}
			matches++
			if matches > 1 {
				return Range{}, false
			}
			found = Range{
				Start: b.place(i, c.at[at+textStart], true),
				End:   b.place(i, c.endOffset(at+textEnd-1), true),
			}
		}
	}
	return found, matches == 1
}

// FractionOf is how far through the book's text p is, from 0 to 1, as
// AtPercentage counts it.
func (b *Book) FractionOf(p Place) float64 {
	total, before := 0, 0
	for i, it := range b.items {
		if i < p.Spine {
			before += it.length()
		}
		total += it.length()
	}
	if total == 0 || p.Spine < 0 || p.Spine >= len(b.items) {
		return 0
	}
	_, offset := b.resolve(p)
	return min(1, float64(before+offset)/float64(total))
}

// ItemPath is spine item i's content document's path in the archive, or ""
// for an item b doesn't have.
func (b *Book) ItemPath(i int) string {
	if i < 0 || i >= len(b.items) {
		return ""
	}
	return b.items[i].path
}

// ItemCount is how many spine items b has.
func (b *Book) ItemCount() int {
	return len(b.items)
}

// IDOffset is where the element with id starts in spine item i's text, as a
// link to it lands.
func (b *Book) IDOffset(i int, id string) (int, bool) {
	if i < 0 || i >= len(b.items) || b.items[i].body == nil || id == "" {
		return 0, false
	}
	el := b.items[i].html.find(func(n *node) bool { return n.id() == id })
	if el == nil {
		return 0, false
	}
	return el.start, true
}

// Fingerprint identifies b's exact content: its spine, and each content
// document's path, elements, attributes, and text, as its reader sees them.
// A place is exact only in a copy whose fingerprint is the one it was made
// in (ADR 0042). A File and the Generated File Shisho delivers of it share
// one; a KePub of it, with Kobo's markup, or a File whose text is split into
// documents differently, has another.
func (b *Book) Fingerprint() string {
	b.fingerprintOnce.Do(func() {
		h := sha256.New()
		fmt.Fprintf(h, "spine %s %v\n", b.spineSteps, b.itemSteps)
		for _, it := range b.items {
			fmt.Fprintf(h, "item %q\n", it.path)
			if it.html != nil {
				hashNode(h, it.html)
			}
		}
		b.fingerprint = hex.EncodeToString(h.Sum(nil))
	})
	return b.fingerprint
}

func hashNode(h hash.Hash, n *node) {
	if n.isText() {
		fmt.Fprintf(h, "%q\n", string(n.text))
		return
	}
	names := make([]string, 0, len(n.attrs))
	for name := range n.attrs {
		names = append(names, name)
	}
	slices.Sort(names)
	fmt.Fprintf(h, "<%s", n.name)
	for _, name := range names {
		fmt.Fprintf(h, " %s=%q", name, n.attrs[name])
	}
	h.Write([]byte(">\n"))
	for _, c := range n.children {
		hashNode(h, c)
	}
	h.Write([]byte("</>\n"))
}

// Advance is the place n code points after p in its spine item, no further
// than the item's end.
func (b *Book) Advance(p Place, n int) Place {
	it, offset := b.resolve(p)
	if it == nil {
		return p
	}
	return b.place(p.Spine, offset+n, p.Exact)
}
