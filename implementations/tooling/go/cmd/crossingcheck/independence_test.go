package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
)

func TestSemanticAuthoritiesHaveIndependentDependencies(t *testing.T) {
	for _, spec := range []struct{ file, prefix string }{{"abstract.go", "abstract"}, {"concrete.go", "concrete"}, {"multi_abstract.go", "multiAbstract"}, {"multi_concrete.go", "multiConcrete"}} {
		file, err := parser.ParseFile(token.NewFileSet(), spec.file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(file.Imports) != 0 {
			t.Fatal("semantic authority acquired an undeclared semantic dependency", spec.file)
		}
		checkAuthorityCalls(t, file, spec.file, spec.prefix)
	}
}

func checkAuthorityCalls(t *testing.T, file *ast.File, fileName, prefix string) {
	t.Helper()
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		name, ok := call.Fun.(*ast.Ident)
		if !ok {
			return true
		}
		if strings.HasPrefix(name.Name, prefix) {
			return true
		}
		if !slices.Contains([]string{"invalid", "len", "append", "string", "int", "one", "singleStep", "multiStep"}, name.Name) {
			t.Errorf("%s depends on %s", fileName, name.Name)
		}
		return true
	})
}
