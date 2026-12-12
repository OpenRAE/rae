package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strconv"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// injectOrderGenesis is the head that the first inject claim of a store names.
const injectOrderGenesis = "inject-order:genesis"

const releaseFixtureSource = `name: release-fixture
injects:
  release:
    description: Publish a synthetic operator notice.
    source: {name: operator-notice, version: "*"}
nodes:
  host:
    type: compute
    roles: {operator: {username: operator}}
    injects: {release: operator}
events:
  gate: {injects: [release]}
scripts:
  notice: {start_time: 0, end_time: 15 min, speed: 1.0, events: {gate: 1 min}}
stories:
  notice: {speed: 1.0, scripts: [notice]}
time_domains:
  exercise-time: {kind: logical, tick_period_seconds: {numerator: 1, denominator: 1}, epoch: scenario_start,
    visibility: participant_visible, description: exercise logical time}
clocks:
  exercise-clock: {time_domain_ref: exercise-time, authority_kind: runtime, authority_ref: runtime.scheduler,
    monotonicity: non_decreasing, description: exercise scheduler clock}
`

type releaseResolverFixture struct {
	cut             map[string]any
	outcome         map[string]any
	resolved        ResolvedInjectOutcome
	plan            binding.OrchestrationPlanV1
	model           processor.RuntimeModel
	tick            int
	admitted, fresh int
}

func (fixture *releaseResolverFixture) Admit(_ context.Context, request binding.InjectTriggerRequestV1, scope provider.OperationAdmissionContext,
	id string, revision int64, _ binding.RuntimeSnapshotV1) (InjectAdmission, error) {
	fixture.admitted++
	fixture.cut["operation_id"], fixture.cut["store_revision"] = id, strconv.FormatInt(revision, 10)
	fixture.cut["request"] = request
	fixture.cut["admission"] = map[string]any{"actor_id": scope.ActorID, "authorization_scope": scope.AuthorizationScope,
		"target_scope": scope.TargetScope, "run_scope": scope.RunScope, "operation_kind": scope.OperationKind,
		"request_commitment": scope.RequestCommitment, "parent_operation_id": scope.ParentOperationID}
	order, _ := fixture.cut["order"].(map[string]any)
	order["scope"] = scope.RunScope
	var result InjectAdmission
	result.Plan = fixture.plan
	err := encodeTo(fixture.cut, &result.Occurrence)
	return result, err
}

func (fixture *releaseResolverFixture) Revalidate(context.Context, binding.InjectOccurrenceV1, binding.RuntimeSnapshotV1) error {
	fixture.fresh++
	return nil
}

func (fixture *releaseResolverFixture) ResolveOutcome(_ context.Context, _ binding.InjectOccurrenceV1,
	request binding.BackendOperationRequestV1, response binding.BackendOperationResponseV1) (ResolvedInjectOutcome, error) {
	fixture.outcome["occurrence"], _ = request.Command.Value()
	fixture.outcome["response"] = response
	resolved := fixture.resolved
	err := encodeTo(fixture.outcome, &resolved.Outcome)
	return resolved, err
}

type releaseProviderFixture struct {
	*providerExecutionTestBackend

	message map[string]any
}

func (fixture *releaseProviderFixture) ObserveOperation(_ context.Context, _ binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	fixture.observes++
	return makeProviderResponse(fixture.request, 4, fixture.message)
}

type releaseArtifactParent struct{ value validation.Value }

func (parent releaseArtifactParent) AssociatedParent() validation.Value { return parent.value }
func (releaseArtifactParent) AssociatedParentDigest() string            { return "" }
func (releaseArtifactParent) AssociatedPayloads() map[string]io.Reader  { return nil }

