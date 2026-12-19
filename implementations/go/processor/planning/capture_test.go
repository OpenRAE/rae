package planning

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/internal/contract/capture"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

type testCaptureOffer struct {
	ID           string   `json:"offer_id"`
	SourceRefs   []string `json:"source_refs"`
	ScopeRefs    []string `json:"scope_refs"`
	Availability string   `json:"availability"`
	Fidelity     string   `json:"fidelity"`
	Disclosure   string   `json:"disclosure"`
}

func testCaptureOffers(t *testing.T, offers []testCaptureOffer) *capture.Offers {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"capture_offers": offers})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := capture.ParseOffers(raw, 1000)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func TestCaptureAdmissionCannotCombineOffers(t *testing.T) {
	demand := processor.CaptureDemand{DemandID: "events", Address: "evidence_requirements.events", SourceRefs: []string{"nodes.source"}, ScopeRefs: []string{"nodes.scope"}, ExportPolicy: "not-required", Disclosure: "full"}
	offers := []testCaptureOffer{{ID: "source", SourceRefs: []string{"nodes.source"}, ScopeRefs: []string{"other"}, Availability: "available", Fidelity: "complete", Disclosure: "full"}, {ID: "scope", SourceRefs: []string{"other"}, ScopeRefs: []string{"nodes.scope"}, Availability: "available", Fidelity: "complete", Disclosure: "full"}}
	result, err := captureDiagnostics([]processor.CaptureDemand{demand}, testCaptureOffers(t, offers))
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 || result[0].Code != "capture.scope-ref-mismatch" {
		t.Fatalf("combined separate offers: %+v", result)
	}
	offers[0].ScopeRefs = []string{"nodes.scope"}
	result, err = captureDiagnostics([]processor.CaptureDemand{demand}, testCaptureOffers(t, offers))
	if err != nil || len(result) != 0 {
		t.Fatalf("complete offer refused: %+v %v", result, err)
	}
	offers[0].ScopeRefs = []string{"*"}
	offers = offers[:1]
	result, err = captureDiagnostics([]processor.CaptureDemand{demand}, testCaptureOffers(t, offers))
	if err != nil || len(result) != 1 || result[0].Code != "capture.scope-ref-mismatch" {
		t.Fatalf("wildcard scope reference bypassed identity: %+v %v", result, err)
	}
}

func TestCaptureDiagnosticsRefuseUnsupportedChecksBeforeOffers(t *testing.T) {
	for code, demand := range map[string]processor.CaptureDemand{
		"capture.reference-unresolved":           {CaptureSpecRef: "spec"},
		"capture.integrity-verifier-unavailable": {IntegrityModes: []string{"signature"}},
		"capture.offer-missing":                  {IntegrityModes: []string{"sha256-digest"}},
	} {
		result, err := captureDiagnostics([]processor.CaptureDemand{demand}, testCaptureOffers(t, nil))
		if err != nil || len(result) != 1 || result[0].Code != code {
			t.Fatal("capture diagnostics =", result, err, "want", code)
		}
	}
}

// The offer matches each policy, so only the missing verifier causes the refusal.
func TestFileRedactionNeedsAVerifierBeforeOffers(t *testing.T) {
	policy := "mask"
	for contract, code := range map[string]string{
		"whole-file-v1": "capture.redaction-verifier-unavailable", "experiment-evidence-record-v1": "",
	} {
		raw, err := json.Marshal(map[string]any{"capture_offers": []any{map[string]any{
			"offer_id": "redacted", "output_contract": contract, "availability": "available", "fidelity": "complete",
			"disclosure": "redacted", "redaction_policy": policy,
		}}})
		if err != nil {
			t.Fatal(err)
		}
		offers, err := capture.ParseOffers(raw, 1000)
		if err != nil {
			t.Fatal(err)
		}
		demand := processor.CaptureDemand{OutputContract: contract, Disclosure: "redacted", RedactionPolicy: &policy, ExportPolicy: "not-required"}
		result, err := captureDiagnostics([]processor.CaptureDemand{demand}, offers)
		if err != nil || len(result) > 1 || (len(result) == 1) != (code != "") || code != "" && result[0].Code != code {
			t.Fatal("redacted capture diagnostics =", result, err, "want", code)
		}
	}
}
