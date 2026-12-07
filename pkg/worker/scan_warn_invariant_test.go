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
