package control

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func emptyOwner(t *testing.T) (*runtimeOwner, *startupStore) {
	t.Helper()
	return emptyOwnerForRun(t, "run:default")
}

func emptyOwnerForRun(t *testing.T, run string) (*runtimeOwner, *startupStore) {
	t.Helper()
	store := pendingStore(t, "running")
	store.run = run
	clear(store.records)
	target := &runtimeTarget{name: "stub"}
	owner, err := newRuntimeOwner(t.Context(), target, Options{
		Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock, RunScope: run,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := owner.Close(); err != nil {
			t.Error(err)
		}
	})
	return owner, store
}

func TestRuntimeSnapshotRevisionLimitBlocksNewEffectsAndAllowsReplay(t *testing.T) {
	owner, store, plan := plannerRuntime(t)
	store.snapshot.Revision = math.MaxInt64 - 1
	component := &preparationBackend{Provisioner: owner.target.components.Provisioner}
	owner.target.components.Provisioner = component
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	command, err := PlanCommand(registered, Provisioning, false)
	if err != nil {
		t.Fatal(err)
	}
	actor := startupIdentity("operator")
	request := Request{Command: command, IdempotencyKey: "last-writable-revision"}
	receipt, err := owner.Submit(t.Context(), actor, request)
	if err != nil || component.applies != 1 || store.snapshot.Revision != math.MaxInt64 {
		t.Fatalf("last writable operation yielded %d dispatches at revision %d: %v", component.applies, store.snapshot.Revision, err)
	}
	replayed, err := owner.Submit(t.Context(), actor, request)
	if err != nil || !sameCarrier(receipt, replayed) {
		t.Fatalf("revision limit hid the committed receipt: %v", err)
	}
	request.IdempotencyKey = "after-revision-limit"
	_, err = owner.Submit(t.Context(), actor, request)
	if category, _ := fault.CategoryOf(err); category != fault.Conflict || component.applies != 1 ||
		store.snapshot.Revision != math.MaxInt64 || len(store.records) != 1 {
		t.Fatalf("revision limit yielded %d dispatches at revision %d: %v", component.applies, store.snapshot.Revision, err)
	}
}

func TestRuntimePlanSubmissionRequiresInstalledPhaseAndOwner(t *testing.T) {
	owner, store, plan := plannerRuntimeConfigured(t, "name: minimal\nnodes: {}\n", func(manifest *binding.BackendManifestV2, components *Components, _ *planning.Options) {
		disableOptionalPhases(t, manifest, components)
	})
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	other, otherStore := emptyOwner(t)
	actor := startupIdentity("operator")
	for _, row := range []struct {
		name  string
		owner *runtimeOwner
		phase PlanPhase
	}{
		{"uninstalled orchestration", owner, Orchestration},
		{"uninstalled evaluation", owner, Evaluation},
		{"different plan owner", other, Provisioning},
	} {
		t.Run(row.name, func(t *testing.T) {
			command, commandErr := PlanCommand(registered, row.phase, false)
			if commandErr != nil {
				t.Fatal(commandErr)
			}
			receipt, submitErr := row.owner.Submit(t.Context(), actor, Request{Command: command})
			if category, _ := fault.CategoryOf(submitErr); category != fault.InvalidInput || receipt.OperationId.Present() {
				t.Fatalf("unusable phase returned a receipt: %v", submitErr)
			}
		})
	}
	if len(store.records) != 0 || len(otherStore.records) != 0 || len(store.events) != 0 || len(otherStore.events) != 0 {
		t.Fatal("an unusable plan phase changed a ledger")
	}
}

func disableOptionalPhases(t *testing.T, manifest *binding.BackendManifestV2, components *Components) {
	t.Helper()
	capabilities, _ := manifest.Capabilities.Value()
	capabilities.Evaluator, capabilities.Orchestrator = binding.Field[json.RawMessage]{}, binding.Field[json.RawMessage]{}
	if err := setField(&manifest.Capabilities, capabilities); err != nil {
		t.Fatal(err)
	}
	declarations, _ := manifest.ConceptBindings.Value()
	filtered := declarations[:0:0]
	for _, declaration := range declarations {
		scope, _ := declaration.Scope.Value()
		if !strings.HasPrefix(scope, "capabilities.evaluator.") && !strings.HasPrefix(scope, "capabilities.orchestrator.") {
			filtered = append(filtered, declaration)
		}
	}
	if err := setField(&manifest.ConceptBindings, filtered); err != nil {
		t.Fatal(err)
	}
	components.Orchestrator, components.Evaluator = nil, nil
}

