package control

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/experiment"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type trialHost struct {
	owner        *runtimeOwner
	identity     Identity
	actor        experiment.Identity
	services     TrialRuntimeServices
	storeFactory func(context.Context, string) (provider.AtomicStore, error)
}

func (h *trialHost) Authorize(ctx context.Context, actor experiment.Identity, id string) error {
	if err := h.owner.ready(); err != nil {
		return err
	}
	current := experimentIdentity(h.identity)
	if !validReference(id) || actor.ActorID != current.ActorID || h.actor.ActorID != current.ActorID ||
		!slices.Equal(h.actor.AuthorizationScope, current.AuthorizationScope) || !slices.Equal(actor.AuthorizationScope, current.AuthorizationScope) {
		return fault.New(fault.Authorization, "runtime-trial-actor-mismatch", nil)
	}
	work := context.WithValue(ctx, extensionContextKey{}, true)
	return h.owner.authority.Authorize(work, h.identity, "experiment", h.owner.targetRef())
}

func trialInput(input experiment.Trial) (TrialUnitRequest, error) {
	result := TrialUnitRequest{Plan: input.Plan, PlanEntryID: input.PlanEntryID, ExecutionAttemptID: input.ExecutionAttemptID,
		InstantiatedSDLDigest: input.Realization.SnapshotDigest, ProvisioningPlan: input.Realization.ProvisioningPlan,
		OrchestrationPlan: input.Realization.OrchestrationPlan, EvaluationPlan: input.Realization.EvaluationPlan}
	return AdmitTrialUnitRequest(result)
}

func (h *trialHost) Admit(ctx context.Context, input experiment.Trial) (string, error) {
	request, err := trialInput(input)
	if err != nil {
		return "", err
	}
	if !componentPresent(input.Realization.ExecutionPlan) || !input.Realization.ExecutionPlan.Valid() || !h.owner.validTrialTarget(input) {
		return "", invalidCommand()
	}
	if err := h.services.Admit(context.WithValue(ctx, extensionContextKey{}, true), request); err != nil {
		return "", err
	}
	return commitmentOf(map[string]any{
		keyPlanEntryID: request.PlanEntryID, "instantiated_sdl_digest": request.InstantiatedSDLDigest,
		"target": h.owner.targetRef(), runProgramKind: input.RunID, attemptKind: request.ExecutionAttemptID,
	})
}

func (p *runtimeOwner) validTrialTarget(input experiment.Trial) bool {
	plan := input.Realization.ExecutionPlan
	manifest, err := admission.NormalizeBackendManifest(p.validator, plan.Manifest())
	context := plan.Context().Scope
	return err == nil && sameWire(manifest, p.target.manifest) &&
		context != nil && context.RunID != nil && *context.RunID == input.RunID
}

func (h *trialHost) mountedRun(ctx context.Context, input experiment.Trial) (*runtimeOwner, error) {
	root := h.owner
	scope := "run:" + input.RunID
	root.directory.gate.Lock()
	child := root.directory.mounts[scope]
	root.directory.gate.Unlock()
	if child != nil {
		return child, nil
	}
	if !validReference(input.RunID) {
		return nil, provider.ErrConflict
	}
	store, err := storeCall(ctx, root, func(ctx context.Context) (provider.AtomicStore, error) {
		return h.storeFactory(context.WithValue(ctx, extensionContextKey{}, true), input.RunID)
	})
	if err != nil || !componentPresent(store) {
		return nil, invalidCommand()
	}
	options := Options{RunScope: scope, Store: store, Profile: root.operatingProfile, Evidence: root.evidence,
		RequiredOperationGuarantees: slices.Clone(root.guarantees), Authority: root.authority, Clock: root.clock, Supervision: root.supervision}
	if root.operatingProfile == profile.P1 {
		leases, ok := store.(provider.LeaseProvider)
		if !ok || !componentPresent(leases) {
			return nil, fault.New(fault.Conflict, "runtime-trial-store-needs-lease", nil)
		}
		options.Lease, err = storeCall(ctx, root, func(ctx context.Context) (provider.OwnerLease, error) {
			return leases.Acquire(ctx, root.targetRef())
		})
		if err != nil || !componentPresent(options.Lease) {
			return nil, fault.New(fault.Conflict, "runtime-trial-store-needs-lease", nil)
		}
	}
	child, err = root.mountScopedRun(ctx, options)
	if err != nil && componentPresent(options.Lease) {
		_ = options.Lease.Close()
	}
	return child, err
}

func (h *trialHost) Advance(ctx context.Context, input experiment.Trial) (experiment.Phase, error) {
	child, err := h.mountedRun(ctx, input)
	if err != nil {
		return experiment.Phase{}, err
	}
	progress, err := child.advancePlan(ctx, h.identity, input.Realization.ExecutionPlan, input.ExecutionAttemptID)
	return experiment.Phase{State: progress.State}, err
}

