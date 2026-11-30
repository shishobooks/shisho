package tocpage

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// at builds a line whose box spans left to right, one line tall from top.
func at(text string, left, top, right float64) Line {
	return Line{Text: text, Box: Box{Left: left, Top: top, Right: right, Bottom: top + 0.03}}
}

// texts returns the text of each ordered line.
func texts(ordered []Ordered) []string {
	out := make([]string, len(ordered))
	for i, o := range ordered {
		out[i] = o.Text
	}
	return out
}

// Each ordered line says which of the given lines it was made from, so a
// row can be tied to the lines on the page.
func TestOrderKeepsWhichLinesEachCameFrom(t *testing.T) {
	t.Parallel()
	got := Order([]Line{
		at("CONTENTS", 0.40, 0.05, 0.60),
		at("Ashes", 0.10, 0.25, 0.30),
		at("The Storm", 0.10, 0.20, 0.30),
		at("4", 0.88, 0.20, 0.90),
		at("  ", 0.10, 0.50, 0.30),
		at("12", 0.88, 0.25, 0.90),
	})
	assert.Equal(t, []Ordered{
		{Text: "CONTENTS", Lines: []int{0}},
		{Text: "The Storm 4", Lines: []int{2, 3}},
		{Text: "Ashes 12", Lines: []int{1, 5}},
	}, got)
}

