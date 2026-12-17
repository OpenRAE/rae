package control

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	backendEffectResultInvalidCode    = "backend-effect-result-invalid"
	backendEffectResultInvalidMessage = "The runtime refused the backend result."
)

type applyEffect func(context.Context, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error)

type effectRequest struct {
	kind                string
	domain              string
	base                *binding.RuntimeSnapshotV1
	revision            *int64
	key                 string
	commitment          requestCommitment
	validate            func(context.Context) ([]diagnostic.Diagnostic, error)
	checkAdmission      func(context.Context, binding.RuntimeSnapshotV1) error
	parentOperationID   *string
	nativeOutcome       *settlement
	materialization     *materializationPhase
	provisioningProof   *provisioningReadback
	preparation         *provisioningPreparation
	prepared            planning.PreparedSelection
	preparationNotices  []portableDiagnostic
	apply               applyEffect
	prepareObservations func(context.Context) ([]observationStep, error)
	observations        []observationStep
	plan                any
	inject              *binding.InjectOccurrenceV1
	capture             bool
	trial               func(runtimecontract.ApplyResult) (json.RawMessage, error)
	workflow            *workflowProgram
	executionBudget     time.Duration
}

func (p *runtimeOwner) Submit(ctx context.Context, identity Identity, request Request) (binding.OperationReceiptV1, error) {
	return valueFree(p.submit(ctx, identity, request))
}

func (p *runtimeOwner) submit(ctx context.Context, identity Identity, request Request) (binding.OperationReceiptV1, error) {
	switch command := request.Command.(type) {
	case phaseDocumentCommand:
		return p.submitPhaseDocument(ctx, identity, command, request)
	case participantCommand:
		if command.input.ExecutionControl != nil {
			return p.submitParticipantExecution(ctx, identity, *command.input.ExecutionControl, request)
		}
		return p.transitionParticipant(ctx, identity, ParticipantTransition{
			ParticipantAddress: participantAddress(command.input), Command: command,
		}, request.IdempotencyKey, request.BaseSnapshot)
	case governedParticipantActionCommand:
		return p.submitGovernedParticipantAction(ctx, identity, command, request.IdempotencyKey, request.BaseSnapshot, nil)
	case workflowCancellationCommand:
		return p.cancelWorkflow(ctx, identity, command, request)
	}
	command, ok := request.Command.(planCommand)
	if !ok || command.plan == nil || command.plan.owner != p {
		return binding.OperationReceiptV1{}, invalidCommand()
	}
	if err := p.authorize(ctx, identity, string(command.phase)); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	operation, err := p.phaseEffect(command, request)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	return p.submitPlanEffect(ctx, identity, operation, command.phase)
}

func (p *runtimeOwner) submitPlanEffect(ctx context.Context, identity Identity, operation effectRequest, phase PlanPhase) (binding.OperationReceiptV1, error) {
	if operation.workflow != nil {
		return p.submitWorkflow(ctx, identity, operation)
	}
	var receipt binding.OperationReceiptV1
	var err error
	if componentPresent(p.target.components.Operations) {
		receipt, err = p.submitProviderEffect(ctx, identity, operation)
	} else {
		receipt, _, err = p.submitEffect(ctx, identity, operation)
	}
	if err != nil || phase != Evaluation {
		return receipt, err
	}
	return p.releaseReportedParticipants(ctx, identity, receipt)
}

