package conformance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

type opacityParticipant struct {
	backend.ParticipantRuntime

	mu      sync.Mutex
	effects []string
}

func (p *opacityParticipant) AdmitAction(ctx context.Context, request runtimecontract.ParticipantActionRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	input, err := runtimecontract.ParticipantActionInputFor(request)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	p.mu.Lock()
	p.effects = append(p.effects, input.ActionInstanceID)
	p.mu.Unlock()
	return p.ParticipantRuntime.AdmitAction(ctx, request, snapshot)
}
func (p *opacityParticipant) digest() (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return commitment(map[string]any{"effects": nonNilStrings(p.effects)})
}

type opacityReferencePolicy struct {
	participantPolicyReference

	support, binding admission.Fragment
	lateError        bool
	evidence         control.CrossingEvidence
}

func (p *opacityReferencePolicy) Resolve(ctx context.Context, intent control.CrossingIntent, snapshot binding.RuntimeSnapshotV1) (control.CrossingResolution, error) {
	resolution, err := p.participantPolicyReference.Resolve(ctx, intent, snapshot)
	resolution.OpacityEnforcement = p.binding
	return resolution, err
}
func (p *opacityReferencePolicy) ValidationContext(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string) (control.CrossingValidation, error) {
	if p.lateError {
		return control.CrossingValidation{}, errors.New("PRIVATE-LATE-CONTEXT-DETAIL")
	}
	witness, err := p.participantPolicyReference.ValidationContext(ctx, snapshot, participant)
	witness.OpacityEnforcementSupports = []admission.Fragment{p.support}
	return witness, err
}
func (p *opacityReferencePolicy) ResolveParticipantViewEvidence(context.Context, control.ViewEvidenceRequest) (control.CrossingEvidence, error) {
	return p.evidence, nil
}

type opacityParticipantIdentity struct{ participantIdentity }

func (opacityParticipantIdentity) ParticipantAudienceSubjects() []control.ParticipantAudienceBinding {
	return []control.ParticipantAudienceBinding{{ParticipantAddress: referenceParticipant, AudienceScopeRef: "audience:red-operator"}}
}

type liveOpacityHarness struct {
	probe             OpacityCase
	observation       OpacityObservation
	backend           *opacityParticipant
	corruptReadback   bool
	lateCallbackError bool
	readbackMode      string
	cached            *OpacityReadback
}

