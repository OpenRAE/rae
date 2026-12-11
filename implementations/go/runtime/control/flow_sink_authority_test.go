package control

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type flowSinkAuthorityFixture struct {
	crossingHistoryContext
	controlHistoryAdmission

	cut admission.FlowControlSnapshot
}

func (fixture flowSinkAuthorityFixture) FlowControlSnapshot() admission.FlowControlSnapshot {
	return fixture.cut
}

type retainedFlowSinkFixture struct{ result FlowSinkResolution }

func (fixture retainedFlowSinkFixture) ResolveFlowSinkDecision(context.Context, FlowSinkRequest) (FlowSinkResolution, error) {
	return fixture.result, nil
}

type flowSinkEvidenceFixture struct {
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

func TestRuntimeFinalSinkBindsTheTrustedDecisionAndHistory(t *testing.T) {
	owner, store := emptyOwner(t)
	var golden flowSinkEvidenceFixture
	readMaterializationFixture(t, "../../contract/admission/testdata/flow-resolution.json", &golden)
	var decision binding.ParticipantCrossingOccurrenceV1
	if err := json.Unmarshal(golden.Crossings[1], &decision); err != nil {
		t.Fatal(err)
	}
	heads := map[string]*string{"participant_crossing_history:participants.red.operator": new("crossing-occurrence.decided.1")}
	golden.HistoryResolution.Heads = crossingHeadRefs(heads)
	sinks, _ := golden.Relation.SinkDecisions.Value()
	if err := setField(&sinks[0].ExpectedHistoryHeadRefs, golden.HistoryResolution.Heads); err != nil {
		t.Fatal(err)
	}
	if err := setField(&golden.Relation.SinkDecisions, sinks); err != nil {
		t.Fatal(err)
	}
	witness := flowSinkWitness(t, owner, golden)
	owner.requireFlow = true
	owner.flow = retainedFlowSinkFixture{FlowSinkResolution{Relation: golden.Relation, Context: witness}}
	subjectDocument, err := transportObject(golden.Subjects[0])
	if err != nil {
		t.Fatal(err)
	}
	subject, err := admission.AdmitFragment(owner.validator, admission.CrossingSubject, subjectDocument, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	intent := CrossingIntent{ParticipantAddress: golden.HistoryResolution.ParticipantAddress, EpisodeID: golden.HistoryResolution.EpisodeID,
		AudienceScopeRef: golden.Sink.Audience, Subject: subject}
	cut := CrossingCut{Intent: intent, Decision: &decision, Disposition: new(policyPermit), NextSnapshot: store.snapshot.Snapshot,
		ExpectedHistoryHeads: heads, GovernedSubject: subject}
	evaluated, state, err := owner.evaluateProjectionControl(t.Context(), store.snapshot, cut)
	decisionID, _ := sinks[0].DecisionId.Value()
	docID, _ := golden.Relation.DocumentId.Value()
	revision, _ := golden.Relation.DocumentRevision.Value()
	want := map[string]any{"flow_sink_decision_id": decisionID, "flow_relation_document_id": docID,
		"flow_relation_document_revision": revision, "flow_final_disposition": policyPermit}
	if err != nil || state != stateSucceeded || !sameWire(evaluated.Audit.Details, want) {
		t.Fatalf("the matching sink did not authorize the crossing and retain its audit references: %v", err)
	}
	checkFinalSinkScope(t, owner, store.snapshot, cut, golden.Sink.Kind)
	checkGovernedFinalSinkSubject(t, golden.Relation, cut.Intent, golden.Sink.Kind, golden.HistoryResolution.Heads)
	checkUniqueFinalSinkDecision(t, golden.Relation, cut.Intent, golden.Sink.Kind, golden.HistoryResolution.Heads)
}

func checkGovernedFinalSinkSubject(t *testing.T, relation binding.ParticipantFlowControlRelationV1, intent CrossingIntent, sink string, heads []string) {
	t.Helper()
	rows, _ := relation.SinkDecisions.Value()
	decision, _ := rows[0].Api423DecisionRef.Value()
	subject, _ := rows[0].Subject.Value()
	subjectRef, _ := subject.SubjectRef.Value()
	if !boundCrossingFlowDecision(relation, intent, sink, decision, subjectRef, heads).permitted {
		t.Fatal("final sink refused the exact governed subject")
	}
	if boundCrossingFlowDecision(relation, intent, sink, decision, "subject:before-transformation", heads).permitted {
		t.Fatal("final sink accepted evidence for a different subject")
	}
}

func checkUniqueFinalSinkDecision(t *testing.T, relation binding.ParticipantFlowControlRelationV1, intent CrossingIntent, sink string, heads []string) {
	t.Helper()
	rows, _ := relation.SinkDecisions.Value()
	decision, _ := rows[0].Api423DecisionRef.Value()
	other := rows[0]
	if err := setField(&other.Api423DecisionRef, "another-crossing.decision"); err != nil {
		t.Fatal(err)
	}
	if err := setField(&relation.SinkDecisions, append(rows, other)); err != nil {
		t.Fatal(err)
	}
	if !boundCrossingFlowDecision(relation, intent, sink, decision, "", heads).permitted {
		t.Fatal("an unrelated decision obscured the matching sink")
	}
	if err := setField(&relation.SinkDecisions, append(rows, rows[0])); err != nil {
		t.Fatal(err)
	}
	if boundCrossingFlowDecision(relation, intent, sink, decision, "", heads).permitted {
		t.Fatal("more than one matching sink decision authorized the crossing")
	}
}

func checkFinalSinkScope(t *testing.T, owner *runtimeOwner, baseline provider.SnapshotState, original CrossingCut, sink string) {
	t.Helper()
	tests := []struct {
		name string
		sink string
		edit func(*CrossingCut)
	}{
		{"another sink", "persistent-write", func(*CrossingCut) {}},
		{"another participant", sink, func(c *CrossingCut) { c.Intent.ParticipantAddress = "participants.other" }},
		{"another episode", sink, func(c *CrossingCut) { c.Intent.EpisodeID = "another-episode" }},
		{"another audience", sink, func(c *CrossingCut) { c.Intent.AudienceScopeRef = "audience:other" }},
		{"missing original subject", sink, func(c *CrossingCut) { c.Intent.Subject = nil }},
		{"missing governed subject", sink, func(c *CrossingCut) { c.GovernedSubject = nil }},
		{"missing disposition", sink, func(c *CrossingCut) { c.Disposition = nil }},
		{"another history head", sink, func(c *CrossingCut) {
			c.ExpectedHistoryHeads = map[string]*string{"participant_crossing_history:participants.red.operator": new("crossing-occurrence.replaced")}
		}},
	}
	for _, row := range tests {
		t.Run(row.name, func(t *testing.T) {
			cut := original
			row.edit(&cut)
			if owner.resolveCrossingFlow(t.Context(), baseline, cut, row.sink).permitted {
				t.Fatal("retained sink decision authorized a different crossing scope")
			}
		})
	}
}

func flowSinkWitness(t *testing.T, owner *runtimeOwner, golden flowSinkEvidenceFixture) flowSinkAuthorityFixture {
	t.Helper()
	witness, err := newFlowSinkWitness(owner, golden)
	if err != nil {
		t.Fatal(err)
	}
	return witness
}

func newFlowSinkWitness(owner *runtimeOwner, golden flowSinkEvidenceFixture) (flowSinkAuthorityFixture, error) {
	manifest, err := owner.validator.Validate("participant-implementation-manifest-v1", golden.Manifest, snapshotLimits(), nil)
	if err != nil {
		return flowSinkAuthorityFixture{}, err
	}
	plane, err := owner.validator.Validate("runtime-fact-binding-plane-v1", golden.Plane, snapshotLimits(), nil)
	if err != nil {
		return flowSinkAuthorityFixture{}, err
	}
	selection, action := golden.Selection, golden.ActionResolution
	request := admission.FlowActionRequest{ParticipantAddress: action.ParticipantAddress, ActionContractAddress: action.ActionContractAddress,
		ActionInstanceID: action.ActionInstanceID, ObservationBoundaryAddress: golden.ObservationBoundary,
		Manifest: manifest, ImplementationSelection: golden.ImplementationSelection, Selection: &selection,
		EvidenceRefs: golden.ActionEvidence, ObservationBoundaryEvidenceRefs: golden.ActionBoundaryEvidence}
	capability := golden.CapabilityResolution
	snapshot := admission.FlowControlSnapshot{Profile: golden.Profile, SourceLabels: flowSinkDocuments(golden.Sources), PolicyCuts: flowSinkDocuments(golden.Cuts),
		ReleaseAuthorities: golden.Authorities, KnownSinks: []admission.FlowSink{golden.Sink},
		RuntimeFactPlanes:     map[string]validation.Value{"runtime-fact-plane.1": plane},
		ActionSelections:      map[[2]string]admission.FlowActionSelection{{selection.ActionContractAddress, selection.ProposalRef}: selection},
		ActionAdmissions:      map[string]admission.FlowActionRequest{action.Reference: request},
		ActionResolutions:     map[string]admission.FlowActionResolution{action.Reference: action},
		CapabilityResolutions: map[string]admission.FlowCapabilityResolution{capability.Reference: capability},
		HistoryResolutions:    []admission.FlowHistoryResolution{golden.HistoryResolution}}
	return flowSinkAuthorityFixture{
		crossingHistoryContext: crossingHistoryContext{history: materializationFixtureBytes(golden.Crossings),
			subjects: materializationFixtureBytes(golden.Subjects), policies: materializationFixtureBytes(golden.Policies),
			evidence: golden.Evidence, authority: golden.Authority},
		records:      materializationFixtureBytes(golden.Controls),
		declarations: golden.Declarations,
		cut:          snapshot}, nil
}

func flowSinkDocuments(rows map[string]json.RawMessage) map[string][]byte {
	out := make(map[string][]byte, len(rows))
	for key, row := range rows {
		out[key] = row
	}
	return out
}
