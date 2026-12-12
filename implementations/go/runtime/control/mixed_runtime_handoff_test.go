package control

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// testdata/mixed-handoff.json comes from the Python portable handoff of
// mixed_execution_fixtures.portable_plane(handoff=True). The generator is
// gen/handoff.py in the session scratchpad.
const mixedHandoffFixture = "mixed-handoff.json"

type mixedPortableCase struct {
	Accepted        bool                `json:"accepted"`
	Calls           []string            `json:"calls"`
	Capabilities    json.RawMessage     `json:"capabilities"`
	ActivationID    string              `json:"activation_id"`
	OperationID     string              `json:"operation_id"`
	Diagnostics     []string            `json:"diagnostics"`
	DiagnosticCodes []string            `json:"diagnostic_codes"`
	State           string              `json:"state"`
	Reserved        bool                `json:"reserved"`
	Released        bool                `json:"released"`
	PostTime        bool                `json:"post_time"`
	Messages        []map[string]any    `json:"messages"`
	Stages          []map[string]any    `json:"stages"`
	After           json.RawMessage     `json:"after"`
	ReplaySame      bool                `json:"replay_same"`
	Starts          int                 `json:"starts"`
	Audits          []mixedRefusalAudit `json:"audits"`
}

// mixedRefusalAudit is the audit record of a refusal before the claim.
type mixedRefusalAudit struct {
	Action  string         `json:"action"`
	Allowed bool           `json:"allowed"`
	Reason  string         `json:"reason"`
	Details map[string]any `json:"details"`
}

// requireMixedRefusalAudit compares the one audit record of a refused
// operation with its Python reference.
func requireMixedRefusalAudit(t *testing.T, events []provider.AuditEvent, operation string, want []mixedRefusalAudit) {
	t.Helper()
	var got []mixedRefusalAudit
	for _, event := range events {
		if event.OperationID == operation {
			got = append(got, mixedRefusalAudit{Action: event.Action, Allowed: event.Allowed, Reason: event.Reason, Details: event.Details})
		}
	}
	actual, err := json.Marshal(got)
	wanted, wantErr := json.Marshal(want)
	if err != nil || wantErr != nil || len(want) != 1 || string(actual) != string(wanted) {
		t.Fatalf("audit=%+v want %+v", got, want)
	}
}

// mixedPortableServices replays the Python stage payloads with the Go
// request binding. Each role records its call in the shared order.
type mixedPortableServices struct {
	backend.OperationProvider

	fixture   mixedPortableCase
	declared  binding.MixedBackendExecutionBindingV1
	store     *startupStore
	owner     *runtimeOwner
	calls     []string
	starts    int
	sequence  int
	refuse    bool
	withdraw  bool
	unread    bool
	skew      bool
	cancels   int
	request   binding.BackendOperationRequestV1
	operation string
	stageEdit func(kind string, stage map[string]any)
	crash     func()
	observe   func(*mixedPortableServices, binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error)
}

func (s *mixedPortableServices) stage(kind string) map[string]any {
	for _, stage := range s.fixture.Stages {
		if stage["stage"] == kind {
			raw, err := json.Marshal(stage)
			if err != nil {
				return nil
			}
			body := strings.ReplaceAll(string(raw), s.fixture.ActivationID, s.activation())
			var out map[string]any
			_ = json.Unmarshal([]byte(body), &out)
			if s.stageEdit != nil {
				s.stageEdit(kind, out)
			}
			return out
		}
	}
	return nil
}

func (s *mixedPortableServices) activation() string {
	for id, record := range s.store.records {
		if key := record.ClaimIdentity().IdempotencyKey; key == "initial-phase" {
			return id
		}
	}
	return ""
}

func (s *mixedPortableServices) message(kind string) map[string]any {
	for _, message := range s.fixture.Messages {
		if message["kind"] == kind {
			return message
		}
	}
	return nil
}

func (s *mixedPortableServices) respond(request binding.BackendOperationRequestV1, message map[string]any) (binding.BackendOperationResponseV1, error) {
	bound, _ := request.Binding.Value()
	id, _ := bound.OperationId.Value()
	if id != s.operation {
		s.operation, s.sequence = id, 0
	}
	s.sequence++
	return makeProviderResponse(request, s.sequence, message)
}

