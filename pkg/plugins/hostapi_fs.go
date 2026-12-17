package plugins

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/dop251/goja"
	"github.com/gabriel-vasile/mimetype"
	"github.com/pkg/errors"
)

// FSContext tracks allowed paths and temp dir for a single hook invocation.
// It controls what filesystem operations a plugin can perform.
//
// allowedPaths grants read+write on hook-provided paths (e.g. a file parser's
// sourcePath, an input converter's targetDir). Callers pass a file path for
// file-only scope or a directory for subtree scope — there is no third option,
// because isPathWithin does prefix matching against a trailing separator.
//
// allowedReadOnlyPaths is a strict subset of allowedPaths' semantics but only
// grants reads. Used by the metadata enricher to expose the enrichment target
// without letting the plugin overwrite the user's book file.
type FSContext struct {
	pluginDir            string         // Plugin's own directory (always accessible)
	dataDir              string         // Persistent data directory (always accessible, read+write)
	allowedPaths         []string       // Hook-provided paths (read+write)
	allowedReadOnlyPaths []string       // Hook-provided paths (read-only)
	fileAccessCap        *FileAccessCap // From manifest (nil = no global file access)
	tempDir              string         // Lazy-created temp directory path
	tempDirOnce          sync.Once      // Ensures tempDir is created only once
}

// NewFSContext creates a new FSContext for a hook invocation.
func NewFSContext(pluginDir, dataDir string, allowedPaths []string, fileAccessCap *FileAccessCap) *FSContext {
	return &FSContext{
		pluginDir:     absDir(pluginDir),
		dataDir:       absDir(dataDir),
		allowedPaths:  allowedPaths,
		fileAccessCap: fileAccessCap,
	}
}

// absDir makes a configured directory absolute so it compares against the
// absolute paths the access checks build. The plugin and data directories come
// from config, which may set relative paths (the dev config does).
func absDir(dir string) string {
	if dir == "" {
		return ""
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// SetReadOnlyAllowedPaths replaces the set of paths the plugin may read but
// not write. Pass a file path for file-only scope, or a directory for subtree
// scope (same semantics as allowedPaths).
func (ctx *FSContext) SetReadOnlyAllowedPaths(paths []string) {
	ctx.allowedReadOnlyPaths = paths
}

// Cleanup removes the temp directory if it was created.
func (ctx *FSContext) Cleanup() error {
	if ctx.tempDir != "" {
		return os.RemoveAll(ctx.tempDir)
	}
	return nil
}

// getOrCreateTempDir lazily creates and returns the temp directory path.
func (ctx *FSContext) getOrCreateTempDir() (string, error) {
	var createErr error
	ctx.tempDirOnce.Do(func() {
		dir, err := os.MkdirTemp("", "shisho-plugin-*")
		if err != nil {
			createErr = err
			return
		}
		ctx.tempDir = dir
	})
	if createErr != nil {
		return "", createErr
	}
	return ctx.tempDir, nil
}

// isReadAllowed checks if the given path is allowed for read operations.
func (ctx *FSContext) isReadAllowed(path string) bool {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}

	// Always allow the plugin's own, data and temp directories
	if ctx.isInPrivateDir(absPath) {
		return true
	}

	// Always allow hook-provided paths
	for _, allowed := range ctx.allowedPaths {
		absAllowed, err := filepath.Abs(allowed)
		if err != nil {
			continue
		}
		// Exact match or prefix (for directory paths)
		if absPath == absAllowed || isPathWithin(absPath, absAllowed) {
			return true
		}
	}

	// Read-only hook-provided paths also allow reads
	for _, allowed := range ctx.allowedReadOnlyPaths {
		absAllowed, err := filepath.Abs(allowed)
		if err != nil {
			continue
		}
		if absPath == absAllowed || isPathWithin(absPath, absAllowed) {
			return true
		}
	}

	// Check fileAccess capability
	if ctx.fileAccessCap != nil {
		return ctx.fileAccessCap.Level == "read" || ctx.fileAccessCap.Level == "readwrite"
	}

	return false
}

// isInPrivateDir reports whether absPath is inside the plugin's own directory,
// its persistent data directory, or its temp directory.
func (ctx *FSContext) isInPrivateDir(absPath string) bool {
	if isPathWithin(absPath, ctx.pluginDir) {
		return true
	}
	if ctx.dataDir != "" && isPathWithin(absPath, ctx.dataDir) {
		return true
	}
	return ctx.tempDir != "" && isPathWithin(absPath, ctx.tempDir)
}

// writeMode returns the mode requested when a write creates a new file. Files
// in the plugin's own, data and temp directories are private to Shisho (0600).
// Every other permitted path, such as a hook-provided destination or a path
// allowed by the readwrite fileAccess capability, holds output other tools may
// read, so it gets 0644 like Shisho's other generated files. Overwriting an
// existing file keeps its mode, since os.WriteFile applies the mode only on
// creation. The private-directory check wins even when another rule also
// allows the path. There is deliberately no SDK option to choose a mode.
func (ctx *FSContext) writeMode(path string) os.FileMode {
	absPath, err := filepath.Abs(path)
	if err != nil || ctx.isInPrivateDir(absPath) {
		return 0600
	}
	return 0644
}

// isWriteAllowed checks if the given path is allowed for write operations.
func (ctx *FSContext) isWriteAllowed(path string) bool {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}

	// Always allow the plugin's own, data and temp directories
	if ctx.isInPrivateDir(absPath) {
		return true
	}

	// Always allow hook-provided paths
	for _, allowed := range ctx.allowedPaths {
		absAllowed, err := filepath.Abs(allowed)
		if err != nil {
			continue
		}
		if absPath == absAllowed || isPathWithin(absPath, absAllowed) {
			return true
		}
	}

	// Check fileAccess capability - only "readwrite" allows writes
	if ctx.fileAccessCap != nil {
		return ctx.fileAccessCap.Level == "readwrite"
	}

	return false
}