func (p *runtimeOwner) phaseEffect(command planCommand, request Request) (effectRequest, error) {
	carrier := phaseDocument(command.plan.plan, command.phase)
	carrier, err := phaseEffectCarrier(command, carrier)
	if err != nil {
		return effectRequest{}, err
	}
	commitment, err := p.requestCommitment(string(command.phase), carrier, request.BaseSnapshot)
	if err != nil {
		return effectRequest{}, err
	}
	effect := effectRequest{kind: string(command.phase), base: request.BaseSnapshot, key: request.IdempotencyKey, commitment: commitment, plan: carrier}
	effect.materialization, err = p.planMaterialization(command.phase, carrier)
	if err != nil {
		return effectRequest{}, err
	}
	if bindErr := p.bindPlanEffect(command, &effect); bindErr != nil {
		return effectRequest{}, bindErr
	}
	if effect.workflow == nil {
		effect.executionBudget, err = p.planExecutionBudget(carrier)
		if err != nil {
			return effectRequest{}, err
		}
	}
	if !command.refresh {
		effect.prepareObservations = func(ctx context.Context) ([]observationStep, error) {
			return p.planObservations(ctx, command.phase, carrier)
		}
	}
	return effect, nil
}

func (p *runtimeOwner) bindPlanEffect(command planCommand, effect *effectRequest) error {
	if command.augmentationPreview != "" {
		if effect.materialization == nil || !effect.materialization.augmentation {
			return invalidCommand()
		}
		effect.materialization.preview = command.augmentationPreview
	}
	switch plan := effect.plan.(type) {
	case binding.ProvisioningPlanV1:
		if !command.refresh && command.plan != nil {
			effect.provisioningProof = p.provisioningReadback(command.plan.plan)
			if err := effect.provisioningProof.admitPlan(plan); err != nil {
				return err
			}
		}
		return p.bindProvisioningEffect(command, plan, effect)
	case binding.OrchestrationPlanV1:
		return p.bindOrchestrationEffect(plan, effect)
	case binding.EvaluationPlanV1:
		if !componentPresent(p.target.components.Evaluator) {
			return invalidCommand()
		}
		effect.apply = func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			return p.target.components.Evaluator.Start(ctx, plan, snapshot)
		}
	default:
		return invalidCommand()
	}
	return nil
}

func (p *runtimeOwner) bindOrchestrationEffect(plan binding.OrchestrationPlanV1, effect *effectRequest) error {
	augmentation, _ := plan.AugmentationScopeRequired.Value()
	if !componentPresent(p.target.components.Orchestrator) || augmentation && (effect.materialization == nil || !effect.materialization.augmentation) {
		return invalidCommand()
	}
	program, err := p.workflowProgram(plan)
	if err != nil {
		return err
	}
	effect.workflow = program
	effect.apply = func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
		return p.target.components.Orchestrator.Start(ctx, plan, snapshot)
	}
	return nil
}

func phaseEffectCarrier(command planCommand, carrier any) (any, error) {
	if command.refresh {
		plan, ok := carrier.(binding.ProvisioningPlanV1)
		if !ok {
			return nil, invalidCommand()
		}
		if err := setField(&plan.InventoryRefresh, true); err != nil {
			return nil, err
		}
		carrier = plan
	}
	return carrier, nil
}

func (p *runtimeOwner) bindProvisioningEffect(command planCommand, plan binding.ProvisioningPlanV1, effect *effectRequest) error {
	required, _ := plan.AugmentationScopeRequired.Value()
	if required && (effect.materialization == nil || !effect.materialization.augmentation) {
		return invalidCommand()
	}
	component := p.target.components.Provisioner
	if command.refresh {
		return bindInventoryRefresh(component, plan, effect)
	}
	if declared(plan.Preparation) {
		preparer, ok := component.(backend.PreparingProvisioner)
		if !ok || !componentPresent(preparer) {
			return invalidCommand()
		}
		predecessor := command.plan.plan.Context().Snapshot
		if effect.base != nil && !sameCarrier(predecessor, *effect.base) {
			return provider.ErrStaleBaseSnapshot
		}
		effect.base = &predecessor
		effect.preparation = &provisioningPreparation{original: command.plan.plan, component: preparer}
		return nil
	}
	effect.validate = func(ctx context.Context) ([]diagnostic.Diagnostic, error) { return component.Validate(ctx, plan) }
	effect.apply = func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
		return component.Apply(ctx, plan, snapshot)
	}
	return nil
}

