package runtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

// The outcome rules port the ACT-618 local-state projection and its
// append-only replay. They read only recorded participant observations and
// a compiled SEM-215 rule.
const (
	outcomeUndetermined = "undetermined"
	outcomeWithheld     = "withheld"
)

var errOutcome = errors.New("runtime: invalid participant outcome")

// ParticipantOutcomeObservationRef is the report reference to one terminal observation.
type ParticipantOutcomeObservationRef struct {
	ActionInstanceID string `json:"action_instance_id"`
	ObservationPoint string `json:"observation_point"`
	ContentDigest    string `json:"content_digest"`
}

// ParticipantOutcomeProjection is the local outcome state that one compiled rule gives
// at one recorded behavior history cut.
type ParticipantOutcomeProjection struct {
	// Rule is the rule in its reference model form, with each default.
	Rule            map[string]any
	RuleDigest      string
	Category        string
	HistoryDigest   string
	ObservationRefs []ParticipantOutcomeObservationRef
	Attainment      string
	Knowledge       string
	EvidenceRefs    []string
}

type outcomeSource struct {
	SourceID     string   `json:"source_id"`
	Ref          string   `json:"ref"`
	EvidenceRefs []string `json:"evidence_refs"`
}

type outcomeCriterion struct {
	SourceID string `json:"source_id"`
	EffectID string `json:"effect_id"`
}

// outcomeSpec is the projection that the producer reads from a normalized rule.
type outcomeSpec struct {
	Sources []outcomeSource `json:"source_bindings"`
	Local   *struct {
		Category string             `json:"category"`
		Criteria []outcomeCriterion `json:"criteria"`
	} `json:"local_outcome"`
}

// outcomeEvent is the typed view of one normalized behavior history event.
type outcomeEvent struct {
	ActionID string `json:"action_instance_id"`
	Action   string `json:"action_contract_address"`
	Result   *struct {
		Participant string `json:"participant_address"`
		Episode     string `json:"episode_id"`
		ActionID    string `json:"action_instance_id"`
		Action      string `json:"action_contract_address"`
		Point       string `json:"observation_point"`
		Status      string `json:"status"`
		Effects     []struct {
			ID       string   `json:"effect_id"`
			Class    string   `json:"effect_class"`
			Evidence []string `json:"evidence_refs"`
		} `json:"effects"`
	} `json:"action_result"`
}

type outcomeObservation struct {
	event outcomeEvent
	ref   ParticipantOutcomeObservationRef
}

// outcomeReport is the projection of a stored report that replay reads.
type outcomeReport struct {
	EventID         string                             `json:"event_id"`
	Participant     string                             `json:"participant_address"`
	Episode         string                             `json:"episode_id"`
	OutcomeID       string                             `json:"outcome_id"`
	Rule            string                             `json:"interpretation_rule_ref"`
	RuleDigest      string                             `json:"rule_digest"`
	RuleSpec        json.RawMessage                    `json:"rule_spec"`
	Revision        int64                              `json:"revision"`
	Predecessor     *string                            `json:"predecessor_event_ref"`
	Excluded        []string                           `json:"excluded_observation_refs"`
	CutLength       int64                              `json:"behavior_history_length"`
	CutDigest       string                             `json:"behavior_history_digest"`
	ObservationRefs []ParticipantOutcomeObservationRef `json:"observation_refs"`
	Attainment      string                             `json:"attainment"`
	Knowledge       string                             `json:"knowledge"`
	EvidenceRefs    []string                           `json:"evidence_refs"`
}

// commitment returns the SHA-256 digest of the canonical JSON form of a value.
func commitment(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", errOutcome
	}
	canonical, err := canonjson.JCS(raw)
	if err != nil {
		return "", errOutcome
	}
	return digest.SHA256(canonical), nil
}

// fillOutcomeDefaults adds each absent list as empty and each absent value as null.
func fillOutcomeDefaults(document map[string]any, lists []string, nulls ...string) {
	for _, key := range lists {
		if _, present := document[key]; !present {
			document[key] = []any{}
		}
	}
	for _, key := range nulls {
		if _, present := document[key]; !present {
			document[key] = nil
		}
	}
}

