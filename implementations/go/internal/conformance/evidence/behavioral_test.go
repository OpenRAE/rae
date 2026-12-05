package evidence

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// countingExecutor passes every probe and counts its calls.
type countingExecutor struct {
	capabilities []string
	calls        int
	evidence     ProbeEvidence
}

func (e *countingExecutor) Capabilities() []string { return e.capabilities }

func (e *countingExecutor) Execute(context.Context, ProbeCase) (ProbeEvidence, error) {
	e.calls++
	return e.evidence, nil
}

func passingProbeCase(t *testing.T) ProbeCase {
	t.Helper()
	raw, err := os.ReadFile("testdata/comparison-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []comparisonVector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	for _, v := range vectors {
		if v.Kind == "behavioral" && v.Result.Outcome == ProbePassed {
			var recorded recordedProbeCase
			decodeVector(t, v.Case, &recorded)
			return recorded.probeCase()
		}
	}
	t.Fatal("no passing behavioral vector")
	return ProbeCase{}
}

// A case that fails its field rules never reaches the executor, even with a
// resolving claim and a matching subject.
func TestInvalidProbeCaseNeverExecutes(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	valid := passingProbeCase(t)
	mutations := map[string]func(*ProbeCase){
		"input digest":        func(c *ProbeCase) { c.InputDigest = "" },
		"implementation":      func(c *ProbeCase) { c.Binding.ImplementationID = "" },
		"implementation pin":  func(c *ProbeCase) { c.Binding.ArtifactDigest = "sha256:XYZ" },
		"capabilities":        func(c *ProbeCase) { c.Binding.Capabilities = nil },
		"execution basis":     func(c *ProbeCase) { c.Basis = "invented" },
		"blank case identity": func(c *ProbeCase) { c.ID = " " },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			c := valid
			c.Binding.Capabilities = slices.Clone(valid.Binding.Capabilities)
			mutate(&c)
			executor := &countingExecutor{capabilities: valid.Binding.Capabilities, evidence: ProbeEvidence{Outcome: ProbePassed, EvidenceRefs: []string{"evidence:one"}}}
			result := RunProbe(t.Context(), checker, c, executor)
			if executor.calls != 0 || result.Passed() || result.Outcome != ProbeUnsupported || result.CaseDigest != "" {
				t.Errorf("calls = %d, outcome = %q, digest = %q", executor.calls, result.Outcome, result.CaseDigest)
			}
		})
	}
	executor := &countingExecutor{capabilities: valid.Binding.Capabilities, evidence: ProbeEvidence{Outcome: ProbePassed, EvidenceRefs: []string{"evidence:one"}, CleanupVerified: true}}
	result := RunProbe(t.Context(), checker, valid, executor)
	if executor.calls != 1 || !result.Passed() {
		t.Fatalf("valid case: calls = %d, outcome = %q, diagnostics = %v", executor.calls, result.Outcome, result.Diagnostics)
	}
	executor.evidence.EvidenceRefs[0] = "evidence:replaced"
	if result.EvidenceRefs[0] != "evidence:one" {
		t.Error("the result shares its evidence references with the executor")
	}
}
