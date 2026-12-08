package control

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type controlRealizationWitness struct {
	admission.ControlResolutionContext

	ref              string
	receipt, outcome json.RawMessage
}

func (w controlRealizationWitness) ControlResolutionSnapshot() admission.ControlResolutionSnapshot {
	snapshot := w.ControlResolutionContext.ControlResolutionSnapshot()
	snapshot.SafeReferences = append(slices.Clone(snapshot.SafeReferences), w.receipt)
	outcomes := maps.Clone(snapshot.RealizationReceipts)
	if outcomes == nil {
		outcomes = map[string][]byte{}
	}
	outcomes[w.ref] = w.outcome
	snapshot.RealizationReceipts = outcomes
	return snapshot
}

//nolint:ireturn // Only an exact runtime claim supplies its own receipt witness.
func controlV1RealizationAuthority(witness admission.ControlResolutionContext, claim provider.OperationRecord, raw json.RawMessage) (admission.ControlResolutionContext, error) {
	if claim.AdmissionContext().ParentOperationID == nil {
		return nil, provider.ErrConflict
	}
	outcome, err := transportObject(raw)
	if err != nil {
		return nil, err
	}
	id, _ := claim.Receipt().OperationId.Value()
	receipt := controlChild(outcome, keyReceipt)
	disposition := controlText(outcome, keyDisposition)
	stamp, err := commitmentOf(map[string]any{keyEffectID: outcome[keyEffectID], keyDisposition: disposition})
	if err != nil || receipt[keyReference] != id || receipt[keyDigest] != stamp || !controlReceiptMatchesState(claim, disposition) {
		return nil, provider.ErrConflict
	}
	proof, err := json.Marshal(receipt)
	if err != nil {
		return nil, err
	}
	return controlRealizationWitness{witness, id, proof, slices.Clone(raw)}, nil
}

func controlReceiptMatchesState(claim provider.OperationRecord, outcome string) bool {
	state, _ := claim.Status().State.Value()
	return state == stateRunning || controlEffectDisposition(string(state)) == outcome
}

func (p *runtimeOwner) admitControlV1Realization(ctx context.Context, evaluation controlEvaluation, claim provider.OperationRecord,
	row map[string]json.RawMessage, value any) error {
	raw, err := json.Marshal(row)
	if err != nil {
		return err
	}
	outcome, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (struct{}, error) {
		witness, witnessErr := evaluation.resolver.ValidationContext(ctx, evaluation.request)
		if witnessErr != nil || !componentPresent(witness) {
			return struct{}{}, provider.ErrConflict
		}
		bound, witnessErr := controlV1RealizationAuthority(witness, claim, outcome)
		if witnessErr != nil {
			return struct{}{}, witnessErr
		}
		_, witnessErr = p.validator.Validate(controlEvaluationV1, raw, snapshotLimits(), bound)
		return struct{}{}, witnessErr
	})
	return err
}