// fillOutcomeBindings fills the defaults of each binding in one rule list.
func fillOutcomeBindings(rule map[string]any, name string, lists []string, nulls ...string) error {
	bindings, _ := rule[name].([]any)
	for _, item := range bindings {
		document, ok := item.(map[string]any)
		if !ok {
			return errOutcome
		}
		fillOutcomeDefaults(document, lists, nulls...)
	}
	return nil
}

// normalizedOutcomeRule returns the reference model form of a compiled rule
// specification. The form fills each declared default, so the rule digest
// does not depend on omitted defaults.
func normalizedOutcomeRule(raw json.RawMessage) (map[string]any, outcomeSpec, error) {
	var rule map[string]any
	if decode(raw, &rule) != nil || rule == nil {
		return nil, outcomeSpec{}, errOutcome
	}
	fillOutcomeDefaults(rule, []string{memberDiagnostics}, "local_outcome")
	if fillOutcomeBindings(rule, "source_bindings", []string{memberEvidenceRefs, "provenance_refs", memberDiagnostics}) != nil ||
		fillOutcomeBindings(rule, "target_bindings", []string{memberEvidenceRefs, "limitations", memberDiagnostics}, "governance_ref") != nil {
		return nil, outcomeSpec{}, errOutcome
	}
	encoded, err := json.Marshal(rule)
	if err != nil {
		return nil, outcomeSpec{}, errOutcome
	}
	var spec outcomeSpec
	if json.Unmarshal(encoded, &spec) != nil || spec.Local == nil || len(spec.Local.Criteria) == 0 {
		return nil, outcomeSpec{}, errOutcome
	}
	return rule, spec, nil
}

// behaviorEvents decodes a history and fills the model defaults of each event.
func behaviorEvents(history []json.RawMessage) ([]map[string]any, error) {
	events := make([]map[string]any, 0, len(history))
	for _, raw := range history {
		var event map[string]any
		if decode(raw, &event) != nil || event == nil {
			return nil, errOutcome
		}
		NormalizeParticipantBehaviorEvent(event)
		events = append(events, event)
	}
	return events, nil
}

// ParticipantBehaviorHistoryDigest hashes the normalized contract form of one
// participant behavior history. The digest does not depend on omitted
// defaults.
func ParticipantBehaviorHistoryDigest(history []json.RawMessage) (string, error) {
	events, err := behaviorEvents(history)
	if err != nil {
		return "", err
	}
	return commitment(events)
}

// outcomeObservations resolves the terminal observations of one episode. Each
// event must bind the participant, and each nested action result must bind
// the same participant, episode and action.
func outcomeObservations(events []map[string]any, participant, episode string) ([]outcomeObservation, error) {
	observations := []outcomeObservation{}
	seen := map[string]bool{}
	for _, event := range events {
		observation, err := outcomeObservationOf(event, participant, episode)
		if err != nil {
			return nil, err
		}
		if observation == nil {
			continue
		}
		if seen[observation.ref.ObservationPoint] {
			return nil, errOutcome
		}
		seen[observation.ref.ObservationPoint] = true
		observations = append(observations, *observation)
	}
	return observations, nil
}

// outcomeObservationOf returns the terminal observation of one event, or nil
// for an event that has no terminal observation of the episode.
func outcomeObservationOf(document map[string]any, participant, episode string) (*outcomeObservation, error) {
	if document["participant_address"] != participant {
		return nil, errOutcome
	}
	if document["episode_id"] != episode || document["event_type"] != "observation_emitted" {
		return nil, nil //nolint:nilnil // The event is not a terminal observation of the episode.
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		return nil, errOutcome
	}
	var event outcomeEvent
	if json.Unmarshal(encoded, &event) != nil {
		return nil, errOutcome
	}
	result := event.Result
	if result == nil {
		return nil, nil //nolint:nilnil // An event without an action result has no observation.
	}
	if result.Participant != participant || result.Episode != episode || result.ActionID != event.ActionID || result.Action != event.Action {
		return nil, errOutcome
	}
	content, err := commitment(document)
	if err != nil {
		return nil, err
	}
	return &outcomeObservation{event: event,
		ref: ParticipantOutcomeObservationRef{ActionInstanceID: result.ActionID, ObservationPoint: result.Point, ContentDigest: content}}, nil
}

