package worker

import (
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
)

func TestTrackChapterTitle(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "Tagged", trackChapterTitle("/b/01 Name.mp3", " Tagged ", 0))
	assert.Equal(t, "The Beginning", trackChapterTitle("/b/01 - The Beginning.mp3", "", 0))
	assert.Equal(t, "Chapter 3", trackChapterTitle("/b/003. Chapter 3.mp3", "", 0))
	// A name that is only a number keeps it.
	assert.Equal(t, "07", trackChapterTitle("/b/07.mp3", "", 0))
	// An organized name is a Track number, not a chapter name; a title tag
	// still wins.
	assert.Equal(t, "Track 3", trackChapterTitle("/b/Title {N} - 03.mp3", "", 3))
	assert.Equal(t, "Tagged", trackChapterTitle("/b/Title {N} - 03.mp3", "Tagged", 3))
}

// Names in the organized `Title {Narrator} - NN` pattern give Track numbers
// only when every Track of the File shares the name before the number.
func TestOrganizedTrackNumbers(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []int{1, 2, 10}, organizedTrackNumbers([]string{
		"/b/The Title {Nan} - 01.mp3", "/b/The Title {Nan} - 02.mp3", "/b/The Title {Nan} - 10.mp3",
	}))
	assert.Equal(t, []int{1, 2}, organizedTrackNumbers([]string{"/b/Book - 01.mp3", "/b/Book - 02.mp3"}))
	assert.Equal(t, []int{1, 2}, organizedTrackNumbers([]string{"/b/Book - 01 {Ned}.mp3", "/b/Book - 02 {Ned}.mp3"}), "split Files combined again")
	assert.Nil(t, organizedTrackNumbers([]string{"/b/Book - 01.mp3", "/b/Other - 02.mp3"}), "different names")
	assert.Nil(t, organizedTrackNumbers([]string{"/b/Book - 01.mp3", "/b/02 Chapter.mp3"}), "one name isn't organized")
	assert.Nil(t, organizedTrackNumbers([]string{"/b/Book - 01.mp3"}), "one Track")
}

// Tags order Tracks only when every Track has a track number, every Track
// or none has a disc number, and no pair repeats.
func TestByTags(t *testing.T) {
	t.Parallel()
	n := func(v int) *int { return &v }
	track := func(disc, num *int) *diskTrack {
		return &diskTrack{track: &models.FileTrack{DiscNumber: disc, TrackNumber: num}}
	}
	assert.True(t, byTags([]*diskTrack{track(n(1), n(2)), track(n(1), n(1))}))
	assert.True(t, byTags([]*diskTrack{track(nil, n(2)), track(nil, n(1))}), "track numbers alone")
	assert.False(t, byTags([]*diskTrack{track(nil, n(1)), track(nil, n(1))}), "a repeated track number")
	assert.False(t, byTags([]*diskTrack{track(n(1), n(1)), track(n(1), nil)}), "a track number missing")
	assert.False(t, byTags([]*diskTrack{track(n(1), n(1)), track(nil, n(2))}), "a disc missing")
	assert.False(t, byTags([]*diskTrack{track(n(1), n(1)), track(n(1), n(1))}), "a repeated pair")
	assert.False(t, byTags([]*diskTrack{track(n(1), n(1))}), "one Track")
}
