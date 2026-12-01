package language_test

import (
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/sdl"
	"github.com/OpenRAE/rae/implementations/go/sdl/language"
)

const root = "scenario.sdl.yaml"

func context(content string) sdl.SourceContext {
	return sdl.SourceContext{Root: root, RootBytes: []byte(content)}
}

func TestEditFormatAndDiagnosticsOfAValidSource(t *testing.T) {
	options := sdl.DefaultParseOptions()
	content := "name: facade\nnodes:\n  sw:\n    type: switch\n"
	edited, err := language.ApplyEdit(context(content), options, language.Edit{Operation: "set", Pointer: "/description", Value: "d"})
	if err != nil || edited.Status != "edited" || !strings.Contains(string(edited.Content), "description: d") {
		t.Fatalf("ApplyEdit() = %+v, %v; want edited content", edited, err)
	}
	formatted, err := language.Format(context(content), options)
	if err != nil || formatted.Status != "formatted" || len(formatted.Diagnostics) != 0 {
		t.Fatalf("Format() = %+v, %v; want formatted content", formatted, err)
	}
	findings, err := language.Diagnostics(context(content), options)
	if err != nil || len(findings) != 0 {
		t.Fatalf("Diagnostics() = %+v, %v; want none", findings, err)
	}
	completions, err := language.Completions(context(content), options, "", "nod")
	if err != nil || completions["status"] != "ok" {
		t.Fatalf("Completions() = %v, %v; want candidates", completions, err)
	}
}

func TestInvalidSourceIsAResult(t *testing.T) {
	options := sdl.DefaultParseOptions()
	findings, err := language.Diagnostics(context("name: [unclosed\n"), options)
	if err != nil || len(findings) == 0 || findings[0].Stage != "parse" || findings[0].Range == nil {
		t.Fatalf("Diagnostics(invalid) = %+v, %v; want located parse findings", findings, err)
	}
	edited, err := language.ApplyEdit(context("name: x\n"), options, language.Edit{Operation: "replace", Pointer: "/name", Value: "y"})
	if err != nil || edited.Status != "invalid" || len(edited.Diagnostics) != 1 {
		t.Fatalf("ApplyEdit(unknown operation) = %+v, %v; want an invalid result", edited, err)
	}
}

func TestInvalidContextIsAnError(t *testing.T) {
	options := sdl.DefaultParseOptions()
	for _, source := range []sdl.SourceContext{
		{Root: "", RootBytes: []byte("name: x\n")},
		{Root: "../escape.yaml", RootBytes: []byte("name: x\n")},
		{Root: root},
	} {
		if _, err := language.Diagnostics(source, options); err == nil {
			t.Errorf("Diagnostics(%+v) error = nil, want an error", source)
		}
	}
	options.Limits.MaxInputBytes = 0
	if _, err := language.Format(context("name: x\n"), options); err == nil {
		t.Error("Format(invalid limits) error = nil, want an error")
	}
}

func TestSuppliedSourcesComposeLocalImports(t *testing.T) {
	options := sdl.DefaultParseOptions()
	sources := map[string][]byte{
		root:          []byte("name: composed\nimports:\n  - {path: module.yaml, namespace: lib}\n"),
		"module.yaml": []byte("name: lib\nmodule: {id: lib/base, version: 1.0.0}\nnodes:\n  sw: {type: switch}\n"),
	}
	findings, err := language.Diagnostics(sdl.SourceContext{Root: root, Sources: sources}, options)
	if err != nil {
		t.Fatalf("Diagnostics(composed) error = %v", err)
	}
	for _, finding := range findings {
		if finding.Code == "sdl.parse" {
			t.Errorf("Diagnostics(composed) refused the supplied import: %+v", findings)
		}
	}
}

func TestEveryOperationRefusesInvalidOptionsAndContext(t *testing.T) {
	invalid := sdl.DefaultParseOptions()
	invalid.Limits.MaxInputBytes = 0
	options := sdl.DefaultParseOptions()
	missing := sdl.SourceContext{Root: root}
	for name, operation := range map[string]func(sdl.SourceContext, sdl.ParseOptions) error{
		"ApplyEdit": func(c sdl.SourceContext, o sdl.ParseOptions) error {
			_, err := language.ApplyEdit(c, o, language.Edit{Operation: "set", Pointer: "/name", Value: "y"})
			return err
		},
		"Completions": func(c sdl.SourceContext, o sdl.ParseOptions) error {
			_, err := language.Completions(c, o, "", "")
			return err
		},
		"Diagnostics": func(c sdl.SourceContext, o sdl.ParseOptions) error {
			_, err := language.Diagnostics(c, o)
			return err
		},
		"Format": func(c sdl.SourceContext, o sdl.ParseOptions) error {
			_, err := language.Format(c, o)
			return err
		},
	} {
		if operation(context("name: x\n"), invalid) == nil {
			t.Errorf("%s(invalid limits) error = nil, want an error", name)
		}
		if operation(missing, options) == nil {
			t.Errorf("%s(no root bytes or filesystem) error = nil, want an error", name)
		}
	}
}

func TestOversizedCompletionAndFormatFindingsAreResults(t *testing.T) {
	options := sdl.DefaultParseOptions()
	oversized := "name: x\n# " + strings.Repeat("x", 70_000) + "\n"
	completions, err := language.Completions(context(oversized), options, "", "")
	if err != nil || completions["status"] != "invalid" {
		t.Fatalf("Completions(oversized) = %v, %v; want an invalid result", completions, err)
	}
	formatted, err := language.Format(context("name: x\nnodes:\n  sw: {type: switch}\nrelationships:\n  r: {type: connects_to, source: sw, target: missing}\n"), options)
	if err != nil || formatted.Status != "formatted_with_diagnostics" || len(formatted.Diagnostics) == 0 {
		t.Fatalf("Format(semantic finding) = %+v, %v; want formatted content with findings", formatted, err)
	}
}
