package governance

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"unicode"

	ts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars"
)

const semanticPackagesRoot = "implementations/python/packages"

type semanticImport struct {
	repoPythonImport

	level int
}

type semanticStub struct {
	name string
	line uint32
}

type semanticPythonFacts struct {
	imports []semanticImport
	stubs   []semanticStub
}

type semanticCoverageImports struct {
	repo      *repository
	reexports map[string]string
	tests     map[string]semanticPythonFacts
	active    map[string]bool
}

func newSemanticCoverageImports(ctx context.Context, repo *repository) (*semanticCoverageImports, error) {
	index := &semanticCoverageImports{
		repo: repo, reexports: make(map[string]string), tests: make(map[string]semanticPythonFacts), active: make(map[string]bool),
	}
	if name, err := repo.resolve(semanticPackagesRoot); err == nil {
		if info, err := repo.root.Stat(name); err == nil && info.IsDir() {
			if err := index.walkPackages(ctx, name); err != nil {
				return nil, err
			}
		}
	}
	return index, nil
}

func (index *semanticCoverageImports) walkPackages(ctx context.Context, root string) error {
	return fs.WalkDir(index.repo.root.FS(), root, func(path string, entry fs.DirEntry, lookupErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if lookupErr == nil && entry.Name() == "__init__.py" {
			suffix := strings.TrimPrefix(path, root)
			pkg := semanticModule(semanticPackagesRoot + suffix)
			facts := semanticReadPython(ctx, index.repo, path, false)
			for _, imported := range facts.imports {
				index.recordExports(pkg, imported)
			}
		}
		return nil
	})
}

func (index *semanticCoverageImports) recordExports(pkg string, imported semanticImport) {
	if !imported.from {
		return
	}
	for _, name := range imported.names {
		if name == "*" {
			continue
		}
		target := imported.module
		if imported.relative {
			tail := imported.module
			if tail == "" {
				tail = name
			}
			target = semanticRelativeModule(pkg, imported.level, tail)
		}
		if target != "" {
			index.reexports[pkg+"."+name] = target
		}
	}
}

func semanticRelativeModule(pkg string, level int, tail string) string {
	var parts []string
	if pkg != "" {
		parts = strings.Split(pkg, ".")
	}
	if level < 1 || level-1 > len(parts) {
		return ""
	}
	parts = parts[:len(parts)-level+1]
	if tail != "" {
		parts = append(parts, tail)
	}
	return strings.Join(parts, ".")
}

func semanticModule(path string) string {
	if name, ok := strings.CutPrefix(path, semanticPackagesRoot+"/"); ok && strings.HasSuffix(name, ".py") {
		name = strings.TrimSuffix(name, ".py")
		name = strings.TrimSuffix(name, "/__init__")
		if name != "__init__" {
			return strings.ReplaceAll(name, "/", ".")
		}
	}
	return ""
}

func (row semanticCoverageRow) tests() []string {
	var tests []string
	for _, path := range row.evidence {
		if semanticFixturePath(path) {
			tests = append(tests, path)
		}
	}
	return tests
}

func (row semanticCoverageRow) modules() []string {
	var modules []string
	for _, path := range row.evidence {
		if name := semanticModule(path); name != "" {
			modules = append(modules, name)
		}
	}
	return modules
}

func (index *semanticCoverageImports) connected(ctx context.Context, row semanticCoverageRow, active bool) map[string]bool {
	reached := make(map[string]bool)
	for _, name := range row.tests() {
		if active {
			index.active[name] = true
		}
		facts, checked := index.tests[name]
		if !checked {
			facts = semanticReadPython(ctx, index.repo, name, true)
			index.tests[name] = facts
		}
		for _, imported := range facts.imports {
			index.recordReach(reached, imported)
		}
	}
	return reached
}

func (index *semanticCoverageImports) recordReach(reached map[string]bool, imported semanticImport) {
	switch {
	case !imported.from:
		for _, name := range imported.names {
			reached[name] = true
		}
	case !imported.relative && imported.module != "":
		reached[imported.module] = true
		for _, name := range imported.names {
			symbol := imported.module + "." + name
			if target := index.reexports[symbol]; target != "" {
				symbol = target
			}
			reached[symbol] = true
		}
	}
}

func (index *semanticCoverageImports) integration(ctx context.Context, row semanticCoverageRow) []Finding {
	reached := index.connected(ctx, row, true)
	modules := row.modules()
	if len(modules) == 0 || slices.ContainsFunc(modules, func(name string) bool { return reached[name] }) {
		return nil
	}
	message := "status 'active' requires at least one named test to import a realizing module (" +
		strings.Join(modules, ", ") + "); the named tests import none of them — existence without integration"
	return []Finding{row.finding("coverage-test-integration", message)}
}

