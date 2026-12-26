package admission

import (
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const termNotDispatched = "not_dispatched"

// AssessParticipantTemporalGuarantee returns the portable assessment of one bound shared-time guarantee.
// The scope fragment must hold a shared-time context. The assessment uses only the evidence for that context.
// It applies the published defaults, reads the shared clock from the snapshot and does not infer native cancellation.
func AssessParticipantTemporalGuarantee(v *Validator, scope Fragment, evidence []Fragment, boundary string, snapshot binding.RuntimeSnapshotV1, dispatched bool) (map[string]any, error) {
	if v == nil {
		return nil, fragmentInvalid()
	}
	carrier, err := v.defaultedTemporalFragment(scope, ParticipantTemporalContext, "ParticipantTemporalRuntimeContextModel")
	if err != nil {
		return nil, err
	}
	context := object(carrier["shared_time"])
	if context == nil {
		return nil, fragmentInvalid()
	}
	proofs := make([]any, 0, len(evidence))
	for _, proof := range evidence {
		document, proofErr := v.defaultedTemporalFragment(proof, ParticipantTemporalEvidence, "ParticipantTemporalEvidenceModel")
		if proofErr != nil {
			return nil, proofErr
		}
		proofs = append(proofs, document)
	}
	clock, err := v.sharedClock(snapshot, stringAt(context, "binding", "clock_address"))
	if err != nil {
		return nil, err
	}
	native := termNotDispatched
	if dispatched {
		native = termReported
	}
	return temporalAssessmentOf(context, proofs, boundary, clock, native), nil
}

// temporalAssessmentOf is the one rule for a bound guarantee. The scheduler
// records its result and the history validator recomputes it.
func temporalAssessmentOf(context any, evidence []any, boundary string, clock any, native string) map[string]any {
	proofs := make([]any, 0, len(evidence))
	for _, proof := range evidence {
		if equal(at(proof, "context"), context) {
			proofs = append(proofs, proof)
		}
	}
	var status, reason string
	if stringAt(context, "binding", "temporal_kind") == kindDeadline {
		status, reason = temporalDeadline(context, proofs, boundary, clock, native)
	} else {
		status, reason = temporalDwell(context, proofs, clock)
	}
	return map[string]any{"context": context, fieldStatus: status, "native_execution": native, "evaluation_sequence": at(clock, "sequence"), "reason": reason, termEvidence: proofs}
}

func temporalLimits() ingress.Limits { return ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64} }

// defaultedTemporalFragment returns the published defaulted view of one native fragment.
func (e *Validator) defaultedTemporalFragment(input Fragment, profile FragmentProfile, model string) (map[string]any, error) {
	owned, err := nativeFragment(input, profile)
	if err != nil {
		return nil, err
	}
	document, err := e.low.DefaultedObjectFragment("participant-behavior-history-event-stream-v1", schemaDefinitionsPrefix+model, owned.data, temporalLimits())
	if err != nil {
		return nil, fragmentInvalid()
	}
	return document, nil
}

// sharedClock returns the defaulted state of one consistent shared clock.
func (e *Validator) sharedClock(snapshot binding.RuntimeSnapshotV1, address string) (any, error) {
	raw, present := snapshot.TimeModelState.Value()
	if !present || len(raw) == 0 {
		return nil, fragmentInvalid()
	}
	state, err := e.low.Defaulted(termTimeRuntimeStateV1, raw, temporalLimits())
	if err != nil || timeRuntime(state) != nil {
		return nil, fragmentInvalid()
	}
	clock := at(state, "clocks", address)
	if clock == nil {
		return nil, fragmentInvalid()
	}
	return clock, nil
}

func coordinateLE(left, right any) bool {
	order, ok := fullCoordinateCompare(left, right)
	return ok && order <= 0
}
func coordinateLT(left, right any) bool {
	order, ok := fullCoordinateCompare(left, right)
	return ok && order < 0
}
func temporalDeadline(context any, proofs []any, boundary string, clock any, native string) (string, string) {
	if native == termNotDispatched {
		if coordinateLT(at(context, "bound_end"), at(context, "submitted_at")) {
			return termMissed, "The shared clock is past the authored deadline before dispatch."
		}
		return outcomeIndeterminate, "The action was not dispatched; its selected event did not occur."
	}
	if len(proofs) != 1 || !validDeadlineProof(context, proofs[0], boundary, clock) {
		return outcomeIndeterminate, "Missing or invalid evidence for the bound action event and shared-time context."
	}
	if coordinateLE(at(proofs[0], "coordinate"), at(context, "bound_end")) {
		return "met", "The selected action event is evidenced at or before the authored deadline."
	}
	return termMissed, "The selected action event is evidenced after the authored deadline."
}
func validDeadlineProof(context, proof any, boundary string, clock any) bool {
	coordinate := at(proof, "coordinate")
	if coordinate == nil {
		return false
	}
	return text(defaultMember(proof, "evidence_mode", termEvent)) == termEvent && stringAt(proof, "observation_boundary_address") == boundary && equal(at(proof, "event_point"), at(context, "binding", "event_point")) && equal(at(coordinate, "segment"), at(context, "submitted_at", "segment")) && equal(at(coordinate, "segment"), at(clock, "coordinate", "segment")) && coordinateLE(at(context, "submitted_at"), coordinate) && coordinateLE(coordinate, at(clock, "coordinate"))
}
func temporalDwell(context any, proofs []any, clock any) (string, string) {
	start, end := at(context, "bound_start"), at(context, "bound_end")
	for _, event := range array(at(clock, "history")) {
		if stringAt(event, termKind) == "pause" && coordinateLE(start, at(event, "resulting")) && coordinateLT(at(event, "resulting"), end) {
			return outcomeIndeterminate, "The dwell interval crosses a pause; frozen shared time is not continuous condition evidence."
		}
	}
	if len(proofs) == 1 && validDwellScope(context, proofs[0], clock) {
		status, reason, valid := dwellCoverage(proofs[0], start, end)
		if valid {
			return status, reason
		}
	}
	return outcomeIndeterminate, "Missing or invalid continuous evidence for the bound condition and interval."
}
func validDwellScope(context, proof, clock any) bool {
	binding := at(context, "binding")
	start, end, submitted := at(context, "bound_start"), at(context, "bound_end"), at(context, "submitted_at")
	return stringAt(proof, "evidence_mode") == termContinuous && equal(at(proof, "condition_precondition_id"), at(binding, "condition_precondition_id")) && equal(at(proof, "observation_boundary_address"), at(binding, "observation_boundary_address")) && start != nil && equal(at(start, "segment"), at(end, "segment")) && equal(at(start, "segment"), at(submitted, "segment")) && equal(at(start, "segment"), at(clock, "coordinate", "segment")) && coordinateLE(end, submitted)
}
func dwellCoverage(proof, start, end any) (string, string, bool) {
	position := start
	holds := true
	valid := len(array(at(proof, "coverage"))) > 0
	for _, interval := range array(at(proof, "coverage")) {
		left, right := at(interval, termStart), at(interval, termEnd)
		if !equal(left, position) || !coordinateLT(left, right) || !coordinateLE(right, end) || !equal(at(left, "segment"), at(right, "segment")) {
			valid = false
		} else {
			position = right
			holds = holds && boolean(at(interval, "condition_holds"))
		}
	}
	valid = valid && equal(position, end)
	if holds {
		return "met", "Continuous coverage attests the condition throughout the authored interval.", valid
	}
	return termMissed, "The condition did not hold throughout the authored interval.", valid
}
