package control

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/crossingtrace"
)

func TestPrivateCrossingTraceRecordsOnlySuccessfulPolicyResolution(t *testing.T) {
	owner, store := emptyOwner(t)
	policy, err := admission.AdmitFragment(owner.validator, admission.CrossingPolicy, map[string]any{
		"policy_id": "policy:trace", "policy_revision": "1", "policy_digest": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"policy_decision_ref": "policy-decision:trace", "decision_cut_ref": "policy-cut:trace", "effective_order": json.Number("1"), "valid_from_order": json.Number("1"), "valid_until_order": json.Number("50"),
	}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	fixture := &crossingFixture{policy: policy}
	owner.crossing = fixture
	before := store.snapshot
	plain, err := owner.resolveCrossingPolicy(t.Context(), before.Snapshot, CrossingIntent{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, recorder := crossingtrace.Start(t.Context())
	ctx = crossingtrace.Begin(ctx)
	observed, err := owner.resolveCrossingPolicy(ctx, before.Snapshot, CrossingIntent{})
	if err != nil {
		t.Fatal(err)
	}
	events, complete := recorder.Finish()
	if !complete || len(events) != 1 || events[0].Phase != "internal.resolve-policy-cut" || events[0].Cut != "policy-cut:trace" {
		t.Fatalf("missing actual policy observation: %+v", events)
	}
	if !sameWire(plain, observed) || !sameWire(before, store.snapshot) || len(store.events) != 0 {
		t.Fatal("recording changed policy or persistence")
	}
	owner.crossing = nil
	ctx, recorder = crossingtrace.Start(t.Context())
	ctx = crossingtrace.Begin(ctx)
	if _, err = owner.resolveCrossingPolicy(ctx, before.Snapshot, CrossingIntent{}); err == nil {
		t.Fatal("missing resolver accepted")
	}
	events, complete = recorder.Finish()
	if !complete || len(events) != 0 {
		t.Fatal("failed resolution fabricated a successful phase")
	}
}

func TestPrivateCrossingTraceObservesPublicGovernedAdmissionAndCommit(t *testing.T) {
	for _, gate := range []string{"", "deny", "unknown"} {
		t.Run(gate, func(t *testing.T) { checkPrivateGovernedTrace(t, gate) })
	}
}
func checkPrivateGovernedTrace(t *testing.T,
	gate string) {
	t.Helper()

	owner := governedProductionTestOwner(t)
	identity, request, _, backend := prepareGovernedTestAction(t, owner, gate, nil)
	ctx, recorder := crossingtrace.Start(t.Context())
	receipt, err := owner.Submit(ctx, identity, request)
	if err != nil {
		t.Fatal(err)
	}
	if !receipt.OperationId.Present() {
		t.Fatal("admission returned no receipt")
	}
	events, ok := recorder.Finish()
	if !ok {
		t.Fatal("completed admission has an incomplete trace")
	}
	phases := map[string]bool{}
	for _, event := range events {
		phases[event.Phase] = true
		if event.Call == 0 {
			t.Fatal("missing request correlation")
		}
	}
	for _, phase := range []string{"crossing.request", "internal.validate", "internal.resolve-policy-cut", "internal.resolve-capability", "internal.prepare-record", "internal.atomic-commit"} {
		if !phases[phase] {
			t.Fatalf("actual public admission omitted %s: %+v", phase, events)
		}
	}
	if gate == "" && backend.calls != 1 {
		t.Fatal("recording prevented authorized dispatch")
	}
	if gate != "" && backend.calls != 0 {
		t.Fatal("recording enabled refused dispatch")
	}
}
