package control

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	runProgramVersion   = "runtime-run-program/v1"
	runPhaseVersion     = "runtime-run-phase/v1"
	runPhaseStarted     = "started"
	runParticipantPhase = 5
	runPlanPhaseCount   = runParticipantPhase + 1
)

type planProgram struct {
	registered   *registeredPlan
	record       provider.RuntimeDecision
	digest       string
	participants []runParticipant
	previews     map[PlanPhase]string
}

type runPhaseRow struct {
	SchemaVersion string   `json:"schema_version"`
	RunScope      string   `json:"run_scope"`
	ExecutionID   string   `json:"execution_id"`
	Phase         int      `json:"phase"`
	State         string   `json:"state"`
	OperationIDs  []string `json:"operation_ids"`
}

type runPhaseJournal struct {
	started  [runPlanPhaseCount]bool
	terminal map[int]runPhaseRow
}

func (p *runtimeOwner) bindPlanProgram(ctx context.Context, identity Identity, plan planning.ExecutionPlan, id string) (planProgram, error) {
	if !validReference(id) {
		return planProgram{}, invalidCommand()
	}
	registered, err := p.RegisterPlannerProducedPlan(ctx, plan)
	if err != nil {
		return planProgram{}, err
	}
	owned, ok := registered.(*registeredPlan)
	if !ok {
		return planProgram{}, invalidCommand()
	}
	view := plan.Model().View()
	participants, err := runParticipants(view.ParticipantResources)
	if err != nil {
		return planProgram{}, err
	}
	if view.HasTimeModel && !componentPresent(p.target.components.Time) ||
		len(participants) != 0 && !componentPresent(p.target.components.Participant) {
		return planProgram{}, fault.New(fault.Conflict, "runtime-run-plan-needs-shared-initialization", nil)
	}
	for _, resource := range view.ParticipantResources {
		if resource.Kind == "participant-execution-binding" {
			return planProgram{}, fault.New(fault.Conflict, "runtime-run-participant-execution-unavailable", nil)
		}
	}
	if _, workflowErr := p.workflowProgram(plan.Orchestration()); workflowErr != nil {
		return planProgram{}, workflowErr
	}
	if policyErr := p.checkRunPhasePolicies(plan); policyErr != nil {
		return planProgram{}, policyErr
	}
	commitment, err := p.runPlanCommitment(plan)
	if err != nil {
		return planProgram{}, err
	}
	document := map[string]any{
		keySchemaVersion: runProgramVersion, "run_scope": p.scope, "execution_id": id, "plan_digest": commitment,
		"actor_id": identity.ActorRef(), keyAuthorizationScope: identityScopes(identity),
	}
	if gates := runParticipantGates(participants); len(gates) != 0 {
		document["gated_participants"] = gates
	}
	record, err := runtimeDecisionFrom(document)
	return planProgram{registered: owned, record: record, digest: commitment, participants: participants}, err
}

func (p *runtimeOwner) checkRunPhasePolicies(plan planning.ExecutionPlan) error {
	for _, phase := range []PlanPhase{Provisioning, Evaluation, Orchestration} {
		if _, err := p.planExecutionBudget(phaseDocument(plan, phase)); err != nil {
			return err
		}
	}
	return nil
}

func (p *runtimeOwner) runPlanCommitment(plan planning.ExecutionPlan) (string, error) {
	baseline := plan.Context().Snapshot
	projections := make(map[string]string, 3)
	for _, phase := range []PlanPhase{Provisioning, Evaluation, Orchestration} {
		projected, commitmentErr := p.requestCommitment(string(phase), phaseDocument(plan, phase), &baseline)
		if commitmentErr != nil || projected.exact != "" {
			return "", invalidCommand()
		}
		projections[string(phase)] = projected.valueFree
	}
	return commitmentOf(map[string]any{
		keyModel: plan.Model().Document(), "phases": projections, "observation_owner": plan.ObservationOwner(),
	})
}

//nolint:ireturn // Runtime decisions use the provider-owned sealed interface.
func runtimeDecisionFrom(document any) (provider.RuntimeDecision, error) {
	body, err := json.Marshal(document)
	if err != nil {
		return nil, err
	}
	return provider.DecodeRuntimeDecision(body)
}