//nolint:ireturn // The fixture supplies the planner-owned sealed plan.
func plannerRuntime(t *testing.T) (*runtimeOwner, *startupStore, planning.ExecutionPlan) {
	t.Helper()
	return plannerRuntimeSource(t, "name: example\nnodes:\n  server: {type: compute}\n")
}

//nolint:ireturn // The fixture supplies the planner-owned sealed plan.
func plannerRuntimeSource(t *testing.T, source string) (*runtimeOwner, *startupStore, planning.ExecutionPlan) {
	t.Helper()
	return plannerRuntimeConfigured(t, source, nil)
}

//nolint:ireturn // The fixture supplies the planner-owned sealed plan.
func plannerRuntimeConfigured(t *testing.T, source string, configure func(*binding.BackendManifestV2, *Components, *planning.Options)) (*runtimeOwner, *startupStore, planning.ExecutionPlan) {
	t.Helper()
	store := pendingStore(t, "running")
	clear(store.records)
	owner, plan := plannerRuntimeWithLedger(t, source, configure, store, &ownerLease{})
	return owner, store, plan
}

//nolint:ireturn // The fixture supplies the planner-owned sealed plan.
func plannerRuntimeWithLedger(t *testing.T, source string, configure func(*binding.BackendManifestV2, *Components, *planning.Options),
	ledger provider.AtomicStore, lease provider.OwnerLease) (*runtimeOwner, planning.ExecutionPlan) {
	t.Helper()
	scenario, err := sdl.Parse([]byte(source), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatalf("parse scenario: %v", err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatalf("compile scenario: %v", err)
	}
	timed := compiled.Model().View().HasTimeModel
	manifest, err := stub.Manifest(stub.Options{WithOrchestrator: true, WithEvaluator: true, WithTime: timed, WithRealizationEnvelope: true})
	if err != nil {
		t.Fatalf("build manifest: %v", err)
	}
	var envelope binding.RealizationEnvelopeV1
	readMaterializationFixture(t, "../../../../contracts/realization-envelopes/reference-emulation/in-process-v1.json", &envelope)
	provisioner, err := stub.NewProvisionerWithConfiguration(stub.Configuration{Envelope: &envelope})
	if err != nil {
		t.Fatalf("build provisioner: %v", err)
	}
	orchestrator, err := stub.NewOrchestrator()
	if err != nil {
		t.Fatalf("build orchestrator: %v", err)
	}
	evaluator, err := stub.NewEvaluator()
	if err != nil {
		t.Fatalf("build evaluator: %v", err)
	}
	components := Components{Provisioner: provisioner, Orchestrator: orchestrator, Evaluator: evaluator}
	if timed {
		components.Time = testTimeRuntime{}
	}
	options := planning.Options{RealizationEnvelope: &envelope}
	if configure != nil {
		configure(&manifest, &components, &options)
	}
	target, err := NewTarget(manifest, components)
	if err != nil {
		t.Fatalf("compose runtime target: %v", err)
	}
	owner, err := newRuntimeOwner(t.Context(), target, Options{
		Profile: profile.P1, Store: ledger, Lease: lease, Authority: startupAuthority{}, Clock: testStartupClock,
	})
	if err != nil {
		t.Fatalf("open runtime owner: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := owner.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	initial, err := ledger.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	options.Snapshot = &initial.Snapshot
	planned, err := planning.PlanWithManifest(compiled, target.Manifest(), options)
	if err != nil || !planned.Plan.Valid() {
		t.Fatalf("plan = %+v, error %v", planned.Diagnostics, err)
	}
	return owner, planned.Plan
}

func TestRuntimeSubmitsARegisteredPlannerArtifact(t *testing.T) {
	owner, _, plan := plannerRuntime(t)
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	command, err := PlanCommand(registered, Provisioning, false)
	if err != nil {
		t.Fatal(err)
	}
	identity := startupIdentity("operator")
	receipt, err := owner.Submit(t.Context(), identity, Request{Command: command, IdempotencyKey: "provision-server"})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	status, err := owner.Operation(t.Context(), identity, id)
	state, _ := status.State.Value()
	if err != nil || state != "succeeded" {
		t.Fatalf("provisioning status = %q, %v", state, err)
	}
	snapshot, err := owner.Snapshot(t.Context(), identity)
	entries, _ := snapshot.Snapshot.Entries.Value()
	if err != nil || snapshot.Revision != 13 || entries["provision.node.server"] == nil {
		t.Fatalf("provisioning snapshot revision %d, entries %v, error %v", snapshot.Revision, entries, err)
	}
	provenance, _ := snapshot.Snapshot.RealizationProvenance.Value()
	observations, _ := snapshot.Snapshot.RealizationObservations.Value()
	if len(provenance) == 0 || len(observations) != 0 {
		t.Fatal("provisioning did not replace temporary realization observations with retained provenance")
	}
}

func TestRuntimeReplayReturnsOriginalReceipt(t *testing.T) {
	owner, store := emptyOwner(t)
	identity := startupIdentity("operator")
	calls := 0
	request := effectRequest{
		kind: "provisioning", key: "one", commitment: requestCommitment{valueFree: digest.SHA256([]byte("plan"))},
		apply: func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			calls++
			if len(store.records) != 1 {
				return runtimecontract.ApplyResult{}, errors.New("operation claim missing before effect")
			}
			return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
		},
	}
	first, _, err := owner.submitEffect(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := owner.submitEffect(t.Context(), identity, request)
	id, _ := first.OperationId.Value()
	replayed, _ := second.OperationId.Value()
	if err != nil || id == "" || replayed != id || calls != 1 || store.snapshot.Revision != 13 || len(store.events) != 1 {
		t.Fatalf("replay = %q, %q, %d effects, %d revision, %v", id, replayed, calls, store.snapshot.Revision, err)
	}
	request.commitment.valueFree = digest.SHA256([]byte("other plan"))
	if _, _, err = owner.submitEffect(t.Context(), identity, request); !errors.Is(err, provider.ErrIdempotencyConflict) || calls != 1 {
		t.Fatalf("conflict reran the effect: %v", err)
	}
}

type replayingKeylessStore struct {
	*startupStore

	replay provider.OperationRecord
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (store *replayingKeylessStore) ClaimRecord(ctx context.Context, candidate provider.OperationRecord, options provider.ClaimOptions) (provider.OperationRecord, error) {
	if store.replay != nil {
		return store.replay, nil
	}
	return store.startupStore.ClaimRecord(ctx, candidate, options)
}

func TestRuntimeRejectsAReceiptReplayWithoutAnIdempotencyKey(t *testing.T) {
	owner, store := emptyOwner(t)
	adapter := &replayingKeylessStore{startupStore: store}
	owner.store = adapter
	var calls int
	effect := effectRequest{kind: provisioningDomain, commitment: requestCommitment{valueFree: digest.SHA256([]byte("keyless request"))},
		apply: func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			calls++
			return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
		}}
	actor := startupIdentity("operator")
	first, _, err := owner.submitEffect(t.Context(), actor, effect)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := first.OperationId.Value()
	adapter.replay = store.records[id]
	if _, _, replayErr := owner.submitEffect(t.Context(), actor, effect); !errors.Is(replayErr, provider.ErrIdempotencyConflict) || calls != 1 {
		t.Fatalf("keyless operation reused a receipt or dispatched again: %d dispatches, %v", calls, replayErr)
	}
	adapter.replay = nil
	second, _, err := owner.submitEffect(t.Context(), actor, effect)
	next, _ := second.OperationId.Value()
	if err != nil || id == next || calls != 2 || len(store.records) != 2 {
		t.Fatalf("independent keyless call did not get a separate receipt: %d dispatches, %v", calls, err)
	}
}

func TestRuntimeExplicitBaseFencesNewClaimsButPermitsExactReplay(t *testing.T) {
	owner, store, plan := plannerRuntime(t)
	actor := startupIdentity("operator")
	base, err := owner.Snapshot(t.Context(), actor)
	if err != nil {
		t.Fatal(err)
	}
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	command, err := PlanCommand(registered, Provisioning, false)
	if err != nil {
		t.Fatal(err)
	}
	request := Request{Command: command, IdempotencyKey: "exact-predecessor", BaseSnapshot: &base.Snapshot}
	first, err := owner.Submit(t.Context(), actor, request)
	if err != nil || store.snapshot.Revision != base.Revision+1 {
		t.Fatalf("exact base did not commit its snapshot: %v", err)
	}
	replay, err := owner.Submit(t.Context(), actor, request)
	if err != nil || !sameCarrier(first, replay) || len(store.events) != 1 {
		t.Fatalf("exact request did not replay after the revision changed: %v", err)
	}
	request.IdempotencyKey = "new-claim-at-stale-base"
	if _, err = owner.Submit(t.Context(), actor, request); !errors.Is(err, provider.ErrStaleBaseSnapshot) || len(store.records) != 1 || len(store.events) != 1 {
		t.Fatalf("stale base produced a new claim or audit event: %v", err)
	}
}

func TestRuntimeRejectsInvalidIdempotencyKeysBeforeClaim(t *testing.T) {
	owner, store := emptyOwner(t)
	request := effectRequest{kind: provisioningDomain, commitment: requestCommitment{valueFree: digest.SHA256([]byte("bounded key"))},
		apply: func(_ context.Context, previous binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			return runtimecontract.ApplyResult{Success: true, Snapshot: previous}, nil
		}}
	for _, key := range []string{"has whitespace", "line\nbreak", "non-ASCII café", strings.Repeat("x", 257)} {
		request.key = key
		_, _, err := owner.submitEffect(t.Context(), startupIdentity("operator"), request)
		if category, _ := fault.CategoryOf(err); category != fault.InvalidInput || len(store.records) != 0 || store.snapshot.Revision != 12 {
			t.Fatalf("invalid key was not refused before claim: %v", err)
		}
	}
	request.key = strings.Repeat("x", 256)
	if _, _, err := owner.submitEffect(t.Context(), startupIdentity("operator"), request); err != nil || len(store.records) != 1 {
		t.Fatalf("key at the wire limit was not admitted: %v", err)
	}
}

func TestRuntimeBackendValidationRunsAfterClaimAndStopsApply(t *testing.T) {
	owner, store := emptyOwner(t)
	validated, applied := false, false
	request := effectRequest{kind: provisioningDomain, key: "validation-refused",
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("validation refusal"))},
		validate: func(context.Context) ([]diagnostic.Diagnostic, error) {
			validated = len(store.records) == 1
			return []diagnostic.Diagnostic{{Code: "test.validation-refused", Domain: "runtime", Address: "/runtime/validate", Severity: "error", Message: "Fixture refused."}}, nil
		},
		apply: func(_ context.Context, previous binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			applied = true
			return runtimecontract.ApplyResult{Success: true, Snapshot: previous}, nil
		}}
	receipt, _, err := owner.submitEffect(t.Context(), startupIdentity("operator"), request)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	state, _ := store.records[id].Status().State.Value()
	if !validated || applied || state != stateFailed || store.snapshot.Revision != 12 || len(store.events) != 1 {
		t.Fatal("validation refusal did not settle the claim before dispatch")
	}
	findings, _ := store.records[id].Status().Diagnostics.Value()
	if len(findings) != 3 {
		t.Fatalf("validation refusal retained %d diagnostics", len(findings))
	}
	checkProjectedDiagnostic(t, findings[0], severityError)
}

func TestRuntimeRunRejectsUnsupportedLaterPhasePolicyBeforeProvisioning(t *testing.T) {
	source, _, _ := strings.Cut(workflowTestSource, "workflows:\n")
	source += `execution_policy:
  scopes:
    - scope: /assertions/result
      policy: {policy_id: qualify-result, response: terminate, validity: qualify}
`
	owner, store, plan := plannerRuntimeConfigured(t, source, func(manifest *binding.BackendManifestV2, _ *Components, _ *planning.Options) {
		if err := setField(&manifest.ExecutionPolicy, map[string]any{"responses": []string{"terminate"}}); err != nil {
			t.Fatal(err)
		}
	})
	operations, _ := plan.Evaluation().Operations.Value()
	bound := false
	for _, operation := range operations {
		bound = bound || declared(operation.ExecutionPolicy)
	}
	if !bound {
		t.Fatal("fixture did not bind the authored policy to an evaluation operation")
	}
	_, err := owner.advancePlan(t.Context(), startupIdentity("operator"), plan, "refuse-later-evaluation-policy")
	if category, _ := fault.CategoryOf(err); category != fault.Conflict || len(store.records) != 0 || len(store.events) != 0 || store.snapshot.Revision != 12 {
		t.Fatalf("unsupported evaluation policy allowed an earlier phase to mutate: %v", err)
	}
}

func TestRuntimeOperationReadRequiresOriginalAudienceScope(t *testing.T) {
	owner, _, plan := plannerRuntime(t)
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	command, err := PlanCommand(registered, Provisioning, false)
	if err != nil {
		t.Fatal(err)
	}
	actor := startupIdentity("operator")
	identity := crossingIdentity{actor, []ParticipantAudienceBinding{{"participants.blue.rl", "audience:blue"}}}
	request := Request{Command: command, IdempotencyKey: "scope"}
	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	if _, readErr := owner.Operation(t.Context(), identity, id); readErr != nil {
		t.Fatal(readErr)
	}
	_, readErr := owner.Operation(t.Context(), actor, id)
	if category, _ := fault.CategoryOf(readErr); category != fault.NotFound {
		t.Fatalf("read disclosed operation existence after loss of audience binding: %v", readErr)
	}
	if _, replayErr := owner.Submit(t.Context(), actor, request); !errors.Is(replayErr, provider.ErrIdempotencyConflict) {
		t.Fatalf("actor could replay a claim from another audience scope: %v", replayErr)
	}
}

func TestRuntimeQuarantinesUnknownEffect(t *testing.T) {
	owner, store := emptyOwner(t)
	identity := startupIdentity("operator")
	calls := 0
	request := effectRequest{
		kind: "provisioning", key: "one", commitment: requestCommitment{valueFree: digest.SHA256([]byte("plan"))},
		apply: func(context.Context, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			calls++
			return runtimecontract.ApplyResult{}, errors.New("lost acknowledgement")
		},
	}
	receipt, _, err := owner.submitEffect(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	terminal, _ := store.records[id].Status().State.Value()
	if terminal != "indeterminate" || store.snapshot.Revision != 12 {
		t.Fatalf("unknown effect = %q at revision %d", terminal, store.snapshot.Revision)
	}
	request.key = "two"
	if _, _, err = owner.submitEffect(t.Context(), identity, request); !errors.Is(err, provider.ErrIndeterminateBlocked) || calls != 1 {
		t.Fatalf("new operation escaped quarantine: %v", err)
	}
	resolution := ResolutionRequest{OperationID: id, IdempotencyKey: "resolve", Disposition: AcceptCurrentSnapshot}
	resolved, err := owner.ResolveIndeterminateOperation(t.Context(), identity, resolution)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := owner.ResolveIndeterminateOperation(t.Context(), identity, resolution)
	resolvedID, _ := resolved.OperationId.Value()
	replayedID, _ := replayed.OperationId.Value()
	if err != nil || resolvedID == "" || replayedID != resolvedID || store.snapshot.Revision != 12 {
		t.Fatalf("resolution replay = %q, %q at revision %d: %v", resolvedID, replayedID, store.snapshot.Revision, err)
	}
	if state, _ := store.records[id].Status().State.Value(); state != "indeterminate" {
		t.Fatalf("resolution rewrote parent outcome to %q", state)
	}
	request.apply = func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
		calls++
		return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
	}
	if _, _, err = owner.submitEffect(t.Context(), identity, request); err != nil || calls != 2 {
		t.Fatalf("resolved claim still blocked a new operation: %v", err)
	}
}

type leaseLosingStore struct {
	*startupStore

	lease *ownerLease
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (s *leaseLosingStore) ClaimRecord(ctx context.Context, candidate provider.OperationRecord, options provider.ClaimOptions) (provider.OperationRecord, error) {
	retained, err := s.startupStore.ClaimRecord(ctx, candidate, options)
	s.lease.lost = true
	return retained, err
}

func TestRuntimeLeaseLossAfterClaimStopsEffect(t *testing.T) {
	owner, store := emptyOwner(t)
	lease := &ownerLease{}
	owner.lease = lease
	owner.store = &leaseLosingStore{startupStore: store, lease: lease}
	dispatched := false
	effect := effectRequest{
		kind: "provisioning", commitment: requestCommitment{valueFree: digest.SHA256([]byte("lease loss"))},
		apply: func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			dispatched = true
			return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
		},
	}
	_, _, err := owner.submitEffect(t.Context(), startupIdentity("operator"), effect)
	if err == nil || dispatched || len(store.records) != 1 || store.snapshot.Revision != 12 {
		t.Fatalf("lease loss after claim: error = %v, dispatched = %v, retained = %d, revision = %d", err, dispatched, len(store.records), store.snapshot.Revision)
	}
}
