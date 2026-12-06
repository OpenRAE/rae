package admission

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

type archivalStudyFixture struct {
	Plan, Task, Run, Receipt, Capture, Record json.RawMessage
	Payload                                   string `json:"payload_hex"`
	Cases                                     []struct {
		Name  string
		Study json.RawMessage
		Valid bool
	}
}

func archivalStudyInputs(t *testing.T, structural *validation.Validator) (archivalStudyFixture, TrialStudyInputs) {
	t.Helper()
	var ref archivalStudyFixture
	readFullReferenceJSON(t, "testdata/trial-study-reconciliation.json", &ref)
	artifacts := []struct {
		id  string
		raw json.RawMessage
	}{
		{trialPlanContract, ref.Plan}, {termExperimentTaskV1, ref.Task}, {termExperimentRunV1, ref.Run},
		{termTrialCleanupReceiptV1, ref.Receipt}, {contractExperimentCapture, ref.Capture}, {termExperimentEvidenceRecordV1, ref.Record},
	}
	values := make([]validation.Value, len(artifacts))
	for i, entry := range artifacts {
		values[i] = archivalExperimentValue(t, structural, entry.id, entry.raw)
	}
	for _, entry := range ref.Cases {
		if entry.Valid {
			study := archivalExperimentValue(t, structural, contractExperimentStudy, entry.Study)
			return ref, TrialStudyInputs{
				Plan: values[0], Study: study, Tasks: []validation.Value{values[1]}, Runs: []validation.Value{values[2]},
				CleanupReceipts: []validation.Value{values[3]}, EvidenceByRun: trialStudyEvidence(t, ref.Payload, ref.Run, ref.Capture, ref.Record, values),
			}
		}
	}
	t.Fatal("no valid archival study fixture")
	return ref, TrialStudyInputs{}
}

func archivalExperimentValue(t *testing.T, structural *validation.Validator, id string, raw []byte) validation.Value {
	t.Helper()
	value, err := structural.Validate(id, raw, ingress.Limits{MaxBytes: 32 << 20, MaxDepth: 64}, nil)
	if err != nil {
		t.Fatalf("admit %s fixture: %v", id, err)
	}
	return value
}

func TestArchivalStudyDefinitionPinsTheAuthoredContract(t *testing.T) {
	owner := boundTestOwner(t)
	structural := schemaOnlyTestOwner(t, owner)
	for _, tc := range []struct {
		name, member, replacement string
		expected                  bool
	}{
		{name: "matching definition", expected: true},
		{name: "missing definition", member: "missing"},
		{name: "foreign definition identity", member: "ref_id", replacement: "foreign-study"},
		{name: "foreign definition version", member: "ref_version", replacement: "8.0.0"},
		{name: "stale definition digest", member: "ref_digest", replacement: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		{name: "rewritten authored title", member: "title", replacement: "Retitled after execution"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, inputs := archivalStudyInputs(t, structural)
			inputs.Definition = inputs.Study
			study := archivalDefinitionSnapshot(t, owner, inputs.Definition)
			switch tc.member {
			case "missing":
				inputs.Definition = validation.Value{}
			case "title":
				study["title"] = tc.replacement
			case "":
			default:
				object(study["definition_ref"])[tc.member] = tc.replacement
			}
			inputs.Study = archivalExperimentValue(t, structural, contractExperimentStudy, controlJSON(t, study))
			if err := ValidateTrialStudy(owner, inputs); (err == nil) != tc.expected {
				t.Fatalf("trial study admission = %v, want valid=%v", err, tc.expected)
			}
		})
	}
}

func archivalDefinitionSnapshot(t *testing.T, owner *Validator, definition validation.Value) map[string]any {
	t.Helper()
	projection, err := ExperimentModelProjection(owner, contractExperimentStudy, definition.JSON())
	if err != nil {
		t.Fatal(err)
	}
	study := object(decodeRuleObject(t, string(projection)))
	digest, err := jsonDigest(study)
	if err != nil {
		t.Fatal(err)
	}
	study["definition_ref"] = map[string]any{
		"ref_kind": "study", "ref_id": study["study_id"], "ref_version": study["study_version"], "ref_digest": digest,
	}
	study["study_version"] = "2.0.0"
	return study
}

func TestArchivalTrialReconciliationChecksOptionalTaskAndExactReceipts(t *testing.T) {
	owner := boundTestOwner(t)
	structural := schemaOnlyTestOwner(t, owner)
	ref, study := archivalStudyInputs(t, structural)
	baseline := TrialRunInputs{Plan: study.Plan, Run: study.Runs[0], Task: study.Tasks[0], CleanupReceipts: study.CleanupReceipts}
	task := object(decodeRuleObject(t, string(ref.Task)))
	task["task_version"] = "2.0.0"
	foreignTask := archivalExperimentValue(t, structural, termExperimentTaskV1, controlJSON(t, task))
	for _, tc := range []struct {
		name   string
		change func(*TrialRunInputs)
	}{
		{name: "matching archival task"},
		{name: "foreign task version", change: func(in *TrialRunInputs) { in.Task = foreignTask }},
		{name: "wrong optional task contract", change: func(in *TrialRunInputs) { in.Task = in.Run }},
		{name: "wrong run contract", change: func(in *TrialRunInputs) { in.Run = in.Task }},
		{name: "wrong receipt contract", change: func(in *TrialRunInputs) { in.CleanupReceipts = []validation.Value{in.Task} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := baseline
			if tc.change != nil {
				tc.change(&input)
			}
			if err := ValidateTrialRun(owner, input); (err == nil) != (tc.change == nil) {
				t.Fatalf("trial reconciliation = %v", err)
			}
		})
	}
	if err := ValidateTrialRunJSON(owner, baseline.Run, ref.Run, [][]byte{ref.Receipt}); err == nil {
		t.Fatal("archival reconciliation accepted a run handle as the plan")
	}
	if err := ValidateTrialRunJSON(owner, baseline.Plan, ref.Run, [][]byte{ref.Task}); err == nil {
		t.Fatal("archival reconciliation accepted a task as a cleanup receipt")
	}
}
