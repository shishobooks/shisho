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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/errors"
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

// toneTracks makes an MP3 Track in dir of each tone, an ffmpeg sine source.
func toneTracks(t *testing.T, dir string, tones ...string) []*models.FileTrack {
	t.Helper()
	var tracks []*models.FileTrack
	for i, tone := range tones {
		path := filepath.Join(dir, "Track "+strconv.Itoa(i+1)+".mp3")
		out, err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", tone+":r=44100",
			"-ac", "2", "-c:a", "libmp3lame", "-b:a", "128k", path).CombinedOutput()
		require.NoError(t, err, string(out))
		rate, channels, bitrate := 44100, 2, 128000
		tracks = append(tracks, &models.FileTrack{Filepath: path, SampleRateHz: &rate, Channels: &channels, BitrateBps: &bitrate})
	}
	return tracks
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
	tracks := toneTracks(t, dir, "sine=f=440:d=3.3", "sine=f=660:d=2.71", "sine=f=330:d=2.2")
	var concat []string
	for _, track := range tracks {
		concat = append(concat, "-i", track.Filepath)
	}
	want := pcm(t, nil, append(concat, "-filter_complex", "concat=n=3:v=0:a=1")...)

	var out bytes.Buffer
	audio, err := encodeInParts(t.Context(), tracks, &out, 16)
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

// failingWriter fails every write once it has taken limit bytes.
type failingWriter struct {
	limit, n int
	err      error
}

func (f *failingWriter) Write(p []byte) (int, error) {
	if f.n+len(p) > f.limit {
		return 0, f.err
	}
	f.n += len(p)
	return len(p), nil
}

// When the output fails partway, while parts are still being sent, that
// failure is the transcode's, not the stop it brings on in the parts.
func TestEncodeInParts_ReportsTheOutputsFailure(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tracks := toneTracks(t, t.TempDir(), "sine=f=440:d=20")
	full := errors.New("the disk is full")
	// Which stop comes first is a race, so it runs a few times.
	for range 8 {
		_, err := encodeInParts(t.Context(), tracks, &failingWriter{limit: 20 << 10, err: full}, 128)
		require.ErrorIs(t, err, full)
	}
}

// sentWriter counts what is written to it.
type sentWriter struct{ n atomic.Int64 }

func (c *sentWriter) Write(p []byte) (int, error) {
	c.n.Add(int64(len(p)))
	return len(p), nil
}

// takePipelines takes n turns to transcode in parts, and gives them back
// when the test ends.
func takePipelines(t *testing.T, n int) []func() {
	t.Helper()
	var releases []func()
	for range n {
		release, err := acquirePipeline(t.Context())
		require.NoError(t, err)
		// A failed assertion mustn't keep the turn from the tests after.
		release = sync.OnceFunc(release)
		t.Cleanup(release)
		releases = append(releases, release)
	}
	return releases
}

// Only so many transcodes in parts run at once. One waiting for its turn
// runs no ffmpeg and holds no audio, so a queue of downloads can't take
// the server's memory. Its Track is missing, so an ffmpeg started early
// fails at once. It takes every turn, so it doesn't run in parallel.
func TestEncodeInParts_WaitsItsTurnBeforeItStarts(t *testing.T) {
	testgen.SkipIfNoFFmpeg(t)
	tracks := toneTracks(t, t.TempDir(), "sine=f=440:d=3")
	require.NoError(t, os.Remove(tracks[0].Filepath))
	releases := takePipelines(t, cap(pipelines))

	done := make(chan error, 1)
	go func() {
		_, err := encodeInParts(t.Context(), tracks, &sentWriter{}, 16)
		done <- err
	}()
	require.Never(t, func() bool { return len(done) > 0 }, time.Second, 10*time.Millisecond, "ffmpeg ran before its turn")
	releases[0]()
	select {
	case err := <-done:
		require.Error(t, err, "it ran once a turn freed, and found the Track missing")
	case <-time.After(30 * time.Second):
		t.Fatal("the transcode never ran once a turn freed")
	}
}

// stalledWriter blocks every write until it is let go, as a download
// whose client stops reading does.
type stalledWriter struct {
	stalled chan struct{}
	letGo   chan struct{}
	once    sync.Once
}

func (s *stalledWriter) Write(p []byte) (int, error) {
	s.once.Do(func() { close(s.stalled) })
	<-s.letGo
	return len(p), nil
}

// A transcode whose output stops being taken gives up its turn until it
// is taken again, so stalled downloads can't keep every other transcode
// from starting. It takes every turn, so it doesn't run in parallel.
func TestEncodeInParts_StalledOutputGivesUpItsTurn(t *testing.T) {
	testgen.SkipIfNoFFmpeg(t)
	tracks := toneTracks(t, t.TempDir(), "sine=f=440:d=3")
	takePipelines(t, cap(pipelines)-1)

	out := &stalledWriter{stalled: make(chan struct{}), letGo: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		_, err := encodeInParts(t.Context(), tracks, out, 16)
		done <- err
	}()
	select {
	case <-out.stalled:
	case <-time.After(30 * time.Second):
		t.Fatal("the transcode never wrote")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	release, err := acquirePipeline(ctx)
	require.NoError(t, err, "the stalled transcode gave up its turn")

	close(out.letGo)
	release()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(30 * time.Second):
		t.Fatal("the transcode never finished once its output was taken")
	}
}
