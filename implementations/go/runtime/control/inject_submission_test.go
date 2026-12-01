package control

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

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
`

type releaseResolverFixture struct {
	cut             map[string]any
	outcome         map[string]any
	resolved        ResolvedInjectOutcome
	plan            binding.OrchestrationPlanV1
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

func releaseEvidence(t *testing.T, owner *runtimeOwner) ResolvedInjectOutcome {
	t.Helper()
	var raw json.RawMessage
	readMaterializationFixture(t, "../../../../contracts/fixtures/associated-artifacts/associated-artifact-manifest-v1/valid/task.json", &raw)
	manifest, err := admission.LoadAssociatedManifest(owner.validator, raw, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	var task map[string]any
	readMaterializationFixture(t, "../../../../contracts/fixtures/experiment-core/experiment-task-v1/valid/reference.json", &task)
	task["task_id"] = "task-001"
	parentJSON, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	parent, err := owner.validator.Validate("experiment-task-v1", parentJSON, snapshotLimits(), nil)
	if err != nil {
		t.Fatal(err)
	}
	const guide = "operator-guide"
	content := []byte("operator guide\n")
	value, err := admission.ValidateAssociatedManifest(owner.validator, manifest, releaseArtifactParent{parent},
		map[string]io.Reader{guide: bytes.NewReader(content)}, admission.DefaultAssociatedArtifactLimits())
	if err != nil {
		t.Fatal(err)
	}
	return ResolvedInjectOutcome{Manifest: value, Contents: map[string][]byte{guide: content}}
}

func TestRuntimeInjectReleaseRetainsOneResult(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, releaseFixtureSource)
	fixture := &releaseResolverFixture{plan: plan.Orchestration(), resolved: releaseEvidence(t, owner)}
	loadInjectFixture(t, "inject-occurrence-v1/valid/participant-free-environment.json", &fixture.cut)
	loadInjectFixture(t, "inject-occurrence-outcome-v1/valid/participant-free-environment.json", &fixture.outcome)
	owner.inject, owner.evidence, owner.generation = fixture, providerExecutionEvidence{}, 1
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	planDigest, err := registered.Digest(Orchestration)
	if err != nil {
		t.Fatal(err)
	}
	command := releaseRequestFixture(t, owner, planDigest)
	installReleaseFixture(t, owner, store, fixture)
	actor := startupIdentity("operator")
	receipt, err := owner.SubmitInject(t.Context(), actor, command)
	if err != nil {
		t.Fatal(err)
	}
	checkReleaseReadback(t, owner, store, actor, receipt)
	replay, err := owner.SubmitInject(t.Context(), actor, command)
	if err != nil || !sameWire(replay, receipt) || fixture.admitted != 1 || fixture.fresh != 1 {
		t.Fatalf("replayed release did not retain the same cut: %v, admitted %d, rechecked %d", err, fixture.admitted, fixture.fresh)
	}
}

func releaseRequestFixture(t *testing.T, owner *runtimeOwner, planDigest string) binding.InjectTriggerRequestV1 {
	t.Helper()
	var raw map[string]any
	loadInjectFixture(t, "inject-trigger-request-v1/valid/participant-free-environment.json", &raw)
	raw["target_scope"], raw["run_scope"] = owner.targetRef(), owner.scope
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
	message["result"] = map[string]any{"contract_id": "associated-artifact-manifest-v1", "artifact_id": id, "digest": digest}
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
	var request binding.InjectTriggerRequestV1
	loadInjectFixture(t, "inject-trigger-request-v1/valid/participant-free-environment.json", &request)
	view := plan.Model().View()
	digest, err := sdl.CanonicalDigest(view.Original)
	if err != nil {
		t.Fatal(err)
	}
	if err := setField(&occurrence.Scenario, map[string]string{"contract_id": "instantiated-scenario-v1", "artifact_id": view.Name, "digest": digest}); err != nil {
		t.Fatal(err)
	}
	schedule := injectSchedule{Kind: "schedule", Event: "orchestration.event.gate", Script: "orchestration.script.notice", Story: "orchestration.story.notice"}
	if !matchesInjectSchedule(plan, request, occurrence, schedule) {
		t.Fatal("the authored schedule did not match the compiled coordinates")
	}
	schedule.Story = "orchestration.story.unrelated"
	if matchesInjectSchedule(plan, request, occurrence, schedule) {
		t.Fatal("an unrelated story matched the compiled schedule")
	}
}