// outcomeState applies every criterion to explicit effect evidence. It uses
// no status propagation and no arrival order.
func outcomeState(spec outcomeSpec, observations []outcomeObservation, excluded []string) (string, string, []string, error) {
	sources := make(map[string]outcomeSource, len(spec.Sources))
	for _, source := range spec.Sources {
		sources[source.SourceID] = source
	}
	values := make([]map[bool]bool, 0, len(spec.Local.Criteria))
	evidence := map[string]bool{}
	withheld := false
	for _, criterion := range spec.Local.Criteria {
		source, found := sources[criterion.SourceID]
		if !found {
			return "", "", nil, errOutcome
		}
		observed, hidden, err := criterionObservations(criterion, source, observations, excluded, evidence)
		if err != nil {
			return "", "", nil, err
		}
		withheld = withheld || hidden
		values = append(values, observed)
	}
	attainment, knowledge := outcomeAttainment(values, withheld)
	refs := make([]string, 0, len(evidence))
	for ref := range evidence {
		refs = append(refs, ref)
	}
	slices.Sort(refs)
	return attainment, knowledge, refs, nil
}

// criterionObservations applies one criterion to the observations of its
// source action. It reports whether a source observation is withheld.
func criterionObservations(criterion outcomeCriterion, source outcomeSource, observations []outcomeObservation,
	excluded []string, evidence map[string]bool) (map[bool]bool, bool, error) {
	action, err := address.Render("participant", "action-contract", source.Ref)
	if err != nil {
		return nil, false, errOutcome
	}
	observed, withheld := map[bool]bool{}, false
	for _, observation := range observations {
		result := observation.event.Result
		if slices.Contains(excluded, observation.ref.ObservationPoint) || result.Action != action {
			continue
		}
		if result.Status == outcomeWithheld {
			withheld = true
			continue
		}
		criterionEvidence(criterion, source, observation, observed, evidence)
	}
	return observed, withheld, nil
}

// criterionEvidence records each effect of one observation that the source
// admits by evidence. The observed key is true for a positive effect.
func criterionEvidence(criterion outcomeCriterion, source outcomeSource, observation outcomeObservation, observed map[bool]bool, evidence map[string]bool) {
	for _, effect := range observation.event.Result.Effects {
		if effect.ID != criterion.EffectID || effect.Class == "unknown_effect" {
			continue
		}
		admitted := false
		for _, ref := range effect.Evidence {
			if slices.Contains(source.EvidenceRefs, ref) {
				evidence[ref], admitted = true, true
			}
		}
		if admitted {
			observed[effect.Class != "no_effect"] = true
		}
	}
}

func outcomeAttainment(values []map[bool]bool, withheld bool) (string, string) {
	positive, known := 0, 0
	for _, value := range values {
		if len(value) > 1 {
			return outcomeUndetermined, "conflicting"
		}
		if len(value) == 1 {
			known++
			if value[true] {
				positive++
			}
		}
	}
	if withheld {
		return outcomeUndetermined, outcomeWithheld
	}
	knowledge := "unknown"
	if known == len(values) {
		knowledge = "supported"
	}
	switch {
	case positive == len(values):
		return "attained", knowledge
	case positive > 0:
		return "partial", knowledge
	case known == len(values):
		return "not_attained", knowledge
	default:
		return outcomeUndetermined, knowledge
	}
}

// ProjectParticipantOutcome interprets one participant behavior history cut with one
// compiled outcome rule. Each event of the history must bind the
// participant. Excluded observation points do not count as evidence.
func ProjectParticipantOutcome(rule json.RawMessage, history []json.RawMessage, participant, episode string, excluded []string) (ParticipantOutcomeProjection, error) {
	events, err := behaviorEvents(history)
	if err != nil {
		return ParticipantOutcomeProjection{}, err
	}
	return projectOutcome(rule, events, participant, episode, excluded)
}

