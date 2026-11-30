package control

import (
	"context"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/processor/realization"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

type provisioningReadback struct {
	options      realization.EvaluationOptions
	requirements []realization.Requirement
}

func (p *runtimeOwner) provisioningReadback(plan planning.ExecutionPlan) *provisioningReadback {
	requirements := plan.Model().View().RealizationRequirements
	authority, _ := plan.Provisioning().RealizationAuthority.Value()
	constraints, _ := plan.Provisioning().RealizationConstraints.Value()
	if len(requirements)+len(authority)+len(constraints) == 0 {
		return nil
	}
	inputs := plan.Context()
	return &provisioningReadback{options: realization.EvaluationOptions{Manifest: &p.target.manifest,
		Envelope: inputs.RealizationEnvelope, ArtifactAvailability: inputs.ArtifactAvailability}, requirements: requirements}
}

func (r *provisioningReadback) admitPlan(plan binding.ProvisioningPlanV1) error {
	if r == nil {
		return nil
	}
	findings, err := realization.PlannedAuthorityDiagnostics(plan, r.options)
	if err != nil || len(findings) != 0 {
		return invalidCommand()
	}
	constraints, _ := plan.RealizationConstraints.Value()
	for _, row := range constraints {
		kind, _ := row.Concern.Value()
		if kind == "compute-substrate" && r.options.Envelope == nil {
			return invalidCommand()
		}
	}
	return nil
}

func (p *runtimeOwner) checkProvisioningReadback(ctx context.Context, effect effectRequest,
	previous binding.RuntimeSnapshotV1, proposal *runtimecontract.ApplyResult) error {
	readback := effect.provisioningProof
	if readback == nil {
		return nil
	}
	plan, ok := effect.plan.(binding.ProvisioningPlanV1)
	if !ok {
		return invalidCommand()
	}
	if !proposal.Success && sameWire(previous, proposal.Snapshot) {
		return nil
	}
	input := *proposal
	safe, err := boundedCall(ctx, p, execution.Control, p.supervision.Execution, func(context.Context) (binding.RuntimeSnapshotV1, error) {
		return readback.verify(plan, previous, input)
	})
	if err == nil {
		proposal.Snapshot = safe
		proposal.OperationalRealizationObservations = nil
	}
	return err
}

func (r *provisioningReadback) verify(plan binding.ProvisioningPlanV1, previous binding.RuntimeSnapshotV1,
	result runtimecontract.ApplyResult) (binding.RuntimeSnapshotV1, error) {
	snapshot, err := observationReadbackView(result)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	additional := r.supplementalRequirements(plan)
	if !result.Success {
		findings, cleanupErr := realization.CleanupPlannedDiagnostics(plan, snapshot, additional, r.options)
		if cleanupErr != nil || len(findings) != 0 {
			return binding.RuntimeSnapshotV1{}, invalidCommand()
		}
		return r.sanitized(plan, result.Snapshot)
	}
	provenance, err := r.evaluate(plan, snapshot, additional)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	safe, err := r.sanitized(plan, result.Snapshot)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	err = retainRealizationProvenance(&safe, previous, result.ChangedAddresses, provenance)
	return safe, err
}

func (r *provisioningReadback) evaluate(plan binding.ProvisioningPlanV1, snapshot binding.RuntimeSnapshotV1,
	additional []realization.Requirement) ([]realization.Provenance, error) {
	checked, err := realization.EvaluatePlanned(plan, snapshot, r.options)
	if err != nil || len(checked.Diagnostics) != 0 {
		return nil, invalidCommand()
	}
	if len(additional) == 0 {
		return checked.Provenance, nil
	}
	extra, err := realization.Evaluate(additional, plan, snapshot, r.options)
	if err != nil || len(extra.Diagnostics) != 0 {
		return nil, invalidCommand()
	}
	return append(checked.Provenance, extra.Provenance...), nil
}

func (r *provisioningReadback) sanitized(plan binding.ProvisioningPlanV1, snapshot binding.RuntimeSnapshotV1) (binding.RuntimeSnapshotV1, error) {
	planned, err := realization.PlannedRequirements(plan)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	snapshot.RealizationObservations = binding.RuntimeSnapshotV1{}.RealizationObservations
	return realization.SanitizeSnapshot(append(slices.Clone(r.requirements), planned...), snapshot)
}

type realizationConcernIdentity struct{ address, path, kind string }

func (r *provisioningReadback) supplementalRequirements(plan binding.ProvisioningPlanV1) []realization.Requirement {
	owned := map[realizationConcernIdentity]bool{}
	authority, _ := plan.RealizationAuthority.Value()
	for _, row := range authority {
		address, _ := row.Address.Value()
		path, _ := row.FieldPath.Value()
		kind, _ := row.RequirementKind.Value()
		owned[realizationConcernIdentity{address, path, kind}] = true
	}
	constraints, _ := plan.RealizationConstraints.Value()
	for _, row := range constraints {
		address, _ := row.Address.Value()
		path, _ := row.FieldPath.Value()
		kind, _ := row.Concern.Value()
		owned[realizationConcernIdentity{address, path, kind}] = true
	}
	return slices.DeleteFunc(slices.Clone(r.requirements), func(row realization.Requirement) bool {
		return owned[realizationConcernIdentity{row.Address, row.FieldPath, row.Kind}]
	})
}

func observationReadbackView(result runtimecontract.ApplyResult) (binding.RuntimeSnapshotV1, error) {
	next := result.Snapshot
	if len(result.OperationalRealizationObservations) == 0 {
		return next, nil
	}
	stored, _ := next.RealizationObservations.Value()
	rows := make([]any, 0, len(stored)+len(result.OperationalRealizationObservations))
	for _, row := range stored {
		rows = append(rows, row)
	}
	for _, row := range result.OperationalRealizationObservations {
		rows = append(rows, realizationObservationRow(row))
	}
	err := setField(&next.RealizationObservations, rows)
	return next, err
}

func realizationObservationRow(row runtimecontract.RealizationObservationDisclosure) map[string]any {
	wire := map[string]any{keyAddress: row.Address, "field_path": row.FieldPath, keyDomain: row.Domain,
		"requirement_kind": row.RequirementKind, "verification_scope": row.VerificationScope,
		"observation_strength": row.ObservationStrength, "binding_verified": row.BindingVerified}
	for name, value := range map[string]*string{"observed_value": row.ObservedValue, keyOperationID: row.OperationID,
		"envelope_digest": row.EnvelopeDigest, "configuration_digest": row.ConfigurationDigest, "observer_version": row.ObserverVersion} {
		if value != nil {
			wire[name] = *value
		}
	}
	if row.Sequence != nil {
		wire["sequence"] = *row.Sequence
	}
	if os := row.OperatingSystem; os != nil {
		wire["operating_system"] = map[string]string{"family": os.Family, "distribution": os.Distribution, "version": os.Version}
	}
	return wire
}

func retainRealizationProvenance(snapshot *binding.RuntimeSnapshotV1, previous binding.RuntimeSnapshotV1,
	changed []string, verified []realization.Provenance) error {
	prior, _ := previous.RealizationProvenance.Value()
	entries, _ := snapshot.Entries.Value()
	changedAddresses := make(map[string]bool, len(changed))
	for _, address := range changed {
		changedAddresses[address] = true
	}
	rows := make([]any, 0, len(prior)+len(verified))
	for _, row := range prior {
		address, _ := row.Address.Value()
		if entries[address] != nil && !changedAddresses[address] {
			rows = append(rows, row)
		}
	}
	for _, row := range verified {
		if entries[row.Address] != nil && changedAddresses[row.Address] {
			rows = append(rows, realizationProvenanceRow(row))
		}
	}
	if len(rows) == 0 && !previous.RealizationProvenance.Present() {
		return nil
	}
	return setField(&snapshot.RealizationProvenance, rows)
}

func realizationProvenanceRow(row realization.Provenance) map[string]any {
	wire := map[string]any{keyAddress: row.Address, "field_path": row.FieldPath, keyDomain: row.Domain,
		"requirement_kind": row.Kind, "explicitness": row.Posture, "provenance": row.Provenance}
	if row.GoverningScope != "" {
		wire["governing_scope"] = row.GoverningScope
	}
	if row.ArtifactSatisfaction != nil {
		wire["artifact_satisfaction"] = row.ArtifactSatisfaction.Document()
	}
	return wire
}
