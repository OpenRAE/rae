package governance

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const (
	claimTestTool       = "behavioral-relation-claims"
	claimTestCatalog    = "contracts/concept-authority/behavioral-relations-v1.json"
	claimTestUnbound    = "behavioral-relation-unbound-positive-claim"
	claimTestBadClaim   = "behavioral-relation-binding-invalid"
	claimTestBadCatalog = "behavioral-relation-catalog-invalid"
	claimTestTextPath   = "docs/conformance/example.md"
)

const claimTestAcceptCatalog = `printf '%s\n' '{"version":1,"operation":"check-relation-catalog","result":{}}'`

func claimTestObserver(t *testing.T, body string) (string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "observer")
	script := []byte("#!/bin/sh\nrequest=$(/bin/cat) || exit 99\n" + body + "\n")
	if err := os.WriteFile(path, script, 0o700); err != nil { // #nosec G306 -- The fixture is a private executable required by the observer protocol.
		t.Fatal(err)
	}
	return path, fmt.Sprintf("%x", sha256.Sum256(script))
}

func claimTestRequest(t *testing.T, observerBody string) ResearchRequest {
	t.Helper()
	root := t.TempDir()
	catalog, err := os.ReadFile(filepath.Join("../../../..", claimTestCatalog)) // #nosec G304 -- Fixed repository fixture.
	if err != nil {
		t.Fatal(err)
	}
	testWrite(t, root, claimTestCatalog, catalog)
	path, digest := claimTestObserver(t, observerBody)
	return ResearchRequest{Tool: claimTestTool, Root: root, ObserverPath: path, ObserverSHA256: digest}
}

func claimTestFinding(path, rule, message string) Finding {
	return Finding{Path: &path, RuleID: rule, Message: message}
}

func claimTestPositive(path, phrase, relations string) Finding {
	message := "positive phrase '" + phrase + "' must bind relation identity (" + relations +
		") and an evidence boundary, or be stated as an explicit weaker nonclaim"
	return claimTestFinding(path, claimTestUnbound, message)
}

