package plugins

import (
	"context"
	"fmt"
	"math"
	"os"
	"reflect"
	"time"

	"github.com/dop251/goja"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
)

var errDefinePropertyNotFound = errors.New("failed to get Object.defineProperty")

// ConfigGetter provides config values for a plugin at runtime.
type ConfigGetter interface {
	GetConfigRaw(ctx context.Context, scope, pluginID, key string) (*string, error)
	GetAllConfigRaw(ctx context.Context, scope, pluginID string) (map[string]*string, error)
}

// InjectHostAPIs sets up the shisho.* APIs in a plugin's goja runtime.
// The logPrefix is derived from the runtime's scope and pluginID.
// The configGetter provides config values for the plugin.
func InjectHostAPIs(rt *Runtime, configGetter ConfigGetter) error {
	vm := rt.vm
	pluginTag := rt.scope + "/" + rt.pluginID

	// Create the top-level shisho object
	shishoObj := vm.NewObject()
	if err := vm.Set("shisho", shishoObj); err != nil {
		return fmt.Errorf("failed to set shisho global: %w", err)
	}

	// Set dataDir property (lazily creates the directory on first access)
	if err := injectDataDirProperty(vm, shishoObj, rt); err != nil {
		return err
	}

	// Set up log namespace
	if err := injectLogNamespace(vm, shishoObj, pluginTag); err != nil {
		return err
	}

	// Set up top-level sleep function
	if err := injectSleepFunction(vm, shishoObj, rt); err != nil {
		return err
	}

	// Set up config namespace
	if err := injectConfigNamespace(vm, shishoObj, rt.scope, rt.pluginID, configGetter); err != nil {
		return err
	}

	// Set up http namespace
	if err := injectHTTPNamespace(vm, shishoObj, rt); err != nil {
		return err
	}

	// Set up fs namespace
	if err := injectFSNamespace(vm, shishoObj, rt); err != nil {
		return err
	}

	// Set up archive namespace
	if err := injectArchiveNamespace(vm, shishoObj, rt); err != nil {
		return err
	}

	// Set up xml namespace
	if err := injectXMLNamespace(vm, shishoObj); err != nil {
		return err
	}

	// Set up html namespace
	if err := injectHTMLNamespace(vm, shishoObj); err != nil {
		return err
	}

	// Set up yaml namespace
	if err := injectYAMLNamespace(vm, shishoObj); err != nil {
		return err
	}

	// Set up ffmpeg namespace
	if err := injectFFmpegNamespace(vm, shishoObj, rt); err != nil {
		return err
	}

	// Set up shell namespace
	if err := injectShellNamespace(vm, shishoObj, rt); err != nil {
		return err
	}

	// Set up url namespace
	if err := injectURLNamespace(vm, shishoObj); err != nil {
		return err
	}

	// Set up crypto, compress, and encoding namespaces
	if err := injectCryptoNamespace(vm, shishoObj, rt); err != nil {
		return err
	}
	if err := injectCompressNamespace(vm, shishoObj); err != nil {
		return err
	}
	if err := injectEncodingNamespace(vm, shishoObj); err != nil {
		return err
	}

	return nil
}

// injectDataDirProperty sets up shisho.dataDir as a string property.
// The directory is lazily created on first access via a getter.
func injectDataDirProperty(vm *goja.Runtime, shishoObj *goja.Object, rt *Runtime) error {
	if rt.dataDir == "" {
		return nil
	}

	// Define a getter that lazily creates the directory
	getter := vm.ToValue(func(_ goja.FunctionCall) goja.Value {
		if err := os.MkdirAll(rt.dataDir, 0755); err != nil {
			panic(vm.ToValue(fmt.Sprintf("shisho.dataDir: failed to create data directory: %v", err)))
		}
		return vm.ToValue(rt.dataDir)
	})

	// Use Object.defineProperty to set up a getter
	objectVal := vm.GlobalObject().Get("Object")
	defineProperty, ok := goja.AssertFunction(objectVal.ToObject(vm).Get("defineProperty"))
	if !ok {
		return errDefinePropertyNotFound
	}

	descriptor := vm.NewObject()
	descriptor.Set("get", getter)         //nolint:errcheck
	descriptor.Set("enumerable", true)    //nolint:errcheck
	descriptor.Set("configurable", false) //nolint:errcheck

	_, err := defineProperty(objectVal, shishoObj, vm.ToValue("dataDir"), descriptor)
	return err
}

var errSleepNotFinite = errors.New("shisho.sleep: ms must be a finite non-negative number")

// validateSleepMs enforces the rules for shisho.sleep's ms argument.
// Extracted so boundary cases can be unit-tested without actually sleeping.
func validateSleepMs(ms float64) error {
	if math.IsNaN(ms) || math.IsInf(ms, 0) || ms < 0 {
		return errSleepNotFinite
	}
	return nil
}

