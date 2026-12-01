package control

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const controlEvaluationHistory = "participant_control_evaluation_history"

type controlEvaluation struct {
	Version string          `json:"schema_version"`
	ID      string          `json:"evaluation_id"`
	Request json.RawMessage `json:"request"`
	Results []struct {
		Payload json.RawMessage `json:"payload"`
	} `json:"results"`
	Realizations []json.RawMessage `json:"realizations"`
	Composition  struct {
		Blockers []string `json:"blockers"`
	} `json:"composition"`
	Commit struct {
		Status  string                     `json:"status"`
		Receipt controlEffectCommitReceipt `json:"receipt"`
	} `json:"commit"`
	Effects struct {
		Requests []json.RawMessage `json:"effects"`
		Outcomes []json.RawMessage `json:"effect_outcomes"`
		Runnable []string          `json:"runnable_effect_ids"`
	} `json:"effect_plan"`
}

type controlEffectCommitReceipt struct {
	Kind      string `json:"kind"`
	Reference string `json:"ref"`
	Revision  string `json:"revision"`
	Digest    string `json:"digest"`
}

type controlEffectRequest struct {
	ID     string          `json:"effect_id"`
	Kind   string          `json:"kind"`
	Phase  string          `json:"phase"`
	Key    json.RawMessage `json:"key"`
	Target json.RawMessage `json:"target"`
}

func (p *runtimeOwner) DispatchParticipantControlEffects(ctx context.Context, identity Identity, participant string) ([]EffectRealization, error) {
	if err := p.authorize(ctx, identity, "dispatch_participant_control_effects"); err != nil {
		return nil, err
	}
	scopes := identityScopes(identity)
	if !address.Valid(participant) || !slices.Contains(scopes, operatorScope) && !slices.Contains(scopes, backendScope) ||
		!hasParticipantScope(scopes, participant) && !hasParticipantAudience(identity, participant) {
		return nil, fault.New(fault.Authorization, "runtime-participant-effects-forbidden", nil)
	}
	if p.participantControl == nil {
		return nil, fault.New(fault.Conflict, "runtime-participant-control-installation-required", nil)
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return nil, err
	}
	histories, _ := baseline.Snapshot.ParticipantControlEvaluationHistory.Value()
	if len(histories[participant]) > 4096 {
		return nil, provider.ErrConflict
	}
	return p.retainedControlEffects(ctx, participant, histories[participant], records)
}

func (p *runtimeOwner) retainedControlEffects(ctx context.Context, participant string, history []map[string]json.RawMessage,
	records map[string]provider.OperationRecord) ([]EffectRealization, error) {
	origins := evaluationOrigins(records, participant)
	verified := make(map[string]EffectRealization)
	var ordered []string
	for _, row := range history {
		evaluation, err := p.admitRetainedControlEvaluation(ctx, participant, row, records, origins)
		if err != nil {
			return nil, err
		}
		if err := p.collectControlOutcomes(evaluation, verified, &ordered); err != nil {
			return nil, err
		}
	}
	outcomes := make([]EffectRealization, 0, len(ordered))
	for _, key := range ordered {
		outcomes = append(outcomes, verified[key])
	}
	return outcomes, nil
}

func hasParticipantAudience(identity Identity, participant string) bool {
	scoped, ok := identity.(interface {
		ParticipantAudienceSubjects() []ParticipantAudienceBinding
	})
	if !ok {
		return false
	}
	bindings := scoped.ParticipantAudienceSubjects()
	return len(bindings) <= 256 && slices.ContainsFunc(bindings, func(subject ParticipantAudienceBinding) bool {
		return subject.ParticipantAddress == participant && validReference(subject.AudienceScopeRef)
	})
}

func evaluationOrigins(records map[string]provider.OperationRecord, participant string) map[string]provider.OperationRecord {
	key := controlEvaluationHistory + ":" + participant
	origins := make(map[string]provider.OperationRecord)
	for id := range records {
		record := retainedOperationAt(records, id)
		if record == nil {
			continue
		}
		current := record.ResultHistoryHeads()[key]
		previous := record.DecisionHistoryHeads()[key]
		if current == nil || previous != nil && *previous == *current {
			continue
		}
		if _, found := origins[*current]; found {
			origins[*current] = nil
			continue
		}
		origins[*current] = record
	}
	return origins
}

