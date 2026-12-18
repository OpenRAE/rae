package control

import (
	"context"
	"reflect"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/trial"
	"github.com/OpenRAE/rae/implementations/go/runtime/experiment"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// TrialOutcomeVerifier checks original worker records through an installed evidence owner.
type TrialOutcomeVerifier interface {
	VerifyOutcome(ctx context.Context, request TrialUnitRequest, outcome binding.TrialOutcomeV1) error
}

// AssignedTrialRequest supplies the original inputs and installed worker services.
type AssignedTrialRequest struct {
	Assignment   binding.AssignedTrialV1
	Inputs       trial.RealizationInputs
	Services     TrialRuntimeServices
	StoreFactory func(context.Context, string) (provider.AtomicStore, error)
}

// AssignedTrial owns one worker binding; the host owns transport and final run retirement.
type AssignedTrial interface {
	Assignment() binding.AssignedTrialV1
	Request() TrialUnitRequest
	Advance(ctx context.Context, identity Identity, control *binding.AssignedTrialControlV1) (ExperimentProgress, error)
	Outcome(ctx context.Context, identity Identity) (binding.TrialOutcomeV1, error)
	ExecuteTrial(ctx context.Context, identity Identity, request TrialUnitRequest) (TrialUnitResult, error)
	assignedTrial()
}

type trialOutcomeVerifier struct {
	verifier TrialOutcomeVerifier
}

func (v trialOutcomeVerifier) VerifyOutcome(ctx context.Context, input experiment.Trial, outcome binding.TrialOutcomeV1) error {
	request, err := trialInput(input)
	if err != nil {
		return err
	}
	return v.verifier.VerifyOutcome(context.WithValue(ctx, extensionContextKey{}, true), request, outcome)
}

func (p *runtimeOwner) AssignTrial(ctx context.Context, identity Identity, id, entry, owner string, parallelism int) (binding.AssignedTrialV1, error) {
	session, err := p.admittedExperiment(ctx, identity, id, "assign_trial")
	if err != nil {
		return valueFree(binding.AssignedTrialV1{}, err)
	}
	return valueFree(session.coordinator.Assign(ctx, session.identity, entry, owner, parallelism))
}
func (p *runtimeOwner) IngestTrialOutcome(ctx context.Context, identity Identity, id string, outcome binding.TrialOutcomeV1) (ExperimentProgress, error) {
	session, err := p.admittedExperiment(ctx, identity, id, "ingest_trial_outcome")
	if err != nil {
		return valueFree(ExperimentProgress{}, err)
	}
	progress, err := session.coordinator.Ingest(ctx, session.identity, outcome)
	return valueFree(controlExperimentProgress(progress), err)
}
func (p *runtimeOwner) AssignedTrialControl(ctx context.Context, identity Identity, id, checksum string) (binding.AssignedTrialControlV1, error) {
	session, err := p.admittedExperiment(ctx, identity, id, "assigned_trial_control")
	if err != nil {
		return valueFree(binding.AssignedTrialControlV1{}, err)
	}
	return valueFree(session.coordinator.AssignmentControl(ctx, session.identity, checksum))
}
func (p *runtimeOwner) AdvanceTrial(ctx context.Context, identity Identity, id, entry string) (ExperimentProgress, error) {
	session, err := p.admittedExperiment(ctx, identity, id, "advance_trial")
	if err != nil {
		return valueFree(ExperimentProgress{}, err)
	}
	progress, err := session.coordinator.AdvanceSelected(ctx, session.identity, entry)
	return valueFree(controlExperimentProgress(progress), err)
}
func controlExperimentProgress(p experiment.Progress) ExperimentProgress {
	return ExperimentProgress{p.ExperimentID, p.State, p.PlanEntryID, p.ExecutionAttemptID}
}

func (p *runtimeOwner) ExperimentRecords(ctx context.Context, identity Identity, id string, options experiment.RecordOptions) (experiment.RecordBundle, error) {
	session, err := p.admittedExperiment(ctx, identity, id, "experiment_records")
	if err != nil {
		return valueFree(experiment.RecordBundle{}, err)
	}
	return valueFree(session.coordinator.Records(ctx, session.identity, options))
}

type assignedTrialBinding struct {
	owner    *runtimeOwner
	bound    experiment.AssignedTrial
	services TrialRuntimeServices
}

func (*assignedTrialBinding) assignedTrial() {
	// This marker seals the worker handle to its native owner.
}

func (p *runtimeOwner) BindAssignedTrial(ctx context.Context, identity Identity, request AssignedTrialRequest) (AssignedTrial, error) { //nolint:ireturn // Only the runtime can mint a worker binding.
	return valueFree(p.bindAssignedTrial(ctx, identity, request))
}
func (p *runtimeOwner) bindAssignedTrial(ctx context.Context, identity Identity, request AssignedTrialRequest) (AssignedTrial, error) { //nolint:ireturn // The public API returns the runtime-owned binding.
	if err := p.authorize(ctx, identity, "bind_assigned_trial"); err != nil {
		return nil, err
	}
	if p.directory.root != p || !componentPresent(request.Services) || request.StoreFactory == nil {
		return nil, invalidCommand()
	}
	actor := experimentIdentity(identity)
	p.experimentGate.Lock()
	defer p.experimentGate.Unlock()

	host := &trialHost{owner: p, identity: identity, actor: actor, services: request.Services, storeFactory: request.StoreFactory}
	bound, err := experiment.BindAssigned(ctx, request.Assignment, experiment.Options{Inputs: request.Inputs, Identity: actor, Host: host, Journal: experimentJournal{p}, Calls: experimentCaller{p}, Clock: p.clock, TargetScope: p.targetRef(), AdmissionBudget: p.supervision.Admission, ExecutionBudget: p.supervision.Execution, StoreBudget: p.supervision.Commit})
	if err != nil {
		return nil, err
	}
	checksum, err := commitmentOf(bound.Assignment())
	if err != nil {
		return nil, err
	}
	if prior, found := p.assignedTrials.Load(checksum); found {
		binding, ok := prior.(*assignedTrialBinding)
		services := reflect.ValueOf(request.Services)
		if !ok || !services.Comparable() || request.Services != binding.services {
			return nil, provider.ErrConflict
		}
		return binding, nil
	}
	binding := &assignedTrialBinding{p, bound, request.Services}
	p.assignedTrials.Store(checksum, binding)
	return binding, nil
}

func (b *assignedTrialBinding) Assignment() binding.AssignedTrialV1 { return b.bound.Assignment() }
func (b *assignedTrialBinding) Request() TrialUnitRequest {
	request, _ := trialInput(b.bound.Request())
	return request
}
func (b *assignedTrialBinding) Advance(ctx context.Context, identity Identity, control *binding.AssignedTrialControlV1) (ExperimentProgress, error) {
	if err := b.owner.authorize(ctx, identity, "advance_assigned_trial"); err != nil {
		return valueFree(ExperimentProgress{}, err)
	}
	progress, err := b.bound.Advance(ctx, experimentIdentity(identity), control)
	return valueFree(controlExperimentProgress(progress), err)
}
func (b *assignedTrialBinding) Outcome(ctx context.Context, identity Identity) (binding.TrialOutcomeV1, error) {
	if err := b.owner.authorize(ctx, identity, "read_assigned_trial_outcome"); err != nil {
		return valueFree(binding.TrialOutcomeV1{}, err)
	}
	return valueFree(b.bound.Outcome(ctx, experimentIdentity(identity)))
}
func (b *assignedTrialBinding) ExecuteTrial(ctx context.Context, identity Identity, request TrialUnitRequest) (TrialUnitResult, error) {
	if !sameWire(request, b.Request()) {
		return TrialUnitResult{}, invalidCommand()
	}
	if err := b.owner.authorize(ctx, identity, "execute_assigned_trial"); err != nil {
		return valueFree(TrialUnitResult{}, err)
	}
	result, err := b.bound.ExecuteTrial(ctx, experimentIdentity(identity), b.bound.Request())
	if err != nil || result.CleanupReceipt == nil {
		return valueFree(TrialUnitResult{}, err)
	}
	return TrialUnitResult{OperationReceipts: result.OperationReceipts, ExecutionSnapshot: result.Snapshot, Evidence: result.Evidence, CleanupReceipt: *result.CleanupReceipt, CleanupEvidence: result.CleanupEvidence}, nil
}