// injectSleepFunction sets up shisho.sleep(ms) as a blocking delay primitive.
// Plugins use this to implement exponential backoff between retries, since
// Goja has no Promise/setTimeout support.
//
// The sleep honors the current hook's context (set by invokeHook in hooks.go)
// so a long sleep inside a hook that has exceeded its deadline unblocks
// immediately instead of sitting in time.Sleep. vm.Interrupt alone cannot do
// this — interrupts only fire between JS statements, not inside native calls.
func injectSleepFunction(vm *goja.Runtime, shishoObj *goja.Object, rt *Runtime) error {
	sleepFn := func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(vm.ToValue("shisho.sleep: ms argument is required"))
		}
		ms := call.Argument(0).ToFloat()
		if err := validateSleepMs(ms); err != nil {
			panic(vm.ToValue(err.Error()))
		}
		duration := time.Duration(ms * float64(time.Millisecond))
		ctx := rt.hookCtx
		if ctx == nil {
			// No hook ctx (e.g., direct unit test of shisho.sleep outside a
			// hook runner). Fall back to a plain time.Sleep.
			time.Sleep(duration)
			return goja.Undefined()
		}
		timer := time.NewTimer(duration)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			// Call vm.Interrupt directly instead of relying on the hook
			// runner's watcher goroutine. The watcher also races ctx.Done
			// and would eventually fire, but there's a window where the
			// select here unblocks first, JS resumes with the statement
			// after shisho.sleep(...), and the function returns normally
			// before the watcher gets scheduled. Calling Interrupt inline
			// guarantees the very next JS instruction throws an uncatchable
			// *goja.InterruptedError, giving callers one error type for
			// every cancellation path.
			rt.vm.Interrupt(ctx.Err())
		}
		return goja.Undefined()
	}
	if err := shishoObj.Set("sleep", sleepFn); err != nil {
		return fmt.Errorf("failed to set shisho.sleep: %w", err)
	}
	return nil
}

// injectLogNamespace sets up shisho.log with debug/info/warn/error methods.
func injectLogNamespace(vm *goja.Runtime, shishoObj *goja.Object, pluginTag string) error {
	log := logger.New()
	logObj := vm.NewObject()
	if err := shishoObj.Set("log", logObj); err != nil {
		return fmt.Errorf("failed to set shisho.log: %w", err)
	}

	logObj.Set("debug", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		msg := call.Argument(0).String()
		log.Debug(msg, logger.Data{"plugin": pluginTag})
		return goja.Undefined()
	})
	logObj.Set("info", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		msg := call.Argument(0).String()
		log.Info(msg, logger.Data{"plugin": pluginTag})
		return goja.Undefined()
	})
	logObj.Set("warn", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		msg := call.Argument(0).String()
		log.Warn(msg, logger.Data{"plugin": pluginTag})
		return goja.Undefined()
	})
	logObj.Set("error", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		msg := call.Argument(0).String()
		log.Error(msg, logger.Data{"plugin": pluginTag})
		return goja.Undefined()
	})

	return nil
}

// injectConfigNamespace sets up shisho.config with get/getAll methods.
func injectConfigNamespace(vm *goja.Runtime, shishoObj *goja.Object, scope, pluginID string, configGetter ConfigGetter) error {
	configObj := vm.NewObject()
	if err := shishoObj.Set("config", configObj); err != nil {
		return fmt.Errorf("failed to set shisho.config: %w", err)
	}

	configObj.Set("get", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		key := call.Argument(0).String()
		ctx := context.Background()
		val, err := configGetter.GetConfigRaw(ctx, scope, pluginID, key)
		if err != nil {
			panic(vm.ToValue(fmt.Sprintf("shisho.config.get failed: %v", err)))
		}
		if val == nil {
			return goja.Undefined()
		}
		return vm.ToValue(*val)
	})

	configObj.Set("getAll", func(_ goja.FunctionCall) goja.Value { //nolint:errcheck
		ctx := context.Background()
		all, err := configGetter.GetAllConfigRaw(ctx, scope, pluginID)
		if err != nil {
			panic(vm.ToValue(fmt.Sprintf("shisho.config.getAll failed: %v", err)))
		}
		result := vm.NewObject()
		for k, v := range all {
			if v != nil {
				result.Set(k, *v) //nolint:errcheck
			}
		}
		return result
	})

	return nil
}

// throwf throws a JavaScript error whose message starts with the host API's
// name, such as "shisho.crypto.hash: unknown algorithm".
func throwf(vm *goja.Runtime, api, format string, args ...any) {
	panic(vm.ToValue(api + ": " + fmt.Sprintf(format, args...)))
}