func (s *mixedPortableServices) report(sequence int, stage map[string]any) (binding.MixedBackendStageReportV1, error) {
	bound, _ := s.request.Binding.Value()
	digest, err := supervisionRequestDigest(s.request)
	var report binding.MixedBackendStageReportV1
	if err == nil {
		err = encodeTo(map[string]any{"schema_version": "mixed-backend-stage-report/v1", "binding": bound, "request_digest": digest,
			"sequence": sequence, "stage": stage}, &report)
	}
	return report, err
}

func (s *mixedPortableServices) ExecutionBinding(context.Context) (binding.MixedBackendExecutionBindingV1, error) {
	return s.declared, nil
}

func (s *mixedPortableServices) OperationCapabilities(context.Context) (binding.BackendOperationCapabilitiesV1, error) {
	var caps binding.BackendOperationCapabilitiesV1
	return caps, json.Unmarshal(s.fixture.Capabilities, &caps)
}

func (s *mixedPortableServices) CheckOperation(_ context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	s.request = request
	message := s.message("admission")
	if s.refuse {
		message = map[string]any{"kind": "admission", "disposition": "refused", "capability_digest": message["capability_digest"], "reason": "context-refused"}
	}
	return s.respond(request, message)
}

func (s *mixedPortableServices) StartOperation(_ context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	s.starts++
	if s.crash != nil {
		s.crash()
	}
	s.calls = append(s.calls, "bridge")
	bound, _ := request.Binding.Value()
	id, _ := bound.OperationId.Value()
	retained := provider.OperationData(s.store.records[id]).Invocation
	if retained == nil || !retained.Consumed || !sameWire(retained.Request, request) || len(retained.MixedReports) == 0 ||
		mixedStage(retained.MixedReports[0])["comparison"] != "ordered" {
		return binding.BackendOperationResponseV1{}, errors.New("bridge started without its retained ordered grant")
	}
	return s.respond(request, s.message("acknowledgement"))
}

func (s *mixedPortableServices) ObserveOperation(_ context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	if s.observe != nil {
		return s.observe(s, control)
	}
	return s.respond(s.request, s.message("outcome"))
}

func (s *mixedPortableServices) CancelOperation(_ context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	s.cancels++
	id, _ := control.ControlId.Value()
	return s.respond(s.request, map[string]any{"kind": "control", "control_id": id, "action": "cancel", "disposition": "accepted", "reason": nil})
}

func (s *mixedPortableServices) StageReports(context.Context, binding.BackendOperationControlV1) ([]binding.MixedBackendStageReportV1, error) {
	s.calls = append(s.calls, "execution-readback")
	kind := "execution"
	if s.stage("handoff") != nil {
		kind = "handoff"
	}
	report, err := s.report(2, s.stage(kind))
	return []binding.MixedBackendStageReportV1{report}, err
}

type mixedPortableCoordinator struct{ *mixedPortableServices }

func (c mixedPortableCoordinator) Grant(_ context.Context, request binding.BackendOperationRequestV1, _ binding.TimeRuntimeStateV1) (binding.MixedBackendStageReportV1, error) {
	c.calls = append(c.calls, "coordinate")
	c.request = request
	c.refuse = c.refuse || c.withdraw
	return c.report(1, c.stage("time-grant"))
}

type mixedPortableReader struct {
	*mixedPortableServices

	kind     string
	sequence int
}

func (r *mixedPortableReader) ReadStage(context.Context, binding.BackendOperationControlV1) (binding.MixedBackendStageReportV1, error) {
	r.calls = append(r.calls, r.kind)
	stage := r.stage(r.kind)
	if stage == nil || r.unread {
		return binding.MixedBackendStageReportV1{}, errors.New("private reader unavailable")
	}
	return r.report(r.sequence, stage)
}

type mixedPortableTime struct {
	backend.TimeRuntime

	services *mixedPortableServices
}

// State reads the committed time cut. A skewed readback advances one clock
// sequence outside that cut.
func (m mixedPortableTime) State(_ context.Context, snapshot binding.RuntimeSnapshotV1) (binding.TimeRuntimeStateV1, error) {
	raw, _ := snapshot.TimeModelState.Value()
	document, err := transportObject(raw)
	if err != nil {
		return binding.TimeRuntimeStateV1{}, err
	}
	if m.services.skew {
		clock := asObject(asObject(document["clocks"])["time.clocks.emu"])
		number, _ := clock["sequence"].(json.Number)
		sequence, _ := number.Int64()
		clock["sequence"] = sequence + 1
	}
	var state binding.TimeRuntimeStateV1
	return state, encodeTo(document, &state)
}

