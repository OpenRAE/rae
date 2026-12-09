package control

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeControlReopensV1HistoryWithV2Binding(t *testing.T) {
	directory := t.TempDir()
	first, _ := openParticipantControlLedger(t, directory, &crossingFixture{}, nil)
	identity, request, firstPolicy, component := prepareGovernedTestAction(t, first, "", nil)
	policy := &disjointCrossingPolicy{governedTestPolicy: firstPolicy}
	first.crossing = policy
	legacy := installV1IngressFactOnly(t, first, policyPermit)
	receipt, err := first.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	checkGovernedCut(t, component, receipt, "", stateSucceeded, 1, 3)
	prior := providerEvaluationHistory(t, first)[governedTestParticipant]
	if len(prior) != 1 || string(prior[0][keySchemaVersion]) != `"`+controlEvaluationV1Wire+`"` {
		t.Fatal("the legacy admission did not commit one v1 evaluation")
	}
	previous := recoveredControlContext(t, prior[0])
	if closeErr := first.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}

	second, installation := reopenUpgradedControl(t, directory, policy, legacy, previous)
	component = bindGovernedTestTarget(t, second)
	component.wantCrossingEvents = 4
	later := laterPermittedGovernedRequest(t, request)
	receipt, err = second.Submit(t.Context(), identity, later)
	if err != nil {
		t.Fatal(err)
	}
	operation, _ := receipt.OperationId.Value()
	status, err := second.Operation(t.Context(), identity, operation)
	state, _ := status.State.Value()
	if err != nil || state != stateSucceeded || component.calls != 1 {
		t.Fatalf("the reopened v2 runtime did not dispatch the next action once: %v", err)
	}
	retained := providerEvaluationHistory(t, second)[governedTestParticipant]
	if len(retained) != 2 || !sameWire(retained[0], prior[0]) || string(retained[1][keySchemaVersion]) != `"`+controlEvaluationV2Wire+`"` {
		t.Fatal("the upgraded runtime changed the retained v1 evaluation or lost the v2 evaluation")
	}
	if closeErr := second.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	third, _ := openParticipantControlLedger(t, directory, policy, installation)
	checkRecoveredMixedAttempts(t, third, retained, previous)
}

//nolint:ireturn // Reuse the sealed installation accepted by runtime.
func reopenUpgradedControl(t *testing.T, directory string, policy CrossingResolver, legacy *witnessControlResolver,
	previous map[string]any) (*runtimeOwner, ParticipantControlBinding) {
	t.Helper()
	fixture, _ := emptyOwner(t)
	v2 := installLiveAdviceFixture(t, fixture, liveAdviceOptions{retainMonitorResult: true})
	close(v2.release)
	v2.beforeRequestAdmission = func(request map[string]any) {
		context := controlChild(request, keyContext)
		context["run"], context["trigger_root"] = previous["run"], previous["trigger_root"]
		context["attempt"] = controlContinuationNumber(controlAttempt(previous) + 1)
	}
	input := fixture.participantControl.input
	input.ResolverV2 = upgradedControlWitness{v2, legacy}
	installation, err := NewParticipantControlBinding(input)
	if err != nil {
		t.Fatal(err)
	}
	owner, _ := openParticipantControlLedger(t, directory, policy, installation)
	return owner, installation
}

type upgradedControlWitness struct {
	*liveAdviceFixture

	legacy *witnessControlResolver
}

//nolint:ireturn // Expose the historical authority through the installed resolver port.
func (r upgradedControlWitness) ValidationContext(ctx context.Context, request admission.Fragment) (admission.ControlResolutionContext, error) {
	document, _ := request.Document().(map[string]any)
	if document["applicability"] == nil {
		return r.legacy.witness, nil
	}
	context, err := r.liveAdviceFixture.ValidationContext(ctx, request)
	if err != nil {
		return nil, err
	}
	witness, ok := context.(liveControlWitness)
	if !ok {
		return nil, provider.ErrConflict
	}
	witness.subjects = slices.Concat(r.legacy.witness.subjects, witness.subjects)
	return witness, nil
}

func recoveredControlContext(t *testing.T, row map[string]json.RawMessage) map[string]any {
	t.Helper()
	request, err := transportObject(row[keyRequest])
	if err != nil {
		t.Fatal(err)
	}
	return controlChild(request, keyContext)
}

func checkRecoveredMixedAttempts(t *testing.T, owner *runtimeOwner, retained []map[string]json.RawMessage, previous map[string]any) {
	t.Helper()
	recovered := providerEvaluationHistory(t, owner)[governedTestParticipant]
	if !sameWire(retained, recovered) {
		t.Fatal("the second v2 owner did not recover both exact evaluations")
	}
	next := recoveredControlContext(t, recovered[1])
	fold := controlCausalFold{claims: map[string]map[string]any{}, firings: map[controlCausalKey]map[string]bool{}, admitted: map[string]bool{}}
	if !sameControlRoot(previous, next) || controlAttempt(next) != controlAttempt(previous)+1 || !fold.foldHistory(recovered, next) ||
		fold.attempt != controlAttempt(next) {
		t.Fatalf("the reopened v2 owner did not recover the mixed attempt count: %d", fold.attempt)
	}
}