func TestOrder(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		lines []Line
		want  []string
	}{
		{
			name: "two columns given in mixed order",
			lines: []Line{
				at("Five 40", 0.55, 0.20, 0.90),
				at("One 4", 0.05, 0.20, 0.42),
				at("Six 52", 0.55, 0.25, 0.88),
				at("Two 12", 0.05, 0.25, 0.44),
				at("Three 20", 0.05, 0.30, 0.40),
				at("Seven 60", 0.55, 0.30, 0.91),
				at("Four 31", 0.05, 0.35, 0.43),
			},
			want: []string{"One 4", "Two 12", "Three 20", "Four 31", "Five 40", "Six 52", "Seven 60"},
		},
		{
			name: "a heading across two columns and a footer under them",
			lines: []Line{
				at("One 4", 0.05, 0.20, 0.42),
				at("Three 20", 0.55, 0.20, 0.90),
				at("CONTENTS", 0.30, 0.05, 0.70),
				at("Two 12", 0.05, 0.25, 0.44),
				at("Four 31", 0.55, 0.25, 0.88),
				at("Printed in somewhere far away", 0.20, 0.90, 0.80),
			},
			want: []string{"CONTENTS", "One 4", "Two 12", "Three 20", "Four 31", "Printed in somewhere far away"},
		},
		{
			name: "a heading between two parts of two columns",
			lines: []Line{
				at("One 4", 0.05, 0.10, 0.42),
				at("Two 12", 0.55, 0.10, 0.90),
				at("PART TWO ACROSS THE PAGE", 0.25, 0.30, 0.75),
				at("Three 20", 0.05, 0.40, 0.42),
				at("Four 31", 0.55, 0.40, 0.90),
			},
			want: []string{"One 4", "Two 12", "PART TWO ACROSS THE PAGE", "Three 20", "Four 31"},
		},
		{
			name: "right-aligned page numbers far from their titles",
			lines: []Line{
				at("The Storm", 0.10, 0.20, 0.30),
				at("4", 0.88, 0.20, 0.90),
				at("A Long Way From Home", 0.10, 0.25, 0.50),
				at("18", 0.87, 0.25, 0.90),
				at("Ashes", 0.10, 0.30, 0.22),
				at("102", 0.86, 0.30, 0.90),
			},
			want: []string{"The Storm 4", "A Long Way From Home 18", "Ashes 102"},
		},
		{
			name: "right-aligned page numbers in two columns",
			lines: []Line{
				at("One", 0.05, 0.20, 0.20),
				at("4", 0.40, 0.20, 0.42),
				at("Three", 0.55, 0.20, 0.70),
				at("20", 0.88, 0.20, 0.91),
				at("Two", 0.05, 0.25, 0.18),
				at("12", 0.40, 0.25, 0.42),
				at("Four", 0.55, 0.25, 0.68),
				at("31", 0.88, 0.25, 0.91),
			},
			want: []string{"One 4", "Two 12", "Three 20", "Four 31"},
		},
		{
			name: "right-aligned page numbers in two columns under a heading",
			lines: []Line{
				at("CONTENTS", 0.35, 0.05, 0.65),
				at("The Storm", 0.08, 0.20, 0.28),
				at("1", 0.38, 0.20, 0.40),
				at("Embers", 0.60, 0.20, 0.73),
				at("25", 0.88, 0.20, 0.92),
				at("Ashes", 0.08, 0.25, 0.20),
				at("9", 0.38, 0.25, 0.40),
				at("Fire", 0.60, 0.25, 0.68),
				at("33", 0.88, 0.25, 0.92),
				at("Smoke", 0.08, 0.30, 0.22),
				at("17", 0.36, 0.30, 0.40),
				at("Rain", 0.60, 0.30, 0.69),
				at("41", 0.88, 0.30, 0.92),
			},
			want: []string{"CONTENTS", "The Storm 1", "Ashes 9", "Smoke 17", "Embers 25", "Fire 33", "Rain 41"},
		},
		{
			name: "page numbers along the inner edges of two columns",
			lines: []Line{
				at("The Storm", 0.05, 0.20, 0.30),
				at("4", 0.40, 0.20, 0.42),
				at("20", 0.58, 0.20, 0.61),
				at("The Rescue", 0.70, 0.20, 0.95),
				at("Ashes", 0.05, 0.25, 0.20),
				at("12", 0.40, 0.25, 0.43),
				at("31", 0.58, 0.25, 0.61),
				at("Fire", 0.70, 0.25, 0.80),
			},
			want: []string{"The Storm 4", "Ashes 12", "20 The Rescue", "31 Fire"},
		},
		{
			name: "only page numbers in columns, between titles that cross them",
			lines: []Line{
				at("A Title Across the Left", 0.05, 0.10, 0.50),
				at("4", 0.10, 0.20, 0.12),
				at("20", 0.80, 0.20, 0.83),
				at("5", 0.10, 0.25, 0.12),
				at("21", 0.80, 0.25, 0.83),
				at("6", 0.10, 0.30, 0.12),
				at("22", 0.80, 0.30, 0.83),
				at("A Title Across the Right", 0.30, 0.50, 0.95),
			},
			want: []string{"A Title Across the Left", "4", "5", "6", "20", "21", "22", "A Title Across the Right"},
		},
		{
			name: "one column under a centered heading, page numbers far right",
			lines: []Line{
				at("Contents", 0.42, 0.05, 0.58),
				at("The Storm", 0.12, 0.20, 0.30),
				at("1", 0.86, 0.20, 0.88),
				at("Ashes", 0.12, 0.25, 0.22),
				at("19", 0.86, 0.25, 0.88),
				at("Into the Fire", 0.12, 0.30, 0.36),
				at("33", 0.86, 0.30, 0.88),
			},
			want: []string{"Contents", "The Storm 1", "Ashes 19", "Into the Fire 33"},
		},
		{
			name: "one column under a centered book title, page numbers far right",
			lines: []Line{
				at("The Book of Ashes", 0.40, 0.05, 0.60),
				at("The Storm", 0.12, 0.20, 0.30),
				at("1", 0.86, 0.20, 0.88),
				at("Ashes", 0.12, 0.25, 0.22),
				at("19", 0.86, 0.25, 0.88),
				at("Into the Fire", 0.12, 0.30, 0.36),
				at("33", 0.86, 0.30, 0.88),
			},
			want: []string{"The Book of Ashes", "The Storm 1", "Ashes 19", "Into the Fire 33"},
		},
		{
			name: "a title read with its number in a column of split ones",
			lines: []Line{
				at("One", 0.05, 0.20, 0.20),
				at("4", 0.40, 0.20, 0.42),
				at("Three", 0.55, 0.20, 0.70),
				at("20", 0.88, 0.20, 0.91),
				at("A Much Longer Title 12", 0.05, 0.25, 0.42),
				at("Four", 0.55, 0.25, 0.68),
				at("31", 0.88, 0.25, 0.91),
				at("Two", 0.05, 0.30, 0.18),
				at("15", 0.40, 0.30, 0.42),
				at("Five", 0.55, 0.30, 0.68),
				at("40", 0.88, 0.30, 0.91),
			},
			want: []string{"One 4", "A Much Longer Title 12", "Two 15", "Three 20", "Four 31", "Five 40"},
		},
		{
			name: "chapter numbers on the left and page numbers on the right",
			lines: []Line{
				at("1", 0.05, 0.20, 0.07),
				at("The Storm", 0.20, 0.20, 0.40),
				at("4", 0.88, 0.20, 0.90),
				at("2", 0.05, 0.25, 0.07),
				at("Ashes", 0.20, 0.25, 0.30),
				at("12", 0.88, 0.25, 0.91),
			},
			want: []string{"1 The Storm 4", "2 Ashes 12"},
		},
		{
			name: "the table of contents page's own number at its foot is left out",
			lines: []Line{
				at("The Storm 4", 0.10, 0.20, 0.85),
				at("A Title That Wraps", 0.10, 0.25, 0.60),
				at("vii", 0.48, 0.92, 0.52),
			},
			want: []string{"The Storm 4", "A Title That Wraps"},
		},
		{
			name: "a page number on the last row's next line is kept",
			lines: []Line{
				at("The Storm", 0.10, 0.20, 0.40),
				at("4", 0.10, 0.24, 0.12),
				at("Epilogue", 0.10, 0.28, 0.40),
				at("200", 0.10, 0.32, 0.15),
			},
			want: []string{"The Storm", "4", "Epilogue", "200"},
		},
		{
			name: "chapter numbers on the left and page numbers a little above their titles",
			lines: []Line{
				at("1", 0.05, 0.20, 0.07),
				at("The Storm", 0.20, 0.20, 0.40),
				at("4", 0.88, 0.19, 0.90),
				at("2", 0.05, 0.30, 0.07),
				at("Ashes", 0.20, 0.30, 0.30),
				at("12", 0.88, 0.29, 0.91),
			},
			want: []string{"1 The Storm 4", "2 Ashes 12"},
		},
		{
			name: "a page number already on a title keeps the next number off it",
			lines: []Line{
				at("One 4", 0.05, 0.20, 0.30),
				at("Two", 0.05, 0.25, 0.20),
				at("12", 0.40, 0.25, 0.42),
				at("Three", 0.55, 0.20, 0.70),
				at("20", 0.88, 0.20, 0.91),
				at("Four", 0.55, 0.25, 0.70),
				at("31", 0.88, 0.25, 0.91),
			},
			want: []string{"One 4", "Two 12", "Three 20", "Four 31"},
		},
		{
			name: "a page number on its own line partway down the page is kept",
			lines: []Line{
				at("The Storm 4", 0.10, 0.20, 0.85),
				at("Afterword", 0.10, 0.25, 0.40),
				at("200", 0.10, 0.45, 0.15),
			},
			want: []string{"The Storm 4", "Afterword", "200"},
		},
		{
			name: "a column with one numbered entry stays a column",
			lines: []Line{
				at("One 4", 0.05, 0.20, 0.40),
				at("Two 12", 0.05, 0.25, 0.40),
				at("Three 24", 0.55, 0.15, 0.90),
			},
			want: []string{"One 4", "Two 12", "Three 24"},
		},
		{
			name: "a misread number in a column of page numbers",
			lines: []Line{
				at("Chapter 35 Whiteout", 0.26, 0.60, 0.49),
				at("7", 0.72, 0.60, 0.73),
				at("Chapter 36 Father and Son", 0.26, 0.64, 0.56),
				at("fF", 0.71, 0.64, 0.73),
				at("Chapter 37 The Eight", 0.26, 0.68, 0.49),
				at("47", 0.71, 0.68, 0.73),
			},
			want: []string{"Chapter 35 Whiteout 7", "Chapter 36 Father and Son " + unreadable + "fF", "Chapter 37 The Eight 47"},
		},
		{
			name: "a column of labels beside the titles",
			lines: []Line{
				at("NUMBER 37", 0.22, 0.49, 0.35),
				at("A TOTAL MISMATCH!!!", 0.38, 0.49, 0.63),
				at("7", 0.74, 0.49, 0.75),
				at("NUMBER 38", 0.22, 0.52, 0.35),
				at("ON YOUR MARK", 0.38, 0.52, 0.58),
				at("27", 0.74, 0.52, 0.76),
				at("PREVIEWS", 0.22, 0.55, 0.32),
				at("182", 0.74, 0.55, 0.77),
			},
			want: []string{"NUMBER 37 A TOTAL MISMATCH!!! 7", "NUMBER 38 ON YOUR MARK 27", "PREVIEWS 182"},
		},
		{
			name: "page numbers, then labels, then titles",
			lines: []Line{
				at("003", 0.37, 0.10, 0.40),
				at("episode.26", 0.45, 0.10, 0.56),
				at("Fish Story", 0.64, 0.10, 0.74),
				at("023", 0.37, 0.15, 0.40),
				at("episode.27", 0.45, 0.15, 0.56),
				at("After-School Boys", 0.64, 0.15, 0.82),
				at("151", 0.37, 0.20, 0.40),
				at("I'm Stuck On Soga!", 0.64, 0.20, 0.83),
			},
			want: []string{"003 episode.26 Fish Story", "023 episode.27 After-School Boys", "151 I'm Stuck On Soga!"},
		},
		{
			name: "left-aligned page numbers far from their titles",
			lines: []Line{
				at("4", 0.05, 0.20, 0.07),
				at("The Storm", 0.40, 0.20, 0.60),
				at("p. 18", 0.05, 0.25, 0.10),
				at("A Long Way From Home", 0.40, 0.25, 0.80),
			},
			want: []string{"4 The Storm", "p. 18 A Long Way From Home"},
		},
		{
			name: "a single column with a wide gap between title and number",
			lines: []Line{
				at("The Storm ............................ 4", 0.10, 0.20, 0.90),
				at("18", 0.87, 0.25, 0.90),
				at("A Long Way", 0.10, 0.25, 0.35),
				at("Ashes ................................ 102", 0.10, 0.30, 0.90),
			},
			want: []string{"The Storm ............................ 4", "A Long Way 18", "Ashes ................................ 102"},
		},
		{
			name: "a page with no gutter",
			lines: []Line{
				at("Ashes 102", 0.10, 0.30, 0.80),
				at("The Storm 4", 0.10, 0.20, 0.85),
				at("A Long Way From Home 18", 0.10, 0.25, 0.90),
			},
			want: []string{"The Storm 4", "A Long Way From Home 18", "Ashes 102"},
		},
		{
			name: "blank lines are left out",
			lines: []Line{
				at("  ", 0.10, 0.10, 0.80),
				at("The Storm 4", 0.10, 0.20, 0.85),
			},
			want: []string{"The Storm 4"},
		},
		{
			name:  "no lines",
			lines: nil,
			want:  []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, texts(Order(tt.lines)))
		})
	}
}
