package main

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

type observerFlowFixture struct {
	Relation                binding.ParticipantFlowControlRelationV1 `json:"Relation"`
	Profile                 json.RawMessage                          `json:"Profile"`
	Plane                   json.RawMessage                          `json:"Plane"`
	Manifest                json.RawMessage                          `json:"Manifest"`
	ImplementationSelection json.RawMessage                          `json:"ImplementationSelection"`
	Selection               admission.FlowActionSelection            `json:"Selection"`
	Sources                 map[string]json.RawMessage               `json:"Sources"`
	Cuts                    map[string]json.RawMessage               `json:"Cuts"`
	Crossings               []json.RawMessage                        `json:"Crossings"`
	Subjects                []json.RawMessage                        `json:"Subjects"`
	Policies                []json.RawMessage                        `json:"Policies"`
	Controls                []json.RawMessage                        `json:"Controls"`
	Declarations            []admission.ControlDeclaration           `json:"Declarations"`
	Authorities             []admission.FlowReleaseAuthority         `json:"Authorities"`
	Sink                    admission.FlowSink                       `json:"Sink"`
	Evidence                []string                                 `json:"Evidence"`
	Authority               []string                                 `json:"Authority"`
	ActionResolution        admission.FlowActionResolution           `json:"ActionResolution"`
	CapabilityResolution    admission.FlowCapabilityResolution       `json:"CapabilityResolution"`
	HistoryResolution       admission.FlowHistoryResolution          `json:"HistoryResolution"`
	ActionEvidence          []string                                 `json:"ActionEvidence"`
	ActionBoundaryEvidence  []string                                 `json:"ActionBoundaryEvidence"`
	ObservationBoundary     string                                   `json:"ObservationBoundary"`
}
type observerFlowContext struct {
	fixture  observerFlowFixture
	snapshot admission.FlowControlSnapshot
}

func (c observerFlowContext) CrossingOccurrences() [][]byte {
	return observerByteRows(c.fixture.Crossings)
}
func (c observerFlowContext) CrossingSubjects() [][]byte      { return observerByteRows(c.fixture.Subjects) }
func (c observerFlowContext) CrossingPolicies() [][]byte      { return observerByteRows(c.fixture.Policies) }
func (c observerFlowContext) CrossingEvidenceRefs() []string  { return c.fixture.Evidence }
func (c observerFlowContext) CrossingAuthorityRefs() []string { return c.fixture.Authority }
func (c observerFlowContext) ControlOccurrences() [][]byte {
	return observerByteRows(c.fixture.Controls)
}
func (c observerFlowContext) ControlDeclarations() []admission.ControlDeclaration {
	return c.fixture.Declarations
}
func (c observerFlowContext) ControlTargets() []admission.ControlTarget          { return nil }
func (c observerFlowContext) FlowControlSnapshot() admission.FlowControlSnapshot { return c.snapshot }
func observerByteRows(rows []json.RawMessage) [][]byte {
	out := make([][]byte, len(rows))
	for i, row := range rows {
		out[i] = row
	}
	return out
}
func observerByteMap(rows map[string]json.RawMessage) map[string][]byte {
	out := make(map[string][]byte, len(rows))
	for k, v := range rows {
		out[k] = v
	}
	return out
}

type observerFlowResolver struct {
	template   json.RawMessage
	deny       bool
	resolution control.FlowSinkResolution
	calls      int
}

func (r *observerFlowResolver) ResolveFlowSinkDecision(_ context.Context, request control.FlowSinkRequest) (control.FlowSinkResolution, error) {
	r.calls++
	raw, err := json.Marshal(request.Crossing.Decision)
	if err != nil {
		return control.FlowSinkResolution{}, err
	}
	var envelope struct {
		Occurrence struct {
			Decision string `json:"decision_id"`
		} `json:"occurrence"`
	}
	if err = observerDecode(raw, &envelope); err != nil {
		return control.FlowSinkResolution{}, err
	}
	adapted := strings.NewReplacer("participants.red.operator", request.Intent.ParticipantAddress, "episode-1", request.Intent.EpisodeID, "audience:red-operator", request.Intent.AudienceScopeRef, "crossing-decision.1", envelope.Occurrence.Decision).Replace(string(r.template))
	var fixture observerFlowFixture
	if err = observerDecode([]byte(adapted), &fixture); err != nil {
		return control.FlowSinkResolution{}, err
	}
	fixture.Sink.Kind = request.SinkKind
	fixture.ActionResolution.Sink, fixture.CapabilityResolution.Sink, fixture.HistoryResolution.Sink = fixture.Sink, fixture.Sink, fixture.Sink
	fixture.HistoryResolution.Heads = request.ExpectedHistoryHeadRefs
	var relation map[string]any
	raw, err = json.Marshal(fixture.Relation)
	if err != nil {
		return control.FlowSinkResolution{}, err
	}
	if err = observerDecode(raw, &relation); err != nil {
		return control.FlowSinkResolution{}, err
	}
	rows, ok := relation["sink_decisions"].([]any)
	if !ok || len(rows) != 1 {
		return control.FlowSinkResolution{}, errObservation
	}
	sink, ok := rows[0].(map[string]any)
	if !ok {
		return control.FlowSinkResolution{}, errObservation
	}
	destination, ok := sink["sink"].(map[string]any)
	if !ok {
		return control.FlowSinkResolution{}, errObservation
	}
	destination["sink_kind"] = request.SinkKind
	sink["expected_history_head_refs"] = request.ExpectedHistoryHeadRefs
	if r.deny {
		fixture.CapabilityResolution.Disposition = observerTextDeny
		sink["final_disposition"], sink["reason_code"] = observerTextDeny, "participant-flow-sink-deny"
	}
	raw, err = json.Marshal(relation)
	if err != nil {
		return control.FlowSinkResolution{}, err
	}
	if err = observerDecode(raw, &fixture.Relation); err != nil {
		return control.FlowSinkResolution{}, err
	}
	resolution, err := observerAdmittedFlow(fixture, raw)
	if err != nil {
		return control.FlowSinkResolution{}, err
	}
	r.resolution = resolution
	return resolution, nil
}