func bindInventoryRefresh(component backend.Provisioner, plan binding.ProvisioningPlanV1, effect *effectRequest) error {
	reporter, ok := component.(backend.InventoryReporter)
	if !ok || !componentPresent(reporter) {
		return invalidCommand()
	}
	raw, _ := plan.MaterializationSource.Value()
	var source inventoryRefreshSource
	if json.Unmarshal(raw, &source) != nil || source.Run == "" || source.Target == "" || source.Digest == "" {
		return invalidCommand()
	}
	effect.checkAdmission = source.admitPredecessor
	effect.apply = func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
		return reporter.RefreshInventory(ctx, plan, snapshot)
	}
	return nil
}

func (p *runtimeOwner) submitEffect(ctx context.Context, identity Identity, request effectRequest) (binding.OperationReceiptV1, *runtimecontract.ApplyResult, error) {
	claim, err := p.bindClaim(identity, request.kind, request.key, request.commitment)
	if err != nil {
		return binding.OperationReceiptV1{}, nil, err
	}
	if request.domain != "" {
		claim.domain = request.domain
	}
	candidate, err := p.newClaim(claim, stateRunning)
	if err != nil {
		return binding.OperationReceiptV1{}, nil, err
	}
	record, baseline, replay, err := p.claimEffect(ctx, candidate, &request)
	if err != nil {
		return binding.OperationReceiptV1{}, nil, err
	}
	if replay {
		return record.Receipt(), nil, nil
	}
	outcome := p.executeClaimedEffect(ctx, baseline.Snapshot, record, request)
	p.mutation.Lock()
	defer p.mutation.Unlock()
	defer func() { p.inFlight = false }()
	_, err = p.commit(ctx, baseline, record, outcome)
	if err != nil {
		p.poisoned.Store(true)
		return binding.OperationReceiptV1{}, nil, err
	}
	return record.Receipt(), outcome.applied, nil
}

func (p *runtimeOwner) executeClaimedEffect(ctx context.Context, baseline binding.RuntimeSnapshotV1, record provider.OperationRecord, request effectRequest) settlement {
	if request.executionBudget > 0 || request.materialization != nil {
		budget := p.supervision.Execution
		if request.executionBudget > 0 {
			budget = min(budget, request.executionBudget)
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, budget)
		defer cancel()
	}
	if request.materialization != nil || request.provisioningProof != nil || request.preparation != nil {
		if err := p.bindEffectOperation(&request, record); err != nil {
			return effectRefusal(stateFailed, "backend-plan-binding-invalid", "The runtime could not bind the plan to the operation before dispatch.")
		}
	}
	if err := p.selectPreparedProvisioning(ctx, &request, baseline); err != nil {
		return effectRefusal(stateFailed, "backend-preparation-invalid", "Backend preparation did not establish a valid bound supported completion.")
	}
	if err := p.prepareMaterializationAugmentation(ctx, request, baseline); err != nil {
		return effectRefusal(stateFailed, "backend-augmentation-preparation-invalid", "The runtime refused the augmentation plan before dispatch.")
	}
	outcome := p.executeEffect(ctx, baseline, request)
	outcome.diagnostics = append(request.preparationNotices, outcome.diagnostics...)
	return outcome
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) claimEffect(ctx context.Context, candidate provider.OperationRecord, request *effectRequest) (provider.OperationRecord, provider.SnapshotState, bool, error) {
	p.directory.gate.Lock()
	defer p.directory.gate.Unlock()
	p.mutation.Lock()
	defer p.mutation.Unlock()
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return nil, provider.SnapshotState{}, false, err
	}
	stopped, err := p.directory.effectAdmissionStopped(ctx, p)
	if err != nil {
		return nil, provider.SnapshotState{}, false, err
	}
	options, admissionErr := p.effectClaimOptions(ctx, request, baseline, stopped)
	retained, err := storeCall(ctx, p, func(ctx context.Context) (provider.OperationRecord, error) {
		return p.store.ClaimRecord(ctx, candidate, options)
	})
	if err != nil {
		if admissionErr != nil && errors.Is(err, provider.ErrAdmissionStopped) {
			return nil, provider.SnapshotState{}, false, admissionErr
		}
		return nil, provider.SnapshotState{}, false, err
	}
	replay, err := p.validateEffectClaim(candidate, retained, options, *request)
	if err != nil {
		return nil, provider.SnapshotState{}, false, err
	}
	if !replay {
		id, _ := candidate.Receipt().OperationId.Value()
		if request.key != "" && request.commitment.exact != "" {
			p.retryProof[id] = request.commitment.exact
		}
		p.inFlight = true
		p.directory.reserved = p
	}
	return retained, baseline, replay, nil
}

