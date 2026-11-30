// Package tocpage turns the lines read from a File's table of contents pages
// into chapter rows: it puts each page's lines in reading order, parses
// titles and Printed pages out of them, and works out the starting Page
// offset. Every client sends the lines its own text recognition read, so
// the rules live here once (ADR 0030).
package tocpage

import (
	"math"
	"sort"
	"strings"
)

// Box is where a line sits on its page, as fractions of the page's width
// and height measured from its top left corner.
type Box struct {
	Left, Top, Right, Bottom float64
}

func (b Box) centerX() float64 { return (b.Left + b.Right) / 2 }
func (b Box) centerY() float64 { return (b.Top + b.Bottom) / 2 }
func (b Box) height() float64  { return b.Bottom - b.Top }

// Line is one line of text read from a page.
type Line struct {
	Text string
	Box  Box
	// sources are the indexes of the lines given to Order that this one
	// was made from.
	sources []int
}

// Ordered is a line of a page in reading order, and the indexes of the
// lines given to Order it was made from.
type Ordered struct {
	Text  string
	Lines []int
}

// join appends b to a, as text after a space and as sources.
func (a *Line) join(b Line) {
	a.Text += " " + b.Text
	a.sources = append(a.sources, b.sources...)
}

// minGutterWidth is the narrowest strip of empty space that splits a page
// into columns, as a fraction of the page's width. Narrower gaps are the
// spaces between words.
const minGutterWidth = 0.015

// folioMargin is how close to the top or bottom of the page, as a fraction
// of its height, the table of contents page's own page number sits.
const folioMargin = 0.15

// Order returns a page's lines as text in reading order. It splits the page
// into columns at its gutters and reads them left to right, each top to
// bottom, with a line that crosses a gutter between columns of titles (a
// heading across the top) read in vertical order between them. A column of
// only page numbers is joined, line by line, to the column of titles beside
// it, so each title keeps its number, and lines that sit side by side in one
// column are joined into one.
func Order(lines []Line) []Ordered {
	kept := make([]Line, 0, len(lines))
	for i, l := range lines {
		text := strings.Join(strings.Fields(l.Text), " ")
		if text == "" {
			continue
		}
		kept = append(kept, Line{Text: text, Box: l.Box, sources: []int{i}})
	}
	kept = withoutFolios(kept)

	gutters := findGutters(kept)
	columns := make([][]Line, len(gutters)+1)
	var crossing, spanning []Line
	for _, l := range kept {
		if crossesAny(l, gutters) {
			crossing = append(crossing, l)
			continue
		}
		columns[columnAt(l.Box.centerX(), gutters)] = append(columns[columnAt(l.Box.centerX(), gutters)], l)
	}
	spanning = append(spanning, liftHeadings(columns)...)

	layout := newNumberLayout(columns)
	for _, l := range crossing {
		if column, ok := layout.ownColumn(l, gutters); ok {
			columns[column] = append(columns[column], l)
			continue
		}
		spanning = append(spanning, l)
	}
	columns = mergeLabelColumns(layout.join(columns))

	sort.SliceStable(spanning, func(i, j int) bool { return spanning[i].Box.centerY() < spanning[j].Box.centerY() })
	// Each spanning line closes a band: the column rows above it, column by
	// column, then the line itself.
	byBand := make([][]Line, len(spanning)+1)
	for _, column := range columns {
		for _, row := range joinRows(column) {
			band := bandOf(row, spanning)
			byBand[band] = append(byBand[band], row)
		}
	}
	ordered := make([]Ordered, 0, len(kept))
	for band, rows := range byBand {
		for _, row := range rows {
			ordered = append(ordered, Ordered{Text: row.Text, Lines: row.sources})
		}
		if band < len(spanning) {
			ordered = append(ordered, Ordered{Text: spanning[band].Text, Lines: spanning[band].sources})
		}
	}
	return ordered
}

