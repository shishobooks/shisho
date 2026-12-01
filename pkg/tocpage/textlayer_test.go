package tocpage

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// layerWidth and layerHeight are the test page's size in points, US Letter.
const (
	layerWidth  = 612.0
	layerHeight = 792.0
)

// typed returns text's characters as a text layer gives them, starting at
// left and top (fractions of the page) in a 12 point font: each character
// half the font size wide, a space between words as a space character with
// no width of its own.
func typed(text string, left, top float64) []Char {
	const size = 12.0
	advance := size * 0.5 / layerWidth
	height := size * 1.2 / layerHeight
	var chars []Char
	x := left
	for _, r := range text {
		chars = append(chars, Char{Rune: r, Box: Box{Left: x, Top: top, Right: x + advance, Bottom: top + height}})
		x += advance
	}
	return chars
}

// layer joins runs of characters into a text layer, in the order given.
func layer(runs ...[]Char) TextLayer {
	var chars []Char
	for _, run := range runs {
		chars = append(chars, run...)
	}
	return TextLayer{Width: layerWidth, Height: layerHeight, Chars: chars}
}

func lineTexts(lines []Line) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = l.Text
	}
	return out
}

func TestTextLayerLines(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		layer TextLayer
		area  *Box
		want  []string
	}{
		{
			name:  "words with spaces and leader dots stay one line",
			layer: layer(typed("The Storm .......... 4", 0.1, 0.2)),
			want:  []string{"The Storm .......... 4"},
		},
		{
			name: "lines come back top to bottom, whatever order the layer has them in",
			layer: layer(
				typed("Ashes 9", 0.1, 0.3),
				typed("CONTENTS", 0.4, 0.05),
				typed("The Storm 4", 0.1, 0.2),
			),
			want: []string{"CONTENTS", "The Storm 4", "Ashes 9"},
		},
		{
			name: "two columns at the same height never join",
			layer: layer(
				typed("One 4", 0.10, 0.2),
				typed("Five 40", 0.55, 0.2),
				typed("Two 12", 0.10, 0.25),
				typed("Six 52", 0.55, 0.25),
			),
			want: []string{"One 4", "Five 40", "Two 12", "Six 52"},
		},
		{
			name: "two columns drawn as one run of text still split at the gutter",
			layer: layer(
				typed("One 4", 0.10, 0.2),
				// No space character between the columns, only empty page.
				typed("Five 40", 0.20, 0.2),
			),
			want: []string{"One 4", "Five 40"},
		},
		{
			name: "a page number far to the right stays with its title",
			layer: layer(
				typed("The Storm", 0.1, 0.2),
				typed("4", 0.85, 0.2),
				typed("Ashes", 0.1, 0.25),
				typed("12", 0.84, 0.25),
			),
			want: []string{"The Storm 4", "Ashes 12"},
		},
		{
			name: "two columns of titles and right-aligned numbers split between the columns",
			layer: layer(
				typed("One", 0.10, 0.2), typed("4", 0.40, 0.2),
				typed("Five", 0.55, 0.2), typed("40", 0.85, 0.2),
				typed("Two", 0.10, 0.25), typed("12", 0.40, 0.25),
				typed("Six", 0.55, 0.25), typed("52", 0.85, 0.25),
			),
			want: []string{"One 4", "Five 40", "Two 12", "Six 52"},
		},
		{
			name: "chapter numbers set apart on the left stay with their titles",
			layer: layer(
				typed("1", 0.10, 0.2), typed("The Storm 4", 0.2, 0.2),
				typed("2", 0.10, 0.25), typed("Ashes 12", 0.2, 0.25),
			),
			want: []string{"1 The Storm 4", "2 Ashes 12"},
		},
		{
			name: "two columns with chapter numbers set apart before titles that have their pages",
			layer: layer(
				typed("1", 0.08, 0.2), typed("The Storm .... 3", 0.14, 0.2),
				typed("4", 0.55, 0.2), typed("Somewhere Else .... 21", 0.61, 0.2),
				typed("2", 0.08, 0.25), typed("Ashes .... 9", 0.14, 0.25),
				typed("5", 0.55, 0.25), typed("Embers .... 30", 0.61, 0.25),
			),
			want: []string{"1 The Storm .... 3", "4 Somewhere Else .... 21", "2 Ashes .... 9", "5 Embers .... 30"},
		},
		{
			name: "a gutter narrower than a line between two columns still splits them",
			layer: layer(
				// About 10 points apart, less than a line of 12 point text.
				typed("Part A .... 1", 0.10, 0.2), typed("Next A .... 4", 0.10+(13*6+10)/layerWidth, 0.2),
				typed("Part B .... 2", 0.10, 0.25), typed("Next B .... 5", 0.10+(13*6+10)/layerWidth, 0.25),
			),
			want: []string{"Part A .... 1", "Next A .... 4", "Part B .... 2", "Next B .... 5"},
		},
		{
			name: "text outside the page as rendered isn't read",
			layer: layer(
				typed("The Storm 4", 0.1, 0.2),
				typed("Hidden 9", 0.1, 1.05),
				typed("Off the side 3", -0.4, 0.3),
			),
			want: []string{"The Storm 4"},
		},
		{
			name: "a word drawn in pieces joins without a space",
			layer: layer(
				typed("Sto", 0.1, 0.2),
				typed("rm", 0.1+3*6/layerWidth, 0.2),
			),
			want: []string{"Storm"},
		},
		{
			name: "a gap a space wide is a space, with no space character",
			layer: layer(
				typed("The", 0.1, 0.2),
				typed("Storm", 0.1+4*6/layerWidth, 0.2),
			),
			want: []string{"The Storm"},
		},
		{
			name: "text drawn twice to look bold is read once",
			layer: layer(
				typed("The Storm 4", 0.1, 0.2),
				typed("The Storm 4", 0.1+0.5/layerWidth, 0.2),
			),
			want: []string{"The Storm 4"},
		},
		{
			name: "leader dots close together are all read",
			layer: layer(func() []Char {
				// Dots a quarter of the font size wide, side by side.
				var chars []Char
				for i := 0; i < 6; i++ {
					left := 0.3 + float64(i)*3/layerWidth
					chars = append(chars, Char{Rune: '.', Box: Box{Left: left, Top: 0.2, Right: left + 3/layerWidth, Bottom: 0.2 + 14.4/layerHeight}})
				}
				return append(typed("Storm", 0.25, 0.2), chars...)
			}()),
			want: []string{"Storm......"},
		},
		{
			name:  "a page of only whitespace has no lines",
			layer: layer(typed("   \r\n ", 0.1, 0.2)),
			want:  []string{},
		},
		{
			name: "an area keeps only the text inside it",
			layer: layer(
				typed("CONTENTS", 0.4, 0.05),
				typed("The Storm 4", 0.1, 0.2),
				typed("Ashes 9", 0.1, 0.3),
				typed("Page footer", 0.1, 0.95),
			),
			area: &Box{Left: 0.05, Top: 0.15, Right: 0.6, Bottom: 0.4},
			want: []string{"The Storm 4", "Ashes 9"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, lineTexts(tt.layer.Lines(tt.area)))
		})
	}
}

