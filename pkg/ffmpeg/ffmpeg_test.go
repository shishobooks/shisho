package ffmpeg

import (
	"context"
	"io"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Override swaps the process-wide binary and the transcode limiter is
// process-wide too, so these tests run one at a time.

func TestAvailable_FollowsTheBinaryOnPath(t *testing.T) {
	restore := Override("shisho-no-such-ffmpeg")
	assert.False(t, Available(), "a binary missing from PATH is unavailable")
	restore()

	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	assert.True(t, Available())
	assert.Equal(t, "ffmpeg", Binary())
}

func discard(r io.Reader) error {
	_, err := io.Copy(io.Discard, r)
	return err
}

func TestPipe_HandsOverTheOutput(t *testing.T) {
	if !Available() {
		t.Skip("ffmpeg not available")
	}
	var got []byte
	err := Pipe(t.Context(), strings.NewReader("ab"), func(r io.Reader) (err error) {
		got, err = io.ReadAll(r)
		return err
	}, "-f", "u8", "-ar", "8000", "-ac", "1", "-i", "pipe:0", "-f", "u8", "pipe:1")
	require.NoError(t, err)
	assert.Equal(t, "ab", string(got))
}

func TestPipe_ReportsFFmpegsOwnError(t *testing.T) {
	if !Available() {
		t.Skip("ffmpeg not available")
	}
	args := []string{"-i", "/shisho/no/such/input.m4b", "-f", "u8", "pipe:1"}
	for name, read := range map[string]func(io.Reader) error{
		"read to the end": discard,
		"found nothing it could use": func(r io.Reader) error {
			_ = discard(r)
			return errors.New("nothing here")
		},
	} {
		err := Pipe(t.Context(), nil, read, args...)
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), "No such file or directory", name)
	}
}

// A reader that gives up before the end stops ffmpeg, which here would never
// end, whatever error it gives up with.
func TestPipe_StopsWhenTheReaderFails(t *testing.T) {
	if !Available() {
		t.Skip("ffmpeg not available")
	}
	for _, gone := range []error{errors.New("reader gone"), io.ErrUnexpectedEOF} {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		err := Pipe(ctx, nil, func(r io.Reader) error {
			if _, err := io.ReadFull(r, make([]byte, 10)); err != nil {
				return err
			}
			return gone
		}, "-f", "lavfi", "-i", "anullsrc", "-f", "u8", "pipe:1")
		require.ErrorIs(t, err, gone)
	}
}

func TestPipe_WithoutFFmpegIsErrUnavailable(t *testing.T) {
	defer Override("shisho-no-such-ffmpeg")()
	err := Pipe(t.Context(), nil, discard, "-version")
	require.ErrorIs(t, err, ErrUnavailable)
}

// takeTranscodes takes n transcode slots, failing the test if any isn't free,
// and gives them back when the test ends.
func takeTranscodes(t *testing.T, n int) {
	t.Helper()
	for range n {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		release, err := AcquireTranscode(ctx)
		cancel()
		require.NoError(t, err, "a transcode slot was taken")
		t.Cleanup(release)
	}
}

func TestAcquireTranscode_TwoAtATime(t *testing.T) {
	first, err := AcquireTranscode(t.Context())
	require.NoError(t, err)
	takeTranscodes(t, 1)

	third := make(chan func(), 1)
	go func() {
		r, err := AcquireTranscode(context.Background())
		if err == nil {
			third <- r
		}
	}()
	select {
	case <-third:
		t.Fatal("a third transcode started while two ran")
	case <-time.After(50 * time.Millisecond):
	}

	first()
	select {
	case r := <-third:
		r()
	case <-time.After(5 * time.Second):
		t.Fatal("the third transcode never started after the first ended")
	}
}

func TestAcquireTranscode_StopsWaitingWhenCanceled(t *testing.T) {
	takeTranscodes(t, 2)

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	_, err := AcquireTranscode(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

// A transcode whose output nothing takes gives its slot to the next, and
// waits for it again before it goes on.
func TestTranscode_YieldsItsSlotWhileTheOutputWaits(t *testing.T) {
	if !Available() {
		t.Skip("ffmpeg not available")
	}
	// The other slot is busy, so the stalled transcode holds the last.
	takeTranscodes(t, 1)
	stalled, resume := make(chan struct{}), make(chan struct{})
	var once sync.Once
	var out countingWriter
	done := make(chan error, 1)
	go func() {
		done <- Transcode(t.Context(), writerFunc(func(p []byte) (int, error) {
			once.Do(func() {
				close(stalled)
				<-resume
			})
			return out.Write(p)
		}), func(w io.Writer, r io.Reader) error {
			_, err := io.Copy(w, r)
			return err
		}, "-f", "lavfi", "-i", "anullsrc=d=5", "-f", "u8", "pipe:1")
	}()

	<-stalled
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	release, err := AcquireTranscode(ctx)
	require.NoError(t, err, "the stalled transcode still holds the slot")
	close(resume)
	select {
	case <-done:
		t.Fatal("the transcode went on without its slot")
	case <-time.After(50 * time.Millisecond):
	}
	release()
	require.NoError(t, <-done)
	assert.Equal(t, 5*44100*2, out.n)

	release, err = AcquireTranscode(ctx)
	require.NoError(t, err, "the slot is free once the transcode ends")
	release()
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

type countingWriter struct{ n int }

func (c *countingWriter) Write(p []byte) (int, error) {
	c.n += len(p)
	return len(p), nil
}