// withoutFolios leaves out the table of contents page's own page number: a page
// number alone at the very top or bottom of the page, near its edge and far
// from the lines next to it. Read as a row's page, it would end a title that
// wraps onto the next table of contents page.
func withoutFolios(lines []Line) []Line {
	if len(lines) < 2 {
		return lines
	}
	top, bottom := 0, 0
	for i, l := range lines {
		if l.Box.Top < lines[top].Box.Top {
			top = i
		}
		if l.Box.Bottom > lines[bottom].Box.Bottom {
			bottom = i
		}
	}
	isFolio := func(i int, below bool) bool {
		folio := lines[i]
		nearEdge := folio.Box.Top >= 1-folioMargin
		if !below {
			nearEdge = folio.Box.Bottom <= folioMargin
		}
		if !nearEdge || !isPageOnly(folio.Text) {
			return false
		}
		gap := math.Inf(1)
		for j, l := range lines {
			if j == i {
				continue
			}
			if below {
				gap = math.Min(gap, folio.Box.Top-l.Box.Bottom)
			} else {
				gap = math.Min(gap, l.Box.Top-folio.Box.Bottom)
			}
		}
		return gap > folio.Box.height()*3
	}
	dropped := map[int]bool{}
	if isFolio(bottom, true) {
		dropped[bottom] = true
	}
	if isFolio(top, false) {
		dropped[top] = true
	}
	kept := make([]Line, 0, len(lines))
	for i, l := range lines {
		if !dropped[i] {
			kept = append(kept, l)
		}
	}
	return kept
}

type gutter struct{ left, right float64 }

// findGutters returns the page's gutters from left to right. A gutter is a
// strip no line starts or ends in, with lines wholly on each side of it,
// that most lines don't cross. A line that does cross one has to reach into
// the columns on both sides, as a heading does; the longest title of a
// ragged column only reaches the strip past its neighbors' ends.
func findGutters(lines []Line) []gutter {
	edges := make([]float64, 0, len(lines)*2)
	for _, l := range lines {
		edges = append(edges, l.Box.Left, l.Box.Right)
	}
	sort.Float64s(edges)

	var gutters []gutter
	for i := 0; i+1 < len(edges); i++ {
		g := gutter{left: edges[i], right: edges[i+1]}
		if g.right-g.left < minGutterWidth || !isGutter(lines, g) {
			continue
		}
		if n := len(gutters); n > 0 && gutters[n-1].right == g.left {
			gutters[n-1].right = g.right
			continue
		}
		gutters = append(gutters, g)
	}
	return gutters
}

func isGutter(lines []Line, g gutter) bool {
	leftEnd, rightStart := math.Inf(-1), math.Inf(1)
	var left, right int
	var crossing []Line
	for _, l := range lines {
		switch {
		case l.Box.Right <= g.left:
			left++
			leftEnd = math.Max(leftEnd, l.Box.Right)
		case l.Box.Left >= g.right:
			right++
			rightStart = math.Min(rightStart, l.Box.Left)
		default:
			crossing = append(crossing, l)
		}
	}
	if left == 0 || right == 0 || len(crossing) >= left+right {
		return false
	}
	for _, l := range crossing {
		if l.Box.Left >= leftEnd || l.Box.Right <= rightStart {
			return false
		}
	}
	return true
}

func crossesAny(l Line, gutters []gutter) bool {
	for _, g := range gutters {
		if crosses(l, g) {
			return true
		}
	}
	return false
}

func crosses(l Line, g gutter) bool { return l.Box.Left < g.left && l.Box.Right > g.right }

// columnAt returns the column x falls in.
func columnAt(x float64, gutters []gutter) int {
	column := 0
	for _, g := range gutters {
		if x >= g.right {
			column++
		}
	}
	return column
}

// liftHeadings takes a heading or footer out of the columns: the only line
// of its column, above or below every line of the other columns, as a
// heading centered over one column is. A line with its own page is an entry,
// not a heading, so it stays. It returns the lines it took.
func liftHeadings(columns [][]Line) []Line {
	var lifted []Line
	for i, column := range columns {
		if len(column) != 1 || isPageOnly(column[0].Text) || hasPage(column[0].Text) {
			continue
		}
		l := column[0]
		above, below, others := true, true, false
		for j, other := range columns {
			if j == i {
				continue
			}
			for _, o := range other {
				others = true
				above = above && l.Box.Bottom <= o.Box.Top
				below = below && l.Box.Top >= o.Box.Bottom
			}
		}
		if others && (above || below) {
			lifted = append(lifted, l)
			columns[i] = nil
		}
	}
	return lifted
}

// numberLayout says which columns are only page numbers and which column of
// titles each joins. A number column next to titles on one side only, as
// two columns' numbers along their inner edges are, joins that side.
// Otherwise numbers sit to the right of their titles unless the page's first
// column is numbers. A number column to the left of titles that also have
// numbers on their right holds chapter numbers, which go before the title.
type numberLayout struct {
	isNumbers []bool
	// preferred and other are the title columns a number column joins, in
	// the order it tries them, or -1.
	preferred, other []int
	hasTitles        bool
}