func (h *trialHost) Observe(ctx context.Context, input experiment.Trial) (experiment.Observation, error) {
	request, err := trialInput(input)
	if err != nil {
		return experiment.Observation{}, err
	}
	child, err := h.mountedRun(ctx, input)
	if err != nil {
		return experiment.Observation{}, err
	}
	snapshot, err := child.loadSnapshot(ctx)
	if err != nil {
		return experiment.Observation{}, err
	}
	result, err := boundedCall(ctx, child, execution.Control, child.supervision.Observation, func(ctx context.Context) (TrialExecutionObservation, error) {
		return h.services.Observe(ctx, request, snapshot.Snapshot)
	})
	if err != nil {
		return experiment.Observation{}, err
	}
	return experiment.Observation{Kind: executionPhase, State: result.State, Ceased: result.Ceased, EffectsAbsent: result.EffectsAbsent,
		Evidence: result.Evidence, Snapshot: snapshot.Snapshot}, nil
}

func (h *trialHost) Verify(ctx context.Context, input experiment.Trial, observation experiment.Observation) error {
	request, err := trialInput(input)
	if err != nil {
		return err
	}
	value := trialServiceObservation(observation)
	if value == nil {
		return invalidJournalRecord()
	}
	return h.services.Verify(context.WithValue(ctx, extensionContextKey{}, true), request, value)
}

//nolint:ireturn // The trial host accepts the sealed set of observation types.
func trialServiceObservation(observation experiment.Observation) TrialObservation {
	switch observation.Kind {
	case configurationPhase:
		return TrialConfigurationObservation{observation.Configurations, observation.Evidence}
	case executionPhase:
		return TrialExecutionObservation{observation.State, observation.Ceased, observation.EffectsAbsent, observation.Evidence}
	case capturePhase:
		return TrialCaptureObservation{observation.Complete, observation.Evidence}
	case cleanupPhase:
		if observation.CleanupReceipt == nil {
			return nil
		}
		return TrialCleanupObservation{*observation.CleanupReceipt, observation.Evidence, observation.IdempotentEffects, observation.VerifiedCompensations}
	case retryPhase:
		return TrialRetryObservation{observation.Reusable, observation.ObligationResults, observation.VerifiedCompensations, observation.Evidence}
	default:
		return nil
	}
}

func (h *trialHost) Retire(ctx context.Context, input experiment.Trial) error {
	return h.owner.retireScopedRun(ctx, "run:"+input.RunID)
}

func (h *trialHost) IsRetired(_ context.Context, input experiment.Trial) (bool, error) {
	directory := h.owner.directory
	directory.gate.Lock()
	defer directory.gate.Unlock()
	return directory.retired["run:"+input.RunID] != "", nil
}

func (h *trialHost) Records(ctx context.Context, input experiment.Trial) (experiment.RecordSource, error) {
	child, err := h.mountedRun(ctx, input)
	if err != nil {
		return experiment.RecordSource{}, err
	}
	operations, err := storeCall(ctx, child, child.store.LoadRecords)
	if err != nil {
		return experiment.RecordSource{}, err
	}
	decisions, err := storeCall(ctx, child, child.store.LoadRuntimeDecisions)
	if err != nil {
		return experiment.RecordSource{}, err
	}
	starts, err := storeCall(ctx, h.owner, h.owner.store.LoadRuntimeDecisions)
	if err != nil {
		return experiment.RecordSource{}, err
	}
	original, err := originalTrialAttempts(input.RunID, starts)
	if err != nil {
		return experiment.RecordSource{}, err
	}
	return child.retainedTrialSources(h.actor, input.RunID, operations, decisions, original...)
}

