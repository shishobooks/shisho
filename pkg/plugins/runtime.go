package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/version"
)

// ErrVersionIncompatible is returned when a plugin requires a newer Shisho version.
// The Manager uses this to distinguish version incompatibility from other load errors
// and set the appropriate PluginStatusNotSupported status.
type ErrVersionIncompatible struct {
	PluginMinVersion string
	CurrentVersion   string
}

func (e *ErrVersionIncompatible) Error() string {
	return fmt.Sprintf("plugin requires Shisho version %s or later (current: %s)", e.PluginMinVersion, e.CurrentVersion)
}

// Runtime wraps a goja VM for a single plugin. It loads manifest.json,
// executes main.js (which defines a `plugin` global via IIFE), and extracts
// hook function references.
type Runtime struct {
	vm       *goja.Runtime
	mu       sync.RWMutex // Held exclusively (Lock) for every hook call: a goja VM is not goroutine-safe
	manifest *Manifest
	scope    string
	pluginID string
	dataDir  string // Persistent data directory for this plugin

	// Hook function references (nil if not provided by the plugin)
	inputConverter   goja.Value
	fileParser       goja.Value
	metadataEnricher goja.Value
	onUninstalling   goja.Callable // Optional lifecycle hook called before uninstall

	// fsCtx is the filesystem context for the current hook invocation.
	// Set by hook execution code before invoking hooks, cleared after.
	fsCtx *FSContext

	// hookCtx is the Go context for the current hook invocation. Blocking
	// host APIs (sleep, http, ffmpeg, shell) read this to thread cancellation
	// into their native calls — goja's vm.Interrupt only fires between JS
	// statements, not inside time.Sleep / http.Client.Do / exec.Cmd.Run.
	// Set by invokeHook before calling JS, cleared after.
	hookCtx context.Context //nolint:containedctx // see comment above

	// hookLog buffers the current hook call's shisho.log lines for the
	// HookLog its context carries, or is nil when there is none. Set by
	// lockForHook while rt.mu is held, cleared before it is released.
	hookLog *hookLogBuffer

	// onLockWait, when set, is called by lockForHook just before it blocks
	// on mu while another hook call holds it. Tests use it to know a call
	// is waiting.
	onLockWait func()

	// codeHash is a hash of the manifest and main.js the runtime was loaded
	// from.
	codeHash string

	// loadWarning holds a non-fatal warning from plugin load (e.g., missing fields declaration).
	// The Manager can check this after successful load and store it in Plugin.LoadError.
	loadWarning string
}

// PluginLoadTimeout is how long a plugin's main.js may run when it loads.
const PluginLoadTimeout = time.Minute

// LoadPlugin creates a new Runtime by reading manifest.json and executing main.js
// from the given plugin directory, without host APIs.
func LoadPlugin(dir, scope, pluginID string) (*Runtime, error) {
	return loadPlugin(dir, scope, pluginID, nil, PluginLoadTimeout)
}

// prepareError is a failure of loadPlugin's prepare step, which is the
// server's fault rather than the plugin's.
type prepareError struct{ err error }

func (e *prepareError) Error() string { return e.err.Error() }
func (e *prepareError) Unwrap() error { return e.err }

// loadPlugin is LoadPlugin, calling prepare, when set, on the new Runtime
// before main.js runs, so the bundle's top-level code can use what it sets
// up. A prepare failure is returned as a *prepareError. main.js runs under
// timeout, as a hook does, so a loop or a host API that waits can't hold the
// load, and the plugin's lock, forever.
func loadPlugin(dir, scope, pluginID string, prepare func(*Runtime) error, timeout time.Duration) (*Runtime, error) {
	// 1. Read and parse manifest.json
	manifestPath := filepath.Join(dir, "manifest.json")
	manifestData, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read manifest.json")
	}

	manifest, err := ParseManifest(manifestData)
	if err != nil {
		return nil, errors.Wrap(err, "failed to parse manifest")
	}

	// 2. Check version compatibility before loading JS
	if manifest.MinShishoVersion != "" && !version.IsCompatible(manifest.MinShishoVersion) {
		return nil, &ErrVersionIncompatible{
			PluginMinVersion: manifest.MinShishoVersion,
			CurrentVersion:   version.Version,
		}
	}

	// 3. Read main.js
	mainJSPath := filepath.Join(dir, "main.js")
	mainJS, err := os.ReadFile(mainJSPath)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read main.js")
	}

	// 3. Create new goja runtime
	vm := goja.New()
	rt := &Runtime{
		vm:       vm,
		manifest: manifest,
		scope:    scope,
		pluginID: pluginID,
		codeHash: codeHash(manifestData, mainJS),
	}
	if prepare != nil {
		if err := prepare(rt); err != nil {
			return nil, &prepareError{err: err}
		}
	}

	// 4. Run main.js and read its exports, under one time limit. Reading
	// the exports can run the plugin's code too, through getters.
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	invokeHook(ctx, rt, func() {
		err = runTopLevel(rt, mainJS)
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, errors.Errorf("main.js took longer than %s to run", timeout)
		}
		return nil, err
	}

	// 5. Validate: If manifest declares a capability but JS doesn't export it -> warning (don't fail)
	// (Warnings are silent for now; could be logged in the future)

	// 6. Validate: If JS exports a hook but manifest doesn't declare it -> error (fail load)
	if rt.inputConverter != nil && manifest.Capabilities.InputConverter == nil {
		return nil, errors.New("plugin exports 'inputConverter' but manifest does not declare it in capabilities")
	}
	if rt.fileParser != nil && manifest.Capabilities.FileParser == nil {
		return nil, errors.New("plugin exports 'fileParser' but manifest does not declare it in capabilities")
	}
	if rt.metadataEnricher != nil && manifest.Capabilities.MetadataEnricher == nil {
		return nil, errors.New("plugin exports 'metadataEnricher' but manifest does not declare it in capabilities")
	}

	// 7. Validate metadataEnricher fields (if declared)
	if manifest.Capabilities.MetadataEnricher != nil {
		enricherCap := manifest.Capabilities.MetadataEnricher
		if len(enricherCap.Fields) == 0 {
			// Missing or empty fields: disable the enricher hook but don't fail load
			rt.metadataEnricher = nil
			rt.loadWarning = "metadataEnricher requires fields declaration"
		} else {
			// Validate that all field names are valid
			for _, f := range enricherCap.Fields {
				if !IsValidMetadataField(f) {
					return nil, errors.Errorf("invalid metadata field %q in metadataEnricher.fields", f)
				}
			}
		}
	}

	return rt, nil
}

