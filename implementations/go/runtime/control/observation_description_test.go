package control

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type descriptionObserver struct {
	ObservationProvider

	capabilities          []ObservationCapability
	proposal              *ObservationItem
	trusted, substitute   bool
	verified, protections int
}

func TestRuntimeDescriptionDoesNotAssumeUndeclaredObservationSupport(t *testing.T) {
	for _, row := range []struct {
		name, purpose, basis string
		bases                []string
		accepted             bool
	}{
		{"backend selection", descriptionPurpose, backendSelected, []string{backendSelected}, true},
		{"observation needs advertised support", descriptionPurpose, stateObserved, []string{stateObserved}, false},
		{"stronger capability needs advertised support", descriptionPurpose, backendSelected, []string{"independently-verified"}, false},
		{"no observation stage", "experimental", stateObserved, []string{stateObserved}, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			policy := observationDemandWire{Purpose: row.purpose, Basis: row.basis, Collection: requiredPolicy}
			capability := ObservationCapability{Bases: row.bases}
			if accepted := admitsObservation(policy, capability, nil); accepted != row.accepted {
				t.Fatalf("description admission = %t, want %t", accepted, row.accepted)
			}
		})
	}
}

func (observer *descriptionObserver) Capabilities() []ObservationCapability {
	return observer.capabilities
}

func (observer *descriptionObserver) Describe(context.Context, ObservationRequest) (*ObservationItem, error) {
	return observer.proposal, nil
}

func (observer *descriptionObserver) VerifyEvidence(_ context.Context, request ObservationRequest, item ObservationItem) (bool, error) {
	observer.verified++
	if request.CapabilityID != observer.capabilities[0].ID || item.EvidenceRef != "evidence:configuration" {
		return false, errors.New("evidence was presented under a different capability")
	}
	item.Values[0] = "changed by verifier"
	return observer.trusted, nil
}

func (observer *descriptionObserver) Protect(_ context.Context, _ ObservationRequest, item ObservationItem) (ObservationItem, error) {
	observer.protections++
	if item.Values[0] != "internal setting" {
		return ObservationItem{}, errors.New("protection did not receive the original observation")
	}
	item.Values[0], item.IntegrityRef = "masked", "evidence:masked"
	if observer.substitute {
		item.EvidenceRef = "evidence:other"
	}
	return item, nil
}

func TestRuntimeDescriptionPreservesVerifiedEvidenceAcrossProtection(t *testing.T) {
	owner, _, _ := plannerRuntime(t)
	capabilities, manifest := testObservationPolicy()
	capabilities[0].Bases = []string{"independently-verified"}
	observer := &descriptionObserver{capabilities: capabilities}
	owner.target.observation = observer
	demand := observationDemand(t)
	demand["purpose"], demand["basis"] = descriptionPurpose, stateObserved
	steps, err := owner.observationSteps([]any{demand}, validation.Value{}, capabilities, manifest, false)
	if err != nil || len(steps) != 1 {
		t.Fatalf("description admission returned %d steps, %v", len(steps), err)
	}
	baseline, err := owner.loadSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"verified", "unverified", "substituted", "absent", "missing-evidence", "transient", "weak-basis", "backend-selected"} {
		t.Run(mode, func(t *testing.T) { testDescriptionMode(t, mode, owner, observer, baseline.Snapshot, steps[0]) })
	}
	if observer.verified != 4 || observer.protections != 4 {
		t.Fatalf("verified %d descriptions and protected %d", observer.verified, observer.protections)
	}
}

