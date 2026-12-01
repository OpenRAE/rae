package authoring

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

// A package source shorthand expands where the reference expands it, and a
// source reference keeps its text.
func TestSourceShorthandExpandsOutsideReferenceSections(t *testing.T) {
	parser, err := New(source.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	raw := "name: s\nnodes:\n  web:\n    type: compute\n    resources: {ram: 1 GiB, cpu: 1}\n    source: pkg\n" +
		"  db:\n    type: compute\n    resources: {ram: 1 GiB, cpu: 1}\n" +
		"relationships:\n  r: {type: connects_to, source: nodes.web, target: db}\n"
	document, err := parser.DecodeWithPolicyContext(context.Background(), Request{Source: []byte(raw)}, "reject")
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	var data struct {
		Nodes map[string]struct {
			Source any `json:"source"`
		} `json:"nodes"`
		Relationships map[string]struct {
			Source string `json:"source"`
		} `json:"relationships"`
	}
	if err = json.Unmarshal(document.JSON(), &data); err != nil {
		t.Fatal(err)
	}
	if got, want := data.Nodes["web"].Source, map[string]any{"name": "pkg", "version": "*"}; !maps.Equal(object(got), want) {
		t.Errorf("node source = %v, want the expanded package %v", got, want)
	}
	if got := data.Relationships["r"].Source; got != "nodes.web" {
		t.Errorf("relationship source = %q, want the reference text", got)
	}
}

// Undeclared fields are refused in their authored order.
func TestUndeclaredFieldsFollowAuthoredOrder(t *testing.T) {
	findings, err := strictFindings(t, "name: x\nnodes:\n  a:\n    type: switch\n    zeta: 1\n    alpha: 2\n    mid: 3\n")
	want := []string{"sdl.model.invalid /nodes/a/zeta", "sdl.model.invalid /nodes/a/alpha", "sdl.model.invalid /nodes/a/mid"}
	if got := findingKeys(findings); err == nil || !slices.Equal(got, want) {
		t.Errorf("findings = %q, %v; want %q", got, err, want)
	}
}