func observerAdmittedFlow(fixture observerFlowFixture, raw []byte) (control.FlowSinkResolution, error) {
	validator, err := admission.New()
	if err != nil {
		return control.FlowSinkResolution{}, err
	}
	manifest, err := validator.Validate("participant-implementation-manifest-v1", fixture.Manifest, observerLimits(), nil)
	if err != nil {
		return control.FlowSinkResolution{}, err
	}
	plane, err := validator.Validate("runtime-fact-binding-plane-v1", fixture.Plane, observerLimits(), nil)
	if err != nil {
		return control.FlowSinkResolution{}, err
	}
	selection, action := fixture.Selection, fixture.ActionResolution
	admissionRequest := admission.FlowActionRequest{ParticipantAddress: action.ParticipantAddress, ActionContractAddress: action.ActionContractAddress, ActionInstanceID: action.ActionInstanceID, ObservationBoundaryAddress: fixture.ObservationBoundary, Manifest: manifest, ImplementationSelection: fixture.ImplementationSelection, Selection: &selection, EvidenceRefs: fixture.ActionEvidence, ObservationBoundaryEvidenceRefs: fixture.ActionBoundaryEvidence}
	capability := fixture.CapabilityResolution
	snapshot := admission.FlowControlSnapshot{Profile: fixture.Profile, SourceLabels: observerByteMap(fixture.Sources), PolicyCuts: observerByteMap(fixture.Cuts), ReleaseAuthorities: fixture.Authorities, KnownSinks: []admission.FlowSink{fixture.Sink}, ActionSelections: map[[2]string]admission.FlowActionSelection{{selection.ActionContractAddress, selection.ProposalRef}: selection}, ActionAdmissions: map[string]admission.FlowActionRequest{action.Reference: admissionRequest}, ActionResolutions: map[string]admission.FlowActionResolution{action.Reference: action}, CapabilityResolutions: map[string]admission.FlowCapabilityResolution{capability.Reference: capability}, HistoryResolutions: []admission.FlowHistoryResolution{fixture.HistoryResolution}}
	if err = observerDecode([]byte(`{}`), &snapshot.RuntimeFactPlanes); err != nil {
		return control.FlowSinkResolution{}, err
	}
	snapshot.RuntimeFactPlanes["runtime-fact-plane.1"] = plane
	witness := observerFlowContext{fixture, snapshot}
	// Admit the complete contextual relation before returning synthetic authority.
	if _, err = validator.Validate("participant-flow-control-relation-v1", raw, observerLimits(), witness); err != nil {
		return control.FlowSinkResolution{}, err
	}
	return control.FlowSinkResolution{Relation: fixture.Relation, Context: witness}, nil
}
func (f *observerFixture) observeEgress(ctx context.Context) (*crossingObservation, error) {
	service, err := control.ParticipantServiceFor(f.plane, nil)
	if err != nil {
		return nil, err
	}
	evidence := observerEvidence()
	observed, err := f.capture(ctx, "plain", "p0", "get_participant_status_view", func(session context.Context) (binding.OperationReceiptV1, error) {
		_, _, checkErr := service.ReadStatus(session, f.identity, observerParticipant, control.ParticipantViewScope{IdempotencyKey: "request-0", Evidence: &evidence})
		return binding.OperationReceiptV1{}, checkErr
	})
	if err == nil {
		observed.FinalSink = true
		observed.Binding["controller"] = "runtime.control-plane.participant-retrieval"
	}
	return observed, err
}
