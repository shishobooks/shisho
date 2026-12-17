//go:build unix

package plugins

import (
	"context"
	"encoding/asn1"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

// slowBundle returns a bundle that would take hours to decode: an ordinary
// one whose MAC iteration count, which sits outside the data the MAC covers,
// is raised to 2^40. The MAC is checked first, so decoding spends all its
// time deriving that key. Building it costs no more than any bundle.
func slowBundle(t *testing.T) []byte {
	t.Helper()
	cert, key := newTestCertificate(t, "slow")
	bundle, err := pkcs12.Modern2023.Encode(key, cert, nil, "qa")
	require.NoError(t, err)
	var pfx struct {
		Version  int
		AuthSafe asn1.RawValue
		MacData  struct {
			Mac        asn1.RawValue
			MacSalt    []byte
			Iterations int
		}
	}
	rest, err := asn1.Unmarshal(bundle, &pfx)
	require.NoError(t, err)
	require.Empty(t, rest)
	pfx.MacData.Iterations = 1 << 40
	slow, err := asn1.Marshal(pfx)
	require.NoError(t, err)
	return slow
}

// helperGone reports whether the helper with pid has exited and been reaped.
func helperGone(pid int) bool {
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

// Not parallel: it watches for the helper starting.
func TestCryptoDecodePKCS12_KillsTheHelperAtTheHookDeadline(t *testing.T) {
	pids := make(chan int, 1)
	pkcs12HelperStarted = func(pid int) { pids <- pid }
	t.Cleanup(func() { pkcs12HelperStarted = nil })

	rt := newHostAPIRuntime(t)
	setBytes(t, rt.vm, "bundle", slowBundle(t))
	// Long enough for the helper to start and reach the decoder.
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	rt.hookCtx = ctx

	start := time.Now()
	_, err := rt.vm.RunString(`shisho.crypto.decodePKCS12(bundle, "qa"); "finished"`)
	elapsed := time.Since(start)
	var interrupted *goja.InterruptedError
	require.ErrorAs(t, err, &interrupted)
	assert.Less(t, elapsed, 3*time.Second, "decoding must stop at the deadline, not run to the end")

	select {
	case pid := <-pids:
		assert.True(t, helperGone(pid), "the helper should be killed and reaped by the time the call returns")
	default:
		t.Fatal("the helper never started")
	}
}

// A helper whose server dies, so nothing will kill it at the deadline, exits
// on its own when its end of the pipe closes.
func TestPKCS12Helper_ExitsWhenItsParentDoes(t *testing.T) {
	t.Parallel()
	exe, err := os.Executable()
	require.NoError(t, err)
	req, err := json.Marshal(pkcs12Request{Data: slowBundle(t), Password: "qa"})
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe)
	cmd.Env = helperEnviron(pkcs12DecodeHelper, os.Environ())
	var stderr strings.Builder
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	_, err = stdin.Write(req)
	require.NoError(t, err)
	// Let it reach the decoder, then go away as a killed server would.
	time.Sleep(200 * time.Millisecond)
	require.NoError(t, stdin.Close())

	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	select {
	case err := <-exited:
		var exitErr *exec.ExitError
		require.ErrorAs(t, err, &exitErr)
		assert.Contains(t, stderr.String(), "the server went away", "it should exit because its stdin closed")
	case <-time.After(3 * time.Second):
		t.Fatal("the helper kept decoding after its parent went away")
	}
}

// os/exec copies a helper's output with io.Copy, which uses a writer's
// ReadFrom when it has one, so the cap must hold there too.
func TestCappedBuffer_CapsThroughIOCopy(t *testing.T) {
	t.Parallel()
	buf := &cappedBuffer{limit: 4}
	n, err := io.Copy(buf, strings.NewReader("0123456789"))
	require.NoError(t, err)
	assert.Equal(t, int64(10), n, "it takes everything, so the writer never blocks")
	assert.Equal(t, "0123", buf.String())
	assert.True(t, buf.overflowed)
}

// Code outside a hook, such as onUninstalling, has no deadline, so decoding
// stops at a fallback one. Not parallel: it shortens that fallback.
func TestCryptoDecodePKCS12_StopsAtTheFallbackDeadlineWithoutAHookDeadline(t *testing.T) {
	previous := pkcs12DecodeTimeout
	pkcs12DecodeTimeout = 500 * time.Millisecond
	t.Cleanup(func() { pkcs12DecodeTimeout = previous })

	vm := newHostAPIVM(t)
	setBytes(t, vm, "bundle", slowBundle(t))
	_, err := vm.RunString(`shisho.crypto.decodePKCS12(bundle, "qa")`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "shisho.crypto.decodePKCS12: decoding took longer than 500ms")
}

// A binary that never set up the helper, such as another package's tests,
// refuses rather than running itself in its place. Not parallel: it
// changes whether the helper is set up.
func TestCryptoDecodePKCS12_RefusesWithoutTheHelper(t *testing.T) {
	internalHelperReady.Store(false)
	t.Cleanup(func() { internalHelperReady.Store(true) })

	vm := newHostAPIVM(t)
	setBytes(t, vm, "bundle", []byte("anything"))
	_, err := vm.RunString(`shisho.crypto.decodePKCS12(bundle, "qa")`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "shisho.crypto.decodePKCS12: this process can't decode bundles")
}

// Real bundles are a few kilobytes, so a huge input is refused before the
// server spends memory passing it to the helper.
func TestCryptoDecodePKCS12_RefusesOversizedInput(t *testing.T) {
	t.Parallel()
	vm := newHostAPIVM(t)
	setBytes(t, vm, "big", make([]byte, maxPKCS12Size+1))
	_, err := vm.RunString(`shisho.crypto.decodePKCS12(big, "qa")`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "shisho.crypto.decodePKCS12: data is larger than 1 MiB")

	setBytes(t, vm, "small", []byte("anything"))
	for name, password := range map[string]string{
		"ASCII":           strings.Repeat("x", maxPKCS12PasswordLength+1),
		"outside the BMP": strings.Repeat("😀", maxPKCS12PasswordLength+1),
		"huge":            strings.Repeat("é", 1<<20),
	} {
		require.NoError(t, vm.Set("longPassword", password))
		_, err = vm.RunString(`shisho.crypto.decodePKCS12(small, longPassword)`)
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), "shisho.crypto.decodePKCS12: password is longer than 1024 characters", name)
	}
	// 1024 characters outside the BMP are 2048 UTF-16 units, and allowed.
	require.NoError(t, vm.Set("longest", strings.Repeat("😀", maxPKCS12PasswordLength)))
	_, err = vm.RunString(`shisho.crypto.decodePKCS12(small, longest)`)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "password is longer")
}

func TestHelperEnviron_PassesOnlyGoRuntimeSettings(t *testing.T) {
	t.Parallel()
	env := helperEnviron(pkcs12DecodeHelper, []string{
		"GODEBUG=fips140=only", "GOMAXPROCS=2",
		"JWT_SECRET=hunter2", "DATABASE_FILE_PATH=/data/shisho.db", "GOOGLE_API_KEY=secret",
	})
	assert.ElementsMatch(t, []string{"GODEBUG=fips140=only", "GOMAXPROCS=2", helperEnv + "=" + pkcs12DecodeHelper}, env)
}

func TestHelperExecutable_IsTheRunningImageOnLinux(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" {
		t.Skip("only Linux can start the running image by /proc/self/exe")
	}
	exe, err := helperExecutable()
	require.NoError(t, err)
	assert.Equal(t, "/proc/self/exe", exe)
}
