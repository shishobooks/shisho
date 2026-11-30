package tocpage

import (
	"math"
	"sort"
	"strings"
	"unicode"
)

// Char is one character of a PDF page's text layer, with its box on the
// page as rendered.
type Char struct {
	Rune rune
	Box  Box
}

// TextLayer is a PDF page's text layer: its characters in the order the PDF
// draws them, whitespace included, and the page's size in any unit, so a
// gap across the page can be measured against a line's height.
type TextLayer struct {
	Width, Height float64
	Chars         []Char
}

// splitGap is how wide a gap between two characters of a line, in line
// heights, splits it into two lines. Gaps between words and leader dots are
// a fraction of a line high; a column gutter, or the space before a page
// number set far to the right, is wider. Line order joins a title and its
// page number back together, and keeps columns apart.
const splitGap = 0.8

// spaceGap is how wide a gap, in line heights, reads as a space when the
// text layer has no space character there.
const spaceGap = 0.2

// sameSpot is how close, in line heights, a character drawn twice sits to
// itself, as a PDF drawing text twice, slightly apart, to look bold. It's
// never more than half the character's width, so a row of leader dots
// isn't read as one dot drawn over and over.
const sameSpot = 0.1

// textRun is a line being built, measured in the page's units.
type textRun struct {
	text                     strings.Builder
	left, top, right, bottom float64
}

func (r *textRun) height() float64 { return r.bottom - r.top }

// Lines returns the page's lines, top to bottom and left to right, each
// with its box as a client's text recognition sends it, ready for Order.
// Characters on one baseline join into a line until a gap wider than a
// word's, so characters at the same height in different columns never
// join. With an area, only the characters inside it are read.
func (t TextLayer) Lines(area *Box) []Line {
	if t.Width <= 0 || t.Height <= 0 {
		return []Line{}
	}
	var runs []*textRun
	var current *textRun
	space := false
	seen := map[rune][]Box{}
	for _, c := range t.Chars {
		if unicode.IsSpace(c.Rune) {
			space = true
			continue
		}
		if !unicode.IsPrint(c.Rune) || c.Box.Bottom <= c.Box.Top || c.Box.Right < c.Box.Left {
			continue
		}
		if area != nil && !inside(c.Box, *area) {
			continue
		}
		box := Box{Left: c.Box.Left * t.Width, Top: c.Box.Top * t.Height, Right: c.Box.Right * t.Width, Bottom: c.Box.Bottom * t.Height}
		if drawnBefore(seen[c.Rune], box) {
			continue
		}
		seen[c.Rune] = append(seen[c.Rune], box)

		if current != nil && continues(current, box) {
			if space || box.Left-current.right > spaceGap*lineHeight(current, box) {
				current.text.WriteByte(' ')
			}
			current.text.WriteRune(c.Rune)
			current.right = math.Max(current.right, box.Right)
			current.top = math.Min(current.top, box.Top)
			current.bottom = math.Max(current.bottom, box.Bottom)
		} else {
			current = &textRun{left: box.Left, top: box.Top, right: box.Right, bottom: box.Bottom}
			current.text.WriteRune(c.Rune)
			runs = append(runs, current)
		}
		space = false
	}

	lines := make([]Line, 0, len(runs))
	for _, r := range readingOrder(joinPieces(runs)) {
		lines = append(lines, Line{Text: r.text.String(), Box: Box{
			Left:   r.left / t.Width,
			Top:    r.top / t.Height,
			Right:  r.right / t.Width,
			Bottom: r.bottom / t.Height,
		}})
	}
	return lines
}

// readingOrder sorts runs top to bottom, and runs on one line left to
// right, so the lines a client outlines are numbered as they read.
func readingOrder(runs []*textRun) []*textRun {
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].top+runs[i].bottom < runs[j].top+runs[j].bottom })
	out := make([]*textRun, 0, len(runs))
	for start := 0; start < len(runs); {
		end := start + 1
		for end < len(runs) && sameLine(runs[start], runs[end].top, runs[end].bottom) {
			end++
		}
		line := runs[start:end]
		sort.SliceStable(line, func(i, j int) bool { return line[i].left < line[j].left })
		out = append(out, line...)
		start = end
	}
	return out
}

// inside reports whether a character's center lies in area.
func inside(b, area Box) bool {
	x, y := b.centerX(), b.centerY()
	return x >= area.Left && x <= area.Right && y >= area.Top && y <= area.Bottom
}

// drawnBefore reports whether a character sits where the same character was
// already drawn.
func drawnBefore(boxes []Box, box Box) bool {
	tolerance := math.Min(sameSpot*box.height(), (box.Right-box.Left)/2)
	for _, b := range boxes {
		if math.Abs(b.Left-box.Left) <= tolerance && math.Abs(b.Top-box.Top) <= tolerance {
			return true
		}
	}
	return false
}

func lineHeight(r *textRun, box Box) float64 {
	return math.Max(r.height(), box.height())
}

// sameLine reports whether a span from top to bottom sits on r's line: its
// middle within half a line of r's.
func sameLine(r *textRun, top, bottom float64) bool {
	height := math.Max(r.height(), bottom-top)
	return math.Abs((r.top+r.bottom)/2-(top+bottom)/2) <= height/2
}

// continues reports whether a character carries on r: on its line, after
// its end by less than a column gutter, and not far back over it.
func continues(r *textRun, box Box) bool {
	if !sameLine(r, box.Top, box.Bottom) {
		return false
	}
	gap := box.Left - r.right
	height := lineHeight(r, box)
	return gap <= splitGap*height && gap >= -height
}

// joinPieces joins runs that carry on one another but were drawn apart, as
// a PDF that draws each word, or the page numbers after all the titles, on
// its own.
func joinPieces(runs []*textRun) []*textRun {
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].left < runs[j].left })
	var out []*textRun
	for _, r := range runs {
		joined := false
		for _, o := range out {
			gap := r.left - o.right
			if !sameLine(o, r.top, r.bottom) || gap < 0 || gap > splitGap*math.Max(o.height(), r.height()) {
				continue
			}
			if gap > spaceGap*math.Max(o.height(), r.height()) {
				o.text.WriteByte(' ')
			}
			o.text.WriteString(r.text.String())
			o.right = r.right
			o.top = math.Min(o.top, r.top)
			o.bottom = math.Max(o.bottom, r.bottom)
			joined = true
			break
		}
		if !joined {
			out = append(out, r)
		}
	}
	return out
}
