package mp3_test

import (
	"bytes"
	"io"
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/mp3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A stream of frames reads back one frame at a time, each with its length
// in samples, and ends cleanly at its last frame.
func TestFrameReader_ReadsEachFrame(t *testing.T) {
	t.Parallel()
	stream := testgen.SilentMP3(3)
	r := mp3.NewFrameReader(bytes.NewReader(stream))
	var total int
	for range 3 {
		frame, samples, rate, err := r.Next()
		require.NoError(t, err)
		assert.Len(t, frame, 417)
		assert.Equal(t, 1152, samples)
		assert.Equal(t, 44100, rate)
		total += len(frame)
	}
	frame, _, _, err := r.Next()
	require.ErrorIs(t, err, io.EOF)
	assert.Nil(t, frame)
	assert.Equal(t, len(stream), total)
}

// A stream cut inside a frame, or holding something other than frames, is
// an error rather than a clean end.
func TestFrameReader_RejectsWhatIsntFrames(t *testing.T) {
	t.Parallel()
	for name, stream := range map[string][]byte{
		"cut short":  testgen.SilentMP3(2)[:600],
		"not frames": []byte("ID3 this is not audio at all"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := mp3.NewFrameReader(bytes.NewReader(stream))
			var err error
			for err == nil {
				_, _, _, err = r.Next()
			}
			require.Error(t, err)
			assert.NotErrorIs(t, err, io.EOF)
		})
	}
}
