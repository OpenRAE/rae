package control

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// MixedRuntimeServiceFor exposes only the installed mixed coordination owner.
//
//nolint:ireturn // The optional embedding service is an interface.
func MixedRuntimeServiceFor(plane ControlPlane) (MixedRuntimeService, error) {
	owner, ok := plane.(*runtimeOwner)
	if !ok || owner == nil || owner.mixedRuntime == nil {
		return nil, schedulingUnavailable()
	}
	return owner, nil
}

// validMixedPhaseRequest requires a transition for an advance and none for an activation.
func validMixedPhaseRequest(request MixedRuntimeRequest) bool {
	switch request.Action {
	case actionActivate:
		return request.TransitionID == ""
	case actionAdvance:
		return request.TransitionID != ""
	default:
		return false
	}
}

// mixedPhaseAdmission admits the phase request at the claim. An advance also
// needs a quiescent mixed runtime.
func (p *runtimeOwner) mixedPhaseAdmission(installed *mixedRuntimeInstallation, request MixedRuntimeRequest) func(context.Context, binding.RuntimeSnapshotV1) error {
	return func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) error {
		if err := installed.admitPhaseRequest(snapshot, request); err != nil || request.Action != actionAdvance {
			return err
		}
		return p.mixedQuiescent(ctx)
	}
}

func (p *runtimeOwner) ApplyMixedRuntime(ctx context.Context, identity Identity, request MixedRuntimeRequest) (binding.OperationReceiptV1, error) {
	return valueFree(p.applyMixedRuntime(ctx, identity, request))
}

func (p *runtimeOwner) applyMixedRuntime(ctx context.Context, identity Identity, request MixedRuntimeRequest) (binding.OperationReceiptV1, error) {
	if err := p.authorize(ctx, identity, compositionPhaseKind); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	installed := p.mixedRuntime
	if installed == nil {
		return binding.OperationReceiptV1{}, schedulingUnavailable()
	}
	if !validMixedPhaseRequest(request) {
		return binding.OperationReceiptV1{}, invalidCommand()
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	commitment, candidate, err := p.mixedPhaseClaim(identity, request, installed, baseline)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	var invocation *mixedInvocation
	if native := installed.handoffBackend(request.TransitionID); request.Action == actionAdvance && native != nil {
		var done *binding.OperationReceiptV1
		candidate, invocation, done, err = p.admitMixedHandoff(ctx, native, identity, candidate, baseline, commitment.exact)
		if done != nil {
			return *done, err
		}
		if err != nil {
			return binding.OperationReceiptV1{}, err
		}
	}
	effect := effectRequest{kind: compositionPhaseKind, domain: participantDomain, key: request.IdempotencyKey, revision: &baseline.Revision, commitment: commitment, checkAdmission: p.mixedPhaseAdmission(installed, request)}
	retained, baseline, replay, err := p.claimEffect(ctx, candidate, &effect)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if replay {
		return retained.Receipt(), nil
	}
	defer func() { p.mutation.Lock(); p.inFlight = false; p.mutation.Unlock() }()
	return p.runMixedPhase(ctx, installed, request, baseline, retained, invocation)
}

// mixedPhaseClaim binds the phase request to its claim and pins the decision
// and result history heads of the composition run.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) mixedPhaseClaim(identity Identity, request MixedRuntimeRequest, installed *mixedRuntimeInstallation, baseline provider.SnapshotState) (requestCommitment, provider.OperationRecord, error) {
	commitment, err := p.requestCommitment(compositionPhaseKind, map[string]any{"action": request.Action, "transition_id": request.TransitionID, keyPlan: installed.plan, "entry_id": installed.entryID, keyProfileDigest: installed.document[keyProfileDigest]}, nil)
	if err != nil {
		return requestCommitment{}, nil, err
	}
	claim, err := p.bindClaim(identity, compositionPhaseKind, request.IdempotencyKey, commitment)
	if err != nil {
		return requestCommitment{}, nil, err
	}
	claim.domain = participantDomain
	candidate, err := p.newClaim(claim, stateRunning)
	if err != nil {
		return requestCommitment{}, nil, err
	}
	head, err := provider.HistoryHead(baseline.Snapshot, "mixed_composition_history", installed.runID)
	if err != nil {
		return requestCommitment{}, nil, err
	}
	data := provider.OperationData(candidate)
	data.DecisionHistoryHeads = map[string]*string{mixedHistoryKey(installed): head}
	data.ResultHistoryHeads = map[string]*string{mixedHistoryKey(installed): head}
	candidate, err = provider.NewOperationRecord(data)
	if err != nil {
		return requestCommitment{}, nil, err
	}
	return commitment, candidate, nil
}

// admitMixedHandoff admits the backend invocation of a handoff transition and
// consumes its grant in the candidate. It returns done when the request ends
// before the claim: a replay returns the original receipt without new backend
// admission, and a refused admission returns its audited refusal.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) admitMixedHandoff(ctx context.Context, native *mixedRuntimeBackend, identity Identity, candidate provider.OperationRecord, baseline provider.SnapshotState, exact string) (provider.OperationRecord, *mixedInvocation, *binding.OperationReceiptV1, error) {
	prior, err := p.providerReplay(ctx, candidate, exact)
	if err != nil {
		return nil, nil, nil, err
	}
	if prior != nil {
		receipt := prior.Receipt()
		return nil, nil, &receipt, nil
	}
	invocation, err := p.prepareMixedInvocation(ctx, native, identity, candidate, baseline)
	if err != nil {
		receipt, rejectErr := p.rejectMixedAdmission(ctx, candidate)
		return nil, nil, &receipt, rejectErr
	}
	data := provider.OperationData(candidate)
	ledger := invocation.ledger
	ledger.Consumed = true
	data.Invocation = &ledger
	if candidate, err = provider.NewOperationRecord(data); err != nil {
		return nil, nil, nil, err
	}
	return candidate, invocation, nil, nil
}