func releaseEvidence(t *testing.T, owner *runtimeOwner, scenario string) ResolvedInjectOutcome {
	t.Helper()
	var raw json.RawMessage
	readMaterializationFixture(t, "../../../../contracts/fixtures/associated-artifacts/associated-artifact-manifest-v1/valid/scenario.json", &raw)
	manifest, err := admission.LoadAssociatedManifest(owner.validator, raw, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	pin, _ := manifest.ParentRef.Value()
	if fieldErr := setField(&pin.RefId, scenario); fieldErr != nil {
		t.Fatal(fieldErr)
	}
	if fieldErr := setField(&manifest.ParentRef, pin); fieldErr != nil {
		t.Fatal(fieldErr)
	}
	setDigest, err := admission.AssociatedArtifactSetDigest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if fieldErr := setField(&manifest.SetDigest, setDigest); fieldErr != nil {
		t.Fatal(fieldErr)
	}
	parentJSON, err := json.Marshal(map[string]string{"name": scenario})
	if err != nil {
		t.Fatal(err)
	}
	authored, err := sdl.Parse(parentJSON, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	parent, err := sdl.EvidenceScenario(authored)
	if err != nil {
		t.Fatal(err)
	}
	const guide = "operator-guide"
	content := []byte("operator guide\n")
	value, err := admission.ValidateAssociatedManifest(owner.validator, manifest, releaseArtifactParent{parent.Value},
		map[string]io.Reader{guide: bytes.NewReader(content)}, admission.DefaultAssociatedArtifactLimits())
	if err != nil {
		t.Fatal(err)
	}
	return ResolvedInjectOutcome{Manifest: value, Contents: map[string][]byte{guide: content}}
}

func TestRuntimeInjectReleaseRetainsOneResult(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, releaseFixtureSource)
	fixture, command := prepareReleaseFixture(t, owner, plan)
	installReleaseFixture(t, owner, store, fixture)
	actor := startupIdentity("operator")
	receipt, err := owner.SubmitInject(t.Context(), actor, command)
	if err != nil {
		t.Fatal(err)
	}
	checkReleaseReadback(t, owner, store, actor, receipt)
	checkReleaseLedgerReadback(t, owner, store, actor, receipt)
	checkScheduledReleaseCorrelation(t, owner, actor, receipt, &injectDeliveryInstallation{model: plan.Model()})
	replay, err := owner.SubmitInject(t.Context(), actor, command)
	if err != nil || !sameWire(replay, receipt) || fixture.admitted != 1 || fixture.fresh != 1 {
		t.Fatalf("replayed release did not retain the same cut: %v, admitted %d, rechecked %d", err, fixture.admitted, fixture.fresh)
	}
	checkReleasePositionCannotBeReused(t, owner, store, actor, command)
	checkInjectCaptureReadback(t, owner, store, actor, receipt)
}

func TestRuntimeInjectKeepsReservationWhenEvidenceBelongsToAnotherScenario(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, releaseFixtureSource)
	fixture, command := prepareReleaseFixture(t, owner, plan)
	fixture.resolved = releaseEvidence(t, owner, "different-scenario")
	installReleaseFixture(t, owner, store, fixture)
	actor := startupIdentity("operator")
	revision := store.snapshot.Revision
	receipt, err := owner.SubmitInject(t.Context(), actor, command)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	record := store.records[id]
	if record == nil {
		t.Fatal("the ledger lost the inject receipt")
	}
	state, _ := record.Status().State.Value()
	data := provider.OperationData(record)
	if state != stateIndeterminate || data.Invocation == nil || !data.Invocation.Reserved ||
		data.InjectOutcome != nil || data.InjectEvidence != nil || store.snapshot.Revision != revision {
		t.Fatalf("foreign scenario evidence changed the inject settlement, state %q at revision %d", state, store.snapshot.Revision)
	}
	correlation, err := owner.InjectCorrelation(t.Context(), actor, id)
	if err != nil || correlation != nil {
		t.Fatalf("foreign scenario evidence was exposed as a correlation: %v", err)
	}
}

func TestRuntimeInjectRefusesMismatchedAdmissionWithoutDispatch(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, releaseFixtureSource)
	fixture, request := prepareReleaseFixture(t, owner, plan)
	installReleaseFixture(t, owner, store, fixture)
	actor := startupIdentity("operator")
	revision := store.snapshot.Revision
	foreignTarget := request
	if err := setField(&foreignTarget.TargetScope, "target:other"); err != nil {
		t.Fatal(err)
	}
	foreignRun := request
	if err := setField(&foreignRun.RunScope, "other-run"); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		name     string
		identity Identity
		request  binding.InjectTriggerRequestV1
		want     fault.Category
	}{
		{"missing request", actor, binding.InjectTriggerRequestV1{}, fault.InvalidInput},
		{"foreign target", actor, foreignTarget, fault.Conflict},
		{"foreign run", actor, foreignRun, fault.Conflict},
		{"reader", admissionBoundaryIdentity{startupIdentity: "reader", scopes: []string{"role:reader"}}, request, fault.Authorization},
	} {
		t.Run(row.name, func(t *testing.T) {
			_, err := owner.SubmitInject(t.Context(), row.identity, row.request)
			if category, _ := fault.CategoryOf(err); category != row.want {
				t.Fatalf("inject request returned %v, want %s", err, row.want)
			}
		})
	}
	checkInjectUnavailableAuthority(t, owner, store, actor, request)
	if fixture.admitted != 0 || store.snapshot.Revision != revision || len(store.records) != 0 || len(store.events) != 0 {
		t.Fatal("a refused request changed the store or reached the admission resolver")
	}
}

