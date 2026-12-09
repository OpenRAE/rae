package control

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const groupControlSpec = "participant.behavior-specification.red-briefing"
const groupControlEpisode = "control-group-episode"

func TestRuntimeParticipantControlGroupOrdersStaleContenders(t *testing.T) {
	owner, actor := groupControlFixture(t)
	first := groupControlSubmission(t, owner, groupControlEpisode, "group-first", 10)
	second := groupControlSubmission(t, owner, groupControlEpisode, "group-second", 11)
	ctx := t.Context()
	input := []ParticipantControlSubmission{second, first}
	receipts, err := RecordParticipantControls(ctx, owner, actor, actor.participant, input)
	if err != nil || len(receipts) != 2 || input[0].IdempotencyKey != second.IdempotencyKey {
		t.Fatalf("the group did not return two receipts in admitted order: %v", err)
	}
	for i, want := range []string{stateSucceeded, stateFailed} {
		id, _ := receipts[i].OperationId.Value()
		status, readErr := owner.Operation(ctx, actor, id)
		state, _ := status.State.Value()
		if readErr != nil || string(state) != want {
			t.Fatalf("operation %d status = %s, want %s: %v", i, state, want, readErr)
		}
	}
	state, err := owner.store.LoadSnapshotState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	histories, _ := state.Snapshot.ParticipantControlHistory.Value()
	events, err := readControlHistory(actor.participant, histories[actor.participant])
	if err != nil || len(events) != 2 {
		t.Fatalf("expected the accepted occurrence and stale rejection: %v", err)
	}
	accepted, rejected := events[0].Details, events[1].Details
	attempted, observed := controlChild(rejected, "attempted"), controlChild(rejected, "observed")
	if accepted[keyDisposition] != stateAccepted || controlInteger(accepted["effective_order"]) != 10 ||
		rejected[keyDisposition] != stateRejected || controlInteger(attempted["effective_order"]) != 11 ||
		controlInteger(attempted["expected_state_revision"]) != 0 || controlInteger(observed["state_revision"]) != 1 {
		t.Fatal("the runtime changed the declared order or rebased the stale contender")
	}
	replayed, err := RecordParticipantControls(ctx, owner, actor, actor.participant, input)
	current, loadErr := owner.store.LoadSnapshotState(ctx)
	if err != nil || loadErr != nil || !sameWire(replayed, receipts) || !sameWire(current, state) {
		t.Fatalf("the group retry changed its receipts or committed cut: %v, %v", err, loadErr)
	}
}

func TestRuntimeParticipantControlGroupRejectsAmbiguousCoordinates(t *testing.T) {
	owner, actor := groupControlFixture(t)
	first := groupControlSubmission(t, owner, groupControlEpisode, "group-first", 10)
	for _, row := range []struct {
		name  string
		input []ParticipantControlSubmission
	}{
		{"empty", nil},
		{"too many", make([]ParticipantControlSubmission, 257)},
		{"tied orders", []ParticipantControlSubmission{first, groupControlSubmission(t, owner, groupControlEpisode, "tied", 10)}},
		{"different episodes", []ParticipantControlSubmission{first, groupControlSubmission(t, owner, "other-episode", "other", 11)}},
		{"missing key", []ParticipantControlSubmission{first, groupControlSubmission(t, owner, groupControlEpisode, "", 11)}},
	} {
		t.Run(row.name, func(t *testing.T) {
			ctx := t.Context()
			before, err := owner.store.LoadSnapshotState(ctx)
			if err != nil {
				t.Fatal(err)
			}
			records, err := owner.store.LoadRecords(ctx)
			if err != nil {
				t.Fatal(err)
			}
			audit, err := owner.store.ReadAudit(ctx)
			if err != nil {
				t.Fatal(err)
			}
			receipts, err := RecordParticipantControls(ctx, owner, actor, actor.participant, row.input)
			category, _ := fault.CategoryOf(err)
			current, loadErr := owner.store.LoadSnapshotState(ctx)
			if category != fault.InvalidInput || loadErr != nil || len(receipts) != 0 || !sameWire(current, before) {
				t.Fatalf("ambiguous input made a control decision: %v, %v", err, loadErr)
			}
			checkRefusedGovernedLedger(t, owner.store, records, audit)
		})
	}
}

