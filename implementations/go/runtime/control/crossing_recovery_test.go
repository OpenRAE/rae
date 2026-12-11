package control

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type restoredCrossingFixture struct {
	crossingFixture

	context  CrossingValidation
	seen     binding.RuntimeSnapshotV1
	visits   int
	resolved string
}

func (f *restoredCrossingFixture) ValidationContext(_ context.Context, snapshot binding.RuntimeSnapshotV1, participant string) (CrossingValidation, error) {
	f.visits++
	f.seen, f.resolved = snapshot, participant
	return f.context, nil
}

func TestRuntimeStartupReadmitsRetainedCrossingEvidence(t *testing.T) {
	request, participant, witness := restoredCrossingRequest(t)
	mixedAuthority, missingPolicy := witness, witness
	mixedAuthority.KnownAuthorityBasisRefs = []string{"authority:other"}
	missingPolicy.Policies = nil
	for _, row := range []struct {
		name, stream string
		context      CrossingValidation
		valid        bool
	}{
		{"complete witness", participant, witness, true},
		{"foreign authority", participant, mixedAuthority, false},
		{"missing policy", participant, missingPolicy, false},
		{"wrong stream", "participants.other", witness, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			checkRestoredCrossingEvidence(t, request, row.stream, row.context, row.valid)
		})
	}
}

func TestRuntimeCrossingExtensionPreservesTheCommittedPrefix(t *testing.T) {
	request, participant, witness := restoredCrossingRequest(t)
	owner, store := emptyOwner(t)
	putCrossingRecoveryHistory(t, store, participant, request)
	baseline := store.snapshot.Snapshot
	var golden flowSinkEvidenceFixture
	readMaterializationFixture(t, "../../contract/admission/testdata/flow-resolution.json", &golden)
	var decision binding.ParticipantCrossingOccurrenceV1
	if err := json.Unmarshal(golden.Crossings[1], &decision); err != nil {
		t.Fatal(err)
	}
	wrongPredecessor := decision
	occurrence, _ := decision.Occurrence.Value()
	fields, err := transportObject(occurrence)
	if err != nil {
		t.Fatal(err)
	}
	fields["request_ref"] = "crossing-request.other"
	if err := setField(&wrongPredecessor.Occurrence, fields); err != nil {
		t.Fatal(err)
	}
	checkCrossingExtension(t, owner, store, witness, participant, wrongPredecessor, false)
	missingEvidence := witness
	missingEvidence.KnownEvidenceRefs = nil
	checkCrossingExtension(t, owner, store, missingEvidence, participant, decision, false)
	checkCrossingExtension(t, owner, store, witness, participant, decision, true)
	if !sameWire(store.snapshot.Snapshot, baseline) {
		t.Fatal("validating a candidate changed the stored prefix")
	}
}

