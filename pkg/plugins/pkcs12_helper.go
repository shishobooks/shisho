package plugins

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"

	// Not golang.org/x/crypto/pkcs12, which is frozen and reads only legacy
	// 3DES and RC2 bundles. OpenSSL 3 and later write AES (PBES2) ones.
	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

// A PKCS#12 bundle sets its own key derivation cost, and go-pkcs12 can't be
// stopped partway, so a hostile bundle could keep a core busy for hours after
// its hook timed out. Decoding therefore runs in an internal helper
// (RunInternalHelper), which is killed at the deadline.
const pkcs12DecodeHelper = "pkcs12-decode"

const (
	// maxPKCS12Size and maxPKCS12PasswordLength refuse input far past any
	// real bundle, a few kilobytes, before the server spends memory passing
	// it to the helper.
	maxPKCS12Size           = 1 << 20
	maxPKCS12PasswordLength = 1024
)

// pkcs12DecodeTimeout bounds a decode where the hook has no deadline of its
// own, such as onUninstalling. A var so tests can shorten it.
var pkcs12DecodeTimeout = time.Minute

// pkcs12HelperStarted, when set, is told each helper's process id once it
// starts, so tests can check it is gone afterwards.
var pkcs12HelperStarted func(pid int)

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
	go exitWhenServerGoes(dec, in)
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
func decodePKCS12InHelper(ctx context.Context, data []byte, password string, tag logger.Data) (pkcs12Response, error) {
	if !internalHelperReady.Load() {
		return pkcs12Response{}, errors.New("this process can't decode bundles: call plugins.RunInternalHelper first in its main or TestMain")
	}
	req, err := json.Marshal(pkcs12Request{Data: data, Password: password})
	if err != nil {
		return pkcs12Response{}, errors.WithStack(err)
	}
	// The response holds the bundle's own certificates and key, so it is
	// never much larger than the request.
	out, err := callInternalHelper(ctx, pkcs12DecodeHelper, req, 2*len(req)+4<<10, pkcs12HelperStarted)
	if errors.Is(err, errHelperDeadline) {
		return pkcs12Response{}, errPKCS12Deadline
	}
	if err != nil {
		logData := helperFailureData(err)
		for k, v := range tag {
			logData[k] = v
		}
		logger.New().Warn("PKCS#12 decode helper failed", logData)
		return pkcs12Response{}, errors.New("the decoder failed")
	}
	var resp pkcs12Response
	if err := json.Unmarshal(out, &resp); err != nil {
		logData := logger.Data{"error": err.Error()}
		for k, v := range tag {
			logData[k] = v
		}
		logger.New().Warn("PKCS#12 decode helper sent an unreadable response", logData)
		return pkcs12Response{}, errors.New("the decoder failed")
	}
	return resp, nil
}