func (p *runtimeOwner) effectClaimOptions(ctx context.Context, request *effectRequest, baseline provider.SnapshotState,
	stopped bool) (provider.ClaimOptions, error) {
	switch {
	case request.base != nil && !sameWire(*request.base, baseline.Snapshot), request.revision != nil && *request.revision != baseline.Revision:
		return provider.ClaimOptions{NewClaimBlocked: provider.BlockStaleBaseSnapshot}, nil
	case p.inFlight && request.parentOperationID == nil || stopped || !p.directory.permits(p) || baseline.Revision == math.MaxInt64:
		return provider.ClaimOptions{NewClaimBlocked: provider.BlockCurrentState}, nil
	case request.checkAdmission != nil:
		if err := request.checkAdmission(ctx, baseline.Snapshot); err != nil {
			return provider.ClaimOptions{NewClaimBlocked: provider.BlockCurrentState}, err
		}
	}
	if err := prepareEffectObservations(ctx, request); err != nil {
		return provider.ClaimOptions{NewClaimBlocked: provider.BlockCurrentState}, err
	}
	return provider.ClaimOptions{}, nil
}

func prepareEffectObservations(ctx context.Context, request *effectRequest) error {
	if request.prepareObservations == nil {
		return nil
	}
	observations, err := request.prepareObservations(ctx)
	if err != nil {
		return err
	}
	request.observations, request.prepareObservations = observations, nil
	return nil
}

func (p *runtimeOwner) validateEffectClaim(candidate, retained provider.OperationRecord, options provider.ClaimOptions, request effectRequest) (bool, error) {
	if retained == nil {
		p.poisoned.Store(true)
		return false, provider.ErrConflict
	}
	id, _ := candidate.Receipt().OperationId.Value()
	found, _ := retained.Receipt().OperationId.Value()
	if found != id || request.key != "" && !provider.RecordsEqual(retained, candidate) {
		if err := provider.ValidateIdempotencyReplay(retained, candidate, ""); err != nil {
			return false, err
		}
		if request.commitment.exact != p.retryProof[found] {
			return false, provider.ErrIdempotencyConflict
		}
		return true, nil
	}
	if options.NewClaimBlocked != provider.ClaimAllowed || found == "" ||
		!sameWire(retained.AdmissionContext(), candidate.AdmissionContext()) || !provider.RecordsEqual(retained, candidate) {
		p.poisoned.Store(true)
		return false, provider.ErrConflict
	}
	return false, nil
}

func (p *runtimeOwner) executeEffect(ctx context.Context, baseline binding.RuntimeSnapshotV1, request effectRequest) settlement {
	findings, err := p.validateNativeEffect(ctx, request)
	if err != nil {
		refused := effectRefusal(stateFailed, "backend-validation-failed", "The backend refused the operation before dispatch.")
		refused.diagnostics = append(findings, refused.diagnostics...)
		return refused
	}
	snapshot, err := isolatedSnapshot(baseline)
	if err != nil {
		return effectRefusal(stateFailed, "snapshot-copy-failed", "The runtime could not prepare the predecessor.")
	}
	proposal, err := boundedCall(ctx, p, execution.Effect, p.supervision.Execution, func(ctx context.Context) (runtimecontract.ApplyResult, error) {
		return request.apply(ctx, snapshot)
	})
	if err != nil {
		return effectRefusal(stateIndeterminate, "backend-effect-unobservable", "The runtime could not establish the backend effect.")
	}
	out := p.admitEffectOutcome(ctx, baseline, request, proposal)
	out.diagnostics = append(findings, out.diagnostics...)
	return out
}

