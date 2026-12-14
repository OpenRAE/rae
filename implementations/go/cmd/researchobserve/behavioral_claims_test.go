package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const claimObserverCatalogPath = "contracts/concept-authority/behavioral-relations-v1.json"
const claimObserverEvidencePath = "contracts/fixtures/formal-analysis/participant-opacity-model-check-evidence-v1/valid/opaque-transition-model.json"

type claimObservedRefusal struct {
	Code        string          `json:"code"`
	Message     string          `json:"message"`
	Diagnostics json.RawMessage `json:"diagnostics"`
}

type claimObservedResponse struct {
	Version   int                   `json:"version"`
	Operation string                `json:"operation"`
	Result    *map[string]any       `json:"result"`
	Refusal   *claimObservedRefusal `json:"refusal"`
}

func claimObserverFixture(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../../../..", path)) // #nosec G304 -- Callers select fixed repository fixtures.
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func observeClaimDocument(t *testing.T, operation string, document []byte) claimObservedResponse {
	t.Helper()
	input := map[string][]byte{"document": document}
	request := map[string]any{"version": 1, "operation": operation, "input": input}
	data, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), bytes.NewReader(data), &stdout, &stderr); code != 0 || stderr.Len() != 0 {
		t.Fatalf("observer %s: exit %d, stdout %q, stderr %q", operation, code, stdout.String(), stderr.String())
	}
	decoder := json.NewDecoder(&stdout)
	decoder.DisallowUnknownFields()
	var response claimObservedResponse
	if err := decoder.Decode(&response); err != nil {
		t.Fatal(err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		t.Fatalf("trailing observer response: %v", err)
	}
	if response.Version != 1 || response.Operation != operation || (response.Result == nil) == (response.Refusal == nil) {
		t.Fatalf("wrong observer envelope: %+v", response)
	}
	return response
}

func checkClaimObservation(t *testing.T, operation string, document []byte, refusalText string) {
	t.Helper()
	response := observeClaimDocument(t, operation, document)
	if refusalText == "" {
		if response.Result == nil || len(*response.Result) > 0 {
			t.Errorf("observer %s result = %+v, refusal = %+v, want an empty result object", operation, response.Result, response.Refusal)
		}
		return
	}
	if response.Refusal == nil || response.Refusal.Code == "" || !strings.Contains(response.Refusal.Message, refusalText) ||
		!bytes.HasPrefix(response.Refusal.Diagnostics, []byte("[")) {
		t.Errorf("observer %s refusal = %+v, want a code, diagnostics array, and message containing %q", operation, response.Refusal, refusalText)
	}
}

func TestBehavioralClaimsObserverValidatesDocuments(t *testing.T) {
	const unprofiled = `{"taxonomy_id":"raes-behavioral-relations","taxonomy_revision":"rev8",` +
		`"relation_id":"bounded-probe-success","subject":"Named backend fixture cases",` +
		`"observation_projection_ref":"backend-conformance-case-report","observation_projection_revision":"rev1",` +
		`"quantifier_scope":"finite-cases","evidence_scope":"finite","evidence_boundary":"Named fixtures only.",` +
		`"assurance_status":"tested","limitations":["Named cases only."],` +
		`"explicit_non_claims":["No general equivalence claim."]}`
	for _, tc := range []struct{ name, operation, document, refusal string }{
		{"relation-without-profile-requirement", "check-claim-binding", unprofiled, ""},
		{"malformed-catalog", "check-relation-catalog", `{`, "invalid"},
		{"incomplete-catalog", "check-relation-catalog", `{"taxonomy_revision":"rev8"}`, "invalid"},
		{"missing-claim-subject", "check-claim-binding", strings.Replace(unprofiled, `,"subject":"Named backend fixture cases"`, "", 1), "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkClaimObservation(t, tc.operation, []byte(tc.document), tc.refusal)
		})
	}
}

func TestBehavioralClaimsObserverUsesPackagedRevisions(t *testing.T) {
	catalog := claimObserverFixture(t, claimObserverCatalogPath)
	checkout := bytes.Replace(catalog, []byte(`"taxonomy_revision": "rev14"`), []byte(`"taxonomy_revision": "rev999"`), 1)
	if bytes.Equal(catalog, checkout) {
		t.Fatal("checkout catalog fixture did not change revision")
	}
	checkClaimObservation(t, "check-relation-catalog", checkout, "")

	var envelope struct {
		Claim json.RawMessage `json:"claim"`
	}
	if err := json.Unmarshal(claimObserverFixture(t, claimObserverEvidencePath), &envelope); err != nil {
		t.Fatal(err)
	}
	if len(envelope.Claim) == 0 {
		t.Fatal("expected the historical opacity claim")
	}
	for _, tc := range []struct{ name, before, after, refusal string }{
		{"packaged-historical-revisions", "", "", ""},
		{"checkout-only-revision", `"rev8"`, `"rev999"`, "unsupported catalog revision"},
		{"unknown-relation", `"participant-predicate-opacity"`, `"another-relation"`, "unknown relation 'another-relation'"},
		{"unsupported-profile-revision", `"sem-231/rev2"`, `"sem-231/rev999"`, "unsupported profile revision"},
		{"wrong-projection-revision", `"observation_projection_revision": "rev1"`, `"observation_projection_revision": "extra"`, "observation projection revision does not match"},
		{"finite-evidence-under-universal-quantifier", `"evidence_scope": "model-check"`, `"evidence_scope": "finite"`, "universal quantification requires model-check or proof evidence"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			binding := envelope.Claim
			if tc.before != "" {
				binding = bytes.Replace(binding, []byte(tc.before), []byte(tc.after), 1)
				if bytes.Equal(binding, envelope.Claim) {
					t.Fatalf("claim fixture does not contain %q", tc.before)
				}
			}
			checkClaimObservation(t, "check-claim-binding", binding, tc.refusal)
		})
	}
}

func TestBehavioralClaimsObserverRejectsMalformedRequests(t *testing.T) {
	for _, tc := range []struct{ name, request string }{
		{"wrong-version", `{"version":2,"operation":"check-relation-catalog","input":{"document":"e30="}}`},
		{"duplicate-member", `{"version":1,"version":1,"operation":"check-relation-catalog","input":{"document":"e30="}}`},
		{"unknown-member", `{"version":1,"operation":"check-relation-catalog","input":{"document":"e30="},"extra":true}`},
		{"trailing-value", `{"version":1,"operation":"check-relation-catalog","input":{"document":"e30="}} {}`},
		{"unknown-operation", `{"version":1,"operation":"other-operation","input":{}}`},
		{"missing-document", `{"version":1,"operation":"check-claim-binding","input":{}}`},
		{"unknown-input-member", `{"version":1,"operation":"check-claim-binding","input":{"document":"e30=","path":"other.json"}}`},
		{"invalid-base64", `{"version":1,"operation":"check-claim-binding","input":{"document":"***"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(t.Context(), strings.NewReader(tc.request), &stdout, &stderr)
			if code == 0 || stdout.Len() > 0 {
				t.Errorf("malformed request: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
		})
	}
}
