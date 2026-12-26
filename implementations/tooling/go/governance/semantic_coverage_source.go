package governance

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const goSourceSuffix = ".go"
const goTestSuffix = "_test.go"

// semanticGoRoots lists the module directories whose packages a row can name.
func semanticGoRoots() []string {
	return []string{"implementations/tooling/go", "implementations/go"}
}

type semanticStub struct {
	name string
	line int
}

// semanticTestFacts records what one named test file proves without running it.
type semanticTestFacts struct {
	packages map[string]bool // Repository directories of the packages under test.
	stubs    []semanticStub
}

type semanticCoverageImports struct {
	repo    *repository
	modules map[string]string // Module path to repository directory.
	tests   map[string]semanticTestFacts
	active  map[string]bool
}

func newSemanticCoverageImports(repo *repository) (*semanticCoverageImports, error) {
	index := &semanticCoverageImports{
		repo: repo, modules: map[string]string{}, tests: map[string]semanticTestFacts{}, active: map[string]bool{},
	}
	declaration := regexp.MustCompile(`(?m)^module[ \t]+(\S+)[ \t]*$`)
	for _, root := range semanticGoRoots() {
		name := root + "/go.mod"
		if !repo.file(name) {
			continue
		}
		source, err := researchText(repo, name)
		if err != nil {
			return nil, err
		}
		if match := declaration.FindStringSubmatch(source); match != nil {
			index.modules[match[1]] = root
		}
	}
	return index, nil
}

func semanticGoFile(name string) bool {
	return strings.HasSuffix(name, goSourceSuffix) &&
		slices.ContainsFunc(semanticGoRoots(), func(root string) bool { return pathPrefix(name, root) })
}

func semanticTestPath(name string) bool {
	return semanticGoFile(name) && strings.HasSuffix(name, goTestSuffix)
}

func (row semanticCoverageRow) tests() []string {
	var tests []string
	for _, name := range row.evidence {
		if semanticTestPath(name) {
			tests = append(tests, name)
		}
	}
	return tests
}

// packages lists the directories of the Go packages that realize the row.
func (row semanticCoverageRow) packages() []string {
	var packages []string
	for _, name := range row.evidence {
		if semanticGoFile(name) && !semanticTestPath(name) {
			packages = append(packages, path.Dir(name))
		}
	}
	return uniqueStrings(packages)
}

func (index *semanticCoverageImports) connected(ctx context.Context, row semanticCoverageRow, active bool) (map[string]bool, error) {
	reached := map[string]bool{}
	for _, name := range row.tests() {
		if active {
			index.active[name] = true
		}
		facts, checked := index.tests[name]
		if !checked {
			var err error
			if facts, err = index.readTest(ctx, name); err != nil {
				return nil, err
			}
			index.tests[name] = facts
		}
		maps.Copy(reached, facts.packages)
	}
	return reached, nil
}

func (index *semanticCoverageImports) integration(ctx context.Context, row semanticCoverageRow) ([]Finding, error) {
	reached, err := index.connected(ctx, row, true)
	packages := row.packages()
	if err != nil || len(packages) == 0 || slices.ContainsFunc(packages, func(name string) bool { return reached[name] }) {
		return nil, err
	}
	message := "status 'active' requires at least one named test to be in or import a realizing package (" +
		strings.Join(packages, ", ") + "); the named tests reach none of them — existence without integration"
	return []Finding{row.finding("coverage-test-integration", message)}, nil
}

func (index *semanticCoverageImports) inventory(ctx context.Context, row semanticCoverageRow) (string, error) {
	packages := row.packages()
	if len(packages) == 0 {
		return "no Go packages", nil
	}
	reached, err := index.connected(ctx, row, false)
	if err != nil {
		return "", err
	}
	count := 0
	for _, name := range packages {
		if reached[name] {
			count++
		}
	}
	message := fmt.Sprintf("packages %d/%d tested", count, len(packages))
	if count == 0 {
		message += "  THIN"
	}
	return message, nil
}

