package control

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor/trial"
	"github.com/OpenRAE/rae/implementations/go/runtime/experiment"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type refusingTrialVerification struct {
	trialServiceFixture

	configured int
}

func (service *refusingTrialVerification) Configure(_ context.Context, _ TrialUnitRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, TrialConfigurationObservation, error) {
	service.configured++
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, TrialConfigurationObservation{}, nil
}

func (service *refusingTrialVerification) Verify(context.Context, TrialUnitRequest, TrialObservation) error {
	service.verified++
	return errors.New("fixture observation was not independently verified")
}

func TestRuntimeTrialRefusesUnverifiedConfigurationOnReplay(t *testing.T) {
	owner, root := emptyOwner(t)
	request := trialRequestFixture(t)
	input := experiment.Trial{RunID: "run-a", Plan: request.Plan, PlanEntryID: request.PlanEntryID, ExecutionAttemptID: request.ExecutionAttemptID,
		Realization: trial.Realization{SnapshotDigest: request.InstantiatedSDLDigest, ProvisioningPlan: request.ProvisioningPlan,
			OrchestrationPlan: request.OrchestrationPlan, EvaluationPlan: request.EvaluationPlan}}
	store := &trialStoreFixture{startupStore: pendingStore(t, stateRunning)}
	store.run = "run:run-a"
	clear(store.records)
	service := &refusingTrialVerification{}
	actor := startupIdentity("operator")
	host := &trialHost{owner: owner, identity: actor, actor: experimentIdentity(actor), services: service,
		storeFactory: func(context.Context, string) (provider.AtomicStore, error) { return store, nil }}
	input.Identity = host.actor
	baseline := store.snapshot
	for range 2 {
		phase, err := host.Configure(t.Context(), input)
		if err != nil || phase.State != stateIndeterminate || phase.Observation != nil || !sameWire(store.snapshot, baseline) {
			t.Fatalf("unverified trial configuration was published: %+v, %v", phase, err)
		}
	}
	if service.configured != 1 || service.verified != 1 || len(store.records) != 1 || len(root.records) != 0 {
		t.Fatal("an unverified configuration replay repeated work or altered the root run")
	}
	for _, record := range store.records {
		if len(provider.OperationData(record).TrialObservation) != 0 {
			t.Fatal("the indeterminate receipt retained unverified observation evidence")
		}
	}
}

func TestRuntimeTrialPhaseRetentionIsAtomicAndIdempotent(t *testing.T) {
	owner, store := emptyOwner(t)
	store.acknowledge = false
	key, err := commitmentOf([]string{"attempt-1", "capture"})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	effect := effectRequest{
		kind: "composition-phase", domain: "orchestration", key: "trial-phase:" + strings.TrimPrefix(key, "sha256:"),
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("trial capture"))},
		apply: func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			calls++
			return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
		},
		trial: func(applied runtimecontract.ApplyResult) (json.RawMessage, error) {
			payload, encodeErr := encodeTrialObservation(TrialCaptureObservation{Complete: true})
			if encodeErr != nil {
				return nil, encodeErr
			}
			return json.Marshal(trialPhaseRow{"raes-trial-phase-observation/v1", "attempt-1", "capture", payload, applied.Snapshot})
		},
	}
	identity := startupIdentity("operator")
	receipt, _, err := owner.submitEffect(t.Context(), identity, effect)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	evidence := provider.OperationData(store.records[id]).TrialObservation
	observation, err := trialPhaseObservation(owner, evidence, "attempt-1", "capture")
	if err != nil || observation.Kind != "capture" || !observation.Complete || store.snapshot.Revision != 13 {
		t.Fatalf("committed trial capture = %+v at revision %d, %v", observation, store.snapshot.Revision, err)
	}
	if _, _, err := owner.submitEffect(t.Context(), identity, effect); err != nil || calls != 1 || store.snapshot.Revision != 13 {
		t.Fatalf("retry repeated the trial phase: %v", err)
	}
}

