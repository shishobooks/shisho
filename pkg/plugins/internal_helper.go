package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
)

// Work that can't be stopped partway, such as decoding a hostile PKCS#12
// bundle or an archive whose decoder loops, runs in an internal helper: this
// same binary started with helperEnv naming the helper, which is killed when
// its context is done.
const helperEnv = "SHISHO_INTERNAL_HELPER"

// maxHelperStderr is how much of a failed helper's stderr is logged.
const maxHelperStderr = 4 << 10

// internalHelperReady is set once RunInternalHelper has run in this process,
// so the binary is known to act as a helper when started as one. Any other
// binary, such as another package's tests, would rerun itself instead.
var internalHelperReady atomic.Bool

// RunInternalHelper turns this process into the internal helper its
// environment names, and exits when that helper is done. Otherwise it returns
// at once. Call it first in main, and in TestMain of any test package that
// runs plugins which decode PKCS#12 bundles or read archives.
func RunInternalHelper() {
	switch name := os.Getenv(helperEnv); name {
	case "":
		internalHelperReady.Store(true)
	case pkcs12DecodeHelper:
		os.Exit(runPKCS12DecodeHelper(os.Stdin, os.Stdout))
	case archiveHelper:
		os.Exit(runArchiveHelper(os.Stdin, os.Stdout))
	default:
		fmt.Fprintf(os.Stderr, "unknown internal helper %q\n", name)
		os.Exit(2)
	}
}

// errHelperDeadline reports a helper killed because its context ended.
var errHelperDeadline = errors.New("the helper ran past its deadline")

// helperFailedError reports a helper that died or wrote more than it may.
type helperFailedError struct {
	err    error
	stderr string
}

func (e *helperFailedError) Error() string {
	return fmt.Sprintf("internal helper failed: %v", e.err)
}

// helperFailureData is what to log about a failed helper call.
func helperFailureData(err error) logger.Data {
	data := logger.Data{"error": err.Error()}
	var failed *helperFailedError
	if errors.As(err, &failed) {
		data["error"] = fmt.Sprint(failed.err)
		data["stderr"] = failed.stderr
	}
	return data
}

// callInternalHelper starts the helper called name, writes body to its stdin,
// and returns what it wrote to stdout. It is killed when ctx is done, and
// then returns errHelperDeadline. A helper that exits with an error or writes
// more than stdoutLimit bytes returns a *helperFailedError. started, when
// set, is told the helper's process id.
func callInternalHelper(ctx context.Context, name string, body []byte, stdoutLimit int, started func(pid int)) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, errHelperDeadline
	}
	exe, err := helperExecutable()
	if err != nil {
		return nil, errors.WithStack(err)
	}
	cmd := exec.CommandContext(ctx, exe)
	cmd.Env = helperEnviron(name, os.Environ())
	// The helper's stdin stays open until it exits (Wait closes it), so it
	// can tell when the server dies.
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, errors.WithStack(err)
	}
	stdout := &cappedBuffer{limit: stdoutLimit}
	stderr := &cappedBuffer{limit: maxHelperStderr}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return nil, errHelperDeadline
		}
		return nil, errors.Wrapf(err, "start the %s helper", name)
	}
	if started != nil {
		started(cmd.Process.Pid)
	}
	// A write that fails because the helper died shows up in Wait.
	_, _ = stdin.Write(body)
	err = cmd.Wait()
	if ctx.Err() != nil {
		return nil, errHelperDeadline
	}
	if err == nil && stdout.overflowed {
		err = errors.Errorf("wrote more than %d bytes", stdoutLimit)
	}
	if err != nil {
		return nil, &helperFailedError{err: err, stderr: strings.TrimSpace(stderr.String())}
	}
	return stdout.Bytes(), nil
}

// exitWhenServerGoes, run in a helper after it reads its request with dec,
// exits once the server closes stdin. The server holds stdin open until the
// helper exits, so it closes only when the server dies, which would leave
// nothing to kill the helper at its deadline.
func exitWhenServerGoes(dec *json.Decoder, in io.Reader) {
	_, _ = io.Copy(io.Discard, io.MultiReader(dec.Buffered(), in))
	fmt.Fprintln(os.Stderr, "the server went away")
	os.Exit(1)
}

// helperExecutable is the binary to start as the helper. On Linux it is the
// running image itself, so a binary replaced on disk by an upgrade or a
// rollback isn't started in its place.
func helperExecutable() (string, error) {
	if runtime.GOOS == "linux" {
		return "/proc/self/exe", nil
	}
	exe, err := os.Executable()
	return exe, errors.WithStack(err)
}

// helperRuntimeEnv lists the Go runtime's settings the helper keeps, such as
// GODEBUG's FIPS mode, so it decodes as the server would. GOCOVERDIR and
// GORACE serve tests run with coverage or the race detector.
var helperRuntimeEnv = []string{"GODEBUG", "GOMAXPROCS", "GOMEMLIMIT", "GOGC", "GOTRACEBACK", "GOCOVERDIR", "GORACE"}

// helperEnviron is the environment of the helper called name: the variable
// naming it, and the Go runtime's settings. The server's own settings and
// secrets stay out.
func helperEnviron(name string, environ []string) []string {
	env := []string{helperEnv + "=" + name}
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if slices.Contains(helperRuntimeEnv, name) {
			env = append(env, kv)
		}
	}
	return env
}

// cappedBuffer keeps the first limit bytes written to it and drops the rest.
// The buffer is a named field, not embedded, so io.Copy can't reach its
// ReadFrom and bypass the cap.
type cappedBuffer struct {
	buf        bytes.Buffer
	limit      int
	overflowed bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if room := b.limit - b.buf.Len(); len(p) > room {
		b.overflowed = true
		if room > 0 {
			b.buf.Write(p[:room])
		}
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (b *cappedBuffer) Bytes() []byte  { return b.buf.Bytes() }
func (b *cappedBuffer) String() string { return b.buf.String() }
