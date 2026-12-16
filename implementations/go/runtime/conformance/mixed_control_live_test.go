package conformance

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type reusableControlReference struct {
	Manifest backend.Manifest           `json:"manifest"`
	Source   json.RawMessage            `json:"source"`
	Intents  map[string]json.RawMessage `json:"intents"`
	Report   struct {
		Cases []struct {
			Name   string `json:"name"`
			Passed bool   `json:"passed"`
		} `json:"cases"`
	} `json:"report"`
}

func readReusableReference(t *testing.T) reusableControlReference {
	t.Helper()
	raw, err := os.ReadFile("testdata/mixed-control-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference reusableControlReference
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	return reference
}

type reusableControlCut struct{ orders map[string]int64 }

func (c *reusableControlCut) ResolveCut(_ context.Context, policy, intent admission.Fragment, _ binding.RuntimeSnapshotV1) (control.LiveCut, error) {
	cut := control.LiveCut{RequestRef: "episode-admission", EvidenceRefs: []string{"evidence:episode-admission"}}
	for _, state := range objectRows(listValue(document(policy.Document()), "states")) {
		cut.ActiveAuthorityBasisRefs = append(cut.ActiveAuthorityBasisRefs, stringsOf(listValue(state, "authority_basis_refs"))...)
		cut.AuthorizedScopeRefs = append(cut.AuthorizedScopeRefs, stringsOf(listValue(state, "scope_refs"))...)
	}
	slices.Sort(cut.ActiveAuthorityBasisRefs)
	cut.ActiveAuthorityBasisRefs = slices.Compact(cut.ActiveAuthorityBasisRefs)
	slices.Sort(cut.AuthorizedScopeRefs)
	cut.AuthorizedScopeRefs = slices.Compact(cut.AuthorizedScopeRefs)
	if intent != nil {
		doc := document(intent.Document())
		cut.RequestRef = stringValue(doc, "client_correlation_id")
		cut.EffectiveOrder = c.orders[cut.RequestRef]
		cut.EvidenceRefs = stringsOf(listValue(doc, "evidence_refs"))
	}
	return cut, nil
}

type reusableIdentity struct{ operator }

func (reusableIdentity) AuthorizationScopes() []string {
	return []string{"role:operator", "participant-control:" + referenceParticipant + ":" + referenceParticipant}
}

func (reusableIdentity) ParticipantAudienceSubjects() []control.ParticipantAudienceBinding {
	return []control.ParticipantAudienceBinding{{ParticipantAddress: referenceParticipant, AudienceScopeRef: "audience:red"}}
}

type reusableControlOperator struct{ reusableIdentity }

func (reusableControlOperator) AuthorizationScopes() []string {
	return []string{"role:operator", "participant-control:" + referenceParticipant + ":" + referenceParticipant, "participant-control:" + referenceParticipant + ":participant.behavior.supervisor-agent"}
}

type reusableParticipant struct {
	backend.ParticipantRuntime

	refuse bool
}

func (p *reusableParticipant) AdmitAction(ctx context.Context, request runtimecontract.ParticipantActionRequest, previous binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	if p.refuse {
		return runtimecontract.ApplyResult{Snapshot: previous, Diagnostics: []diagnostic.Diagnostic{{Code: "runtime.test-provider-rejected", Domain: "participant", Address: referenceParticipant, Severity: "error", Message: "The test backend refused the action."}}}, nil
	}
	return p.ParticipantRuntime.AdmitAction(ctx, request, previous)
}

type reusableMixedHarness struct{ liveMixedHarness }

func (h *reusableMixedHarness) Control(ctx context.Context, _ MixedRequest) (*MixedControlConfiguration, error) {
	t := h.test
	reference := readReusableReference(t)
	scenario, err := sdl.ParseWithContext(ctx, reusableCombinedSource(t, reference.Source), sdl.DefaultParseOptions())
	if err != nil {
		return nil, err
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		return nil, err
	}
	target, probe := participantLiveFixture(t, "permit") //nolint:contextcheck // The compiler-based fixture has no context parameter.
	target.Manifest = reference.Manifest
	target.Components.Time = mixedReferenceTime{}
	participant := &reusableParticipant{ParticipantRuntime: target.Components.Participant}
	target.Components.Participant = participant
	cut := &reusableControlCut{orders: map[string]int64{}}
	installed, err := control.NewMixedControlBinding(compiled.Model(), cut, nil)
	if err != nil {
		return nil, err
	}
	options := probe.Runtime
	options.Store = store.NewMemory()
	options.FlowSink = flowReferenceResolver{}
	options.EnforceFinalSinkFlowControl = new(true)
	options.MixedControl = installed
	options.Participants.OutcomeModel = compiled.Model()
	owner, err := liveAdmission()
	if err != nil {
		return nil, err
	}
	intent := func(transition string, revision int64, head *int64, order int64, key string) (admission.Fragment, error) {
		raw := strings.ReplaceAll(string(reference.Intents[transition]), "template", key)
		doc := document(json.RawMessage(raw))
		doc["expected_state_revision"] = json.Number(strconv.FormatInt(revision, 10))
		application := mapValue(doc, "application")
		if head == nil {
			return nil, invalid()
		}
		application["expected_history_head"] = json.Number(strconv.FormatInt(*head, 10))
		application["effective_order"] = json.Number(strconv.FormatInt(order, 10))
		cut.orders[key] = order
		return admission.AdmitFragment(owner, admission.ParticipantControlIntent, doc, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64})
	}
	return &MixedControlConfiguration{Target: target, Model: compiled.Model(), Runtime: options, Identity: reusableControlOperator{reusableIdentity{operator("target:stub")}}, Actor: reusableIdentity{operator("target:stub")}, Participant: referenceParticipant, Episode: "episode-1", TakeTransition: "take", ReturnTransition: "return", Action: probe.Action, Intent: intent, ApplyCondition: func(_ context.Context, condition string) (bool, error) {
		participant.refuse = condition == "dispatch-refused"
		return condition == conditionNominal || participant.refuse, nil
	}}, nil
}
func TestMixedReusableControlMatchesIndependentPython(t *testing.T) {
	reference := readReusableReference(t)
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range reference.Report.Cases {
		t.Run(expected.Name, func(t *testing.T) {
			report, err := runner.CheckMixed(t.Context(), &reusableMixedHarness{liveMixedHarness{test: t}}, []string{expected.Name})
			if err != nil {
				t.Fatal(err)
			}
			if len(report.Cases) != 1 || report.Cases[0].Passed != expected.Passed {
				t.Fatalf("independent reusable verdict differs: %+v", report.Cases)
			}
		})
	}
}

func reusableCombinedSource(t *testing.T, controlSource json.RawMessage) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../processor/testdata/compiled-participant-reference-2.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Name   string          `json:"name"`
		Source json.RawMessage `json:"source"`
	}
	if err = json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	var action map[string]any
	for _, row := range rows {
		if row.Name == "participant_behavior_runtime_carries_act607_authority_scope_metadata" {
			action = document(row.Source)
		}
	}
	if action == nil {
		t.Fatal("independent action source absent")
	}
	delete(action, "instantiation_provenance")
	control := document(controlSource)
	for _, key := range []string{"nodes", "entities", "agents", "behavior_specifications"} {
		base := mapValue(action, key)
		for name, value := range mapValue(control, key) {
			if _, present := base[name]; !present {
				base[name] = value
			}
		}
	}
	encoded, err := json.Marshal(action)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}