func TestRuntimeTrialRetryReopensOnlyAdmittedObligationEvidence(t *testing.T) {
	validator, err := contractOwner()
	if err != nil {
		t.Fatal(err)
	}
	result := map[string]any{
		"obligation_id": "reset", "status": stateSucceeded,
		"evidence_refs": []any{"evidence:clean"}, "residual_state_refs": []any{},
	}
	fact, err := admission.AdmitFragment(validator, admission.CleanupObligationResult, result, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	source := TrialRetryObservation{Ready: true, ObligationResults: map[string]admission.Fragment{"reset": fact},
		VerifiedCompensations: []string{"restore-state"}}
	payload, err := encodeTrialObservation(source)
	if err != nil {
		t.Fatal(err)
	}
	owner := &runtimeOwner{validator: validator}
	observed, err := readTrialRetryFixture(t, owner, payload)
	if err != nil {
		t.Fatal(err)
	}
	reopened := observed.ObligationResults["reset"]
	if !observed.Reusable || !sameWire(observed.VerifiedCompensations, source.VerifiedCompensations) ||
		admission.CheckFragment(reopened, admission.CleanupObligationResult) != nil || !sameWire(reopened.Document(), fact.Document()) {
		t.Fatal("retry readback lost required evidence")
	}
	source.ObligationResults["reset"] = nil
	if _, err := encodeTrialObservation(source); err == nil {
		t.Fatal("an unadmitted obligation reached the journal")
	}
	for _, malformed := range []json.RawMessage{
		json.RawMessage(`{"Ready":true,"ObligationResults":{"reset":[]}}`),
		json.RawMessage(`{"Ready":true,"ObligationResults":{"reset":{"obligation_id":"reset","status":"unknown"}}}`),
	} {
		if _, readErr := readTrialRetryFixture(t, owner, malformed); readErr == nil {
			t.Fatal("a corrupt obligation was read as verified evidence")
		}
	}
}

func readTrialRetryFixture(t *testing.T, owner *runtimeOwner, payload json.RawMessage) (experiment.Observation, error) {
	t.Helper()
	wire, err := json.Marshal(trialPhaseRow{
		Version: "raes-trial-phase-observation/v1", Attempt: "attempt-1", Kind: retryPhase, Payload: payload,
	})
	if err != nil {
		t.Fatal(err)
	}
	return trialPhaseObservation(owner, wire, "attempt-1", retryPhase)
}

func TestTrialRequestBindsTheExactCompiledEntry(t *testing.T) {
	request := trialRequestFixture(t)
	admitted, err := AdmitTrialUnitRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	if run, runErr := admitted.RunID(); runErr != nil || run != "run-a" {
		t.Fatalf("admitted run = %q, %v", run, runErr)
	}
	if configs, configErr := admitted.ParticipantConfigurations(); configErr != nil || len(configs) != 0 {
		t.Fatalf("unexpected participant configurations: %d, %v", len(configs), configErr)
	}
	controls, err := admitted.ExecutionControls()
	if err != nil {
		t.Fatal(err)
	}
	controlDocument, _ := controls.Document().(map[string]any)
	if controlDocument["cleanup_plan_ref"] != "cleanup-a" {
		t.Fatal("execution controls changed the selected cleanup plan")
	}
	cleanup, err := admitted.CleanupPlan()
	plans, _ := request.Plan.CleanupPlans.Value()
	if err != nil || !sameCarrier(cleanup, plans["cleanup-a"]) {
		t.Fatalf("cleanup did not come from the selected entry: %v", err)
	}
	checkTrialsRejectForeignIntent(t, request)
}

func trialRequestFixture(t *testing.T) TrialUnitRequest {
	t.Helper()
	const fixtures = "../../../../contracts/fixtures/plans/"
	var request TrialUnitRequest
	var raw json.RawMessage
	readMaterializationFixture(t, fixtures+"admitted-trial-plan-v1/valid/two-entry.json", &raw)
	validator, err := contractOwner()
	if err != nil {
		t.Fatal(err)
	}
	plan, err := admission.SealTrialPlan(validator, raw, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	if decodeErr := json.Unmarshal(plan.JSON(), &request.Plan); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	readMaterializationFixture(t, fixtures+"provisioning-plan-v1/valid/minimal.json", &request.ProvisioningPlan)
	readMaterializationFixture(t, fixtures+"orchestration-plan-v1/valid/minimal.json", &request.OrchestrationPlan)
	readMaterializationFixture(t, fixtures+"evaluation-plan-v1/valid/minimal.json", &request.EvaluationPlan)
	request.PlanEntryID, request.ExecutionAttemptID = "entry-a", "attempt-unique"
	request.InstantiatedSDLDigest = digest.SHA256([]byte("instantiated trial"))
	bindTrialFixtureScope(t, &request)
	return request
}

func bindTrialFixtureScope(t *testing.T, request *TrialUnitRequest) {
	t.Helper()
	for _, edit := range []struct {
		value string
		apply func([]byte) error
	}{
		{`"run-a"`, request.ProvisioningPlan.RunId.UnmarshalJSON},
		{`"run-a"`, request.EvaluationPlan.RunId.UnmarshalJSON},
		{`"entry-a"`, request.ProvisioningPlan.InstantiationId.UnmarshalJSON},
		{`"entry-a"`, request.EvaluationPlan.InstantiationId.UnmarshalJSON},
	} {
		if err := edit.apply([]byte(edit.value)); err != nil {
			t.Fatal(err)
		}
	}
}

func checkTrialsRejectForeignIntent(t *testing.T, request TrialUnitRequest) {
	t.Helper()
	for _, test := range []struct {
		name   string
		change func(*TrialUnitRequest) error
	}{
		{"attempt aliases run", func(input *TrialUnitRequest) error {
			input.ExecutionAttemptID = "run-a"
			return nil
		}},
		{"different entry", func(input *TrialUnitRequest) error {
			input.PlanEntryID = "entry-b"
			return nil
		}},
		{"foreign provisioning run", func(input *TrialUnitRequest) error {
			return input.ProvisioningPlan.RunId.UnmarshalJSON([]byte(`"run-b"`))
		}},
		{"inspected orchestration", func(input *TrialUnitRequest) error {
			return input.OrchestrationPlan.Purpose.UnmarshalJSON([]byte(`"inspection"`))
		}},
		{"foreign evaluation entry", func(input *TrialUnitRequest) error {
			return input.EvaluationPlan.InstantiationId.UnmarshalJSON([]byte(`"entry-b"`))
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			candidate := request
			if err := test.change(&candidate); err != nil {
				t.Fatal(err)
			}
			if _, err := AdmitTrialUnitRequest(candidate); err == nil {
				t.Fatal("foreign trial intent passed admission")
			}
		})
	}
}
