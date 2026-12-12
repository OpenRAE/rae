package control

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// schedulingRunDue names the scheduler pass request.
const schedulingRunDue = "run-due"

// SchedulingServiceFor exposes only the installed native scheduling owner.
//
//nolint:ireturn // The optional embedding service is an interface.
func SchedulingServiceFor(plane ControlPlane) (SchedulingService, error) {
	owner, ok := plane.(*runtimeOwner)
	if !ok || owner == nil || owner.scheduling == nil {
		return nil, schedulingUnavailable()
	}
	return owner, nil
}

// admitSchedulingRequest checks the action and clock of the request. A clock
// reset also needs the time reset authority and an installed time runtime.
func (p *runtimeOwner) admitSchedulingRequest(ctx context.Context, identity Identity, request SchedulingRequest) error {
	if !slices.Contains([]string{schedulingInitialize, schedulingRunDue, schedulingResetClock}, request.Action) || request.Action == schedulingResetClock && request.ClockAddress == "" || request.Action != schedulingResetClock && request.ClockAddress != "" {
		return invalidCommand()
	}
	if request.Action != schedulingResetClock {
		return nil
	}
	if err := p.authorize(ctx, identity, "time.reset"); err != nil {
		return err
	}
	if !componentPresent(p.target.components.Time) {
		return timeUnavailable()
	}
	return nil
}

// resetSchedulingTime resets the clock through the checked time effect.
func (p *runtimeOwner) resetSchedulingTime(ctx context.Context, snapshot binding.RuntimeSnapshotV1, clock string) (runtimecontract.ApplyResult, error) {
	state, err := p.timeState(snapshot)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	return p.checkedTimeEffect(TimeRequest{Action: ResetTime, Clock: clock}, snapshot, state)(ctx, snapshot)
}

func (p *runtimeOwner) ApplyScheduling(ctx context.Context, identity Identity, request SchedulingRequest) (binding.OperationReceiptV1, error) {
	return valueFree(p.applyScheduling(ctx, identity, request))
}

func (p *runtimeOwner) applyScheduling(ctx context.Context, identity Identity, request SchedulingRequest) (binding.OperationReceiptV1, error) {
	if err := p.authorize(ctx, identity, participantActionKind); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if p.scheduling == nil || !componentPresent(p.target.components.Participant) {
		return binding.OperationReceiptV1{}, schedulingUnavailable()
	}
	if err := p.admitSchedulingRequest(ctx, identity, request); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	commitment, err := p.schedulingCommitment(request)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if request.Action == schedulingRunDue {
		return p.submitSchedulingDue(ctx, identity, request, baseline, commitment)
	}
	effect := effectRequest{kind: compositionPhaseKind, domain: participantDomain, key: request.IdempotencyKey, commitment: commitment, revision: &baseline.Revision,
		apply: func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			if request.Action == schedulingInitialize {
				return p.initializeScheduling(ctx, snapshot)
			}
			return p.resetSchedulingTime(ctx, snapshot, request.ClockAddress)
		}}
	receipt, _, err := p.submitEffect(ctx, identity, effect)
	return receipt, err
}

func (p *runtimeOwner) schedulingCommitment(request SchedulingRequest) (requestCommitment, error) {
	return p.requestCommitment(compositionPhaseKind, map[string]any{"phase": "participant-scheduling", "action": request.Action, keyClockAddress: request.ClockAddress, keyModel: p.scheduling.model.Document()}, nil)
}

