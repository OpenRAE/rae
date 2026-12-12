package control

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

var errSchedulingActivityUnbound = fault.New(fault.Conflict, "runtime-participant-activity-unbound", nil)

const (
	releaseWaitingCode     = "runtime.participant-release-waiting"
	releaseUnsupportedCode = "runtime.participant-release-unsupported"
	severityInfo           = "info"
)

// schedulingStateIdentity names the state members that a restart must not change.
func schedulingStateIdentity() []string {
	return []string{keyPolicyAddress, keyPolicyDigest, keyParticipantAddress, keyEpisodeID, keyParticipantImplementationRef, keyClockAddress, keyTimeSegment, keyProfile, keyRandomControlID, keyRandomProfileID, "random_namespace"}
}

// initializeScheduling installs resource budgets, starts each ungated
// participant at its authored first tick and records each policy service.
func (p *runtimeOwner) initializeScheduling(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	predecessor := snapshot
	initialized, err := p.initializeSchedulingResourcePolicies(snapshot)
	if err != nil {
		return schedulingResourceFailure(snapshot, err)
	}
	snapshot = initialized
	gates, err := p.schedulingSetupGates()
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	run := runtimecontract.ApplyResult{Success: true, Snapshot: snapshot, ChangedAddresses: []string{}}
	for _, policy := range p.scheduling.policies {
		for _, participant := range policy.Participants {
			disposition := error(nil)
			if !schedulingReleased(run.Snapshot, policy, participant) {
				disposition = p.schedulingDisposition(run.Snapshot, gates, participant)
			}
			if err = p.startOrHoldParticipant(ctx, policy, participant, disposition, false, &run); err != nil || !run.Success {
				return run, err
			}
		}
		if err = p.installSchedulingService(policy, &run); err != nil || !run.Success {
			return run, err
		}
	}
	return p.verifiedEpisodeResult(predecessor, run, "runtime.participant-scheduling.initialize"), nil
}

// releaseSchedulingPolicy starts each waiting participant of one policy whose
// service accepts work and whose starting assertions are now true.
func (p *runtimeOwner) releaseSchedulingPolicy(ctx context.Context, policy scheduledPolicy, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	run := runtimecontract.ApplyResult{Success: true, Snapshot: snapshot, ChangedAddresses: []string{}}
	if !schedulingServiceAccepts(snapshot, policy.Address) {
		return run, nil
	}
	gates, err := p.schedulingReleaseGates()
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	for _, participant := range policy.Participants {
		if schedulingReleased(run.Snapshot, policy, participant) {
			continue
		}
		disposition := p.schedulingDisposition(run.Snapshot, gates, participant)
		if err = p.startOrHoldParticipant(ctx, policy, participant, disposition, true, &run); err != nil || !run.Success {
			return run, err
		}
	}
	return p.verifiedEpisodeResult(snapshot, run, policy.Address), nil
}

// schedulingReleasePending reports whether a release pass for the policy can
// start or refuse a waiting participant.
func (p *runtimeOwner) schedulingReleasePending(snapshot binding.RuntimeSnapshotV1, policy scheduledPolicy) (bool, error) {
	if !schedulingServiceAccepts(snapshot, policy.Address) {
		return false, nil
	}
	gates, err := p.schedulingReleaseGates()
	if err != nil {
		return false, err
	}
	for _, participant := range policy.Participants {
		if !schedulingReleased(snapshot, policy, participant) && !errors.Is(p.schedulingDisposition(snapshot, gates, participant), errParticipantStartWaiting) {
			return true, nil
		}
	}
	return false, nil
}

func (p *runtimeOwner) schedulingReleaseGates() (map[string][]string, error) {
	participants, err := runParticipants(p.scheduling.model.View().ParticipantResources)
	if err != nil {
		return nil, err
	}
	gates := make(map[string][]string, len(participants))
	for _, participant := range participants {
		gates[participant.address] = participant.assertions
	}
	return gates, nil
}

// schedulingSetupGates maps only participants without starting assertions.
// Setup starts no gated participant; a later pass releases it.
func (p *runtimeOwner) schedulingSetupGates() (map[string][]string, error) {
	gates, err := p.schedulingReleaseGates()
	maps.DeleteFunc(gates, func(_ string, assertions []string) bool { return len(assertions) != 0 })
	return gates, err
}

