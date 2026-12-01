package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type observationSource struct {
	ObservationProvider

	protected int
}

func (*observationSource) Collect(_ context.Context, request ObservationRequest) ([]any, error) {
	request.Selector.Names[0] = "changed-by-source"
	return []any{"raw-source-value"}, nil
}

func (source *observationSource) Protect(_ context.Context, request ObservationRequest, item ObservationItem) (ObservationItem, error) {
	if request.Selector.Names[0] != "state" || len(item.Values) != 1 || item.Values[0] != "raw-source-value" {
		return ObservationItem{}, errors.New("protection received a different selection")
	}
	source.protected++
	return ObservationItem{Values: []any{"redacted"}, IntegrityRef: "evidence:protected"}, nil
}

func observationDemand(t *testing.T) map[string]any {
	t.Helper()
	var demand map[string]any
	const raw = `{
		"scope":"/node","purpose":"experimental","mode":"selected","required":true,
		"collection":"require","retention":"require","export":"disable","basis":"observed",
		"redaction":"mask","integrity":"checksum",
		"selectors":[{"semantic_scope":"/node","data_kind":"field","names":["state"]}]
	}`
	if err := json.Unmarshal([]byte(raw), &demand); err != nil {
		t.Fatal(err)
	}
	return demand
}

func testObservationPolicy() ([]ObservationCapability, *observationManifest) {
	return []ObservationCapability{{
		ID: "state-observer", Capture: "test-capture", Channel: "test-channel",
		Selector: ObservationSelector{Scope: "/node", Kind: "field", Names: []string{"state"}},
		Stages:   []string{"collection", "retention"}, Integrity: []string{"checksum"}, Redactions: []string{"mask"},
	}}, &observationManifest{
		CaptureKinds: []string{"test-capture"}, ChannelKinds: []string{"test-channel"},
		Redaction: true, SealingModes: []string{"digest"},
	}
}

func TestRuntimeObservationPublishesOnlyProtectedRetention(t *testing.T) {
	owner, store := emptyOwner(t)
	source := &observationSource{}
	owner.target.observation = source
	capabilities, manifest := testObservationPolicy()
	steps, err := owner.observationSteps([]any{observationDemand(t)}, validation.Value{}, capabilities, manifest, false)
	if err != nil || len(steps) != 1 {
		t.Fatalf("selected %d observations, error %v", len(steps), err)
	}
	actor := startupIdentity("operator")
	receipt, _, err := owner.submitEffect(t.Context(), actor, effectRequest{
		kind: "provisioning", commitment: requestCommitment{valueFree: digest.SHA256([]byte("planned observation"))},
		apply: func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
		},
		observations: steps,
	})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	record := store.records[id]
	if source.protected != 1 || record == nil || bytes.Contains(record.JSON(), []byte("raw-source-value")) {
		t.Fatal("the source value crossed the retention boundary")
	}
	roundTrip, err := provider.DecodeOperationRecord(record.JSON())
	if err != nil {
		t.Fatal(err)
	}
	retained := provider.OperationData(roundTrip).RetainedObservations
	if len(retained) != 1 || len(retained[0].Values) != 1 || string(retained[0].Values[0]) != `"redacted"` {
		t.Fatalf("retained protected values = %+v", retained)
	}
	readback, err := owner.Observation(t.Context(), actor, id)
	if err != nil || readback == nil || len(readback.Retained) != 1 || readback.Retained[0] != retained[0].Metadata {
		t.Fatalf("observation metadata = %+v, %v", readback, err)
	}
	other, err := owner.Observation(t.Context(), startupIdentity("other"), id)
	if err == nil || other != nil {
		t.Fatal("different actor obtained observation readback")
	}
}

func TestRuntimeObservationRefusesUnsafePolicy(t *testing.T) {
	owner, _ := emptyOwner(t)
	capabilities, manifest := testObservationPolicy()
	for _, name := range []string{"mutating", "no-capture", "ambiguous", "export"} {
		t.Run(name, func(t *testing.T) {
			demand := observationDemand(t)
			selected := capabilities
			switch name {
			case "no-capture":
				selected = nil
			case "ambiguous":
				other := capabilities[0]
				other.ID = "another-observer"
				selected = append(selected, other)
			case "export":
				demand["export"] = "require"
			}
			steps, err := owner.observationSteps([]any{demand}, validation.Value{}, selected, manifest, name == "mutating")
			if err == nil || len(steps) != 0 {
				t.Fatalf("selected %d observations, error %v", len(steps), err)
			}
		})
	}
}

