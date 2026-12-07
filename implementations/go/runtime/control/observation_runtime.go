package control

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const observationDescriptionInvalidCode = "observation-description-invalid"

type completedObservation struct {
	metadata provider.ObservationResult
	retained []provider.RetainedObservation
}

func (p *runtimeOwner) collectObservations(ctx context.Context, snapshot binding.RuntimeSnapshotV1, steps []observationStep) (*completedObservation, error) {
	if len(steps) == 0 {
		return nil, nil //nolint:nilnil // A phase without demands has no observation result.
	}
	return boundedCall(ctx, p, execution.Control, p.supervision.Observation, func(ctx context.Context) (*completedObservation, error) {
		out := &completedObservation{}
		for _, step := range steps {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if err := p.collectObservation(ctx, snapshot, step, out); err != nil {
				return nil, err
			}
		}
		return out, nil
	})
}

func (p *runtimeOwner) collectObservation(ctx context.Context, snapshot binding.RuntimeSnapshotV1, step observationStep, output *completedObservation) error {
	step.request.Snapshot = snapshot
	if step.demand.Purpose == descriptionPurpose {
		return p.collectDescription(ctx, step, output)
	}
	request, err := detachedObservationRequest(step.request)
	if err != nil {
		return err
	}
	values, err := p.target.observation.Collect(ctx, request)
	if err != nil || len(values) > step.maxItems || admission.CheckTransportTree(values, snapshotLimits()) != nil {
		return observationRefusal("observation-source-invalid")
	}
	if step.demand.Purpose == "operational" {
		output.metadata.OperationalCount++
		return nil
	}
	proposal, err := p.protectObservation(ctx, step, ObservationItem{Values: values})
	if err != nil {
		return err
	}
	metadata := provider.ObservationMetadata{SelectorKey: step.key, IntegrityRef: proposal.IntegrityRef}
	output.metadata.Collected = append(output.metadata.Collected, metadata)
	if step.demand.Retention != requiredPolicy {
		return nil
	}
	protected := provider.RetainedObservation{Metadata: metadata, Values: make([]json.RawMessage, 0, len(proposal.Values))}
	for _, value := range proposal.Values {
		body, err := json.Marshal(value)
		if err != nil {
			return observationRefusal("observation-retention-invalid")
		}
		protected.Values = append(protected.Values, body)
	}
	output.metadata.Retained = append(output.metadata.Retained, metadata)
	output.retained = append(output.retained, protected)
	return nil
}

func (p *runtimeOwner) protectObservation(ctx context.Context, step observationStep, proposal ObservationItem) (ObservationItem, error) {
	request, err := detachedObservationRequest(step.request)
	if err != nil {
		return ObservationItem{}, err
	}
	proposal.Values, err = detachedObservationValues(proposal.Values)
	if err != nil {
		return ObservationItem{}, observationRefusal("observation-protection-invalid")
	}
	originalBasis, evidence := proposal.Basis, proposal.EvidenceRef
	out, err := p.target.observation.Protect(ctx, request, proposal)
	if err != nil || out.Basis != originalBasis || out.EvidenceRef != evidence || len(out.Values) > step.maxItems ||
		admission.CheckTransportTree(out.Values, snapshotLimits()) != nil ||
		(observationProtection(step.demand.Integrity) && strings.TrimSpace(out.IntegrityRef) == "") ||
		out.IntegrityRef != "" && !validReference(out.IntegrityRef) {
		return ObservationItem{}, observationRefusal("observation-protection-invalid")
	}
	return out, nil
}

func detachedObservationRequest(input ObservationRequest) (ObservationRequest, error) {
	snapshot, err := isolatedSnapshot(input.Snapshot)
	if err != nil {
		return ObservationRequest{}, err
	}
	input.Snapshot = snapshot
	input.Selector = copyObservationSelector(input.Selector)
	return input, nil
}

func detachedObservationValues(values []any) ([]any, error) {
	raw, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	var detached []any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	err = decoder.Decode(&detached)
	return detached, err
}

func (p *runtimeOwner) collectDescription(ctx context.Context, step observationStep, output *completedObservation) error {
	request, err := detachedObservationRequest(step.request)
	if err != nil {
		return err
	}
	proposal, err := p.target.observation.Describe(ctx, request)
	if err != nil {
		return observationRefusal(observationDescriptionInvalidCode)
	}
	if proposal == nil && !step.demand.Required {
		return nil
	}
	if proposal == nil || len(proposal.Values) != 1 || !observationBasis(proposal.Basis, step.demand.Basis) ||
		admission.CheckTransportTree(proposal.Values, snapshotLimits()) != nil {
		return observationRefusal(observationDescriptionInvalidCode)
	}
	if proposal.Basis != backendSelected {
		if err = p.verifyDescriptionEvidence(ctx, step.request, *proposal); err != nil {
			return err
		}
	}
	protected, err := p.protectObservation(ctx, step, *proposal)
	if err != nil || len(protected.Values) != 1 {
		return observationRefusal(observationDescriptionInvalidCode)
	}
	if step.demand.Retention == requiredPolicy {
		disclosure, err := p.descriptionDisclosure(step.key, protected)
		if err != nil {
			return err
		}
		output.metadata.Disclosures = append(output.metadata.Disclosures, disclosure)
	}
	return nil
}

func (p *runtimeOwner) verifyDescriptionEvidence(ctx context.Context, request ObservationRequest, evidence ObservationItem) error {
	const invalidEvidence = "observation-description-evidence-invalid"
	if !validReference(evidence.EvidenceRef) {
		return observationRefusal(invalidEvidence)
	}
	detached, err := detachedObservationRequest(request)
	if err != nil {
		return err
	}
	evidence.Values, err = detachedObservationValues(evidence.Values)
	if err != nil {
		return observationRefusal(invalidEvidence)
	}
	ok, err := p.target.observation.VerifyEvidence(ctx, detached, evidence)
	if err != nil || !ok {
		return observationRefusal(invalidEvidence)
	}
	return nil
}

//nolint:ireturn // Only the admission package mints the sealed fragment.
func (p *runtimeOwner) descriptionDisclosure(key string, item ObservationItem) (admission.Fragment, error) {
	value, err := json.Marshal(item.Values[0])
	if err != nil || len(value) > 16384 {
		return nil, observationRefusal("observation-description-limit")
	}
	identity, _ := p.target.manifest.Identity.Value()
	version, _ := identity.Version.Value()
	basis := stateObserved
	if item.Basis == backendSelected {
		basis = "backend-realized"
	}
	evidence := []any{}
	if item.EvidenceRef != "" {
		evidence = append(evidence, map[string]any{"ref_kind": "evidence-record", "ref_id": item.EvidenceRef})
	}
	description := fmt.Sprintf("Requested realization description achieved with basis '%s'.", item.Basis)
	if item.IntegrityRef != "" {
		description += " Integrity reference: " + item.IntegrityRef + "."
	}
	body := map[string]any{
		"concern_id": key, "concern_kind": "other", "basis": basis,
		"realized_by_ref":        map[string]any{"ref_kind": "backend", "ref_id": p.target.name, "ref_version": version},
		"realized_value_summary": string(value), disclosureKind: description, keyEvidenceRefs: evidence,
	}
	raw, err := json.Marshal(body)
	if err != nil || p.validator.CheckModelFragment("experiment-run-v1", "#/$defs/ExperimentRealizedFormDisclosureModel", raw, snapshotLimits()) != nil {
		return nil, observationRefusal(observationDescriptionInvalidCode)
	}
	return admission.AdmitFragment(p.validator, admission.RealizationValue, body, snapshotLimits())
}
