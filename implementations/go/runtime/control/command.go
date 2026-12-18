package control

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
)

type registeredPlan struct {
	owner   *runtimeOwner
	plan    planning.ExecutionPlan
	digests map[PlanPhase]string
}

func (*registeredPlan) registeredPlan() {
	// Seal registered plan handles to this package.
}

func (plan *registeredPlan) Digest(phase PlanPhase) (string, error) {
	if value, ok := plan.digests[phase]; ok {
		return value, nil
	}
	return "", invalidCommand()
}

type planCommand struct {
	plan                *registeredPlan
	phase               PlanPhase
	refresh             bool
	augmentationPreview string
}

func (planCommand) operationCommand() {
	// Mark a registered plan phase as a runtime-owned command.
}

type participantCommand struct {
	input ParticipantCommandInput
}

func (participantCommand) operationCommand() {
	// Mark a participant lifecycle request as a runtime-owned command.
}

type governedParticipantActionCommand struct {
	action   runtimecontract.ParticipantActionRequest
	evidence CrossingEvidence
}

func (governedParticipantActionCommand) operationCommand() {
	// Mark an admitted participant action as a runtime-owned command.
}

type workflowCancellationCommand struct {
	address, invocation, reason string
}

func (workflowCancellationCommand) operationCommand() {
	// Mark a workflow cancellation as a runtime-owned command.
}

func invalidCommand() error { return fault.New(fault.InvalidInput, "runtime-command-invalid", nil) }

// PlanCommand selects a phase of a planner-issued plan registered by its owner.
//
//nolint:ireturn // The approved runtime API exposes this interface.
func PlanCommand(plan RegisteredPlan, phase PlanPhase, inventoryRefresh bool) (Command, error) {
	registered, valid := plan.(*registeredPlan)
	if !valid || registered == nil || inventoryRefresh && phase != Provisioning {
		return nil, invalidCommand()
	}
	if _, err := registered.Digest(phase); err != nil {
		return nil, err
	}
	return planCommand{plan: registered, phase: phase, refresh: inventoryRefresh}, nil
}

// ParticipantCommand retains exactly one admitted participant command.
//
//nolint:ireturn // The approved runtime API exposes this interface.
func ParticipantCommand(input ParticipantCommandInput) (Command, error) {
	count := 0
	for _, present := range []bool{
		componentPresent(input.Action), input.Initialize != nil, input.Reset != nil,
		input.Restart != nil, input.Terminate != nil, input.ExecutionControl != nil,
	} {
		if present {
			count++
		}
	}
	if count != 1 || input.ExecutionControl == nil && !address.Valid(participantAddress(input)) {
		return nil, invalidCommand()
	}
	if input.ExecutionControl != nil {
		control, err := checkedExecutionControl(*input.ExecutionControl)
		if err != nil {
			return nil, err
		}
		input.ExecutionControl = &control
	}
	detachParticipantOptions(&input)
	return participantCommand{input: input}, nil
}

// GovernedParticipantActionCommand binds an admitted action to crossing evidence.
//
//nolint:ireturn // The approved runtime API exposes this interface.
func GovernedParticipantActionCommand(action runtimecontract.ParticipantActionRequest, evidence CrossingEvidence) (Command, error) {
	if _, err := runtimecontract.ParticipantActionInputFor(action); err != nil ||
		!validReference(evidence.AudienceScopeRef) || !validReference(evidence.AuthorizationScope) {
		return nil, invalidCommand()
	}
	evidence.ProvenanceRefs = slices.Clone(evidence.ProvenanceRefs)
	evidence.EvidenceRefs = slices.Clone(evidence.EvidenceRefs)
	evidence.RequiredEvidenceRefs = slices.Clone(evidence.RequiredEvidenceRefs)
	evidence.ObjectMarkingRefs = slices.Clone(evidence.ObjectMarkingRefs)
	evidence.LossAndLimitations = slices.Clone(evidence.LossAndLimitations)
	return governedParticipantActionCommand{action: action, evidence: evidence}, nil
}

// WorkflowCancellationCommand binds the published request to its workflow.
//
//nolint:ireturn // The approved runtime API exposes this interface.
func WorkflowCancellationCommand(workflowAddress string, input binding.WorkflowCancellationRequestV1) (Command, error) {
	owner, err := contractOwner()
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(input)
	if err != nil || !validReference(workflowAddress) || owner.CheckPortable("workflow-cancellation-request-v1", raw, snapshotLimits()) != nil {
		return nil, invalidCommand()
	}
	command := workflowCancellationCommand{address: workflowAddress, reason: "cancelled by operator"}
	if reason, specified := input.Reason.Value(); specified {
		if len(reason) > 4096 {
			return nil, invalidCommand()
		}
		command.reason = reason
	}
	if invocation, specified := input.RunId.Value(); specified && !input.RunId.Null() {
		if json.Unmarshal(invocation, &command.invocation) != nil || !validReference(command.invocation) {
			return nil, invalidCommand()
		}
	}
	return command, nil
}

func participantAddress(input ParticipantCommandInput) string {
	switch {
	case componentPresent(input.Action):
		action, err := runtimecontract.ParticipantActionInputFor(input.Action)
		if err != nil {
			return ""
		}
		return action.ParticipantAddress
	case input.Initialize != nil:
		return input.Initialize.ParticipantAddress
	case input.Reset != nil:
		return input.Reset.ParticipantAddress
	case input.Restart != nil:
		return input.Restart.ParticipantAddress
	case input.Terminate != nil:
		return input.Terminate.ParticipantAddress
	default:
		return ""
	}
}