func (p *runtimeOwner) retainedTrialSources(actor experiment.Identity, run string, operations map[string]provider.OperationRecord,
	decisions []provider.RuntimeDecision, original ...string) (experiment.RecordSource, error) {
	source := experiment.RecordSource{RunID: run, OperationStates: map[string]string{}, OperationRefs: map[string][]string{}, OperationStatuses: map[string]binding.OperationStatusV1{}, PhaseStates: map[string]string{}}
	attempts, err := retainedTrialAttempts(p.scope, decisions)
	if err != nil {
		return experiment.RecordSource{}, err
	}
	phases, err := originalTrialPhases(original)
	if err != nil {
		return experiment.RecordSource{}, err
	}
	for id, record := range operations {
		if record == nil {
			return experiment.RecordSource{}, invalidJournalRecord()
		}
		binding := record.AdmissionContext()
		if binding.TargetScope != p.targetRef() || binding.RunScope != p.scope || binding.ActorID != actor.ActorID ||
			!slices.Equal(binding.AuthorizationScope, actor.AuthorizationScope) {
			continue
		}
		data := provider.OperationData(record)
		attempt, err := originalTrialRecordAttempt(id, attempts[id], phases[data.IdempotencyKey], data)
		if err != nil {
			return experiment.RecordSource{}, err
		}
		if attempt == "" {
			continue
		}
		source.OperationRefs[attempt] = append(source.OperationRefs[attempt], id)
		source.OperationReceipts = append(source.OperationReceipts, data.Receipt)
		state, _ := data.Status.State.Value()
		source.OperationStates[id] = string(state)
		source.OperationStatuses[id] = data.Status
		if err = sourceTrialPhase(&source, attempt, data, string(state)); err != nil {
			return experiment.RecordSource{}, err
		}
	}
	for _, refs := range source.OperationRefs {
		slices.Sort(refs)
	}
	slices.SortFunc(source.OperationReceipts, func(a, b binding.OperationReceiptV1) int {
		left, _ := a.OperationId.Value()
		right, _ := b.OperationId.Value()
		return strings.Compare(left, right)
	})
	return source, nil
}

func trialRecordAttempt(id, retainedAttempt string, data provider.OperationRecordData) (string, error) {
	receiptID, _ := data.Receipt.OperationId.Value()
	if receiptID != id {
		return "", invalidJournalRecord()
	}
	if len(data.TrialObservation) == 0 {
		return retainedAttempt, nil
	}
	row, err := decodeTrialPhase(data.TrialObservation)
	if err != nil || retainedAttempt != "" && retainedAttempt != row.Attempt {
		return "", invalidJournalRecord()
	}
	return row.Attempt, nil
}

func retainedTrialAttempts(scope string, decisions []provider.RuntimeDecision) (map[string]string, error) {
	attempts := make(map[string]string)
	for _, decision := range decisions {
		if decision == nil {
			return nil, invalidJournalRecord()
		}
		if decision.SchemaVersion() != runPhaseVersion {
			continue
		}
		var phase runPhaseRow
		if json.Unmarshal(decision.JSON(), &phase) != nil || phase.RunScope != scope {
			return nil, invalidJournalRecord()
		}
		for _, id := range phase.OperationIDs {
			if prior, found := attempts[id]; found && prior != phase.ExecutionID {
				return nil, invalidJournalRecord()
			}
			attempts[id] = phase.ExecutionID
		}
	}
	return attempts, nil
}

func sourceTrialPhase(source *experiment.RecordSource, attempt string, data provider.OperationRecordData, state string) error {
	for kind, phase := range map[string]string{configurationPhase: "0", capturePhase: "1", retryPhase: "4"} {
		key, keyErr := trialPhaseKey(attempt, kind)
		if keyErr != nil {
			return keyErr
		}
		if data.IdempotencyKey != key {
			continue
		}
		phaseState := state
		if state == stateAccepted || state == stateRunning {
			phaseState = statePending
		}
		source.PhaseStates[attempt+":"+phase] = phaseState
	}
	return nil
}

const configurationPhase = "configuration"
const capturePhase = "capture"

func originalTrialAttempts(run string, records []provider.RuntimeDecision) ([]string, error) {
	attempts := []string{}
	for _, record := range records {
		if record == nil {
			return nil, invalidJournalRecord()
		}
		if record.SchemaVersion() != trialAttemptDecisionVersion {
			continue
		}
		decoded, err := experiment.DecodeDecision(record.JSON())
		if err != nil || decoded.ID() != record.ID() {
			return nil, invalidJournalRecord()
		}
		var row trialRetirementDecision
		if json.Unmarshal(decoded.JSON(), &row) != nil {
			return nil, invalidJournalRecord()
		}
		if row.Run == run {
			attempts = append(attempts, row.Attempt)
		}
	}
	return attempts, nil
}

func originalTrialPhases(attempts []string) (map[string]string, error) {
	phases := map[string]string{}
	for _, attempt := range attempts {
		for _, kind := range []string{configurationPhase, capturePhase, cleanupPhase, retryPhase, failureStop} {
			key, err := trialPhaseKey(attempt, kind)
			if err != nil {
				return nil, err
			}
			phases[key] = attempt
		}
	}
	return phases, nil
}

func originalTrialPhaseAttempt(retained, original string) (string, error) {
	if original == "" {
		return retained, nil
	}
	if retained != "" && retained != original {
		return "", invalidJournalRecord()
	}
	return original, nil
}

func originalTrialRecordAttempt(id, retained, original string, data provider.OperationRecordData) (string, error) {
	attempt, err := originalTrialPhaseAttempt(retained, original)
	if err != nil {
		return "", err
	}
	return trialRecordAttempt(id, attempt, data)
}

const trialAttemptDecisionVersion = "runtime-trial-attempt/v1"
