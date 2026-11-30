package control

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

type provisioningPreparation struct {
	original  planning.ExecutionPlan
	component backend.PreparingProvisioner
}

func (p *runtimeOwner) selectPreparedProvisioning(ctx context.Context, effect *effectRequest, baseline binding.RuntimeSnapshotV1) error {
	preparation := effect.preparation
	if preparation == nil {
		return nil
	}
	plan, ok := effect.plan.(binding.ProvisioningPlanV1)
	if !ok {
		return invalidCommand()
	}
	selection, err := boundedCall(ctx, p, execution.Control, p.supervision.Execution, func(ctx context.Context) (preparedProvisioning, error) {
		return p.prepareProvisioning(ctx, *preparation, plan, baseline)
	})
	if err != nil {
		return err
	}
	effect.plan = selection.plan
	effect.prepared = selection.selection
	effect.preparationNotices = selection.notices
	effect.apply = func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
		return preparation.component.Apply(ctx, selection.plan, snapshot)
	}
	return nil
}

type preparedProvisioning struct {
	plan      binding.ProvisioningPlanV1
	selection planning.PreparedSelection
	notices   []portableDiagnostic
}

func (effect effectRequest) checkPreparedDelivery(before binding.RuntimeSnapshotV1, proposal runtimecontract.ApplyResult) error {
	if effect.prepared == nil {
		return nil
	}
	plan, ok := effect.plan.(binding.ProvisioningPlanV1)
	if !ok || !preparedEntryChanges(plan, before, proposal) {
		return fault.New(fault.EvidenceIntegrity, "runtime-prepared-result-invalid", nil)
	}
	if !proposal.Success {
		return nil
	}
	if reason, err := planning.CheckPreparedDelivery(effect.prepared, proposal.Snapshot); err != nil || reason != "" {
		return fault.New(fault.EvidenceIntegrity, "runtime-prepared-delivery-invalid", nil)
	}
	return nil
}

func (effect effectRequest) sanitizePreparedSnapshot(proposal *runtimecontract.ApplyResult) error {
	if effect.prepared == nil || !proposal.Success {
		return nil
	}
	var err error
	proposal.Snapshot, err = planning.SanitizePreparedSnapshot(effect.prepared, proposal.Snapshot)
	return err
}

func (p *runtimeOwner) prepareProvisioning(ctx context.Context, preparation provisioningPreparation, plan binding.ProvisioningPlanV1,
	baseline binding.RuntimeSnapshotV1) (preparedProvisioning, error) {
	request, predecessor, err := admission.BackendPreparationCommitments(p.validator, plan, baseline)
	if err != nil {
		return preparedProvisioning{}, err
	}
	before, err := isolatedSnapshot(baseline)
	if err != nil {
		return preparedProvisioning{}, err
	}
	proposal, err := preparation.component.Prepare(ctx, plan, before)
	if err != nil || !proposal.Success || proposal.RequestDigest != request || proposal.PredecessorDigest != predecessor || !cleanPreparationDiagnostics(proposal.Diagnostics) {
		return preparedProvisioning{}, invalidCommand()
	}
	checked, err := runtimecontract.PrepareForRequest(plan, baseline, proposal.Operations, true, nil)
	if err != nil {
		return preparedProvisioning{}, err
	}
	selected, err := planWithPreparedOperations(preparation.original.Provisioning(), checked.Operations)
	if err != nil {
		return preparedProvisioning{}, err
	}
	selection, reason, err := planning.CheckPreparedSelection(preparation.original, selected)
	if err != nil || reason != "" || selection == nil {
		return preparedProvisioning{}, invalidCommand()
	}
	bound := selection.Provisioning()
	bound.OperationId, bound.InventoryAttemptId = plan.OperationId, plan.InventoryAttemptId
	profileFindings, profileErr := validatePreparedProfiles(ctx, preparation.component, preparation.original, bound)
	if profileErr != nil {
		return preparedProvisioning{}, profileErr
	}
	findings, err := preparation.component.Validate(ctx, bound)
	if err != nil || !cleanPreparationDiagnostics(findings) {
		return preparedProvisioning{}, invalidCommand()
	}
	notices := append(slices.Clone(proposal.Diagnostics), profileFindings...)
	checkedNotices, err := p.admitPreparationNotices(bound, append(notices, findings...))
	return preparedProvisioning{plan: bound, selection: selection, notices: checkedNotices}, err
}