func testDescriptionMode(t *testing.T, mode string, owner *runtimeOwner, observer *descriptionObserver, snapshot binding.RuntimeSnapshotV1, step observationStep) {
	t.Helper()
	observer.proposal = &ObservationItem{
		Basis: "independently-verified", EvidenceRef: "evidence:configuration", Values: []any{"internal setting"},
	}
	observer.trusted, observer.substitute = mode != "unverified", mode == "substituted"
	switch mode {
	case "absent":
		observer.proposal, step.demand.Required = nil, false
	case "missing-evidence":
		observer.proposal.EvidenceRef = ""
	case "transient":
		step.demand.Retention = "disable"
	case "weak-basis":
		observer.proposal.Basis = backendSelected
	case "backend-selected":
		observer.proposal.Basis, observer.proposal.EvidenceRef = backendSelected, ""
		step.demand.Basis = backendSelected
	}
	out, err := owner.collectObservations(t.Context(), snapshot, []observationStep{step})
	switch mode {
	case "verified":
		assertDescription(t, out, err, stateObserved, "evidence:configuration")
	case "backend-selected":
		assertDescription(t, out, err, "backend-realized", "")
	case "absent", "transient":
		if err != nil || out == nil || len(out.metadata.Disclosures) != 0 {
			t.Fatalf("description that should stay out of retention: %v, %v", out, err)
		}
	default:
		if err == nil || out != nil {
			t.Fatalf("invalid description was published: %v, %v", out, err)
		}
	}
}

func assertDescription(t *testing.T, out *completedObservation, err error, basis, evidence string) {
	t.Helper()
	if err != nil || out == nil || len(out.metadata.Disclosures) != 1 || len(out.retained) != 0 {
		t.Fatalf("description was not published as a single disclosure: %v", err)
	}
	body, _ := out.metadata.Disclosures[0].Document().(map[string]any)
	refs, _ := body[keyEvidenceRefs].([]any)
	if body["basis"] != basis || body["realized_value_summary"] != `"masked"` {
		t.Fatalf("realized description = %v", body)
	}
	if evidence == "" {
		if len(refs) != 0 {
			t.Fatalf("backend selection invented evidence: %v", refs)
		}
		return
	}
	if len(refs) != 1 {
		t.Fatalf("expected one evidence reference, got %v", refs)
	}
	ref, _ := refs[0].(map[string]any)
	if ref["ref_id"] != evidence {
		t.Fatalf("description lost evidence: %v", refs)
	}
}

func TestRuntimeDescriptionReopensWithOnlyItsProtectedDisclosure(t *testing.T) {
	owner, store, _ := plannerRuntime(t)
	capabilities, manifest := testObservationPolicy()
	capabilities[0].Bases = []string{"independently-verified"}
	owner.target.observation = &descriptionObserver{capabilities: capabilities, trusted: true, proposal: &ObservationItem{
		Basis: "independently-verified", EvidenceRef: "evidence:configuration", Values: []any{"internal setting"},
	}}
	demand := observationDemand(t)
	demand["purpose"], demand["basis"] = descriptionPurpose, stateObserved
	steps, err := owner.observationSteps([]any{demand}, validation.Value{}, capabilities, manifest, false)
	if err != nil || len(steps) != 1 {
		t.Fatalf("description admission returned %d steps, %v", len(steps), err)
	}
	actor := startupIdentity("operator")
	receipt, _, err := owner.submitEffect(t.Context(), actor, effectRequest{
		kind: provisioningDomain, observations: steps,
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("retained description"))},
		apply: func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	record := store.records[id]
	if record == nil || bytes.Contains(record.JSON(), []byte("internal setting")) {
		t.Fatal("the unprotected description crossed the ledger boundary")
	}
	if state, _ := record.Status().State.Value(); state != stateSucceeded {
		findings, _ := record.Status().Diagnostics.Value()
		t.Fatalf("recorded description finished as %q: %v", state, findings)
	}
	decoded, err := provider.DecodeOperationRecord(record.JSON())
	if err != nil {
		t.Fatal(err)
	}
	store.records[id] = decoded
	readback, err := owner.Observation(t.Context(), actor, id)
	if err != nil || readback == nil || len(readback.Retained) != 0 {
		t.Fatalf("protected description readback = %v, %v", readback, err)
	}
	assertDescription(t, &completedObservation{metadata: *readback}, nil, stateObserved, "evidence:configuration")
}

