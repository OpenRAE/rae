package control

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

const v1PrivateCallbackDetail = "synthetic private v1 callback detail"

func TestRuntimeControlV1FactOnlySelectionPreservesIncumbentGate(t *testing.T) {
	t.Run("permit", func(t *testing.T) {
		owner := governedProductionTestOwner(t)
		identity, request, _, component := prepareGovernedTestAction(t, owner, "", nil)
		installV1IngressFactOnly(t, owner, policyPermit)
		receipt, err := owner.Submit(t.Context(), identity, request)
		if err != nil {
			t.Fatal(err)
		}
		checkGovernedCut(t, component, receipt, "", stateSucceeded, 1, 3)
		checkV1FactOnlyComposition(t, owner, controlEligible)
		checkV1RetainsCommittedCrossingReference(t, owner)
	})
	t.Run("fact-only deny", func(t *testing.T) {
		owner := governedProductionTestOwner(t)
		identity, request, _, component := prepareGovernedTestAction(t, owner, "", nil)
		installV1IngressFactOnly(t, owner, policyDeny)
		checkV1IngressRefusal(t, owner, identity, request, component, "control-deny")
		checkV1FactOnlyComposition(t, owner, policyDeny)
	})
	t.Run("deny", func(t *testing.T) {
		owner := governedProductionTestOwner(t)
		identity, request, _, component := prepareGovernedTestAction(t, owner, "", nil)
		resolver := installV1EffectIngressWitness(t, owner, "teaching-inject")
		resolver.gateDisposition = policyDeny
		checkV1IngressRefusal(t, owner, identity, request, component, "control-deny")
		checkV1ResolvedComposition(t, owner, policyDeny, "incumbent-gates", 2)
	})
}

func checkV1RetainsCommittedCrossingReference(t *testing.T, owner *runtimeOwner) {
	t.Helper()
	snapshot, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	evaluations, _ := snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	request := recoveredControlContext(t, evaluations[governedTestParticipant][0])
	crossing := controlChild(request, "crossing")
	history, _ := snapshot.Snapshot.ParticipantCrossingHistory.Value()
	decision := history[governedTestParticipant][1]
	digest, err := commitmentOf(decision)
	id, _ := decision.EventId.Value()
	if err != nil || crossing[keyReference] != id || crossing[keyDigest] != digest {
		t.Fatalf("the v1 request does not name the exact committed crossing decision record: %v", err)
	}
}

func installV1IngressFactOnly(t *testing.T, owner *runtimeOwner, incumbent string) *witnessControlResolver {
	t.Helper()
	resolver := v1IngressWitness(t, owner)
	resolver.gateDisposition = incumbent
	selection := controlChild(resolver.request, "selection")
	selection["slots"] = []any{controlWitnessFirst(t, selection["slots"])}
	bindLiveV1ControlWitness(t, owner, resolver, selection, witnessControlProvider{resolver})
	return resolver
}

func checkV1FactOnlyComposition(t *testing.T, owner *runtimeOwner, want string) {
	t.Helper()
	histories := providerEvaluationHistory(t, owner)[governedTestParticipant]
	if len(histories) != 1 {
		t.Fatalf("retained v1 evaluations = %d, want 1", len(histories))
	}
	evaluation, err := transportObject(histories[0])
	results := controlIndexedRows(evaluation["results"], keySlotID)
	composition := controlChild(evaluation, "composition")
	if err != nil || len(results) != 1 || results["fact"][keyStatus] != controlResolved || composition[keyDisposition] != want {
		t.Fatalf("resolved fact did not retain the incumbent composition %q: %v", want, err)
	}
}

