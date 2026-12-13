package control

import (
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

const (
	temporalUnsatisfied = "runtime.participant-temporal-guarantee-unsatisfied"
	temporalMet         = "met"
	temporalMissed      = "missed"
)

// temporalDiagnostic reports an unsatisfied guarantee. It does not imply
// native cancellation or rollback.
func temporalDiagnostic(participant string) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{Code: temporalUnsatisfied, Domain: participantDomain, Address: participant, Severity: severityError,
		Message: "The authored temporal guarantee is not satisfied; this does not imply native cancellation or rollback."}
}

// sharedTimeContexts returns the bound shared-time context of each guarantee.
func sharedTimeContexts(input runtimecontract.ParticipantActionInput) []admission.Fragment {
	shared := []admission.Fragment{}
	for _, context := range input.TemporalContexts {
		if asObject(context.Document())["shared_time"] != nil {
			shared = append(shared, context)
		}
	}
	return shared
}

func temporalKind(context admission.Fragment) string {
	return sharedTimeKind(asObject(context.Document())["shared_time"])
}

func sharedTimeKind(context any) string {
	kind, _ := asObject(asObject(context)[keyBinding])["temporal_kind"].(string)
	return kind
}

// assessTemporal assesses every bound guarantee with the one admission rule.
// A dwell uses the request evidence; a dispatched deadline uses the native evidence.
func (p *runtimeOwner) assessTemporal(input runtimecontract.ParticipantActionInput, native []admission.Fragment, snapshot binding.RuntimeSnapshotV1, dispatched bool) ([]map[string]any, error) {
	assessments := []map[string]any{}
	for _, context := range sharedTimeContexts(input) {
		evidence := input.TemporalEvidence
		if dispatched && temporalKind(context) != "dwell" {
			evidence = native
		}
		assessment, err := admission.AssessParticipantTemporalGuarantee(p.validator, context, evidence, input.ObservationBoundaryAddress, snapshot, dispatched)
		if err != nil {
			return nil, err
		}
		assessments = append(assessments, assessment)
	}
	return assessments, nil
}

// temporalPreDispatch returns a rejected attempt when a bound guarantee is
// already impossible before native submission. A deadline whose submission
// is not past its bound stays open; the native event decides it.
func (p *runtimeOwner) temporalPreDispatch(dispatch scheduledDispatch, episode string, snapshot binding.RuntimeSnapshotV1, now string) (*runtimecontract.ParticipantActionApplyResult, error) {
	assessments, impossible, err := p.temporalDispatchAssessments(dispatch.input, snapshot)
	if err != nil || !impossible {
		return nil, err
	}
	return p.rejectedTemporalAttempt(dispatch.input, episode, assessments, snapshot, now)
}

// temporalDispatchAssessments assesses the guarantees before native
// submission and reports whether one is already impossible.
func (p *runtimeOwner) temporalDispatchAssessments(input runtimecontract.ParticipantActionInput, snapshot binding.RuntimeSnapshotV1) ([]map[string]any, bool, error) {
	assessments, err := p.assessTemporal(input, nil, snapshot, false)
	if err != nil {
		return nil, false, err
	}
	impossible := slices.ContainsFunc(assessments, func(assessment map[string]any) bool {
		if sharedTimeKind(assessment["context"]) == "deadline" {
			return assessment[keyStatus] == temporalMissed
		}
		return assessment[keyStatus] != temporalMet
	})
	return assessments, impossible, nil
}

// rejectedTemporalAttempt records the portable rejected attempt without a native call.
func (p *runtimeOwner) rejectedTemporalAttempt(input runtimecontract.ParticipantActionInput, episode string, assessments []map[string]any, snapshot binding.RuntimeSnapshotV1, now string) (*runtimecontract.ParticipantActionApplyResult, error) {
	outcome := rejectedTemporalOutcome(input, episode, assessments)
	document, err := transportObject(outcome)
	if err != nil {
		return nil, err
	}
	result, err := admission.AdmitFragment(p.validator, admission.ParticipantActionResult, document, snapshotLimits())
	if err != nil {
		return nil, err
	}
	events := rejectedTemporalEvents(input, episode, outcome, assessments, now)
	next, err := appendBehaviorEvents(snapshot, input.ParticipantAddress, events)
	if err != nil {
		return nil, err
	}
	return &runtimecontract.ParticipantActionApplyResult{
		Snapshot: next, Diagnostics: []diagnostic.Diagnostic{temporalDiagnostic(input.ParticipantAddress)}, ChangedAddresses: []string{input.ParticipantAddress},
		ActionResult: result,
	}, nil
}

