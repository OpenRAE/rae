package control

import (
	"context"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

type liveControlStageResolver struct {
	*controlStageFixture

	resolution  *ControlResolution
	unavailable bool
	heads       []string
}

func (f *liveControlStageResolver) Resolve(_ context.Context, request map[string]any) (*ControlResolution, error) {
	if f.unavailable {
		return nil, invalidCommand()
	}
	cut, _ := request["crossing"].(CrossingCut)
	if cut.Decision == nil || cut.Disposition == nil || request["sink_kind"] != "teaching-observation" {
		return nil, invalidCommand()
	}
	f.heads, _ = request["expected_history_head_refs"].([]string)
	return f.resolution, nil
}

func TestRuntimeControlV2RetainsOnlyTheCurrentCrossingEvaluation(t *testing.T) {
	owner, store := emptyOwner(t)
	stage, fixture, cut := controlReferenceStages(t, owner)
	resolver := installLiveStageResolver(t, owner, &stage, fixture, cut)
	cut.NextSnapshot, cut.Disposition = store.snapshot.Snapshot, new(policyPermit)
	sink := controlText(controlChild(stage.document, keyContext), "sink_ref")
	result, reason, err := owner.evaluateCrossingControl(t.Context(), store.snapshot, cut, sink)
	if err != nil || reason != "" || result.Audit.Details["control_disposition"] != controlEligible {
		t.Fatalf("admitted v2 evaluation failed: %s, %v", reason, err)
	}
	histories, _ := result.NextSnapshot.ParticipantControlEvaluationHistory.Value()
	rows := histories[cut.Intent.ParticipantAddress]
	heads, err := controlHistoryHeadRefs(cut.ExpectedHistoryHeads)
	if err != nil || len(rows) != 1 || !slices.Equal(resolver.heads, heads) || len(fixture.calls) != 3 {
		t.Fatal("live evaluation was not bound to the exact crossing head")
	}
	checkLiveStageRefusals(t, owner, store, resolver, cut, sink)
}

func installLiveStageResolver(t *testing.T, owner *runtimeOwner, stage *controlStageCut, fixture *controlStageFixture,
	cut CrossingCut) *liveControlStageResolver {
	t.Helper()
	rows, err := owner.evaluateControlStages(t.Context(), stage)
	if err != nil {
		t.Fatal(err)
	}
	built, err := buildControlV2(*stage, cut, rows, policyPermit)
	if err != nil {
		t.Fatal(err)
	}
	fixture.witness = controlStageWitness(t, built, cut)
	fixture.calls = nil
	resolution := &ControlResolution{Request: stage.request, IncumbentGateDisposition: policyPermit, IncumbentGateEvidence: fixture.projection}
	for _, row := range stage.support {
		value, admitErr := admission.AdmitFragment(owner.validator, admission.ParticipantControlSupport, row, snapshotLimits())
		if admitErr != nil {
			t.Fatal(admitErr)
		}
		resolution.Support = append(resolution.Support, value)
	}
	resolver := &liveControlStageResolver{resolution: resolution}
	resolver.controlStageFixture = fixture
	stage.installed.ResolverV2 = resolver
	stage.installed.ContractDigests = map[string]string{controlSelectionV2: controlSelectionV2Digest, controlEvaluationV2: controlEvaluationV2Digest}
	installed, err := NewParticipantControlBinding(stage.installed)
	if err != nil {
		t.Fatal(err)
	}
	owner.participantControl, _ = installed.(*participantControlInstallation)
	return resolver
}

func checkLiveStageRefusals(t *testing.T, owner *runtimeOwner, store *startupStore, resolver *liveControlStageResolver, cut CrossingCut, sink string) {
	t.Helper()
	resolution := resolver.resolution
	for _, test := range []struct {
		name, reason string
		depth        int64
		resolution   *ControlResolution
		unavailable  bool
	}{
		{"equal causal depth", "control-context-invalid", 0, resolution, false},
		{"missing control resolution", "control-context-invalid", -1, nil, false},
		{"failed control resolution", "control-unresolved", -1, resolution, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			resolver.resolution, resolver.unavailable = test.resolution, test.unavailable
			cut.Identity = controlEffectIdentity{causal: &controlEffectCausalParent{run: "run-1", root: "root-1", depth: test.depth}}
			result, reason, err := owner.evaluateCrossingControl(t.Context(), store.snapshot, cut, sink)
			if err != nil || reason != test.reason || len(resolver.calls) != 3 || !sameWire(result.NextSnapshot, cut.NextSnapshot) {
				t.Fatalf("refused evaluation reached a provider or changed the cut: %s, %v", reason, err)
			}
		})
	}
}
