package worker

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// logWarnOutsideLibraryJobs names the functions whose logWarn closures run
// outside any library job, so deleting a library never stops them.
var logWarnOutsideLibraryJobs = map[string]string{
	"processPendingEvents": "the monitor runs outside any library job",
}

// Every logWarn closure in the worker stays quiet once its library was
// deleted, as scanWarn does: a scan or hash generation stopped by the delete
// fails the files it was halfway through, and that isn't a problem with them.
// The tests that delete a library mid-job delete it before any worker is
// halfway through a file, so they can't catch a step that warns anyway.
func TestLogWarnClosuresStayQuietOnceTheLibraryIsDeleted(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob("*.go")
	require.NoError(t, err)
	fset := token.NewFileSet()
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		require.NoError(t, err)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if _, exempt := logWarnOutsideLibraryJobs[fn.Name.Name]; exempt {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				assign, ok := n.(*ast.AssignStmt)
				if !ok {
					return true
				}
				for i, lhs := range assign.Lhs {
					name, ok := lhs.(*ast.Ident)
					if !ok || name.Name != "logWarn" || i >= len(assign.Rhs) {
						continue
					}
					lit, ok := assign.Rhs[i].(*ast.FuncLit)
					if !ok || callsLibraryDeleted(lit.Body) {
						continue
					}
					t.Errorf("%s: logWarn in %s warns without checking libraryDeleted; use scanWarn(ctx, log, jobLog) instead, or list %s in logWarnOutsideLibraryJobs if it runs outside any library job",
						fset.Position(assign.Pos()), fn.Name.Name, fn.Name.Name)
				}
				return true
			})
		}
	}
}

// callsLibraryDeleted reports whether body calls libraryDeleted.
func callsLibraryDeleted(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return !found
		}
		if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == "libraryDeleted" {
			found = true
		}
		return !found
	})
	return found
}

// warnThroughJobWarnFiles are the files whose steps run in a library job and
// warn straight to its job log, so they warn through jobWarn instead.
var warnThroughJobWarnFiles = []string{"scan_orphans.go", "hash_generation.go"}

// Orphan cleanup and hash generation warn through jobWarn, which stays quiet
// once the library is deleted, not through jobLog.Warn directly.
func TestLibraryJobStepsWarnThroughJobWarn(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	for _, path := range warnThroughJobWarnFiles {
		file, err := parser.ParseFile(fset, path, nil, 0)
		require.NoError(t, err)
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Warn" {
				return true
			}
			if recv, ok := sel.X.(*ast.Ident); ok && recv.Name == "jobLog" {
				t.Errorf("%s: jobLog.Warn warns even once the library is deleted; use warn := jobWarn(ctx, jobLog)", fset.Position(call.Pos()))
			}
			return true
		})
	}
}

// A closure that writes a line to the server log and to a JobLogger with
// Info or Warn logs it to the server twice, since JobLogger writes to the
// server too. Such closures use scanInfo and scanWarn, which keep the line in
// the job log with JobLogger.Store.
func TestLogClosuresLogToTheServerOnce(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob("*.go")
	require.NoError(t, err)
	fset := token.NewFileSet()
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		require.NoError(t, err)
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.FuncLit)
			if !ok {
				return true
			}
			var toServer, toJobLogger bool
			ast.Inspect(lit.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || (sel.Sel.Name != "Info" && sel.Sel.Name != "Warn") {
					return true
				}
				switch recv := sel.X.(type) {
				case *ast.Ident:
					toServer = toServer || recv.Name == "log"
					toJobLogger = toJobLogger || recv.Name == "jobLog"
				case *ast.SelectorExpr:
					toServer = toServer || recv.Sel.Name == "log"
					toJobLogger = toJobLogger || recv.Sel.Name == "JobLog"
				case *ast.CallExpr:
					// logger.FromContext(ctx).Warn(...)
					if fun, ok := recv.Fun.(*ast.SelectorExpr); ok && fun.Sel.Name == "FromContext" {
						toServer = true
					}
				}
				return true
			})
			if toServer && toJobLogger {
				t.Errorf("%s: this closure logs each line to the server twice, through log and the JobLogger; use scanInfo(log, jobLog) or scanWarn(ctx, log, jobLog)", fset.Position(lit.Pos()))
			}
			return true
		})
	}
}
