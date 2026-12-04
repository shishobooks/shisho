package plugins

import (
	"context"
	"encoding/hex"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockConfigGetter implements ConfigGetter for testing.
type mockConfigGetter struct {
	configs map[string]*string
}

func (m *mockConfigGetter) GetConfigRaw(_ context.Context, _, _, key string) (*string, error) {
	v := m.configs[key]
	return v, nil
}

func (m *mockConfigGetter) GetAllConfigRaw(_ context.Context, _, _ string) (map[string]*string, error) {
	return m.configs, nil
}

// newTestRuntime creates a minimal Runtime with a fresh goja VM for testing.
func newTestRuntime(scope, pluginID string) *Runtime {
	return &Runtime{
		vm:       goja.New(),
		scope:    scope,
		pluginID: pluginID,
		manifest: &Manifest{
			ManifestVersion: 1,
			ID:              pluginID,
			Name:            "Test Plugin",
			Version:         "1.0.0",
			Capabilities:    Capabilities{},
		},
	}
}

func strPtr(s string) *string {
	return &s
}

func TestInjectHostAPIs_LogNamespace(t *testing.T) {
	t.Parallel()
	rt := newTestRuntime("official", "test-plugin")
	cfg := &mockConfigGetter{configs: map[string]*string{}}

	err := InjectHostAPIs(rt, cfg)
	require.NoError(t, err)

	// Verify calling each log level doesn't panic
	_, err = rt.vm.RunString(`shisho.log.debug("debug message")`)
	require.NoError(t, err)

	_, err = rt.vm.RunString(`shisho.log.info("info message")`)
	require.NoError(t, err)

	_, err = rt.vm.RunString(`shisho.log.warn("warn message")`)
	require.NoError(t, err)

	_, err = rt.vm.RunString(`shisho.log.error("error message")`)
	require.NoError(t, err)
}

func TestInjectHostAPIs_ConfigGet(t *testing.T) {
	t.Parallel()
	rt := newTestRuntime("official", "test-plugin")
	cfg := &mockConfigGetter{configs: map[string]*string{
		"api_key":  strPtr("secret123"),
		"base_url": strPtr("https://example.com"),
	}}

	err := InjectHostAPIs(rt, cfg)
	require.NoError(t, err)

	val, err := rt.vm.RunString(`shisho.config.get("api_key")`)
	require.NoError(t, err)
	assert.Equal(t, "secret123", val.String())

	val, err = rt.vm.RunString(`shisho.config.get("base_url")`)
	require.NoError(t, err)
	assert.Equal(t, "https://example.com", val.String())
}

func TestInjectHostAPIs_ConfigGet_Undefined(t *testing.T) {
	t.Parallel()
	rt := newTestRuntime("official", "test-plugin")
	cfg := &mockConfigGetter{configs: map[string]*string{}}

	err := InjectHostAPIs(rt, cfg)
	require.NoError(t, err)

	val, err := rt.vm.RunString(`shisho.config.get("nonexistent")`)
	require.NoError(t, err)
	assert.True(t, goja.IsUndefined(val), "expected undefined for missing config key")
}

func TestInjectHostAPIs_ConfigGetAll(t *testing.T) {
	t.Parallel()
	rt := newTestRuntime("official", "test-plugin")
	cfg := &mockConfigGetter{configs: map[string]*string{
		"key1": strPtr("value1"),
		"key2": strPtr("value2"),
		"key3": nil, // nil values should not appear in result
	}}

	err := InjectHostAPIs(rt, cfg)
	require.NoError(t, err)

	val, err := rt.vm.RunString(`JSON.stringify(shisho.config.getAll())`)
	require.NoError(t, err)

	// Parse the JSON and verify keys
	result := val.String()
	assert.Contains(t, result, `"key1":"value1"`)
	assert.Contains(t, result, `"key2":"value2"`)
	assert.NotContains(t, result, `"key3"`)
}

func TestInjectHostAPIs_FFmpegRequiresCapability(t *testing.T) {
	t.Parallel()
	rt := newTestRuntime("official", "test-plugin")
	cfg := &mockConfigGetter{configs: map[string]*string{}}

	err := InjectHostAPIs(rt, cfg)
	require.NoError(t, err)

	// Without ffmpegAccess capability, transcode should throw an error
	_, err = rt.vm.RunString(`shisho.ffmpeg.transcode(["-version"])`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "plugin does not declare ffmpegAccess capability")
}

func TestInjectHostAPIs_LogPluginTag(t *testing.T) {
	t.Parallel()
	// Verify the runtime uses the correct scope/pluginID combination
	rt := newTestRuntime("community", "my-plugin")
	cfg := &mockConfigGetter{configs: map[string]*string{}}

	err := InjectHostAPIs(rt, cfg)
	require.NoError(t, err)

	// The log calls should not panic (they log internally with the plugin tag)
	_, err = rt.vm.RunString(`shisho.log.info("test with tag")`)
	assert.NoError(t, err)
}

func TestInjectHostAPIs_Sleep(t *testing.T) {
	t.Parallel()
	rt := newTestRuntime("official", "test-plugin")
	cfg := &mockConfigGetter{configs: map[string]*string{}}
	require.NoError(t, InjectHostAPIs(rt, cfg))

	start := time.Now()
	_, err := rt.vm.RunString(`shisho.sleep(50)`)
	require.NoError(t, err)
	elapsed := time.Since(start)
	assert.GreaterOrEqual(t, elapsed, 50*time.Millisecond, "sleep should block for at least the requested duration")
	// Upper bound guards against regressions that reinterpret the argument
	// (e.g. as seconds instead of milliseconds).
	assert.Less(t, elapsed, 5*time.Second, "sleep should not block dramatically longer than requested")

	// Zero is allowed and returns immediately.
	_, err = rt.vm.RunString(`shisho.sleep(0)`)
	require.NoError(t, err)

	// Fractional milliseconds are supported.
	_, err = rt.vm.RunString(`shisho.sleep(1.5)`)
	require.NoError(t, err)
}

// TestValidateSleepMs exercises the boundary cases directly without paying
// the time.Sleep cost.
func TestValidateSleepMs(t *testing.T) {
	t.Parallel()

	valid := []float64{0, 0.5, 1, 1000, 1e9}
	for _, ms := range valid {
		t.Run(fmt.Sprintf("valid/%v", ms), func(t *testing.T) {
			assert.NoError(t, validateSleepMs(ms))
		})
	}

	cases := []struct {
		name    string
		ms      float64
		message string
	}{
		{"negative", -1, "finite non-negative"},
		{"NaN", math.NaN(), "finite non-negative"},
		{"+Inf", math.Inf(1), "finite non-negative"},
		{"-Inf", math.Inf(-1), "finite non-negative"},
	}
	for _, tc := range cases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			err := validateSleepMs(tc.ms)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "shisho.sleep")
			assert.Contains(t, err.Error(), tc.message)
		})
	}
}