func TestRuntimeControlV1RefusesMalformedMissingAndDuplicateResults(t *testing.T) {
	for _, row := range []struct {
		name       string
		fact, rule string
		reply      func(request admission.Fragment, fact []admission.Fragment) []admission.Fragment
	}{
		{"wrong fragment contract", stateFailed, stateFailed, func(request admission.Fragment, _ []admission.Fragment) []admission.Fragment {
			return []admission.Fragment{request}
		}},
		{"missing rule", controlResolved, controlMissing, func(_ admission.Fragment, fact []admission.Fragment) []admission.Fragment {
			return fact
		}},
		{"duplicate fact", stateFailed, stateFailed, func(_ admission.Fragment, fact []admission.Fragment) []admission.Fragment {
			return []admission.Fragment{fact[0], fact[0]}
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner := governedProductionTestOwner(t)
			identity, request, _, component := prepareGovernedTestAction(t, owner, "", nil)
			resolver := v1IngressWitness(t, owner)
			var calls int
			callback := v1ProviderCallback(func(ctx context.Context, request admission.Fragment) ([]admission.Fragment, error) {
				calls++
				facts, err := (witnessControlProvider{resolver}).Resolve(ctx, request)
				if err != nil {
					return nil, err
				}
				return row.reply(request, facts), nil
			})
			bindLiveV1ControlWitness(t, owner, resolver, controlChild(resolver.request, "selection"), callback)
			checkV1IngressRefusal(t, owner, identity, request, component, "control-failed")
			if calls != 1 {
				t.Fatalf("v1 provider calls = %d, want 1", calls)
			}
			checkV1FailedEvaluation(t, owner, row.fact, row.rule)
		})
	}
}

func TestRuntimeControlV1KeepsPrivateCallbackErrorsOutOfRefusal(t *testing.T) {
	for _, layer := range []string{"provider", "resolver"} {
		t.Run(layer, func(t *testing.T) {
			owner := governedProductionTestOwner(t)
			identity, request, _, component := prepareGovernedTestAction(t, owner, "", nil)
			original := v1IngressWitness(t, owner)
			var calls int
			provider := v1ProviderCallback(func(context.Context, admission.Fragment) ([]admission.Fragment, error) {
				calls++
				return nil, errors.New(v1PrivateCallbackDetail)
			})
			var resolver ControlResolver = original
			reason := "control-failed"
			if layer == "resolver" {
				resolver = privateV1ResolverError{ControlResolver: original, calls: &calls}
				reason = "control-unresolved"
			}
			bindLiveV1ControlWitness(t, owner, resolver, controlChild(original.request, "selection"), provider)
			checkV1IngressRefusal(t, owner, identity, request, component, reason)
			if calls != 1 {
				t.Fatalf("v1 callback calls = %d, want 1", calls)
			}
			if layer == "provider" {
				checkV1FailedEvaluation(t, owner, stateFailed, stateFailed)
			} else if len(providerEvaluationHistory(t, owner)[governedTestParticipant]) != 0 {
				t.Fatal("resolver failure retained an evaluation")
			}
		})
	}
}

func TestRuntimeControlV1RefusesStaleCutsAndUninstalledSelections(t *testing.T) {
	for _, row := range []struct {
		name, reason, disposition string
		change                    func(map[string]any)
	}{
		{"stale heads", "control-stale-cut", controlStale, func(request map[string]any) {
			controlChild(request, keyContext)["expected_history_heads"] = []any{witnessReference("history", "previous-head", controlWitnessDigest)}
		}},
		{"reconstructed crossing", "control-stale-cut", controlStale, func(request map[string]any) {
			controlChild(controlChild(request, keyContext), "crossing")["ref"] = "reconstructed-crossing"
		}},
		{"different selection", "control-unadmitted-selection", policyUnresolved, func(request map[string]any) {
			controlChild(request, "selection")["selection_id"] = "uninstalled-selection"
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner := governedProductionTestOwner(t)
			identity, request, _, component := prepareGovernedTestAction(t, owner, "", nil)
			resolver := v1IngressWitness(t, owner)
			resolver.beforeAdmission = row.change
			var calls int
			provider := v1ProviderCallback(func(context.Context, admission.Fragment) ([]admission.Fragment, error) {
				calls++
				return nil, errors.New(v1PrivateCallbackDetail)
			})
			bindLiveV1ControlWitness(t, owner, resolver, controlChild(resolver.request, "selection"), provider)
			checkV1IngressRefusal(t, owner, identity, request, component, row.reason)
			if calls != 0 || len(providerEvaluationHistory(t, owner)[governedTestParticipant]) != 0 {
				t.Fatal("invalid v1 context invoked a provider or retained an evaluation")
			}
			events, err := owner.Audit(t.Context(), identity)
			if err != nil || len(events) == 0 || events[len(events)-1].Details["control_disposition"] != row.disposition {
				t.Fatalf("refusal did not retain disposition %q: %v", row.disposition, err)
			}
		})
	}
}