func TestRuntimeObservationCapabilitySelectionDetachesAndRanksSelectors(t *testing.T) {
	owner, _ := emptyOwner(t)
	capabilities, _ := testObservationPolicy()
	narrow := capabilities[0]
	narrow.ID = "host-observer"
	narrow.Selector.Components = []string{"component.host"}
	narrow.Selector.Windows = []string{"startup"}
	narrow.Selector.MaxItems = new(8)
	narrow.CoverageProfiles = []string{"configuration"}
	observer := &descriptionObserver{capabilities: append(capabilities, narrow)}
	owner.target.observation = observer
	detached, err := owner.observationCapabilities(t.Context())
	if err != nil || len(detached) != 2 {
		t.Fatalf("capabilities = %v, %v", detached, err)
	}
	observer.capabilities[1].Selector.Components[0] = "component.other"
	*observer.capabilities[1].Selector.MaxItems = 2
	selector := observationSelectorWire{Scope: "/node/host", Kind: "field", Names: []string{"state"},
		Components: []string{"component.host.settings"}, Windows: []string{"startup"}, Coverage: "configuration", MaxItems: new(4)}
	if selected, ok := observationCapability(selector, detached); !ok || selected.ID != narrow.ID {
		t.Fatalf("configuration selection = %q, %t", selected.ID, ok)
	}
	*selector.MaxItems = 9
	if _, ok := observationCapability(selector, detached); ok {
		t.Fatal("capability exceeded its advertised item limit")
	}
	observer.capabilities[1].ID = observer.capabilities[0].ID
	if _, err := owner.observationCapabilities(t.Context()); err == nil {
		t.Fatal("duplicate observation capability accepted")
	}
}

func TestRuntimeObservationAdmitsPlanDemandsBeforeCapture(t *testing.T) {
	owner, _, planned := plannerRuntime(t)
	capabilities, manifest := testObservationPolicy()
	owner.target.observation = &descriptionObserver{capabilities: capabilities}
	declared, _ := owner.target.manifest.Capabilities.Value()
	if err := setField(&declared.Observation, manifest); err != nil {
		t.Fatal(err)
	}
	if err := setField(&owner.target.manifest.Capabilities, declared); err != nil {
		t.Fatal(err)
	}
	var plan map[string]any
	readMaterializationFixture(t, "../../../../contracts/fixtures/plans/orchestration-plan-v1/valid/minimal.json", &plan)
	demand := observationDemand(t)
	plan["observation_demands"] = []any{demand}
	steps, err := owner.planObservationCut(t.Context(), Orchestration, plan, true)
	if err != nil || len(steps) != 1 || steps[0].request.Plan.ContractID() != "orchestration-plan-v1" ||
		steps[0].request.Demand == nil || steps[0].request.CapabilityID != capabilities[0].ID {
		t.Fatalf("plan did not bind its admitted observation demand to the selected capability: %v", err)
	}
	if selected, readErr := owner.planObservations(t.Context(), Orchestration, plan); readErr != nil || len(selected) != 1 {
		t.Fatalf("read-only phase lost its required observation: %v", readErr)
	}
	provision := planned.Provisioning()
	if updateErr := setField(&provision.ObservationDemands, []any{demand}); updateErr != nil {
		t.Fatal(updateErr)
	}
	if selected, mutationErr := owner.planObservations(t.Context(), Provisioning, provision); mutationErr == nil || len(selected) != 0 ||
		mutationErr.Error() != "invalid-input: observation-required-atomicity-unavailable" {
		t.Fatalf("required observation was admitted with an unsupported mutation: %v", mutationErr)
	}
	demand["required"] = false
	raw, _ := demand["selectors"].([]any)
	selector, _ := raw[0].(map[string]any)
	selector["names"] = []string{"unsupported"}
	steps, err = owner.planObservationCut(t.Context(), Orchestration, plan, true)
	if err != nil || len(steps) != 0 {
		t.Fatalf("optional unavailable demand: %d steps, %v", len(steps), err)
	}
}