type mixedPortableEvidence struct{ services *mixedPortableServices }

func (e mixedPortableEvidence) ValidateEffects(_ context.Context, request binding.BackendOperationRequestV1, response binding.BackendOperationResponseV1) (bool, error) {
	// Effects bind to the exact request, which this bridge started once.
	requestBinding, _ := request.Binding.Value()
	responseBinding, _ := response.Binding.Value()
	left, leftErr := transportObject(requestBinding)
	right, rightErr := transportObject(responseBinding)
	return leftErr == nil && rightErr == nil && sameWire(left, right) && e.services.starts == 1, nil
}

func (mixedPortableEvidence) ResolveResult(context.Context, binding.BackendOperationRequestV1, binding.BackendOperationResponseV1, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return runtimecontract.ApplyResult{}, errors.New("a handoff has no native participant result")
}

func readMixedPortable(t *testing.T, path, name string) mixedPortableCase {
	t.Helper()
	raw := readTestdata(t, path)
	var cases map[string]mixedPortableCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	return cases[name]
}

// newMixedHandoffCase installs the staged profile with Python-replaying
// portable handoff services and activates the initial phase. The owner runs
// in the run scope of the mixed binding, as the Python plane does.
func newMixedHandoffCase(t *testing.T, name string, evaluator MixedTransitionEvaluator) (*runtimeOwner, *startupStore, *mixedPortableServices) {
	t.Helper()
	builder, _ := emptyOwner(t)
	input := mixedStagedInstallation(t, builder)
	if evaluator != nil {
		input.Transitions["evaluator:admitted"] = evaluator
	}
	store := pendingStore(t, "running")
	clear(store.records)
	services := &mixedPortableServices{fixture: readMixedPortable(t, mixedHandoffFixture, name), store: store}
	installMixedPortableServices(&input, services)
	installed, err := NewMixedRuntimeBinding(input)
	if err != nil {
		t.Fatal(err)
	}
	var ref mixedStagedReference
	raw, _ := os.ReadFile("testdata/mixed-staged.json")
	if err = json.Unmarshal(raw, &ref); err != nil {
		t.Fatal(err)
	}
	store.snapshot.Snapshot = ref.Before
	store.run = "run:" + requireType[*mixedRuntimeInstallation](t, installed).runID
	owner, err := newRuntimeOwner(t.Context(), &runtimeTarget{name: "stub"}, Options{
		Profile: profile.P1, Store: &executionGenerationStore{startupStore: store, generation: 1}, Lease: &ownerLease{}, Authority: startupAuthority{},
		Clock: testStartupClock, RunScope: store.run, MixedRuntime: installed,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := owner.Close(); err != nil {
			t.Error(err)
		}
	})
	if owner.generation != 1 {
		t.Fatalf("startup admitted execution generation %d for the mixed bridge", owner.generation)
	}
	services.owner = owner
	applyMixed(t, owner, MixedRuntimeRequest{Action: "activate", IdempotencyKey: "initial-phase"})
	return owner, store, services
}

// installMixedPortableServices replaces the installed handoff services with
// the Python-replaying portable services.
func installMixedPortableServices(input *MixedRuntimeInstallation, services *mixedPortableServices) {
	for id, value := range input.Backends {
		services.declared = value.Binding
		for reference, service := range value.Services {
			switch {
			case service.Bridge != nil:
				service.Bridge = services
			case service.Coordinator != nil:
				service.Coordinator = mixedPortableCoordinator{services}
			default:
				service.Reader = &mixedPortableReader{mixedPortableServices: services, kind: "owner-readback", sequence: 3}
			}
			value.Services[reference] = service
		}
		value.Time, value.Evidence = mixedPortableTime{services: services}, mixedPortableEvidence{services}
		input.Backends[id] = value
	}
}

