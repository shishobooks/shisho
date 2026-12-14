package natsort

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCompare(t *testing.T) {
	t.Parallel()
	tests := []struct {
		a, b     string
		expected int
	}{
		{"page1", "page2", -1},
		{"page2", "page10", -1},
		{"page10", "page2", 1},
		{"1", "2", -1},
		{"page001", "page002", -1},
		{"page2", "page2", 0},
		{"page", "page1", -1},
		// Equal but for leading zeros: byte order decides.
		{"p01", "p1", -1},
		{"p1", "p01", 1},
		// Every digit run counts, not just the first.
		{"365 Days - c001 - p000.jpg", "365 Days - c001 - p001.jpg", -1},
		{"365 Days - c001 - p001.jpg", "365 Days - c001 - p000.jpg", 1},
		{"365 Days - c001 - p197.jpg", "365 Days - c002 - p000.jpg", -1},
		{"365 Days - c002 - p000.jpg", "365 Days - c001 - p197.jpg", 1},
		{"365 Days - c001 - p002-p003.jpg", "365 Days - c001 - p004.jpg", -1},
		// Case matters: uppercase sorts first.
		{"Page2", "page1", -1},
		{"page1", "Page2", 1},
	}

	for _, tt := range tests {
		t.Run(tt.a+"_vs_"+tt.b, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.expected, Compare(tt.a, tt.b))
		})
	}
}

func TestCompareFold(t *testing.T) {
	t.Parallel()
	tests := []struct {
		a, b     string
		expected int
	}{
		{"page2", "Page10", -1},
		{"Page10", "page2", 1},
		{"page1", "Page2", -1},
		{"Page2", "page1", 1},
		// Equal but for case: byte order decides, so the order is total.
		{"Part 1", "part 1", -1},
		{"part 1", "Part 1", 1},
		{"part 1", "part 1", 0},
		{"p01", "P1", -1},
		{"Ärger 2", "ärger 10", -1},
	}

	for _, tt := range tests {
		t.Run(tt.a+"_vs_"+tt.b, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.expected, CompareFold(tt.a, tt.b))
		})
	}

	t.Run("sorts like a file browser", func(t *testing.T) {
		t.Parallel()
		names := []string{"Part 10.mp3", "part 2.mp3", "Part 1.mp3", "CD2/01.mp3", "CD1/10.mp3", "CD1/9.mp3"}
		slices.SortFunc(names, CompareFold)
		assert.Equal(t, []string{"CD1/9.mp3", "CD1/10.mp3", "CD2/01.mp3", "Part 1.mp3", "part 2.mp3", "Part 10.mp3"}, names)
	})
}