// releaseReportedParticipants runs one scheduler pass after a committed
// evaluation when a waiting participant can now be released or refused.
// The pass is its own operation. A failed pass adds its diagnostics to the
// evaluation receipt.
func (p *runtimeOwner) releaseReportedParticipants(ctx context.Context, identity Identity, evaluation binding.OperationReceiptV1) (binding.OperationReceiptV1, error) {
	if p.scheduling == nil || !componentPresent(p.target.components.Participant) {
		return evaluation, nil
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	pending := false
	for _, policy := range p.scheduling.policies {
		release, pendingErr := p.schedulingReleasePending(baseline.Snapshot, policy)
		if pendingErr != nil {
			return binding.OperationReceiptV1{}, pendingErr
		}
		pending = pending || release
	}
	if !pending {
		return evaluation, nil
	}
	// The pass dispatches participant actions, so it needs their authority.
	if err = p.authorize(ctx, identity, participantActionKind); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	id, _ := evaluation.OperationId.Value()
	request := SchedulingRequest{Action: schedulingRunDue, IdempotencyKey: "evaluation-release:" + id}
	commitment, err := p.schedulingCommitment(request)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	pass, err := p.submitSchedulingDue(ctx, identity, request, baseline, commitment)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	passID, _ := pass.OperationId.Value()
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	record := retainedOperationAt(records, passID)
	if record == nil {
		return binding.OperationReceiptV1{}, provider.ErrConflict
	}
	return withFailedPassDiagnostics(evaluation, record.Status())
}

// withFailedPassDiagnostics adds the diagnostics of a pass that did not
// succeed to the evaluation receipt.
func withFailedPassDiagnostics(evaluation binding.OperationReceiptV1, pass binding.OperationStatusV1) (binding.OperationReceiptV1, error) {
	if state, _ := pass.State.Value(); state == stateSucceeded {
		return evaluation, nil
	}
	reported, _ := evaluation.Diagnostics.Value()
	added, _ := pass.Diagnostics.Value()
	combined := make([]any, 0, len(reported)+len(added))
	for _, item := range reported {
		combined = append(combined, item)
	}
	for _, item := range added {
		combined = append(combined, item)
	}
	if err := setField(&evaluation.Diagnostics, combined); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	return evaluation, nil
}

func schedulingRefusal(snapshot binding.RuntimeSnapshotV1, code, address string) runtimecontract.ApplyResult {
	return runtimecontract.ApplyResult{Snapshot: snapshot, Diagnostics: []diagnostic.Diagnostic{{Code: code, Domain: participantDomain, Address: address, Severity: severityError, Message: "The participant scheduling operation could not proceed."}}}
}

func (installation *schedulingInstallation) policyDigest(policy scheduledPolicy) (string, error) {
	raw, err := transportObject(policy.raw)
	if err != nil {
		return "", err
	}
	keys := policyDigestKeys(policy, raw)
	payload := make(map[string]any, len(keys)+4)
	for _, key := range keys {
		payload[key] = raw[key]
	}
	model, _ := installation.model.Document()["time_model"].(map[string]any)
	resolvePolicyTime(payload, model, policy)
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	canonical, err := canonjson.Sorted(body, true)
	if err != nil {
		return "", err
	}
	return digest.SHA256(canonical), nil
}

// policyDigestKeys lists the policy members that the profile and the present
// optional bindings bring into the digest.
func policyDigestKeys(policy scheduledPolicy, raw map[string]any) []string {
	keys := []string{"address", "participant_addresses", keyParticipantImplementationRef, keyClockAddress, "progression_policy_address", "temporal_constraint_addresses", "action_contract_addresses", "target_addresses", "execution_bindings", keyObservationBoundaryAddress, "selection_strategy", "max_action_attempts", "max_in_flight", "failure_policy", "evaluation_authority_mode", "objective_refs", "proof_producer_refs", "score_authority_refs", "receipt_authority_refs"}
	if policy.Profile != autonomousV1 {
		keys = append(keys, keyProfile, "work_window_addresses", "pause_window_addresses", "stochastic_control_ref", "timing_minimum_ticks", "timing_maximum_ticks", "outside_window_disposition", "empty_eligible_disposition", "action_candidate_ids", "action_candidate_weights", "action_candidate_dependencies", "action_candidate_retry_failure_classes", "action_candidate_max_retries", "action_candidate_cooldown_ticks", "max_occurrences", "max_burst_size")
	}
	if policy.Profile == autonomousV3 {
		keys = append(keys, "resource_owners", "resource_demands", "resource_fairness")
	}
	if values, ok := raw["invocation_tool_bindings"].([]any); ok && len(values) > 0 {
		keys = append(keys, "invocation_tool_bindings")
	}
	if values, ok := raw["temporal_bindings"].([]any); ok && len(values) > 0 {
		keys = append(keys, "temporal_bindings", "observation_boundary_evidence_refs")
	}
	return keys
}

// resolvePolicyTime adds the clock, time domain, progression policy and
// sorted temporal constraints that the policy resolves in the time model.
func resolvePolicyTime(payload, model map[string]any, policy scheduledPolicy) {
	var domain string
	for _, entry := range schedulingObjects(model["clocks"]) {
		if entry["address"] == policy.Clock {
			payload["resolved_clock"] = entry
			domain, _ = entry["time_domain_address"].(string)
		}
	}
	for _, entry := range schedulingObjects(model["domains"]) {
		if entry["address"] == domain {
			payload["resolved_time_domain"] = entry
		}
	}
	for _, entry := range schedulingObjects(model["progression_policies"]) {
		if entry["address"] == policy.Progression {
			payload["resolved_progression_policy"] = entry
		}
	}
	constraints := []map[string]any{}
	for _, entry := range schedulingObjects(model["constraints"]) {
		name, _ := entry["address"].(string)
		if slices.Contains(policy.Constraints, name) {
			constraints = append(constraints, entry)
		}
	}
	slices.SortFunc(constraints, func(a, b map[string]any) int {
		left, _ := a["address"].(string)
		right, _ := b["address"].(string)
		return strings.Compare(left, right)
	})
	payload["resolved_temporal_constraints"] = constraints
}

func schedulingObjects(value any) []map[string]any {
	items, _ := value.([]any)
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if row, ok := item.(map[string]any); ok {
			out = append(out, row)
		}
	}
	return out
}