func newNumberLayout(columns [][]Line) numberLayout {
	n := len(columns)
	layout := numberLayout{isNumbers: make([]bool, n), preferred: make([]int, n), other: make([]int, n)}
	for i, column := range columns {
		layout.isNumbers[i] = isNumberColumn(column)
		layout.hasTitles = layout.hasTitles || (!layout.isNumbers[i] && len(column) > 0)
	}
	isTitles := func(i int) bool { return i >= 0 && i < n && !layout.isNumbers[i] && len(columns[i]) > 0 }
	nearest := func(i, step int) int {
		for j := i + step; j >= 0 && j < n; j += step {
			if isTitles(j) {
				return j
			}
		}
		return -1
	}
	titlesAfter := n > 0 && layout.isNumbers[0]
	for i := range columns {
		layout.preferred[i], layout.other[i] = -1, -1
		if !layout.isNumbers[i] {
			continue
		}
		left, right := nearest(i, -1), nearest(i, 1)
		switch {
		case isTitles(i-1) && !isTitles(i+1):
			layout.preferred[i], layout.other[i] = left, right
		case isTitles(i+1) && !isTitles(i-1), titlesAfter:
			layout.preferred[i], layout.other[i] = right, left
		default:
			layout.preferred[i], layout.other[i] = left, right
		}
	}
	return layout
}

// isNumberColumn reports whether a column holds page numbers: all of them,
// or at least two thirds with the rest short scraps, as text recognition
// makes of a number it can't read ("fF" for 27).
func isNumberColumn(column []Line) bool {
	pages, scraps := 0, 0
	for _, l := range column {
		switch {
		case isPageOnly(l.Text):
			pages++
		case isScrap(l.Text):
			scraps++
		default:
			return false
		}
	}
	return pages > 0 && (scraps == 0 || (pages >= 2 && pages*3 >= len(column)*2))
}

// isScrap reports whether text is too short to be a title: one short token.
func isScrap(text string) bool {
	return !strings.Contains(text, " ") && len([]rune(text)) <= 5
}

// ownColumn returns the column of titles a line belongs to when the only
// gutters it crosses lie between that column and its own page numbers, as
// a long title read together with its number does.
func (layout numberLayout) ownColumn(l Line, gutters []gutter) (int, bool) {
	crossedAny := false
	for k, g := range gutters {
		if !crosses(l, g) {
			continue
		}
		crossedAny = true
		inner := (layout.isNumbers[k+1] && layout.preferred[k+1] == k) ||
			(layout.isNumbers[k] && layout.preferred[k] == k+1)
		if !inner {
			return 0, false
		}
	}
	if !crossedAny {
		return 0, false
	}
	column := columnAt(l.Box.Left, gutters)
	if layout.isNumbers[column] {
		column = columnAt(l.Box.Right, gutters)
	}
	if layout.isNumbers[column] {
		return 0, false
	}
	return column, true
}

// join joins each number column to its titles and drops it. Each number
// joins the line at its height that has no number yet, in the column it
// prefers or else the other: after a title on its left, before a title on
// its right. A scrap that should have been a number is marked unreadable. A
// number that matches no line stays as a line of its own, and a page with
// no column of titles keeps its numbers where they are.
func (layout numberLayout) join(columns [][]Line) [][]Line {
	if !layout.hasTitles {
		return columns
	}
	// A title takes one number after it and one before it. One read with its
	// page already has the one after it.
	paged := make([]map[int]bool, len(columns))
	chaptered := make([]map[int]bool, len(columns))
	for i, column := range columns {
		paged[i], chaptered[i] = map[int]bool{}, map[int]bool{}
		for r, l := range column {
			paged[i][r] = hasPage(l.Text)
		}
	}

	for i, column := range columns {
		if !layout.isNumbers[i] {
			continue
		}
		for _, number := range column {
			if !isPageOnly(number.Text) {
				number.Text = unreadable + number.Text
			}
			target, row := -1, -1
			for _, side := range []int{layout.preferred[i], layout.other[i]} {
				if side < 0 {
					continue
				}
				taken := paged[side]
				if side > i {
					taken = chaptered[side]
				}
				if r := lineAtHeight(columns[side], number, taken); r >= 0 {
					target, row = side, r
					break
				}
			}
			if target < 0 {
				target = layout.preferred[i]
				if target < 0 {
					target = layout.other[i]
				}
				columns[target] = append(columns[target], number)
				continue
			}
			if target > i {
				columns[target][row].Text = number.Text + " " + columns[target][row].Text
				columns[target][row].sources = append(columns[target][row].sources, number.sources...)
				chaptered[target][row] = true
			} else {
				columns[target][row].join(number)
				paged[target][row] = true
			}
		}
	}

	kept := make([][]Line, 0, len(columns))
	for i, column := range columns {
		if !layout.isNumbers[i] {
			kept = append(kept, column)
		}
	}
	return kept
}

