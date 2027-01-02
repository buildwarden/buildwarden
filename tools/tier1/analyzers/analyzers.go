// Package analyzers holds tier 1's source checks as go/analysis passes, and
// runs them over the packages that hold the diff's changed Go files.
package analyzers

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"

	"golang.org/x/tools/go/analysis"
)

// ExecutorNoCgo flags import "C" (EXEC-01). The runner loads packages with
// CGO_ENABLED=0, so a cgo file is among the package's ignored files and is
// parsed here for its imports.
var ExecutorNoCgo = &analysis.Analyzer{
	Name: "executornocgo",
	Doc:  "the executor is pure Go with no cgo (EXEC-01)",
	Run:  runExecutorNoCgo,
}

func runExecutorNoCgo(pass *analysis.Pass) (any, error) {
	files := append([]*ast.File(nil), pass.Files...)
	for _, name := range pass.IgnoredFiles {
		f, err := parser.ParseFile(pass.Fset, name, nil, parser.ImportsOnly)
		if err == nil {
			files = append(files, f)
		}
	}
	for _, f := range files {
		for _, imp := range f.Imports {
			if imp.Path.Value == `"C"` {
				pass.Reportf(imp.Pos(), `import "C" in the executor; it must `+
					`build with CGO_ENABLED=0 for every guest target`)
			}
		}
	}
	return nil, nil
}

// LargeLiteralBytes is the size above which a string literal belongs in a
// //go:embed file (EXEC-05).
const LargeLiteralBytes = 4096

// LargeLiteral flags string literals over LargeLiteralBytes (EXEC-05).
var LargeLiteral = &analysis.Analyzer{
	Name: "largeliteral",
	Doc:  "large blobs go in //go:embed files (EXEC-05)",
	Run:  runLargeLiteral,
}

func runLargeLiteral(pass *analysis.Pass) (any, error) {
	for _, f := range pass.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			size := len(lit.Value)
			if v, err := strconv.Unquote(lit.Value); err == nil {
				size = len(v)
			}
			if size > LargeLiteralBytes {
				pass.Reportf(lit.Pos(), "string literal of %d bytes; move it to "+
					"a //go:embed file", size)
			}
			return true
		})
	}
	return nil, nil
}
