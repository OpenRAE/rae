package resources

import (
	"io/fs"
	"testing"
)

func TestOpenServesEveryAllowlistedResource(t *testing.T) {
	source, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"specs/agent-guidance/agent-guidance.yaml",
		"docs/explain/sdl/sections.md",
		"docs/explain/sdl/parser.md",
		"docs/explain/sdl/validation.md",
		"examples/scenarios/hospital-ransomware-surgery-day.sdl.yaml",
		"examples/scenarios/satcom-release-poisoning.sdl.yaml",
		"examples/scenarios/port-authority-surge-response.sdl.yaml",
		"examples/experiments/techvault-red-tactic-sweep.exp.yaml",
		"examples/experiments/techvault-smoke-run.exp.yaml",
		"examples/experiments/techvault-variation-selection.exp.yaml",
	} {
		data, err := fs.ReadFile(source, name)
		if err != nil || len(data) == 0 {
			t.Errorf("ReadFile(%s) length = %d, error = %v", name, len(data), err)
		}
	}
	for _, name := range []string{"../contracts/README.md", "examples/scenarios/techvault-operational.sdl.yaml"} {
		if _, err := source.Open(name); err == nil {
			t.Errorf("Open(%s) = nil, want refusal", name)
		}
	}
}