func checkClaimTestReport(t *testing.T, request ResearchRequest, want ...Finding) {
	t.Helper()
	report, err := CheckResearch(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if len(want) != 0 || len(report.Findings) != 0 {
		if diff := cmp.Diff(want, report.Findings); diff != "" {
			t.Errorf("findings (-reference +Go):\n%s", diff)
		}
	}
	wantExit := 0
	if len(want) > 0 {
		wantExit = 1
	}
	if report.ExitCode != wantExit || report.Text != "" {
		t.Errorf("exit %d and text %q, want exit %d and empty text", report.ExitCode, report.Text, wantExit)
	}
}

func TestBehavioralClaimsProseReference(t *testing.T) {
	const equivalence = "divergence-preserving-branching-bisimulation, participant-projected-history-equivalence, probabilistic-bisimulation, strong-bisimulation, trace-equivalence, weak-bisimulation"
	const bisimulation = "divergence-preserving-branching-bisimulation, probabilistic-bisimulation, strong-bisimulation, weak-bisimulation"
	for _, tc := range []struct {
		name, text, phrase, relations string
	}{
		{"behavioral-equivalence", "The two backend implementations are behaviorally equivalent.", "are behaviorally equivalent", equivalence},
		{"trace-equivalence", "The two systems are trace equivalent.", "are trace equivalent", "trace-equivalence"},
		{"strong-bisimulation", "The two systems are strong bisimilar.", "are strong bisimilar", "strong-bisimulation"},
		{"weak-bisimulation", "The two systems are weak bisimilar.", "are weak bisimilar", "weak-bisimulation"},
		{"probabilistic-bisimulation", "The two systems are probabilistically bisimilar.", "are probabilistically bisimilar", bisimulation},
		{"bisimulation", "The two systems are bisimilar.", "are bisimilar", bisimulation},
		{"strategic-equivalence", "The two systems are strategically equivalent.", "are strategically equivalent", "alternating-strategic-equivalence"},
		{"epistemic-indistinguishability", "The two systems are epistemically indistinguishable.", "are epistemically indistinguishable", "epistemic-indistinguishability"},
		{"statistical-equivalence", "The two systems are statistically equivalent.", "are statistically equivalent", "statistical-equivalence"},
		{"refinement", "The implementation refines the specification.", "implementation refines the specification", "backward-simulation, data-refinement, forward-simulation, trace-inclusion"},
		{"nonclaim", "The finite probe passes, but it does not establish behavioral equivalence or bisimulation.", "", ""},
		{"scoped-relation", "Relation: `participant-projected-history-equivalence`. The two histories are equivalent only under observation projection `participant-observation-boundary/v1`; the evidence boundary is the named terminal observations in run-7.", "", ""},
		{"scoped-bisimulation", "Relation id: `divergence-preserving-branching-bisimulation`. The two systems are divergence-preserving branching bisimilar only under profile `participant-crossing-dpbb-finite-v1@rev1`; the evidence boundary is its complete finite carrier.", "", ""},
		{"identity-without-boundary", "Relation: `trace-equivalence`. The two systems are trace equivalent.", "are trace equivalent", "trace-equivalence"},
		{"boundary-with-lookalike-identity", "Relation: `near-trace-equivalence-v1`. The two systems are trace equivalent within the evidence boundary.", "are trace equivalent", "trace-equivalence"},
		{"previous-sentence-nonclaim", "The finite probe does not establish a general claim. The two systems are trace equivalent.", "are trace equivalent", "trace-equivalence"},
		{"legacy-alias", `"form": "behavior-history-equivalent", "evidence_boundary": "one terminal record"`, "behavior-history-equivalent", "participant-projected-history-equivalence"},
		// test_sem_230_information_flow_control.py::test_positive_noninterference_claim_requires_relation_and_evidence_boundary
		{"SEM-230-unbound", "The participant channel guarantees noninterference.", "guarantees noninterference", "policy-noninterference"},
		{"SEM-230-bound", "Relation: `policy-noninterference`. The bounded model satisfies noninterference only for the enumerated traces; the evidence boundary is the finite SEM-230 abstract domain.", "", ""},
		{"SEM-230-nonclaim", "The finite leakage cases do not establish universal noninterference.", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := claimTestRequest(t, claimTestAcceptCatalog)
			path := claimTestTextPath
			if tc.name == "legacy-alias" {
				path = "implementations/go/example.go"
			}
			testWrite(t, request.Root, path, []byte(tc.text))
			if tc.phrase == "" {
				checkClaimTestReport(t, request)
				return
			}
			checkClaimTestReport(t, request, claimTestPositive(path, tc.phrase, tc.relations))
		})
	}
}

func TestBehavioralClaimsSurfaceOrderReference(t *testing.T) {
	request := claimTestRequest(t, claimTestAcceptCatalog)
	const prose = "The two systems are trace equivalent."
	paths := []string{
		"README.md",
		"docs/a/example.MD",
		"docs/z.yaml",
		"specs/example.md",
		"examples/example.toml",
		"contracts/profiles/example.yml",
		"contracts/fixtures/example/invalid/prose.json",
		"implementations/go/contract/testdata.go",
		"implementations/go/example.go",
	}
	for _, path := range slices.Backward(paths) {
		testWrite(t, request.Root, path, []byte(prose))
	}
	for _, ignored := range []string{
		"contracts/schemas/example.yaml",
		"docs/_build/example.md",
		"docs/decisions/issue-001-example-preflight.md",
		"docs/raw.txt",
		"implementations/go/example.txt",
		"implementations/go/contract/example_test.go",
		"implementations/go/contract/testdata/vectors.json",
		"implementations/tooling/go/example.go",
	} {
		testWrite(t, request.Root, ignored, []byte(prose))
	}
	var expected []Finding
	for _, path := range paths {
		expected = append(expected, claimTestPositive(path, "are trace equivalent", "trace-equivalence"))
	}
	checkClaimTestReport(t, request, expected...)
}