// runTopLevel runs main.js and takes the hooks from the `plugin` global it
// defines. A panic in it, such as an exception thrown by a getter on
// `plugin`, is returned as an error, so a plugin can't crash the server. It
// must run inside invokeHook.
func runTopLevel(rt *Runtime, mainJS []byte) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = recoveredError(r)
		}
	}()

	vm := rt.vm
	if _, err := vm.RunString(string(mainJS)); err != nil {
		return errors.Wrap(ownError(err), "failed to execute main.js")
	}

	pluginVal := vm.Get("plugin")
	if pluginVal == nil || goja.IsUndefined(pluginVal) || goja.IsNull(pluginVal) {
		return errors.New("main.js did not define a 'plugin' global")
	}
	pluginObj := pluginVal.ToObject(vm)
	if pluginObj == nil {
		return errors.New("'plugin' global is not an object")
	}

	rt.inputConverter = extractHook(pluginObj, "inputConverter")
	rt.fileParser = extractHook(pluginObj, "fileParser")
	rt.metadataEnricher = extractHook(pluginObj, "metadataEnricher")

	// The lifecycle hook needs no manifest capability.
	if val := pluginObj.Get("onUninstalling"); val != nil && !goja.IsUndefined(val) && !goja.IsNull(val) {
		if fn, ok := goja.AssertFunction(val); ok {
			rt.onUninstalling = fn
		}
	}
	return nil
}

// codeHash returns a hash of a plugin's manifest and main.js.
func codeHash(manifest, mainJS []byte) string {
	h := sha256.New()
	// Each part's length goes first, so moving bytes between them changes
	// the hash.
	for _, part := range [][]byte{manifest, mainJS} {
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(part)))
		h.Write(size[:])
		h.Write(part)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// extractHook reads a property from the plugin object and returns the value
// if it is defined and non-null, otherwise returns nil.
func extractHook(obj *goja.Object, name string) goja.Value {
	val := obj.Get(name)
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return nil
	}
	return val
}

// Manifest returns the parsed manifest.
func (rt *Runtime) Manifest() *Manifest {
	return rt.manifest
}

// Scope returns the plugin's scope (e.g., "shisho").
func (rt *Runtime) Scope() string {
	return rt.scope
}

// PluginID returns the plugin's ID (e.g., "goodreads-metadata").
func (rt *Runtime) PluginID() string {
	return rt.pluginID
}

// CodeHash returns a hash of the manifest and main.js the runtime was loaded
// from, which changes whenever the plugin's code does, even under the same
// version.
func (rt *Runtime) CodeHash() string {
	return rt.codeHash
}

// LoadWarning returns any non-fatal warning from plugin load.
// Empty string means no warning.
func (rt *Runtime) LoadWarning() string {
	return rt.loadWarning
}

// HookTypes returns the list of hook type strings this plugin provides,
// sorted alphabetically for deterministic output.
// reconcileHookOrder builds the hook order rows from it, so a new hook type
// must be listed here and in validHookTypes.
func (rt *Runtime) HookTypes() []string {
	var hooks []string
	if rt.inputConverter != nil {
		hooks = append(hooks, "inputConverter")
	}
	if rt.fileParser != nil {
		hooks = append(hooks, "fileParser")
	}
	if rt.metadataEnricher != nil {
		hooks = append(hooks, "metadataEnricher")
	}
	sort.Strings(hooks)
	return hooks
}

// SetFSContext sets the filesystem context for the current hook invocation.
// Called by hook execution code before invoking hooks. Pass nil to clear.
func (rt *Runtime) SetFSContext(ctx *FSContext) {
	rt.fsCtx = ctx
}