// resetSchedulingClock stages scheduler and episode state with the time owner's
// candidate segment. The intermediate snapshot must never reach the store.
func (p *runtimeOwner) resetSchedulingClock(ctx context.Context, snapshot binding.RuntimeSnapshotV1, clock string, resetParticipants bool) (runtimecontract.ApplyResult, error) {
	segment, tick, err := schedulingCoordinate(snapshot, clock)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	run := runtimecontract.ApplyResult{Success: true, Snapshot: snapshot, ChangedAddresses: []string{}}
	for _, policy := range p.scheduling.policies {
		if policy.Clock != clock {
			continue
		}
		if err = p.resetSchedulingPolicy(ctx, policy, segment, tick, resetParticipants, &run); err != nil || !run.Success {
			return run, err
		}
	}
	return run, nil
}

// resetSchedulingPolicy resets the released participants and the recorded
// service of one policy. Only a resource-governed policy requires its service.
func (p *runtimeOwner) resetSchedulingPolicy(ctx context.Context, policy scheduledPolicy, segment, tick int64, resetParticipants bool, run *runtimecontract.ApplyResult) error {
	services, _ := run.Snapshot.ParticipantExecutionServices.Value()
	service, found := services[policy.Address]
	if !found && policy.Profile == autonomousV3 {
		*run = schedulingRefusal(run.Snapshot, "runtime.participant-execution-state-missing", policy.Address)
		return nil
	}
	var generation int64
	if found {
		g, _ := service.Generation.Value()
		current, err := g.Int64()
		if err != nil || current < 0 || current == math.MaxInt64 {
			return provider.ErrConflict
		}
		generation = current + 1
	}
	if policy.Profile == autonomousV3 {
		reconciled, err := reconcileSchedulingResources(run.Snapshot, policy.Address, generation-1, generation, []string{fmt.Sprintf("evidence:%s:shared-time-reset:generation-%d", policy.Address, generation)})
		if err != nil {
			// A resource refusal fails the reset with its diagnostic. Other errors propagate.
			*run, err = schedulingResourceFailure(run.Snapshot, err)
			return err
		}
		run.Snapshot = reconciled
	}
	for _, participant := range policy.Participants {
		if err := p.resetSchedulingParticipant(ctx, policy, participant, segment, tick, resetParticipants, run); err != nil || !run.Success {
			return err
		}
	}
	if !found {
		return nil
	}
	if err := resetSchedulingService(&run.Snapshot, policy.Address, generation); err != nil {
		return err
	}
	run.ChangedAddresses = append(run.ChangedAddresses, policy.Address)
	return nil
}

