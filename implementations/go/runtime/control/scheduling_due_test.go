package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type schedulingDueReference struct {
	Input struct {
		Participant string                                      `json:"participant_address"`
		Action      string                                      `json:"action_contract_address"`
		Boundary    string                                      `json:"observation_boundary_address"`
		Instance    string                                      `json:"action_instance_id"`
		Manifest    binding.ParticipantImplementationManifestV1 `json:"implementation_manifest"`
		Selection   json.RawMessage                             `json:"implementation_selection"`
		Temporal    []json.RawMessage                           `json:"temporal_contexts"`
		Evidence    []json.RawMessage                           `json:"temporal_evidence"`
		Refs        []string                                    `json:"observation_boundary_evidence_refs"`
	} `json:"input"`
	Before  binding.RuntimeSnapshotV1 `json:"before"`
	After   binding.RuntimeSnapshotV1 `json:"after"`
	Native  binding.RuntimeSnapshotV1 `json:"after_native"`
	Outcome json.RawMessage           `json:"action_result"`
	Success bool                      `json:"native_success"`
	Changed []string                  `json:"changed_addresses"`
}

type scheduledNativeFixture struct {
	backend.AutonomousParticipantRuntime

	reference       schedulingDueReference
	request         runtimecontract.ParticipantActionRequest
	outcome         admission.Fragment
	calls           int
	bindingMismatch bool
	bindErr         error
	admitErr        error
	mutate          func(*runtimecontract.ParticipantActionApplyResult)
}

//nolint:ireturn // The fake implements the backend binding interface.
func (fixture *scheduledNativeFixture) BindAutonomousAction(_ context.Context, bound backend.AutonomousActionBinding, _ binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionRequest, error) {
	if fixture.bindErr != nil {
		return nil, fixture.bindErr
	}
	expected := fixture.reference.Input
	if bound.ParticipantAddress != expected.Participant || bound.ActionContractAddress != expected.Action || bound.ObservationBoundaryAddress != expected.Boundary || bound.ActionInstanceID != expected.Instance || len(bound.TemporalContexts) != len(expected.Temporal) {
		fixture.bindingMismatch = true
		return nil, errors.New("incorrect scheduling binding")
	}
	for i, context := range bound.TemporalContexts {
		body, err := json.Marshal(context.Document())
		if err != nil || !sameControlDocument(body, expected.Temporal[i]) {
			fixture.bindingMismatch = true
			return nil, errors.New("incorrect temporal binding")
		}
	}
	return fixture.request, nil
}

func (fixture *scheduledNativeFixture) AdmitAutonomousAction(_ context.Context, request runtimecontract.ParticipantActionRequest, before binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionApplyResult, error) {
	fixture.calls++
	if fixture.admitErr != nil {
		return runtimecontract.ParticipantActionApplyResult{}, fixture.admitErr
	}
	input, err := runtimecontract.ParticipantActionInputFor(request)
	if err != nil || !input.RequiresTerminalOutcome || input.ExecutionScopeRef == nil || input.ExecutionGeneration == nil {
		return runtimecontract.ParticipantActionApplyResult{}, errors.New("missing native execution scope")
	}
	snapshot := fixture.reference.Native
	snapshot.ParticipantAutonomousExecutionStates = before.ParticipantAutonomousExecutionStates
	snapshot.ParticipantExecutionServices = before.ParticipantExecutionServices
	snapshot.ParticipantResourceBudgetStates = before.ParticipantResourceBudgetStates
	snapshot.ParticipantResourcePoolStates = before.ParticipantResourcePoolStates
	snapshot.ParticipantResourceBudgetEvents = before.ParticipantResourceBudgetEvents
	snapshot.TimeModelState = before.TimeModelState
	snapshot.ParticipantEpisodeResults = before.ParticipantEpisodeResults
	snapshot.ParticipantEpisodeHistory = before.ParticipantEpisodeHistory
	snapshot.ParticipantEpisodeClosureRecords = before.ParticipantEpisodeClosureRecords
	result := runtimecontract.ParticipantActionApplyResult{Success: fixture.reference.Success, Snapshot: snapshot, ChangedAddresses: fixture.reference.Changed, ActionResult: fixture.outcome}
	if fixture.mutate != nil {
		fixture.mutate(&result)
	}
	return result, nil
}

func sameControlDocument(a, b []byte) bool {
	var left, right any
	decoder := json.NewDecoder(bytes.NewReader(a))
	decoder.UseNumber()
	if decoder.Decode(&left) != nil {
		return false
	}
	decoder = json.NewDecoder(bytes.NewReader(b))
	decoder.UseNumber()
	if decoder.Decode(&right) != nil {
		return false
	}
	return sameWire(left, right)
}

