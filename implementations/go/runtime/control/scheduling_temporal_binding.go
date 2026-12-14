package control

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

// sharedTimeBindings returns the compiled shared-time bindings of one action.
func sharedTimeBindings(policy scheduledPolicy, action string) ([]map[string]any, error) {
	selected := []map[string]any{}
	for _, raw := range policy.Bindings {
		document, err := transportObject(raw)
		if err != nil {
			return nil, schedulingUnavailable()
		}
		if document[keyActionContractAddress] == action {
			selected = append(selected, document)
		}
	}
	return selected, nil
}

// sharedTimeScope is the execution scope that one bound attempt shares with every guarantee.
type sharedTimeScope struct {
	participant, episode, instance, policy string
	generation                             int64
	clock                                  map[string]any
}

// bindSharedTime gives the attempt a hashed identity in its episode, clock
// segment and execution generation, and binds each guarantee to the shared clock.
func (p *runtimeOwner) bindSharedTime(due dueContext, state map[string]any, bindings []map[string]any, instance string, snapshot binding.RuntimeSnapshotV1) (string, []admission.Fragment, error) {
	cursor, err := dueCursorOf(state)
	if err != nil {
		return "", nil, err
	}
	generation, err := schedulingGeneration(snapshot, due.policy.Address)
	if err != nil {
		return "", nil, err
	}
	clock, err := schedulingClock(snapshot, due.policy.Clock)
	if err != nil {
		return "", nil, err
	}
	segment, _, err := schedulingCoordinate(snapshot, due.policy.Clock)
	if err != nil {
		return "", nil, err
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%s:episode=%s:segment=%d:generation=%d", instance, cursor.Episode, segment, generation))
	scope := sharedTimeScope{participant: due.participant, episode: cursor.Episode, instance: "participant-action-" + hex.EncodeToString(sum[:]), policy: due.policy.Address, generation: generation, clock: clock}
	contexts := make([]admission.Fragment, 0, len(bindings))
	for _, compiled := range bindings {
		document, err := transportObject(sharedTimeContext(compiled, scope))
		if err != nil {
			return "", nil, err
		}
		context, err := admission.AdmitFragment(p.validator, admission.ParticipantTemporalContext, document, snapshotLimits())
		if err != nil {
			return "", nil, err
		}
		contexts = append(contexts, context)
	}
	return scope.instance, contexts, nil
}

// sharedTimeContext binds one compiled guarantee to the clock coordinate of submission.
// Relative bounds take the current clock segment.
func sharedTimeContext(compiled map[string]any, scope sharedTimeScope) map[string]any {
	coordinate, _ := scope.clock["coordinate"].(map[string]any)
	segment := coordinate["segment"]
	shared := map[string]any{
		keyBinding: compiled, keyParticipantAddress: scope.participant, keyEpisodeID: scope.episode,
		keyActionInstanceID: scope.instance, keyExecutionScopeRef: scope.policy, keyExecutionGeneration: scope.generation,
		"submitted_at": coordinate, "clock_sequence": scope.clock["sequence"], "bound_end": inSegment(compiled["end"], segment),
	}
	if start, present := compiled["start"].(map[string]any); present {
		shared["bound_start"] = inSegment(start, segment)
	}
	carrier := map[string]any{
		"temporal_contract_id": compiled["temporal_id"], "time_domain": compiled["time_domain"], keyClockAuthority: compiled[keyClockAuthority],
		"event_points":           compiled["event_points"],
		keyObservationPoint:      fmt.Sprintf("shared-time:%s:%s:segment=%v,tick=%v,microstep=%v", scope.instance, compiled[keyClockAddress], segment, coordinate["tick"], coordinate["microstep"]),
		keyBackendDisclosureRefs: compiled[keyBackendDisclosureRefs], keyResetBoundary: compiled[keyResetBoundary], keyReplayBoundary: compiled[keyReplayBoundary],
		"shared_time": shared,
	}
	return asObject(withoutDefaults("carrier", carrier))
}

func inSegment(coordinate, segment any) map[string]any {
	moved := maps.Clone(asObject(coordinate))
	if moved == nil {
		moved = map[string]any{}
	}
	moved["segment"] = segment
	return moved
}

func asObject(value any) map[string]any {
	document, _ := value.(map[string]any)
	return document
}

// schedulingClock returns one shared clock state from the snapshot.
func schedulingClock(snapshot binding.RuntimeSnapshotV1, address string) (map[string]any, error) {
	raw, present := snapshot.TimeModelState.Value()
	if !present {
		return nil, schedulingUnavailable()
	}
	state, err := transportObject(raw)
	if err != nil {
		return nil, schedulingUnavailable()
	}
	clock := asObject(asObject(state["clocks"])[address])
	if clock == nil || asObject(clock["coordinate"]) == nil {
		return nil, schedulingUnavailable()
	}
	return clock, nil
}

func schedulingGeneration(snapshot binding.RuntimeSnapshotV1, scope string) (int64, error) {
	services, _ := snapshot.ParticipantExecutionServices.Value()
	service, found := services[scope]
	if !found {
		return 0, schedulingUnavailable()
	}
	return resourceFieldNumber(service.Generation)
}

// withoutDefaults returns the wire form of one model value: it omits absent
// members and members equal to their published default.
func withoutDefaults(model string, value any) any {
	return runtimecontract.ParticipantModelWireForm(model, value)
}

func emptyOmitted(model, key string, member any) bool {
	return runtimecontract.ParticipantModelOmitsEmpty(model, key, member)
}
