package control

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

func TestRuntimeBackendCannotRewriteParticipantControlEvaluations(t *testing.T) {
	for _, row := range []struct {
		name        string
		uninstalled bool
		rewrite     func(*testing.T, map[string][]map[string]json.RawMessage) map[string][]map[string]json.RawMessage
	}{
		{name: "erase all histories", rewrite: func(*testing.T, map[string][]map[string]json.RawMessage) map[string][]map[string]json.RawMessage {
			return map[string][]map[string]json.RawMessage{}
		}},
		{name: "replace the stream with an empty one", rewrite: func(_ *testing.T, history map[string][]map[string]json.RawMessage) map[string][]map[string]json.RawMessage {
			next := maps.Clone(history)
			next[governedTestParticipant] = []map[string]json.RawMessage{}
			return next
		}},
		{name: "append a forged applied realization", rewrite: forgeBackendEvaluation},
		{name: "invent an evaluation without an installation", uninstalled: true, rewrite: forgeBackendEvaluation},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner := governedProductionTestOwner(t)
			identity, request, _, component := prepareGovernedTestAction(t, owner, "", nil)
			if !row.uninstalled {
				installV1EffectIngressWitness(t, owner, "teaching-inject")
			}
			backend := &rewritingEvaluationBackend{governedTestBackend: component, rewrite: func(history map[string][]map[string]json.RawMessage) map[string][]map[string]json.RawMessage {
				return row.rewrite(t, history)
			}}
			owner.target.components.Participant = backend
			receipt, err := owner.Submit(t.Context(), identity, request)
			if err != nil {
				t.Fatal(err)
			}
			checkGovernedCut(t, component, receipt, "backend-result-refusal", stateFailed, 1, 2)
			operation, _ := receipt.OperationId.Value()
			status, err := owner.Operation(t.Context(), identity, operation)
			state, _ := status.State.Value()
			diagnostics, _ := status.Diagnostics.Value()
			if len(diagnostics) < 1 {
				t.Fatal("the runtime did not retain the backend contract refusal")
			}
			code, _ := diagnostics[0].Code.Value()
			snapshot, loadErr := owner.store.LoadSnapshotState(t.Context())
			if err != nil || loadErr != nil || state != stateFailed || code != "runtime.backend-contract-invalid" ||
				!backend.rewritten || !sameWire(snapshot.Snapshot, backend.authorized) {
				t.Fatalf("the backend rewrite escaped the action refusal or changed its authorized cut: status %v, load %v", err, loadErr)
			}
			checkBackendEvaluationHistory(t, owner, row.uninstalled)
		})
	}
}

type rewritingEvaluationBackend struct {
	*governedTestBackend

	authorized binding.RuntimeSnapshotV1
	rewritten  bool
	rewrite    func(map[string][]map[string]json.RawMessage) map[string][]map[string]json.RawMessage
}

func (b *rewritingEvaluationBackend) AdmitAction(ctx context.Context, request runtimecontract.ParticipantActionRequest,
	snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	result, err := b.governedTestBackend.AdmitAction(ctx, request, snapshot)
	if err != nil || !result.Success {
		return result, err
	}
	b.authorized = snapshot
	history, _ := result.Snapshot.ParticipantControlEvaluationHistory.Value()
	changed := b.rewrite(history)
	b.rewritten = !sameWire(history, changed)
	err = setField(&result.Snapshot.ParticipantControlEvaluationHistory, changed)
	return result, err
}

func forgeBackendEvaluation(t *testing.T, history map[string][]map[string]json.RawMessage) map[string][]map[string]json.RawMessage {
	t.Helper()
	prior := history[governedTestParticipant]
	var forged map[string]json.RawMessage
	if len(prior) == 0 {
		readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-evaluation-v1/valid/teaching-inject.json", &forged)
	} else {
		forged = maps.Clone(prior[0])
	}
	forged[keyEvaluationID] = json.RawMessage(`"forged-realization"`)
	forged["realizations"] = marshalControlWitness([]map[string]any{{
		"effect_id": "effect-1", keyDisposition: "applied",
		"receipt":  witnessReference("receipt", "forged-receipt", controlWitnessDigest),
		"evidence": []any{witnessReference("evidence", "forged-evidence", controlWitnessDigest)},
	}})
	changed := make(map[string][]map[string]json.RawMessage, len(history)+1)
	maps.Copy(changed, history)
	changed[governedTestParticipant] = append(slices.Clone(prior), forged)
	return changed
}

func checkBackendEvaluationHistory(t *testing.T, owner *runtimeOwner, uninstalled bool) {
	t.Helper()
	retained := providerEvaluationHistory(t, owner)[governedTestParticipant]
	if uninstalled {
		if len(retained) != 0 {
			t.Fatal("the backend introduced an evaluation without a control installation")
		}
		return
	}
	if len(retained) != 1 || string(retained[0][keyEvaluationID]) == `"forged-realization"` || string(retained[0]["realizations"]) != "[]" {
		t.Fatal("the runtime lost its evaluation or accepted an applied backend realization")
	}
}
