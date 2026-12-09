package control

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type refusingLiveControl struct{ calls int }

func (c *refusingLiveControl) Resolve(context.Context, map[string]any) (*ControlResolution, error) {
	c.calls++
	return nil, invalidCommand()
}

//nolint:ireturn // Implements the installed control resolver interface.
func (*refusingLiveControl) ValidationContext(context.Context, admission.Fragment) (admission.ControlResolutionContext, error) {
	return nil, invalidCommand()
}

func (*refusingLiveControl) EffectOperation(context.Context, admission.Fragment, admission.ControlResolutionContext) (*EffectOperation, error) {
	return nil, invalidCommand()
}

type refusingControlProvider struct{}

func (refusingControlProvider) Resolve(context.Context, admission.Fragment) ([]admission.Fragment, error) {
	return nil, invalidCommand()
}

func TestRuntimeParticipantControlCommitsResolverRefusal(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant, episode, audience = "participants.blue.rl", "ep-blue-002", "audience:blue"
	identity := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{participant, audience}}}
	initializeParticipantProjectionEpisode(t, owner, identity, participant, episode)
	owner.target.manifest = crossingManifest(t, "participant_egress_projection", "participant_transformation", "participant_directed_inject_delivery", "participant_modular_control")
	owner.crossing = &crossingFixture{policy: transformationTestPolicy(t, owner)}
	var selection json.RawMessage
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-selection-v1/valid/teaching-inject.json", &selection)
	value, err := owner.validator.Validate(controlSelectionV1, selection, snapshotLimits(), nil)
	if err != nil {
		t.Fatal(err)
	}
	resolver := &refusingLiveControl{}
	installed, err := NewParticipantControlBinding(ControlInstallation{Selection: value, Resolver: resolver,
		Providers: map[string]backend.ParticipantControlProvider{"influence": refusingControlProvider{}}})
	if err != nil {
		t.Fatal(err)
	}
	owner.participantControl, _ = installed.(*participantControlInstallation)
	var view binding.ParticipantStatusViewV1
	loadInjectFixture(t, "participant-status-view-v1/valid/running-episode.json", &view)
	if err := setField(&view.SourceSnapshotRef, "runtime.snapshot.revision.13"); err != nil {
		t.Fatal(err)
	}
	evidence := &CrossingEvidence{AudienceScopeRef: audience, AuthorizationScope: "scope:blue",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:blue"},
		LossAndLimitations: []string{"limitation:governed-projection"}}
	before := store.snapshot.Revision
	for range 2 {
		got, err := owner.DeliverParticipantDirectedView(t.Context(), identity, participant, view, evidence, "refuse-live-control")
		if err == nil || got.ViewId.Present() {
			t.Fatalf("control refusal disclosed the view: %v", err)
		}
	}
	if resolver.calls != 1 || store.snapshot.Revision != before+1 {
		reasons := make([]string, 0, len(store.events))
		for _, event := range store.events {
			reasons = append(reasons, event.Reason)
		}
		t.Fatalf("refusal was not committed once: %d calls at revision %d, audit reasons %v", resolver.calls, store.snapshot.Revision, reasons)
	}
	if !slices.ContainsFunc(store.events, func(event provider.AuditEvent) bool {
		return event.Reason == "control-unresolved" && event.Details["control_disposition"] == "unresolved"
	}) {
		t.Fatal("runtime did not record the control refusal in its audit")
	}
}

func TestRuntimeParticipantControlHistoryHeadsMatchReference(t *testing.T) {
	got, err := controlHistoryHeadRefs(map[string]*string{
		"participant_crossing_history:participants.blue.rl": nil,
		"participant_episode_history:participants.blue.rl":  new("event:épisode"),
	})
	want := []string{
		"participant_crossing_history@7ac48f7a8bbbf3f0f1db6a2f2a28ae6aec44e19c50a9422a9a58f1eeb9e0ebe8",
		"participant_episode_history@0cb2bb7a583c69d2512a53b57b9b4e4be4317aeaea48eb9557f51ee4d03d0847",
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("control history references = %q, %v", got, err)
	}
}