func projectOutcome(rule json.RawMessage, events []map[string]any, participant, episode string, excluded []string) (ParticipantOutcomeProjection, error) {
	normalized, spec, err := normalizedOutcomeRule(rule)
	if err != nil {
		return ParticipantOutcomeProjection{}, err
	}
	projection := ParticipantOutcomeProjection{Rule: normalized, Category: spec.Local.Category}
	if projection.RuleDigest, err = commitment(normalized); err != nil {
		return ParticipantOutcomeProjection{}, err
	}
	if projection.HistoryDigest, err = commitment(events); err != nil {
		return ParticipantOutcomeProjection{}, err
	}
	observations, err := outcomeObservations(events, participant, episode)
	if err != nil {
		return ParticipantOutcomeProjection{}, err
	}
	projection.ObservationRefs = make([]ParticipantOutcomeObservationRef, 0, len(observations))
	for _, observation := range observations {
		projection.ObservationRefs = append(projection.ObservationRefs, observation.ref)
	}
	projection.Attainment, projection.Knowledge, projection.EvidenceRefs, err = outcomeState(spec, observations, excluded)
	if err != nil {
		return ParticipantOutcomeProjection{}, err
	}
	return projection, nil
}

// requireOutcomePredecessor checks the append-only revision chain of one outcome.
func requireOutcomePredecessor(report outcomeReport, previous *outcomeReport) error {
	revision, predecessor := int64(0), (*string)(nil)
	if previous != nil {
		revision, predecessor = previous.Revision, &previous.EventID
	}
	if report.Revision != revision+1 || (predecessor == nil) != (report.Predecessor == nil) ||
		predecessor != nil && *predecessor != *report.Predecessor {
		return errOutcome
	}
	if previous == nil {
		return nil
	}
	if report.Rule != previous.Rule || report.RuleDigest != previous.RuleDigest || report.CutLength < previous.CutLength {
		return errOutcome
	}
	for _, ref := range previous.Excluded {
		if !slices.Contains(report.Excluded, ref) {
			return errOutcome
		}
	}
	return nil
}

// replayOutcomeReport projects the recorded cut of one report again and
// requires the stored state, references and evidence.
func replayOutcomeReport(report outcomeReport, events []map[string]any) error {
	if report.CutLength < 0 || report.CutLength > int64(len(events)) {
		return errOutcome
	}
	projection, err := projectOutcome(report.RuleSpec, events[:report.CutLength], report.Participant, report.Episode, report.Excluded)
	if err != nil || projection.HistoryDigest != report.CutDigest || projection.RuleDigest != report.RuleDigest ||
		!slices.Equal(projection.ObservationRefs, report.ObservationRefs) || projection.Attainment != report.Attainment ||
		projection.Knowledge != report.Knowledge || !slices.Equal(projection.EvidenceRefs, report.EvidenceRefs) {
		return errOutcome
	}
	return nil
}

// outcomeHistories is the part of a runtime snapshot that outcome replay reads.
type outcomeHistories struct {
	Outcomes  map[string][]json.RawMessage `json:"participant_outcome_history"`
	Behaviors map[string][]json.RawMessage `json:"participant_behavior_history"`
}

// CheckParticipantOutcomeHistory replays each participant outcome report of
// a runtime snapshot against its recorded behavior history cut and its
// predecessor. The snapshot must have passed the bounded
// runtime-snapshot-v1 contract check. Event identities are unique across
// participants.
func CheckParticipantOutcomeHistory(snapshot []byte) error {
	var histories outcomeHistories
	if decode(snapshot, &histories) != nil {
		return outcomeHistoryInvalid()
	}
	seen := map[string]bool{}
	for participant, reports := range histories.Outcomes {
		events, err := behaviorEvents(histories.Behaviors[participant])
		if err != nil {
			return outcomeHistoryInvalid()
		}
		heads := map[[2]string]*outcomeReport{}
		for _, raw := range reports {
			var report outcomeReport
			if json.Unmarshal(raw, &report) != nil || report.Participant != participant || seen[report.EventID] {
				return outcomeHistoryInvalid()
			}
			seen[report.EventID] = true
			key := [2]string{report.Episode, report.OutcomeID}
			if requireOutcomePredecessor(report, heads[key]) != nil || replayOutcomeReport(report, events) != nil {
				return outcomeHistoryInvalid()
			}
			heads[key] = &report
		}
	}
	return nil
}

func outcomeHistoryInvalid() error {
	return fault.New(fault.EvidenceIntegrity, "runtime-participant-outcome-history-invalid", nil)
}

// decode reads a JSON document with exact numbers.
func decode(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode(target)
}
