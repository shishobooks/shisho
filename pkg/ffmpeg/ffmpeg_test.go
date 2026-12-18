package ffmpeg

import (
	"context"
	"io"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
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

// A transcode may run on every core but one, as many as Go lets the server
// use (fewer in a container limited to fewer), and two at least.
func TestAcquireTranscode_OnePerCoreButOne(t *testing.T) {
	slots := max(2, runtime.GOMAXPROCS(0)-1)
	first, err := AcquireTranscode(t.Context())
	require.NoError(t, err)
	// A failed assertion mustn't keep the slot from the tests after.
	first = sync.OnceFunc(first)
	t.Cleanup(first)
	takeTranscodes(t, slots-1)

	next := make(chan func(), 1)
	go func() {
		r, err := AcquireTranscode(context.Background())
		if err == nil {
			next <- r
		}
	}()
	select {
	case <-next:
		t.Fatal("a transcode started while every slot was taken")
	case <-time.After(50 * time.Millisecond):
	}

	first()
	select {
	case r := <-next:
		r()
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting transcode never started after the first ended")
	}
}

func TestAcquireTranscode_StopsWaitingWhenCanceled(t *testing.T) {
	takeTranscodes(t, cap(transcodes))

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
	takeTranscodes(t, cap(transcodes)-1)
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

// A writer move keeps, as a zip's is, writes straight to the output once
// the transcode ends: a write that stalls then gives up no slot, since the
// transcode has none, and takes none back.
func TestTranscode_KeptWriterWritesStraightThroughOnceItEnds(t *testing.T) {
	if !Available() {
		t.Skip("ffmpeg not available")
	}
	var ended atomic.Bool
	out := writerFunc(func(p []byte) (int, error) {
		if ended.Load() {
			time.Sleep(2 * yieldAfter)
		}
		return len(p), nil
	})
	var kept io.Writer
	require.NoError(t, Transcode(t.Context(), out, func(w io.Writer, r io.Reader) error {
		kept = w
		_, err := io.Copy(w, r)
		return err
	}, "-f", "lavfi", "-i", "anullsrc=d=0.1", "-f", "u8", "pipe:1"))

	ended.Store(true)
	done := make(chan error, 1)
	go func() {
		_, err := kept.Write([]byte("end"))
		done <- err
	}()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("the write waited on a slot the transcode had given up")
	}

	// Both slots are free: the write gave up none it didn't hold.
	takeTranscodes(t, cap(transcodes))
	assert.Zero(t, TranscodesWaiting())
}

// An output that stalls past yieldAfter and then panics gives up the slot
// once: the transcode's end doesn't give it up again.
func TestTranscode_PanickingOutputGivesUpItsSlotOnce(t *testing.T) {
	if !Available() {
		t.Skip("ffmpeg not available")
	}
	done := make(chan any, 1)
	go func() {
		defer func() { done <- recover() }()
		_ = Transcode(t.Context(), writerFunc(func([]byte) (int, error) {
			time.Sleep(2 * yieldAfter)
			panic("the disk is gone")
		}), func(w io.Writer, r io.Reader) error {
			_, err := io.Copy(w, r)
			return err
		}, "-f", "lavfi", "-i", "anullsrc=d=1", "-f", "u8", "pipe:1")
	}()
	select {
	case recovered := <-done:
		assert.Equal(t, "the disk is gone", recovered)
	case <-time.After(10 * time.Second):
		t.Fatal("the transcode's end waited to give up a slot it had given up")
	}
	// Both slots are free, and no other was taken in its place.
	takeTranscodes(t, cap(transcodes))
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

type countingWriter struct{ n int }

func (c *countingWriter) Write(p []byte) (int, error) {
	c.n += len(p)
	return len(p), nil
}