func checkInjectUnavailableAuthority(t *testing.T, owner *runtimeOwner, store *startupStore, actor Identity, request binding.InjectTriggerRequestV1) {
	t.Helper()
	component := owner.target.components.Operations
	storeBefore := owner.store
	plan, _ := request.Plan.Value()
	pin, _ := plan.Digest.Value()
	for _, row := range []struct {
		name string
		cut  func()
	}{
		{"provider absent", func() { owner.target.components.Operations = nil }},
		{"store absent", func() {
			owner.target.components.Operations = component
			owner.store = unavailableRuntimeStore{store, errors.New("fixture snapshot unavailable")}
		}},
		{"registered plan absent", func() {
			owner.store = storeBefore
			owner.injectPlans.Delete(pin)
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			row.cut()
			receipt, err := owner.SubmitInject(t.Context(), actor, request)
			accepted, present := receipt.Accepted.Value()
			if err != nil || !present || accepted {
				t.Fatalf("missing admission prerequisite gave an accepted receipt: %+v, %v", receipt, err)
			}
		})
	}
}

func checkReleasePositionCannotBeReused(t *testing.T, owner *runtimeOwner, store *startupStore, actor Identity,
	request binding.InjectTriggerRequestV1) {
	t.Helper()
	if err := setField(&request.RequestKey, "second-notice"); err != nil {
		t.Fatal(err)
	}
	if err := setField(&request.OccurrenceId, "second-notice-occurrence"); err != nil {
		t.Fatal(err)
	}
	before := store.snapshot.Revision
	records := len(store.records)
	component, ok := owner.target.components.Operations.(*releaseProviderFixture)
	if !ok {
		t.Fatal("release provider fixture unavailable")
	}
	_, err := owner.SubmitInject(t.Context(), actor, request)
	if !errors.Is(err, provider.ErrConflict) || len(store.records) != records ||
		store.snapshot.Revision != before || component.starts != 1 {
		t.Fatalf("another occurrence reused the release position: %v", err)
	}
}

func prepareReleaseFixture(t *testing.T, owner *runtimeOwner, plan planning.ExecutionPlan) (*releaseResolverFixture, binding.InjectTriggerRequestV1) {
	t.Helper()
	view := plan.Model().View()
	fixture := &releaseResolverFixture{plan: plan.Orchestration(), model: plan.Model(), tick: 60, resolved: releaseEvidence(t, owner, view.Name)}
	loadInjectFixture(t, "inject-occurrence-v1/valid/participant-free-environment.json", &fixture.cut)
	loadInjectFixture(t, "inject-occurrence-outcome-v1/valid/participant-free-environment.json", &fixture.outcome)
	scenarioDigest, err := sdl.CanonicalDigest(view.Original)
	if err != nil {
		t.Fatal(err)
	}
	fixture.cut["scenario"] = map[string]string{"contract_id": "instantiated-scenario-v1", "artifact_id": view.Name, "digest": scenarioDigest}
	fixture.cut["order"] = map[string]any{"predecessor": injectOrderGenesis, "position": 1}
	owner.inject, owner.evidence, owner.generation = fixture, providerExecutionEvidence{}, 1
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	pin, err := registered.Digest(Orchestration)
	if err != nil {
		t.Fatal(err)
	}
	return fixture, releaseRequestFixture(t, owner, pin)
}

