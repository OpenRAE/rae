package control

import (
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeControlContinuationUsesTheCommittedParentOutcome(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	resolver, source := installContinuationSource(t, owner, store, actor, true)
	before := store.snapshot.Revision
	outcomes, err := owner.DispatchParticipantControlEffects(t.Context(), actor, participant)
	if err != nil || len(outcomes) != 1 || outcomes[0].Disposition != policyUnsupported {
		t.Fatalf("drain did not schedule the effect after its parent completed: %+v, %v", outcomes, err)
	}
	histories, _ := store.snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	history := histories[participant]
	if len(history) != 2 || store.snapshot.Revision != before+1 {
		t.Fatal("drain did not commit exactly one continuation")
	}
	checkContinuationReadback(t, owner, store, source, history, resolver, actor)
}

func TestRuntimeControlContinuationWaitsForProofOfParentApplication(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	_, source := installContinuationSource(t, owner, store, actor, true)
	origin := store.records[source.Commit.Receipt.Reference]
	before := store.snapshot.Revision
	for _, state := range []string{stateRunning, stateFailed, stateIndeterminate} {
		t.Run(state, func(t *testing.T) {
			data := provider.OperationData(origin)
			if err := setField(&data.Status.State, state); err != nil {
				t.Fatal(err)
			}
			if err := setField(&data.Status.Diagnostics, terminalDiagnostics(settlement{state: state})); err != nil {
				t.Fatal(err)
			}
			store.records[source.Commit.Receipt.Reference] = sealParentEffectRecord(t, data)
			outcomes, err := owner.DispatchParticipantControlEffects(t.Context(), actor, participant)
			if err != nil || len(outcomes) != 0 || store.snapshot.Revision != before {
				t.Fatalf("unapplied parent scheduled a success-dependent effect: %v", err)
			}
		})
	}
}

func TestRuntimeControlContinuationCannotDispatchFromAnUncommittedCut(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	_, _ = installContinuationSource(t, owner, store, actor, true)
	before := store.snapshot
	refused := &refusingProjectionStore{startupStore: store}
	owner.store = refused
	outcomes, err := owner.DispatchParticipantControlEffects(t.Context(), actor, participant)
	category, _ := fault.CategoryOf(err)
	if category != fault.EvidenceIntegrity || len(outcomes) != 0 || !sameWire(store.snapshot, before) || refused.attempts != 1 || !owner.poisoned.Load() {
		t.Fatalf("an uncommitted continuation dispatched an effect or advanced its cut: %v", err)
	}
}

func installContinuationSource(t *testing.T, owner *runtimeOwner, store *startupStore, actor policyTestIdentity, dependent bool) (*controlStageFixture, controlEvaluation) {
	t.Helper()
	document, cut := continuationSourceFixture(t, owner, store, actor, dependent)
	request, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlRequest, controlChild(document, keyRequest), snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	stage := controlStageCut{document: controlChild(document, keyRequest), request: request, support: controlList(document[keySupport]),
		required: controlStringSet(controlChild(controlChild(document, keyRequest), "applicability")["required_slot_ids"])}
	built, err := buildControlV2(stage, cut, continuationFixtureStages(document), policyPermit)
	if err != nil {
		t.Fatalf("commit source evaluation: %v", err)
	}
	witness := controlStageWitness(t, built, cut)
	effect := controlChild(controlIndexedRows(document["results"], keySlotID)["audit-slot"], keyPayload)
	fingerprint, err := controlEffectContentDigest(effect)
	if err != nil {
		t.Fatal(err)
	}
	witness.snapshot.AuthorizedEffects = map[string][]byte{fingerprint: marshalControlWitness(controlChild(stage.document, keyContext))}
	resolver := &controlStageFixture{witness: witness}
	owner.participantControl = &participantControlInstallation{input: ControlInstallation{ResolverV2: resolver}}
	var source controlEvaluation
	if decodeErr := json.Unmarshal(marshalControlWitness(built.document), &source); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	installContinuationOrigin(t, store, cut.Record, actor.participant, source.ID, built.document)
	return resolver, source
}

func continuationSourceFixture(t *testing.T, owner *runtimeOwner, store *startupStore, actor policyTestIdentity, dependent bool) (map[string]any, CrossingCut) {
	t.Helper()
	var raw json.RawMessage
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-evaluation-v2/valid/later-phase-denial.json", &raw)
	document, err := transportObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	if dependent {
		results := controlIndexedRows(document["results"], keySlotID)
		controlChild(results["rule"], keyPayload)[keyDisposition] = policyPermit
		effect := controlChild(results["audit-slot"], keyPayload)
		effect[keyPhase], effect["parent_outcome"], effect["allowed_parent_dispositions"] = "success-dependent", controlEffectApplied, []any{}
	}
	claim, err := owner.bindClaim(actor, participantCrossingKind, "parent-crossing", requestCommitment{valueFree: controlWitnessDigest})
	if err != nil {
		t.Fatalf("bind parent crossing: %v", err)
	}
	claim.domain = participantDomain
	record, err := owner.projectionCandidate(claim, store.snapshot, actor.participant)
	if err != nil {
		t.Fatalf("prepare parent crossing: %v", err)
	}
	var decision binding.ParticipantCrossingOccurrenceV1
	readMaterializationFixture(t, "../../contract/admission/testdata/control-resolution-crossing.json", &decision)
	return document, CrossingCut{Decision: &decision, Record: record}
}

func continuationFixtureStages(document map[string]any) []controlStageOutput {
	results := controlIndexedRows(document["results"], keySlotID)
	var rows []controlStageOutput
	for _, entry := range controlList(document["invocations"]) {
		call, _ := entry.(map[string]any)
		slot, _ := controlList(call["requested_slot_ids"])[0].(string)
		rows = append(rows, controlStageOutput{call: call, result: results[slot]})
	}
	return rows
}

func installContinuationOrigin(t *testing.T, store *startupStore, origin provider.OperationRecord, participant, id string, document map[string]any) {
	t.Helper()
	var row map[string]json.RawMessage
	if err := json.Unmarshal(marshalControlWitness(document), &row); err != nil {
		t.Fatal(err)
	}
	if err := appendLiveControlEvaluation(&store.snapshot.Snapshot, participant, row); err != nil {
		t.Fatal(err)
	}
	data := provider.OperationData(origin)
	if err := setField(&data.Status.State, stateSucceeded); err != nil {
		t.Fatal(err)
	}
	data.ResultHistoryHeads = map[string]*string{crossingHistory + ":" + participant: new("crossing-1"),
		controlEvaluationHistory + ":" + participant: &id}
	record, err := provider.NewOperationRecord(data)
	if err != nil {
		t.Fatalf("retain completed parent crossing: %v", err)
	}
	operation, _ := record.Receipt().OperationId.Value()
	store.records[operation] = record
}

func checkContinuationReadback(t *testing.T, owner *runtimeOwner, store *startupStore, source controlEvaluation,
	history []map[string]json.RawMessage, resolver *controlStageFixture, actor policyTestIdentity) {
	t.Helper()
	participant := actor.participant
	evaluations, _, err := owner.readVerifiedControlHistory(t.Context(), participant, history, store.records)
	if err != nil || len(evaluations) != 2 || evaluations[1].Continuation == nil || evaluations[1].Continuation.SourceID != source.ID {
		t.Fatalf("reopened continuation did not bind its source: %v", err)
	}
	rev := store.snapshot.Revision
	if outcomes, replayErr := owner.DispatchParticipantControlEffects(t.Context(), actor, participant); replayErr != nil || len(outcomes) != 1 || store.snapshot.Revision != rev {
		t.Fatalf("replay committed a second continuation: %+v, %v", outcomes, replayErr)
	}
	checkContinuationParentProof(t, owner, store, participant, history)
	delete(resolver.witness.snapshot.ResolvedResults, "rule")
	if _, _, err := owner.readVerifiedControlHistory(t.Context(), participant, history, store.records); err == nil || errors.Is(err, provider.ErrConflict) {
		t.Fatalf("reopen accepted history without its rule evidence: %v", err)
	}
}

func checkContinuationParentProof(t *testing.T, owner *runtimeOwner, store *startupStore, participant string, history []map[string]json.RawMessage) {
	t.Helper()
	plan, err := transportObject(history[1]["effect_plan"])
	if err != nil {
		t.Fatal(err)
	}
	controlChild(plan, "parent_application_receipt")[keyReference] = "foreign-application"
	changed := maps.Clone(history[1])
	changed["effect_plan"] = marshalControlWitness(plan)
	if _, _, err := owner.readVerifiedControlHistory(t.Context(), participant, []map[string]json.RawMessage{history[0], changed}, store.records); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("continued with a different parent receipt: %v", err)
	}
}