func detachParticipantOptions(input *ParticipantCommandInput) {
	if value := input.Initialize; value != nil {
		detached := *value
		if value.EpisodeID != nil {
			detached.EpisodeID = new(*value.EpisodeID)
		}
		input.Initialize = &detached
	}
	if value := input.Reset; value != nil {
		detached := *value
		if value.EpisodeID != nil {
			detached.EpisodeID = new(*value.EpisodeID)
		}
		input.Reset = &detached
	}
	if value := input.Restart; value != nil {
		detached := *value
		if value.EpisodeID != nil {
			detached.EpisodeID = new(*value.EpisodeID)
		}
		input.Restart = &detached
	}
	if input.Terminate != nil {
		input.Terminate = new(*input.Terminate)
	}
}

//nolint:ireturn // The approved registration API returns a sealed plan handle.
func (p *runtimeOwner) RegisterPlannerProducedPlan(ctx context.Context, incoming planning.ExecutionPlan) (RegisteredPlan, error) {
	return valueFree(p.registerPlannerProducedPlan(ctx, incoming))
}

//nolint:ireturn // The approved registration API returns a sealed plan handle.
func (p *runtimeOwner) registerPlannerProducedPlan(ctx context.Context, incoming planning.ExecutionPlan) (RegisteredPlan, error) {
	if ctx == nil || ctx.Value(extensionContextKey{}) != nil {
		return nil, invalidCommand()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := p.readyForRequest(ctx); err != nil {
		return nil, err
	}
	if !planning.IsPlannerProduced(incoming) || !incoming.Valid() || !p.validPlanScope(incoming) {
		return nil, invalidCommand()
	}
	if err := p.verifyPlanningControl(incoming); err != nil {
		return nil, err
	}
	candidate, err := admission.NormalizeBackendManifest(p.validator, incoming.Manifest())
	if err != nil || !sameWire(candidate, p.target.manifest) {
		return nil, invalidCommand()
	}
	if err = p.requireEpisodePlanBinding(incoming.Model()); err != nil {
		return nil, err
	}
	if err = p.requireTemporalDrivers(incoming.Model()); err != nil {
		return nil, err
	}
	digests, err := p.admittedPhaseDigests(incoming)
	if err != nil {
		return nil, err
	}
	if err = p.registerInjectPlan(digests[Orchestration], incoming); err != nil {
		return nil, err
	}
	registered := &registeredPlan{owner: p, plan: incoming, digests: digests}
	if err := p.retainPhaseDocuments(registered); err != nil {
		return nil, err
	}
	return registered, nil
}

func (p *runtimeOwner) admittedPhaseDigests(incoming planning.ExecutionPlan) (map[PlanPhase]string, error) {
	digests := make(map[PlanPhase]string, 3)
	for _, phase := range []PlanPhase{Provisioning, Orchestration, Evaluation} {
		carrier := phaseDocument(incoming, phase)
		body, err := json.Marshal(carrier)
		if err != nil || p.validator.CheckPortable(string(phase)+"-plan-v1", body, snapshotLimits()) != nil {
			return nil, invalidCommand()
		}
		digests[phase], err = commitmentOf(map[string]any{keyDomain: string(phase), keyPlan: carrier})
		if err != nil {
			return nil, err
		}
	}
	return digests, nil
}

func (p *runtimeOwner) registerInjectPlan(digest string, incoming planning.ExecutionPlan) error {
	if !componentPresent(p.inject) {
		return nil
	}
	prior, found := p.injectPlans.LoadOrStore(digest, incoming)
	if !found {
		return nil
	}
	stored, ok := prior.(planning.ExecutionPlan)
	if !ok || !sameWire(stored.Model().Document(), incoming.Model().Document()) {
		return fault.New(fault.Conflict, "runtime-inject-plan-ambiguous", nil)
	}
	return nil
}

func (p *runtimeOwner) validPlanScope(plan planning.ExecutionPlan) bool {
	scope := plan.Context().Scope
	if scope == nil {
		return true
	}
	return (scope.TargetName == nil || *scope.TargetName == p.target.name) &&
		(scope.RunID == nil || "run:"+*scope.RunID == p.scope)
}

func phaseDocument(plan planning.ExecutionPlan, phase PlanPhase) any {
	switch phase {
	case Provisioning:
		return plan.Provisioning()
	case Orchestration:
		return plan.Orchestration()
	case Evaluation:
		return plan.Evaluation()
	default:
		return nil
	}
}

func (p *runtimeOwner) IsPlannerAuthorized(ctx context.Context, input RegisteredPlan, phase PlanPhase) (bool, error) {
	return valueFree(p.isPlannerAuthorized(ctx, input, phase))
}

func (p *runtimeOwner) isPlannerAuthorized(ctx context.Context, input RegisteredPlan, phase PlanPhase) (bool, error) {
	if ctx == nil || ctx.Value(extensionContextKey{}) != nil {
		return false, invalidCommand()
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := p.readyForRequest(ctx); err != nil {
		return false, err
	}
	plan, ok := input.(*registeredPlan)
	if !ok || plan == nil || plan.owner != p || !p.validPlanScope(plan.plan) {
		return false, nil
	}
	_, err := plan.Digest(phase)
	return err == nil, nil
}