type incompleteObservationSource struct {
	observationSource

	collected int
}

func (source *incompleteObservationSource) Collect(ctx context.Context, request ObservationRequest) ([]any, error) {
	source.collected++
	if source.collected == 2 {
		return nil, errors.New("fixture observation is unavailable")
	}
	return source.observationSource.Collect(ctx, request)
}

func TestRuntimeObservationDoesNotPublishPartialCapture(t *testing.T) {
	owner, store := emptyOwner(t)
	source := &incompleteObservationSource{}
	owner.target.observation = source
	capabilities, manifest := testObservationPolicy()
	peer := observationDemand(t)
	peer["scope"] = "/peer"
	selectors, _ := peer["selectors"].([]any)
	selector, _ := selectors[0].(map[string]any)
	selector["semantic_scope"] = "/peer"
	peerCapability := capabilities[0]
	peerCapability.ID, peerCapability.Selector.Scope = "peer-state-observer", "/peer"
	steps, err := owner.observationSteps([]any{observationDemand(t), peer}, validation.Value{}, append(capabilities, peerCapability), manifest, false)
	if err != nil || len(steps) != 2 {
		t.Fatalf("selected %d observations: %v", len(steps), err)
	}
	effect := effectRequest{kind: provisioningDomain, commitment: requestCommitment{valueFree: digest.SHA256([]byte("two observations"))},
		observations: steps, apply: func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
		}}
	receipt, _, err := owner.submitEffect(t.Context(), startupIdentity("operator"), effect)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	data := provider.OperationData(store.records[id])
	state, _ := data.Status.State.Value()
	if source.collected != 2 || source.protected != 1 || state != stateIndeterminate || data.Observation != nil ||
		len(data.RetainedObservations) != 0 || store.snapshot.Revision != 12 {
		t.Fatalf("incomplete collection published values in state %q at revision %d", state, store.snapshot.Revision)
	}
}

func TestRuntimeOperationalObservationsPublishOnlyACount(t *testing.T) {
	owner, store := emptyOwner(t)
	source := &observationSource{}
	owner.target.observation = source
	capabilities, manifest := testObservationPolicy()
	demand := observationDemand(t)
	demand["purpose"], demand["retention"] = "operational", "disable"
	steps, err := owner.observationSteps([]any{demand}, validation.Value{}, capabilities, manifest, false)
	if err != nil || len(steps) != 1 {
		t.Fatalf("selected %d operational observations: %v", len(steps), err)
	}
	observed, err := owner.collectObservations(t.Context(), store.snapshot.Snapshot, steps)
	if err != nil || observed == nil {
		t.Fatalf("operational observation was refused: %v", err)
	}
	metadata := observed.metadata
	if metadata.OperationalCount != 1 || len(metadata.Collected)+len(metadata.Retained)+len(metadata.Exported) != 0 ||
		len(observed.retained) != 0 || source.protected != 0 {
		t.Fatalf("operational observation exposed data beyond its count: %+v", metadata)
	}
}

func TestRuntimeRetryRetainsReceiptAfterObservationAdmissionChanges(t *testing.T) {
	owner, store := emptyOwner(t)
	actor := startupIdentity("operator")
	var calls int
	var refused bool
	effect := effectRequest{kind: provisioningDomain, key: "observed-operation", commitment: requestCommitment{valueFree: digest.SHA256([]byte("observed operation"))},
		prepareObservations: func(context.Context) ([]observationStep, error) {
			if refused {
				return nil, observationRefusal("changed-observation-capability")
			}
			return []observationStep{}, nil
		},
		apply: func(_ context.Context, previous binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			calls++
			return runtimecontract.ApplyResult{Success: true, Snapshot: previous}, nil
		}}
	first, _, err := owner.submitEffect(t.Context(), actor, effect)
	if err != nil {
		t.Fatal(err)
	}
	refused = true
	replay, _, err := owner.submitEffect(t.Context(), actor, effect)
	if err != nil || !sameCarrier(first, replay) || calls != 1 {
		t.Fatalf("exact retry did not retain the incumbent receipt: %v", err)
	}
	effect.key = "new-operation"
	if _, _, err = owner.submitEffect(t.Context(), actor, effect); err == nil || len(store.records) != 1 || calls != 1 {
		t.Fatal("new work was admitted without the required observation capability")
	}
}
