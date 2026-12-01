package control

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeCancellationReadbackRequiresRetainedControlOccurrence(t *testing.T) {
	owner, store := emptyOwner(t)
	var event map[string]any
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-occurrence-v2/valid/accepted-handoff.json", &event)
	participant, _ := event[keyParticipantAddress].(string)
	controller, _ := event["actor_ref"].(string)
	occurrence, _ := event["event_id"].(string)
	detail, _ := event["occurrence"].(map[string]any)
	delete(detail, "completion_evidence_ref")
	detail[keyKind], detail["target_kind"], detail["target_ref"], detail["target_revision"] =
		cancellationAction, proposalKind, "proposal:schedule", json.Number("1")
	actor := policyTestIdentity{startupIdentity("operator"), participant, controller}
	baseline := store.snapshot
	next := baseline.Snapshot
	if err := setField(&next.ParticipantControlHistory, map[string][]any{participant: {event}}); err != nil {
		t.Fatal(err)
	}
	proof, err := owner.sealCancellation(t.Context(), baseline, next, participant, detail, true)
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := owner.controlCandidate(actor, participant, detail, nil, "cancel-proposed-action", baseline)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := owner.publishControlDecision(t.Context(), baseline, next, candidate, participant, "", proof)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	status, err := owner.DispatchParticipantCancellation(t.Context(), actor, id)
	if err != nil || status.CancellationEffect == nil || *status.CancellationEffect != "prevented" || status.BackendControlID != nil ||
		!slices.Equal(status.EvidenceRefs, []string{occurrence}) {
		t.Fatalf("committed pre-dispatch cancellation = %+v, %v", status, err)
	}
	if _, err := owner.ParticipantCancellationStatus(t.Context(), startupIdentity("other"), id); err == nil {
		t.Fatal("cancellation readback crossed its actor scope")
	}
	store.snapshot.Snapshot = baseline.Snapshot
	if _, err := owner.ParticipantCancellationStatus(t.Context(), actor, id); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("cancellation was reported after its occurrence was removed: %v", err)
	}
}

func TestRuntimeCancellationRequiresRetainedCessationEvidence(t *testing.T) {
	for _, row := range []struct {
		name        string
		state       string
		established bool
		effects     string
		want        string
	}{
		{"prevented", stateCancelled, true, `{"cessation_established":true,"effect":"absent","evidence_refs":[{"artifact_id":"evidence:stop"}]}`, "prevented"},
		{"absence-without-cancellation", stateCancelled, false, `{"cessation_established":true,"effect":"absent","evidence_refs":[{"artifact_id":"evidence:stop"}]}`, ""},
		{"partial", stateCancelled, true, `{"cessation_established":true,"effect":"partial","residual_state":{"artifact_id":"snapshot:after"},"residual_scope":["node:example"],"evidence_refs":[{"artifact_id":"evidence:stop"}]}`, "partial-limitation"},
		{"unbounded-partial", stateCancelled, true, `{"cessation_established":true,"effect":"partial","residual_state":{"artifact_id":"snapshot:after"},"evidence_refs":[{"artifact_id":"evidence:stop"}]}`, ""},
		{"complete", stateSucceeded, true, `{"cessation_established":true,"effect":"complete","evidence_refs":[{"artifact_id":"evidence:stop"}]}`, "too-late"},
		{"missing-evidence", stateCancelled, true, `{"cessation_established":true,"effect":"absent","evidence_refs":[]}`, ""},
		{"not-stopped", stateCancelled, true, `{"cessation_established":false,"effect":"absent","evidence_refs":[{"artifact_id":"evidence:stop"}]}`, ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			var status ParticipantCancellationStatus
			applyRetainedCessation(&status, row.state, json.RawMessage(row.effects), row.established)
			if row.want == "" {
				if status.CancellationEffect != nil || len(status.EvidenceRefs) != 0 {
					t.Fatalf("unsupported cessation was reported: %+v", status)
				}
				return
			}
			if status.CancellationEffect == nil || *status.CancellationEffect != row.want ||
				!slices.Equal(status.EvidenceRefs, []string{"evidence:stop"}) {
				t.Fatalf("cessation effect = %+v, expected %q", status, row.want)
			}
		})
	}
}
