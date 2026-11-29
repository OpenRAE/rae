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
