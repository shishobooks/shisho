package bookmatch

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTitleCache_ParsesEachTitleOnce(t *testing.T) {
	t.Parallel()
	cache := newTitleCache(2)

	first := cache.get("One Piece (Vol. 2)", "East Blue")
	assert.Equal(t, parseTitle("One Piece (Vol. 2)", "East Blue"), first)
	assert.Equal(t, first, cache.get("One Piece (Vol. 2)", "East Blue"))
	assert.Len(t, cache.titles, 1)

	// The subtitle is part of the key.
	assert.NotEqual(t, first, cache.get("One Piece (Vol. 2)", "Romance Dawn"))
	assert.Len(t, cache.titles, 2)

	// Past its limit, it starts again rather than growing.
	cache.get("Dune", "")
	assert.Len(t, cache.titles, 1)
}
