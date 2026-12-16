package conformance

import (
	"context"
	"os"
	"strings"
	"testing"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type readbackHarness struct {
	requests []OpacityReadbackRequest
	stale    bool
}

func (h *readbackHarness) Cases(context.Context, Target) ([]OpacityCase, string, error) {
	return nil, "", nil
}
func (h *readbackHarness) ReportedObservation(context.Context, Target, OpacityCase, string) (OpacityObservation, error) {
	return OpacityObservation{}, nil
}
func (h *readbackHarness) BackendReadback(_ context.Context, _ Target, _ OpacityCase, r OpacityReadbackRequest) (OpacityReadback, error) {
	h.requests = append(h.requests, r)
	if h.stale && len(h.requests) > 1 {
		r = h.requests[0]
	}
	return OpacityReadback{Request: r, SourceRef: "backend:state", StateDigest: "sha256:" + strings.Repeat("a", 64)}, nil
}
func TestOpacityReadbackBindsFreshCollections(t *testing.T) {
	h := &readbackHarness{stale: true}
	probe := OpacityCase{Name: "case"}
	if _, err := collectReadback(t.Context(), h, Target{}, probe, "point", "before"); err != nil {
		t.Fatal(err)
	}
	if _, err := collectReadback(t.Context(), h, Target{}, probe, "point", "after"); err == nil {
		t.Fatal("stale readback was admitted")
	}
	if h.requests[0].CollectionID == h.requests[1].CollectionID {
		t.Fatal("collection nonce was reused")
	}
}
func TestOpacityTranscriptRequiresMeasuredWithholding(t *testing.T) {
	m := pointMeasurement{ingress: &operationFacts{state: stateFailed, id: "operation:one"}, replay: &operationFacts{state: stateFailed, id: "operation:one"}, egress: &operationFacts{result: "refused"}}
	projected := projectOpacity(m)
	if projected[keyDecision] != decisionDeny || projected[stageDelivery] != nil || projected["omission"] != nil {
		t.Fatalf("projection = %+v, want unknown withholding", projected)
	}
	m.egress.records = []map[string]any{{"occurrence": map[string]any{"stage": "delivery-attempted", "disposition": deliveryWithheld, "owning_occurrence_ref": "owner:one"}}}
	projected = projectOpacity(m)
	if projected[stageDelivery] != deliveryWithheld || projected["omission"] != "recorded-at-governed-opportunity" {
		t.Fatal(projected)
	}
}
func TestOpacityNoExecutionCannotPass(t *testing.T) {
	target := policyTarget(t)
	doc := manifestDocument(target)
	for _, v := range listValue(participantCapability(target), "feature_support") {
		row, ok := v.(map[string]any)
		if !ok {
			t.Fatal("manifest feature is not an object")
		}
		if row["feature"] == "participant_predicate_opacity" {
			row["support_level"] = "exact"
		}
	}
	_ = doc
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	c, err := r.unsupportedOpacity(target)
	if err != nil {
		t.Fatal(err)
	}
	if c.Passed || c.Outcome != portable.OutcomeUnsupported || c.RealizationOwner != ownerDeclaration || c.EvidenceOrigin != "declaration" {
		t.Fatal(c)
	}
}

func TestOpacityConfigurationCommitsTheSuppliedBehaviorModel(t *testing.T) {
	raw, err := os.ReadFile("../../processor/testdata/autonomous-v1.sdl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	scenario, err := sdl.Parse(raw, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(mapValue(compiled.Model().Document(), "behavior_specifications")) == 0 {
		t.Fatal("reference has no behavior specification")
	}
	target := policyTarget(t)
	probe := OpacityCase{Points: [2]OpacityPoint{{Reference: "point:one"}, {Reference: "point:two"}}}
	points := []pointMeasurement{{}, {}}
	before, err := opacityConfiguration(target, probe, "manifest", points, "12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	probe.Runtime.Participants.OutcomeModel = compiled.Model()
	after, err := opacityConfiguration(target, probe, "manifest", points, "12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("the executed behavior model is absent from the configuration commitment")
	}
}
