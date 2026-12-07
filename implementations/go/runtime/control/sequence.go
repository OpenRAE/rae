package control

import (
	"context"
	"slices"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type liveSequence struct {
	decision provider.RuntimeDecision
	identity Identity
	plan     planning.ExecutionPlan
}

func (p *runtimeOwner) BindSequence(ctx context.Context, identity Identity, options SequenceOptions) (execution.RuntimeSequenceReference, error) {
	if err := p.authorize(ctx, identity, "bind_sequence"); err != nil {
		return execution.RuntimeSequenceReference{}, err
	}
	if options.Kind != runProgramKind || options.ScopeID != p.scope || !validReference(options.WorkerID) || !validReference(options.StateQueue) {
		return execution.RuntimeSequenceReference{}, invalidCommand()
	}
	program, err := p.bindPlanProgram(ctx, identity, options.Plan, options.ExecutionID)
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
		ScopeID: options.ScopeID, RequestDigest: program.digest, WorkerID: options.WorkerID, StateQueue: options.StateQueue,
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

func (p *runtimeOwner) runtimeStoreID(ctx context.Context) (string, error) {
	return storeCall(ctx, p, func(context.Context) (string, error) {
		return provider.RuntimeStoreDigest(p.store.Identity())
	})
}

func (p *runtimeOwner) AdvanceSequence(ctx context.Context, identity Identity, reference execution.RuntimeSequenceReference) (string, error) {
	if err := p.authorize(ctx, identity, "advance_sequence"); err != nil {
		return "", err
	}
	refused := fault.New(fault.Authorization, "runtime-sequence-forbidden", nil)
	if identity.ActorRef() != reference.WorkerID || !slices.Contains(identityScopes(identity), backendScope) ||
		reference.Kind != runProgramKind || reference.ScopeID != p.scope {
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
	progress, err := p.advancePlan(limited, binding.identity, binding.plan, reference.ExecutionID)
	return progress.State, err
}