func checkReleaseLedgerReadback(t *testing.T, owner *runtimeOwner, store *startupStore, actor Identity, receipt binding.OperationReceiptV1) {
	t.Helper()
	id, _ := receipt.OperationId.Value()
	record, err := provider.DecodeOperationRecord(store.records[id].JSON())
	if err != nil {
		t.Fatal(err)
	}
	checkInjectRecordRequiresItsAuthorityAndTranscript(t, record)
	store.records[id] = record
	occurrence, err := owner.InjectOccurrence(t.Context(), actor, id)
	if err != nil || occurrence == nil {
		t.Fatalf("the reopened ledger lost the release occurrence: %v", err)
	}
	outcome, err := owner.InjectOutcome(t.Context(), actor, id)
	if err != nil || outcome == nil || !sameWire(outcome, provider.OperationData(record).InjectOutcome) {
		t.Fatalf("the reopened ledger lost the release outcome: %v", err)
	}
	content, found, err := owner.InjectArtifact(t.Context(), actor, id, "operator-guide")
	if err != nil || !found || len(content) == 0 {
		t.Fatalf("the reopened ledger lost the released bytes: %v", err)
	}
	content[0] = 'x'
	if again, found, err := owner.InjectArtifact(t.Context(), actor, id, "operator-guide"); err != nil || !found || string(again) != "operator guide\n" {
		t.Fatalf("readback changed the released bytes: %v", err)
	}
}

func checkScheduledReleaseCorrelation(t *testing.T, owner *runtimeOwner, actor Identity, receipt binding.OperationReceiptV1,
	delivery *injectDeliveryInstallation) {
	t.Helper()
	owner.delivery = delivery
	id, _ := receipt.OperationId.Value()
	var application binding.ParticipantInjectApplicationV1
	if err := setField(&application.WorldOperationId, id); err != nil {
		t.Fatal(err)
	}
	spec := injectDeliverySpec{Inject: "orchestration.inject.release", Event: "orchestration.event.gate",
		Script: "orchestration.script.notice", Story: "orchestration.story.notice"}
	if result, err := owner.deliveryCorrelation(t.Context(), actor, application, spec); err != nil || result == nil {
		t.Fatalf("the authored delivery lost its world release correlation: %v", err)
	}
	spec.Script = "orchestration.script.other"
	if result, err := owner.deliveryCorrelation(t.Context(), actor, application, spec); result != nil || err == nil {
		t.Fatalf("a different script reused a retained release: %v", err)
	}
}

