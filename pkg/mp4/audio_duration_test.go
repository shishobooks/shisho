package mp4

import (
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The audio's own length, whatever chapters the file has.
func TestAudioSampleDuration(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	path := testgen.GenerateM4B(t, t.TempDir(), "book.m4b", testgen.M4BOptions{
		Duration: 3, SampleRate: 44100, Channels: 1,
		Chapters: []testgen.M4BChapter{{Title: "One", Start: 0}, {Title: "Two", Start: 2}},
	})
	got, err := AudioSampleDuration(path)
	require.NoError(t, err)
	assert.InDelta(t, 3, got.Seconds(), 0.1)
}
