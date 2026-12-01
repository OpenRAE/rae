package control

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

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
	putEvaluationOrigin(t, owner, store, actor, retained)
	checkEvaluationOriginRejectsAlias(t, owner, store, actor, resolver)
	if out, err := owner.DispatchParticipantControlEffects(t.Context(), actor, participant); !errors.Is(err, provider.ErrConflict) || len(out) != 0 || resolver.calls != 1 {
		t.Fatalf("unverified retained evaluation exposed effects: %v, %v", out, err)
	}
	if out, err := owner.DispatchParticipantControlEffects(t.Context(), startupIdentity("other"), participant); err == nil || len(out) != 0 || resolver.calls != 1 {
		t.Fatalf("foreign actor reached protected effect verification: %v, %v", out, err)
	}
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

func putEvaluationOrigin(t *testing.T, owner *runtimeOwner, store *startupStore, actor policyTestIdentity, retained map[string]json.RawMessage) {
	t.Helper()
	var evaluation string
	if err := json.Unmarshal(retained["evaluation_id"], &evaluation); err != nil {
		t.Fatal(err)
	}
	claim, err := owner.controlCandidate(actor, actor.participant, map[string]any{"evaluation": evaluation}, nil, "retained-evaluation", store.snapshot)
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
