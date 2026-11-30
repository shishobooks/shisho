package tocpage

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func numbered(printed string, number int) Row {
	return Row{PrintedPage: printed, Number: &number}
}

func TestLabelsPages(t *testing.T) {
	t.Parallel()

	frontMatter := []string{"Cover", "i", "ii", "iii", "1", "2", "3", "4", "5", "6"}
	tests := []struct {
		name   string
		labels []string
		rows   []Row
		want   []int
	}{
		{
			name:   "Printed pages land on the pages labeled with them",
			labels: frontMatter,
			rows:   []Row{numbered("1", 1), numbered("4", 4), numbered("6", 6)},
			want:   []int{4, 7, 9},
		},
		{
			name:   "a Roman numeral lands on its label, whatever its case",
			labels: frontMatter,
			rows:   []Row{{PrintedPage: "III", Roman: true}, numbered("2", 2)},
			want:   []int{3, 5},
		},
		{
			name:   "a corrected page number matches as its number",
			labels: frontMatter,
			rows:   []Row{numbered("l", 1), numbered("5", 5)},
			want:   []int{4, 8},
		},
		{
			name:   "a page number matches a label as printed",
			labels: []string{"Cover", "001", "002", "003"},
			rows:   []Row{numbered("003", 3)},
			want:   []int{3},
		},
		{
			name:   "a page no label names isn't placed",
			labels: frontMatter,
			rows:   []Row{numbered("1", 1), numbered("40", 40), {Title: "Part One", NoPage: true}},
			want:   []int{4, -1, -1},
		},
		{
			name:   "numbering that restarts takes the copy after the row before",
			labels: []string{"1", "2", "3", "1", "2", "3"},
			rows:   []Row{numbered("2", 2), numbered("3", 3), numbered("2", 2)},
			want:   []int{1, 2, 4},
		},
		{
			name:   "noise isn't placed",
			labels: frontMatter,
			rows:   []Row{{PrintedPage: "1", Number: numbered("1", 1).Number, Noise: true}, numbered("2", 2)},
			want:   []int{-1, 5},
		},
		{
			name:   "a PDF without labels places nothing",
			labels: nil,
			rows:   []Row{numbered("1", 1)},
			want:   []int{-1},
		},
		{
			// Labels that only count the pages from the first say what the
			// pages are, not what's printed on them.
			name:   "labels that count every page from 1 place nothing",
			labels: []string{"1", "2", "3", "4", "5"},
			rows:   []Row{numbered("1", 1), numbered("3", 3)},
			want:   []int{-1, -1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, NewLabels(tt.labels).Pages(tt.rows))
		})
	}
}

func TestLabelsPlace(t *testing.T) {
	t.Parallel()
	labels := NewLabels([]string{"Cover", "i", "ii", "1", "2", "3", "4", "5"})
	rows := []Row{{PrintedPage: "ii", Roman: true}, numbered("2", 2), numbered("4", 4)}

	placed, offset, ok := labels.Place(rows, 1, NewPageMap(8, nil))
	assert.True(t, ok)
	assert.Equal(t, []int{2, 4, 6}, placed)
	// Printed page 2 is on the fifth page.
	assert.Equal(t, 3, offset)

	// Labels that put the first chapter on the table of contents page, or
	// before it, aren't what the book prints.
	shifted := NewLabels([]string{"Cover", "1", "2", "3", "4", "5", "6", "7"})
	placed, _, ok = shifted.Place([]Row{numbered("1", 1), numbered("4", 4)}, 2, NewPageMap(8, nil))
	assert.False(t, ok)
	assert.Equal(t, []int{-1, -1}, placed)
}

// A table of contents of only Roman numerals still lands on its labels, with
// no offset from them.
func TestLabelsPlaceRomanOnly(t *testing.T) {
	t.Parallel()
	labels := NewLabels([]string{"Cover", "i", "ii", "iii", "iv", "v", "vi", "1"})
	placed, _, ok := labels.Place([]Row{{PrintedPage: "iv", Roman: true}, {PrintedPage: "vi", Roman: true}}, 2, NewPageMap(8, nil))
	assert.False(t, ok, "no page number to take an offset from")
	assert.Equal(t, []int{4, 6}, placed)
}
