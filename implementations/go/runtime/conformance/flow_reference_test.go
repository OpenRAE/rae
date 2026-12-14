package conformance

import (
	"context"
	"encoding/json"
	"os"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

type flowReferenceCapture struct {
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
type flowReferenceContext struct {
	crossingReference

	controlRecords [][]byte
	declarations   []admission.ControlDeclaration
	snapshot       admission.FlowControlSnapshot
}

func (c flowReferenceContext) FlowControlSnapshot() admission.FlowControlSnapshot { return c.snapshot }
func (c flowReferenceContext) ControlOccurrences() [][]byte                       { return c.controlRecords }
func (c flowReferenceContext) ControlDeclarations() []admission.ControlDeclaration {
	return c.declarations
}
func (flowReferenceContext) ControlTargets() []admission.ControlTarget { return nil }
func referenceRawBytes(input []json.RawMessage) [][]byte {
	out := make([][]byte, len(input))
	for i, raw := range input {
		out[i] = raw
	}
	return out
}

type flowReferenceResolver struct{}

func (flowReferenceResolver) ResolveFlowSinkDecision(_ context.Context, request control.FlowSinkRequest) (control.FlowSinkResolution, error) {
	raw, err := os.ReadFile("../../contract/admission/testdata/flow-resolution.json")
	if err != nil {
		return control.FlowSinkResolution{}, err
	}
	decision := mapValue(document(request.Crossing.Decision), "occurrence")
	replaced := strings.NewReplacer("participants.red.operator", request.Intent.ParticipantAddress, "episode-1", request.Intent.EpisodeID, "audience:red-operator", request.Intent.AudienceScopeRef, "crossing-decision.1", stringValue(decision, "decision_id")).Replace(string(raw))
	var capture flowReferenceCapture
	if err = json.Unmarshal([]byte(replaced), &capture); err != nil {
		return control.FlowSinkResolution{}, err
	}
	capture.Sink.Kind = request.SinkKind
	capture.ActionResolution.Sink, capture.CapabilityResolution.Sink, capture.HistoryResolution.Sink = capture.Sink, capture.Sink, capture.Sink
	capture.HistoryResolution.Heads = request.ExpectedHistoryHeadRefs
	doc := document(capture.Relation)
	decisions := objectRows(listValue(doc, "sink_decisions"))
	if len(decisions) != 1 {
		return control.FlowSinkResolution{}, invalid()
	}
	mapValue(decisions[0], "sink")["sink_kind"] = request.SinkKind
	decisions[0]["expected_history_head_refs"] = request.ExpectedHistoryHeadRefs
	raw, err = json.Marshal(doc)
	if err != nil {
		return control.FlowSinkResolution{}, err
	}
	if err = json.Unmarshal(raw, &capture.Relation); err != nil {
		return control.FlowSinkResolution{}, err
	}
	witness, err := capture.context()
	return control.FlowSinkResolution{Relation: capture.Relation, Context: witness}, err
}
func (capture flowReferenceCapture) context() (flowReferenceContext, error) {
	var context flowReferenceContext
	owner, err := liveAdmission()
	if err != nil {
		return context, err
	}
	limits := ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}
	manifest, err := owner.Validate("participant-implementation-manifest-v1", capture.Manifest, limits, nil)
	if err != nil {
		return context, err
	}
	plane, err := owner.Validate("runtime-fact-binding-plane-v1", capture.Plane, limits, nil)
	if err != nil {
		return context, err
	}
	action, selection, capability := capture.ActionResolution, capture.Selection, capture.CapabilityResolution
	request := admission.FlowActionRequest{ParticipantAddress: action.ParticipantAddress, ActionContractAddress: action.ActionContractAddress, ActionInstanceID: action.ActionInstanceID, ObservationBoundaryAddress: capture.ObservationBoundary, Manifest: manifest, ImplementationSelection: capture.ImplementationSelection, Selection: &selection, EvidenceRefs: capture.ActionEvidence, ObservationBoundaryEvidenceRefs: capture.ActionBoundaryEvidence}
	context.crossingReference = crossingReference{records: referenceRawBytes(capture.Crossings), subjects: referenceRawBytes(capture.Subjects), policies: referenceRawBytes(capture.Policies), evidence: capture.Evidence, authority: capture.Authority}
	context.controlRecords = referenceRawBytes(capture.Controls)
	context.declarations = capture.Declarations
	context.snapshot = admission.FlowControlSnapshot{Profile: capture.Profile, SourceLabels: mixedReferenceBytes(capture.Sources), PolicyCuts: mixedReferenceBytes(capture.Cuts), ReleaseAuthorities: capture.Authorities, KnownSinks: []admission.FlowSink{capture.Sink}, RuntimeFactPlanes: map[string]validation.Value{"runtime-fact-plane.1": plane}, ActionSelections: map[[2]string]admission.FlowActionSelection{{selection.ActionContractAddress, selection.ProposalRef}: selection}, ActionAdmissions: map[string]admission.FlowActionRequest{action.Reference: request}, ActionResolutions: map[string]admission.FlowActionResolution{action.Reference: action}, CapabilityResolutions: map[string]admission.FlowCapabilityResolution{capability.Reference: capability}, HistoryResolutions: []admission.FlowHistoryResolution{capture.HistoryResolution}}
	return context, nil
}
