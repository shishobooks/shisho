package bookmatch_test

import (
	"testing"

	"github.com/shishobooks/shisho/pkg/bookmatch"
	"github.com/stretchr/testify/assert"
)

// lanternRoad is "The Lantern Road" by author, or by no one known when
// author is empty, as Audible's listening history alone names it.
func lanternRoad(author string) bookmatch.Key {
	if author == "" {
		return bookmatch.Prepare(bookmatch.Identity{Title: "The Lantern Road", TitleOnly: true})
	}
	return bookmatch.Prepare(bookmatch.Identity{Title: "The Lantern Road", Authors: []string{author}})
}

// allTogether is partition's answer for n keys all in one group.
func allTogether(n int) map[[2]int]bool {
	out := map[[2]int]bool{}
	for i := range n {
		for j := range n {
			if i != j {
				out[[2]int{i, j}] = true
			}
		}
	}
	return out
}

func key(title, subtitle string, ids ...bookmatch.Identifier) bookmatch.Key {
	return bookmatch.Prepare(bookmatch.Identity{
		Title:       title,
		Subtitle:    subtitle,
		Authors:     []string{"Eiichiro Oda"},
		Identifiers: ids,
	})
}

func isbn(value string) bookmatch.Identifier {
	return bookmatch.Identifier{Type: "isbn_13", Value: value}
}

func TestSame_TitleParts(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		a, b         bookmatch.Key
		expectedSame bool
	}{
		{
			name:         "a Book's series suffix and subtitle against its copy",
			a:            key("One Piece (Vol. 2)", "East Blue"),
			b:            key("One Piece (Vol. 2): East Blue", ""),
			expectedSame: true,
		},
		{
			name:         "a Book's series suffix and subtitle against a bare title",
			a:            key("One Piece (Vol. 2)", "East Blue"),
			b:            key("One Piece", ""),
			expectedSame: true,
		},
		{
			name:         "the suffix after the subtitle",
			a:            key("One Piece (Vol. 2)", "East Blue"),
			b:            key("One Piece: East Blue (Vol. 2)", ""),
			expectedSame: true,
		},
		{
			name:         "a colon inside the series suffix",
			a:            key("One Piece (Shonen Jump: Book 2)", ""),
			b:            key("One Piece", ""),
			expectedSame: true,
		},
		{
			name: "a volume in the suffix against another in the subtitle",
			a:    key("One Piece (Vol. 2)", ""),
			b:    key("One Piece", "Vol. 3"),
		},
		{
			name:         "the same volume in the suffix and the subtitle",
			a:            key("One Piece (Vol. 2)", ""),
			b:            key("One Piece", "Volume 2"),
			expectedSame: true,
		},
		{
			name:         "a numbered edition tag",
			a:            key("One Piece [10th Anniversary Edition]", ""),
			b:            key("One Piece", ""),
			expectedSame: true,
		},
		{
			name:         "two numbered edition tags",
			a:            key("One Piece [10th Anniversary Edition]", ""),
			b:            key("One Piece [25th Anniversary Edition]", ""),
			expectedSame: true,
		},
		{
			name: "a bare volume number in brackets",
			a:    key("One Piece [2]", ""),
			b:    key("One Piece [3]", ""),
		},
		{
			name: "a volume number after a hash",
			a:    key("One Piece [#2]", ""),
			b:    key("One Piece [#3]", ""),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.expectedSame, tc.a.Same(tc.b))
			assert.Equal(t, tc.expectedSame, tc.b.Same(tc.a))
		})
	}
}

// partition is which keys Group put together, as the set of index pairs in
// one group, so two orders of the same keys compare.
func partition(keys []bookmatch.Key, order []int) map[[2]int]bool {
	ordered := make([]bookmatch.Key, len(order))
	for i, k := range order {
		ordered[i] = keys[k]
	}
	groups := bookmatch.Group(ordered)
	together := map[[2]int]bool{}
	for i := range order {
		for j := range order {
			if i != j && groups[i] == groups[j] {
				together[[2]int{order[i], order[j]}] = true
			}
		}
	}
	return together
}

func permutations(n int) [][]int {
	if n == 0 {
		return [][]int{{}}
	}
	var out [][]int
	for _, p := range permutations(n - 1) {
		for i := 0; i <= len(p); i++ {
			q := append(append(append([]int{}, p[:i]...), n-1), p[i:]...)
			out = append(out, q)
		}
	}
	return out
}

func TestGroup_DoesNotDependOnOrder(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		keys     []bookmatch.Key
		expected map[[2]int]bool
	}{
		{
			// A bare title could be either volume, so it joins neither.
			name: "a bare title between two volumes",
			keys: []bookmatch.Key{
				key("One Piece (Vol. 2)", ""),
				key("One Piece", ""),
				key("One Piece (Vol. 3)", ""),
			},
			expected: map[[2]int]bool{},
		},
		{
			name: "a bare title with one volume",
			keys: []bookmatch.Key{
				key("One Piece (Vol. 2)", ""),
				key("One Piece", ""),
				key("One Piece (Vol. 2)", ""),
			},
			expected: map[[2]int]bool{
				{0, 1}: true, {1, 0}: true, {0, 2}: true, {2, 0}: true, {1, 2}: true, {2, 1}: true,
			},
		},
		{
			// Sharing an identifier joins whatever the titles say, so the
			// volume 2 copy and the bare one are one book, and volume 3
			// stays apart.
			name: "an identifier joins before titles do",
			keys: []bookmatch.Key{
				key("One Piece (Vol. 2)", "", isbn("9781569319017")),
				key("One Piece", "", isbn("9781569319017")),
				key("One Piece (Vol. 3)", ""),
				key("One Piece (Vol. 3)", ""),
			},
			expected: map[[2]int]bool{
				{0, 1}: true, {1, 0}: true, {2, 3}: true, {3, 2}: true,
			},
		},
		{
			// With no authors, it could be either author's, so it joins
			// neither, and doesn't make them one.
			name: "a title alone between two authors' books of that title",
			keys: []bookmatch.Key{
				lanternRoad("Ann Leckie"),
				lanternRoad(""),
				lanternRoad("Ida Brook"),
			},
			expected: map[[2]int]bool{},
		},
		{
			name: "a title alone with one author's book of that title",
			keys: []bookmatch.Key{
				lanternRoad("Ann Leckie"),
				lanternRoad(""),
				lanternRoad(""),
				lanternRoad("Ann Leckie"),
			},
			expected: allTogether(4),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, order := range permutations(len(tc.keys)) {
				assert.Equal(t, tc.expected, partition(tc.keys, order), "order %v", order)
			}
		})
	}
}
