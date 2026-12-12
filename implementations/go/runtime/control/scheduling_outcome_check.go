package control

import (
	"fmt"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

func (p *runtimeOwner) checkScheduledOutcome(before binding.RuntimeSnapshotV1, proposed runtimecontract.ParticipantActionApplyResult, input runtimecontract.ParticipantActionInput, episode string) error {
	if proposed.ActionResult == nil || admission.CheckFragment(proposed.ActionResult, admission.ParticipantActionResult) != nil {
		return executionEvidenceMismatch()
	}
	completed := input
	completed.ActionResult = proposed.ActionResult
	if _, err := runtimecontract.BindParticipantAction(completed); err != nil {
		return executionEvidenceMismatch()
	}
	outcome, _ := proposed.ActionResult.Document().(map[string]any)
	if outcome[keyEpisodeID] != episode || !slices.Contains([]string{stateSucceeded, stateFailed, statePartialSuccess, stateRejected, controlEffectWithheld}, fmt.Sprint(outcome[keyStatus])) {
		return executionEvidenceMismatch()
	}
	if _, err := p.admitRuntimeResult(before, proposed.ApplyResult); err != nil {
		return err
	}
	if !recordedActionAttempt(before, proposed.Snapshot, input) || !schedulingOutcomeHistory(before, proposed.Snapshot, input, episode, outcome) {
		return executionEvidenceMismatch()
	}
	if _, err := mergeSchedulingSnapshot(before, before, proposed.Snapshot); err != nil {
		return err
	}

	return nil
}

func (p *runtimeOwner) scheduledTemporalContexts(policy scheduledPolicy, segment, tick int64) ([]admission.Fragment, error) {
	model := p.scheduling.model.View().TimeModel
	domainAddress := ""
	for _, clock := range model.Clocks {
		if clock.Address == policy.Clock {
			domainAddress = clock.TimeDomainAddress
		}
	}
	domain := ""
	for _, entry := range model.Domains {
		if entry.Address == domainAddress {
			switch entry.Kind {
			case "wall_clock":
				domain = "wall_clock_time"
			case "simulated":
				domain = "simulation_time"
			case "logical", "monotonic":
				domain = "scenario_time"
			case "external":
				domain = "backend_time"
			}
		}
	}
	if domain == "" {
		return nil, schedulingUnavailable()
	}
	contexts := make([]admission.Fragment, 0, len(policy.Constraints))
	for _, constraint := range policy.Constraints {
		document := map[string]any{"temporal_contract_id": constraint, "time_domain": domain, keyClockAuthority: policy.Clock, "event_points": []string{"submit", "start", "end", "observed"}, keyObservationPoint: fmt.Sprintf("%s@segment=%d,tick=%d", policy.Clock, segment, tick), keyBackendDisclosureRefs: []string{}, keyResetBoundary: fmt.Sprintf("%s:segment=%d", policy.Clock, segment), keyReplayBoundary: nil}
		bounded, err := transportObject(document)
		if err != nil {
			return nil, err
		}
		context, err := admission.AdmitFragment(p.validator, admission.ParticipantTemporalContext, bounded, snapshotLimits())
		if err != nil {
			return nil, err
		}
		contexts = append(contexts, context)
	}
	return contexts, nil
}