// rejectedTemporalOutcome is the rejected action result. Each unmet guarantee
// is an unsatisfied or unresolved temporal precondition.
func rejectedTemporalOutcome(input runtimecontract.ParticipantActionInput, episode string, assessments []map[string]any) map[string]any {
	point, _ := asObject(input.TemporalContexts[0].Document())[keyObservationPoint].(string)
	preconditions, reasons := []any{}, []any{}
	for _, assessment := range assessments {
		reasons = append(reasons, assessment["reason"])
		if assessment[keyStatus] == temporalMet {
			continue
		}
		status := "unresolved"
		if assessment[keyStatus] == temporalMissed {
			status = "unsatisfied"
		}
		bound := asObject(asObject(assessment["context"])[keyBinding])
		preconditions = append(preconditions, map[string]any{
			"precondition_id": "shared-time:" + textOf(bound["temporal_id"]), "precondition_class": "temporal", keyStatus: status,
			keyParticipantAddress: input.ParticipantAddress, keyEpisodeID: episode, keyActionContractAddress: input.ActionContractAddress,
			keyObservationPoint: point, "support_refs": []any{bound["constraint_address"]}, keyDiagnostics: []any{assessment["reason"]},
		})
	}
	return asObject(withoutDefaults("result", map[string]any{
		keyStatus: stateRejected, keyParticipantAddress: input.ParticipantAddress, keyEpisodeID: episode, keyActionInstanceID: input.ActionInstanceID,
		keyActionContractAddress: input.ActionContractAddress, keyObservationPoint: point, "preconditions": preconditions,
		"failure_class": "precondition_unsatisfied", keyDiagnostics: reasons,
	}))
}

// rejectedTemporalEvents are the portable binding events of a rejected attempt.
func rejectedTemporalEvents(input runtimecontract.ParticipantActionInput, episode string, outcome map[string]any, assessments []map[string]any, now string) []any {
	contexts := make([]any, len(input.TemporalContexts))
	for i, context := range input.TemporalContexts {
		contexts[i] = context.Document()
	}
	common := func(kind, phase string) map[string]any {
		return map[string]any{keyEventType: kind, keyTimestamp: now, keyParticipantAddress: input.ParticipantAddress, keyEpisodeID: episode,
			keyActionInstanceID: input.ActionInstanceID, keyActionContractAddress: input.ActionContractAddress,
			keyLifecyclePhase: phase, "phase_realization": "runtime_mediated", "temporal_contexts": contexts}
	}
	identity := asObject(asObject(input.ImplementationSelection.Document())["implementation_identity"])
	post := bindingPostStateDigest(input)
	attempted := common(eventActionAttempted, "selection_or_admission")
	attempted["actor_provenance"] = "participant-implementation:" + textOf(identity["name"]) + "@" + textOf(identity["version"])
	attempted["admission_disposition"] = stateRejected
	committed := common("state_transition_recorded", "state_update_commit")
	committed["state_transition_kind"], committed[keyPostStateDigest] = "participant_temporal_rejected", post
	observed := common("observation_emitted", "observation_emission")
	observed[keyObservationBoundaryAddress], observed["observation_status"], observed[keyPostStateDigest] = input.ObservationBoundaryAddress, observationTerminal, post
	observed["action_result"], observed["temporal_assessments"] = outcome, withoutDefaults("assessment", toAny(assessments))
	details := map[string]any{}
	for key, refs := range map[string][]string{"visible_refs": input.VisibleRefs, "disclosed_refs": input.DisclosedRefs, keyEvidenceRefs: input.EvidenceRefs} {
		if len(refs) > 0 {
			details[key] = refs
		}
	}
	if len(details) > 0 {
		observed["details"] = details
	}
	return []any{attempted, committed, observed}
}

func textOf(value any) string {
	text, _ := value.(string)
	return text
}

func toAny(assessments []map[string]any) []any {
	items := make([]any, len(assessments))
	for i, assessment := range assessments {
		items[i] = assessment
	}
	return items
}

