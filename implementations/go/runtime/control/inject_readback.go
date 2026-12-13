package control

import (
	"context"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func (p *runtimeOwner) injectRecord(ctx context.Context, identity Identity, operation string) (provider.OperationRecordData, error) {
	record, err := p.operation(ctx, identity, operation)
	if category, _ := fault.CategoryOf(err); category == fault.NotFound {
		return provider.OperationRecordData{}, nil
	}
	if err != nil {
		return provider.OperationRecordData{}, err
	}
	return provider.OperationData(record), nil
}

func (p *runtimeOwner) InjectOccurrence(ctx context.Context, identity Identity, operation string) (*binding.InjectOccurrenceV1, error) {
	return valueFree(p.injectOccurrence(ctx, identity, operation))
}

func (p *runtimeOwner) injectOccurrence(ctx context.Context, identity Identity, operation string) (*binding.InjectOccurrenceV1, error) {
	data, err := p.injectRecord(ctx, identity, operation)
	return data.Inject, err
}

func (p *runtimeOwner) InjectOutcome(ctx context.Context, identity Identity, operation string) (*binding.InjectOccurrenceOutcomeV1, error) {
	return valueFree(p.injectOutcome(ctx, identity, operation))
}

func (p *runtimeOwner) injectOutcome(ctx context.Context, identity Identity, operation string) (*binding.InjectOccurrenceOutcomeV1, error) {
	data, err := p.injectRecord(ctx, identity, operation)
	return data.InjectOutcome, err
}

func (p *runtimeOwner) InjectResult(ctx context.Context, identity Identity, operation string) (*binding.AssociatedArtifactManifestV1, error) {
	return valueFree(p.injectResult(ctx, identity, operation))
}

func (p *runtimeOwner) injectResult(ctx context.Context, identity Identity, operation string) (*binding.AssociatedArtifactManifestV1, error) {
	data, err := p.injectRecord(ctx, identity, operation)
	if err != nil || data.InjectEvidence == nil {
		return nil, err
	}
	return &data.InjectEvidence.Manifest, nil
}

func (p *runtimeOwner) InjectArtifact(ctx context.Context, identity Identity, operation, artifact string) ([]byte, bool, error) {
	data, found, err := p.injectArtifact(ctx, identity, operation, artifact)
	return data, found, valueFreeError(err)
}

func (p *runtimeOwner) injectArtifact(ctx context.Context, identity Identity, operation, artifact string) ([]byte, bool, error) {
	if !validReference(artifact) {
		return nil, false, invalidCommand()
	}
	data, err := p.injectRecord(ctx, identity, operation)
	if err != nil || data.InjectEvidence == nil {
		return nil, false, err
	}
	content, found := data.InjectEvidence.Contents[artifact]
	return content, found, nil
}

func (p *runtimeOwner) InjectCapture(ctx context.Context, identity Identity, operation string) (*InjectCaptureResult, error) {
	return valueFree(p.injectCapture(ctx, identity, operation))
}

func (p *runtimeOwner) injectCapture(ctx context.Context, identity Identity, operation string) (*InjectCaptureResult, error) {
	data, err := p.injectRecord(ctx, identity, operation)
	if err != nil || data.InjectEvidence == nil || data.InjectEvidence.CaptureState == "" {
		return nil, err
	}
	capture := &InjectCaptureResult{SchemaVersion: "inject-capture-result/v1", Status: data.InjectEvidence.CaptureState}
	if capture.Status == stateFailed {
		return capture, nil
	}
	observation := data.Observation
	if observation == nil {
		return nil, fault.New(fault.EvidenceIntegrity, "runtime-inject-capture-invalid", nil)
	}
	disclosures := make([]any, 0, len(observation.Disclosures))
	for _, disclosure := range observation.Disclosures {
		disclosures = append(disclosures, disclosure.Document())
	}
	retained := make([]map[string]any, 0, len(data.RetainedObservations))
	for _, item := range data.RetainedObservations {
		view := observationMetadataView(item.Metadata)
		view["values"] = item.Values
		retained = append(retained, view)
	}
	capture.Observation = map[string]any{
		keySchemaVersion: "observation-operation-result/v1", keyOperationID: operation,
		"lifecycle": map[string]any{
			"collected":         observationMetadataList(observation.Collected),
			"retained":          observationMetadataList(observation.Retained),
			"exported":          observationMetadataList(observation.Exported),
			"operational_count": observation.OperationalCount,
		},
		"retained": retained, "realized_form_disclosures": disclosures,
	}
	return capture, nil
}

func observationMetadataList(input []provider.ObservationMetadata) []map[string]any {
	out := make([]map[string]any, 0, len(input))
	for _, item := range input {
		out = append(out, observationMetadataView(item))
	}
	return out
}

func observationMetadataView(input provider.ObservationMetadata) map[string]any {
	out := map[string]any{"selector_key": input.SelectorKey}
	if input.IntegrityRef != "" {
		out["integrity_ref"] = input.IntegrityRef
	}
	return out
}

type injectCorrelationContext struct{ occurrence, request, outcome []byte }

func (c injectCorrelationContext) InjectOccurrence() []byte { return c.occurrence }
func (c injectCorrelationContext) OperationRequest() []byte { return c.request }
func (c injectCorrelationContext) InjectOutcome() []byte    { return c.outcome }

func (p *runtimeOwner) InjectCorrelation(ctx context.Context, identity Identity, operation string) (*binding.InjectOccurrenceCorrelationV1, error) {
	return valueFree(p.injectCorrelation(ctx, identity, operation))
}

func (p *runtimeOwner) injectCorrelation(ctx context.Context, identity Identity, operation string) (*binding.InjectOccurrenceCorrelationV1, error) {
	data, err := p.injectRecord(ctx, identity, operation)
	if err != nil || data.Inject == nil || data.InjectOutcome == nil || data.Invocation == nil {
		return nil, err
	}
	occurrenceRef, _ := data.InjectOutcome.Occurrence.Value()
	occurrenceID, _ := occurrenceRef.ArtifactId.Value()
	response, _ := data.InjectOutcome.Response.Value()
	body, _ := response.Message.Value()
	message, err := transportObject(body)
	if err != nil || message["proposed_state"] != stateSucceeded || message["result"] == nil {
		return nil, nil //nolint:nilerr,nilnil // The invocation supplies no verified result for correlation.
	}
	context, err := makeCorrelationContext(data)
	if err != nil {
		return nil, err
	}
	schemas, err := supervisionSchemas()
	if err != nil {
		return nil, err
	}
	const outcomeContract = "inject-occurrence-outcome-v1"
	normalized, err := schemas.Defaulted(outcomeContract, context.outcome, snapshotLimits())
	if err != nil {
		return nil, err
	}
	digest, err := commitmentOf(normalized)
	if err != nil {
		return nil, err
	}
	correlation, err := json.Marshal(map[string]any{
		keySchemaVersion: "inject-occurrence-correlation/v1", "occurrence": occurrenceRef, "result": message["result"],
		responseOutcome: map[string]any{keyContractID: outcomeContract, keyArtifactID: occurrenceID, keyDigest: digest},
	})
	if err != nil {
		return nil, err
	}
	checked, err := p.validator.Validate("inject-occurrence-correlation-v1", correlation, snapshotLimits(), context)
	if err != nil {
		return nil, nil //nolint:nilerr,nilnil // An unverified correlation is absent from readback.
	}
	var out binding.InjectOccurrenceCorrelationV1
	if err := json.Unmarshal(checked.JSON(), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func makeCorrelationContext(data provider.OperationRecordData) (injectCorrelationContext, error) {
	occurrence, err := json.Marshal(data.Inject)
	if err != nil {
		return injectCorrelationContext{}, err
	}
	request, err := json.Marshal(data.Invocation.Request)
	if err != nil {
		return injectCorrelationContext{}, err
	}
	outcome, err := json.Marshal(data.InjectOutcome)
	if err != nil {
		return injectCorrelationContext{}, err
	}
	return injectCorrelationContext{occurrence, request, outcome}, nil
}
