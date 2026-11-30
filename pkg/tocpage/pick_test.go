package tocpage

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPick(t *testing.T) {
	t.Parallel()

	counting := []string{"The Storm 4", "Ashes 12", "Smoke 20"}
	tests := []struct {
		name       string
		candidates [][]string
		want       int
		wantClear  bool
	}{
		{name: "pages that count up", candidates: [][]string{counting}, want: 0, wantClear: true},
		{name: "too few numbered rows", candidates: [][]string{{"The Storm 4", "Ashes 12"}}, want: 0, wantClear: false},
		{name: "pages out of order", candidates: [][]string{{"The Storm 4", "Ashes 2", "Smoke 20", "Fire 31"}}, want: 0, wantClear: false},
		{name: "a page that couldn't be read", candidates: [][]string{{"The Storm 4", "Ashes " + unreadable + "fF", "Smoke 20", "Fire 31"}}, want: 0, wantClear: false},
		{name: "the candidate that parses better", candidates: [][]string{{"The Storm Ashes Smoke 4"}, counting}, want: 1, wantClear: true},
		{name: "a tie keeps the first", candidates: [][]string{counting, {"Fire 4", "Rain 12", "Mist 20"}}, want: 0, wantClear: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			candidates := make([][]Ordered, len(tt.candidates))
			for i, c := range tt.candidates {
				candidates[i] = orderedTexts([][]string{c})[0]
			}
			got, isClear := Pick(candidates)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantClear, isClear)
		})
	}
}
