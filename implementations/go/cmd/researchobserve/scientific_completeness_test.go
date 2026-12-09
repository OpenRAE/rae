package main

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const completenessEvaluationOperation = "evaluate-completeness"
const completenessFixtureOperation = "check-contract-fixture"
const completenessRealizationFixture = "contracts/fixtures/realization-envelope/realization-envelope-v1/valid/generic.json"

func runCompletenessObservation(t *testing.T, operation string, input map[string]any) claimObservedResponse {
	t.Helper()
	request, err := json.Marshal(map[string]any{"version": 1, "operation": operation, "input": input})
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), bytes.NewReader(request), &stdout, &stderr); code != 0 || stderr.Len() != 0 {
		t.Fatalf("observer %s exited %d, stderr %q", operation, code, stderr.String())
	}
	var response claimObservedResponse
	decoder := json.NewDecoder(&stdout)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&response); err != nil {
		t.Fatal(err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		t.Fatalf("trailing observer response: %v", err)
	}
	if response.Version != 1 || response.Operation != operation || (response.Result == nil) == (response.Refusal == nil) {
		t.Fatalf("invalid observation response for %q: %+v", operation, response)
	}
	return response
}

func TestScientificCompletenessObserverPackagedAssessment(t *testing.T) {
	response := runCompletenessObservation(t, completenessEvaluationOperation, map[string]any{})
	if response.Result == nil {
		t.Fatalf("packaged completeness refused: %+v", response.Refusal)
	}
	result := *response.Result
	if len(result) != 4 || result["assessment_revision"] != "2026-10-31" {
		t.Fatalf("unexpected packaged assessment result shape or revision: %v", result["assessment_revision"])
	}
	for member, name := range map[string]string{
		"taxonomy":   "scientific-scenario-completeness-rev1.json",
		"assessment": "delivery-assessment-2026-10-31.json",
	} {
		var expected map[string]any
		if err := json.Unmarshal(claimObserverFixture(t, "contracts/profiles/scientific-completeness/"+name), &expected); err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(expected, result[member]); diff != "" {
			t.Errorf("%s differs from the reviewed record (-reference +observer):\n%s", member, diff)
		}
	}
	checkCompletenessProfiles(t, result["profiles"])
}

func checkCompletenessProfiles(t *testing.T, profiles any) {
	t.Helper()
	// The rows are the reviewed reference outcomes in taxonomy order.
	expected := []any{
		completenessOutcome("valid-sdl-fragment", ""),
		completenessOutcome("deployable-scenario-intent",
			"authored-observed-state-separation backend-teardown-reconciliation credential-intent scoped-specificity-open-world-intent"),
		completenessOutcome("participant-evaluation-scenario",
			"authored-observed-state-separation backend-teardown-reconciliation clock-declaration credential-intent "+
				"deadlines-and-windows flexible-step-tooling pacing-and-synchronization participant-action-observation "+
				"participant-budgets participant-episode-reset portable-behavior-contracts scoped-specificity-open-world-intent "+
				"temporal-ordering-causality time-domain-declaration verifier-and-adjudication"),
		completenessOutcome("controlled-experiment-scenario",
			"authored-observed-state-separation backend-teardown-reconciliation clock-declaration credential-intent "+
				"deadlines-and-windows host-architecture-constraints pacing-and-synchronization scoped-specificity-open-world-intent "+
				"temporal-ordering-causality time-domain-declaration verifier-and-adjudication"),
		completenessOutcome("reproducible-benchmark-study-input",
			"authored-observed-state-separation backend-teardown-reconciliation clock-declaration credential-intent "+
				"credential-materialization deadlines-and-windows flexible-step-tooling hidden-benchmark-assets "+
				"host-architecture-constraints pacing-and-synchronization participant-action-observation participant-budgets "+
				"participant-episode-reset portable-behavior-contracts reference-trajectories scoped-specificity-open-world-intent "+
				"temporal-ordering-causality time-domain-declaration verifier-and-adjudication weakness-exploitability-semantics"),
	}
	if diff := cmp.Diff(expected, profiles); diff != "" {
		t.Errorf("profile outcomes (-reference +observer):\n%s", diff)
	}
}

func completenessOutcome(id, blockers string) map[string]any {
	concerns := []any{}
	for concern := range strings.FieldsSeq(blockers) {
		concerns = append(concerns, concern)
	}
	return map[string]any{"profile_id": id, "complete": len(concerns) == 0, "blocking_concerns": concerns}
}

