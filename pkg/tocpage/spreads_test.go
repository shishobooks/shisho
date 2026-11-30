package tocpage

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSpreads(t *testing.T) {
	t.Parallel()

	page := Size{Width: 900, Height: 1291}
	spread := Size{Width: 1800, Height: 1291}
	tests := []struct {
		name  string
		sizes []Size
		want  []int
	}{
		{name: "pages twice as wide as the rest", sizes: []Size{page, page, spread, page, page, spread, page}, want: []int{2, 5}},
		{name: "a book of landscape pages has none", sizes: []Size{spread, spread, spread, spread}, want: nil},
		{name: "a slightly wider page isn't one", sizes: []Size{page, {Width: 1000, Height: 1291}, page, page}, want: nil},
		{name: "a page of unknown size isn't one", sizes: []Size{page, {}, page, spread}, want: []int{3}},
		{name: "too few pages to tell", sizes: []Size{page, spread}, want: nil},
		{name: "as many spreads as pages", sizes: []Size{page, spread, page, spread}, want: []int{1, 3}},
		// A spread holds two portrait pages, so it's wider than tall.
		{name: "narrow inserts among portrait pages", sizes: []Size{{400, 1000}, {400, 1000}, {400, 1000}, {700, 1000}, {700, 1000}, {700, 1000}, {700, 1000}, {700, 1000}}, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, Spreads(tt.sizes))
		})
	}
}

func TestPageMap(t *testing.T) {
	t.Parallel()

	// Ten pages; page 2 (0-indexed) is a spread, so it holds positions 3
	// and 4, and page 3 is position 5.
	pages := NewPageMap(10, []int{2})
	assert.Equal(t, 1, pages.Position(0))
	assert.Equal(t, 3, pages.Position(2))
	assert.Equal(t, 5, pages.Position(3))
	assert.Equal(t, 12, pages.Position(10), "past the last page")

	assert.Equal(t, 0, pages.Page(1))
	assert.Equal(t, 2, pages.Page(3))
	assert.Equal(t, 2, pages.Page(4), "the spread's second half")
	assert.Equal(t, 3, pages.Page(5))
	assert.Equal(t, 9, pages.Page(11))
	assert.Equal(t, 10, pages.Page(12), "past the last page")
	assert.Equal(t, -1, pages.Page(0), "before the first page")

	none := NewPageMap(5, nil)
	for p := 1; p <= 6; p++ {
		assert.Equal(t, p-1, none.Page(p))
		assert.Equal(t, p, none.Position(p-1))
	}
}

func TestStartingOffsetCountsSpreads(t *testing.T) {
	t.Parallel()

	// A spread before the table of contents page (index 4) moves the first
	// chapter's position on by one.
	rows := []Row{{Title: "The Storm", Number: number(1)}}
	assert.Equal(t, 5, StartingOffset(rows, 4, NewPageMap(40, nil)))
	assert.Equal(t, 6, StartingOffset(rows, 4, NewPageMap(40, []int{2})))
}
