package control

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type retainedEffectAuthority struct {
	ControlResolver

	calls int
}

//nolint:ireturn // The installed resolver contract returns the validation context interface.
func (owner *retainedEffectAuthority) ValidationContext(context.Context, admission.Fragment) (admission.ControlResolutionContext, error) {
	owner.calls++
	return nil, errors.New("retained evaluation authority unavailable")
}

//nolint:ireturn // Only an admitted projection could supply the sealed fragment.
func (*retainedEffectAuthority) Projection(context.Context, admission.Fragment, string, []admission.Fragment) (admission.Fragment, error) {
	return nil, invalidCommand()
}

func TestRuntimeV2EffectReadbackRequiresExactCommittedReceipt(t *testing.T) {
	owner, store := emptyOwner(t)
	resolver := &retainedEffectAuthority{}
	owner.participantControl = &participantControlInstallation{input: ControlInstallation{ResolverV2: resolver}}
	store.records[interruptedID] = pendingStore(t, stateRunning).records[interruptedID]
	const participant = "participants.student"
	var evaluation map[string]json.RawMessage
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-evaluation-v2/valid/owner-flow.json", &evaluation)
	// This digest is the reference Python operation_receipt value for pendingStore.
	const receiptDigest = "sha256:71c43b07e75aacb06e6ed72a22736c9a90a13b8c61d288affec0ae2c7664438a"
	for _, row := range []struct {
		name, kind, reference, revision, digest string
		wantCalls                               int
	}{
		{"matching receipt", "receipt", interruptedID, "rev1", receiptDigest, 1},
		{"foreign receipt", "receipt", "foreign-operation", "rev1", receiptDigest, 0},
		{"wrong context commitment", "receipt", interruptedID, "rev1", "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 0},
		{"wrong artifact kind", "evidence", interruptedID, "rev1", receiptDigest, 0},
		{"wrong revision", "receipt", interruptedID, "rev2", receiptDigest, 0},
	} {
		t.Run(row.name, func(t *testing.T) {
			resolver.calls = 0
			receipt := controlEffectCommitReceipt{row.kind, row.reference, row.revision, row.digest}
			checkRetainedV2Receipt(t, owner, store, evaluation, participant, receipt)
			if resolver.calls != row.wantCalls {
				t.Fatalf("receipt reached the authority %d times, expected %d", resolver.calls, row.wantCalls)
			}
		})
	}
}

func checkRetainedV2Receipt(t *testing.T, owner *runtimeOwner, store *startupStore, evaluation map[string]json.RawMessage,
	participant string, receipt controlEffectCommitReceipt) {
	t.Helper()
	commitment, err := transportObject(evaluation["commit"])
	if err != nil {
		t.Fatal(err)
	}
	commitment["status"], commitment["receipt"] = "committed", receipt
	commit, err := json.Marshal(commitment)
	if err != nil {
		t.Fatal(err)
	}
	row := maps.Clone(evaluation)
	row["commit"] = commit
	if _, err := owner.admitRetainedControlEvaluation(t.Context(), participant, row, store.records, nil); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("readback without live verification yielded %v", err)
	}
}

func TestRuntimeParticipantEffectReadbackRequiresOriginAndLiveVerification(t *testing.T) {
	owner, store := emptyOwner(t)
	resolver := &retainedEffectAuthority{}
	owner.participantControl = &participantControlInstallation{input: ControlInstallation{Resolver: resolver}}
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("operator"), participant, "controller:teacher"}
	if out, err := owner.DispatchParticipantControlEffects(t.Context(), actor, participant); err != nil || len(out) != 0 {
		t.Fatalf("effect provenance for a new participant: %v, %v", out, err)
	}
	var retained map[string]json.RawMessage
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-evaluation-v1/valid/exhausted-replay.json", &retained)
	if err := setField(&store.snapshot.Snapshot.ParticipantControlEvaluationHistory,
		map[string][]map[string]json.RawMessage{participant: {retained}}); err != nil {
		t.Fatal(err)
	}
	if out, err := owner.DispatchParticipantControlEffects(t.Context(), actor, participant); !errors.Is(err, provider.ErrConflict) || len(out) != 0 || resolver.calls != 0 {
		t.Fatalf("orphaned retained evaluation reached its resolver: %v, %v", out, err)
	}
	putEvaluationOrigin(t, owner, store, actor, retained, "retained-evaluation")
	checkEvaluationOriginRejectsAlias(t, owner, store, actor, resolver)
	if out, err := owner.DispatchParticipantControlEffects(t.Context(), actor, participant); !errors.Is(err, provider.ErrConflict) || len(out) != 0 || resolver.calls != 1 {
		t.Fatalf("unverified retained evaluation exposed effects: %v, %v", out, err)
	}
	if out, err := owner.DispatchParticipantControlEffects(t.Context(), startupIdentity("other"), participant); err == nil || len(out) != 0 || resolver.calls != 1 {
		t.Fatalf("foreign actor reached protected effect verification: %v, %v", out, err)
	}
	for _, audit := range store.events {
		if audit.Action == dispatchControlEffects && audit.Identity == "other" && !audit.Allowed && audit.Details[keyParticipantAddress] == participant {
			return
		}
	}
	t.Fatal("participant scope refusal was not recorded under the drain caller")
}

