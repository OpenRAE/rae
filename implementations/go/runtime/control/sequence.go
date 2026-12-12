package control

import (
	"context"
	"slices"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const experimentSequenceKind = "experiment"

type liveSequence struct {
	decision provider.RuntimeDecision
	identity Identity
	plan     planning.ExecutionPlan
}

// Dispatchers can admit engine-specific queues without changing the execution port.
type stateQueueValidator interface {
	ValidateStateQueue(queue string) error
}

func (p *runtimeOwner) BindSequence(ctx context.Context, identity Identity, options SequenceOptions) (execution.RuntimeSequenceReference, error) {
	return valueFree(p.bindSequence(ctx, identity, options))
}

func (p *runtimeOwner) bindSequence(ctx context.Context, identity Identity, options SequenceOptions) (execution.RuntimeSequenceReference, error) {
	if err := p.authorize(ctx, identity, "bind_sequence"); err != nil {
		return execution.RuntimeSequenceReference{}, err
	}
	if err := p.validateSequenceWorker(options); err != nil {
		return execution.RuntimeSequenceReference{}, err
	}
	commitment, err := p.sequenceCommitment(ctx, identity, options)
	if err != nil {
		return execution.RuntimeSequenceReference{}, err
	}
	engineID, err := p.runtimeStoreID(ctx)
	if err != nil {
		return execution.RuntimeSequenceReference{}, err
	}
	activity, poll := options.ActivityBudget, options.PollInterval
	if activity == 0 {
		activity = time.Minute
	}
	if poll == 0 {
		poll = time.Second
	}
	reference := execution.RuntimeSequenceReference{
		SchemaVersion: "raes-runtime-sequence/v1", EngineID: engineID, Kind: options.Kind, ExecutionID: options.ExecutionID,
		ScopeID: options.ScopeID, RequestDigest: commitment, WorkerID: options.WorkerID, StateQueue: options.StateQueue,
		ActivityBudget: activity, PollInterval: poll,
	}
	decision, err := provider.NewSequenceDecision(provider.SequenceDecision{
		Reference: reference, ActorID: identity.ActorRef(), AuthorizationScope: identityScopes(identity),
	})
	if err != nil {
		return execution.RuntimeSequenceReference{}, err
	}
	if err := p.claimRuntimeDecision(ctx, decision); err != nil {
		return execution.RuntimeSequenceReference{}, err
	}
	p.sequences.LoadOrStore(decision.ID(), liveSequence{decision, identity, options.Plan})
	return reference, nil
}

func (p *runtimeOwner) validateSequenceWorker(options SequenceOptions) error {
	if !validReference(options.WorkerID) || !validReference(options.StateQueue) {
		return invalidCommand()
	}
	if dispatcher, ok := p.distributed.(stateQueueValidator); ok && componentPresent(dispatcher) {
		return dispatcher.ValidateStateQueue(options.StateQueue)
	}
	return nil
}

func (p *runtimeOwner) sequenceCommitment(ctx context.Context, identity Identity, options SequenceOptions) (string, error) {
	switch options.Kind {
	case runProgramKind:
		if options.ScopeID != p.scope {
			return "", invalidCommand()
		}
		program, err := p.bindPlanProgram(ctx, identity, options.Plan, options.ExecutionID)
		return program.digest, err
	case experimentSequenceKind:
		session, err := p.admittedExperiment(ctx, identity, options.ScopeID, "bind_sequence")
		if err != nil {
			return "", err
		}
		return p.experimentSequenceCommitment(ctx, session)
	default:
		return "", invalidCommand()
	}
}

func (p *runtimeOwner) experimentSequenceCommitment(ctx context.Context, session installedExperiment) (string, error) {
	const schema = "runtime-experiment/v1"
	id, err := commitmentOf([]string{schema, session.id})
	if err != nil {
		return "", err
	}
	records, err := storeCall(ctx, p, p.store.LoadRuntimeDecisions)
	if err != nil {
		return "", err
	}
	for _, record := range records {
		if record != nil && record.ID() == id && record.SchemaVersion() == schema {
			canonical, err := canonjson.JCS(record.JSON())
			if err != nil {
				return "", invalidJournalRecord()
			}
			return digest.SHA256(canonical), nil
		}
	}
	return "", invalidJournalRecord()
}

func (p *runtimeOwner) runtimeStoreID(ctx context.Context) (string, error) {
	return storeCall(ctx, p, func(context.Context) (string, error) {
		return provider.RuntimeStoreDigest(p.store.Identity())
	})
}

func (p *runtimeOwner) AdvanceSequence(ctx context.Context, identity Identity, reference execution.RuntimeSequenceReference) (string, error) {
	return valueFree(p.advanceSequence(ctx, identity, reference))
}

func (p *runtimeOwner) advanceSequence(ctx context.Context, identity Identity, reference execution.RuntimeSequenceReference) (string, error) {
	if err := p.authorize(ctx, identity, "advance_sequence"); err != nil {
		return "", err
	}
	refused := fault.New(fault.Authorization, "runtime-sequence-forbidden", nil)
	if identity.ActorRef() != reference.WorkerID || !slices.Contains(identityScopes(identity), backendScope) ||
		!p.sequenceScopeMatches(reference) {
		return "", refused
	}
	engineID, err := p.runtimeStoreID(ctx)
	if err != nil {
		return "", err
	}
	if reference.EngineID != engineID {
		return "", refused
	}
	lookup, err := provider.NewSequenceDecision(provider.SequenceDecision{
		Reference: reference, ActorID: identity.ActorRef(), AuthorizationScope: identityScopes(identity),
	})
	if err != nil {
		return "", refused
	}
	raw, found := p.sequences.Load(lookup.ID())
	binding, valid := raw.(liveSequence)
	if !found || !valid {
		return "", refused
	}
	scope := binding.decision.Sequence()
	if scope.Reference != reference || scope.ActorID != binding.identity.ActorRef() ||
		!slices.Equal(scope.AuthorizationScope, identityScopes(binding.identity)) {
		return "", refused
	}
	limited, cancel := context.WithTimeout(ctx, reference.ActivityBudget)
	defer cancel()
	if reference.Kind == experimentSequenceKind {
		progress, advanceErr := p.AdvanceExperiment(limited, binding.identity, reference.ScopeID)
		return progress.State, advanceErr
	}
	progress, err := p.advancePlan(limited, binding.identity, binding.plan, reference.ExecutionID)
	return progress.State, err
}

func (p *runtimeOwner) sequenceScopeMatches(reference execution.RuntimeSequenceReference) bool {
	switch reference.Kind {
	case runProgramKind:
		return reference.ScopeID == p.scope
	case experimentSequenceKind:
		return p.directory.root == p && validReference(reference.ScopeID)
	default:
		return false
	}
}

func (p *runtimeOwner) hasSequenceWorker(worker string) bool {
	found := false
	p.sequences.Range(func(_, value any) bool {
		binding, valid := value.(liveSequence)
		found = valid && binding.decision.Sequence().Reference.WorkerID == worker
		return !found
	})
	return found
}