// resetSchedulingParticipant starts a released participant at the new segment.
// A waiting participant stays waiting.
func (p *runtimeOwner) resetSchedulingParticipant(ctx context.Context, policy scheduledPolicy, participant string, segment, tick int64, resetParticipants bool, run *runtimecontract.ApplyResult) error {
	key := schedulingStateKey(policy.Address, participant)
	states, _ := run.Snapshot.ParticipantAutonomousExecutionStates.Value()
	state, released := states[key]
	if !released {
		return nil
	}
	old, _ := state.TimeSegment.Value()
	prior, err := old.Int64()
	if err != nil || prior >= segment {
		return provider.ErrConflict
	}
	episodeID := fmt.Sprintf("%s-autonomous-%d", participant, segment)
	if resetParticipants {
		if err = p.resetSchedulingEpisode(ctx, participant, episodeID, segment, run); err != nil || !run.Success {
			return err
		}
	}
	episodes, _ := run.Snapshot.ParticipantEpisodeResults.Value()
	if actual, _ := episodes[participant].EpisodeId.Value(); actual != episodeID {
		return executionEvidenceMismatch()
	}
	states, _ = run.Snapshot.ParticipantAutonomousExecutionStates.Value()
	document, err := transportObject(states[key])
	if err != nil {
		return err
	}
	document[keyEpisodeID] = episodeID
	document[keyTimeSegment] = segment
	document[keyLifecycleState] = stateRunning
	for _, name := range []string{"next_action_index", "attempted_actions", keySucceededActions, "failed_actions", keyInFlight} {
		document[name] = 0
	}
	document["last_action_instance_id"] = nil
	if err = p.resetSchedulingTiming(policy, participant, segment, tick, document); err != nil {
		return err
	}
	if err = persistSchedulingState(&run.Snapshot, key, document); err != nil {
		return err
	}
	run.ChangedAddresses = append(run.ChangedAddresses, key)
	return nil
}

// resetSchedulingEpisode resets one participant episode through the backend
// and admits only its own episode change.
func (p *runtimeOwner) resetSchedulingEpisode(ctx context.Context, participant, episodeID string, segment int64, run *runtimecontract.ApplyResult) error {
	detached, err := isolatedSnapshot(run.Snapshot)
	if err != nil {
		return err
	}
	reset, err := p.target.components.Participant.Reset(ctx, runtimecontract.EpisodeResetRequest{ParticipantAddress: participant, EpisodeID: &episodeID, Reason: fmt.Sprintf("shared clock reset to segment %d", segment)}, detached)
	if err != nil {
		return err
	}
	if !reset.Success {
		*run = reset
		return nil
	}
	if !scopedEpisodeChange(run.Snapshot, reset.Snapshot, participant, reset.ChangedAddresses) {
		return executionEvidenceMismatch()
	}
	run.Snapshot = reset.Snapshot
	run.ChangedAddresses = append(run.ChangedAddresses, reset.ChangedAddresses...)
	return nil
}

// resetSchedulingTiming sets the first fixed cadence or activity draw of the segment.
func (p *runtimeOwner) resetSchedulingTiming(policy scheduledPolicy, participant string, segment, tick int64, document map[string]any) error {
	if policy.Profile == autonomousV1 {
		start, period, err := schedulingCadence(policy, p.scheduling.model.View().TimeModel)
		if err != nil {
			return err
		}
		next, err := nextSchedulingCadence(start, period, tick)
		if err != nil {
			return err
		}
		document["next_tick"] = next
		return nil
	}
	activity, err := p.initialActivityState(policy, participant, segment, tick)
	if err != nil {
		return err
	}
	maps.Copy(document, activity)
	document[keyLifecycleState] = stateRunning
	return nil
}