func checkCrossingExtension(t *testing.T, owner *runtimeOwner, store *startupStore, witness CrossingValidation,
	participant string, decision binding.ParticipantCrossingOccurrenceV1, permitted bool) {
	t.Helper()
	owner.crossing = &restoredCrossingFixture{context: witness}
	baseline := store.snapshot.Snapshot
	updated, err := owner.appendCrossing(t.Context(), baseline, participant, decision)
	if !permitted {
		if err == nil {
			t.Fatal("invalid extension changed the crossing history")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	before, _ := baseline.ParticipantCrossingHistory.Value()
	after, _ := updated.ParticipantCrossingHistory.Value()
	rows := after[participant]
	if len(rows) != 2 || !sameWire(rows[0], before[participant][0]) {
		t.Fatal("the extension did not preserve the exact predecessor")
	}
	got, gotErr := commitmentOf(rows[1])
	want, wantErr := commitmentOf(decision)
	if gotErr != nil || wantErr != nil || got != want {
		t.Fatal("the extension did not preserve the exact decision")
	}
}

func checkRestoredCrossingEvidence(t *testing.T, request binding.ParticipantCrossingOccurrenceV1, stream string, witness CrossingValidation, valid bool) {
	t.Helper()
	store, target, observations := crossingRecoveryStore(t, provisioningDomain)
	crossing := &restoredCrossingFixture{context: witness}
	putCrossingRecoveryHistory(t, store, stream, request)
	before := store.records[interruptedID]
	owner, err := openCrossingRecovery(t, target, store, crossing)
	if valid {
		if err != nil || owner == nil || *observations != 1 || crossing.visits != 1 || crossing.resolved != stream || len(store.events) != 1 {
			t.Fatalf("verified history did not admit recovery: %v", err)
		}
		return
	}
	if err == nil || owner != nil || *observations != 0 || !provider.RecordsEqual(before, store.records[interruptedID]) || len(store.events) != 0 {
		t.Fatalf("unverified history admitted recovery: %v", err)
	}
}

func TestRuntimeStartupRefusesUnverifiedOpacityBinding(t *testing.T) {
	request, participant, witness := restoredCrossingRequest(t)
	var golden flowSinkEvidenceFixture
	readMaterializationFixture(t, "../../contract/admission/testdata/flow-resolution.json", &golden)
	var decision binding.ParticipantCrossingOccurrenceV1
	if err := json.Unmarshal(golden.Crossings[1], &decision); err != nil {
		t.Fatal(err)
	}
	enforcement := crossingOpacityFixture(t, admission.OpacityEnforcement, "crafted-0")
	if err := setCrossingOpacityFixture(&decision, enforcement); err != nil {
		t.Fatal(err)
	}
	store, target, observations := crossingRecoveryStore(t, provisioningDomain)
	putCrossingRecoveryHistory(t, store, participant, request, decision)
	crossing := &restoredCrossingFixture{context: witness}
	owner, err := openCrossingRecovery(t, target, store, crossing)
	if err == nil || owner != nil || *observations != 0 || crossing.visits != 0 || len(store.events) != 0 {
		t.Fatalf("unverified opacity binding reached startup recovery: %v", err)
	}
}

func crossingOpacityFixture(t *testing.T, profile admission.FragmentProfile, name string) json.RawMessage {
	t.Helper()
	var fragments struct {
		Cases []struct {
			Profile, Name string
			Document      json.RawMessage
		}
	}
	readMaterializationFixture(t, "../../contract/admission/testdata/fragment-vectors.json", &fragments)
	for _, candidate := range fragments.Cases {
		if candidate.Profile == string(profile) && candidate.Name == name {
			return candidate.Document
		}
	}
	t.Fatalf("missing opacity fixture %s/%s", profile, name)
	return nil
}

func setCrossingOpacityFixture(decision *binding.ParticipantCrossingOccurrenceV1, enforcement json.RawMessage) error {
	occurrence, _ := decision.Occurrence.Value()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(occurrence, &fields); err != nil {
		return err
	}
	fields["opacity_enforcement"] = enforcement
	return setField(&decision.Occurrence, fields)
}

func TestRuntimeStartupKeepsInterruptedCrossingSuffixQuarantined(t *testing.T) {
	request, participant, witness := restoredCrossingRequest(t)
	predecessor, _ := request.EventId.Value()
	const suffixID = "crossing-occurrence.requested.2"
	suffix := request
	if err := setField(&suffix.EventId, suffixID); err != nil {
		t.Fatal(err)
	}
	if err := setField(&suffix.EvidenceRefs, []string{"evidence:unverified-suffix"}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		name, decision, result string
		valid                  bool
	}{
		{"exact heads", predecessor, suffixID, true},
		{"another result", predecessor, "crossing-occurrence.other-result", false},
		{"missing predecessor", "crossing-occurrence.other-decision", suffixID, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			checkCrossingRecoveryCut(t, participant, witness, crossingRecoveryCut{decision: &row.decision, result: &row.result}, row.valid, request, suffix)
		})
	}
}

func checkCrossingRecoveryCut(t *testing.T, participant string, witness CrossingValidation, cut crossingRecoveryCut, valid bool, rows ...binding.ParticipantCrossingOccurrenceV1) {
	t.Helper()
	store, target, observations := crossingRecoveryStore(t, participantCrossingKind)
	putCrossingRecoveryCut(t, store, participant, cut)
	putCrossingRecoveryHistory(t, store, participant, rows...)
	baseline := store.snapshot
	crossing := &restoredCrossingFixture{context: witness}
	owner, err := openCrossingRecovery(t, target, store, crossing)
	if *observations != 0 || !sameWire(store.snapshot, baseline) {
		t.Fatal("startup observed the provider or changed the retained crossing stream")
	}
	if !valid {
		if err == nil || owner != nil || crossing.visits != 0 || len(store.events) != 0 {
			t.Fatalf("mismatched heads reached policy admission or recovery: %v", err)
		}
		return
	}
	state, _ := store.records[interruptedID].Status().State.Value()
	histories, _ := crossing.seen.ParticipantCrossingHistory.Value()
	if err != nil || owner == nil || crossing.visits != 1 || len(histories[participant]) != 1 || state != stateIndeterminate || len(store.events) != 1 {
		t.Fatalf("startup failed to validate only the committed prefix: state=%s, %v", state, err)
	}
	checkRetainedCrossingQuarantine(t, owner, store, participant, witness)
}

func checkRetainedCrossingQuarantine(t *testing.T, owner *runtimeOwner, store *startupStore, participant string, witness CrossingValidation) {
	t.Helper()
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	before, retained := store.snapshot, store.records[interruptedID]
	resolver := &restoredCrossingFixture{context: witness}
	opened, err := openCrossingRecovery(t, owner.target, store, resolver)
	if err != nil || opened == nil || !sameWire(store.snapshot, before) ||
		!provider.RecordsEqual(retained, store.records[interruptedID]) || len(store.events) != 1 {
		t.Fatalf("reopen changed an indeterminate crossing cut: %v", err)
	}
	streams, _ := resolver.seen.ParticipantCrossingHistory.Value()
	if resolver.visits != 1 || len(streams[participant]) != 1 {
		t.Fatal("reopen exposed the interrupted history to the policy resolver")
	}
}

func putCrossingRecoveryCut(t *testing.T, store *startupStore, participant string, cut crossingRecoveryCut) {
	t.Helper()
	data := provider.OperationData(store.records[interruptedID])
	key := crossingHistory + ":" + participant
	data.DecisionHistoryHeads = map[string]*string{key: cut.decision, "mixed_composition_history:" + participant: new("mixed.stage.started")}
	data.ResultHistoryHeads = map[string]*string{key: cut.result}
	record, err := provider.NewOperationRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	store.records[interruptedID] = record
}

func putCrossingRecoveryHistory(t *testing.T, store *startupStore, participant string, rows ...binding.ParticipantCrossingOccurrenceV1) {
	t.Helper()
	if err := setField(&store.snapshot.Snapshot.ParticipantCrossingHistory,
		map[string][]binding.ParticipantCrossingOccurrenceV1{participant: rows}); err != nil {
		t.Fatal(err)
	}
}

func restoredCrossingRequest(t *testing.T) (binding.ParticipantCrossingOccurrenceV1, string, CrossingValidation) {
	t.Helper()
	owner, _ := emptyOwner(t)
	var request binding.ParticipantCrossingOccurrenceV1
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-crossing-occurrence-v1/valid/request.json", &request)
	participant, _ := request.ParticipantAddress.Value()
	occurrence, _ := request.Occurrence.Value()
	document, err := transportObject(occurrence)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := admission.AdmitFragment(owner.validator, admission.CrossingPolicy, document["policy"], snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	subject, err := admission.AdmitFragment(owner.validator, admission.CrossingSubject, document[keySubject], snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	witness := CrossingValidation{KnownSubjects: []admission.Fragment{subject}, Policies: []admission.Fragment{policy},
		KnownAuthorityBasisRefs: []string{"authority:red-team"}, KnownEvidenceRefs: []string{"evidence:crossing-1", "evidence-requirement:crossing-decision"}}
	return request, participant, witness
}

func crossingRecoveryStore(t *testing.T, kind string) (*startupStore, *runtimeTarget, *int) {
	t.Helper()
	store := pendingStore(t, stateRunning)
	if kind != provisioningDomain {
		scope := store.records[interruptedID].AdmissionContext()
		scope.OperationKind = kind
		claim, err := makeClaim(operationClaim{scope: scope, domain: participantDomain, fingerprint: scope.RequestCommitment},
			interruptedID, referenceTimestamp(testStartupClock()), stateRunning)
		if err != nil {
			t.Fatal(err)
		}
		store.records[interruptedID] = claim
	}
	observed := new(int)
	target := &runtimeTarget{name: "stub", recoveryKinds: []string{kind}}
	target.recovery = recoveryObserver(func(_ context.Context, request runtimecontract.RecoveryObservationRequest) (runtimecontract.RecoveryObservationResult, error) {
		*observed++
		return runtimecontract.RecoveryObservationResult{Classification: "effect-absent", OperationID: request.OperationID,
			RequestCommitment: request.RequestCommitment}, nil
	})
	return store, target, observed
}

func openCrossingRecovery(t *testing.T, target *runtimeTarget, store *startupStore, resolver *restoredCrossingFixture) (*runtimeOwner, error) {
	t.Helper()
	owner, err := newRuntimeOwner(t.Context(), target, Options{Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{},
		CrossingPolicy: resolver, EnforceFinalSinkFlowControl: new(false), Clock: testStartupClock})
	if owner != nil {
		t.Cleanup(func() {
			if closeErr := owner.Close(); closeErr != nil {
				t.Error(closeErr)
			}
		})
	}
	return owner, err
}