func TestRuntimeControlV1MissingMandatoryFactPreventsStatusDelivery(t *testing.T) {
	fixture := prepareStatusFinalSink(t, controlIngressFlowTemplate(t), controlIngressFlowCase{})
	owner, identity := fixture.owner, fixture.identity
	installLiveControlWitness(t, owner, identity.participant, "episode:governed", "audience:red")
	var calls int
	owner.participantControl.input.Providers["influence"] = v1ProviderCallback(func(context.Context, admission.Fragment) ([]admission.Fragment, error) {
		calls++
		return nil, nil
	})
	view, _, err := fixture.service.ReadStatus(t.Context(), identity, identity.participant, fixture.scope)
	category, _ := fault.CategoryOf(err)
	if category != fault.Authorization || view != nil || calls != 1 || fixture.backend.calls != 0 {
		t.Fatalf("mandatory v1 fact omission did not prevent status delivery: %v", err)
	}
	snapshot, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	crossings, _ := snapshot.Snapshot.ParticipantCrossingHistory.Value()
	stream := crossings[identity.participant]
	if len(stream) != 2 {
		t.Fatalf("v1 refusal retained %d crossing events, want request and decision", len(stream))
	}
	for _, row := range stream {
		crossing, decodeErr := transportObject(row)
		if decodeErr != nil || controlChild(crossing, "occurrence")["stage"] == "delivered" {
			t.Fatalf("v1 refusal retained an invalid or delivered crossing: %v", decodeErr)
		}
	}
	histories, _ := snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	if len(histories[identity.participant]) != 1 {
		t.Fatal("omitting the mandatory fact lost the failed evaluation")
	}
	evaluation, err := transportObject(histories[identity.participant][0])
	results := controlIndexedRows(evaluation["results"], keySlotID)
	if err != nil || len(results) != 1 || results["fact"][keyStatus] != controlMissing ||
		controlChild(evaluation, "composition")[keyDisposition] != stateFailed {
		t.Fatalf("omitting the mandatory fact did not retain a missing result and failed composition: %v", err)
	}
}

func TestRuntimeControlV1PermittingCompositionDeliversStatus(t *testing.T) {
	fixture := prepareStatusFinalSink(t, controlIngressFlowTemplate(t), controlIngressFlowCase{})
	owner, identity := fixture.owner, fixture.identity
	installLiveControlWitness(t, owner, identity.participant, "episode:governed", "audience:red")
	view, _, err := fixture.service.ReadStatus(t.Context(), identity, identity.participant, fixture.scope)
	if err != nil || view == nil || fixture.backend.calls != 0 {
		t.Fatalf("eligible v1 composition did not release its status view: %v", err)
	}
	participant, _ := view.ParticipantAddress.Value()
	if participant != identity.participant {
		t.Fatalf("eligible v1 composition delivered a view for %q", participant)
	}
	checkV1FactOnlyComposition(t, owner, controlEligible)
}

func TestRuntimeControlV1ValidationCannotReenterAdmission(t *testing.T) {
	owner := governedProductionTestOwner(t)
	identity, request, _, component := prepareGovernedTestAction(t, owner, "", nil)
	original := installV1IngressFactOnly(t, owner, policyPermit)
	const participant = "participant.behavior.reentrant"
	command, err := ParticipantCommand(ParticipantCommandInput{
		Initialize: &runtimecontract.EpisodeInitializeRequest{ParticipantAddress: participant},
	})
	if err != nil {
		t.Fatal(err)
	}
	var checked bool
	resolver := v1ValidationCallback{ControlResolver: original, validate: func(ctx context.Context) error {
		receipt, submitErr := owner.Submit(ctx, identity, Request{Command: command, IdempotencyKey: "v1-reentrant"})
		refusal, ok := errors.AsType[*fault.Error](submitErr)
		checked = ok && refusal.Code() == "runtime-extension-reentry" && !receipt.OperationId.Present()
		return submitErr
	}}
	bindLiveV1ControlWitness(t, owner, resolver, controlChild(original.request, "selection"), witnessControlProvider{original})
	checkV1IngressRefusal(t, owner, identity, request, component, "control-context-invalid")
	snapshot, err := owner.store.LoadSnapshotState(t.Context())
	episodes, _ := snapshot.Snapshot.ParticipantEpisodeResults.Value()
	histories, _ := snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	if _, reentered := episodes[participant]; err != nil || !checked || reentered || len(histories[governedTestParticipant]) != 0 {
		t.Fatalf("trusted v1 validation changed admission state: %v", err)
	}
}