// bytesArg returns argument i, which must be an ArrayBuffer, as its bytes. The
// slice is the buffer's own memory, so never write to it.
func bytesArg(vm *goja.Runtime, call goja.FunctionCall, i int, api, name string) []byte {
	data, ok := arrayBufferBytes(call.Argument(i))
	if !ok {
		throwf(vm, api, "%s must be an ArrayBuffer", name)
	}
	return data
}

// optionalBytesArg is bytesArg for a value that may be null or undefined,
// which gives nil.
func optionalBytesArg(vm *goja.Runtime, val goja.Value, api, name string) []byte {
	if isAbsent(val) {
		return nil
	}
	data, ok := arrayBufferBytes(val)
	if !ok {
		throwf(vm, api, "%s must be an ArrayBuffer", name)
	}
	return data
}

var arrayBufferType = reflect.TypeOf(goja.ArrayBuffer{})

// arrayBufferBytes returns an ArrayBuffer's bytes. It checks the export type
// before exporting, because exporting any other object runs its getters and
// turns a sparse array into a slice as long as the array claims to be.
func arrayBufferBytes(val goja.Value) ([]byte, bool) {
	obj, ok := val.(*goja.Object)
	if !ok || obj.ExportType() != arrayBufferType {
		return nil, false
	}
	ab, ok := obj.Export().(goja.ArrayBuffer)
	if !ok {
		return nil, false
	}
	return ab.Bytes(), true
}

// stringArg returns argument i, which must be a string.
func stringArg(vm *goja.Runtime, call goja.FunctionCall, i int, api, name string) string {
	val := call.Argument(i)
	if !isString(val) {
		throwf(vm, api, "%s must be a string", name)
	}
	return val.String()
}

func isString(val goja.Value) bool {
	_, ok := val.Export().(string)
	return ok && !isAbsent(val)
}

// isAbsent reports whether a JavaScript value is missing, undefined, or null.
func isAbsent(val goja.Value) bool {
	return val == nil || goja.IsUndefined(val) || goja.IsNull(val)
}

// option returns the named field of an options object passed as argument i,
// or nil when the argument or the field is absent.
func option(vm *goja.Runtime, call goja.FunctionCall, i int, name string) goja.Value {
	opts := call.Argument(i)
	if isAbsent(opts) {
		return nil
	}
	val := opts.ToObject(vm).Get(name)
	if isAbsent(val) {
		return nil
	}
	return val
}

// intValue returns val as an int when it is a number holding an integer from
// lowest to highest. Other types fail rather than convert, so null doesn't
// become 0.
func intValue(val goja.Value, lowest, highest int) (int, bool) {
	var f float64
	switch n := val.Export().(type) {
	case int64:
		f = float64(n)
	case float64:
		f = n
	default:
		return 0, false
	}
	if math.IsNaN(f) || f != math.Trunc(f) || f < float64(lowest) || f > float64(highest) {
		return 0, false
	}
	return int(f), true
}

// runInterruptible runs CPU-bound native work whose cost the plugin's input
// decides, such as a key derivation with an iteration count read from a file,
// so the hook deadline can end the call. vm.Interrupt only fires between
// statements, so without this the work would hold Runtime.mu past the
// timeout. When the deadline wins, the VM is interrupted, the work finishes
// in the background, and its result is dropped. Until it does, further calls
// throw, so a plugin can't pile up background work. work runs on another
// goroutine, so it must not touch the VM; a panic in it is thrown here, on
// the VM's goroutine, as a JS error, which goja unwinds as it does any other.
// A raw Go panic would skip goja's cleanup of its pending jobs.
func runInterruptible[T any](rt *Runtime, api string, work func() T) (T, bool) {
	var zero T
	const busy = "an earlier call that ran past the hook timeout is still finishing; try again later"
	ctx := rt.hookCtx
	if ctx == nil {
		// Code outside a hook, such as onUninstalling, has no deadline, so
		// the work runs here, but not alongside abandoned work.
		if rt.backgroundWork.Load() {
			throwf(rt.vm, api, busy)
		}
		return work(), true
	}
	if err := ctx.Err(); err != nil {
		rt.vm.Interrupt(err)
		return zero, false
	}
	if !rt.backgroundWork.CompareAndSwap(false, true) {
		throwf(rt.vm, api, busy)
	}

	type outcome struct {
		value    T
		panicked any
	}
	done := make(chan outcome, 1)
	go func() {
		var result outcome
		func() {
			defer func() { result.panicked = recover() }()
			result.value = work()
		}()
		// Clear the flag before sending, so a caller that got the result
		// can call again at once.
		rt.backgroundWork.Store(false)
		done <- result
	}()
	select {
	case result := <-done:
		if result.panicked != nil {
			throwf(rt.vm, api, "%v", result.panicked)
		}
		return result.value, true
	case <-ctx.Done():
		rt.vm.Interrupt(ctx.Err())
		return zero, false
	}
}