func TestScientificCompletenessObserverSealsRetainedWitnesses(t *testing.T) {
	const experiment = "contracts/fixtures/experiment-core/"
	for _, witness := range []struct{ contract, path string }{
		{"associated-artifact-manifest-v1", "contracts/fixtures/associated-artifacts/associated-artifact-manifest-v1/valid/study.json"},
		{"experiment-apparatus-context-v1", experiment + "experiment-apparatus-context-v1/valid/reference.json"},
		{"experiment-authoring-input-v1", experiment + "experiment-authoring-input-v1/valid/reference.json"},
		{"experiment-derived-measure-v1", experiment + "experiment-derived-measure-v1/valid/reference.json"},
		{"experiment-evidence-record-v1", experiment + "experiment-evidence-record-v1/valid/reference.json"},
		{"experiment-run-v1", experiment + "experiment-run-v1/valid/reference.json"},
		{"experiment-study-v1", experiment + "experiment-study-v1/valid/reference.json"},
		{"realization-envelope-v1", completenessRealizationFixture},
	} {
		t.Run(witness.contract, func(t *testing.T) {
			response := observeCompletenessFixture(t, witness.contract, "valid", claimObserverFixture(t, witness.path))
			if response.Result == nil || len(*response.Result) != 0 {
				t.Errorf("witness %s result = %+v, refusal = %+v, want an empty result object", witness.path, response.Result, response.Refusal)
			}
		})
	}
}

func TestScientificCompletenessObserverRefusesNonconformingWitness(t *testing.T) {
	const realization = "realization-envelope-v1"
	document := claimObserverFixture(t, completenessRealizationFixture)
	// A declared digest must be checked as written. Sealing may fill missing fields.
	stale := bytes.Replace(document, []byte(`"id": "libvirt-qemu.generic.v1",`),
		[]byte(`"id": "libvirt-qemu.generic.v1", "digest": "sha256:`+strings.Repeat("0", 64)+`",`), 1)
	if bytes.Equal(stale, document) {
		t.Fatal("stale digest fixture did not change")
	}
	for _, witness := range []struct {
		name, contract, kind string
		document             []byte
	}{
		{"present-incorrect-digest", realization, "valid", stale},
		{"unsealed-invalid-kind", realization, "invalid", document},
		{"wrong-contract", "experiment-run-v1", "valid", document},
		{"missing-required-fields", realization, "valid", []byte(`{}`)},
		{"malformed-document", realization, "valid", []byte(`{`)},
	} {
		t.Run(witness.name, func(t *testing.T) {
			response := observeCompletenessFixture(t, witness.contract, witness.kind, witness.document)
			denial := response.Refusal
			if denial == nil || denial.Code == "" || denial.Message == "" ||
				!bytes.HasPrefix(denial.Diagnostics, []byte("[")) {
				t.Errorf("witness %s refusal = %+v, want code, message, and diagnostics array", witness.name, denial)
			}
		})
	}
}

func observeCompletenessFixture(t *testing.T, contract, kind string, document []byte) claimObservedResponse {
	t.Helper()
	return runCompletenessObservation(t, completenessFixtureOperation, map[string]any{"contract_id": contract, "kind": kind, "document": document})
}

func TestScientificCompletenessObserverRejectsMalformedRequests(t *testing.T) {
	for _, test := range []struct{ name, request string }{
		{"assessment-override", `{"version":1,"operation":"evaluate-completeness","input":{"assessment_revision":"2026-07-12"}}`},
		{"non-object-input", `{"version":1,"operation":"evaluate-completeness","input":null}`},
		{"missing-kind", `{"version":1,"operation":"check-contract-fixture","input":{"contract_id":"realization-envelope-v1","document":"e30="}}`},
		{"wrong-kind-type", `{"version":1,"operation":"check-contract-fixture","input":{"contract_id":"realization-envelope-v1","kind":1,"document":"e30="}}`},
		{"null-kind", `{"version":1,"operation":"check-contract-fixture","input":{"contract_id":"realization-envelope-v1","kind":null,"document":"e30="}}`},
		{"invalid-base64", `{"version":1,"operation":"check-contract-fixture","input":{"contract_id":"realization-envelope-v1","kind":"valid","document":"***"}}`},
		{"unexpected-path", `{"version":1,"operation":"check-contract-fixture","input":{"contract_id":"realization-envelope-v1","kind":"valid","document":"e30=","path":"witness.json"}}`},
		{"duplicate-selector", `{"version":1,"operation":"check-contract-fixture","input":{"contract_id":"realization-envelope-v1","contract_id":"experiment-run-v1","kind":"valid","document":"e30="}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(t.Context(), strings.NewReader(test.request), &stdout, &stderr)
			if code == 0 || stdout.Len() != 0 {
				t.Errorf("malformed request: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
		})
	}
}
