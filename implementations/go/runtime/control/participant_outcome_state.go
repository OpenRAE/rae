package control

import (
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// The outcome producer ports ACT-618 local-state production. The shared
// runtime-state rules own the projection and the replay.
const (
	outcomeHistory            = "participant_outcome_history"
	outcomeReportVersion      = "2.0.0"
	outcomeAbsent             = "absent"
	outcomeExtensionPolicy    = "closed"
	behaviorSpecificationKind = "behavior-specification"
)

func outcomeInvalid() error {
	return fault.New(fault.InvalidInput, "runtime-participant-outcome-invalid", nil)
}

// outcomeRule holds the compiled rule facts that outcome production reads.
type outcomeRule struct {
	Address      string          `json:"-"`
	Spec         json.RawMessage `json:"spec"`
	SourceLayers []string        `json:"source_layers"`
	SourceRefs   []string        `json:"source_refs"`
}

// outcomeReport is the part of a stored report that production reads.
type outcomeReport struct {
	EventID  string `json:"event_id"`
	Revision int64  `json:"revision"`
}

// behaviorEvents returns the recorded behavior history of one participant.
func behaviorEvents(snapshot map[string]any, participant string) ([]json.RawMessage, error) {
	behaviors, _ := snapshot[behaviorHistory].(map[string]any)
	history, _ := behaviors[participant].([]any)
	events := make([]json.RawMessage, 0, len(history))
	for _, event := range history {
		raw, err := json.Marshal(event)
		if err != nil {
			return nil, outcomeInvalid()
		}
		events = append(events, raw)
	}
	return events, nil
}

// requireOutcomeHistory validates every stored report by replay. Each report
// must follow its predecessor and agree with the recorded behavior cut.
func requireOutcomeHistory(snapshot binding.RuntimeSnapshotV1) error {
	raw, err := json.Marshal(snapshot)
	if err != nil || runtimecontract.CheckParticipantOutcomeHistory(raw) != nil {
		return outcomeInvalid()
	}
	return nil
}

// outcomeReports returns the stored reports of one participant outcome.
func outcomeReports(snapshot map[string]any, participant, episode, outcome string) ([]map[string]any, error) {
	histories, _ := snapshot[outcomeHistory].(map[string]any)
	stored, _ := histories[participant].([]any)
	reports := []map[string]any{}
	for _, raw := range stored {
		report, ok := raw.(map[string]any)
		if !ok {
			return nil, outcomeInvalid()
		}
		if report[keyEpisodeID] == episode && report["outcome_id"] == outcome {
			reports = append(reports, report)
		}
	}
	return reports, nil
}

func outcomeHead(snapshot map[string]any, participant, episode, outcome string) (*outcomeReport, error) {
	reports, err := outcomeReports(snapshot, participant, episode, outcome)
	if err != nil || len(reports) == 0 {
		return nil, err
	}
	var head outcomeReport
	if encodeTo(reports[len(reports)-1], &head) != nil {
		return nil, outcomeInvalid()
	}
	return &head, nil
}

// requireLiveOutcomeEpisode requires the exact running episode of the request.
func requireLiveOutcomeEpisode(snapshot binding.RuntimeSnapshotV1, request ParticipantOutcomeRequest) error {
	episodes, _ := snapshot.ParticipantEpisodeResults.Value()
	state, found := episodes[request.ParticipantAddress]
	participant, _ := state.ParticipantAddress.Value()
	if !found || participant != request.ParticipantAddress {
		return provider.ErrConflict
	}
	episode, _ := state.EpisodeId.Value()
	status, _ := state.Status.Value()
	if episode != request.EpisodeID || status != stateRunning {
		return provider.ErrConflict
	}
	return nil
}

// outcomeProduction holds the facts of one report that the caller supplies.
type outcomeProduction struct {
	timestamp, actor, scope string
}

// outcomeReportDocument is the complete reference model form of one report.
// The reference model publishes each default field.
type outcomeReportDocument struct {
	EventID               string                                             `json:"event_id"`
	SchemaName            string                                             `json:"schema_name"`
	SchemaVersion         string                                             `json:"schema_version"`
	EventType             string                                             `json:"event_type"`
	ExtensionPolicy       string                                             `json:"extension_policy"`
	OccurredAt            string                                             `json:"occurred_at"`
	RecordedAt            string                                             `json:"recorded_at"`
	IngestedAt            string                                             `json:"ingested_at"`
	ClockAuthority        string                                             `json:"clock_authority"`
	OrderingBasis         string                                             `json:"ordering_basis"`
	ActorRef              string                                             `json:"actor_ref"`
	ProducerRef           string                                             `json:"producer_ref"`
	AuthorizationScope    string                                             `json:"authorization_scope"`
	Participant           string                                             `json:"participant_address"`
	Episode               string                                             `json:"episode_id"`
	OutcomeID             string                                             `json:"outcome_id"`
	Rule                  string                                             `json:"interpretation_rule_ref"`
	RuleDigest            string                                             `json:"rule_digest"`
	RuleSpec              map[string]any                                     `json:"rule_spec"`
	Revision              int64                                              `json:"revision"`
	Predecessor           *string                                            `json:"predecessor_event_ref"`
	HistoryLength         int                                                `json:"behavior_history_length"`
	HistoryDigest         string                                             `json:"behavior_history_digest"`
	ObservationRefs       []runtimecontract.ParticipantOutcomeObservationRef `json:"observation_refs"`
	Excluded              []string                                           `json:"excluded_observation_refs"`
	CorrectionBasis       *string                                            `json:"correction_basis"`
	Category              string                                             `json:"category"`
	Attainment            string                                             `json:"attainment"`
	Knowledge             string                                             `json:"knowledge"`
	Freshness             string                                             `json:"freshness"`
	EvidenceRefs          []string                                           `json:"evidence_refs"`
	ProvenanceRefs        []string                                           `json:"provenance_refs"`
	Confidence            any                                                `json:"confidence"`
	EventClassification   any                                                `json:"event_classification"`
	GranularMarkings      map[string]any                                     `json:"granular_markings"`
	LogicalOrderRef       any                                                `json:"logical_order_ref"`
	MarkingDefinitionRefs []any                                              `json:"marking_definition_refs"`
	Markings              []any                                              `json:"markings"`
	ObjectMarkingRefs     []any                                              `json:"object_marking_refs"`
	PredecessorEventRefs  []any                                              `json:"predecessor_event_refs"`
	RawDataIntegrity      any                                                `json:"raw_data_integrity"`
	RedactionPolicyRef    any                                                `json:"redaction_policy_ref"`
	SequenceNumber        any                                                `json:"sequence_number"`
	SourcePipeline        any                                                `json:"source_pipeline"`
	SourceRawRef          any                                                `json:"source_raw_ref"`
	SourceRecordRef       any                                                `json:"source_record_ref"`
	SourceStatus          any                                                `json:"source_status"`
	SourceSystemRef       any                                                `json:"source_system_ref"`
	StateRelationships    []any                                              `json:"state_relationships"`
	TemporalContext       any                                                `json:"temporal_context"`
}

// interpretOutcomeCut reads the predecessor report and interprets the
// recorded behavior history of the request episode.
func interpretOutcomeCut(snapshot binding.RuntimeSnapshotV1, rule outcomeRule, request ParticipantOutcomeRequest) (*outcomeReport, runtimecontract.ParticipantOutcomeProjection, int, error) {
	document, err := transportObject(snapshot)
	if err != nil {
		return nil, runtimecontract.ParticipantOutcomeProjection{}, 0, err
	}
	previous, err := outcomeHead(document, request.ParticipantAddress, request.EpisodeID, request.OutcomeID)
	if err != nil {
		return nil, runtimecontract.ParticipantOutcomeProjection{}, 0, err
	}
	if previous == nil && request.ExpectedRevision != 0 || previous != nil && request.ExpectedRevision != previous.Revision {
		return nil, runtimecontract.ParticipantOutcomeProjection{}, 0, provider.ErrConflict
	}
	history, err := behaviorEvents(document, request.ParticipantAddress)
	if err != nil {
		return nil, runtimecontract.ParticipantOutcomeProjection{}, 0, err
	}
	projection, err := runtimecontract.ProjectParticipantOutcome(rule.Spec, history, request.ParticipantAddress, request.EpisodeID, request.ExcludedObservationRefs)
	if err != nil {
		return nil, runtimecontract.ParticipantOutcomeProjection{}, 0, outcomeInvalid()
	}
	return previous, projection, len(history), nil
}

// produceParticipantOutcome prepares one report. It does not change the
// snapshot or any durable state.
func (p *runtimeOwner) produceParticipantOutcome(snapshot binding.RuntimeSnapshotV1, rule outcomeRule,
	request ParticipantOutcomeRequest, production outcomeProduction) (map[string]any, error) {
	if err := requireLiveOutcomeEpisode(snapshot, request); err != nil {
		return nil, err
	}
	previous, cut, length, err := interpretOutcomeCut(snapshot, rule, request)
	if err != nil {
		return nil, err
	}
	provenance := []string{rule.Address}
	if request.CorrectionBasis != nil {
		provenance = append(provenance, *request.CorrectionBasis)
	}
	var predecessor *string
	if previous != nil {
		predecessor = &previous.EventID
	}
	raw, err := json.Marshal(outcomeReportDocument{
		EventID: request.EventID, SchemaName: "raes.participant_runtime.outcome_report", SchemaVersion: outcomeReportVersion,
		EventType: "participant_outcome_report", ExtensionPolicy: outcomeExtensionPolicy,
		OccurredAt: production.timestamp, RecordedAt: production.timestamp, IngestedAt: production.timestamp,
		ClockAuthority: "control-plane", OrderingBasis: "control_plane_order",
		ActorRef: production.actor, ProducerRef: "runtime:participant-outcome", AuthorizationScope: production.scope,
		Participant: request.ParticipantAddress, Episode: request.EpisodeID, OutcomeID: request.OutcomeID,
		Rule: rule.Address, RuleDigest: cut.RuleDigest, RuleSpec: cut.Rule,
		Revision: request.ExpectedRevision + 1, Predecessor: predecessor,
		HistoryLength: length, HistoryDigest: cut.HistoryDigest,
		ObservationRefs: cut.ObservationRefs, Excluded: append([]string{}, request.ExcludedObservationRefs...),
		CorrectionBasis: request.CorrectionBasis, Category: cut.Category,
		Attainment: cut.Attainment, Knowledge: cut.Knowledge, Freshness: "current_at_recorded_cut",
		EvidenceRefs: cut.EvidenceRefs, ProvenanceRefs: provenance,
		GranularMarkings: map[string]any{}, MarkingDefinitionRefs: []any{}, Markings: []any{},
		ObjectMarkingRefs: []any{}, PredecessorEventRefs: []any{}, StateRelationships: []any{},
	})
	if err != nil {
		return nil, outcomeInvalid()
	}
	return p.checkedOutcomeReport(raw)
}

// checkedOutcomeReport validates the report contract. The replay of the
// following snapshot checks the revision chain.
func (p *runtimeOwner) checkedOutcomeReport(raw json.RawMessage) (map[string]any, error) {
	if _, err := p.validator.Validate("participant-outcome-report-v2", raw, snapshotLimits(), nil); err != nil {
		return nil, outcomeInvalid()
	}
	report, err := transportObject(raw)
	if err != nil {
		return nil, outcomeInvalid()
	}
	return report, nil
}

// currentParticipantOutcome returns the latest report of the live episode and
// its freshness. A reset episode has no current report.
func currentParticipantOutcome(snapshot binding.RuntimeSnapshotV1, participant, outcome string) (map[string]any, string, error) {
	episodes, _ := snapshot.ParticipantEpisodeResults.Value()
	episode, _ := episodes[participant].EpisodeId.Value()
	document, err := transportObject(snapshot)
	if err != nil {
		return nil, "", err
	}
	reports, err := outcomeReports(document, participant, episode, outcome)
	if err != nil || len(reports) == 0 {
		return nil, outcomeAbsent, err
	}
	report := reports[len(reports)-1]
	history, err := behaviorEvents(document, participant)
	if err != nil {
		return nil, "", err
	}
	digest, err := runtimecontract.ParticipantBehaviorHistoryDigest(history)
	if err != nil {
		return nil, "", outcomeInvalid()
	}
	if digest == report["behavior_history_digest"] {
		return report, "current", nil
	}
	return report, "stale", nil
}
