package tocpage

import (
	"sort"
)

// Size is a page's width and height, in any unit, or zero when unknown.
type Size struct {
	Width, Height float64
}

// spreadRatio is how much wider for its height than the book's typical page
// a page has to be to hold two printed pages side by side.
const spreadRatio = 1.5

// Spreads returns the 0-indexed pages that hold two printed pages side by
// side, as a manga's two-page spread stored as one image: pages at least
// half again as wide for their height as the book's typical page, the
// narrowest quarter of its pages, so a book with as many spreads as single
// pages still has them. A book of landscape pages has no spreads, since
// every page is typical, and a spread is wider than tall, since it holds
// two portrait pages. It needs at least three pages of known size to tell.
func Spreads(sizes []Size) []int {
	var ratios []float64
	for _, s := range sizes {
		if s.Width > 0 && s.Height > 0 {
			ratios = append(ratios, s.Width/s.Height)
		}
	}
	if len(ratios) < 3 {
		return nil
	}
	sort.Float64s(ratios)
	typical := ratios[len(ratios)/4]

	var spreads []int
	for i, s := range sizes {
		if s.Width > 0 && s.Height > 0 && s.Width >= s.Height && s.Width/s.Height >= typical*spreadRatio {
			spreads = append(spreads, i)
		}
	}
	return spreads
}

// PageMap turns a File's pages into printed positions and back. Each page
// is one position, counted from 1 as page numbers are shown, except a
// spread, which is two. A Printed page plus the Page offset is a position.
type PageMap struct {
	// starts[i] is the first position of page i; starts[count] is the
	// position after the last page.
	starts []int
}

// NewPageMap maps count pages with spreads at the given 0-indexed pages.
func NewPageMap(count int, spreads []int) PageMap {
	isSpread := make(map[int]bool, len(spreads))
	for _, s := range spreads {
		isSpread[s] = true
	}
	starts := make([]int, count+1)
	starts[0] = 1
	for i := 0; i < count; i++ {
		width := 1
		if isSpread[i] {
			width = 2
		}
		starts[i+1] = starts[i] + width
	}
	return PageMap{starts: starts}
}

// Position is the first printed position of 0-indexed page, which may be
// past the last page.
func (m PageMap) Position(page int) int {
	count := len(m.starts) - 1
	switch {
	case page < 0:
		return m.starts[0] + page
	case page > count:
		return m.starts[count] + page - count
	}
	return m.starts[page]
}

// Page is the 0-indexed page that holds printed position. Before the first
// page it's negative, and past the last page it's the File's page count or
// more, counting a page for each position.
func (m PageMap) Page(position int) int {
	count := len(m.starts) - 1
	switch {
	case position < m.starts[0]:
		return position - m.starts[0]
	case position >= m.starts[count]:
		return count + position - m.starts[count]
	}
	// The last page whose first position is at or before position.
	return sort.Search(count, func(i int) bool { return m.starts[i+1] > position })
}
