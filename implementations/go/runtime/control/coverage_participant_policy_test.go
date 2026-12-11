package control

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type participantRecordsUnavailable struct {
	*startupStore

	unavailable error
}

func (s participantRecordsUnavailable) LoadRecords(context.Context) (map[string]provider.OperationRecord, error) {
	return nil, s.unavailable
}

func TestParticipantEpisodeRejectsUnavailablePolicyArchive(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participant.behavior.red-agent"
	model := readCompiledControlFixture(t)
	configured, err := NewMixedControlBinding(model, controlCutFixture{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	owner.mixed, _ = configured.(*mixedControlInstallation)
	if owner.mixed == nil {
		t.Fatal("expected a runtime-owned control installation")
	}

	// Establish a real episode policy, then verify the archived copies cannot
	// silently replace each other when a store supplies ambiguous records.
	actor := policyTestIdentity{startupIdentity("operator"), participant, participant}
	initializeParticipantProjectionEpisode(t, owner, actor, participant, "archived-episode")
	if policies, err := owner.archivedEpisodePolicies(t.Context(), participant); err != nil || len(policies) != 1 {
		t.Fatalf("committed policy is unavailable: %v", err)
	}
	checkAmbiguousParticipantPolicyArchive(t, owner, store, participant)

	before, records, events := store.snapshot, len(store.records), len(store.events)
	owner.store = participantRecordsUnavailable{store, errors.New("participant records unavailable")}
	defer func() { owner.store = store }()
	checkRejectedParticipantPolicyReset(t, owner, store, actor, before)
	if len(store.records) != records+1 || len(store.events) != events+1 {
		t.Fatal("policy refusal did not retain exactly one terminal receipt and audit event")
	}
}

func checkAmbiguousParticipantPolicyArchive(t *testing.T, owner *runtimeOwner, store *startupStore, participant string) {
	t.Helper()
	for _, record := range store.records {
		store.records["duplicate-policy"] = record
		break
	}
	if policies, err := owner.archivedEpisodePolicies(t.Context(), participant); !errors.Is(err, provider.ErrConflict) || policies != nil {
		t.Fatalf("ambiguous archive exposed a policy: %v", err)
	}
	delete(store.records, "duplicate-policy")

	store.records["missing-record"] = nil
	if policies, err := owner.archivedEpisodePolicies(t.Context(), participant); !errors.Is(err, provider.ErrConflict) || policies != nil {
		t.Fatalf("archive with an unavailable record exposed a policy: %v", err)
	}
	delete(store.records, "missing-record")
}

func checkRejectedParticipantPolicyReset(t *testing.T, owner *runtimeOwner, store *startupStore, actor policyTestIdentity, before provider.SnapshotState) {
	t.Helper()
	command, err := ParticipantCommand(ParticipantCommandInput{Reset: &runtimecontract.EpisodeResetRequest{
		ParticipantAddress: actor.participant, EpisodeID: new("proposed-reset"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := owner.TransitionParticipant(t.Context(), actor, ParticipantTransition{ParticipantAddress: actor.participant, Command: command})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	record := store.records[id]
	if record == nil {
		t.Fatal("policy refusal lost the operation record")
	}
	state, _ := record.Status().State.Value()
	if state != stateIndeterminate || !sameWire(store.snapshot, before) {
		t.Fatalf("unavailable policy archive produced %q and changed the episode", state)
	}
}

func TestParticipantControlRejectsConflictingJournalGuards(t *testing.T) {
	owner, store := emptyOwner(t)
	actor := installLegacyControlFixture(t, owner)
	proposal := legacyControlIntentFixture(t, owner, proposalKind)
	before := store.snapshot
	unavailable := errors.New("participant snapshot unavailable")
	for _, row := range []struct {
		name      string
		ledger    provider.AtomicStore
		key       string
		inFlight  bool
		wantError error
	}{
		{name: "invalid key", ledger: store, key: strings.Repeat("x", 4096), wantError: invalidCommand()},
		{name: "snapshot unavailable", ledger: participantProjectionStore{store, unavailable}, key: "proposal", wantError: unavailable},
		{name: "pending effect", ledger: store, key: "proposal", inFlight: true, wantError: provider.ErrAdmissionStopped},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner.store, owner.inFlight = row.ledger, row.inFlight
			defer func() { owner.store, owner.inFlight = store, false }()
			receipt, err := owner.RecordParticipantControl(t.Context(), actor, actor.participant, proposal, nil, row.key)
			if err == nil || receipt.OperationId.Present() || !sameWire(store.snapshot, before) || len(store.records) != 0 || len(store.events) != 0 {
				t.Fatalf("blocked or unverified control request published a receipt: %v", err)
			}
			if !errors.Is(err, row.wantError) {
				want, _ := fault.CategoryOf(row.wantError)
				got, _ := fault.CategoryOf(err)
				if got != want || want == 0 {
					t.Fatalf("got %v, want %v", err, row.wantError)
				}
			}
		})
	}
}

func TestParticipantControlHistoryRejectsUnboundedOrMalformedRecords(t *testing.T) {
	const participant = "participant.alice"
	entry := json.RawMessage(`{"event_id":"retained-control","participant_address":"participant.alice"}`)
	if records, err := readControlHistory(participant, slices.Repeat([]json.RawMessage{entry}, 4097)); err != nil || len(records) != 4097 {
		t.Fatalf("the occurrence reader refused records below its count limit: %v", err)
	}
	if records, err := readControlHistory(participant, make([]json.RawMessage, admission.MaxParticipantControlOccurrences+1)); !errors.Is(err, provider.ErrConflict) || records != nil {
		t.Fatalf("oversized history yielded records: %v", err)
	}
	if records, err := readControlHistory(participant, []json.RawMessage{json.RawMessage(`{"participant_address":"participant.alice"}`)}); records != nil || err == nil {
		t.Fatalf("history without occurrence identity yielded records: %v", err)
	}
}

func TestRuntimeControlApplicationRejectsFullOccurrenceStream(t *testing.T) {
	const participant = "participant.alice"
	var snapshot binding.RuntimeSnapshotV1
	over := make([]json.RawMessage, admission.MaxParticipantControlOccurrences)
	if err := setField(&snapshot.ParticipantControlHistory, map[string][]json.RawMessage{participant: over}); err != nil {
		t.Fatal(err)
	}
	owner := &runtimeOwner{}
	plan := controlApplicationPlan{spec: controlSpecification{Participant: participant}}
	_, reason, err := owner.applyControlApplication(t.Context(), snapshot, plan)
	if !errors.Is(err, provider.ErrConflict) || reason != "" {
		t.Fatalf("the application did not stop at one million retained occurrences: %v", err)
	}
	if admission.CheckPreparedSnapshot(snapshot) == nil {
		t.Fatal("the snapshot budget admitted a document larger than its aggregate limits")
	}
}

func TestRuntimeCompiledControlPolicyRetainsFiniteScriptCoordinates(t *testing.T) {
	owner, _ := emptyOwner(t)
	model := readCompiledControlFixture(t)
	var spec controlSpecification
	for _, row := range controlChild(model.Document(), "behavior_specifications") {
		if err := encodeTo(row, &spec); err != nil {
			t.Fatal(err)
		}
	}
	var policy controlPolicy
	if err := json.Unmarshal(spec.Policy, &policy); err != nil {
		t.Fatal(err)
	}
	policy.Form = "finite-script"
	policy.Steps = []controlScriptStep{
		{Address: "control.script.first", Transition: policy.Transitions[0].Address, Expected: new(int64(0)), From: new(int64(1)), Until: new(int64(20))},
		{Address: "control.script.second", Transition: policy.Transitions[0].Address, Expected: new(int64(1)), From: new(int64(2)), Until: new(int64(21)),
			TargetKind: "control", TargetStep: "control.script.first"},
	}
	spec.Policy = marshalControlWitness(policy)
	fragment, _, err := owner.compiledControlPolicy(spec, "episode:script")
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := fragment.Document().(map[string]any)
	steps := controlList(doc["script_steps"])
	if len(steps) != 2 {
		t.Fatal("compiled policy changed the finite script length")
	}
	first, _ := steps[0].(map[string]any)
	second, _ := steps[1].(map[string]any)
	if controlChild(doc, "pin")["form"] != "finite-script" || doc[keyEpisodeID] != "episode:script" ||
		first["step_ref"] != "control.script.first" || controlInteger(first["expected_state_revision"]) != 0 ||
		controlInteger(first[keyValidFromOrder]) != 1 || controlInteger(first[keyValidUntilOrder]) != 20 ||
		second["target_kind"] != "control" || second["target_step_ref"] != "control.script.first" ||
		controlInteger(second["expected_state_revision"]) != 1 {
		t.Fatal("compiled policy changed the finite script coordinates")
	}
	for _, raw := range []json.RawMessage{json.RawMessage(`{`), json.RawMessage(`[]`), json.RawMessage(`{"address":""}`)} {
		spec.Policy = raw
		if refused, _, compileErr := owner.compiledControlPolicy(spec, "episode:script"); compileErr == nil || refused != nil {
			t.Fatal("malformed compiled policy yielded admitted authority")
		}
	}
}

func TestRuntimeRetainedEpisodePolicyRejectsMalformedProofs(t *testing.T) {
	cut := LiveCut{RequestRef: "episode:admission", EvidenceRefs: []string{"evidence:admission"}}
	for _, row := range []struct {
		name   string
		policy json.RawMessage
		cut    LiveCut
	}{
		{"unreadable policy", json.RawMessage(`[]`), cut},
		{"missing participant", json.RawMessage(`{"episode_id":"episode:one"}`), cut},
		{"invalid episode", json.RawMessage(`{"participant_address":"participant.alice","episode_id":false}`), cut},
		{"unverified cut", json.RawMessage(`{"participant_address":"participant.alice","episode_id":"episode:one"}`), LiveCut{}},
	} {
		t.Run(row.name, func(t *testing.T) {
			proof := episodePolicyAdmission{Policy: row.policy, Cut: row.cut}
			raw := marshalControlWitness(participantProjection{Contract: episodeControlAdmission, Payload: marshalControlWitness(proof)})
			if policy, participant, episode, err := retainedEpisodePolicy(raw); err == nil || policy != nil || participant != "" || episode != "" {
				t.Fatalf("unverified archive exposed episode authority: %v", err)
			}
		})
	}
	owner, _ := emptyOwner(t)
	for _, policy := range [][]byte{[]byte(`{`), []byte(`{"semantics":"foreign-policy"}`)} {
		if fragment, err := owner.admitArchivedEpisodePolicy(policy); err == nil || fragment != nil {
			t.Fatalf("unverified archived policy was admitted: %v", err)
		}
	}
}