// mergeLabelColumns joins a column of labels to the column of titles beside
// it, line by line, as "NUMBER 37" printed apart from "A TOTAL MISMATCH!!! 7".
// Two neighboring columns are one column of rows when their lines sit at the
// same heights and only one of them has page numbers: at least half its
// lines, against at most a fifth of the other's. Two columns of rows side by
// side each have their own, give or take a number recognition missed.
func mergeLabelColumns(columns [][]Line) [][]Line {
	for i := 0; i+1 < len(columns); i++ {
		left, right := columns[i], columns[i+1]
		l, r := numberedShare(left), numberedShare(right)
		labels := (l >= 0.5 && r <= 0.2) || (r >= 0.5 && l <= 0.2)
		if len(left) == 0 || len(right) == 0 || !labels || !aligned(left, right) {
			continue
		}
		merged := append([]Line(nil), left...)
		joined := map[int]bool{}
		for _, l := range right {
			if r := lineAtHeight(merged, l, joined); r >= 0 {
				merged[r].join(l)
				merged[r].Box.Right = math.Max(merged[r].Box.Right, l.Box.Right)
				joined[r] = true
				continue
			}
			merged = append(merged, l)
		}
		columns = append(append(columns[:i:i], merged), columns[i+2:]...)
		i--
	}
	return columns
}

// numberedShare is the share of a column's lines that carry a page.
func numberedShare(column []Line) float64 {
	if len(column) == 0 {
		return 0
	}
	numbered := 0
	for _, l := range column {
		if hasPage(l.Text) || hasLeadingPage(l.Text) {
			numbered++
		}
	}
	return float64(numbered) / float64(len(column))
}

// aligned reports whether most lines of the shorter column sit at the height
// of a line in the other.
func aligned(a, b []Line) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	matched := 0
	for _, l := range a {
		if lineAtHeight(b, l, nil) >= 0 {
			matched++
		}
	}
	return matched*5 >= len(a)*3
}

// lineAtHeight returns the index of the line in column nearest the height
// of l, within about half a line, leaving out the lines in skip, or -1 when
// none is.
func lineAtHeight(column []Line, l Line, skip map[int]bool) int {
	best, bestDistance := -1, math.Inf(1)
	for i, candidate := range column {
		if skip[i] {
			continue
		}
		distance := math.Abs(candidate.Box.centerY() - l.Box.centerY())
		tolerance := math.Max(candidate.Box.height(), l.Box.height()) * 0.6
		if distance <= tolerance && distance < bestDistance {
			best, bestDistance = i, distance
		}
	}
	return best
}

// joinRows sorts a column's lines top to bottom and joins those sitting
// side by side, left to right, into one.
func joinRows(column []Line) []Line {
	sorted := append([]Line(nil), column...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Box.centerY() < sorted[j].Box.centerY() })

	var rows [][]Line
	for _, l := range sorted {
		if n := len(rows); n > 0 {
			last := rows[n-1][len(rows[n-1])-1]
			tolerance := math.Min(last.Box.height(), l.Box.height()) * 0.5
			if math.Abs(last.Box.centerY()-l.Box.centerY()) <= tolerance {
				rows[n-1] = append(rows[n-1], l)
				continue
			}
		}
		rows = append(rows, []Line{l})
	}

	joined := make([]Line, 0, len(rows))
	for _, row := range rows {
		sort.SliceStable(row, func(i, j int) bool { return row[i].Box.Left < row[j].Box.Left })
		texts := make([]string, len(row))
		var sources []int
		box := row[0].Box
		for i, l := range row {
			texts[i] = l.Text
			sources = append(sources, l.sources...)
			box.Top = math.Min(box.Top, l.Box.Top)
			box.Bottom = math.Max(box.Bottom, l.Box.Bottom)
			box.Right = math.Max(box.Right, l.Box.Right)
		}
		joined = append(joined, Line{Text: strings.Join(texts, " "), Box: box, sources: sources})
	}
	return joined
}

// bandOf counts the spanning lines above l: l is read after them.
func bandOf(l Line, spanning []Line) int {
	return sort.Search(len(spanning), func(i int) bool { return spanning[i].Box.centerY() >= l.Box.centerY() })
}
