package filegen

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pcm decodes the audio ffmpeg reads with args to 16-bit samples at 44.1
// kHz in stereo.
func pcm(t *testing.T, stdin []byte, args ...string) []int16 {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "ffmpeg", append(append([]string{"-v", "error"}, args...),
		"-ar", "44100", "-ac", "2", "-f", "s16le", "pipe:1")...)
	cmd.Stdin = bytes.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	require.NoError(t, err, stderr.String())
	samples := make([]int16, len(out)/2)
	require.NoError(t, binary.Read(bytes.NewReader(out), binary.LittleEndian, samples))
	return samples
}

// A transcode encoded in parts sounds as one encoder's would: frame for
// frame as long, in time with its source from the first sample, and
// without a gap or a click where the parts meet.
func TestEncodeInParts(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := t.TempDir()
	// Tones that change from Track to Track, of lengths that aren't whole
	// frames, cut into parts of 16 frames: over 20 places where parts meet.
	var tracks []*models.FileTrack
	var concat []string
	for i, tone := range []string{"sine=f=440:d=3.3", "sine=f=660:d=2.71", "sine=f=330:d=2.2"} {
		path := filepath.Join(dir, "Track "+strconv.Itoa(i+1)+".mp3")
		out, err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", tone+":r=44100",
			"-ac", "2", "-c:a", "libmp3lame", "-b:a", "128k", path).CombinedOutput()
		require.NoError(t, err, string(out))
		rate, channels, bitrate := 44100, 2, 128000
		tracks = append(tracks, &models.FileTrack{Filepath: path, SampleRateHz: &rate, Channels: &channels, BitrateBps: &bitrate})
		concat = append(concat, "-i", path)
	}
	want := pcm(t, nil, append(concat, "-filter_complex", "concat=n=3:v=0:a=1")...)

	var out bytes.Buffer
	audio, err := encodeInParts(context.Background(), tracks, &out, 16)
	require.NoError(t, err)
	require.NoError(t, audio.WriteIndex(&out, &mp4.Metadata{Title: "T"}))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "out.m4b"), out.Bytes(), 0o600))
	got := pcm(t, nil, "-i", filepath.Join(dir, "out.m4b"))

	// Raw AAC can't say where the audio ends in its last frame, so up to a
	// frame of the encoder's padding follows it.
	require.GreaterOrEqual(t, len(got), len(want), "no frame is missing")
	assert.Less(t, len(got)-len(want), 2*1024, "no frame is doubled")
	const block = 2 * 1024
	worst := math.Inf(1)
	worstAt := 0
	for start := 0; start+block <= len(want); start += block {
		var signal, noise float64
		for i := start; i < start+block; i++ {
			signal += float64(want[i]) * float64(want[i])
			d := float64(got[i]) - float64(want[i])
			noise += d * d
		}
		if snr := 10 * math.Log10(signal/max(noise, 1)); snr < worst {
			worst, worstAt = snr, start/2
		}
	}
	// One encoder's worst stretch of these tones is about 31 dB; a frame
	// out of place, or parts encoded without the audio around them, brings
	// one down near 0.
	assert.Greater(t, worst, 25.0, "the worst stretch, at sample %d, is as clean as the rest", worstAt)
}
