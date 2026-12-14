package conformance

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func TestPortableBoundaryRejectsNonJSONAndUnadmittedCommitments(t *testing.T) {
	checker, err := NewChecker("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []any{func() {}, json.RawMessage(`{"unfinished":`), math.NaN()} {
		if _, err = jcsDigest(input); err == nil {
			t.Fatal("a non-JSON value acquired a semantic commitment")
		}
	}
	if _, err = sortedDigest([]byte("{")); err == nil {
		t.Fatal("incomplete JSON acquired a publication commitment")
	}
	if _, err = checker.defaultedDigest("unknown-contract", []byte(`{}`)); err == nil {
		t.Fatal("unknown model factories supplied contract defaults")
	}
	if _, err = checker.RunDigest(validation.Value{}); err == nil {
		t.Fatal("an absent admitted run supplied a run commitment")
	}
	if _, err = NewChecker(""); err == nil {
		t.Fatal("an absent reporter version was accepted")
	}
}

func TestPortableBoundaryRefinementsRetainTheirOwnSourceAndEvidence(t *testing.T) {
	if findings := observabilityDiagnostics([]byte("{")); len(findings) != 1 || findings[0].Code != CodeSchemaInvalid {
		t.Fatal("unreadable run supplied observability evidence")
	}
	for _, purpose := range []string{"evidence", "evaluation", "comparability"} {
		disclosure := augmentationDisclosure{ID: "augmentation", Purpose: purpose}
		if len(disclosure.diagnostics()) != 3 {
			t.Fatal("augmentation omitted affected carriers or supporting evidence")
		}
	}
	refinements := []byte(`{"realized_form_disclosures":[{"concern_kind":"capture-window","concern_id":"capture","authored_ref":null},{"concern_kind":"measurement-channel","concern_id":"channel"}]}`)
	if findings := observabilityDiagnostics(refinements); len(findings) != 4 {
		t.Fatal("run refinements supplied no authored reference or evidence")
	}
}

func TestPortableBoundaryProcessorRequiresAuthenticCompilation(t *testing.T) {
	if _, err := ValidateProcessor(nil); err == nil {
		t.Fatal("an absent compilation supplied processor evidence")
	}
	scenario, err := sdl.Parse([]byte("name: boundary\nnodes: {}\n"), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	diagnostics, err := ValidateProcessor(compiled)
	if err != nil || len(diagnostics) != len(compiled.Diagnostics()) {
		t.Fatal("authentic compiler diagnostics changed")
	}
}

func TestPortableBoundaryModularOwnerAndMeasurementValidation(t *testing.T) {
	owner := ModularOwnerObservation{EffectID: "effect", ReceiptRef: "receipt", Disposition: "applied", EvidenceRefs: []string{"evidence:owner"}}
	good := ModularControlEvidence{Obligation: "effect:handoff", ArtifactDigests: map[string]string{"ledger": "sha256:" + strings.Repeat("a", 64)}, ExpectedCalls: map[string]int{"handoff": 1}, ActualCalls: map[string]int{"handoff": 1}, OwnerObservations: []ModularOwnerObservation{owner}}
	if diagnostics, err := ValidateModularReport(good, []ModularOwnerObservation{owner}); err != nil || len(diagnostics) != 0 {
		t.Fatal("matching owner measurements were rejected")
	}
	for _, variant := range []string{"expected-count", "actual-count", "digest", "effect", "receipt", "disposition", "evidence"} {
		t.Run(variant, func(t *testing.T) {
			candidate := good
			observed := owner
			switch variant {
			case "expected-count":
				candidate.ExpectedCalls = map[string]int{"handoff": -1}
			case "actual-count":
				candidate.ActualCalls = map[string]int{"handoff": -1}
			case "digest":
				candidate.ArtifactDigests = map[string]string{"ledger": "unbound"}
			case "effect":
				observed.EffectID = "different"
			case "receipt":
				observed.ReceiptRef = "different"
			case "disposition":
				observed.Disposition = "refused"
			case "evidence":
				observed.EvidenceRefs = []string{"different"}
			}
			diagnostics, err := ValidateModularReport(candidate, []ModularOwnerObservation{observed})
			if err != nil || len(diagnostics) != 1 {
				t.Fatal("changed measurements or owner identity were accepted")
			}
		})
	}
}

func TestPortableBoundaryReplayRequiresRetainedLedger(t *testing.T) {
	for _, obligation := range []string{"duplicate", "restart"} {
		evidence := &ModularControlEvidence{Obligation: obligation, ArtifactDigests: map[string]string{"ledger": "bound"}, ExactReplays: 1, ReplayedAfterReopen: true}
		if !modularReplayAndRefusalHold(evidence) {
			t.Fatal("complete replay evidence was rejected")
		}
		evidence.ExactReplays = 0
		if modularReplayAndRefusalHold(evidence) {
			t.Fatal("a replay claim lacked an exact replay")
		}
		evidence.ExactReplays = 1
		evidence.ArtifactDigests = nil
		if modularReplayAndRefusalHold(evidence) {
			t.Fatal("a replay claim lacked its ledger")
		}
	}
	evidence := &ModularControlEvidence{Obligation: "restart", ArtifactDigests: map[string]string{"ledger": "bound"}, ExactReplays: 1}
	if modularReplayAndRefusalHold(evidence) {
		t.Fatal("a restart claim borrowed a replay from before reopen")
	}
}
func TestPortableBoundaryRefusalRequiresMatchingCause(t *testing.T) {
	for _, obligation := range []string{"mandatory-coverage", "strict-denial", "authority", "stale-cut", "conflict", "integrity"} {
		evidence := &ModularControlEvidence{Obligation: obligation, RefusalCauses: []string{obligation}}
		if !modularReplayAndRefusalHold(evidence) {
			t.Fatal("matching refusal was rejected")
		}
		evidence.RefusalCauses = []string{"unrelated"}
		if modularReplayAndRefusalHold(evidence) {
			t.Fatal("unrelated refusal proved the selected obligation")
		}
	}
}