func checkEvaluationOriginRejectsAlias(t *testing.T, owner *runtimeOwner, store *startupStore, actor policyTestIdentity,
	resolver *retainedEffectAuthority) {
	t.Helper()
	const alias = "aliased-evaluation-receipt"
	for id, record := range store.records {
		delete(store.records, id)
		store.records[alias] = record
		defer func() {
			delete(store.records, alias)
			store.records[id] = record
		}()
		break
	}
	if out, err := owner.DispatchParticipantControlEffects(t.Context(), actor, actor.participant); !errors.Is(err, provider.ErrConflict) ||
		len(out) != 0 || resolver.calls != 0 {
		t.Fatalf("ledger alias supplied retained evaluation authority: %v, %v", out, err)
	}
}

func putEvaluationOrigin(t *testing.T, owner *runtimeOwner, store *startupStore, actor policyTestIdentity, retained map[string]json.RawMessage, idempotencyKey string) {
	t.Helper()
	var evaluation string
	if err := json.Unmarshal(retained["evaluation_id"], &evaluation); err != nil {
		t.Fatal(err)
	}
	claim, err := owner.controlCandidate(actor, actor.participant, map[string]any{"evaluation": evaluation}, nil, idempotencyKey, store.snapshot)
	if err != nil {
		t.Fatal(err)
	}
	data := provider.OperationData(claim)
	if updateErr := setField(&data.Status.State, stateSucceeded); updateErr != nil {
		t.Fatal(updateErr)
	}
	key := controlEvaluationHistory + ":" + actor.participant
	data.DecisionHistoryHeads[key] = nil
	data.ResultHistoryHeads = map[string]*string{key: new(evaluation)}
	record, err := provider.NewOperationRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := record.Receipt().OperationId.Value()
	store.records[id] = record
}

func TestRuntimeParticipantEffectReadbackDeduplicatesByEffectKey(t *testing.T) {
	owner, _ := emptyOwner(t)
	var evaluation controlEvaluation
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-evaluation-v1/valid/exhausted-replay.json", &evaluation)
	var key string
	requests, err := retainedEffectRequests(evaluation)
	if err != nil || len(requests) != 1 {
		t.Fatalf("retained effect requests = %d, %v", len(requests), err)
	}
	key, err = commitmentOf(requests["effect-1"].Key)
	if err != nil {
		t.Fatal(err)
	}
	completed := map[string]EffectRealization{}
	var ordered []string
	for range 2 {
		if err := owner.collectControlOutcomes(evaluation, completed, &ordered); err != nil {
			t.Fatal(err)
		}
	}
	result := completed[key]
	if !slices.Equal(ordered, []string{key}) || result.EffectID != "effect-1" ||
		result.Disposition != "applied" || result.ReceiptRef != "receipt-1" || result.Binding == nil {
		t.Fatalf("retained effect did not replay its original receipt: %+v", result)
	}
	checkRetainedEffectConflicts(t, owner, evaluation, completed)
}

func TestRuntimeParticipantEffectReadbackKeepsReceiptsWithTheirKeys(t *testing.T) {
	owner, _ := emptyOwner(t)
	var document map[string]any
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-evaluation-v1/valid/exhausted-replay.json", &document)
	var first, second controlEvaluation
	if err := encodeTo(document, &first); err != nil {
		t.Fatal(err)
	}
	document["evaluation_id"] = "evaluation-with-reused-effect-id"
	result := controlIndexedRows(document["results"], keySlotID)["rule"]
	key := controlChild(controlChild(result, keyPayload), "key")
	firstKey, err := commitmentOf(key)
	if err != nil {
		t.Fatal(err)
	}
	key["firing_epoch"] = "epoch-2"
	secondKey, err := commitmentOf(key)
	if err != nil {
		t.Fatal(err)
	}
	outcome := controlWitnessFirst(t, document["realizations"])
	outcome[keyDisposition] = stateFailed
	controlChild(outcome, keyReceipt)[keyReference] = "receipt-2"
	if encodeErr := encodeTo(document, &second); encodeErr != nil {
		t.Fatal(encodeErr)
	}
	values, order, err := owner.controlHistoryOutcomes([]controlEvaluation{first, second})
	if err != nil || len(values) != 2 || !slices.Equal(order, []string{firstKey, secondKey}) {
		t.Fatalf("reused effect ID did not resolve to two keys: %v", err)
	}
	applied, failed := values[firstKey], values[secondKey]
	if applied.EffectID != "effect-1" || failed.EffectID != applied.EffectID ||
		applied.ReceiptRef != "receipt-1" || applied.Disposition != controlEffectApplied ||
		failed.ReceiptRef != "receipt-2" || failed.Disposition != stateFailed {
		t.Fatal("an effect realization changed the other evaluation's receipt or disposition")
	}
}