func (h *liveOpacityHarness) Cases(context.Context, Target) ([]OpacityCase, string, error) {
	digest, err := commitment(map[string]any{"probe_set": "participant-opacity-backend/rev2"})
	return []OpacityCase{h.probe}, digest, err
}
func (h *liveOpacityHarness) ReportedObservation(context.Context, Target, OpacityCase, string) (OpacityObservation, error) {
	return h.observation, nil
}
func (h *liveOpacityHarness) BackendReadback(_ context.Context, _ Target, _ OpacityCase, request OpacityReadbackRequest) (OpacityReadback, error) {
	if h.lateCallbackError && request.Phase == "after" {
		for _, point := range h.probe.Points {
			if point.Reference != request.PointRef {
				continue
			}
			resolver, ok := point.Resolver.(*opacityReferencePolicy)
			if !ok {
				return OpacityReadback{}, invalid()
			}
			resolver.lateError = true
		}
	}
	digest, err := h.backend.digest()
	if h.corruptReadback && request.Phase == "after" {
		digest, err = commitment(map[string]any{"uncontained_effect": true})
	}
	readback := OpacityReadback{Request: request, SourceRef: "backend-state:readback-double", StateDigest: digest}
	switch h.readbackMode {
	case "cached":
		if h.cached != nil {
			return *h.cached, nil
		}
		h.cached = &readback
	case "wrong-point":
		readback.Request.PointRef = "another-point"
	case "different-source":
		readback.SourceRef = request.Phase
	case "missing":
		return OpacityReadback{}, nil
	}
	return readback, err
}
func declareOpacityFeatures(t *testing.T, target *Target) {
	t.Helper()
	doc := manifestDocument(*target)
	capability := mapValue(mapValue(doc, "capabilities"), "participant_runtime")
	levels := map[string]string{"participant_ingress_admission": "exact", "participant_egress_projection": "exact", "participant_transformation": "exact", opacityFeature: "bounded"}
	features := listValue(capability, "supported_behavior_features")
	for name := range levels {
		if !slices.Contains(features, any(name)) {
			features = append(features, name)
		}
	}
	capability["supported_behavior_features"] = features
	for _, row := range objectRows(listValue(capability, "feature_support")) {
		name := stringValue(row, "feature")
		level, selected := levels[name]
		if !selected {
			continue
		}
		row["support_level"], row["evidence_refs"] = level, []string{"evidence:exact-support"}
		if name == opacityFeature {
			row["constraint_refs"] = []string{"profile:" + opacityProfile + "@" + opacityRevision}
			row["limitation_refs"] = []string{"limitation:bounded-reference-runtime"}
		}
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	target.Manifest = backend.Manifest{}
	if err = json.Unmarshal(raw, &target.Manifest); err != nil {
		t.Fatal(err)
	}
}
func opacityLiveFixture(t *testing.T) (Target, *liveOpacityHarness) {
	t.Helper()
	target, policy := participantLiveFixture(t, "permit")
	declareOpacityFeatures(t, &target)
	participant := &opacityParticipant{ParticipantRuntime: target.Components.Participant}
	target.Components.Participant = participant
	raw, err := os.ReadFile("../../contract/admission/testdata/participant-opacity-runtime-reference.json")
	if err != nil {
		t.Fatal(err)
	}
	supportDoc := document(json.RawMessage(raw))
	owner, err := liveAdmission()
	if err != nil {
		t.Fatal(err)
	}
	limits := ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}
	support, err := admission.AdmitFragment(owner, admission.OpacitySupport, supportDoc, limits)
	if err != nil {
		t.Fatal(err)
	}
	bindingDoc := mapValue(supportDoc, "binding")
	enforcement, err := admission.AdmitFragment(owner, admission.OpacityEnforcement, bindingDoc, limits)
	if err != nil {
		t.Fatal(err)
	}
	basePolicy, ok := policy.Runtime.CrossingPolicy.(*participantPolicyReference)
	if !ok {
		t.Fatal("wrong policy fixture")
	}
	policy.Runtime.Store = nil
	policy.Runtime.EnforceFinalSinkFlowControl = new(false)
	evidence := *policy.Action.Evidence
	evidence.AudienceScopeRef = "audience:red-operator"
	policy.Action.Evidence = &evidence
	protected := &opacityReferencePolicy{policy: basePolicy.policy, gate: "permit", support: support, binding: enforcement, evidence: evidence}
	complement := &opacityReferencePolicy{policy: basePolicy.policy, gate: "deny", support: support, binding: enforcement, evidence: evidence}
	environment, err := commitment(map[string]any{"environment": "in-process-double"})
	if err != nil {
		t.Fatal(err)
	}
	probe := OpacityCase{Name: "observed-uniform-denial", ProfileID: opacityProfile, ProfileRevision: opacityRevision, ProfileDigest: stringValue(bindingDoc, "profile_digest"), Points: [2]OpacityPoint{{Reference: stringValue(supportDoc, "predicate_positive_case_ref"), Resolver: protected}, {Reference: stringValue(supportDoc, "predicate_negative_case_ref"), Resolver: complement}}, Participant: referenceParticipant, Episode: "episode:governed", Key: "opacity-probe", EnvironmentDigest: environment, Runtime: policy.Runtime, Identity: opacityParticipantIdentity{participantIdentity{operator("target:stub")}}, Action: policy.Action, Evidence: &evidence, EvidenceRefs: []string{"conformance:participant-opacity-backend:observed-transcript"}, Limitations: []string{"Limited to the named finite profile and probe set."}, ExplicitNonClaims: []string{"No universal backend opacity, proof, model check, or cross-backend equivalence."}}
	return target, &liveOpacityHarness{probe: probe, observation: referenceOpacityObservation(t), backend: participant}
}
func TestOpacityLiveContainmentAndIndependentReadback(t *testing.T) {
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	target, harness := opacityLiveFixture(t)
	cases, err := runner.opacityCases(t.Context(), target, harness, portable.HermeticLive)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 1 || !cases[0].Passed {
		t.Fatalf("contained pair did not pass: %+v", cases)
	}
	result := cases[0]
	if result.RealizationOwner != "runtime-mediated" || result.EvidenceOrigin != "observed-execution" || len(result.ClaimBindings) != 1 || result.ClaimBindings[0].AssuranceAxis != "backend-declaration" {
		t.Fatal("runtime mediation was upgraded to native realization")
	}
	target, harness = opacityLiveFixture(t)
	harness.corruptReadback = true
	cases, err = runner.opacityCases(t.Context(), target, harness, portable.HermeticLive)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 1 || cases[0].Passed {
		t.Fatal("independent external effect was hidden by a constant transcript")
	}
}