func checkInjectCaptureReadback(t *testing.T, owner *runtimeOwner, store *startupStore, actor Identity, receipt binding.OperationReceiptV1) {
	t.Helper()
	id, _ := receipt.OperationId.Value()
	original := store.records[id]
	data := provider.OperationData(original)
	owner.target.observation = &observationSource{}
	capabilities, manifest := testObservationPolicy()
	steps, err := owner.observationSteps([]any{observationDemand(t)}, validation.Value{}, capabilities, manifest, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{stateSucceeded, stateFailed} {
		t.Run(mode, func(t *testing.T) {
			allowance := beginProviderBudget(owner.supervision.Observation)
			if mode == stateFailed {
				allowance = beginProviderBudget(0)
			}
			evidence := *data.InjectEvidence
			outcome := settlement{state: stateSucceeded, injectOutcome: data.InjectOutcome,
				injectEvidence: &evidence, release: data.Invocation.ReleaseCommitment}
			attempt := providerAttempt{baseline: store.snapshot, remaining: allowance}
			owner.captureInjectOutcome(t.Context(), attempt, steps, &outcome)
			record, _, err := owner.terminalRecord(original, outcome)
			if err != nil {
				t.Fatal(err)
			}
			store.records[id] = record
			capture, err := owner.InjectCapture(t.Context(), actor, id)
			assertCaptureReadback(t, capture, mode, err)
		})
	}
}

func assertCaptureReadback(t *testing.T, capture *InjectCaptureResult, mode string, err error) {
	t.Helper()
	if err != nil || capture == nil || capture.Status != mode {
		t.Fatalf("capture status = %+v, %v", capture, err)
	}
	if mode == stateFailed {
		if capture.Observation != nil {
			t.Fatal("failed capture exposed observation payload")
		}
		return
	}
	observed, err := json.Marshal(capture.Observation)
	if err != nil || !bytes.Contains(observed, []byte(`"redacted"`)) ||
		bytes.Contains(observed, []byte("raw-source-value")) {
		t.Fatalf("capture did not retain only the protected observation: %v", err)
	}
}

func releaseRequestFixture(t *testing.T, owner *runtimeOwner, planDigest string) binding.InjectTriggerRequestV1 {
	t.Helper()
	var raw map[string]any
	loadInjectFixture(t, "inject-trigger-request-v1/valid/participant-free-environment.json", &raw)
	raw["target_scope"], raw["run_scope"], raw["expected_head"] = owner.targetRef(), owner.scope, injectOrderGenesis
	raw["placement"] = map[string]string{"kind": "schedule", "event": "orchestration.event.gate", "script": "orchestration.script.notice",
		"story": "orchestration.story.notice", "slot": "notice-slot"}
	pin, _ := raw["plan"].(map[string]any)
	pin["digest"] = planDigest
	var request binding.InjectTriggerRequestV1
	if err := encodeTo(raw, &request); err != nil {
		t.Fatal(err)
	}
	return request
}

func installReleaseFixture(t *testing.T, owner *runtimeOwner, store *startupStore, fixture *releaseResolverFixture) {
	t.Helper()
	manifest := owner.target.manifest
	versions, _ := manifest.SupportedContractVersions.Value()
	if err := setField(&manifest.SupportedContractVersions, slices.Concat(versions, []string{
		"backend-operation-request-v1", "backend-operation-response-v1", "backend-operation-control-v1",
		"backend-operation-capabilities-v1", "inject-occurrence-v1", "inject-occurrence-outcome-v1",
	})); err != nil {
		t.Fatal(err)
	}
	owner.target.manifest = manifest
	setScheduleClock(t, fixture.model, &store.snapshot.Snapshot, map[string]any{"segment": 0, "tick": fixture.tick, "microstep": 0})
	native := installProviderResultBackend(t, owner, store, false)
	if err := setField(&native.caps.SupportedOperationKinds, []string{"orchestration"}); err != nil {
		t.Fatal(err)
	}
	reply, _ := fixture.outcome["response"].(map[string]any)
	message, _ := reply["message"].(map[string]any)
	artifact, err := admission.LoadAssociatedManifest(owner.validator, fixture.resolved.Manifest.JSON(), snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	digest, err := commitmentOf(artifact)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := artifact.ManifestId.Value()
	reference := map[string]string{"contract_id": "associated-artifact-manifest-v1", "artifact_id": id, "digest": digest}
	message["result"] = reference
	effects, _ := message["effects"].(map[string]any)
	effects["evidence_refs"] = []any{reference}
	bindings, _ := fixture.outcome["bindings"].([]any)
	for _, row := range bindings {
		binding, _ := row.(map[string]any)
		binding["readback"] = reference
		effects, _ := binding["effects"].(map[string]any)
		effects["evidence_refs"] = []any{reference}
	}
	owner.target.components.Operations = &releaseProviderFixture{native, message}
}

func checkReleaseReadback(t *testing.T, owner *runtimeOwner, store *startupStore, actor Identity, receipt binding.OperationReceiptV1) {
	t.Helper()
	id, _ := receipt.OperationId.Value()
	if accepted, _ := receipt.Accepted.Value(); !accepted || store.records[id] == nil {
		raw, err := json.Marshal(receipt)
		t.Fatalf("release refused: %s (encoding error %v)", raw, err)
	}
	state, _ := store.records[id].Status().State.Value()
	if state != stateSucceeded {
		raw, err := json.Marshal(store.records[id].Status())
		t.Fatalf("release state %q: %s (encoding error %v)", state, raw, err)
	}
	manifest, err := owner.InjectResult(t.Context(), actor, id)
	if err != nil || manifest == nil {
		t.Fatalf("release result did not retain the manifest: %v", err)
	}
	correlation, err := owner.InjectCorrelation(t.Context(), actor, id)
	if err != nil || correlation == nil {
		t.Fatalf("release result did not retain verified correlation: %v", err)
	}
	result, _ := correlation.Result.Value()
	manifestID, _ := manifest.ManifestId.Value()
	correlatedID, _ := result.ArtifactId.Value()
	if manifestID != correlatedID {
		t.Fatalf("correlation returned %q instead of retained manifest %q", correlatedID, manifestID)
	}
	content, found, err := owner.InjectArtifact(t.Context(), actor, id, "operator-guide")
	if err != nil || !found || string(content) != "operator guide\n" {
		t.Fatalf("release result did not retain verified bytes: %v", err)
	}
	if content, found, err = owner.InjectArtifact(t.Context(), startupIdentity("other"), id, "operator-guide"); err != nil || found || content != nil {
		t.Fatalf("another actor saw retained release data: %v", err)
	}
}

func TestRuntimeInjectScheduleMatchesCompiledCoordinates(t *testing.T) {
	_, _, plan := plannerRuntimeSource(t, releaseFixtureSource)
	var occurrence binding.InjectOccurrenceV1
	loadInjectFixture(t, "inject-occurrence-v1/valid/participant-free-environment.json", &occurrence)
	view := plan.Model().View()
	digest, err := sdl.CanonicalDigest(view.Original)
	if err != nil {
		t.Fatal(err)
	}
	if err := setField(&occurrence.Scenario, map[string]string{"contract_id": "instantiated-scenario-v1", "artifact_id": view.Name, "digest": digest}); err != nil {
		t.Fatal(err)
	}
	if !matchesInjectScenario(plan, occurrence) {
		t.Fatal("the occurrence did not match its compiled scenario")
	}
	const inject = "orchestration.inject.release"
	schedule := injectSchedule{Kind: "schedule", Event: "orchestration.event.gate", Script: "orchestration.script.notice", Story: "orchestration.story.notice"}
	if _, _, story, err := scheduleMembership(view, inject, schedule); err != nil || story == nil {
		t.Fatalf("the authored schedule did not match the compiled coordinates: %v", err)
	}
	schedule.Story = ""
	if _, _, story, err := scheduleMembership(view, inject, schedule); err != nil || story != nil {
		t.Fatalf("a schedule without a story did not match its script: %v", err)
	}
	for _, changed := range []injectSchedule{
		{Kind: "schedule", Event: "orchestration.event.gate", Script: "orchestration.script.notice", Story: "orchestration.story.unrelated"},
		{Kind: "schedule", Event: "orchestration.event.gate", Script: "orchestration.script.unrelated"},
		{Kind: "schedule", Event: "orchestration.event.unrelated", Script: "orchestration.script.notice"},
	} {
		if _, _, _, err := scheduleMembership(view, inject, changed); err == nil {
			t.Fatalf("an unrelated coordinate matched the compiled schedule: %+v", changed)
		}
	}
	if _, _, _, err := scheduleMembership(view, "orchestration.inject.unrelated", schedule); err == nil {
		t.Fatal("an unrelated inject matched the compiled event")
	}
}

// setScheduleClock places the one compiled clock of model at coordinate in snapshot.
func setScheduleClock(t *testing.T, model processor.RuntimeModel, snapshot *binding.RuntimeSnapshotV1, coordinate map[string]any) {
	t.Helper()
	setScheduleClockState(t, model, snapshot, coordinate, stateRunning)
}

// setScheduleClockState places the clock at coordinate in the given lifecycle state.
func setScheduleClockState(t *testing.T, model processor.RuntimeModel, snapshot *binding.RuntimeSnapshotV1, coordinate map[string]any, state string) {
	t.Helper()
	declaration, err := compiledTimeDeclaration(model)
	if err != nil || declaration == nil {
		t.Fatalf("schedule fixture has no time declaration: %v", err)
	}
	clock := model.View().TimeModel.Clocks[0]
	if err = setField(&snapshot.TimeModelState, map[string]any{
		"schema_version": "time-runtime-state/v1", "declaration_digest": compiledDeliveryTimeDigest(t, declaration),
		"clocks": map[string]any{clock.Address: map[string]any{"clock_address": clock.Address,
			"time_domain_address": clock.TimeDomainAddress, "authority_kind": clock.AuthorityKind, "authority_ref": clock.AuthorityRef,
			"progression_policy_address": nil, "state": state, "sequence": 0, "coordinate": coordinate,
			"history": []any{map[string]any{"sequence": 0, "kind": "initialize", "previous": nil, "resulting": coordinate, "resulting_state": state}},
		}},
	}); err != nil {
		t.Fatal(err)
	}
}