// resetSchedulingService advances the service generation. A service that is
// independently drained or stopped keeps its lifecycle.
func resetSchedulingService(snapshot *binding.RuntimeSnapshotV1, scope string, generation int64) error {
	services := ensuredRows(&snapshot.ParticipantExecutionServices)
	document, err := transportObject(services[scope])
	if err != nil {
		return err
	}
	if lifecycle, _ := document["observed_lifecycle"].(string); !independentSchedulingLifecycle(lifecycle) {
		document["desired_lifecycle"], document["observed_lifecycle"] = stateRunning, stateRunning
		document["readiness"], document["accepting_new_work"], document["draining"] = stateReady, true, false
	}
	document[keyGeneration], document["observed_generation"] = generation, generation
	document[stateQuiescent], document[keyReserved], document[keyInFlight] = true, 0, 0
	evidence := fmt.Sprintf("evidence:%s:shared-time-reset:generation-%d", scope, generation)
	refs, _ := document[keyEvidenceRefs].([]any)
	if !slices.Contains(refs, any(evidence)) {
		refs = append(refs, evidence)
	}
	document[keyEvidenceRefs] = refs
	document["last_transition_ref"] = fmt.Sprintf("operation:%s:shared-time-reset:generation-%d", scope, generation)
	service := services[scope]
	if err = encodeTo(document, &service); err != nil {
		return err
	}
	services[scope] = service
	return setField(&snapshot.ParticipantExecutionServices, services)
}

func schedulingSortedDigest(value any) (string, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	canonical, err := canonjson.Sorted(body, true)
	if err != nil {
		return "", err
	}
	return digest.SHA256(canonical), nil
}

// timeDeclarationDigest digests the clock, progression policy and temporal
// constraints that the policy and its temporal bindings use.
func timeDeclarationDigest(policy scheduledPolicy, raw map[string]any, model processor.RuntimeModel) (string, error) {
	time, _ := model.Document()["time_model"].(map[string]any)
	var clock, progression map[string]any
	for _, entry := range schedulingObjects(time["clocks"]) {
		if entry["address"] == policy.Clock {
			clock = entry
		}
	}
	for _, entry := range schedulingObjects(time["progression_policies"]) {
		if entry["address"] == policy.Progression {
			progression = entry
		}
	}
	constraintRefs := slices.Clone(policy.Constraints)
	for _, entry := range schedulingObjects(raw["temporal_bindings"]) {
		if ref, ok := entry["constraint_address"].(string); ok {
			constraintRefs = append(constraintRefs, ref)
		}
	}
	constraints := []map[string]any{}
	for _, entry := range schedulingObjects(time["constraints"]) {
		name, _ := entry["address"].(string)
		if slices.Contains(constraintRefs, name) {
			constraints = append(constraints, entry)
		}
	}
	return schedulingSortedDigest(map[string]any{"clock": clock, "progression": progression, "constraints": constraints})
}

// expectedSchedulingService returns the service record that one admitted policy starts with.
func expectedSchedulingService(policy scheduledPolicy, policyDigest string, model processor.RuntimeModel) (map[string]any, error) {
	raw, err := transportObject(policy.raw)
	if err != nil {
		return nil, err
	}
	bindingDigest, err := schedulingSortedDigest(raw["execution_bindings"])
	if err != nil {
		return nil, err
	}
	declarationDigest, err := timeDeclarationDigest(policy, raw, model)
	if err != nil {
		return nil, err
	}
	refs := make([]string, 0, len(policy.Participants))
	for _, participant := range policy.Participants {
		refs = append(refs, schedulingStateKey(policy.Address, participant))
	}
	budgets := []string{}
	if policy.Profile == autonomousV3 {
		for _, demand := range schedulingObjects(raw["resource_demands"]) {
			id, _ := demand[keyBudgetID].(string)
			budgets = append(budgets, policy.Address+".resource-budget-state."+id)
		}
	}
	return map[string]any{keySchemaVersion: "participant-execution-service-state/v1", keyExecutionScopeRef: policy.Address, keyPolicyAddress: policy.Address, "desired_lifecycle": "running", "observed_lifecycle": "running", keyGeneration: 0, "observed_generation": 0, "health": "healthy", "readiness": stateReady, "accepting_new_work": true, "draining": false, stateQuiescent: true, "resources_released": false, keyPolicyDigest: policyDigest, "binding_digest": bindingDigest, "time_declaration_digest": declarationDigest, "scheduler_state_refs": refs, "resource_budget_state_refs": budgets, "capacity": policy.Capacity, keyReserved: 0, keyInFlight: 0, "last_transition_ref": "operation:" + policy.Address + ":start:generation-0", "pacing_deviation_refs": []string{}, keyEvidenceRefs: []string{"evidence:" + policy.Address + ":readiness:generation-0"}}, nil
}
