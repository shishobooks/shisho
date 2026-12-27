package books

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Tags order Tracks only when every Track has a track number, every Track
// or none has a disc number, and no pair repeats; otherwise their paths do.
func TestTrackPlayOrder(t *testing.T) {
	t.Parallel()
	n := func(v int) *int { return &v }
	paths := []string{"b.mp3", "a.mp3"}
	for _, tc := range []struct {
		name          string
		discs, tracks []*int
		byTags        bool
	}{
		{"discs and tracks", []*int{n(1), n(1)}, []*int{n(2), n(1)}, true},
		{"track numbers alone", []*int{nil, nil}, []*int{n(2), n(1)}, true},
		{"a repeated track number", []*int{nil, nil}, []*int{n(1), n(1)}, false},
		{"a track number missing", []*int{n(1), n(1)}, []*int{n(1), nil}, false},
		{"a disc missing", []*int{n(1), nil}, []*int{n(1), n(2)}, false},
		{"a repeated pair", []*int{n(1), n(1)}, []*int{n(1), n(1)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			order, byTags := TrackPlayOrder(tc.discs, tc.tracks, paths)
			assert.Equal(t, tc.byTags, byTags)
			// Tags and paths both put the second first here.
			assert.Equal(t, []int{1, 0}, order)
		})
	}
	order, byTags := TrackPlayOrder([]*int{n(1)}, []*int{n(1)}, []string{"a.mp3"})
	assert.False(t, byTags, "one Track")
	assert.Equal(t, []int{0}, order)
	order, _ = TrackPlayOrder([]*int{n(2), n(1)}, []*int{n(1), n(9)}, []string{"a.mp3", "b.mp3"})
	assert.Equal(t, []int{1, 0}, order, "disc before track")
}
