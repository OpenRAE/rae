package conformance

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

type permittedReferenceTransition struct{}

func (permittedReferenceTransition) EvaluateMixedTransition(context.Context, string, binding.RuntimeSnapshotV1) (control.MixedTransitionEvaluation, error) {
	return control.MixedTransitionEvaluation{Permitted: true, Attempts: 1, OrderRef: "order:transition:1", EvidenceRefs: []string{"evidence:phase-realization"}, ProvenanceRefs: []string{"provenance:transition-evaluator"}}, nil
}
func readMixedHandoffReference(t *testing.T) mixedLiveReference {
	t.Helper()
	raw, err := os.ReadFile("../control/testdata/mixed-staged.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference mixedLiveReference
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile("../../../../contracts/fixtures/control-plane/mixed-backend-execution-binding-v1/valid/mixed-handoff.json")
	if err != nil {
		t.Fatal(err)
	}
	doc := document(json.RawMessage(raw))
	profile := document(reference.Profile)
	doc["profile_id"], doc["profile_digest"] = profile["profile_id"], profile["profile_digest"]
	raw, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &reference.Binding); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile("../control/testdata/mixed-handoff.json")
	if err != nil {
		t.Fatal(err)
	}
	var captured map[string]struct {
		Capabilities binding.BackendOperationCapabilitiesV1 `json:"capabilities"`
		Messages     []map[string]any                       `json:"messages"`
	}
	if err = json.Unmarshal(raw, &captured); err != nil {
		t.Fatal(err)
	}
	reference.Capabilities = captured["committed"].Capabilities
	for _, message := range captured["committed"].Messages {
		if message["kind"] == "admission" {
			reference.CapabilityDigest = stringValue(message, "capability_digest")
		}
	}
	return reference
}
func mixedReferenceObligation(subject map[string]any) string {
	if subject["kind"] == mixedHandoffSubject {
		return stringValue(subject, "transition_id")
	}
	return stringValue(subject, "edge_id")
}
func mixedReferenceRun(reference mixedLiveReference) string {
	return mixedRunID(control.MixedRuntimeInstallation{Plan: reference.Plan, PlanEntryID: reference.EntryID})
}
func TestMixedNativeHandoffCasesKeepTheirOwnTransferEvidence(t *testing.T) {
	for _, id := range []string{"handoff-commits", "handoff-stale-transfer", mixedHandoffRepeated} {
		t.Run(id, func(t *testing.T) {
			runner, err := New("12.0.0")
			if err != nil {
				t.Fatal(err)
			}
			report, err := runner.CheckMixed(t.Context(), &liveMixedHarness{test: t}, []string{id})
			if err != nil {
				t.Fatal(err)
			}
			if !report.Passed {
				t.Fatalf("handoff failed:%+v", report.Cases[0])
			}
			if len(report.Cases[0].MixedBinding.Evidence) != 3 {
				t.Fatal("handoff omitted its own retained stages")
			}
		})
	}
}

func mixedReferenceForRequest(t *testing.T, request MixedRequest) mixedLiveReference {
	t.Helper()
	if request.Subject == mixedHandoffSubject {
		return readMixedHandoffReference(t)
	}
	return readMixedLiveReference(t)
}
