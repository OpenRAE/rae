package control

import (
	"context"
	"slices"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/experiment"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type installedExperiment struct {
	id          string
	identity    experiment.Identity
	coordinator experiment.Coordinator
}

func experimentIdentity(identity Identity) experiment.Identity {
	return experiment.Identity{ActorID: identity.ActorRef(), AuthorizationScope: identityScopes(identity)}
}

func (p *runtimeOwner) AdmitExperiment(ctx context.Context, identity Identity, request ExperimentRequest) (string, error) {
	return valueFree(p.admitExperiment(ctx, identity, request))
}

func (p *runtimeOwner) admitExperiment(ctx context.Context, identity Identity, request ExperimentRequest) (string, error) {
	if err := p.authorize(ctx, identity, "admit_experiment"); err != nil {
		return "", err
	}
	id, _ := request.Inputs.Plan.PlanId.Value()
	if p.directory.root != p || !validReference(id) || !componentPresent(request.Services) || request.StoreFactory == nil {
		return "", invalidCommand()
	}
	actor := experimentIdentity(identity)
	p.experimentGate.Lock()
	defer p.experimentGate.Unlock()
	host := &trialHost{owner: p, identity: identity, actor: actor, services: request.Services, storeFactory: request.StoreFactory}
	options := experiment.Options{
		Inputs: request.Inputs, Identity: actor, Host: host, Journal: experimentJournal{p}, Calls: experimentCaller{p}, Clock: p.clock,
		AdmissionBudget: p.supervision.Admission, ExecutionBudget: p.supervision.Execution, StoreBudget: p.supervision.Commit,
		TargetScope: p.targetRef(),
	}
	if componentPresent(request.OutcomeVerifier) {
		options.OutcomeVerifier = trialOutcomeVerifier{request.OutcomeVerifier}
	}
	if request.Replacement != nil {
		if !componentPresent(request.Replacement.Archive) {
			return "", invalidCommand()
		}
		options.Replacement = &request.Replacement.CompilationRequest
		options.Archive = trialRunArchive{owner: request.Replacement.Archive}
	}
	coordinator, err := experiment.New(ctx, options)
	if err != nil {
		return "", err
	}
	p.experiments.LoadOrStore(id, installedExperiment{id, actor, coordinator})
	return id, nil
}

func (p *runtimeOwner) admittedExperiment(ctx context.Context, identity Identity, id, action string) (installedExperiment, error) {
	if err := p.authorize(ctx, identity, action); err != nil {
		return installedExperiment{}, err
	}
	raw, found := p.experiments.Load(id)
	session, valid := raw.(installedExperiment)
	actor := experimentIdentity(identity)
	if !validReference(id) || !found || !valid || session.id != id || session.identity.ActorID != actor.ActorID ||
		!slices.Equal(session.identity.AuthorizationScope, actor.AuthorizationScope) {
		return installedExperiment{}, fault.New(fault.NotFound, "runtime-experiment-not-found", nil)
	}
	return session, nil
}

func (p *runtimeOwner) AdvanceExperiment(ctx context.Context, identity Identity, id string) (ExperimentProgress, error) {
	return valueFree(p.advanceExperiment(ctx, identity, id))
}

func (p *runtimeOwner) advanceExperiment(ctx context.Context, identity Identity, id string) (ExperimentProgress, error) {
	session, err := p.admittedExperiment(ctx, identity, id, "advance_experiment")
	if err != nil {
		return ExperimentProgress{}, err
	}
	// Serialize new trial attempts against explicit retirement of their run.
	if !p.experimentGate.TryLock() {
		return ExperimentProgress{}, provider.ErrConflict
	}
	defer p.experimentGate.Unlock()
	progress, err := session.coordinator.Advance(ctx, session.identity)
	return ExperimentProgress{progress.ExperimentID, progress.State, progress.PlanEntryID, progress.ExecutionAttemptID}, err
}

func (p *runtimeOwner) CancelExperiment(ctx context.Context, identity Identity, id string) error {
	return valueFreeError(p.cancelExperiment(ctx, identity, id))
}

func (p *runtimeOwner) cancelExperiment(ctx context.Context, identity Identity, id string) error {
	session, err := p.admittedExperiment(ctx, identity, id, "cancel_experiment")
	if err != nil {
		return err
	}
	return session.coordinator.Cancel(ctx, session.identity)
}

func (p *runtimeOwner) ExperimentResults(ctx context.Context, identity Identity, id string) ([]TrialUnitResult, error) {
	return valueFree(p.experimentResults(ctx, identity, id))
}

func (p *runtimeOwner) experimentResults(ctx context.Context, identity Identity, id string) ([]TrialUnitResult, error) {
	session, err := p.admittedExperiment(ctx, identity, id, "experiment_results")
	if err != nil {
		return nil, err
	}
	observations, err := session.coordinator.Results(ctx, session.identity)
	if err != nil {
		return nil, err
	}
	results := make([]TrialUnitResult, 0, len(observations))
	for _, item := range observations {
		if item.CleanupReceipt == nil {
			return nil, invalidJournalRecord()
		}
		results = append(results, TrialUnitResult{OperationReceipts: item.OperationReceipts, ExecutionSnapshot: item.Snapshot,
			Evidence: item.Evidence, CleanupReceipt: *item.CleanupReceipt, CleanupEvidence: item.CleanupEvidence})
	}
	return results, nil
}

type experimentCaller struct{ owner *runtimeOwner }

func (c experimentCaller) Call(ctx context.Context, lane string, budget time.Duration, work func(context.Context) (any, error)) (any, error) {
	if err := c.owner.ready(); err != nil {
		return nil, err
	}
	return c.owner.adapter.Call(ctx, execution.Request{Lane: execution.Lane(lane), Timeout: budget}, work)
}

type trialRunArchive struct{ owner TrialArchiveOwner }

func (a trialRunArchive) BuildRun(ctx context.Context, source experiment.RecordSource) (binding.ExperimentRunV1, error) {
	request, err := trialRequestFromSource(source)
	if err != nil {
		return binding.ExperimentRunV1{}, err
	}
	results, err := trialSourceResults(source)
	if err != nil {
		return binding.ExperimentRunV1{}, err
	}
	return a.owner.BuildRun(context.WithValue(ctx, extensionContextKey{}, true), request, source.Realization, results)
}

func (a trialRunArchive) WriteRun(ctx context.Context, run binding.ExperimentRunV1) error {
	return a.owner.WriteRun(context.WithValue(ctx, extensionContextKey{}, true), run)
}

func (a trialRunArchive) ReadRun(ctx context.Context, id, version string) (binding.ExperimentRunV1, error) {
	return a.owner.ReadRun(context.WithValue(ctx, extensionContextKey{}, true), id, version)
}

func (trialRunArchive) WriteSources(context.Context, experiment.RecordSource) error {
	return fault.New(fault.Conflict, "runtime-trial-source-archive-unavailable", nil)
}

func (trialRunArchive) WriteStudy(context.Context, binding.ExperimentStudyV1) error {
	return fault.New(fault.Conflict, "runtime-trial-study-archive-unavailable", nil)
}

func (trialRunArchive) ReadStudy(context.Context, string, string) (binding.ExperimentStudyV1, error) {
	return binding.ExperimentStudyV1{}, fault.New(fault.NotFound, "runtime-trial-study-archive-unavailable", nil)
}
