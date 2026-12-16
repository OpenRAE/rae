package governance

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
)

// Model files use inert carrier storage and literal vocabulary. Every call
// resolves to primitive construction, errors, a local closure, or a static
// function defined in the same authority file. No other semantic owner enters.
func crossingIndependentSource(raw []byte, concrete bool) error {
	invalid := crossingInvalid("models must use independent static transition authorities")
	source, err := parser.ParseFile(token.NewFileSet(), "model.go", raw, 0)
	if err != nil {
		return invalid
	}
	checker := newCrossingSourceCheck(source, concrete)
	if !checker.declarations(source) {
		return invalid
	}
	checker.projectedFields(source)
	valid := true
	ast.Inspect(source, func(node ast.Node) bool {
		if !valid {
			return false
		}
		valid = checker.node(node)
		return valid
	})
	if !valid {
		return invalid
	}
	return nil
}

type crossingSourceCheck struct {
	roots       map[string]bool
	functions   map[string]bool
	names       map[string]bool
	fields      map[string]bool
	projections map[*ast.Ident]bool
}

func newCrossingSourceCheck(source *ast.File, concrete bool) crossingSourceCheck {
	roots := map[string]bool{crossingTextCrossingAbstract: true, "crossingMultiAbstract": true}
	if concrete {
		roots = map[string]bool{"crossingConcrete": true, "crossingMultiConcrete": true}
	}
	names := map[string]bool{}
	for _, name := range []string{"crossingState", "crossingStep", "crossingIntent", "crossingEntry", "crossingInputs", "crossingMultiInputs", "append", pythonStringNode, "error", "bool", crossingTextInt, "nil", "true", crossingTextFalse, crossingTextErrors, "_"} {
		names[name] = true
	}
	fields := map[string]bool{}
	for _, name := range []string{crossingTextPhase, crossingTextCut, crossingTextDecision, "delivery", "gate", "capability", crossingTextIntent, "hasIntent", crossingTextLedger, "count", crossingTextHead, "effects", "known", crossingTextChanged, "slot", "item", crossingTextBody, "mode", "policy", crossingTextOutcome, "before", "after", "label", crossingTextTarget} {
		fields[name] = true
	}
	return crossingSourceCheck{roots: roots, functions: map[string]bool{}, names: names, fields: fields, projections: map[*ast.Ident]bool{source.Name: true}}
}
func (c crossingSourceCheck) ownedFunction(name string) bool {
	if c.roots[name] {
		return true
	}
	for root := range c.roots {
		suffix, found := strings.CutPrefix(name, root)
		if found && suffix != "" && suffix[0] >= 'A' && suffix[0] <= 'Z' {
			return true
		}
	}
	return false
}
func (c crossingSourceCheck) declarations(source *ast.File) bool {
	found := map[string]bool{}
	if len(source.Imports) != 1 {
		return false
	}
	for _, decl := range source.Decls {
		switch item := decl.(type) {
		case *ast.GenDecl:
			if !crossingSourceImports(item) {
				return false
			}
		case *ast.FuncDecl:
			name := item.Name.Name
			if item.Recv != nil || item.Body == nil || !c.ownedFunction(name) || c.functions[name] {
				return false
			}
			c.functions[name], c.names[name] = true, true
			if c.roots[name] {
				found[name] = true
			}
		default:
			return false
		}
	}
	return len(found) == 2
}
func crossingSourceImports(decl *ast.GenDecl) bool {
	if decl.Tok != token.IMPORT {
		return false
	}
	for _, spec := range decl.Specs {
		dependency, ok := spec.(*ast.ImportSpec)
		if !ok || dependency.Name != nil {
			return false
		}
		name, err := strconv.Unquote(dependency.Path.Value)
		if err != nil || name != crossingTextErrors {
			return false
		}
	}
	return true
}
func (c crossingSourceCheck) projectedFields(source *ast.File) {
	ast.Inspect(source, func(node ast.Node) bool {
		switch item := node.(type) {
		case *ast.SelectorExpr:
			if c.fields[item.Sel.Name] || item.Sel.Name == crossingTextNew {
				c.projections[item.Sel] = true
			}
		case *ast.KeyValueExpr:
			if key, ok := item.Key.(*ast.Ident); ok && c.fields[key.Name] {
				c.projections[key] = true
			}
		}
		return true
	})
}
func crossingErrorConstructor(item *ast.SelectorExpr) bool {
	base, ok := item.X.(*ast.Ident)
	return ok && base.Name == crossingTextErrors && base.Obj == nil && item.Sel.Name == crossingTextNew
}
func (c crossingSourceCheck) call(item *ast.CallExpr) bool {
	switch call := item.Fun.(type) {
	case *ast.Ident:
		if call.Name == "append" || call.Name == pythonStringNode {
			return true
		}
		return call.Obj != nil && (call.Obj.Kind == ast.Var || call.Obj.Kind == ast.Fun && c.functions[call.Name])
	case *ast.SelectorExpr:
		return crossingErrorConstructor(call)
	default:
		return false
	}
}
func (c crossingSourceCheck) node(node ast.Node) bool {
	switch item := node.(type) {
	case *ast.SelectorExpr:
		return c.fields[item.Sel.Name] || crossingErrorConstructor(item)
	case *ast.CallExpr:
		return c.call(item)
	case *ast.Ident:
		return item.Obj != nil || c.projections[item] || c.names[item.Name]
	default:
		return true
	}
}