func checkRetainedEffectConflicts(t *testing.T, owner *runtimeOwner, evaluation controlEvaluation, completed map[string]EffectRealization) {
	t.Helper()
	for _, row := range []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"unlinked effect", func(body map[string]any) { body["effect_id"] = "effect-unlinked" }},
		{"duplicate with another receipt", func(body map[string]any) {
			receipt, _ := body["receipt"].(map[string]any)
			receipt["ref"] = "another-receipt"
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			body, err := transportObject(evaluation.Realizations[0])
			if err != nil {
				t.Fatal(err)
			}
			row.mutate(body)
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			different := evaluation
			different.Realizations = []json.RawMessage{raw}
			var order []string
			if err := owner.collectControlOutcomes(different, completed, &order); !errors.Is(err, provider.ErrConflict) || len(order) != 0 {
				t.Fatalf("unverified effect outcome was retained: %v", err)
			}
		})
	}
}

func TestRuntimeParticipantEffectReadbackRejectsAmbiguousOrigins(t *testing.T) {
	owner, store := emptyOwner(t)
	resolver := &retainedEffectAuthority{}
	owner.participantControl = &participantControlInstallation{input: ControlInstallation{Resolver: resolver}}
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("operator"), participant, "controller:teacher"}
	var retained map[string]json.RawMessage
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-evaluation-v1/valid/exhausted-replay.json", &retained)
	if err := setField(&store.snapshot.Snapshot.ParticipantControlEvaluationHistory,
		map[string][]map[string]json.RawMessage{participant: {retained}}); err != nil {
		t.Fatal(err)
	}
	for _, request := range []string{"original-evaluation", "second-evaluation"} {
		putEvaluationOrigin(t, owner, store, actor, retained, request)
	}
	if len(store.records) != 2 {
		t.Fatal("fixture did not retain two claims for one evaluation")
	}
	if outcomes, err := owner.DispatchParticipantControlEffects(t.Context(), actor, participant); !errors.Is(err, provider.ErrConflict) ||
		len(outcomes) != 0 || resolver.calls != 0 {
		t.Fatalf("ambiguous effect origin reached resolution: %v, %v", outcomes, err)
	}
}

type unavailableEffectsLedger struct {
	provider.AtomicStore

	outage error
}

func (store unavailableEffectsLedger) LoadRecords(context.Context) (map[string]provider.OperationRecord, error) {
	return nil, store.outage
}

func TestRuntimeParticipantEffectReadbackRequiresAvailableStoreAndResolver(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participants.student"
	actor := admissionBoundaryIdentity{startupIdentity: "operator", scopes: []string{"role:operator"},
		audiences: []ParticipantAudienceBinding{{participant, "scope:student"}}}
	checkEffectReadbackUnavailable(t, owner, actor, participant, fault.Conflict, "runtime-participant-control-installation-required")
	resolver := &retainedEffectAuthority{}
	owner.participantControl = &participantControlInstallation{input: ControlInstallation{Resolver: resolver}}
	outage := errors.New("fixture unavailable")
	for _, unavailable := range []provider.AtomicStore{
		unavailableSnapshotStore{AtomicStore: store, err: outage},
		unavailableEffectsLedger{AtomicStore: store, outage: outage},
	} {
		owner.store = unavailable
		if outcomes, err := owner.DispatchParticipantControlEffects(t.Context(), actor, participant); !errors.Is(err, outage) ||
			len(outcomes) != 0 || resolver.calls != 0 {
			t.Fatalf("incomplete readback reached its resolver: %v, %v", outcomes, err)
		}
	}
	owner.store = store
	owner.authority = &admissionBoundaryAuthority{}
	checkEffectReadbackUnavailable(t, owner, actor, participant, fault.Authorization, "runtime-action-forbidden")
}

func checkEffectReadbackUnavailable(t *testing.T, owner *runtimeOwner, actor Identity, participant string, category fault.Category, code string) {
	t.Helper()
	outcomes, err := owner.DispatchParticipantControlEffects(t.Context(), actor, participant)
	classified, ok := errors.AsType[*fault.Error](err)
	if !ok || classified.Category() != category || classified.Code() != code || len(outcomes) != 0 {
		t.Fatalf("unavailable effect readback yielded %v, %v", outcomes, err)
	}
}