func (p *runtimeOwner) claimRuntimeDecision(ctx context.Context, decision provider.RuntimeDecision) error {
	_, err := storeCall(ctx, p, func(ctx context.Context) (bool, error) {
		return p.store.ClaimRuntimeDecision(ctx, decision)
	})
	return err
}

func (p *runtimeOwner) advancePlan(ctx context.Context, identity Identity, plan planning.ExecutionPlan, executionID string) (RunProgress, error) {
	if err := p.authorize(ctx, identity, "advance_run"); err != nil {
		return RunProgress{}, err
	}
	program, err := p.bindPlanProgram(ctx, identity, plan, executionID)
	if err != nil {
		return RunProgress{}, err
	}
	p.runProgram.Lock()
	defer p.runProgram.Unlock()
	decisions, err := storeCall(ctx, p, p.store.LoadRuntimeDecisions)
	if err != nil {
		return RunProgress{}, err
	}
	phases, err := p.retainedRunPhases(ctx, &program, plan, executionID, decisions)
	if err != nil {
		return RunProgress{}, err
	}
	for phase := range runPlanPhaseCount {
		if terminal, exists := phases[phase]; exists {
			if terminal.State != stateSucceeded {
				return runProgress(terminal), nil
			}
			continue
		}
		return p.advancePlanPhase(ctx, identity, program, runPhaseRow{
			SchemaVersion: runPhaseVersion, RunScope: p.scope, ExecutionID: executionID, Phase: phase,
			State: runPhaseStarted, OperationIDs: []string{},
		})
	}
	return RunProgress{ExecutionID: executionID, RunScope: p.scope, Phase: runPlanPhaseCount, State: stateSucceeded}, nil
}

func (p *runtimeOwner) retainedRunPhases(ctx context.Context, program *planProgram, plan planning.ExecutionPlan, executionID string,
	decisions []provider.RuntimeDecision) (map[int]runPhaseRow, error) {
	phases, claimed, err := p.readRunPhaseJournal(program, executionID, decisions)
	if err != nil {
		return nil, err
	}
	if claimed {
		return phases, nil
	}
	p.mutation.Lock()
	defer p.mutation.Unlock()
	snapshot, err := p.loadSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	if p.inFlight || !sameWire(snapshot.Snapshot, plan.Context().Snapshot) {
		return nil, provider.ErrStaleBaseSnapshot
	}
	program.previews, err = p.previewRunAugmentation(ctx, *program, snapshot.Snapshot)
	if err != nil {
		return nil, err
	}
	record, err := runDecisionWithPreviews(program.record, program.previews)
	if err != nil {
		return nil, err
	}
	return phases, p.claimRuntimeDecision(ctx, record)
}

func (p *runtimeOwner) readRunPhaseJournal(program *planProgram, executionID string,
	decisions []provider.RuntimeDecision) (map[int]runPhaseRow, bool, error) {
	claimed := false
	journal := runPhaseJournal{terminal: make(map[int]runPhaseRow, runPlanPhaseCount)}
	for _, decision := range decisions {
		if decision == nil {
			return nil, false, provider.ErrConflict
		}
		if decision.ID() == program.record.ID() {
			if claimed {
				return nil, false, provider.ErrConflict
			}
			var err error
			program.previews, err = readRunAugmentationPreviews(program.record, decision)
			if err != nil {
				return nil, false, err
			}
			claimed = true
			continue
		}
		if !journal.admit(p.scope, executionID, decision) {
			return nil, false, provider.ErrConflict
		}
	}
	if !journal.valid(claimed) {
		return nil, false, provider.ErrConflict
	}
	return journal.terminal, claimed, nil
}

func (journal *runPhaseJournal) admit(scope, executionID string, decision provider.RuntimeDecision) bool {
	if decision.SchemaVersion() != runPhaseVersion {
		return true
	}
	var row runPhaseRow
	if json.Unmarshal(decision.JSON(), &row) != nil {
		return false
	}
	return row.RunScope != scope || row.ExecutionID != executionID || journal.add(row)
}

func (journal *runPhaseJournal) add(row runPhaseRow) bool {
	if row.Phase < 0 || row.Phase >= len(journal.started) {
		return false
	}
	if row.State == runPhaseStarted {
		if journal.started[row.Phase] || len(row.OperationIDs) != 0 {
			return false
		}
		journal.started[row.Phase] = true
		return true
	}
	if _, duplicate := journal.terminal[row.Phase]; duplicate {
		return false
	}
	journal.terminal[row.Phase] = row
	return true
}

