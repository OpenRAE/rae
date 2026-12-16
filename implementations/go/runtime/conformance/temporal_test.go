package conformance

import (
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
)

func TestTemporalRequiresAnExplicitGuarantee(t *testing.T) {
	target, options := targetFixture(t, stub.DefaultOptions())
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	result, err := r.CheckTemporal(t.Context(), target, TemporalRequest{Source: options.ReferenceSource, Runtime: options.Runtime, Identity: options.Identity})
	if err != nil {
		t.Fatal(err)
	}
	if result.Passed || len(result.Diagnostics) != 1 || result.Diagnostics[0].Code != "conformance.participant-temporal-guarantee-failed" {
		t.Fatalf("unspecified guarantee passed: %+v", result)
	}
}
func TestTemporalInvalidInputIsValueFree(t *testing.T) {
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	result, err := r.CheckTemporal(t.Context(), Target{}, TemporalRequest{Source: []byte("PRIVATE-SENTINEL: [")})
	if err != nil {
		t.Fatal(err)
	}
	if result.Passed {
		t.Fatal("malformed temporal fixture passed")
	}
	for _, d := range result.Diagnostics {
		if strings.Contains(d.Message, "PRIVATE-SENTINEL") {
			t.Fatal("parser value leaked")
		}
	}
}
func TestTemporalRequiresEveryMetGuarantee(t *testing.T) {
	required := map[string]bool{"digest:a": true, "digest:b": true}
	assessments := []map[string]any{{"status": "met", "context": map[string]any{"binding": map[string]any{"contract_digest": "digest:a"}}}}
	if temporalGuaranteesHold(required, assessments) {
		t.Fatal("partial guarantee coverage passed")
	}
	assessments = append(assessments, map[string]any{"status": "met", "context": map[string]any{"binding": map[string]any{"contract_digest": "digest:b"}}})
	if !temporalGuaranteesHold(required, assessments) {
		t.Fatal("exact met guarantee coverage was refused")
	}
	assessments[1]["status"] = "unmeasured"
	if temporalGuaranteesHold(required, assessments) {
		t.Fatal("unmeasured guarantee passed")
	}
}

func TestTemporalPlanningUsesTheExplicitRealizationEnvelope(t *testing.T) {
	target, options := targetFixture(t, stub.DefaultOptions())
	request := TemporalRequest{Source: options.ReferenceSource, Envelope: options.Envelope}
	plan, err := temporalProbePlan(t.Context(), target, request, nil)
	if err != nil || plan.Plan == nil || errorsPresent(plan.Diagnostics) {
		t.Fatalf("explicit temporal planning context was lost: %v %+v", err, plan.Diagnostics)
	}
	request.Envelope = nil
	missing, err := temporalProbePlan(t.Context(), target, request, nil)
	if err == nil && missing.Plan != nil && !errorsPresent(missing.Diagnostics) {
		t.Fatal("manifest identity manufactured a constructive envelope")
	}
}