func validatePreparedProfiles(ctx context.Context, component backend.PreparingProvisioner, original planning.ExecutionPlan,
	selected binding.ProvisioningPlanV1) ([]diagnostic.Diagnostic, error) {
	if declared(original.Provisioning().ProfileAuthority) {
		profiles, ok := component.(backend.ProfilePreparingProvisioner)
		expected := original.Context().ProfileContext
		if !ok || !componentPresent(profiles) || expected == nil || !sameCarrier(profiles.DomainProfileContext(), *expected) {
			return nil, invalidCommand()
		}
		findings, profileErr := profiles.ValidateProfiles(ctx, selected)
		if profileErr != nil || !cleanPreparationDiagnostics(findings) {
			return nil, invalidCommand()
		}
		return findings, nil
	}
	return nil, nil
}

func (p *runtimeOwner) admitPreparationNotices(plan binding.ProvisioningPlanV1, findings []diagnostic.Diagnostic) ([]portableDiagnostic, error) {
	if !cleanPreparationDiagnostics(findings) {
		return nil, invalidCommand()
	}
	accounts, err := credentialAccountPayloads(plan)
	if err != nil {
		return nil, err
	}
	var notices []portableDiagnostic
	schemas, err := supervisionSchemas()
	if err != nil {
		return nil, err
	}
	for _, finding := range findings {
		message := finding.Message
		if len(accounts) != 0 {
			message = "Backend reported an account credential diagnostic."
		}
		notice := portableDiagnostic{finding.Code, finding.Domain, finding.Address, message, finding.Severity}
		body, err := json.Marshal(notice)
		if err != nil {
			return nil, err
		}
		if _, err := schemas.DecodeObjectFragment("operation-status-v1", "#/$defs/DiagnosticModel", body, snapshotLimits()); err != nil {
			return nil, invalidCommand()
		}
		notices = append(notices, notice)
	}
	return notices, nil
}

func cleanPreparationDiagnostics(findings []diagnostic.Diagnostic) bool {
	return len(findings) <= 1024 && !slices.ContainsFunc(findings, func(finding diagnostic.Diagnostic) bool {
		return finding.Severity != "warning" && finding.Severity != "info"
	})
}

func planWithPreparedOperations(plan binding.ProvisioningPlanV1, operations []runtimecontract.ProvisionOperation) (binding.ProvisioningPlanV1, error) {
	rows := make([]any, 0, len(operations))
	for _, operation := range operations {
		row := map[string]any{keyAction: operation.Action, keyAddress: operation.Address, "resource_type": operation.ResourceType,
			"payload": operation.Payload, keyOrderingDependencies: append([]string{}, operation.OrderingDependencies...),
			keyRefreshDependencies: append([]string{}, operation.RefreshDependencies...),
			"profile_bindings":     append([]binding.DomainProfileBindingV1{}, operation.ProfileBindings...)}
		if operation.ExecutionPolicy != nil {
			row["execution_policy"] = operation.ExecutionPolicy.Document()
		}
		if len(operation.ExecutionPolicyScopes) != 0 {
			scopes := make([]any, 0, len(operation.ExecutionPolicyScopes))
			for _, scope := range operation.ExecutionPolicyScopes {
				scopes = append(scopes, scope.Document())
			}
			row["execution_policy_scopes"] = scopes
		}
		rows = append(rows, row)
	}
	err := setField(&plan.Operations, rows)
	return plan, err
}

func preparedEntryChanges(plan binding.ProvisioningPlanV1, before binding.RuntimeSnapshotV1, result runtimecontract.ApplyResult) bool {
	if admission.CheckPreparedSnapshot(result.Snapshot) != nil || len(result.ChangedAddresses) > 16384 {
		return false
	}
	operations, _ := plan.Operations.Value()
	allowed := make(map[string]string, len(operations))
	for _, operation := range operations {
		action, _ := operation.Action.Value()
		address, _ := operation.Address.Value()
		if action != actionUnchanged {
			allowed[address] = action
		}
	}
	previous, _ := before.Entries.Value()
	current, _ := result.Snapshot.Entries.Value()
	for address, old := range previous {
		if allowed[address] == "" && !equalPreparedEntry(old, current[address]) {
			return false
		}
	}
	for address := range current {
		if previous[address] == nil && allowed[address] == "" || allowed[address] == actionDelete && result.Success {
			return false
		}
	}
	return !slices.ContainsFunc(result.ChangedAddresses, func(address string) bool { return allowed[address] == "" })
}

func equalPreparedEntry(before, after json.RawMessage) bool {
	return slices.Equal(before, after) || len(before) != 0 && len(after) != 0 && sameCarrier(before, after)
}