func (journal *runPhaseJournal) valid(claimed bool) bool {
	canAdvance := claimed
	for phase, hasStart := range journal.started {
		terminal, hasTerminal := journal.terminal[phase]
		if hasStart && !canAdvance || hasTerminal && !hasStart {
			return false
		}
		canAdvance = hasTerminal && terminal.State == stateSucceeded
	}
	return true
}

func (p *runtimeOwner) advancePlanPhase(ctx context.Context, identity Identity, program planProgram, row runPhaseRow) (RunProgress, error) {
	started, err := runtimeDecisionFrom(row)
	if err != nil {
		return RunProgress{}, err
	}
	if claimErr := p.claimRunPhaseDecision(ctx, started); claimErr != nil {
		return RunProgress{}, claimErr
	}
	phase := map[int]PlanPhase{0: Provisioning, 3: Evaluation, 4: Orchestration}[row.Phase]
	switch {
	case phase != "":
		row, err = p.advanceEffectPhase(ctx, identity, program, row, phase)
	case row.Phase == 1:
		row, err = p.advanceTimePhase(ctx, identity, program, row)
	case row.Phase == runParticipantPhase:
		row, err = p.startRunParticipants(ctx, identity, program, row)
	default:
		row.State = stateSucceeded
	}
	if err != nil {
		return RunProgress{}, err
	}
	if row.State == statePending || row.State == stateIndeterminate {
		return runProgress(row), nil
	}
	terminal, err := runtimeDecisionFrom(row)
	if err != nil {
		return RunProgress{}, err
	}
	if err := p.claimRunPhaseDecision(context.WithoutCancel(ctx), terminal); err != nil {
		return RunProgress{}, err
	}
	if row.State == stateSucceeded {
		row.Phase++
		row.State = stateProgress
	}
	return runProgress(row), nil
}

func (p *runtimeOwner) claimRunPhaseDecision(ctx context.Context, decision provider.RuntimeDecision) error {
	p.mutation.Lock()
	defer p.mutation.Unlock()
	return p.claimRuntimeDecision(ctx, decision)
}

func (p *runtimeOwner) advanceEffectPhase(ctx context.Context, identity Identity, program planProgram, row runPhaseRow, phase PlanPhase) (runPhaseRow, error) {
	if err := p.checkRunPreviewBinding(program, phase); err != nil {
		return row, err
	}
	artifact := program.registered
	projected, err := transportObject(phaseDocument(artifact.plan, phase))
	if err != nil {
		return row, err
	}
	reportsProvisioning := phase == Provisioning && projected[materializationSourceField] != nil
	if !phaseHasEffect(projected) && !reportsProvisioning && program.previews[phase] == "" {
		row.State = stateSucceeded
		return row, nil
	}
	key, err := planPhaseKey(program, row.Phase)
	if err != nil {
		return row, err
	}
	command := planCommand{plan: artifact, phase: phase, augmentationPreview: program.previews[phase]}
	receipt, err := p.Submit(ctx, identity, Request{Command: command, IdempotencyKey: key})
	if err != nil {
		return row, err
	}
	return p.readRunPhaseReceipt(ctx, identity, row, receipt)
}

func planPhaseKey(program planProgram, phase int) (string, error) {
	digest, err := commitmentOf([]any{program.record.ID(), phase})
	return "run-phase:" + strings.TrimPrefix(digest, "sha256:"), err
}

func (p *runtimeOwner) readRunPhaseReceipt(ctx context.Context, identity Identity, row runPhaseRow, receipt binding.OperationReceiptV1) (runPhaseRow, error) {
	accepted, _ := receipt.Accepted.Value()
	if !accepted {
		row.State = stateFailed
		return row, nil
	}
	id, _ := receipt.OperationId.Value()
	status, err := p.Operation(context.WithoutCancel(ctx), identity, id)
	if err != nil {
		return row, err
	}
	state, _ := status.State.Value()
	row.State, row.OperationIDs = string(state), append(row.OperationIDs, id)
	if state == stateAccepted || state == stateRunning {
		row.State = statePending
	}
	return row, nil
}

func runProgress(row runPhaseRow) RunProgress {
	return RunProgress{ExecutionID: row.ExecutionID, RunScope: row.RunScope, State: row.State,
		Phase: row.Phase, OperationIDs: row.OperationIDs}
}