// isPathWithin checks if child is within or equal to parent directory.
//
// Known gap: it compares cleaned paths and does not resolve symlinks. A fix
// cannot simply call filepath.EvalSymlinks, which fails for write targets
// that do not exist yet, so it must handle both cases.
func isPathWithin(child, parent string) bool {
	// Clean both paths
	child = filepath.Clean(child)
	parent = filepath.Clean(parent)

	if child == parent {
		return true
	}

	// Ensure parent ends with separator for prefix matching.
	// Special-case root "/" which is already terminated.
	parentPrefix := parent
	if !strings.HasSuffix(parentPrefix, string(filepath.Separator)) {
		parentPrefix += string(filepath.Separator)
	}
	return strings.HasPrefix(child, parentPrefix)
}

// injectFSNamespace sets up shisho.fs on the given shisho object.
// Functions read from rt.fsCtx to determine access permissions.
func injectFSNamespace(vm *goja.Runtime, shishoObj *goja.Object, rt *Runtime) error {
	fsObj := vm.NewObject()
	if err := shishoObj.Set("fs", fsObj); err != nil {
		return fmt.Errorf("failed to set shisho.fs: %w", err)
	}

	fsObj.Set("readFile", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		ctx := rt.fsCtx
		if ctx == nil {
			throwError(vm, "shisho.fs.readFile: no filesystem context available")
		}
		if len(call.Arguments) < 1 {
			throwError(vm, "shisho.fs.readFile: path argument is required")
		}
		path := call.Argument(0).String()

		if !ctx.isReadAllowed(path) {
			throwError(vm, "shisho.fs.readFile: access denied for path: "+path)
		}

		data, err := os.ReadFile(path)
		if err != nil {
			throwError(vm, "shisho.fs.readFile: "+err.Error())
		}

		// Return as ArrayBuffer
		return vm.ToValue(vm.NewArrayBuffer(data))
	})

	fsObj.Set("readTextFile", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		ctx := rt.fsCtx
		if ctx == nil {
			throwError(vm, "shisho.fs.readTextFile: no filesystem context available")
		}
		if len(call.Arguments) < 1 {
			throwError(vm, "shisho.fs.readTextFile: path argument is required")
		}
		path := call.Argument(0).String()

		if !ctx.isReadAllowed(path) {
			throwError(vm, "shisho.fs.readTextFile: access denied for path: "+path)
		}

		data, err := os.ReadFile(path)
		if err != nil {
			throwError(vm, "shisho.fs.readTextFile: "+err.Error())
		}

		return vm.ToValue(string(data))
	})

	fsObj.Set("writeFile", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		ctx := rt.fsCtx
		if ctx == nil {
			throwError(vm, "shisho.fs.writeFile: no filesystem context available")
		}
		if len(call.Arguments) < 2 {
			throwError(vm, "shisho.fs.writeFile: path and data arguments are required")
		}
		path := call.Argument(0).String()

		if !ctx.isWriteAllowed(path) {
			throwError(vm, "shisho.fs.writeFile: access denied for path: "+path)
		}

		// Extract data from ArrayBuffer
		dataArg := call.Argument(1)
		ab, ok := dataArg.Export().(goja.ArrayBuffer)
		if !ok {
			throwError(vm, "shisho.fs.writeFile: data must be an ArrayBuffer")
		}

		err := os.WriteFile(path, ab.Bytes(), ctx.writeMode(path))
		if err != nil {
			throwError(vm, "shisho.fs.writeFile: "+err.Error())
		}

		return goja.Undefined()
	})

	fsObj.Set("writeTextFile", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		ctx := rt.fsCtx
		if ctx == nil {
			throwError(vm, "shisho.fs.writeTextFile: no filesystem context available")
		}
		if len(call.Arguments) < 2 {
			throwError(vm, "shisho.fs.writeTextFile: path and content arguments are required")
		}
		path := call.Argument(0).String()
		content := call.Argument(1).String()

		if !ctx.isWriteAllowed(path) {
			throwError(vm, "shisho.fs.writeTextFile: access denied for path: "+path)
		}

		err := os.WriteFile(path, []byte(content), ctx.writeMode(path))
		if err != nil {
			throwError(vm, "shisho.fs.writeTextFile: "+err.Error())
		}

		return goja.Undefined()
	})

	fsObj.Set("exists", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		ctx := rt.fsCtx
		if ctx == nil {
			throwError(vm, "shisho.fs.exists: no filesystem context available")
		}
		if len(call.Arguments) < 1 {
			throwError(vm, "shisho.fs.exists: path argument is required")
		}
		path := call.Argument(0).String()

		if !ctx.isReadAllowed(path) {
			throwError(vm, "shisho.fs.exists: access denied for path: "+path)
		}

		_, err := os.Stat(path)
		return vm.ToValue(err == nil)
	})

	fsObj.Set("detectMimeType", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		const api = "shisho.fs.detectMimeType"
		ctx := rt.fsCtx
		if ctx == nil {
			throwf(vm, api, "no filesystem context available")
		}
		if len(call.Arguments) < 1 {
			throwf(vm, api, "path argument is required")
		}
		path := call.Argument(0).String()
		if !ctx.isReadAllowed(path) {
			throwf(vm, api, "read access denied for path: %s", path)
		}
		mtype, err := detectFileMimeType(path)
		if err != nil {
			throwf(vm, api, "%v", err)
		}
		return vm.ToValue(mtype)
	})

	fsObj.Set("mkdir", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		ctx := rt.fsCtx
		if ctx == nil {
			throwError(vm, "shisho.fs.mkdir: no filesystem context available")
		}
		if len(call.Arguments) < 1 {
			throwError(vm, "shisho.fs.mkdir: path argument is required")
		}
		path := call.Argument(0).String()

		if !ctx.isWriteAllowed(path) {
			throwError(vm, "shisho.fs.mkdir: access denied for path: "+path)
		}

		err := os.MkdirAll(path, 0755)
		if err != nil {
			throwError(vm, "shisho.fs.mkdir: "+err.Error())
		}

		return goja.Undefined()
	})

	fsObj.Set("listDir", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		ctx := rt.fsCtx
		if ctx == nil {
			throwError(vm, "shisho.fs.listDir: no filesystem context available")
		}
		if len(call.Arguments) < 1 {
			throwError(vm, "shisho.fs.listDir: path argument is required")
		}
		path := call.Argument(0).String()

		if !ctx.isReadAllowed(path) {
			throwError(vm, "shisho.fs.listDir: access denied for path: "+path)
		}

		entries, err := os.ReadDir(path)
		if err != nil {
			throwError(vm, "shisho.fs.listDir: "+err.Error())
		}

		names := make([]interface{}, len(entries))
		for i, entry := range entries {
			names[i] = entry.Name()
		}

		return vm.ToValue(names)
	})

	fsObj.Set("tempDir", func(_ goja.FunctionCall) goja.Value { //nolint:errcheck
		ctx := rt.fsCtx
		if ctx == nil {
			throwError(vm, "shisho.fs.tempDir: no filesystem context available")
		}

		dir, err := ctx.getOrCreateTempDir()
		if err != nil {
			throwError(vm, "shisho.fs.tempDir: "+err.Error())
		}

		return vm.ToValue(dir)
	})

	return nil
}

// detectFileMimeType returns the MIME type a scan detects for the file at
// path, from the start of its contents. Only a regular file is read, since
// reading a pipe could wait forever, past the hook's time limit.
func detectFileMimeType(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.Errorf("%s is not a file", path)
	}
	mtype, err := mimetype.DetectFile(path)
	if err != nil {
		return "", err
	}
	return mtype.String(), nil
}