func schedulingReferenceFixture(t *testing.T, owner *runtimeOwner) *scheduledNativeFixture {
	t.Helper()
	return schedulingReferenceFixtureAt(t, owner, "scheduling-due.json")
}

func schedulingReferenceFixtureAt(t *testing.T, owner *runtimeOwner, name string) *scheduledNativeFixture {
	t.Helper()
	raw := readTestdata(t, name)
	var reference schedulingDueReference
	if err := json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	return schedulingFixtureFor(t, owner, reference)
}

// schedulingFixtureFor binds the native fixture to one decoded reference.
func admitFixtureFragments(t *testing.T, owner *runtimeOwner, profile admission.FragmentProfile, rows []json.RawMessage) []admission.Fragment {
	t.Helper()
	fragments := []admission.Fragment{}
	for _, raw := range rows {
		document, err := transportObject(raw)
		if err != nil {
			t.Fatal(err)
		}
		fragment, err := admission.AdmitFragment(owner.validator, profile, document, snapshotLimits())
		if err != nil {
			t.Fatal(err)
		}
		fragments = append(fragments, fragment)
	}
	return fragments
}

func schedulingFixtureFor(t *testing.T, owner *runtimeOwner, reference schedulingDueReference) *scheduledNativeFixture {
	t.Helper()
	fixture := &scheduledNativeFixture{reference: reference}
	ref := fixture.reference.Input
	var err error
	var selectionDocument map[string]any
	if selectionDocument, err = transportObject(ref.Selection); err != nil {
		t.Fatal(err)
	}
	selection, err := admission.AdmitFragment(owner.validator, admission.ParticipantImplementationSelection, selectionDocument, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	temporal := admitFixtureFragments(t, owner, admission.ParticipantTemporalContext, ref.Temporal)
	evidence := admitFixtureFragments(t, owner, admission.ParticipantTemporalEvidence, ref.Evidence)
	fixture.request, err = runtimecontract.BindParticipantAction(runtimecontract.ParticipantActionInput{ParticipantAddress: ref.Participant, ActionContractAddress: ref.Action, ObservationBoundaryAddress: ref.Boundary, ActionInstanceID: ref.Instance, ImplementationManifest: ref.Manifest, ImplementationSelection: selection, TemporalContexts: temporal, TemporalEvidence: evidence, ObservationBoundaryEvidenceRefs: ref.Refs, StateTransitionKind: "participant_action_admitted"})
	if err != nil {
		t.Fatal(err)
	}
	if len(fixture.reference.Outcome) == 0 {
		return fixture
	}
	document, err := transportObject(fixture.reference.Outcome)
	if err != nil {
		t.Fatal(err)
	}
	fixture.outcome, err = admission.AdmitFragment(owner.validator, admission.ParticipantActionResult, document, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	return fixture
}

func TestSchedulingDueMatchesReferenceActionAndReadback(t *testing.T) {
	owner, _ := emptyOwner(t)
	installed, err := NewSchedulingBinding(schedulingModel(t))
	if err != nil {
		t.Fatal(err)
	}
	owner.scheduling = requireType[*schedulingInstallation](t, installed)
	fixture := schedulingReferenceFixture(t, owner)
	owner.target.components.Participant = fixture
	result, err := owner.runSchedulingDue(t.Context(), fixture.reference.Before, &memoryLedger{owner: owner})
	if err != nil || !result.Success || fixture.bindingMismatch || fixture.calls != 1 {
		t.Fatalf("due success=%v calls=%d bindingMismatch=%v error=%v diagnostics=%v", result.Success, fixture.calls, fixture.bindingMismatch, err, result.Diagnostics)
	}
	if !sameWire(result.Snapshot, fixture.reference.After) {
		t.Fatal("scheduler output differs from Python")
	}
}

func TestSchedulingReferenceNativeOutcomeIsAdmitted(t *testing.T) {
	owner, _ := emptyOwner(t)
	fixture := schedulingReferenceFixture(t, owner)
	input, err := runtimecontract.ParticipantActionInputFor(fixture.request)
	if err != nil {
		t.Fatal(err)
	}
	input.ActionResult = fixture.outcome
	if _, err = runtimecontract.BindParticipantAction(input); err != nil {
		t.Fatalf("native outcome admission: %v", err)
	}
	if _, err = owner.admitRuntimeResult(fixture.reference.Before, runtimecontract.ApplyResult{Success: true, Snapshot: fixture.reference.Native, ChangedAddresses: fixture.reference.Changed}); err != nil {
		t.Fatalf("native snapshot admission: %v", err)
	}
	if !recordedActionAttempt(fixture.reference.Before, fixture.reference.Native, input) {
		t.Fatal("native action attempt was not recorded")
	}
}

type schedulingCheckpointStore struct {
	*startupStore

	fail        bool
	checkpoints int
}

func (store *schedulingCheckpointStore) CommitParticipantTransition(_ context.Context, input provider.Transition) (provider.SnapshotState, error) {
	store.checkpoints++
	if store.fail {
		return provider.SnapshotState{}, provider.ErrConflict
	}
	if input.ExpectedRevision != store.snapshot.Revision {
		return provider.SnapshotState{}, provider.ErrConflict
	}
	id, _ := input.Record.Receipt().OperationId.Value()
	if err := provider.ValidateOperationTransition(store.records[id], input.Record); err != nil {
		return provider.SnapshotState{}, err
	}
	store.snapshot = provider.SnapshotState{Snapshot: input.Snapshot, Revision: input.ExpectedRevision + 1}
	store.records[id] = input.Record
	store.events = append(store.events, input.Audit)
	return store.snapshot, nil
}

func TestSchedulingFailedReservationCommitDispatchesNothing(t *testing.T) {
	owner, store := emptyOwner(t)
	installed, err := NewSchedulingBinding(schedulingModel(t))
	if err != nil {
		t.Fatal(err)
	}
	owner.scheduling = requireType[*schedulingInstallation](t, installed)
	fixture := schedulingReferenceFixture(t, owner)
	owner.target.components.Participant = fixture
	store.snapshot.Snapshot = fixture.reference.Before
	checkpoint := &schedulingCheckpointStore{startupStore: store, fail: true}
	owner.store = checkpoint
	_, err = owner.ApplyScheduling(t.Context(), startupIdentity("operator"), SchedulingRequest{Action: "run-due", IdempotencyKey: "failed-reservation"})
	if err == nil || fixture.calls != 0 || checkpoint.checkpoints != 1 {
		t.Fatalf("failed reservation: calls=%d checkpoints=%d error=%v", fixture.calls, checkpoint.checkpoints, err)
	}
}

func TestSchedulingActivityDueMatchesReference(t *testing.T) {
	owner := activityOwner(t)
	fixture := schedulingReferenceFixtureAt(t, owner, "activity-due.json")
	raw, err := os.ReadFile("testdata/activity-progress.json")
	if err != nil {
		t.Fatal(err)
	}
	var control struct {
		Control json.RawMessage `json:"control"`
	}
	if err = json.Unmarshal(raw, &control); err != nil {
		t.Fatal(err)
	}
	document, err := transportObject(control.Control)
	if err != nil {
		t.Fatal(err)
	}
	fragment, err := admission.AdmitFragment(owner.validator, admission.StochasticControl, document, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	owner.stochastic = map[string]admission.Fragment{owner.scheduling.policies[0].Stochastic: fragment}
	owner.target.components.Participant = fixture
	result, err := owner.runSchedulingDue(t.Context(), fixture.reference.Before, &memoryLedger{owner: owner})
	if err != nil || !result.Success || fixture.calls != 1 {
		t.Fatalf("activity due calls=%d success=%v err=%v", fixture.calls, result.Success, err)
	}
	a, _ := transportObject(result.Snapshot)
	b, _ := transportObject(fixture.reference.After)
	if !sameWire(a, b) {
		t.Fatal("activity pass differs from Python")
	}
}

func TestSchedulingDispatchCommitsNativeGrantAndSettledSnapshot(t *testing.T) {
	owner, store := emptyOwner(t)
	installed, err := NewSchedulingBinding(schedulingModel(t))
	if err != nil {
		t.Fatal(err)
	}
	owner.scheduling = requireType[*schedulingInstallation](t, installed)
	fixture := schedulingReferenceFixture(t, owner)
	owner.target.components.Participant = fixture
	store.snapshot.Snapshot = fixture.reference.Before
	checkpoint := &schedulingCheckpointStore{startupStore: store}
	owner.store = checkpoint
	_, err = owner.ApplyScheduling(t.Context(), startupIdentity("operator"), SchedulingRequest{Action: "run-due", IdempotencyKey: "positive-reservation"})
	if err != nil || fixture.calls != 1 || checkpoint.checkpoints != 1 {
		t.Fatalf("calls=%d checkpoints=%d err=%v", fixture.calls, checkpoint.checkpoints, err)
	}
	if !sameWire(store.snapshot.Snapshot, fixture.reference.After) {
		t.Fatal("settlement differs from reference")
	}
}

func TestSchedulingRecoveryRetainsUnknownNativeGrant(t *testing.T) {
	owner, store := emptyOwner(t)
	fixture := schedulingReferenceFixture(t, owner)
	input, err := runtimecontract.ParticipantActionInputFor(fixture.request)
	if err != nil {
		t.Fatal(err)
	}
	input.ExecutionScopeRef = new("participant.autonomous-execution.participant-behavior")
	input.ExecutionGeneration = new(int64(0))
	intent, err := owner.requestCommitment(participantActionKind, participantActionArguments(input), nil)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := owner.bindClaim(startupIdentity("operator"), participantActionKind, "scheduled:recovery", intent)
	if err != nil {
		t.Fatal(err)
	}
	claim.domain = participantDomain
	claim.scope.ParentOperationID = new("171a3704-b50b-4dd9-9b41-ef869093fdcc")
	record, err := owner.newClaim(claim, stateRunning)
	if err != nil {
		t.Fatal(err)
	}
	data := provider.OperationData(record)
	data.ParticipantResult, err = schedulingDispatchLink(claim.scope, input, fixture.reference.Before)
	if err != nil {
		t.Fatal(err)
	}
	record, err = provider.NewOperationRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	if !requiresIncumbentRecovery(data) {
		t.Fatal("generic observer can clear a scheduled native grant")
	}
	out := owner.classifyRecovery(t.Context(), store.snapshot.Snapshot, record, data)
	if out.state != stateIndeterminate || out.applied != nil {
		t.Fatal("unknown native work was cleared")
	}
	data.ParticipantResult = nil
	_ = setField(&data.Status.State, stateSucceeded)
	changed, err := provider.NewOperationRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	if err = provider.ValidateOperationTransition(record, changed); err == nil {
		t.Fatal("dispatch evidence was removed during settlement")
	}
}

func TestSchedulingResourceExecutionMatchesReference(t *testing.T) {
	for _, name := range []string{"resource-due.json", "resource-unmeasured.json"} {
		t.Run(name, func(t *testing.T) { checkSchedulingResourceExecutionMatchesReference(t, name) })
	}
}

func checkSchedulingResourceExecutionMatchesReference(t *testing.T, name string) {
	t.Helper()
	owner := schedulingOwnerForSource(t, "resource-reference.sdl.yaml")
	fixture := schedulingReferenceFixtureAt(t, owner, name)
	owner.target.components.Participant = fixture
	ref := readSchedulingResourceReference(t)
	caps, _ := owner.target.manifest.Capabilities.Value()
	_ = setField(&caps.ParticipantRuntime, map[string]any{"resource_budgets": map[string]any{"configured_pools": ref.Pools}})
	_ = setField(&owner.target.manifest.Capabilities, caps)
	raw, err := os.ReadFile("testdata/activity-progress.json")
	if err != nil {
		t.Fatal(err)
	}
	var controls struct {
		Control json.RawMessage `json:"control"`
	}
	if err = json.Unmarshal(raw, &controls); err != nil {
		t.Fatal(err)
	}
	document, err := transportObject(controls.Control)
	if err != nil {
		t.Fatal(err)
	}
	control, err := admission.AdmitFragment(owner.validator, admission.StochasticControl, document, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	owner.stochastic = map[string]admission.Fragment{owner.scheduling.policies[0].Stochastic: control}
	result, err := owner.runSchedulingDue(t.Context(), fixture.reference.Before, &memoryLedger{owner: owner})
	wantSuccess := name == "resource-due.json"
	if err != nil || result.Success != wantSuccess || fixture.calls != 1 {
		t.Fatalf("calls=%d success=%v err=%v", fixture.calls, result.Success, err)
	}
	a, _ := transportObject(result.Snapshot)
	b, _ := transportObject(fixture.reference.After)
	if !sameWire(a, b) {
		t.Fatal("resource execution differs from Python")
	}
}

func TestSchedulingOutcomeRequiresExactOrderedBoundHistory(t *testing.T) {
	owner, _ := emptyOwner(t)
	fixture := schedulingReferenceFixture(t, owner)
	input, err := runtimecontract.ParticipantActionInputFor(fixture.request)
	if err != nil {
		t.Fatal(err)
	}
	episodes, _ := fixture.reference.Before.ParticipantEpisodeResults.Value()
	episode, _ := episodes[input.ParticipantAddress].EpisodeId.Value()
	for _, field := range []string{"order", "actor", "outcome", "boundary", "temporal"} {
		t.Run(field, func(t *testing.T) {
			document, err := transportObject(fixture.reference.Native)
			if err != nil {
				t.Fatal(err)
			}
			histories := requireType[map[string]any](t, document["participant_behavior_history"])
			events := requireType[[]any](t, histories[input.ParticipantAddress])
			switch field {
			case "order":
				events[0], events[1] = events[1], events[0]
			case "actor":
				requireType[map[string]any](t, events[0])["actor_provenance"] = "participant-implementation:foreign@1.0.0"
			case "outcome":
				requireType[map[string]any](t, requireType[map[string]any](t, events[2])["action_result"])["status"] = "failed"
			case "boundary":
				requireType[map[string]any](t, events[2])["observation_boundary_address"] = "participant.observation-boundary.foreign"
			case "temporal":
				requireType[map[string]any](t, events[0])["temporal_contexts"] = []any{}
			}
			var snapshot binding.RuntimeSnapshotV1
			if err = encodeTo(document, &snapshot); err != nil {
				t.Fatal(err)
			}
			proposed := runtimecontract.ParticipantActionApplyResult{Success: true, Snapshot: snapshot, ChangedAddresses: fixture.reference.Changed, ActionResult: fixture.outcome}
			if err = owner.checkScheduledOutcome(fixture.reference.Before, proposed, input, episode); err == nil {
				t.Fatal("forged history admitted")
			}
		})
	}
}

func TestSchedulingCountsFailedNativeOutcomeDespiteSuccessfulEnvelope(t *testing.T) {
	owner, _ := emptyOwner(t)
	installed, err := NewSchedulingBinding(schedulingModel(t))
	if err != nil {
		t.Fatal(err)
	}
	owner.scheduling = requireType[*schedulingInstallation](t, installed)
	fixture := schedulingReferenceFixture(t, owner)
	outcome, err := transportObject(fixture.reference.Outcome)
	if err != nil {
		t.Fatal(err)
	}
	outcome["status"], outcome["failure_class"] = "failed", "target_unavailable"
	fixture.outcome, err = admission.AdmitFragment(owner.validator, admission.ParticipantActionResult, outcome, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	histories, _ := fixture.reference.Native.ParticipantBehaviorHistory.Value()
	events := histories[fixture.reference.Input.Participant]
	if err = setField(&events[len(events)-1].ActionResult, outcome); err != nil {
		t.Fatal(err)
	}
	histories[fixture.reference.Input.Participant] = events
	_ = setField(&fixture.reference.Native.ParticipantBehaviorHistory, histories)
	owner.target.components.Participant = fixture
	result, err := owner.runSchedulingDue(t.Context(), fixture.reference.Before, &memoryLedger{owner: owner})
	if err != nil {
		t.Fatal(err)
	}
	states, _ := result.Snapshot.ParticipantAutonomousExecutionStates.Value()
	for _, state := range states {
		successes, _ := state.SucceededActions.Value()
		failures, _ := state.FailedActions.Value()
		if successes != "0" || failures != "1" {
			t.Fatalf("successes=%s failures=%s", successes, failures)
		}
	}
}

func TestSchedulingDueDoesNotStartAnUninitializedOrStoppedService(t *testing.T) {
	for _, mode := range []string{"missing", "drained"} {
		t.Run(mode, func(t *testing.T) { checkSchedulingDueDoesNotStartAnUninitializedOrStoppedService(t, mode) })
	}
}

func checkSchedulingDueDoesNotStartAnUninitializedOrStoppedService(t *testing.T, mode string) {
	t.Helper()
	owner, _ := emptyOwner(t)
	installation, err := NewSchedulingBinding(schedulingModel(t))
	if err != nil {
		t.Fatal(err)
	}
	owner.scheduling = requireType[*schedulingInstallation](t, installation)
	fixture := schedulingReferenceFixture(t, owner)
	owner.target.components.Participant = fixture
	before := fixture.reference.Before
	services, _ := before.ParticipantExecutionServices.Value()
	scope := owner.scheduling.policies[0].Address
	if mode == "missing" {
		delete(services, scope)
	} else {
		service := services[scope]
		_ = setField(&service.AcceptingNewWork, false)
		_ = setField(&service.ObservedLifecycle, "quiescent")
		_ = setField(&service.DesiredLifecycle, "quiescent")
		_ = setField(&service.Readiness, "not_ready")
		services[scope] = service
	}
	_ = setField(&before.ParticipantExecutionServices, services)
	result, err := owner.runSchedulingDue(t.Context(), before, &memoryLedger{owner: owner})
	if err != nil || fixture.calls != 0 {
		t.Fatalf("service %s dispatched %d times: %v", mode, fixture.calls, err)
	}
	if mode == "missing" && result.Success {
		t.Fatal("run-due initialized a missing service")
	}
}
