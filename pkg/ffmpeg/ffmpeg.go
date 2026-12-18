// Package ffmpeg runs the ffmpeg binary for audio Conversions (ADR 0036).
// The Docker image installs it; a bare-binary install finds it on PATH, and
// where it is missing the Conversions that need it are not offered.
package ffmpeg

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"runtime"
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

// lookup is what Available last found.
type lookup struct {
	binary string
	found  bool
	at     time.Time
}

var lastLookup atomic.Pointer[lookup]

// lookupFor is how long Available trusts its last lookup. Every audiobook
// File loaded asks, through the Conversions it reaches, so a listing of
// thousands looks it up once rather than once each.
const lookupFor = time.Second

// Available reports whether ffmpeg can be run. It looks it up again a
// second after it last did, so installing ffmpeg takes effect without a
// restart.
func Available() bool {
	name := Binary()
	if last := lastLookup.Load(); last != nil && last.binary == name && time.Since(last.at) < lookupFor {
		return last.found
	}
	_, err := exec.LookPath(name)
	lastLookup.Store(&lookup{binary: name, found: err == nil, at: time.Now()})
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

// transcodes holds a slot for each ffmpeg encoder that may run at once
// across the server: one per core Go lets the server use but one, and two
// at least. An encoder uses one core, so several downloads at once can't
// overwhelm the machine and its other work keeps a core, while a long
// conversion, encoded in parts that each take a slot, can use the rest.
// With at least two, a long one doesn't keep another download waiting for
// its first byte longer than a client such as KOReader waits (ADR 0036).
// Joins that copy the audio don't take one.
var transcodes = make(chan struct{}, max(2, runtime.GOMAXPROCS(0)-1))

// TranscodeSlots is how many transcodes may run at once across the server.
func TranscodeSlots() int {
	return cap(transcodes)
}

// waiting counts the callers of AcquireTranscode waiting for a slot.
var waiting atomic.Int64

// TranscodesWaiting is how many transcodes are waiting for a slot, which
// tests wait on to know a transcode got there.
func TranscodesWaiting() int {
	return int(waiting.Load())
}

// AcquireTranscode waits for one of the server's transcode slots, or for ctx
// to end. The caller holds nothing else while it waits, a database connection
// least of all, and calls release once its transcode ends.
func AcquireTranscode(ctx context.Context) (release func(), err error) {
	select {
	case transcodes <- struct{}{}:
		return func() { <-transcodes }, nil
	default:
	}
	waiting.Add(1)
	defer waiting.Add(-1)
	select {
	case transcodes <- struct{}{}:
		return func() { <-transcodes }, nil
	case <-ctx.Done():
		return nil, errors.WithStack(ctx.Err())
	}
}

// yieldAfter is how long a write may wait to be taken before the writer
// gives up its turn.
const yieldAfter = 250 * time.Millisecond

// Transcode runs ffmpeg as Pipe does, while holding the server's transcode
// slot, and has move send its output to out. While out takes longer than
// yieldAfter over a write, as when a download reads straight from the
// transcode and its client stalls, ffmpeg is waiting too, so another
// transcode may have the slot until then. A writer move keeps, such as a
// zip's, writes straight to out once Transcode returns.
func Transcode(ctx context.Context, out io.Writer, move func(io.Writer, io.Reader) error, args ...string) error {
	release, err := AcquireTranscode(ctx)
	if err != nil {
		return err
	}
	w := NewYieldingWriter(ctx, out, release, AcquireTranscode)
	defer w.End()
	return Pipe(ctx, nil, func(r io.Reader) error { return move(w, r) }, args...)
}

// YieldingWriter writes to an output while holding a turn, such as a
// transcode slot, that it gives up while a write waits longer than
// yieldAfter and takes again once the write is done, so output nothing is
// taking doesn't keep others from their turn.
type YieldingWriter struct {
	ctx     context.Context
	w       io.Writer
	acquire func(context.Context) (func(), error)
	// release gives up the turn, and does nothing while another has it.
	release func()
	// ended is set once the turn is given up for good.
	ended bool
}

// NewYieldingWriter returns a writer to w holding the turn release gives
// up, which acquire takes again.
func NewYieldingWriter(ctx context.Context, w io.Writer, release func(), acquire func(context.Context) (func(), error)) *YieldingWriter {
	return &YieldingWriter{ctx: ctx, w: w, acquire: acquire, release: release}
}

// write writes p to w, giving up the turn while it waits longer than
// yieldAfter, and reports whether it did. Once it has, the turn is no
// longer the writer's to give up, even when w panics.
func (y *YieldingWriter) write(p []byte) (n int, yielded bool, err error) {
	gaveUp := make(chan struct{})
	timer := time.AfterFunc(yieldAfter, func() {
		y.release()
		close(gaveUp)
	})
	defer func() {
		if !timer.Stop() {
			<-gaveUp
			y.release = func() {}
			yielded = true
		}
	}()
	n, err = y.w.Write(p)
	return n, false, err
}

// End gives up the turn for good. Writes after it go straight to w.
func (y *YieldingWriter) End() {
	y.release()
	y.release = func() {}
	y.ended = true
}

func (y *YieldingWriter) Write(p []byte) (int, error) {
	if y.ended {
		return y.w.Write(p)
	}
	n, yielded, err := y.write(p)
	if !yielded || err != nil {
		return n, err
	}
	release, err := y.acquire(y.ctx)
	if err != nil {
		return n, err
	}
	y.release = release
	return n, nil
}
