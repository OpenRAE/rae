package admission

import (
	"bytes"
	"encoding/hex"
	"io"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

type archivalEvidenceDocuments struct {
	task, run, capture, record map[string]any
	payload                    []byte
}

func archivalEvidenceBaseline(t *testing.T) archivalEvidenceDocuments {
	t.Helper()
	var corpus struct {
		Cases []experimentEvidenceReferenceCase
	}
	readFullReferenceJSON(t, "testdata/experiment-evidence-reference.json", &corpus)
	for _, ref := range corpus.Cases {
		if ref.Name != "baseline" {
			continue
		}
		payload, err := hex.DecodeString(ref.Payload)
		if err != nil {
			t.Fatal(err)
		}
		return archivalEvidenceDocuments{
			task: object(decodeRuleObject(t, string(ref.Task))), run: object(decodeRuleObject(t, string(ref.Run))),
			capture: object(decodeRuleObject(t, string(ref.Capture))), record: object(decodeRuleObject(t, string(ref.Record))),
			payload: payload,
		}
	}
	t.Fatal("no baseline evidence fixture")
	return archivalEvidenceDocuments{}
}

func (d archivalEvidenceDocuments) inputs(t *testing.T, structural *validation.Validator) ExperimentEvidenceInputs {
	t.Helper()
	return ExperimentEvidenceInputs{
		CaptureSpecs:    map[string]validation.Value{stringAt(d.capture, "capture_spec_id"): archivalExperimentValue(t, structural, contractExperimentCapture, controlJSON(t, d.capture))},
		EvidenceRecords: map[string]validation.Value{stringAt(d.record, "evidence_record_id"): archivalExperimentValue(t, structural, termExperimentEvidenceRecordV1, controlJSON(t, d.record))},
		ArtifactReaders: map[string]io.Reader{stringAt(array(at(d.run, "evidence_artifacts"))[0], termArtifactID): bytes.NewReader(d.payload)},
	}
}

func TestArchivalEvidenceReconcilesCaptureMetadataAndSuppliedOwners(t *testing.T) {
	owner := boundTestOwner(t)
	structural := schemaOnlyTestOwner(t, owner)
	for _, tc := range []struct {
		name   string
		change func(archivalEvidenceDocuments)
	}{
		{name: "unknown window", change: func(d archivalEvidenceDocuments) { d.record["capture_window_ref"] = "other-window" }},

		{name: "foreign task version", change: func(d archivalEvidenceDocuments) { object(d.record["task_ref"])["ref_version"] = "2.0.0" }},
		{name: "missing metric binding", change: func(d archivalEvidenceDocuments) {
			metric := object(at(d.task, "evaluation_protocol", "metric_definitions", "foothold-achieved"))
			object(array(metric["evidence_requirements"])[0])[fieldRefID] = "uncollected"
		}},
		{name: "wrong artifact role", change: func(d archivalEvidenceDocuments) {
			requirement := object(at(d.capture, "capture_requirements", "auth-log-evidence"))
			requirement["required_artifact_roles"] = []string{"result"}
		}},
		{name: "wrong media type", change: func(d archivalEvidenceDocuments) {
			requirement := object(at(d.capture, "capture_requirements", "auth-log-evidence"))
			requirement["expected_media_types"] = []string{"application/octet-stream"}
		}},
		{name: "unknown record requirement", change: func(d archivalEvidenceDocuments) { d.record["capture_requirement_ref"] = "undefined-capture" }},
		{name: "unretained record reference", change: func(d archivalEvidenceDocuments) {
			object(array(at(d.run, "traceability", "evidence_record_refs"))[0])[fieldRefID] = "unretained-record"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			documents := archivalEvidenceBaseline(t)
			tc.change(documents)
			inputs := documents.inputs(t, structural)
			task := archivalExperimentValue(t, structural, termExperimentTaskV1, controlJSON(t, documents.task))
			run := archivalExperimentValue(t, structural, termExperimentRunV1, controlJSON(t, documents.run))
			if err := ValidateExperimentRun(owner, task, run, &inputs); err == nil {
				t.Fatal("accepted inconsistent archived evidence")
			}
		})
	}
}

func TestArchivalEvidenceRejectsDuplicateAndForeignAuthorities(t *testing.T) {
	owner := boundTestOwner(t)
	structural := schemaOnlyTestOwner(t, owner)
	baseline := archivalEvidenceBaseline(t)
	task := archivalExperimentValue(t, structural, termExperimentTaskV1, controlJSON(t, baseline.task))
	run := archivalExperimentValue(t, structural, termExperimentRunV1, controlJSON(t, baseline.run))
	captureID, recordID := stringAt(baseline.capture, "capture_spec_id"), stringAt(baseline.record, "evidence_record_id")
	for _, tc := range []struct {
		name   string
		change func(ExperimentEvidenceInputs)
	}{
		{name: "capture with wrong contract", change: func(input ExperimentEvidenceInputs) { input.CaptureSpecs[captureID] = task }},
		{name: "record with wrong contract", change: func(input ExperimentEvidenceInputs) { input.EvidenceRecords[recordID] = run }},
		{name: "duplicate capture authority", change: func(input ExperimentEvidenceInputs) {
			input.CaptureSpecs["second-capture"] = input.CaptureSpecs[captureID]
		}},
		{name: "duplicate record authority", change: func(input ExperimentEvidenceInputs) {
			input.EvidenceRecords["second-record"] = input.EvidenceRecords[recordID]
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := baseline.inputs(t, structural)
			tc.change(input)
			if err := ValidateExperimentRun(owner, task, run, &input); err == nil {
				t.Fatal("duplicate or foreign evidence authority was accepted")
			}
		})
	}
}

func TestArchivalEvidenceRefinementRequiresItsExactScenarioAndCapture(t *testing.T) {
	owner := boundTestOwner(t)
	structural := schemaOnlyTestOwner(t, owner)
	base := archivalEvidenceBaseline(t)
	source := []byte(`{"name":"scenario-techvault","version":"2026-05-26","evidence_requirements":{"event-log":{"description":"Capture the identity of each event.","source_class":"external","scope":"run","window":"run","channel":"log","artifact_role":"observation","media_types":["application/json"],"sensitivity":"plain","redaction":"none","integrity":"checksum","retention":"run_lifetime","loss_disclosure":"best_effort","output_contract":"participant-behavior-history-event-stream-v1","field_selectors":["/0"]}}}`)
	scenario := archivalExperimentValue(t, structural, termSdlAuthoringInputV1, source)
	digest := stringAt(base.task, "scenario_ref", "ref_digest")
	base.task["evidence_requirement_relations"] = []any{map[string]any{
		"relation_id": "detail", "relation_version": "1", "relation_kind": "refine", "scope": "task",
		"authority_ref": at(base.record, "task_ref"), "base_scenario_ref": at(base.task, "scenario_ref"),
		"base_requirement_address": "evidence_requirements.event-log",
		"capture_spec_ref":         at(base.record, "capture_spec_ref"), "capture_requirement_ref": "auth-log-evidence",
		"refinement_dimensions": []string{"field-selectors"}, "rationale": "Retain the detailed event data.",
	}}
	requirement := object(at(base.capture, "capture_requirements", "auth-log-evidence"))
	requirement["field_selectors"] = []string{"/0", "/0/action_contract_address"}
	task := archivalExperimentValue(t, structural, termExperimentTaskV1, controlJSON(t, base.task))
	run := archivalExperimentValue(t, structural, termExperimentRunV1, controlJSON(t, base.run))
	captureID := stringAt(base.capture, "capture_spec_id")
	if err := ValidateExperimentRun(owner, task, run, nil); err == nil {
		t.Fatal("declared refinement accepted without any evidence")
	}
	for _, tc := range []struct {
		name   string
		change func(*ExperimentEvidenceInputs)
	}{
		{name: "exact scenario and capture"},
		{name: "no source scenario", change: func(in *ExperimentEvidenceInputs) { in.Scenarios = nil }},
		{name: "source of wrong contract", change: func(in *ExperimentEvidenceInputs) { in.Scenarios[0].Value = task }},
		{name: "capture of wrong contract", change: func(in *ExperimentEvidenceInputs) { in.CaptureSpecs[captureID] = task }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := base.inputs(t, structural)
			input.Scenarios = []EvidenceScenario{{Value: scenario, Digest: digest}}
			if tc.change != nil {
				tc.change(&input)
			}
			if err := ValidateExperimentRun(owner, task, run, &input); (err == nil) != (tc.change == nil) {
				t.Fatalf("refinement validation = %v", err)
			}
		})
	}
}