// schedulingDisposition returns nil for a released participant. A participant
// without a compiled behavior waits; missing evidence never releases it.
func (p *runtimeOwner) schedulingDisposition(snapshot binding.RuntimeSnapshotV1, gates map[string][]string, participant string) error {
	assertions, mapped := gates[participant]
	if !mapped {
		return errParticipantStartWaiting
	}
	return p.checkParticipantStart(snapshot, assertions)
}

func schedulingReleased(snapshot binding.RuntimeSnapshotV1, policy scheduledPolicy, participant string) bool {
	states, _ := snapshot.ParticipantAutonomousExecutionStates.Value()
	_, found := states[schedulingStateKey(policy.Address, participant)]
	return found
}

func schedulingServiceAccepts(snapshot binding.RuntimeSnapshotV1, scope string) bool {
	services, _ := snapshot.ParticipantExecutionServices.Value()
	service, found := services[scope]
	if !found {
		return false
	}
	lifecycle, _ := service.ObservedLifecycle.Value()
	accepting, _ := service.AcceptingNewWork.Value()
	readiness, _ := service.Readiness.Value()
	return lifecycle == stateRunning && accepting && readiness == stateReady
}

// startOrHoldParticipant starts a released participant, records a waiting
// participant as information and refuses an unsupported release outcome.
func (p *runtimeOwner) startOrHoldParticipant(ctx context.Context, policy scheduledPolicy, participant string, disposition error, delayed bool, run *runtimecontract.ApplyResult) error {
	key := schedulingStateKey(policy.Address, participant)
	switch {
	case errors.Is(disposition, errParticipantStartUnsupported):
		*run = schedulingRefusal(run.Snapshot, releaseUnsupportedCode, key)
		return nil
	case disposition != nil:
		run.Diagnostics = append(run.Diagnostics, diagnostic.Diagnostic{Code: releaseWaitingCode, Domain: participantDomain, Address: key, Severity: severityInfo, Message: "The participant waits until every starting assertion is true."})
		return nil //nolint:nilerr // A waiting participant is an information diagnostic, not a failure.
	}
	started, err := p.startSchedulingParticipant(ctx, policy, participant, run.Snapshot, delayed)
	if err != nil || !started.Success {
		if err == nil {
			started.Diagnostics = append(run.Diagnostics, started.Diagnostics...)
			*run = started
		}
		return err
	}
	run.Snapshot = started.Snapshot
	run.ChangedAddresses = appendUnique(run.ChangedAddresses, started.ChangedAddresses...)
	return nil
}

// sameSchedulingIdentity reports whether a retained state has the identity
// members of the expected state.
func sameSchedulingIdentity(existing, expected any) (bool, error) {
	document, err := transportObject(existing)
	if err != nil {
		return false, err
	}
	wanted, err := transportObject(expected)
	if err != nil {
		return false, err
	}
	for _, name := range schedulingStateIdentity() {
		if !sameWire(document[name], wanted[name]) {
			return false, nil
		}
	}
	return true, nil
}

// startSchedulingParticipant ensures the participant episode and records its
// initial scheduler state. A delayed release starts a fixed cadence at its
// next authored tick.
func (p *runtimeOwner) startSchedulingParticipant(ctx context.Context, policy scheduledPolicy, participant string, snapshot binding.RuntimeSnapshotV1, delayed bool) (runtimecontract.ApplyResult, error) {
	episode, err := p.ensureSchedulingEpisode(ctx, participant, snapshot)
	if err != nil || !episode.Success {
		return episode, err
	}
	snapshot = episode.Snapshot
	expected, err := p.initialSchedulingState(policy, participant, snapshot, delayed)
	if errors.Is(err, errSchedulingActivityUnbound) {
		return schedulingRefusal(snapshot, "runtime.participant-activity-control-unbound", policy.Address), nil
	}
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	key := schedulingStateKey(policy.Address, participant)
	states := ensuredRows(&snapshot.ParticipantAutonomousExecutionStates)
	if existing, found := states[key]; found {
		same, identityErr := sameSchedulingIdentity(existing, expected)
		if identityErr != nil {
			return runtimecontract.ApplyResult{}, identityErr
		}
		if !same {
			return schedulingRefusal(snapshot, "runtime.participant-autonomous-state-conflict", policy.Address), nil
		}
		return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot, ChangedAddresses: episode.ChangedAddresses}, nil
	}
	state := states[key]
	if err = encodeTo(expected, &state); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	states[key] = state
	if err = setField(&snapshot.ParticipantAutonomousExecutionStates, states); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot, ChangedAddresses: append(episode.ChangedAddresses, key)}, nil
}