type v1ValidationCallback struct {
	ControlResolver

	validate func(context.Context) error
}

//nolint:ireturn // Implements the installed v1 validation port.
func (r v1ValidationCallback) ValidationContext(ctx context.Context, _ admission.Fragment) (admission.ControlResolutionContext, error) {
	return nil, r.validate(ctx)
}

type v1ProviderCallback func(context.Context, admission.Fragment) ([]admission.Fragment, error)

func (f v1ProviderCallback) Resolve(ctx context.Context, request admission.Fragment) ([]admission.Fragment, error) {
	return f(ctx, request)
}

type privateV1ResolverError struct {
	ControlResolver

	calls *int
}

func (r privateV1ResolverError) Resolve(context.Context, map[string]any) (*ControlResolution, error) {
	(*r.calls)++
	return nil, errors.New(v1PrivateCallbackDetail)
}

func v1IngressWitness(t *testing.T, owner *runtimeOwner) *witnessControlResolver {
	t.Helper()
	owner.target.manifest = crossingManifest(t, "participant_ingress_admission", "participant_modular_control")
	return newLiveV1ControlWitness(t, owner, configureV1IngressWitness)
}

func configureV1IngressWitness(request, provider map[string]any) {
	coordinates := map[string]any{keyParticipantAddress: governedTestParticipant, keyEpisodeID: "episode:governed",
		keyDirection: ingressDirection, "sink_ref": "action-argument"}
	context := controlChild(request, keyContext)
	maps.Copy(context, coordinates)
	context["audience_ref"], context[keyControllerRef] = "audience:red", "controller:red"
	coordinates[keySubjectKind], coordinates["phase_ref"] = "participant-action-admission", context["phase_ref"]
	provider["applicability"] = []any{coordinates}
}

func checkV1IngressRefusal(t *testing.T, owner *runtimeOwner, identity governedTestIdentity, request Request, component *governedTestBackend, reason string) {
	t.Helper()
	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	checkGovernedCut(t, component, receipt, reason, stateFailed, 0, 2)
	operation, _ := receipt.OperationId.Value()
	status, err := owner.Operation(t.Context(), identity, operation)
	if err != nil {
		t.Fatal(err)
	}
	state, _ := status.State.Value()
	diagnostics, _ := status.Diagnostics.Value()
	if state != stateFailed || len(diagnostics) == 0 || bytes.Contains(marshalControlWitness(diagnostics), []byte(v1PrivateCallbackDetail)) {
		t.Fatal("public action status did not retain a safe refusal")
	}
	audit, err := owner.Audit(t.Context(), identity)
	if err != nil || bytes.Contains(marshalControlWitness(audit), []byte(v1PrivateCallbackDetail)) {
		t.Fatalf("public audit did not return safe evidence: %v", err)
	}
	for _, event := range audit {
		if event.OperationID == operation && !event.Allowed && event.Reason == reason {
			return
		}
	}
	t.Fatalf("audit does not retain refusal %q", reason)
}

func checkV1FailedEvaluation(t *testing.T, owner *runtimeOwner, fact, rule string) {
	t.Helper()
	histories := providerEvaluationHistory(t, owner)[governedTestParticipant]
	if len(histories) != 1 {
		t.Fatalf("retained v1 evaluations = %d, want 1", len(histories))
	}
	evaluation, err := transportObject(histories[0])
	if err != nil {
		t.Fatal(err)
	}
	results := controlIndexedRows(evaluation["results"], keySlotID)
	if len(results) != 2 || results["fact"][keyStatus] != fact || results["rule"][keyStatus] != rule ||
		controlChild(evaluation, "composition")[keyDisposition] != stateFailed {
		t.Fatalf("v1 evaluation did not retain the expected failed composition and slot outcomes: %s %s", fact, rule)
	}
}
