// Package ffmpeg runs the ffmpeg binary for audio Conversions (ADR 0036).
// The Docker image installs it; a bare-binary install finds it on PATH, and
// where it is missing the Conversions that need it are not offered.
package ffmpeg

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pkg/errors"
)

// ErrUnavailable is returned by Pipe when ffmpeg isn't on PATH.
var ErrUnavailable = errors.New("ffmpeg is not installed")

var binary atomic.Pointer[string]

func init() {
	name := "ffmpeg"
	binary.Store(&name)
}

// Binary is the ffmpeg command the server runs.
func Binary() string {
	return *binary.Load()
}

// Override makes the server run path as ffmpeg until restore is called, so
// a test can stand in a binary that is missing. It changes the whole
// process, so a test calling it doesn't run in parallel.
func Override(path string) (restore func()) {
	old := binary.Load()
	binary.Store(&path)
	return func() { binary.Store(old) }
}

// Available reports whether ffmpeg can be run. It looks it up on each call,
// so installing ffmpeg takes effect without a restart.
func Available() bool {
	_, err := exec.LookPath(Binary())
	return err == nil
}

// stderrTail is how much of ffmpeg's error output an error keeps: its last
// lines say what failed.
const stderrTail = 2048

// Pipe runs ffmpeg with args, quietly, with stdin as its input when it isn't
// nil, and hands its standard output to read while it runs. When read returns
// before the output ends, Pipe stops ffmpeg and returns read's error.
// Otherwise it returns ffmpeg's failure first, carrying the end of its error
// output, then read's error, so output that read took as complete may still
// be cut short: act on it only once Pipe returns nil. It returns
// ErrUnavailable when ffmpeg isn't installed.
func Pipe(ctx context.Context, stdin io.Reader, read func(io.Reader) error, args ...string) error {
	path, err := exec.LookPath(Binary())
	if err != nil {
		return errors.WithStack(ErrUnavailable)
	}
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	args = append([]string{"-nostdin", "-hide_banner", "-loglevel", "error"}, args...)
	cmd := exec.CommandContext(runCtx, path, args...)
	cmd.Stdin = stdin
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return errors.WithStack(err)
	}
	if err := cmd.Start(); err != nil {
		return errors.WithStack(err)
	}

	output := &endReader{r: stdout}
	readErr := read(output)
	if !output.ended {
		stop()
		_ = cmd.Wait()
		if ctx.Err() != nil {
			return errors.WithStack(ctx.Err())
		}
		return readErr
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return errors.WithStack(ctx.Err())
		}
		message := strings.TrimSpace(stderr.String())
		if len(message) > stderrTail {
			message = "..." + message[len(message)-stderrTail:]
		}
		return errors.Wrapf(err, "ffmpeg failed: %s", message)
	}
	return readErr
}

// endReader notes when r has nothing more to read.
type endReader struct {
	r     io.Reader
	ended bool
}

func (e *endReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err != nil {
		e.ended = true
	}
	return n, err
}

// transcodes holds two slots: at most two transcodes run at once across the
// server, so several downloads at once can't overwhelm a small machine, and
// a long one doesn't keep another download waiting for its first byte
// longer than a client such as KOReader waits (ADR 0036). Joins that copy
// the audio don't take one.
var transcodes = make(chan struct{}, 2)

// AcquireTranscode waits for one of the server's transcode slots, or for ctx
// to end. The caller holds nothing else while it waits, a database connection
// least of all, and calls release once its transcode ends.
func AcquireTranscode(ctx context.Context) (release func(), err error) {
	select {
	case transcodes <- struct{}{}:
		return func() { <-transcodes }, nil
	case <-ctx.Done():
		return nil, errors.WithStack(ctx.Err())
	}
}

// yieldAfter is how long a transcode's output may wait to be taken before the
// transcode gives up its slot.
const yieldAfter = 250 * time.Millisecond

// Transcode runs ffmpeg as Pipe does, while holding the server's transcode
// slot, and has move send its output to out. While out takes longer than
// yieldAfter over a write, as when a download reads straight from the
// transcode and its client stalls, ffmpeg is waiting too, so another
// transcode may have the slot until then.
func Transcode(ctx context.Context, out io.Writer, move func(io.Writer, io.Reader) error, args ...string) error {
	release, err := AcquireTranscode(ctx)
	if err != nil {
		return err
	}
	w := &yieldingWriter{ctx: ctx, w: out, release: release}
	defer func() { w.release() }()
	return Pipe(ctx, nil, func(r io.Reader) error { return move(w, r) }, args...)
}

// yieldingWriter gives up the transcode slot while a write to w waits.
type yieldingWriter struct {
	ctx context.Context
	w   io.Writer
	// release gives up the slot, and does nothing while another has it.
	release func()
}

func (y *yieldingWriter) Write(p []byte) (int, error) {
	yielded := make(chan struct{})
	timer := time.AfterFunc(yieldAfter, func() {
		y.release()
		close(yielded)
	})
	n, err := y.w.Write(p)
	if timer.Stop() {
		return n, err
	}
	<-yielded
	y.release = func() {}
	if err != nil {
		return n, err
	}
	release, err := AcquireTranscode(y.ctx)
	if err != nil {
		return n, err
	}
	y.release = release
	return n, nil
}
