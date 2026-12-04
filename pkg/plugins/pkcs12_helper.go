package plugins

import (
	"bytes"
	"context"
	"crypto/x509"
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

	// Not golang.org/x/crypto/pkcs12, which is frozen and reads only legacy
	// 3DES and RC2 bundles. OpenSSL 3 and later write AES (PBES2) ones.
	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

// A PKCS#12 bundle sets its own key derivation cost, and go-pkcs12 can't be
// stopped partway, so a hostile bundle could keep a core busy for hours after
// its hook timed out. Decoding therefore runs in a child process, this same
// binary started with helperEnv set, which is killed at the deadline.
const (
	helperEnv          = "SHISHO_INTERNAL_HELPER"
	pkcs12DecodeHelper = "pkcs12-decode"
)

const (
	// maxPKCS12Size and maxPKCS12PasswordLength refuse input far past any
	// real bundle, a few kilobytes, before the server spends memory passing
	// it to the helper.
	maxPKCS12Size           = 1 << 20
	maxPKCS12PasswordLength = 1024
	// maxHelperStderr is how much of a failed helper's stderr is logged.
	maxHelperStderr = 4 << 10
)

// pkcs12DecodeTimeout bounds a decode where the hook has no deadline of its
// own, such as onUninstalling. A var so tests can shorten it.
var pkcs12DecodeTimeout = time.Minute

// pkcs12HelperStarted, when set, is told each helper's process id once it
// starts, so tests can check it is gone afterwards.
var pkcs12HelperStarted func(pid int)

// pkcs12HelperReady is set once RunInternalHelper has run in this process,
// so the binary is known to act as the helper when started as one. Any other
// binary, such as another package's tests, would rerun itself instead.
var pkcs12HelperReady atomic.Bool

// RunInternalHelper turns this process into the internal helper its
// environment names, and exits when that helper is done. Otherwise it returns
// at once. Call it first in main, and in TestMain of any test package that
// decodes PKCS#12 bundles.
func RunInternalHelper() {
	switch name := os.Getenv(helperEnv); name {
	case "":
		pkcs12HelperReady.Store(true)
	case pkcs12DecodeHelper:
		os.Exit(runPKCS12DecodeHelper(os.Stdin, os.Stdout))
	default:
		fmt.Fprintf(os.Stderr, "unknown internal helper %q\n", name)
		os.Exit(2)
	}
}

type pkcs12Request struct {
	Data     []byte `json:"data"`
	Password string `json:"password"`
}

type pkcs12Response struct {
	PrivateKey     []byte   `json:"private_key,omitempty"`
	Certificate    []byte   `json:"certificate,omitempty"`
	CACertificates [][]byte `json:"ca_certificates,omitempty"`
	// Error is what the plugin is told when the bundle can't be decoded.
	Error string `json:"error,omitempty"`
}

// runPKCS12DecodeHelper decodes the request on in and writes the response to
// out, returning the process's exit code.
func runPKCS12DecodeHelper(in io.Reader, out io.Writer) int {
	var req pkcs12Request
	dec := json.NewDecoder(in)
	if err := dec.Decode(&req); err != nil {
		fmt.Fprintf(os.Stderr, "read request: %v\n", err)
		return 1
	}
	// The server holds stdin open until the helper exits, so it closes only
	// when the server dies, which would leave nothing to kill the helper at
	// the deadline.
	go func() {
		_, _ = io.Copy(io.Discard, io.MultiReader(dec.Buffered(), in))
		fmt.Fprintln(os.Stderr, "the server went away")
		os.Exit(1)
	}()
	if err := json.NewEncoder(out).Encode(decodePKCS12Bundle(req.Data, req.Password)); err != nil {
		fmt.Fprintf(os.Stderr, "write response: %v\n", err)
		return 1
	}
	return 0
}

func decodePKCS12Bundle(data []byte, password string) pkcs12Response {
	key, cert, caCerts, err := pkcs12.DecodeChain(data, password)
	if errors.Is(err, pkcs12.ErrIncorrectPassword) {
		return pkcs12Response{Error: "wrong password"}
	}
	if err != nil {
		return pkcs12Response{Error: fmt.Sprintf("not a PKCS#12 bundle with one private key and its certificate (%v)", err)}
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return pkcs12Response{Error: fmt.Sprintf("unsupported private key (%v)", err)}
	}
	leaf, others, ok := certificateForKey(key, append([]*x509.Certificate{cert}, caCerts...))
	if !ok {
		return pkcs12Response{Error: "no certificate in the bundle matches its private key"}
	}
	resp := pkcs12Response{PrivateKey: keyDER, Certificate: leaf.Raw}
	for _, ca := range others {
		resp.CACertificates = append(resp.CACertificates, ca.Raw)
	}
	return resp
}

// errPKCS12Deadline reports a decode the deadline ended.
var errPKCS12Deadline = errors.New("decode ran past its deadline")

// decodePKCS12InHelper decodes a bundle in a child process that is killed
// when ctx is done, in which case it returns errPKCS12Deadline. Its other
// errors are safe to show the plugin.
func decodePKCS12InHelper(ctx context.Context, data []byte, password string) (pkcs12Response, error) {
	if !pkcs12HelperReady.Load() {
		return pkcs12Response{}, errors.New("this process can't decode bundles: call plugins.RunInternalHelper first in its main or TestMain")
	}
	if ctx.Err() != nil {
		return pkcs12Response{}, errPKCS12Deadline
	}
	exe, err := helperExecutable()
	if err != nil {
		return pkcs12Response{}, errors.WithStack(err)
	}
	req, err := json.Marshal(pkcs12Request{Data: data, Password: password})
	if err != nil {
		return pkcs12Response{}, errors.WithStack(err)
	}

	cmd := exec.CommandContext(ctx, exe)
	cmd.Env = helperEnviron(os.Environ())
	// The helper's stdin stays open until it exits (Wait closes it), so it
	// can tell when the server dies.
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return pkcs12Response{}, errors.WithStack(err)
	}
	// The response holds the bundle's own certificates and key, so it is
	// never much larger than the request.
	stdout := &cappedBuffer{limit: 2*len(req) + 4<<10}
	stderr := &cappedBuffer{limit: maxHelperStderr}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return pkcs12Response{}, errPKCS12Deadline
		}
		logger.New().Warn("PKCS#12 decode helper didn't start", logger.Data{"error": err.Error()})
		return pkcs12Response{}, errors.New("the decoder failed")
	}
	if pkcs12HelperStarted != nil {
		pkcs12HelperStarted(cmd.Process.Pid)
	}
	// A write that fails because the helper died shows up in Wait.
	_, _ = stdin.Write(req)
	err = cmd.Wait()
	if ctx.Err() != nil {
		return pkcs12Response{}, errPKCS12Deadline
	}
	if err != nil || stdout.overflowed {
		logger.New().Warn("PKCS#12 decode helper failed", logger.Data{
			"error":  fmt.Sprint(err),
			"stderr": strings.TrimSpace(stderr.String()),
		})
		return pkcs12Response{}, errors.New("the decoder failed")
	}
	var resp pkcs12Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		logger.New().Warn("PKCS#12 decode helper sent an unreadable response", logger.Data{"error": err.Error()})
		return pkcs12Response{}, errors.New("the decoder failed")
	}
	return resp, nil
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

// helperEnviron is the helper's environment: the variable naming it, and the
// Go runtime's settings. The server's own settings and secrets stay out.
func helperEnviron(environ []string) []string {
	env := []string{helperEnv + "=" + pkcs12DecodeHelper}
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