func TestOpacityLateForeignContextFailureIsLoggedWithoutValues(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&output, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	target, harness := opacityLiveFixture(t)
	harness.lateCallbackError = true
	measured, err := runner.measureOpacityPoint(t.Context(), target, harness, harness.probe, harness.probe.Points[0])
	if err != nil {
		t.Fatal(err)
	}
	if measured.historyValid || len(measured.failures) == 0 {
		t.Fatal("a failed independent recheck established runtime mediation")
	}
	if strings.Count(output.String(), "level=ERROR") != 1 || strings.Contains(output.String(), "PRIVATE-LATE-CONTEXT-DETAIL") {
		t.Fatalf("late callback log was absent, duplicated or unsafe: %s", output.String())
	}
}

func TestOpacityIndependentReadbackAndProbeBindingsCannotBeSubstituted(t *testing.T) {
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"cached", "wrong-point", "different-source", "missing", "fabricated-transcript", "same-points", "wrong-environment", "wrong-profile", "supplied-store", "no-runtime-containment", "unbound-support"} {
		t.Run(mode, func(t *testing.T) {
			target, harness := opacityLiveFixture(t)
			alterOpacityWitness(t, harness, mode)
			cases, err := runner.opacityCases(t.Context(), target, harness, portable.HermeticLive)
			if err != nil {
				t.Fatal(err)
			}
			if len(cases) != 1 || cases[0].Passed {
				t.Fatalf("substituted %s witness passed", mode)
			}
		})
	}
}
func alterOpacityWitness(t *testing.T, harness *liveOpacityHarness, mode string) {
	t.Helper()
	switch mode {
	case "cached", "wrong-point", "different-source", "missing":
		harness.readbackMode = mode
	case "fabricated-transcript":
		harness.observation.PayloadReleased = true
	case "same-points":
		harness.probe.Points[1].Reference = harness.probe.Points[0].Reference
	case "wrong-environment":
		harness.probe.EnvironmentDigest = "sha256:BAD"
	case "wrong-profile":
		harness.probe.ProfileID = "unknown-profile"
	case "supplied-store":
		harness.probe.Runtime.Store = store.NewMemory()
	case "no-runtime-containment", "unbound-support":
		for _, point := range harness.probe.Points {
			resolver, ok := point.Resolver.(*opacityReferencePolicy)
			if !ok {
				t.Fatal("wrong protected resolver")
			}
			if mode == "no-runtime-containment" {
				resolver.binding = nil
				resolver.support = nil
			} else {
				resolver.support = nil
			}
		}
	}
}