func TestRuntimeParticipantControlHistoryRefsStayBoundedForLongAddresses(t *testing.T) {
	owner, _ := emptyOwner(t)
	const prefix = "participants."
	seen := make(map[string]bool)
	for _, length := range []int{16, 200, 224} {
		address := prefix + strings.Repeat("a", length-len(prefix))
		heads, err := participantHistoryHeads(binding.RuntimeSnapshotV1{}, address)
		if err != nil {
			t.Fatal(err)
		}
		refs, err := controlHistoryHeadRefs(heads)
		if err != nil || len(refs) != 5 {
			t.Fatalf("participant address of length %d produced %d history references: %v", length, len(refs), err)
		}
		for _, ref := range refs {
			if seen[ref] {
				t.Fatalf("participant address of length %d reused a history reference", length)
			}
			seen[ref] = true
			if _, err := admission.AdmitFragment(owner.validator, admission.ControlArtifactReference,
				witnessReference("history", ref, controlWitnessDigest), snapshotLimits()); err != nil {
				t.Fatalf("participant address of length %d produced an invalid ControlRef: %v", length, err)
			}
		}
	}
}

func TestRuntimeParticipantControlRejectsOrphanedBudgetHistory(t *testing.T) {
	owner, store := emptyOwner(t)
	var evaluation map[string]json.RawMessage
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-evaluation-v1/valid/exhausted-replay.json", &evaluation)
	var selection json.RawMessage
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-selection-v1/valid/teaching-inject.json", &selection)
	value, err := owner.validator.Validate(controlSelectionV1, selection, snapshotLimits(), nil)
	if err != nil {
		t.Fatal(err)
	}
	resolver := &refusingLiveControl{}
	owner.participantControl = &participantControlInstallation{input: ControlInstallation{Selection: value, Resolver: resolver}}
	const participant = "participants.student"
	if fieldErr := setField(&store.snapshot.Snapshot.ParticipantControlEvaluationHistory,
		map[string][]map[string]json.RawMessage{participant: {evaluation}}); fieldErr != nil {
		t.Fatal(fieldErr)
	}
	if err := owner.recoverLedger(t.Context()); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("restore trusted an orphaned evaluation: %v", err)
	}
	cut := CrossingCut{Intent: CrossingIntent{ParticipantAddress: participant}}
	if _, reason, err := owner.evaluateCrossingControl(t.Context(), store.snapshot, cut, "participant-output"); err != nil ||
		reason != "control-history-unverified" || resolver.calls != 0 {
		t.Fatalf("live evaluation used orphaned budget history: reason %q, calls %d, error %v", reason, resolver.calls, err)
	}
}
func TestRuntimeParticipantControlAppendKeepsThePredecessorSnapshot(t *testing.T) {
	const participant = "participants.student"
	owner, _ := emptyOwner(t)
	baseline, err := owner.loadSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	first := map[string]json.RawMessage{keyEvaluationID: json.RawMessage(`"prior-evaluation"`)}
	if appendErr := appendLiveControlEvaluation(&baseline.Snapshot, participant, first); appendErr != nil {
		t.Fatal(appendErr)
	}
	proposed := baseline.Snapshot
	second := map[string]json.RawMessage{keyEvaluationID: json.RawMessage(`"next-evaluation"`)}
	if appendErr := appendLiveControlEvaluation(&proposed, participant, second); appendErr != nil {
		t.Fatal(appendErr)
	}
	before, _ := baseline.Snapshot.ParticipantControlEvaluationHistory.Value()
	after, _ := proposed.ParticipantControlEvaluationHistory.Value()
	if len(before[participant]) != 1 || len(after[participant]) != 2 || !sameWire(after[participant][0], first) {
		t.Fatal("append changed the predecessor snapshot used for the atomic store comparison")
	}
}