func TestInjectHostAPIs_Sleep_InvalidArgs(t *testing.T) {
	t.Parallel()
	rt := newTestRuntime("official", "test-plugin")
	cfg := &mockConfigGetter{configs: map[string]*string{}}
	require.NoError(t, InjectHostAPIs(rt, cfg))

	tests := []struct {
		name        string
		js          string
		wantMessage string
	}{
		{"missing argument", `shisho.sleep()`, "argument is required"},
		{"negative", `shisho.sleep(-5)`, "finite non-negative"},
		{"NaN", `shisho.sleep(NaN)`, "finite non-negative"},
		{"positive Infinity", `shisho.sleep(Infinity)`, "finite non-negative"},
		{"negative Infinity", `shisho.sleep(-Infinity)`, "finite non-negative"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := rt.vm.RunString(tc.js)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "shisho.sleep")
			assert.Contains(t, err.Error(), tc.wantMessage)
		})
	}
}

func TestInjectHostAPIs_ConfigGetAll_Empty(t *testing.T) {
	t.Parallel()
	rt := newTestRuntime("official", "test-plugin")
	cfg := &mockConfigGetter{configs: map[string]*string{}}

	err := InjectHostAPIs(rt, cfg)
	require.NoError(t, err)

	val, err := rt.vm.RunString(`JSON.stringify(shisho.config.getAll())`)
	require.NoError(t, err)
	assert.Equal(t, "{}", val.String())
}

// newHostAPIRuntime returns a runtime with every host API injected, for tests
// of the capability-free APIs (crypto, compress, encoding).
func newHostAPIRuntime(t *testing.T) *Runtime {
	t.Helper()
	rt := newTestRuntime("shisho", "hostapi-test")
	require.NoError(t, InjectHostAPIs(rt, &mockConfigGetter{configs: map[string]*string{}}))
	return rt
}

