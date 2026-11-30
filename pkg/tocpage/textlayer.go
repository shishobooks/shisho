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

// pieceGap is how wide a gap between two characters of a line, in line
// heights, ends a piece of it. Gaps between words and leader dots are
// narrower; a column gutter, even a narrow one, or the space before a page
// number set far to the right, is wider. Pieces are joined back into lines
// across every gap but the gutters between columns of titles.
const pieceGap = 0.5

// spaceGap is how wide a gap, in line heights, reads as a space when the
// text layer has no space character there.
const spaceGap = 0.2

// sameSpot is how close, in line heights, a character drawn twice sits to
// itself, as a PDF drawing text twice, slightly apart, to look bold. It's
// never more than half the character's width, so a row of leader dots
// isn't read as one dot drawn over and over.
const sameSpot = 0.1

// textRun is a piece of a line being built, measured in the page's units.
type textRun struct {
	text                     strings.Builder
	left, top, right, bottom float64
}

// Lines returns the page's lines, top to bottom and left to right, each
// with its box as a client's text recognition sends it, ready for Order.
// Characters on one baseline join into a line, title and page number
// alike, but never across a gutter between columns of titles, so
// characters at the same height in different columns stay apart. With an
// area, only the characters inside it are read; characters outside the
// page as rendered, as text past its crop box, never are.
func (t TextLayer) Lines(area *Box) []Line {
	if t.Width <= 0 || t.Height <= 0 {
		return []Line{}
	}
	return joinColumns(t.pieces(area))
}

// pieces returns the page's pieces of lines: characters joined across the
// gaps between words, in reading order.
func (t TextLayer) pieces(area *Box) []Line {
	page := Box{Right: 1, Bottom: 1}
	if area != nil {
		page = *area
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
		if !unicode.IsPrint(c.Rune) || c.Box.Bottom <= c.Box.Top || c.Box.Right < c.Box.Left || !inside(c.Box, page) {
			continue
		}
		box := Box{Left: c.Box.Left * t.Width, Top: c.Box.Top * t.Height, Right: c.Box.Right * t.Width, Bottom: c.Box.Bottom * t.Height}
		if drawnBefore(seen[c.Rune], box) {
			continue
		}
		seen[c.Rune] = append(seen[c.Rune], box)

		if current != nil && continues(current, box) {
			if space || box.Left-current.right > spaceGap*lineHeight(current.box(), box) {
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

	pieces := make([]Line, 0, len(runs))
	for _, r := range joinPieces(runs) {
		pieces = append(pieces, Line{Text: r.text.String(), Box: Box{
			Left:   r.left / t.Width,
			Top:    r.top / t.Height,
			Right:  r.right / t.Width,
			Bottom: r.bottom / t.Height,
		}})
	}
	return pieces
}

// joinColumns joins the pieces on each line, left to right, except across
// a gutter between two columns of titles. A column of page numbers belongs
// with the titles beside it, as line order reads it: those to its left, or
// to its right when there are none.
func joinColumns(pieces []Line) []Line {
	splits := titleGutters(pieces, findGutters(pieces))
	lines := make([]Line, 0, len(pieces))
	for _, row := range rowsOf(pieces) {
		line := row[0]
		for _, next := range row[1:] {
			if splitBetween(line, next, splits) {
				lines = append(lines, line)
				line = next
				continue
			}
			line.Text += " " + next.Text
			line.Box.Top = math.Min(line.Box.Top, next.Box.Top)
			line.Box.Right = math.Max(line.Box.Right, next.Box.Right)
			line.Box.Bottom = math.Max(line.Box.Bottom, next.Box.Bottom)
		}
		lines = append(lines, line)
	}
	return lines
}

// titleGutters returns the gutters between two columns of titles, leaving
// out each gutter between a column of numbers and its titles. Numbers go
// with the titles to their left, as page numbers, unless those titles have
// their own pages and there are titles to their right: then they're the
// right column's chapter numbers.
func titleGutters(pieces []Line, gutters []gutter) []gutter {
	columns := make([][]Line, len(gutters)+1)
	for _, p := range pieces {
		if !crossesAny(p, gutters) {
			c := columnAt(p.Box.centerX(), gutters)
			columns[c] = append(columns[c], p)
		}
	}
	isNumbers := make([]bool, len(columns))
	for i, column := range columns {
		isNumbers[i] = isNumberColumn(column)
	}
	// titlesBeside is the nearest column of titles from i, stepping by step,
	// or -1.
	titlesBeside := func(i, step int) int {
		for j := i + step; j >= 0 && j < len(columns); j += step {
			if len(columns[j]) > 0 && !isNumbers[j] {
				return j
			}
		}
		return -1
	}
	// joinsLeft says whether number column i goes with the titles to its
	// left.
	joinsLeft := func(i int) bool {
		left, right := titlesBeside(i, -1), titlesBeside(i, 1)
		return left >= 0 && (right < 0 || numberedShare(columns[left]) < 0.5)
	}
	var splits []gutter
	for k, g := range gutters {
		left, right := k, k+1
		numbersOfLeft := isNumbers[right] && titlesBeside(right, -1) == left && joinsLeft(right)
		numbersOfRight := isNumbers[left] && titlesBeside(left, 1) == right && !joinsLeft(left)
		if !numbersOfLeft && !numbersOfRight {
			splits = append(splits, g)
		}
	}
	return splits
}

// splitBetween reports whether a gutter lies between two pieces of a line.
func splitBetween(a, b Line, gutters []gutter) bool {
	for _, g := range gutters {
		if g.left >= a.Box.Right && g.right <= b.Box.Left {
			return true
		}
	}
	return false
}

// rowsOf groups pieces into lines, top to bottom, each left to right, so
// the lines a client outlines are numbered as they read.
func rowsOf(pieces []Line) [][]Line {
	sorted := append([]Line(nil), pieces...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Box.centerY() < sorted[j].Box.centerY() })
	var rows [][]Line
	for start := 0; start < len(sorted); {
		end := start + 1
		for end < len(sorted) && onLine(sorted[start].Box, sorted[end].Box) {
			end++
		}
		row := sorted[start:end]
		sort.SliceStable(row, func(i, j int) bool { return row[i].Box.Left < row[j].Box.Left })
		rows = append(rows, row)
		start = end
	}
	return rows
}

// onLine reports whether two boxes sit on one line: their middles within
// half a line of each other.
func onLine(a, b Box) bool {
	return math.Abs(a.centerY()-b.centerY()) <= math.Max(a.height(), b.height())/2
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

func lineHeight(a, b Box) float64 {
	return math.Max(a.height(), b.height())
}

func (r *textRun) box() Box { return Box{Left: r.left, Top: r.top, Right: r.right, Bottom: r.bottom} }

// continues reports whether a character carries on r: on its line, after
// its end by less than pieceGap, and not far back over it.
func continues(r *textRun, box Box) bool {
	if !onLine(r.box(), box) {
		return false
	}
	gap := box.Left - r.right
	height := lineHeight(r.box(), box)
	return gap <= pieceGap*height && gap >= -height
}

// joinPieces joins runs that carry on one another but were drawn apart, as
// a PDF that draws each word on its own.
func joinPieces(runs []*textRun) []*textRun {
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].left < runs[j].left })
	var out []*textRun
	for _, r := range runs {
		joined := false
		for _, o := range out {
			gap := r.left - o.right
			height := lineHeight(o.box(), r.box())
			if !onLine(o.box(), r.box()) || gap < 0 || gap > pieceGap*height {
				continue
			}
			if gap > spaceGap*height {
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