// Each line's box covers its characters, as fractions of the page.
func TestTextLayerLinesBoxes(t *testing.T) {
	t.Parallel()
	lines := layer(typed("The Storm", 0.1, 0.2)).Lines(nil)
	if assert.Len(t, lines, 1) {
		assert.InDelta(t, 0.1, lines[0].Box.Left, 1e-9)
		assert.InDelta(t, 0.2, lines[0].Box.Top, 1e-9)
		assert.InDelta(t, 0.1+9*6/layerWidth, lines[0].Box.Right, 1e-9)
		assert.InDelta(t, 0.2+14.4/layerHeight, lines[0].Box.Bottom, 1e-9)
	}
}

// Read from the text layer, a two-column page comes out of line order
// column by column, each title with its own page.
func TestTextLayerLinesInOrder(t *testing.T) {
	t.Parallel()
	lines := layer(
		typed("CONTENTS", 0.45, 0.05),
		typed("One ....... 4", 0.10, 0.2),
		typed("Five ....... 40", 0.55, 0.2),
		typed("Two ....... 12", 0.10, 0.25),
		typed("Six ....... 52", 0.55, 0.25),
		typed("Three ..... 20", 0.10, 0.3),
		typed("Seven ..... 60", 0.55, 0.3),
	).Lines(nil)
	assert.Equal(t, []string{
		"CONTENTS",
		"One ....... 4", "Two ....... 12", "Three ..... 20",
		"Five ....... 40", "Six ....... 52", "Seven ..... 60",
	}, texts(Order(lines)))

	// Page numbers set apart from their titles, along each column's right
	// edge, are lines of their own that line order pairs back up.
	lines = layer(
		typed("CONTENTS", 0.45, 0.05),
		typed("One", 0.10, 0.2), typed("4", 0.40, 0.2),
		typed("Five", 0.55, 0.2), typed("40", 0.85, 0.2),
		typed("Two", 0.10, 0.25), typed("12", 0.40, 0.25),
		typed("Six", 0.55, 0.25), typed("52", 0.85, 0.25),
	).Lines(nil)
	assert.Equal(t, []string{"CONTENTS", "One 4", "Two 12", "Five 40", "Six 52"}, texts(Order(lines)))
}