func (index *semanticCoverageImports) inventory(ctx context.Context, row semanticCoverageRow) string {
	modules := row.modules()
	if len(modules) == 0 {
		return "no importable modules"
	}
	reached := index.connected(ctx, row, false)
	count := 0
	for _, module := range modules {
		if reached[module] {
			count++
		}
	}
	message := fmt.Sprintf("modules %d/%d imported", count, len(modules))
	if count == 0 {
		message += "  THIN"
	}
	return message
}

func (index *semanticCoverageImports) stubFindings() []Finding {
	var findings []Finding
	for _, name := range slices.Sorted(maps.Keys(index.active)) {
		for _, stub := range index.tests[name].stubs {
			message := fmt.Sprintf("test function '%s' (line %d) has no assertion (no assert / pytest.raises / assert*); a zero-assertion test is not coverage", stub.name, stub.line)
			findings = append(findings, finding("coverage-stub-test", message, name))
		}
	}
	return findings
}

func semanticReadPython(ctx context.Context, repo *repository, path string, tests bool) semanticPythonFacts {
	source, err := researchText(repo, path)
	if err != nil {
		return semanticPythonFacts{}
	}
	data := []byte(source)
	tree, err := pythonSyntax(ctx, data)
	if err != nil {
		return semanticPythonFacts{}
	}
	defer tree.Release()
	reader := repoPythonReader{data: data, lang: grammars.PythonLanguage()}
	root := tree.RootNode()
	if _, ok := pythonLiteralNames(root, data, reader.lang); !ok || !reader.validSource(root) {
		return semanticPythonFacts{}
	}
	facts := semanticPythonFacts{imports: semanticReadImports(reader, root)}
	if tests {
		facts.stubs = semanticReadStubs(reader, root, true)
	}
	return facts
}

func semanticReadImports(reader repoPythonReader, root *ts.Node) []semanticImport {
	var found []semanticImport
	pending := []*ts.Node{root}
	for len(pending) > 0 {
		var next []*ts.Node
		for _, node := range pending {
			switch node.Type(reader.lang) {
			case pythonImportStatement, pythonImportFrom:
				entry := semanticImport{repoPythonImport: reader.importNode(node)}
				if entry.relative {
					module := node.ChildByFieldName("module_name", reader.lang)
					entry.level = semanticImportLevel(module.Text(reader.data))
				}
				found = append(found, entry)
			}
			reader.statements(node, &next)
		}
		pending = next
	}
	return found
}

func semanticImportLevel(source string) int {
	level := 0
	for _, ch := range source {
		if ch == '.' {
			level++
		} else if !unicode.IsSpace(ch) {
			break
		}
	}
	return level
}

func semanticReadStubs(reader repoPythonReader, root *ts.Node, topLevel bool) []semanticStub {
	var found []semanticStub
	if root == nil {
		return found
	}
	for i := range root.NamedChildCount() {
		original := root.NamedChild(i)
		node := reader.undecorate(original)
		name := reader.identifier(node.ChildByFieldName("name", reader.lang))
		switch node.Type(reader.lang) {
		case pythonClassDefinition:
			if topLevel && strings.HasPrefix(name, "Test") {
				body := node.ChildByFieldName("body", reader.lang)
				found = append(found, semanticReadStubs(reader, body, false)...)
			}
		case pythonFuncDefinition:
			if strings.HasPrefix(name, "test") && !semanticHasAssertion(reader, original) {
				found = append(found, semanticStub{name: name, line: node.StartPoint().Row + 1})
			}
		}
	}
	return found
}

func semanticHasAssertion(reader repoPythonReader, root *ts.Node) bool {
	pending := []*ts.Node{root}
	for len(pending) != 0 {
		node := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		switch node.Type(reader.lang) {
		case "assert_statement":
			return true
		case "call":
			if semanticAssertingCall(reader, node.ChildByFieldName("function", reader.lang)) {
				return true
			}
		}
		for child := range node.NamedChildCount() {
			pending = append(pending, node.NamedChild(child))
		}
	}
	return false
}

func semanticAssertingCall(reader repoPythonReader, target *ts.Node) bool {
	if target == nil {
		return false
	}
	if target.Type(reader.lang) == "attribute" {
		target = target.ChildByFieldName("attribute", reader.lang)
	}
	if target == nil || target.Type(reader.lang) != pythonIdentifier {
		return false
	}
	name := strings.ToLower(reader.identifier(target))
	hints := []string{"assert", "raises", "warns", "deprecated_call", researchThresholdFailed, "xfail"}
	return slices.ContainsFunc(hints, func(hint string) bool { return strings.Contains(name, hint) })
}