func (p *runtimeOwner) validateNativeEffect(ctx context.Context, request effectRequest) ([]portableDiagnostic, error) {
	if request.validate == nil {
		return nil, nil
	}
	findings, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, request.validate)
	if err != nil {
		return nil, err
	}
	admitted, err := admitBackendFindings(request.plan, findings)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(admitted, func(item portableDiagnostic) bool { return item.Severity == severityError }) {
		return admitted, invalidCommand()
	}
	return admitted, nil
}

func (p *runtimeOwner) admitEffectOutcome(ctx context.Context, baseline binding.RuntimeSnapshotV1, request effectRequest, proposal runtimecontract.ApplyResult) settlement {
	if !request.isInventoryRefresh() {
		if err := p.projectAccountResult(request.plan, baseline, &proposal); err != nil {
			return effectRefusal(stateIndeterminate, backendEffectResultInvalidCode, backendEffectResultInvalidMessage)
		}
	}
	admitted, err := p.admitRuntimeResult(baseline, proposal)
	if err != nil || !request.resultMatches(baseline, admitted) || request.checkPreparedDelivery(baseline, admitted) != nil {
		return effectRefusal(stateIndeterminate, backendEffectResultInvalidCode, backendEffectResultInvalidMessage)
	}
	findings, err := admitBackendFindings(request.plan, admitted.Diagnostics)
	if err != nil {
		return effectRefusal(stateIndeterminate, backendEffectResultInvalidCode, backendEffectResultInvalidMessage)
	}
	if err := p.checkProvisioningReadback(ctx, request, baseline, &admitted); err != nil {
		return effectRefusal(stateIndeterminate, "backend-realization-invalid", "The runtime could not verify the realized values against the admitted plan.")
	}
	if reportErr := p.finishMaterialization(ctx, request, baseline, &admitted); reportErr != nil {
		failed := request.failedMaterialization(baseline, admitted)
		failed.diagnostics = append(findings, failed.diagnostics...)
		return failed
	}
	out := settlement{state: stateSucceeded, applied: &admitted, diagnostics: findings}
	if !admitted.Success {
		if request.isInventoryRefresh() {
			return settlement{state: stateIndeterminate, diagnostics: findings}
		}
		out.state = stateFailed
		return out
	}
	if err := request.sanitizePreparedSnapshot(&admitted); err != nil {
		return effectRefusal(stateIndeterminate, "backend-prepared-snapshot-invalid", "The runtime refused the prepared snapshot.")
	}
	return p.finishSuccessfulEffect(ctx, request, out)
}

func (p *runtimeOwner) finishSuccessfulEffect(ctx context.Context, request effectRequest, out settlement) settlement {
	admitted := *out.applied
	observation, err := p.collectObservations(ctx, admitted.Snapshot, request.observations)
	if err != nil {
		return effectRefusal(stateIndeterminate, "observation-result-invalid", "The observation provider did not complete the admitted request.")
	}
	out.observation = observation
	if request.trial != nil {
		out.trialObservation, err = request.trial(admitted)
		if err != nil {
			return effectRefusal(stateIndeterminate, "trial-observation-invalid", "The runtime refused the trial phase observation.")
		}
	}
	return out
}

func effectRefusal(state, code, message string) settlement {
	return settlement{state: state, diagnostics: []portableDiagnostic{{
		Code: "runtime.control-plane." + code, Domain: runtimeDomain, Address: "/runtime.control-plane", Message: message, Severity: severityError,
	}}}
}
