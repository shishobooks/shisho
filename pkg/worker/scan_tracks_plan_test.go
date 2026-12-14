package worker

import (
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
)

func TestTrackChapterTitle(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "Tagged", trackChapterTitle("/b/01 Name.mp3", " Tagged "))
	assert.Equal(t, "The Beginning", trackChapterTitle("/b/01 - The Beginning.mp3", ""))
	assert.Equal(t, "Chapter 3", trackChapterTitle("/b/003. Chapter 3.mp3", ""))
	// A name that is only a number keeps it.
	assert.Equal(t, "07", trackChapterTitle("/b/07.mp3", ""))
}

// Tags order Tracks only when every Track has both a disc and a track
// number and no pair repeats.
func TestByTags(t *testing.T) {
	t.Parallel()
	n := func(v int) *int { return &v }
	track := func(disc, num *int) *diskTrack {
		return &diskTrack{track: &models.FileTrack{DiscNumber: disc, TrackNumber: num}}
	}
	assert.True(t, byTags([]*diskTrack{track(n(1), n(2)), track(n(1), n(1))}))
	assert.False(t, byTags([]*diskTrack{track(nil, n(2)), track(nil, n(1))}), "track numbers alone")
	assert.False(t, byTags([]*diskTrack{track(n(1), n(1)), track(nil, n(2))}), "a disc missing")
	assert.False(t, byTags([]*diskTrack{track(n(1), n(1)), track(n(1), n(1))}), "a repeated pair")
	assert.False(t, byTags([]*diskTrack{track(n(1), n(1))}), "one Track")
}