// bindingPostStateDigest is the reference digest of an admitted participant action binding.
func bindingPostStateDigest(input runtimecontract.ParticipantActionInput) string {
	parts := append([]string{input.ParticipantAddress, input.ActionContractAddress, input.ObservationBoundaryAddress, input.ActionInstanceID}, input.TargetAddresses...)
	scope, generation := "", ""
	if input.ExecutionScopeRef != nil {
		scope = *input.ExecutionScopeRef
	}
	if input.ExecutionGeneration != nil {
		generation = strconv.FormatInt(*input.ExecutionGeneration, 10)
	}
	return digest.SHA256([]byte(strings.Join(append(parts, scope, generation), "|")))
}

// appendBehaviorEvents returns a copy of the snapshot with events appended to one participant history.
func appendBehaviorEvents(snapshot binding.RuntimeSnapshotV1, participant string, events []any) (binding.RuntimeSnapshotV1, error) {
	next, err := isolatedSnapshot(snapshot)
	if err != nil {
		return snapshot, err
	}
	histories := ensuredRows(&next.ParticipantBehaviorHistory)
	history := histories[participant]
	added := history[:0:0]
	if err = encodeTo(events, &added); err != nil {
		return snapshot, err
	}
	histories[participant] = append(slices.Clone(history), added...)
	return next, setField(&next.ParticipantBehaviorHistory, histories)
}

// assessDispatchedTemporal attaches the runtime assessments to the terminal
// observation. It never changes the native outcome; an unmet guarantee fails the action.
func (p *runtimeOwner) assessDispatchedTemporal(input runtimecontract.ParticipantActionInput, proposed runtimecontract.ParticipantActionApplyResult, clock binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionApplyResult, error) {
	if len(sharedTimeContexts(input)) == 0 {
		return proposed, nil
	}
	if proposed.ActionResult == nil {
		return proposed, executionEvidenceMismatch()
	}
	native := []admission.Fragment{}
	for _, proof := range asList(asObject(proposed.ActionResult.Document())["temporal_evidence"]) {
		fragment, err := admission.AdmitFragment(p.validator, admission.ParticipantTemporalEvidence, proof, snapshotLimits())
		if err != nil {
			return proposed, executionEvidenceMismatch()
		}
		native = append(native, fragment)
	}
	assessments, err := p.assessTemporal(input, native, clock, true)
	if err != nil {
		return proposed, err
	}
	if proposed.Snapshot, err = withTerminalAssessments(proposed.Snapshot, input.ParticipantAddress, assessments); err != nil {
		return proposed, err
	}
	if !slices.ContainsFunc(assessments, func(assessment map[string]any) bool { return assessment[keyStatus] != temporalMet }) {
		return proposed, nil
	}
	proposed.Success = false
	proposed.Diagnostics = append(slices.Clone(proposed.Diagnostics), temporalDiagnostic(input.ParticipantAddress))
	return proposed, nil
}

func asList(value any) []any {
	items, _ := value.([]any)
	return items
}

// withTerminalAssessments returns a copy of the snapshot whose last participant event carries the assessments.
func withTerminalAssessments(snapshot binding.RuntimeSnapshotV1, participant string, assessments []map[string]any) (binding.RuntimeSnapshotV1, error) {
	next, err := isolatedSnapshot(snapshot)
	if err != nil {
		return snapshot, err
	}
	histories := ensuredRows(&next.ParticipantBehaviorHistory)
	history := slices.Clone(histories[participant])
	if len(history) == 0 {
		return snapshot, executionEvidenceMismatch()
	}
	terminal, err := transportObject(history[len(history)-1])
	if err != nil {
		return snapshot, err
	}
	terminal["temporal_assessments"] = withoutDefaults("assessment", toAny(assessments))
	if err = encodeTo(terminal, &history[len(history)-1]); err != nil {
		return snapshot, err
	}
	histories[participant] = history
	return next, setField(&next.ParticipantBehaviorHistory, histories)
}

// temporalGuaranteesMet reports whether every bound guarantee of the attempt
// is met. A missed or indeterminate guarantee never authorizes a native retry.
func temporalGuaranteesMet(input runtimecontract.ParticipantActionInput, snapshot binding.RuntimeSnapshotV1) bool {
	if len(sharedTimeContexts(input)) == 0 {
		return true
	}
	histories, _ := snapshot.ParticipantBehaviorHistory.Value()
	history := histories[input.ParticipantAddress]
	if len(history) == 0 {
		return false
	}
	terminal, err := transportObject(history[len(history)-1])
	assessments := asList(terminal["temporal_assessments"])
	return err == nil && len(assessments) > 0 && !slices.ContainsFunc(assessments, func(assessment any) bool { return asObject(assessment)[keyStatus] != temporalMet })
}