func (p *runtimeOwner) admitRetainedControlEvaluation(ctx context.Context, participant string, row map[string]json.RawMessage,
	records, origins map[string]provider.OperationRecord) (controlEvaluation, error) {
	var evaluation controlEvaluation
	raw, err := json.Marshal(row)
	if err != nil || len(raw) > 1<<20 || json.Unmarshal(raw, &evaluation) != nil || !validReference(evaluation.ID) {
		return evaluation, invalidCommand()
	}
	resolver := p.participantControl.input.Resolver
	contract := "participant-control-evaluation-v1"
	origin := origins[evaluation.ID]
	switch evaluation.Version {
	case "participant-control-evaluation/v1":
	case "participant-control-evaluation/v2":
		contract, resolver = "participant-control-evaluation-v2", p.participantControl.input.ResolverV2
		if evaluation.Commit.Status == "committed" {
			origin = retainedControlOrigin(records, evaluation.Commit.Receipt)
		}
	default:
		return evaluation, invalidCommand()
	}
	if !componentPresent(resolver) || origin == nil {
		return evaluation, provider.ErrConflict
	}
	owner := origin.AdmissionContext()
	if owner.TargetScope != p.targetRef() || owner.RunScope != p.scope {
		return evaluation, provider.ErrConflict
	}
	document, err := transportObject(evaluation.Request)
	if err != nil {
		return evaluation, err
	}
	contextFields, _ := document["context"].(map[string]any)
	if contextFields[keyParticipantAddress] != participant {
		return evaluation, provider.ErrConflict
	}
	request, err := admission.AdmitFragment(p.validator, admission.ParticipantControlRequest, document, snapshotLimits())
	if err != nil {
		return evaluation, err
	}
	_, err = boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (struct{}, error) {
		witness, witnessErr := resolver.ValidationContext(ctx, request)
		if witnessErr != nil || !componentPresent(witness) {
			return struct{}{}, provider.ErrConflict
		}
		_, witnessErr = p.validator.Validate(contract, raw, snapshotLimits(), witness)
		return struct{}{}, witnessErr
	})
	return evaluation, err
}

//nolint:ireturn // Only an exact retained provider record carries the receipt's authority.
func retainedControlOrigin(records map[string]provider.OperationRecord, receipt controlEffectCommitReceipt) provider.OperationRecord {
	if receipt.Kind != "receipt" || receipt.Revision != "rev1" {
		return nil
	}
	record := retainedOperationAt(records, receipt.Reference)
	if record == nil {
		return nil
	}
	commitment, err := commitmentOf(map[string]any{
		keyOperationID: receipt.Reference,
		"context":      operationWireContext(record.AdmissionContext()),
	})
	if err != nil || commitment != receipt.Digest {
		return nil
	}
	return record
}

func (p *runtimeOwner) collectControlOutcomes(evaluation controlEvaluation, completed map[string]EffectRealization, order *[]string) error {
	requests, err := retainedEffectRequests(evaluation)
	if err != nil {
		return err
	}
	for _, raw := range append(slices.Clone(evaluation.Realizations), evaluation.Effects.Outcomes...) {
		document, err := transportObject(raw)
		if err != nil {
			return err
		}
		id, _ := document["effect_id"].(string)
		disposition, _ := document[keyDisposition].(string)
		if disposition != "applied" && disposition != stateFailed {
			continue
		}
		request, present := requests[id]
		if !present {
			return provider.ErrConflict
		}
		key, err := commitmentOf(request.Key)
		if err != nil {
			return err
		}
		if err := p.recordControlOutcome(completed, order, document, key, id, disposition); err != nil {
			return err
		}
	}
	return nil
}

func (p *runtimeOwner) recordControlOutcome(completed map[string]EffectRealization, order *[]string, document map[string]any, key, id, disposition string) error {
	receipt, _ := document["receipt"].(map[string]any)
	ref, _ := receipt["ref"].(string)
	binding, err := admission.AdmitFragment(p.validator, admission.ControlRealizationBinding, document, snapshotLimits())
	if err != nil {
		return err
	}
	if previous, found := completed[key]; found {
		if previous.Disposition != disposition || previous.ReceiptRef != ref {
			return provider.ErrConflict
		}
		return nil
	}
	completed[key] = EffectRealization{EffectID: id, Disposition: disposition, ReceiptRef: ref, Binding: binding}
	*order = append(*order, key)
	return nil
}

func retainedEffectRequests(evaluation controlEvaluation) (map[string]controlEffectRequest, error) {
	requests := make(map[string]controlEffectRequest)
	for _, result := range evaluation.Results {
		var request controlEffectRequest
		if json.Unmarshal(result.Payload, &request) == nil && request.Kind == "effect-request" {
			requests[request.ID] = request
		}
	}
	for _, effect := range evaluation.Effects.Requests {
		var request controlEffectRequest
		if json.Unmarshal(effect, &request) != nil {
			return nil, invalidCommand()
		}
		requests[request.ID] = request
	}
	return requests, nil
}