func (p *runtimeOwner) ensureSchedulingEpisode(ctx context.Context, participant string, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	episodes, _ := snapshot.ParticipantEpisodeResults.Value()
	if _, exists := episodes[participant]; exists {
		return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot, ChangedAddresses: []string{}}, nil
	}
	detached, err := isolatedSnapshot(snapshot)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	episodeID := participant + "-autonomous-0"
	out, err := p.target.components.Participant.Initialize(ctx, runtimecontract.EpisodeInitializeRequest{ParticipantAddress: participant, EpisodeID: &episodeID}, detached)
	if err != nil || !out.Success {
		return out, err
	}
	if !scopedEpisodeChange(snapshot, out.Snapshot, participant, out.ChangedAddresses) {
		return runtimecontract.ApplyResult{}, executionEvidenceMismatch()
	}
	return out, nil
}

func (p *runtimeOwner) initialSchedulingState(policy scheduledPolicy, participant string, snapshot binding.RuntimeSnapshotV1, delayed bool) (map[string]any, error) {
	segment, tick, err := schedulingCoordinate(snapshot, policy.Clock)
	if err != nil {
		return nil, err
	}
	digest, err := p.scheduling.policyDigest(policy)
	if err != nil {
		return nil, err
	}
	episodes, _ := snapshot.ParticipantEpisodeResults.Value()
	episode, _ := episodes[participant].EpisodeId.Value()
	if !validReference(episode) {
		return nil, executionEvidenceMismatch()
	}
	document := map[string]any{keyPolicyAddress: policy.Address, keyPolicyDigest: digest, keyParticipantAddress: participant, keyEpisodeID: episode, keyParticipantImplementationRef: policy.Implementation, keyClockAddress: policy.Clock, keyTimeSegment: segment, keyLifecycleState: stateRunning, "next_action_index": 0, "attempted_actions": 0, keySucceededActions: 0, "failed_actions": 0, keyInFlight: 0, "last_action_instance_id": nil}
	if policy.Profile != autonomousV1 {
		activity, activityErr := p.initialActivityState(policy, participant, segment, tick)
		if activityErr != nil {
			return nil, activityErr
		}
		maps.Copy(document, activity)
		return document, nil
	}
	start, period, err := schedulingCadence(policy, p.scheduling.model.View().TimeModel)
	if err != nil {
		return nil, err
	}
	document["next_tick"] = start
	if delayed {
		if document["next_tick"], err = nextSchedulingCadence(start, period, tick); err != nil {
			return nil, err
		}
	}
	return document, nil
}

// installSchedulingService records the policy service or refuses a recorded
// service whose policy, bindings or time declarations differ.
func (p *runtimeOwner) installSchedulingService(policy scheduledPolicy, run *runtimecontract.ApplyResult) error {
	digest, err := p.scheduling.policyDigest(policy)
	if err != nil {
		return err
	}
	expected, err := expectedSchedulingService(policy, digest, p.scheduling.model)
	if err != nil {
		return err
	}
	services := ensuredRows(&run.Snapshot.ParticipantExecutionServices)
	if existing, found := services[policy.Address]; found {
		document, encodeErr := transportObject(existing)
		if encodeErr != nil {
			return encodeErr
		}
		for _, name := range []string{keyPolicyDigest, "binding_digest", "time_declaration_digest"} {
			if !sameWire(document[name], expected[name]) {
				*run = schedulingRefusal(run.Snapshot, "runtime.participant-execution-state-conflict", policy.Address)
				return nil
			}
		}
		return nil
	}
	service := services[policy.Address]
	if err = encodeTo(expected, &service); err != nil {
		return err
	}
	services[policy.Address] = service
	if err = setField(&run.Snapshot.ParticipantExecutionServices, services); err != nil {
		return err
	}
	run.ChangedAddresses = appendUnique(run.ChangedAddresses, policy.Address)
	return nil
}

func appendUnique(values []string, added ...string) []string {
	for _, value := range added {
		if !slices.Contains(values, value) {
			values = append(values, value)
		}
	}
	return values
}

// ensuredRows returns a writable copy of the field's keyed rows. The copy
// keeps a caller's snapshot unchanged when the result is written back.
func ensuredRows[V any](field *binding.Field[map[string]V]) map[string]V {
	rows, _ := field.Value()
	if rows == nil {
		return map[string]V{}
	}
	return maps.Clone(rows)
}

// schedulingStateKey names the state row of one participant under a policy.
func schedulingStateKey(scope, participant string) string {
	return scope + ".state." + participant
}