// newHostAPIVM is newHostAPIRuntime's VM.
func newHostAPIVM(t *testing.T) *goja.Runtime {
	t.Helper()
	return newHostAPIRuntime(t).vm
}

// setBytes exposes data to JavaScript as an ArrayBuffer global named name.
func setBytes(t *testing.T, vm *goja.Runtime, name string, data []byte) {
	t.Helper()
	require.NoError(t, vm.Set(name, vm.NewArrayBuffer(data)))
}

// setHex exposes hex-encoded data to JavaScript as an ArrayBuffer global.
func setHex(t *testing.T, vm *goja.Runtime, name, hexData string) {
	t.Helper()
	data, err := hex.DecodeString(hexData)
	require.NoError(t, err)
	setBytes(t, vm, name, data)
}

// runBytes runs script and returns the ArrayBuffer it evaluates to.
func runBytes(t *testing.T, vm *goja.Runtime, script string) []byte {
	t.Helper()
	val, err := vm.RunString(script)
	require.NoError(t, err)
	ab, ok := val.Export().(goja.ArrayBuffer)
	require.True(t, ok, "script must return an ArrayBuffer, got %T", val.Export())
	return ab.Bytes()
}

// runHex runs script and returns the ArrayBuffer it evaluates to as hex.
func runHex(t *testing.T, vm *goja.Runtime, script string) string {
	t.Helper()
	return hex.EncodeToString(runBytes(t, vm, script))
}

func TestRunInterruptible_PanicThrowsToTheCaller(t *testing.T) {
	t.Parallel()
	rt := newHostAPIRuntime(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	rt.hookCtx = ctx

	// The work runs on another goroutine, where a panic would end the
	// process. It comes back to the VM's goroutine as a thrown JS error,
	// which goja unwinds like any other.
	thrown := func() (p any) {
		defer func() { p = recover() }()
		runInterruptible(rt, "shisho.test", func() int { panic("boom") })
		return nil
	}()
	value, ok := thrown.(goja.Value)
	require.True(t, ok, "a JS error, not a raw Go panic: %#v", thrown)
	assert.Equal(t, "shisho.test: boom", value.String())
}

func TestRunInterruptible_RefusesWhileAbandonedWorkRuns(t *testing.T) {
	t.Parallel()
	rt := newHostAPIRuntime(t)
	ctx, cancel := context.WithCancel(context.Background())
	rt.hookCtx = ctx
	cancel()
	// Canceled before the call: the work never starts.
	_, finished := runInterruptible(rt, "shisho.test", func() int {
		t.Error("the work ran after the deadline")
		return 1
	})
	assert.False(t, finished)

	// Cancel only once the work is running, so the call is abandoned
	// rather than refused up front.
	started := make(chan struct{})
	release := make(chan struct{})
	exited := make(chan struct{})
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	rt.hookCtx = ctx
	go func() {
		<-started
		cancel()
	}()
	_, finished = runInterruptible(rt, "shisho.test", func() int {
		defer close(exited)
		close(started)
		<-release
		return 1
	})
	assert.False(t, finished, "the deadline ends the call")

	// While that work still runs, another call throws instead of piling
	// up more background work, with or without a hook deadline, since
	// some hooks, such as onUninstalling, have none.
	for _, hookCtx := range []context.Context{context.Background(), nil} {
		rt.hookCtx = hookCtx
		thrown := func() (p any) {
			defer func() { p = recover() }()
			runInterruptible(rt, "shisho.test", func() int { return 1 })
			return nil
		}()
		require.NotNil(t, thrown)
		assert.Contains(t, fmt.Sprint(thrown), "shisho.test: an earlier call that ran past the hook timeout is still finishing")
	}

	// Once it finishes, its goroutine exits and calls work again.
	close(release)
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("the abandoned work never finished")
	}
	require.Eventually(t, func() bool { return !rt.backgroundWork.Load() }, 5*time.Second, time.Millisecond)
	rt.hookCtx = context.Background()
	got, finished := runInterruptible(rt, "shisho.test", func() int { return 2 })
	assert.True(t, finished)
	assert.Equal(t, 2, got)
}

func TestRunInterruptible_CallsBackToBack(t *testing.T) {
	t.Parallel()
	rt := newHostAPIRuntime(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	rt.hookCtx = ctx
	for i := range 1000 {
		got, finished := runInterruptible(rt, "shisho.test", func() int { return i })
		require.True(t, finished)
		require.Equal(t, i, got)
	}
}
