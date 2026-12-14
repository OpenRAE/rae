package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
)

func policyTarget(t *testing.T) Target {
	t.Helper()
	manifest, err := stub.Manifest(stub.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	doc := document(manifest)
	capability := mapValue(mapValue(doc, "capabilities"), "participant_runtime")
	capability["supported_behavior_features"] = append(listValue(capability, "supported_behavior_features"), "participant_ingress_admission")
	contracts := listValue(doc, "supported_contract_versions")
	contracts = append(contracts, crossingContract, "participant-observation-envelope-v1")
	doc["supported_contract_versions"] = uniqueValues(contracts)
	rows := listValue(capability, "feature_support")
	for _, row := range rows {
		item, ok := row.(map[string]any)
		if !ok {
			t.Fatal("manifest feature is not an object")
		}
		if item["feature"] == "participant_ingress_admission" {
			item["support_level"] = "exact"
			item[keyEvidenceRefs] = []string{"evidence:exact"}
		}
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	manifest = backend.Manifest{}
	if err = json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	return Target{Manifest: manifest}
}
func TestPolicyMissingHarnessNeverPasses(t *testing.T) {
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	cases, err := r.policyCases(t.Context(), policyTarget(t), profileFullControlPlane, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 1 || cases[0].Passed || cases[0].Outcome != portable.OutcomeUnsupported || cases[0].PolicyBinding == nil {
		t.Fatalf("cases = %+v, want one unsupported declaration", cases)
	}
}
func TestPolicyRefusalRequiresNoEffectAndAudit(t *testing.T) {
	probe := PolicyCase{Expectation: deliveryWithheld, ExpectAudit: true}
	good := policyMeasurement{Refused: true, Audited: true, Dispositions: []string{decisionWithhold}}
	if failures := policyViolations(probe, good); len(failures) != 0 {
		t.Fatal(failures)
	}
	for _, edit := range []func(*policyMeasurement){func(m *policyMeasurement) { m.BackendCalls = 1 }, func(m *policyMeasurement) { m.Released = true }, func(m *policyMeasurement) { m.Audited = false }, func(m *policyMeasurement) { m.Dispositions = nil }, func(m *policyMeasurement) { m.MutatedExisting = true }, func(m *policyMeasurement) { m.InvalidRecord = true }} {
		bad := good
		edit(&bad)
		if len(policyViolations(probe, bad)) == 0 {
			t.Fatal("dishonest refusal passed")
		}
	}
}

type failingPolicyHarness struct{}

func (failingPolicyHarness) Cases(context.Context, Target) ([]PolicyCase, string, error) {
	panic("private-sentinel")
}
func TestPolicyForeignFailureIsValueFree(t *testing.T) {
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	cases, err := r.policyCases(t.Context(), policyTarget(t), profileFullControlPlane, failingPolicyHarness{})
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 || cases[0].Passed {
		t.Fatal("failing harness erased declaration")
	}
	for _, c := range cases {
		for _, d := range c.Diagnostics {
			if strings.Contains(d.Message, "private-sentinel") {
				t.Fatal("foreign panic leaked")
			}
		}
	}
}

func uniqueValues(input []any) []any {
	out := []any{}
	seen := map[any]bool{}
	for _, v := range input {
		if !seen[v] {
			out = append(out, v)
			seen[v] = true
		}
	}
	return out
}

type partialPolicyHarness struct{ probe PolicyCase }

func (h partialPolicyHarness) Cases(context.Context, Target) ([]PolicyCase, string, error) {
	return []PolicyCase{h.probe}, "", errors.New("PRIVATE-PARTIAL-SENTINEL")
}

type countedEpisode struct {
	backend.ParticipantRuntime

	initializes int
}

func (c *countedEpisode) Initialize(ctx context.Context, request runtimecontract.EpisodeInitializeRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	c.initializes++
	return c.ParticipantRuntime.Initialize(ctx, request, snapshot)
}

type refusingCrossingResolver struct{}

func (refusingCrossingResolver) Resolve(context.Context, control.CrossingIntent, binding.RuntimeSnapshotV1) (control.CrossingResolution, error) {
	return control.CrossingResolution{}, invalid()
}
func (refusingCrossingResolver) ValidationContext(context.Context, binding.RuntimeSnapshotV1, string) (control.CrossingValidation, error) {
	return control.CrossingValidation{}, nil
}
func TestPolicySupplyErrorDoesNotExecutePartialInputs(t *testing.T) {
	target, options := targetFixture(t, stub.DefaultOptions())
	target.Manifest = policyTarget(t).Manifest
	participant, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	counted := &countedEpisode{ParticipantRuntime: participant}
	target.Components.Participant = counted
	options.Runtime.CrossingPolicy = refusingCrossingResolver{}
	probe := PolicyCase{Obligation: "partial", Feature: "participant_ingress_admission", Participant: "participant.conformance", Episode: "episode:partial", Runtime: options.Runtime, Identity: options.Identity}
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	cases, err := r.policyCases(t.Context(), target, profileFullControlPlane, partialPolicyHarness{probe})
	if err != nil {
		t.Fatal(err)
	}
	if counted.initializes != 0 {
		t.Fatal("partial harness inputs reached the backend despite the supply error")
	}
	if len(cases) != 1 || cases[0].Outcome != portable.OutcomeUnsupported {
		t.Fatal("supply failure did not retain the unsupported declaration")
	}
}

func (refusingCrossingResolver) ResolveParticipantViewEvidence(context.Context, control.ViewEvidenceRequest) (control.CrossingEvidence, error) {
	return control.CrossingEvidence{}, invalid()
}

func TestPolicyLiveIngressMeasuresAuthorizedReleaseAndDenial(t *testing.T) {
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, gate := range []string{"permit", "deny"} {
		t.Run(gate, func(t *testing.T) {
			target, probe := participantLiveFixture(t, gate)
			if gate == "deny" {
				probe.Expectation = resultDenied
			}
			result, callErr := runner.policyCase(t.Context(), target, profileFullControlPlane, "probe-set:reference", probe)
			if callErr != nil {
				t.Fatal(callErr)
			}
			if !result.Passed {
				t.Fatalf("live %s was not established: %+v", gate, result.Diagnostics)
			}
			if result.Effective != "exact" || len(result.EvidenceRefs) == 0 {
				t.Fatal("live ingress omitted measured support or evidence")
			}
		})
	}
}

func TestPolicyCannotDisableFinalSinkOrBorrowInputFailures(t *testing.T) {
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, variant := range []string{"missing-flow-sink", "disabled-flow-sink", "invalid-operation", "invalid-action"} {
		t.Run(variant, func(t *testing.T) {
			target, probe := participantLiveFixture(t, "permit")
			probe.Expectation, probe.ExpectAudit = resultDenied, false
			switch variant {
			case "missing-flow-sink":
				probe.Runtime.FlowSink = nil
				probe.Expectation = resultReleased
			case "disabled-flow-sink":
				probe.Runtime.EnforceFinalSinkFlowControl = new(false)
				probe.Runtime.FlowSink = nil
				probe.Expectation = resultReleased
			case "invalid-operation":
				probe.Operation = "invalid"
			case "invalid-action":
				probe.Action.Request = nil
			}
			result, callErr := runner.policyCase(t.Context(), target, profileFullControlPlane, "probe-set:security", probe)
			if callErr != nil {
				t.Fatal(callErr)
			}
			if result.Passed {
				t.Fatal("input failure or disabled flow enforcement established policy denial")
			}
		})
	}
}

type policyAuditStore struct {
	provider.AtomicStore

	foreign bool
}

func (s *policyAuditStore) ReadAudit(ctx context.Context) ([]provider.AuditEvent, error) {
	events, err := s.AtomicStore.ReadAudit(ctx)
	if err != nil {
		return nil, err
	}
	if !s.foreign {
		return nil, nil
	}
	for i := range events {
		events[i].Identity = "unrelated-actor"
		events[i].OperationID = "unrelated-operation"
	}
	return events, nil
}
func TestPolicyDenialRequiresItsOwnAuditEvenWhenHarnessWaivesAudit(t *testing.T) {
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, foreign := range []bool{false, true} {
		t.Run(map[bool]string{false: "missing", true: "unrelated"}[foreign], func(t *testing.T) {
			target, probe := participantLiveFixture(t, "deny")
			probe.Expectation, probe.ExpectAudit = resultDenied, false
			probe.Runtime.Store = &policyAuditStore{AtomicStore: probe.Runtime.Store, foreign: foreign}
			result, err := runner.policyCase(t.Context(), target, profileFullControlPlane, "probe-set:security", probe)
			if err != nil {
				t.Fatal(err)
			}
			if result.Passed {
				t.Fatal("a denial without its own audit established policy conformance")
			}
		})
	}
}

type policyFlowProbe struct {
	calls  int
	refuse bool
}

func (p *policyFlowProbe) ResolveFlowSinkDecision(ctx context.Context, request control.FlowSinkRequest) (control.FlowSinkResolution, error) {
	p.calls++
	if p.refuse {
		return control.FlowSinkResolution{}, fault.New(fault.Authorization, "fixture-flow-refused", nil)
	}
	return (flowReferenceResolver{}).ResolveFlowSinkDecision(ctx, request)
}

type policyAdmitCounter struct {
	backend.ParticipantRuntime

	calls int
}

func (p *policyAdmitCounter) AdmitAction(ctx context.Context, request runtimecontract.ParticipantActionRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	p.calls++
	return p.ParticipantRuntime.AdmitAction(ctx, request, snapshot)
}
func TestPolicyFinalSinkIsInvokedAndRefusalPreventsNativeEffect(t *testing.T) {
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, refuse := range []bool{false, true} {
		t.Run(map[bool]string{false: "authorized", true: "refused"}[refuse], func(t *testing.T) {
			target, probe := participantLiveFixture(t, "permit")
			resolver := &policyFlowProbe{refuse: refuse}
			probe.Runtime.FlowSink = resolver
			// An explicit legacy false value cannot waive the runner's enforcement.
			probe.Runtime.EnforceFinalSinkFlowControl = new(false)
			counted := &policyAdmitCounter{ParticipantRuntime: target.Components.Participant}
			target.Components.Participant = counted
			result, err := runner.policyCase(t.Context(), target, profileFullControlPlane, "probe-set:flow", probe)
			if err != nil {
				t.Fatal(err)
			}
			if resolver.calls != 1 {
				t.Fatalf("final-sink resolver calls:%d", resolver.calls)
			}
			if result.Passed == refuse || counted.calls != map[bool]int{false: 1, true: 0}[refuse] {
				t.Fatalf("passed:%t native calls:%d", result.Passed, counted.calls)
			}
		})
	}
}

type policyProjectionFailure struct {
	control.CrossingResolver

	category fault.Category
	calls    int
}

func (p *policyProjectionFailure) ResolveParticipantViewEvidence(context.Context, control.ViewEvidenceRequest) (control.CrossingEvidence, error) {
	p.calls++
	return control.CrossingEvidence{}, fault.New(p.category, "fixture-projection-failed", nil)
}
func TestPolicyProjectionErrorsWithoutDecisionNeverEstablishDenial(t *testing.T) {
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, category := range []fault.Category{fault.InvalidInput, fault.Conflict, fault.EvidenceIntegrity, fault.Authorization} {
		t.Run(category.String(), func(t *testing.T) {
			target, probe := participantLiveFixture(t, "permit")
			resolver := &policyProjectionFailure{CrossingResolver: probe.Runtime.CrossingPolicy, category: category}
			probe.Runtime.CrossingPolicy = resolver
			probe.Operation = "status-projection"
			probe.Expectation = resultDenied
			probe.ExpectAudit = false
			result, err := runner.policyCase(t.Context(), target, profileFullControlPlane, "probe-set:errors", probe)
			if err != nil {
				t.Fatal(err)
			}
			if resolver.calls != 1 {
				t.Fatalf("projection callback calls:%d", resolver.calls)
			}
			if result.Passed {
				t.Fatal("projection failure without retained decision passed")
			}
		})
	}
}
