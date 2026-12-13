package bookmatch_test

import (
	"testing"

	"github.com/shishobooks/shisho/pkg/bookmatch"
	"github.com/stretchr/testify/assert"
)

func TestIndex_FindsWhatSameDoes(t *testing.T) {
	t.Parallel()
	keys := []bookmatch.Key{
		key("One Piece (Vol. 2)", ""),
		key("One Piece", ""),
		key("One Piece (Vol. 3)", "", isbn("9781569319024")),
		key("Wanted!", "", isbn("9781569319017")),
		key("One Piece", "", isbn("9781569319017")),
		bookmatch.Prepare(bookmatch.Identity{Title: "One Piece"}),
	}
	lookups := append(keys,
		key("One Piece (Vol. 3)", ""),
		key("Something Else", "", isbn("9781569319017")),
		bookmatch.Prepare(bookmatch.Identity{Title: "One Piece", Authors: []string{"Someone Else"}}),
	)
	index := bookmatch.NewIndex(keys)
	for _, lookup := range lookups {
		var expected []int
		for i, k := range keys {
			if lookup.Same(k) {
				expected = append(expected, i)
			}
		}
		assert.Equal(t, expected, index.Same(lookup))
	}
}