func (index *semanticCoverageImports) stubFindings() []Finding {
	var findings []Finding
	for _, name := range slices.Sorted(maps.Keys(index.active)) {
		for _, stub := range index.tests[name].stubs {
			message := fmt.Sprintf("test function '%s' (line %d) cannot report a failure; a zero-assertion test is not coverage", stub.name, stub.line)
			findings = append(findings, finding("coverage-stub-test", message, name))
		}
	}
	return findings
}

// readTest parses the named test and the other tests of its package, which hold
// its helpers. A file that does not parse supplies no evidence.
func (index *semanticCoverageImports) readTest(ctx context.Context, name string) (semanticTestFacts, error) {
	resolved, err := researchPath(index.repo, name)
	if err != nil {
		return semanticTestFacts{}, err
	}
	siblings, err := fs.Glob(index.repo.root.FS(), path.Dir(resolved)+"/*"+goTestSuffix)
	if err != nil {
		return semanticTestFacts{}, err
	}
	helpers := semanticHelpers{functions: map[string][]*ast.FuncDecl{}, state: map[*ast.FuncDecl]bool{}}
	files := token.NewFileSet()
	var named *ast.File
	for _, sibling := range siblings {
		if err := ctx.Err(); err != nil {
			return semanticTestFacts{}, err
		}
		source, err := researchText(index.repo, sibling)
		if err != nil {
			continue
		}
		file, err := parser.ParseFile(files, sibling, source, parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		helpers.add(file)
		if sibling == resolved {
			named = file
		}
	}
	if named == nil {
		return semanticTestFacts{}, nil
	}
	return semanticTestFacts{packages: index.testPackages(name, named), stubs: helpers.stubs(files, named)}, nil
}

func (index *semanticCoverageImports) testPackages(name string, file *ast.File) map[string]bool {
	packages := map[string]bool{}
	if !strings.HasSuffix(file.Name.Name, "_test") {
		packages[path.Dir(name)] = true
	}
	for _, spec := range file.Imports {
		imported, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		for module, root := range index.modules {
			if imported == module {
				packages[root] = true
			} else if suffix, found := strings.CutPrefix(imported, module+"/"); found {
				packages[root+"/"+suffix] = true
			}
		}
	}
	return packages
}

// semanticHelpers finds the package functions through which a test can fail.
type semanticHelpers struct {
	functions map[string][]*ast.FuncDecl
	state     map[*ast.FuncDecl]bool
}

func (h semanticHelpers) add(file *ast.File) {
	for _, declaration := range file.Decls {
		if function, ok := declaration.(*ast.FuncDecl); ok && function.Body != nil {
			h.functions[function.Name.Name] = append(h.functions[function.Name.Name], function)
		}
	}
}

func (h semanticHelpers) stubs(files *token.FileSet, file *ast.File) []semanticStub {
	var found []semanticStub
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if ok && function.Recv == nil && semanticTestName(function.Name.Name) && !h.fails(function) {
			found = append(found, semanticStub{function.Name.Name, files.Position(function.Pos()).Line})
		}
	}
	return found
}

func semanticTestName(name string) bool {
	return name != "TestMain" && (strings.HasPrefix(name, "Test") || strings.HasPrefix(name, "Fuzz"))
}

func (h semanticHelpers) fails(function *ast.FuncDecl) bool {
	if result, visited := h.state[function]; visited {
		return result
	}
	h.state[function] = false // A cycle supplies no assertion by itself.
	if function.Body == nil {
		return false
	}
	found := false
	ast.Inspect(function.Body, func(node ast.Node) bool {
		if found {
			return false
		}
		switch node := node.(type) {
		case *ast.CallExpr:
			selector, ok := node.Fun.(*ast.SelectorExpr)
			found = ok && semanticFailureMethod(selector.Sel.Name)
		case *ast.Ident:
			found = slices.ContainsFunc(h.functions[node.Name], h.fails)
		}
		return !found
	})
	h.state[function] = found
	return found
}

func semanticFailureMethod(name string) bool {
	return slices.Contains([]string{"Error", "Errorf", "Fatal", "Fatalf", "Fail", "FailNow"}, name)
}
