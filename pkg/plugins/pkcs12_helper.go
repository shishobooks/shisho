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
	"strings"
	"sync/atomic"
	"time"

	"github.com/pkg/errors"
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

// pkcs12DecodeTimeout bounds a decode started outside a hook, such as in
// onUninstalling, which has no deadline of its own. A var so tests can
// shorten it.
var pkcs12DecodeTimeout = time.Minute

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
	if err := json.NewDecoder(in).Decode(&req); err != nil {
		fmt.Fprintf(os.Stderr, "read request: %v\n", err)
		return 1
	}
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
// when ctx is done, in which case it returns errPKCS12Deadline.
func decodePKCS12InHelper(ctx context.Context, data []byte, password string) (pkcs12Response, error) {
	if !pkcs12HelperReady.Load() {
		return pkcs12Response{}, errors.New("this process can't decode bundles: call plugins.RunInternalHelper first in its main or TestMain")
	}
	exe, err := os.Executable()
	if err != nil {
		return pkcs12Response{}, errors.WithStack(err)
	}
	req, err := json.Marshal(pkcs12Request{Data: data, Password: password})
	if err != nil {
		return pkcs12Response{}, errors.WithStack(err)
	}
	cmd := exec.CommandContext(ctx, exe)
	// The rest of the environment passes through, so settings such as
	// GODEBUG's FIPS mode apply to the helper too.
	cmd.Env = append(os.Environ(), helperEnv+"="+pkcs12DecodeHelper)
	cmd.Stdin = bytes.NewReader(req)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return pkcs12Response{}, errPKCS12Deadline
		}
		return pkcs12Response{}, errors.Errorf("decoder failed: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	var resp pkcs12Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		return pkcs12Response{}, errors.Wrap(err, "read decoder response")
	}
	return resp, nil
}
