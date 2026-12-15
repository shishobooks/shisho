// Package ffmpeg runs the ffmpeg binary for audio Conversions (ADR 0036).
// The Docker image installs it; a bare-binary install finds it on PATH, and
// where it is missing the Conversions that need it are not offered.
package ffmpeg

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"sync/atomic"

	"github.com/pkg/errors"
)

// ErrUnavailable is returned by Run when ffmpeg isn't on PATH.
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

// Run runs ffmpeg with args, quietly, and returns an error carrying the end
// of its error output when it fails, or ErrUnavailable when it isn't
// installed.
func Run(ctx context.Context, args ...string) error {
	path, err := exec.LookPath(Binary())
	if err != nil {
		return errors.WithStack(ErrUnavailable)
	}
	args = append([]string{"-nostdin", "-hide_banner", "-loglevel", "error"}, args...)
	cmd := exec.CommandContext(ctx, path, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return errors.WithStack(ctx.Err())
		}
		message := strings.TrimSpace(stderr.String())
		if len(message) > stderrTail {
			message = "..." + message[len(message)-stderrTail:]
		}
		return errors.Wrapf(err, "ffmpeg failed: %s", message)
	}
	return nil
}

// transcodes holds one slot: transcodes run one at a time across the server,
// so several downloads at once can't overwhelm a small machine (ADR 0036).
// Joins that copy the audio don't take it.
var transcodes = make(chan struct{}, 1)

// AcquireTranscode waits for the server's one transcode slot, or for ctx to
// end. The caller holds nothing else while it waits, a database connection
// least of all, and calls release once its transcode ends.
func AcquireTranscode(ctx context.Context) (release func(), err error) {
	select {
	case transcodes <- struct{}{}:
		return func() { <-transcodes }, nil
	case <-ctx.Done():
		return nil, errors.WithStack(ctx.Err())
	}
}