// runMixedPhase applies the claimed phase request and commits its settlement.
func (p *runtimeOwner) runMixedPhase(ctx context.Context, installed *mixedRuntimeInstallation, request MixedRuntimeRequest, baseline provider.SnapshotState, retained provider.OperationRecord, invocation *mixedInvocation) (binding.OperationReceiptV1, error) {
	id, _ := retained.Receipt().OperationId.Value()
	var result runtimecontract.ApplyResult
	var err error
	terminal := stateSucceeded
	if request.Action == actionActivate {
		result, err = p.initialMixedComposition(baseline.Snapshot, id)
	} else {
		if invocation != nil {
			invocation.original = retained
		}
		result, terminal, err = p.advanceMixedComposition(ctx, baseline.Snapshot, request.TransitionID, id, invocation)
	}
	outcome := settlement{state: stateIndeterminate}
	if invocation != nil {
		// The terminal cut retains every invocation fact and releases only a
		// fully validated or never dispatched grant.
		current, currentErr := p.currentMixed(ctx, invocation)
		if currentErr != nil {
			return binding.OperationReceiptV1{}, currentErr
		}
		retained, outcome.release = current, invocation.release
	}
	if err == nil {
		var admitted runtimecontract.ApplyResult
		if admitted, err = p.admitRuntimeResult(baseline.Snapshot, result); err == nil {
			var headErr error
			if retained, headErr = recordMixedResult(installed, retained, admitted, terminal, &outcome); headErr != nil {
				return binding.OperationReceiptV1{}, headErr
			}
		}
	}
	p.mutation.Lock()
	_, commitErr := p.commit(ctx, baseline, retained, outcome)
	p.mutation.Unlock()
	if commitErr != nil {
		return binding.OperationReceiptV1{}, commitErr
	}
	return retained.Receipt(), err
}

// recordMixedResult sets the admitted result on the outcome and records the
// result history head of the composition run.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func recordMixedResult(installed *mixedRuntimeInstallation, retained provider.OperationRecord, admitted runtimecontract.ApplyResult, terminal string, outcome *settlement) (provider.OperationRecord, error) {
	outcome.state = terminal
	if terminal != stateSucceeded {
		outcome.diagnostics = []portableDiagnostic{mixedDenial(installed.runID)}
	}
	outcome.applied = &admitted
	after, err := provider.HistoryHead(admitted.Snapshot, "mixed_composition_history", installed.runID)
	if err != nil {
		return nil, err
	}
	data := provider.OperationData(retained)
	data.ResultHistoryHeads = map[string]*string{mixedHistoryKey(installed): after}
	return provider.NewOperationRecord(data)
}

func (installed *mixedRuntimeInstallation) admitPhaseRequest(snapshot binding.RuntimeSnapshotV1, request MixedRuntimeRequest) error {
	states, _ := snapshot.MixedCompositionStates.Value()
	if request.Action == actionActivate {
		if _, exists := states[installed.runID]; exists {
			return provider.ErrAdmissionStopped
		}
		return nil
	}
	state, err := installed.state(snapshot)
	if err != nil {
		return err
	}
	transitions, _ := installed.document["transitions"].(map[string]any)
	transition, _ := transitions[request.TransitionID].(map[string]any)
	if transition == nil || transition["source_phase_id"] != state[keyPhaseID] {
		return provider.ErrAdmissionStopped
	}
	return nil
}

// handoffBackend gives the installed native handoff of one transition.
func (installed *mixedRuntimeInstallation) handoffBackend(transitionID string) *mixedRuntimeBackend {
	for _, native := range installed.backends {
		subject, _ := native.document["subject"].(map[string]any)
		if subject["kind"] == handoffKind && subject["transition_id"] == transitionID {
			return native
		}
	}
	return nil
}

// mixedQuiescent refuses a phase claim while an effect of this run is
// outstanding. The ledger is authoritative across owners of one store. A
// verified absence child releases its parent, as in the reference.
func (p *runtimeOwner) mixedQuiescent(ctx context.Context) error {
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return err
	}
	key := mixedHistoryKey(p.mixedRuntime)
	for _, record := range records {
		if absenceResolved(record, records) {
			continue
		}
		data := provider.OperationData(record)
		state, _ := data.Status.State.Value()
		_, decided := data.DecisionHistoryHeads[key]
		_, resulted := data.ResultHistoryHeads[key]
		outstanding := state == stateAccepted || state == stateRunning || state == stateIndeterminate
		if record.AdmissionContext().RunScope == "run:"+p.mixedRuntime.runID &&
			(data.Invocation != nil && data.Invocation.Reserved || outstanding && (decided || resulted)) {
			return provider.ErrConflict
		}
	}
	return nil
}