func advanceMixedHandoff(t *testing.T, owner *runtimeOwner) binding.OperationReceiptV1 {
	t.Helper()
	receipt, err := owner.ApplyMixedRuntime(t.Context(), startupIdentity("operator"), MixedRuntimeRequest{Action: "advance", TransitionID: mixedStagedTransition, IdempotencyKey: "handoff"})
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func mixedRetainedInvocation(t *testing.T, store *startupStore, receipt binding.OperationReceiptV1) *provider.InvocationState {
	t.Helper()
	id, _ := receipt.OperationId.Value()
	record := store.records[id]
	if record == nil || provider.OperationData(record).Invocation == nil {
		t.Fatalf("operation %s retains no invocation", id)
	}
	return provider.OperationData(record).Invocation
}

// requireMixedPortable compares one Go handoff with its Python reference.
func requireMixedPortable(t *testing.T, owner *runtimeOwner, store *startupStore, services *mixedPortableServices) {
	t.Helper()
	want := services.fixture
	receipt := advanceMixedHandoff(t, owner)
	id, _ := receipt.OperationId.Value()
	requireMixedHistory(t, owner, mixedStagedCase{ActivationID: want.ActivationID, OperationID: want.OperationID, After: want.After,
		State: want.State, Diagnostics: mixedTerminalDiagnostics(t, owner, id, want.DiagnosticCodes)}, services.activation(), id)
	ledger := mixedRetainedInvocation(t, store, receipt)
	stages, wanted := []string{}, []string{}
	for _, report := range ledger.MixedReports {
		stages = append(stages, requireType[string](t, mixedStage(report)["stage"]))
	}
	for _, stage := range want.Stages {
		wanted = append(wanted, requireType[string](t, stage["stage"]))
	}
	if strings.Join(services.calls, ",") != strings.Join(want.Calls, ",") || strings.Join(stages, ",") != strings.Join(wanted, ",") ||
		ledger.Reserved != want.Reserved || (ledger.ReleaseCommitment != nil) != want.Released || services.starts != want.Starts {
		t.Fatalf("calls=%v stages=%v reserved=%v released=%v starts=%d", services.calls, stages, ledger.Reserved, ledger.ReleaseCommitment != nil, services.starts)
	}
	command, _ := ledger.Request.Command.Value()
	if contract, _ := command.ContractId.Value(); contract != mixedBindingContract || (ledger.MixedPostTime != nil) != want.PostTime {
		t.Fatalf("command=%s post-time=%v", contract, ledger.MixedPostTime != nil)
	}
}

// test_portable_handoff_requires_correlated_native_owner_readback.
func TestMixedPortableHandoffRequiresCorrelatedNativeOwnerReadback(t *testing.T) {
	for _, name := range []string{"committed", "stale"} {
		t.Run(name, func(t *testing.T) {
			owner, store, services := newMixedHandoffCase(t, name, nil)
			requireMixedPortable(t, owner, store, services)
		})
	}
}

// test_willingness_withdrawn_during_coordination_never_starts_the_bridge,
// reproduced through the portable handoff.
func TestMixedWillingnessWithdrawnDuringCoordinationNeverStartsTheBridge(t *testing.T) {
	owner, store, services := newMixedHandoffCase(t, "withdrawn", nil)
	services.withdraw = true
	requireMixedPortable(t, owner, store, services)
}

// test_native_handoff_retains_confirmed_transfer_evidence_when_readback_fails.
func TestMixedNativeHandoffRetainsConfirmedTransferEvidenceWhenReadbackFails(t *testing.T) {
	owner, store, services := newMixedHandoffCase(t, "reader-failed", nil)
	services.unread = true
	requireMixedPortable(t, owner, store, services)
}

// test_handoff_refuses_time_readback_outside_the_stored_cut.
func TestMixedHandoffRefusesTimeReadbackOutsideTheStoredCut(t *testing.T) {
	owner, store, services := newMixedHandoffCase(t, "time-skew", nil)
	services.skew = true
	requireMixedPortable(t, owner, store, services)
}

// test_blocked_transition_evaluator_uses_the_same_finite_invocation_budget.
func TestMixedBlockedTransitionEvaluatorUsesTheSameFiniteInvocationBudget(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	evaluator := mixedEvaluatorFunc(func(ctx context.Context, id string, snapshot binding.RuntimeSnapshotV1) (MixedTransitionEvaluation, error) {
		<-release
		return permitMixedTransition(ctx, id, snapshot)
	})
	owner, _, services := newMixedHandoffCase(t, "committed", evaluator)
	owner.supervision.Execution = 700 * time.Millisecond
	receipt := advanceMixedHandoff(t, owner)
	id, _ := receipt.OperationId.Value()
	status, err := owner.Operation(t.Context(), startupIdentity("operator"), id)
	if err != nil {
		t.Fatal(err)
	}
	if state, _ := status.State.Value(); string(state) != stateIndeterminate || services.starts != 0 {
		t.Fatalf("state=%s starts=%d", state, services.starts)
	}
}

// mixedTerminalDiagnostics checks the Python diagnostic codes and gives the
// Go diagnostics for the history comparison.
func mixedTerminalDiagnostics(t *testing.T, owner *runtimeOwner, id string, codes []string) []portableDiagnostic {
	t.Helper()
	status, err := owner.Operation(t.Context(), startupIdentity("operator"), id)
	if err != nil {
		t.Fatal(err)
	}
	diagnostics, _ := status.Diagnostics.Value()
	out := []portableDiagnostic{}
	var got []string
	for _, item := range diagnostics {
		code, _ := item.Code.Value()
		got = append(got, code)
		var row portableDiagnostic
		if err := encodeTo(item, &row); err != nil {
			t.Fatal(err)
		}
		out = append(out, row)
	}
	if strings.Join(got, ",") != strings.Join(codes, ",") {
		t.Fatalf("diagnostics=%v want %v", got, codes)
	}
	return out
}

// test_handoff_replay_returns_the_original_without_new_backend_admission.
func TestMixedHandoffReplayReturnsTheOriginalWithoutNewBackendAdmission(t *testing.T) {
	owner, _, services := newMixedHandoffCase(t, "committed", nil)
	receipt := advanceMixedHandoff(t, owner)
	services.refuse = true
	replay := advanceMixedHandoff(t, owner)
	if !sameWire(replay.OperationId, receipt.OperationId) || services.starts != 1 || !services.fixture.ReplaySame {
		t.Fatalf("replay=%v starts=%d", replay.OperationId, services.starts)
	}
}

// test_contextual_refusal_is_audit_only_before_claim (handoff part).
func TestMixedHandoffContextualRefusalIsAuditOnlyBeforeClaim(t *testing.T) {
	calls := 0
	evaluator := mixedEvaluatorFunc(func(ctx context.Context, id string, snapshot binding.RuntimeSnapshotV1) (MixedTransitionEvaluation, error) {
		calls++
		return permitMixedTransition(ctx, id, snapshot)
	})
	owner, store, services := newMixedHandoffCase(t, "refused", evaluator)
	services.refuse = true
	before, records := store.snapshot, len(store.records)
	receipt := advanceMixedHandoff(t, owner)
	accepted, _ := receipt.Accepted.Value()
	diagnostics, _ := receipt.Diagnostics.Value()
	var codes []string
	for _, item := range diagnostics {
		code, _ := item.Code.Value()
		codes = append(codes, code)
	}
	if accepted != services.fixture.Accepted || strings.Join(codes, ",") != strings.Join(services.fixture.Diagnostics, ",") ||
		calls != 0 || services.starts != 0 || len(store.records) != records || !sameWire(store.snapshot, before) {
		t.Fatalf("accepted=%v codes=%v calls=%d starts=%d records=%d", accepted, codes, calls, services.starts, len(store.records)-records)
	}
	id, _ := receipt.OperationId.Value()
	requireMixedRefusalAudit(t, store.events, id, services.fixture.Audits)
}

// testdata/mixed-reversed-microsteps.json comes from gen/reversed.py. The
// time state is test_issue_1355._reversed_microstep_state on the portable
// handoff. The coordinator claims an ordered grant for those microsteps.
type mixedReversedCase struct {
	TimeState     json.RawMessage `json:"time_state"`
	State         string          `json:"state"`
	Calls         []string        `json:"calls"`
	Starts        int             `json:"starts"`
	Stages        []string        `json:"stages"`
	Reserved      bool            `json:"reserved"`
	Released      bool            `json:"released"`
	PhaseRevision int64           `json:"phase_revision"`
	Codes         []string        `json:"codes"`
}

// test_handoff_order_grant_rejects_reversed_microsteps.
func TestMixedHandoffOrderGrantRejectsReversedMicrosteps(t *testing.T) {
	raw, err := os.ReadFile("testdata/mixed-reversed-microsteps.json")
	if err != nil {
		t.Fatal(err)
	}
	var want mixedReversedCase
	if err = json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	owner, store, services := newMixedHandoffCase(t, "committed", nil)
	if err = setField(&store.snapshot.Snapshot.TimeModelState, want.TimeState); err != nil {
		t.Fatal(err)
	}
	var reversed map[string]any
	if err = json.Unmarshal(want.TimeState, &reversed); err != nil {
		t.Fatal(err)
	}
	services.stageEdit = func(kind string, stage map[string]any) {
		if kind != "time-grant" {
			return
		}
		clocks := requireType[map[string]any](t, reversed["clocks"])
		stage["source_coordinate"] = requireType[map[string]any](t, clocks["time.clocks.sim"])["coordinate"]
		stage["destination_coordinate"] = requireType[map[string]any](t, clocks["time.clocks.emu"])["coordinate"]
		stage["comparison"] = "ordered"
	}
	receipt := advanceMixedHandoff(t, owner)
	id, _ := receipt.OperationId.Value()
	mixedTerminalDiagnostics(t, owner, id, want.Codes)
	ledger := mixedRetainedInvocation(t, store, receipt)
	status, err := owner.Operation(t.Context(), startupIdentity("operator"), id)
	if err != nil {
		t.Fatal(err)
	}
	state, _ := status.State.Value()
	cut := mixedCompositionCut(t, owner)
	revision, _ := requireType[json.Number](t, cut["phase_revision"]).Int64()
	if string(state) != want.State || strings.Join(services.calls, ",") != strings.Join(want.Calls, ",") || services.starts != want.Starts ||
		len(ledger.MixedReports) != len(want.Stages) || ledger.Reserved != want.Reserved || (ledger.ReleaseCommitment != nil) != want.Released ||
		revision != want.PhaseRevision {
		t.Fatalf("state=%s calls=%v starts=%d stages=%d reserved=%v released=%v revision=%d", state, services.calls, services.starts,
			len(ledger.MixedReports), ledger.Reserved, ledger.ReleaseCommitment != nil, revision)
	}
}

// mixedCompositionCut gives the committed composition state of the one run.
func mixedCompositionCut(t *testing.T, owner *runtimeOwner) map[string]any {
	t.Helper()
	document, err := transportObject(committedSnapshot(t, owner))
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range requireType[map[string]any](t, document["mixed_composition_states"]) {
		return requireType[map[string]any](t, state)
	}
	t.Fatal("no committed composition state")
	return nil
}

// test_mixed_distributed_installation_refuses_without_worker_authority. A
// portable mixed invocation has no worker authority. The reference refuses an
// installation with a distributed dispatcher at configuration, before any
// bridge call. An installation without backends needs no worker authority.
func TestMixedDistributedInstallationRefusesWithoutWorkerAuthority(t *testing.T) {
	builder, _ := emptyOwner(t)
	input := mixedStagedInstallation(t, builder)
	store := &executionGenerationStore{startupStore: pendingStore(t, "running"), generation: 1}
	clear(store.records)
	services := &mixedPortableServices{fixture: readMixedPortable(t, mixedHandoffFixture, "committed"), store: store.startupStore}
	installMixedPortableServices(&input, services)
	installed, err := NewMixedRuntimeBinding(input)
	if err != nil {
		t.Fatal(err)
	}
	store.run = "run:" + requireType[*mixedRuntimeInstallation](t, installed).runID
	options := func(binding MixedRuntimeBinding) Options {
		return Options{Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock,
			Distributed: &workerDispatcher{}, Evidence: providerExecutionEvidence{}, RunScope: store.run, MixedRuntime: binding}
	}
	plane, err := New(startupWorkerTarget(t, store.startupStore), options(installed))
	var failure *fault.Error
	if plane != nil || !errors.As(err, &failure) || failure.Category() != fault.InvalidInput || failure.Code() != "runtime-mixed-worker-authority-unavailable" {
		t.Fatalf("distributed mixed installation = %v, %v; want the configuration refusal", plane, err)
	}
	if services.starts != 0 || len(services.calls) != 0 || len(store.records) != 0 {
		t.Fatalf("configuration refusal started the bridge %d times, calls %v, records %d", services.starts, services.calls, len(store.records))
	}
	input.Backends = nil
	local, err := NewMixedRuntimeBinding(input)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = admitRuntimeOptions(startupWorkerTarget(t, store.startupStore), options(local)); err != nil {
		t.Fatalf("an installation without backends refused: %v", err)
	}
}