func TestRuntimeParticipantControlGroupAccepts256AdmittedCoordinates(t *testing.T) {
	owner, _ := groupControlFixture(t)
	submissions := make([]ParticipantControlSubmission, 256)
	for i := range submissions {
		submissions[i] = groupControlSubmission(t, owner, groupControlEpisode, "group-member", int64(256-i))
	}
	ordered, err := orderControlGroup(submissions)
	if err != nil || len(ordered) != len(submissions) || ordered[0].order != 1 || ordered[len(ordered)-1].order != 256 {
		t.Fatalf("admission did not order a full control group: %v", err)
	}
}

func TestRuntimeParticipantControlGroupReturnsCommittedPrefix(t *testing.T) {
	owner, actor := groupControlFixture(t)
	first := groupControlSubmission(t, owner, groupControlEpisode, "reused-key", 10)
	second := groupControlSubmission(t, owner, groupControlEpisode, "reused-key", 11)
	receipts, err := RecordParticipantControls(t.Context(), owner, actor, actor.participant, []ParticipantControlSubmission{second, first})
	if !errors.Is(err, provider.ErrIdempotencyConflict) || len(receipts) != 1 {
		t.Fatalf("the later conflict did not return the committed receipt: %v", err)
	}
	state, err := owner.store.LoadSnapshotState(t.Context())
	histories, _ := state.Snapshot.ParticipantControlHistory.Value()
	if err != nil || len(histories[actor.participant]) != 1 {
		t.Fatalf("the conflicting member changed the committed prefix: %v", err)
	}
}

type groupControlCut struct{ controlCutFixture }

func (c groupControlCut) ResolveCut(ctx context.Context, policy, intent admission.Fragment, snapshot binding.RuntimeSnapshotV1) (LiveCut, error) {
	cut, err := c.controlCutFixture.ResolveCut(ctx, policy, intent, snapshot)
	if intent != nil {
		input, _ := intent.Document().(map[string]any)
		cut.RequestRef = controlText(input, "client_correlation_id")
		cut.EffectiveOrder = controlInteger(controlChild(input, keyControlApplication)["effective_order"])
	}
	return cut, err
}

func groupControlFixture(t *testing.T) (*runtimeOwner, policyTestIdentity) {
	t.Helper()
	owner := governedProductionTestOwner(t)
	model := readCompiledControlFixture(t)
	installed, err := NewMixedControlBinding(model, groupControlCut{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	owner.mixed, _ = installed.(*mixedControlInstallation)
	component, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: testStartupClock})
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = component
	const participant = governedTestParticipant
	actor := policyTestIdentity{startupIdentity("operator"), participant, participant}
	command, err := ParticipantCommand(ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{
		ParticipantAddress: participant, EpisodeID: new(groupControlEpisode),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.TransitionParticipant(t.Context(), actor, ParticipantTransition{ParticipantAddress: participant, Command: command}); err != nil {
		t.Fatal(err)
	}
	return owner, actor
}

func groupControlSubmission(t *testing.T, owner *runtimeOwner, episode, key string, order int64) ParticipantControlSubmission {
	t.Helper()
	intent, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlIntent, map[string]any{
		keyKind: "handoff", keyDeclarationRef: groupControlSpec + ".permitted-transition.take", keyEpisodeID: episode,
		"client_correlation_id": "group-application", keyPolicyRevision: "1.0.0", "expected_state_revision": json.Number("0"),
		keyProvenanceRefs: []any{"provenance:test"}, keyEvidenceRefs: []any{"entities.blue-team"},
		keyObjectMarkingRefs: []any{"marking:test"}, "limitation_refs": []any{"limitation:test"}, "completion_evidence_ref": "entities.blue-team",
		keyControlApplication: map[string]any{"semantics": reusableControlSemantics, "policy_ref": groupControlSpec + ".mixed-control-policy",
			"prior_state_ref": groupControlSpec + ".controller-state.autonomous", "expected_history_head": json.Number("0"), "effective_order": decimal(order)},
	}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	return ParticipantControlSubmission{Intent: intent, IdempotencyKey: key}
}
