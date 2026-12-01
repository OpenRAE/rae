package authoring

import (
	"context"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

func strictFindings(t *testing.T, raw string) ([]source.Diagnostic, error) {
	t.Helper()
	parser, err := New(source.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	_, err = parser.DecodeWithPolicyContext(context.Background(), Request{Source: []byte(raw)}, "reject")
	return source.Diagnostics(err), err
}

func findingKeys(findings []source.Diagnostic) []string {
	keys := make([]string, 0, len(findings))
	for _, finding := range findings {
		keys = append(keys, finding.Code+" "+finding.Pointer)
	}
	return keys
}

// The reference rejects a model that still holds a removed field before it
// checks any other field, and reports only the model location.
func TestRegressionRemovedFieldsAreRefusedAtTheirModel(t *testing.T) {
	tests := []struct{ name, source, want string }{
		{"classification", "name: c\nnodes:\n  sw:\n    type: switch\nvulnerabilities:\n  v: {class: CWE-1, name: n, description: d}\n", "sdl.classification-migration-required "},
		{"agent entity", "name: a\nagents:\n  red:\n    entity: legacy\n    actions: [Scan]\n", "sdl.model.invalid /agents/red"},
		{"objective actor", "name: o\nentities:\n  blue: {role: blue}\nobjectives:\n  goal:\n    entity: blue\n    success: {assertions: [a]}\n", "sdl.model.invalid /objectives/goal"},
	}
	for _, tt := range tests {
		findings, err := strictFindings(t, tt.source)
		if err == nil {
			t.Fatalf("%s: decode error = nil, want a refusal", tt.name)
		}
		if got := findingKeys(findings); !slices.Equal(got, []string{tt.want}) {
			t.Errorf("%s: findings = %q, want [%q]", tt.name, got, tt.want)
		}
	}
}

// The reference reports every model finding of a refused union member; the
// owner once stopped after 20.
func TestRegressionModelFindingsAreNotTruncated(t *testing.T) {
	var b strings.Builder
	b.WriteString("name: many\nnodes:\n")
	for i := range 30 {
		b.WriteString("  n" + string(rune('a'+i/26)) + string(rune('a'+i%26)) + ": {type: switch, unknown_field: 1}\n")
	}
	findings, err := strictFindings(t, b.String())
	if err == nil || len(findings) < 30 {
		t.Errorf("decode() = %d findings, %v; want at least 30", len(findings), err)
	}
}

// The reference refuses these roots without a source location before model
// construction.
func TestRegressionRootRefusalsHaveNoLocation(t *testing.T) {
	for _, raw := range []string{
		"name: s\nnodes:\n  sw: {type: switch}\nmetrics: {}\n",
		"name: i\nimports:\n  - {path: module.yaml, namespace: m}\nnodes:\n  sw: {type: switch}\n",
		"name: v\nnodes:\n  sw:\n    type: switch\n    labels: {'${name}': text}\n",
	} {
		findings, err := strictFindings(t, raw)
		if err == nil || len(findings) != 0 {
			t.Errorf("decode(%q) = %q, %v; want a refusal without findings", raw, findingKeys(findings), err)
		}
	}
}

// Strict source reports every legacy vm node, not only the first one.
func TestRegressionStrictSourceReportsEveryLegacyVM(t *testing.T) {
	findings, _ := strictFindings(t, "name: vm\nnodes:\n  a: {type: vm, resources: {ram: 1 gib, cpu: 1}}\n  b: {type: vm, resources: {ram: 1 gib, cpu: 1}}\n")
	want := []string{"sdl.legacy_node_type_vm /nodes/a/type", "sdl.legacy_node_type_vm /nodes/b/type"}
	if got := findingKeys(findings); !slices.Equal(got, want) {
		t.Errorf("findings = %q, want %q", got, want)
	}
	for _, finding := range findings {
		if finding.Severity != "error" {
			t.Errorf("finding %s severity = %q, want error", finding.Pointer, finding.Severity)
		}
	}
}

// A reference field validator refuses its field, not the holding model.
func TestRegressionModelRefusalsNameTheirField(t *testing.T) {
	for name, want := range map[string]string{
		"netbios-name": "sdl.model.invalid /identity_domains/corp/netbios_name",
		"output-path":  "sdl.model.invalid /generated_artifacts/config/outputs/0/path",
	} {
		raw, err := fs.ReadFile(os.DirFS("testdata/member-locations"), name+".yaml")
		if err != nil {
			t.Fatal(err)
		}
		findings, err := strictFindings(t, string(raw))
		if got := findingKeys(findings); err == nil || !slices.Equal(got, []string{want}) {
			t.Errorf("%s: findings = %q, %v; want [%q]", name, got, err, want)
		}
	}
}

// More reference locations: legacy event conditions and condition intervals
// name their model; control assets with placeholders name the section; a
// private declaration reference is not a portable identifier; every refused
// list item is reported.
func TestRegressionReferenceModelLocations(t *testing.T) {
	tests := []struct {
		name, source string
		want         []string
	}{
		{"event conditions", "name: e\nevents:\n  notify:\n    conditions: [c]\n", []string{"sdl.model.invalid /events/notify"}},
		{"condition interval", "name: c\nconditions:\n  healthy:\n    command: x\n    interval: soon\n", []string{"sdl.model.invalid /conditions/healthy"}},
		{"service ports", "name: p\nnodes:\n  a:\n    type: compute\n    resources: {ram: 1 gib, cpu: 1}\n    services: [{name: s, port: -1}, {name: t, port: 80}, {name: u, port: 65536}]\n", []string{"sdl.model.invalid /nodes/a/services/0/port", "sdl.model.invalid /nodes/a/services/2/port"}},
	}
	for _, tt := range tests {
		findings, err := strictFindings(t, tt.source)
		if got := findingKeys(findings); err == nil || !slices.Equal(got, tt.want) {
			t.Errorf("%s: findings = %q, %v; want %q", tt.name, got, err, tt.want)
		}
	}
}
