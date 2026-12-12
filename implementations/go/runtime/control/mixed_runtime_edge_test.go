package control

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	runtimeprofile "github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	runtimestore "github.com/OpenRAE/rae/implementations/go/runtime/store"
)

// testdata/mixed-edge.json comes from the Python portable edge of
// mixed_execution_fixtures.portable_plane(). The profile and the edge binding
// carry the Go governed test values and are sealed by Python. Each case keeps
// the outcome of one Python run. The generator is gen/edge.py in the session
// scratchpad.
const mixedEdgeFixture = "mixed-edge.json"

type mixedEdgeEvent struct {
	Kind        string   `json:"event_kind"`
	Disposition string   `json:"disposition"`
	Evidence    []string `json:"evidence_refs"`
	Loss        []string `json:"mapping_loss_refs"`
	Order       string   `json:"order_ref"`
}

type mixedEdgeCase struct {
	Accepted     bool             `json:"accepted"`
	ReceiptCodes []string         `json:"receipt_codes"`
	Calls        []string         `json:"calls"`
	Starts       int              `json:"starts"`
	Admissions   map[string]int   `json:"admissions"`
	State        string           `json:"state"`
	Codes        []string         `json:"codes"`
	Reserved     bool             `json:"reserved"`
	Released     bool             `json:"released"`
	PostTime     bool             `json:"post_time"`
	Stages       []string         `json:"stages"`
	Behavior     bool             `json:"behavior"`
	Events       []mixedEdgeEvent `json:"events"`
	Audits       []struct {
		Action  string         `json:"action"`
		Allowed bool           `json:"allowed"`
		Reason  string         `json:"reason"`
		Details map[string]any `json:"details"`
	} `json:"audits"`
	ReplaySame   bool `json:"replay_same"`
	ReplayStarts int  `json:"replay_starts"`
	// Affine mapping cases.
	GrantTicks      []int64 `json:"grant_ticks"`
	GrantComparison string  `json:"grant_comparison"`
	// Blocked bridge case.
	AliveAfterControls bool     `json:"alive_after_controls"`
	Cancels            int      `json:"cancels"`
	ControlAction      string   `json:"control_action"`
	ControlID          string   `json:"control_id"`
	Controls           []string `json:"controls"`
	ControlResponses   []string `json:"control_responses"`
	Returned           bool     `json:"returned"`
	Status             string   `json:"status"`
	// Reopen cases.
	RestoredEqual bool `json:"restored_equal"`
	ReopenStarts  int  `json:"reopen_starts"`
}

type mixedEdgeReference struct {
	ReversedTime     json.RawMessage `json:"reversed_time_state"`
	Binding          map[string]any  `json:"binding"`
	Capabilities     json.RawMessage `json:"capabilities"`
	CapabilityDigest string          `json:"capability_digest"`
	Context          struct {
		Models map[string]map[string]any `json:"time_models"`
	} `json:"context"`
	Cases map[string]mixedEdgeCase `json:"cases"`
	// Affine is the nonidentity affine time model on the Go-valued binding
	// and its initial time state for each destination tick.
	Affine struct {
		Models  map[string]json.RawMessage `json:"time_models"`
		Digests map[string]string          `json:"time_model_digests"`
		States  map[string]json.RawMessage `json:"time_states"`
	} `json:"affine"`
}

func readMixedEdge(t *testing.T) mixedEdgeReference {
	t.Helper()
	var ref mixedEdgeReference
	if err := json.Unmarshal(readTestdata(t, mixedEdgeFixture), &ref); err != nil {
		t.Fatal(err)
	}
	return ref
}

// mixedEdgeServices ports the Python Bridge, Coordinator, Reader and
// Evidence fakes. Each stage derives from the installed binding.
type mixedEdgeServices struct {
	backend.OperationProvider

	mutex           sync.Mutex
	ref             mixedEdgeReference
	declared        binding.MixedBackendExecutionBindingV1
	subject         map[string]any
	store           provider.AtomicStore
	emu             backend.ParticipantRuntime
	action          runtimecontract.ParticipantActionRequest
	calls           []string
	starts, cancels int
	sequence        int
	request         binding.BackendOperationRequestV1
	requests        []binding.BackendOperationRequestV1
	result          runtimecontract.ApplyResult
	status          string
	refuse          bool
	missingDelivery bool
	coordinatorFail bool
	foreignDelivery bool
	// claimOrdered makes the coordinator claim an ordered grant for any
	// coordinates, as the Python reversed-microstep coordinator does.
	claimOrdered bool
	// timeState replaces the initial reference time state.
	timeState json.RawMessage
	// affine installs the affine time model and the time state with this
	// destination tick.
	affine          string
	stopped         chan struct{}
	started         chan struct{}
	release         chan struct{}
	afterStart      func(*mixedEdgeServices)
	observe         func(*mixedEdgeServices, binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error)
	stageReports    func(*mixedEdgeServices, binding.BackendOperationControlV1) ([]binding.MixedBackendStageReportV1, error)
	readObservation func(*mixedEdgeServices) error
}

func (s *mixedEdgeServices) pin(field string) map[string]any {
	if field == "coordinator" {
		return asObject(asObject(s.subject["time"])["coordinator"])
	}
	return asObject(s.subject[field])
}

func (s *mixedEdgeServices) call(name string) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.calls = append(s.calls, name)
}

func (s *mixedEdgeServices) respond(request binding.BackendOperationRequestV1, message map[string]any) (binding.BackendOperationResponseV1, error) {
	s.mutex.Lock()
	s.sequence++
	sequence := s.sequence
	s.mutex.Unlock()
	return makeProviderResponse(request, sequence, message)
}

func mixedEdgeReport(request binding.BackendOperationRequestV1, sequence int, stage map[string]any) (binding.MixedBackendStageReportV1, error) {
	bound, _ := request.Binding.Value()
	digest, err := supervisionRequestDigest(request)
	var report binding.MixedBackendStageReportV1
	if err == nil {
		err = encodeTo(map[string]any{"schema_version": "mixed-backend-stage-report/v1", "binding": bound, "request_digest": digest,
			"sequence": sequence, "stage": stage}, &report)
	}
	return report, err
}

func (s *mixedEdgeServices) ExecutionBinding(context.Context) (binding.MixedBackendExecutionBindingV1, error) {
	return s.declared, nil
}

func (s *mixedEdgeServices) OperationCapabilities(context.Context) (binding.BackendOperationCapabilitiesV1, error) {
	var caps binding.BackendOperationCapabilitiesV1
	return caps, json.Unmarshal(s.ref.Capabilities, &caps)
}

func (s *mixedEdgeServices) CheckOperation(_ context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	message := map[string]any{"kind": "admission", "disposition": "willing", "reason": nil, "capability_digest": s.ref.CapabilityDigest}
	if s.refuse {
		message["disposition"], message["reason"] = "refused", "context-refused"
	}
	return s.respond(request, message)
}

func (s *mixedEdgeServices) StartOperation(ctx context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	if s.stopped != nil {
		defer close(s.stopped)
	}
	s.mutex.Lock()
	s.request = request
	s.requests = append(s.requests, request)
	s.starts++
	s.mutex.Unlock()
	if s.started != nil {
		close(s.started)
		<-s.release
		// As the Python fixture, the released bridge ignores the
		// cancellation and runs its native effect late; the runtime must
		// not observe or complete it.
		ctx = context.WithoutCancel(ctx)
	}
	s.call("bridge")
	bound, _ := request.Binding.Value()
	id, _ := bound.OperationId.Value()
	records, err := s.store.LoadRecords(ctx)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	retained := provider.OperationData(records[id]).Invocation
	if retained == nil || !retained.Consumed || !sameWire(retained.Request, request) || len(retained.MixedReports) == 0 ||
		mixedStage(retained.MixedReports[0])["comparison"] != "ordered" {
		return binding.BackendOperationResponseV1{}, errors.New("bridge started without its retained ordered grant")
	}
	predecessor, err := s.store.LoadSnapshot(ctx)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	if s.status == stateFailed {
		s.result = runtimecontract.ApplyResult{Snapshot: predecessor}
	} else if s.result, err = s.emu.AdmitAction(ctx, s.action, predecessor); err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	if s.afterStart != nil {
		s.afterStart(s)
	}
	return s.respond(request, map[string]any{"kind": "acknowledgement", "disposition": "accepted"})
}

func (s *mixedEdgeServices) outcome() (binding.BackendOperationResponseV1, error) {
	document, err := transportObject(s.result.Snapshot)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	digest, err := commitmentOf(document)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	partial := s.status == "partial"
	unknown := partial || s.missingDelivery
	failed := s.status == stateFailed
	reference := map[string]any{"contract_id": "runtime-snapshot-v1", "artifact_id": "native-result", "digest": digest}
	proposed, satisfaction := stateSucceeded, "satisfied"
	switch {
	case unknown:
		proposed, satisfaction = stateIndeterminate, "unknown"
	case failed:
		proposed, satisfaction = stateFailed, "unsatisfied"
	}
	effects := map[string]any{"effect": "absent", "cessation_established": !partial, "residual_scope": []any{}, "residual_state": nil,
		"evidence_refs": []any{map[string]any{"contract_id": "runtime-snapshot-v1", "artifact_id": "effects", "digest": digest}}}
	var result any = reference
	if partial {
		result = nil
		effects["effect"], effects["residual_scope"], effects["residual_state"] = "partial", []any{s.subject["destination_action_address"]}, reference
	}
	return s.respond(s.request, map[string]any{"kind": "outcome", "proposed_state": proposed, "satisfaction": satisfaction,
		"release_gates_satisfied": !unknown && !failed, "cancellation_established": false, "result": result, "effects": effects})
}

func (s *mixedEdgeServices) ObserveOperation(_ context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	if s.observe != nil {
		return s.observe(s, control)
	}
	return s.outcome()
}

func (s *mixedEdgeServices) CancelOperation(_ context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	s.mutex.Lock()
	s.cancels++
	s.mutex.Unlock()
	id, _ := control.ControlId.Value()
	// The message of Python Provider.cancel_operation.
	commitment, err := commitmentOf(control)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	return s.respond(s.request, map[string]any{"kind": "control", "control_id": id, "control_digest": commitment, "disposition": "accepted"})
}

func (s *mixedEdgeServices) executionStage() map[string]any {
	stage := map[string]any{"stage": "execution", "producer": s.pin("bridge"), "source_action_address": s.subject["source_action_address"],
		"destination_action_address": s.subject["destination_action_address"], "status": s.status, "evidence_refs": []any{"evidence:execution"},
		"mapping_loss_refs": []any{asObject(s.subject["mapping_loss"])["limitation_ref"]}, "cessation_evidence_refs": []any{}}
	if s.status == stateFailed {
		stage["cessation_evidence_refs"] = []any{"evidence:cessation"}
	}
	return stage
}

func (s *mixedEdgeServices) StageReports(_ context.Context, control binding.BackendOperationControlV1) ([]binding.MixedBackendStageReportV1, error) {
	s.call("execution-readback")
	if s.stageReports != nil {
		return s.stageReports(s, control)
	}
	report, err := mixedEdgeReport(s.request, 2, s.executionStage())
	return []binding.MixedBackendStageReportV1{report}, err
}

type mixedEdgeCoordinator struct{ *mixedEdgeServices }

// Grant orders the source coordinate through the declared mapping, as the
// Python Coordinator does.
func (c mixedEdgeCoordinator) Grant(_ context.Context, request binding.BackendOperationRequestV1, state binding.TimeRuntimeStateV1) (binding.MixedBackendStageReportV1, error) {
	c.call("coordinate")
	if c.coordinatorFail {
		return binding.MixedBackendStageReportV1{}, errors.New("private coordinator failure")
	}
	timeBinding := asObject(c.subject["time"])
	document, err := transportObject(state)
	if err != nil {
		return binding.MixedBackendStageReportV1{}, err
	}
	clocks := asObject(document["clocks"])
	coordinate := func(address any) map[string]any {
		return asObject(asObject(clocks[textOf(address)])["coordinate"])
	}
	source, destination := coordinate(timeBinding["source_clock_address"]), coordinate(timeBinding["destination_clock_address"])
	number := func(value any) int64 {
		text, _ := value.(json.Number)
		out, _ := text.Int64()
		return out
	}
	var mapping map[string]any
	for _, model := range c.ref.Context.Models {
		mapping = asObject(asObject(model["mappings"])[textOf(timeBinding["mapping_ref"])])
	}
	scale := asObject(mapping["scale"])
	numerator, denominator := number(json.Number(jsonText(scale["numerator"]))), number(json.Number(jsonText(scale["denominator"])))
	offset := number(json.Number(jsonText(mapping["offset_ticks"])))
	// mapped = tick * numerator / denominator + offset, compared exactly.
	left := number(source["tick"])*numerator + offset*denominator
	right := number(destination["tick"]) * denominator
	ordered := source["segment"] == destination["segment"] && (left < right || left == right && number(source["microstep"]) <= number(destination["microstep"]))
	comparison := "incomparable"
	if ordered || c.claimOrdered {
		comparison = "ordered"
	}
	return mixedEdgeReport(request, 1, map[string]any{"stage": "time-grant", "producer": c.pin("coordinator"), "mapping_ref": timeBinding["mapping_ref"],
		"ordering_basis": timeBinding["ordering_basis"], "order_ref": "order:portable", "comparison": comparison,
		"source_coordinate": source, "destination_coordinate": destination, "mapping_evidence_refs": []any{"evidence:mapping"},
		"timing_evidence_refs": c.subject["required_evidence_refs"]})
}

func jsonText(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(raw)
}

type mixedEdgeReader struct {
	*mixedEdgeServices

	kind string
}

func (r mixedEdgeReader) ReadStage(context.Context, binding.BackendOperationControlV1) (binding.MixedBackendStageReportV1, error) {
	// A replaced Python reader records no call of the original reader.
	if r.kind != "delivery" && r.readObservation != nil {
		if err := r.readObservation(r.mixedEdgeServices); err != nil {
			return binding.MixedBackendStageReportV1{}, err
		}
	}
	r.call(r.kind)
	if r.kind == "delivery" {
		if r.missingDelivery {
			return binding.MixedBackendStageReportV1{}, errors.New("destination receipt unavailable")
		}
		stage := map[string]any{"stage": "delivery", "producer": r.pin("delivery_reader"), "destination_component_id": r.subject["owner_component_id"],
			"receipt_ref": "receipt:destination", "evidence_refs": []any{"evidence:delivery"}}
		if r.foreignDelivery {
			stage["producer"] = r.pin("bridge")
		}
		return mixedEdgeReport(r.request, 3, stage)
	}
	return mixedEdgeReport(r.request, 4, map[string]any{"stage": "observation", "producer": r.pin("observation_reader"),
		"participant_address": r.subject["participant_address"], "audience_scope_ref": r.subject["audience_scope_ref"],
		"observation_ref": "observation:participant", "evidence_refs": []any{"evidence:observation"}})
}

type mixedEdgeTime struct{ backend.TimeRuntime }

// State reads the committed time cut.
func (mixedEdgeTime) State(_ context.Context, snapshot binding.RuntimeSnapshotV1) (binding.TimeRuntimeStateV1, error) {
	raw, _ := snapshot.TimeModelState.Value()
	var state binding.TimeRuntimeStateV1
	return state, json.Unmarshal(raw, &state)
}

type mixedEdgeEvidence struct{ services *mixedEdgeServices }

func (e mixedEdgeEvidence) ValidateEffects(_ context.Context, request binding.BackendOperationRequestV1, response binding.BackendOperationResponseV1) (bool, error) {
	// Effects bind to the exact request, which this bridge started once.
	requestBinding, _ := request.Binding.Value()
	responseBinding, _ := response.Binding.Value()
	left, leftErr := transportObject(requestBinding)
	right, rightErr := transportObject(responseBinding)
	count := 0
	for _, started := range e.services.requests {
		if sameWire(started, request) {
			count++
		}
	}
	return leftErr == nil && rightErr == nil && sameWire(left, right) && count == 1, nil
}

func (e mixedEdgeEvidence) ResolveResult(context.Context, binding.BackendOperationRequestV1, binding.BackendOperationResponseV1,
	binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return e.services.result, nil
}

type mixedEdgeHarness struct {
	owner     *runtimeOwner
	store     provider.AtomicStore
	services  *mixedEdgeServices
	identity  Identity
	action    Request
	sim, emu  *governedTestBackend
	runID     string
	installed MixedRuntimeBinding
}

// newMixedEdgeCase installs the Python edge profile with the portable edge
// services. The owner runs in the run scope of the mixed binding and resolves
// a permitted final-sink decision, as the Python plane does.
func newMixedEdgeCase(t *testing.T, configure ...func(*mixedEdgeServices, *MixedRuntimeInstallation)) mixedEdgeHarness {
	t.Helper()
	return newMixedEdgeCaseOn(t, runtimestore.NewMemory(), nil, configure...)
}

// newMixedEdgeCaseOn installs the edge case on a store. A durable store
// needs its owner lease.
func newMixedEdgeCaseOn(t *testing.T, store provider.AtomicStore, lease provider.OwnerLease,
	configure ...func(*mixedEdgeServices, *MixedRuntimeInstallation)) mixedEdgeHarness {
	t.Helper()
	ref := readMixedEdge(t)
	builder, _ := emptyOwner(t)
	input, activation := mixedRuntimeFixtureAt(t, builder, mixedEdgeFixture)
	input.Transitions = map[string]MixedTransitionEvaluator{}
	profile, err := transportObject(json.RawMessage(input.Profile.JSON()))
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range requireType[map[string]any](t, profile["transitions"]) {
		input.Transitions[requireType[string](t, requireType[map[string]any](t, value)["evaluator_ref"])] = mixedEvaluatorFunc(permitMixedTransition)
	}
	services := &mixedEdgeServices{ref: ref, store: store, status: stateSucceeded}
	if err = encodeTo(ref.Binding, &services.declared); err != nil {
		t.Fatal(err)
	}
	services.subject = requireType[map[string]any](t, ref.Binding["subject"])
	pin := func(field string) MixedServiceIdentity {
		fields := services.pin(field)
		return MixedServiceIdentity{requireType[string](t, fields["service_ref"]), requireType[string](t, fields["version"]), requireType[string](t, fields["digest"])}
	}
	bridge, coordinator, delivery, observation := pin("bridge"), pin("coordinator"), pin("delivery_reader"), pin("observation_reader")
	input.Backends = map[string]MixedBackendInstallation{requireType[string](t, ref.Binding["binding_id"]): {
		Binding: services.declared,
		Services: map[string]MixedBackendService{
			bridge.Reference:      {Identity: bridge, DeclaredContracts: mixedServiceContracts(), Bridge: services},
			coordinator.Reference: {Identity: coordinator, DeclaredContracts: mixedServiceContracts(), Coordinator: mixedEdgeCoordinator{services}},
			delivery.Reference:    {Identity: delivery, DeclaredContracts: mixedServiceContracts(), Reader: mixedEdgeReader{services, "delivery"}},
			observation.Reference: {Identity: observation, DeclaredContracts: mixedServiceContracts(), Reader: mixedEdgeReader{services, "observation"}},
		},
		Time: mixedEdgeTime{}, Evidence: mixedEdgeEvidence{services},
	}}
	for _, setup := range configure {
		setup(services, &input)
	}
	if services.affine != "" {
		installMixedEdgeAffine(t, builder, services, &input)
	}
	installed, err := NewMixedRuntimeBinding(input)
	if err != nil {
		t.Fatal(err)
	}
	mixed := requireType[*mixedRuntimeInstallation](t, installed)
	out := mixedEdgeHarness{store: store, services: services, runID: mixed.runID, installed: installed}
	out.owner = governedProductionTestOwner(t, func(options *Options) {
		options.Store, options.MixedRuntime, options.RunScope = store, installed, "run:"+mixed.runID
		if lease != nil {
			options.Profile, options.Lease = runtimeprofile.P1, lease
		}
	})
	// The Python plane starts from the initialized reference time state.
	if services.timeState != nil {
		if err = setField(&activation.Before.TimeModelState, services.timeState); err != nil {
			t.Fatal(err)
		}
	}
	initial, err := store.LoadSnapshotState(t.Context())
	if err == nil {
		_, err = store.SaveSnapshot(t.Context(), activation.Before, initial.Revision)
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(input.Backends) > 0 && out.owner.generation < 1 {
		t.Fatalf("startup admitted execution generation %d for the mixed bridge", out.owner.generation)
	}
	identity, action, _, _ := prepareGovernedTestAction(t, out.owner, "", func(owner *runtimeOwner, component *governedTestBackend) {
		owner.target.components.Participant = nil
		out.sim = &governedTestBackend{ParticipantRuntime: component.ParticipantRuntime, store: store}
		out.emu = &governedTestBackend{ParticipantRuntime: component.ParticipantRuntime, store: store}
		owner.mixedRuntime.components["sim"].components.Participant = out.sim
		owner.mixedRuntime.components["emu"].components.Participant = out.emu
		applyMixed(t, owner, MixedRuntimeRequest{Action: "activate", IdempotencyKey: "initial-phase"})
	})
	out.identity, out.action = identity, action
	out.owner.flow, out.owner.requireFlow = &controlIngressFlowResolver{owner: out.owner, template: controlIngressFlowTemplate(t)}, true
	services.emu, services.action = out.emu, governedActionFixture(t, out.owner.validator)
	return out
}

func (h mixedEdgeHarness) submit(t *testing.T) binding.OperationReceiptV1 {
	t.Helper()
	receipt, err := h.owner.Submit(t.Context(), h.identity, h.action)
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

// edgeEvents gives the composition events after the first from events.
func (h mixedEdgeHarness) edgeEvents(t *testing.T, from int) []mixedEdgeEvent {
	t.Helper()
	var out []mixedEdgeEvent
	for _, row := range mixedEvents(t, h.owner)[from:] {
		var event mixedEdgeEvent
		if err := encodeTo(row, &event); err != nil {
			t.Fatal(err)
		}
		out = append(out, event)
	}
	return out
}

// installMixedEdgeAffine installs the affine time model of the reference in
// the binding context and in the coordinator, and the initial time state of
// the destination tick, as the Python portable_configuration does.
func installMixedEdgeAffine(t *testing.T, builder *runtimeOwner, services *mixedEdgeServices, input *MixedRuntimeInstallation) {
	t.Helper()
	fixture, ok := input.Context.(*mixedRuntimeFixtureContext)
	if !ok {
		t.Fatal("the edge case has no fixture context")
	}
	affine := services.ref.Affine
	for key, body := range affine.Models {
		value, err := builder.validator.Validate("time-model-v1", body, snapshotLimits(), nil)
		if err != nil {
			t.Fatalf("affine time declaration: %v", err)
		}
		var model map[string]any
		if err = json.Unmarshal(body, &model); err != nil {
			t.Fatal(err)
		}
		fixture.snapshot.TimeModels[key], services.ref.Context.Models[key] = value, model
	}
	fixture.snapshot.TimeModelDigests = affine.Digests
	services.timeState = affine.States[services.affine]
	if services.timeState == nil {
		t.Fatalf("no affine time state for destination %s", services.affine)
	}
}

// reopen opens a new owner over a reopened durable store with the same
// installed binding, policy and flow, as the Python reopened plane does.
func (h mixedEdgeHarness) reopen(t *testing.T, store provider.AtomicStore, lease provider.OwnerLease) mixedEdgeHarness {
	t.Helper()
	out := h
	out.store = store
	flow := &controlIngressFlowResolver{template: controlIngressFlowTemplate(t)}
	out.owner = governedProductionTestOwner(t, func(options *Options) {
		options.Store, options.Lease, options.Profile, options.MixedRuntime, options.RunScope = store, lease, runtimeprofile.P1, h.installed, "run:"+h.runID
		// Startup recovery of a ledger with crossing history needs the
		// crossing and flow sink resolvers.
		options.CrossingPolicy, options.FlowSink = h.owner.crossing, flow
	})
	flow.owner = out.owner
	out.owner.participantModel, out.owner.target.manifest = h.owner.participantModel, h.owner.target.manifest
	out.owner.requireFlow = true
	h.services.mutex.Lock()
	h.services.store = store
	h.services.mutex.Unlock()
	return out
}

// openMixedEdgeLedger opens the durable SQLite ledger in a directory with its
// owner lease. It is the Go form of the Python LocalControlPlaneStore.
//
//nolint:ireturn // The store and the lease are provider contracts.
func openMixedEdgeLedger(t *testing.T, directory string) (provider.AtomicStore, provider.OwnerLease) {
	t.Helper()
	ledger, err := runtimestore.NewSQLite(directory)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := ledger.Acquire(t.Context(), "target:stub")
	if err != nil {
		t.Fatal(errors.Join(err, ledger.Close()))
	}
	return ledger, lease
}

// requireMixedEdge compares one Go edge action with its Python reference and
// gives the operation identifier.
func requireMixedEdge(t *testing.T, h mixedEdgeHarness, want mixedEdgeCase) string {
	t.Helper()
	before := len(mixedEvents(t, h.owner))
	receipt := h.submit(t)
	accepted, _ := receipt.Accepted.Value()
	if accepted != want.Accepted {
		t.Fatalf("accepted=%v want %v", accepted, want.Accepted)
	}
	s := h.services
	if !slices.Equal(s.calls, want.Calls) || s.starts != want.Starts || h.sim.calls != want.Admissions["sim"] || h.emu.calls != want.Admissions["emu"] {
		t.Fatalf("calls=%v starts=%d sim=%d emu=%d", s.calls, s.starts, h.sim.calls, h.emu.calls)
	}
	id, _ := receipt.OperationId.Value()
	if !want.Accepted {
		return id
	}
	requireMixedEdgeLedger(t, h, id, want)
	requireMixedEdgeEvents(t, h.edgeEvents(t, before), want.Events)
	replay := h.submit(t)
	replayed, _ := replay.OperationId.Value()
	if (replayed == id) != want.ReplaySame || s.starts != want.ReplayStarts {
		t.Fatalf("replay=%s starts=%d", replayed, s.starts)
	}
	return id
}

// mixedEdgeRecords loads the retained operation records.
func mixedEdgeRecords(t *testing.T, h mixedEdgeHarness) map[string]provider.OperationRecord {
	t.Helper()
	records, err := h.store.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return records
}

// requireMixedEdgeLedger compares the retained operation, its invocation
// ledger and the published participant behavior with the reference.
func requireMixedEdgeLedger(t *testing.T, h mixedEdgeHarness, id string, want mixedEdgeCase) {
	t.Helper()
	data := provider.OperationData(mixedEdgeRecords(t, h)[id])
	state, _ := data.Status.State.Value()
	var codes []string
	diagnostics, _ := data.Status.Diagnostics.Value()
	for _, item := range diagnostics {
		code, _ := item.Code.Value()
		codes = append(codes, code)
	}
	ledger := data.Invocation
	var stages []string
	for _, report := range ledger.MixedReports {
		stages = append(stages, requireType[string](t, mixedStage(report)["stage"]))
	}
	if string(state) != want.State || strings.Join(codes, ",") != strings.Join(want.Codes, ",") || ledger.Reserved != want.Reserved ||
		(ledger.ReleaseCommitment != nil) != want.Released || (ledger.MixedPostTime != nil) != want.PostTime ||
		strings.Join(stages, ",") != strings.Join(want.Stages, ",") {
		t.Fatalf("state=%s codes=%v reserved=%v released=%v post=%v stages=%v", state, codes, ledger.Reserved,
			ledger.ReleaseCommitment != nil, ledger.MixedPostTime != nil, stages)
	}
	behavior, _ := committedSnapshot(t, h.owner).ParticipantBehaviorHistory.Value()
	if (len(behavior[governedTestParticipant]) > 0) != want.Behavior {
		t.Fatalf("participant behavior published=%v", len(behavior[governedTestParticipant]) > 0)
	}
}

// requireMixedEdgeEvents compares the decision, attempt, result and stage
// events. A Go decision event uses the Go governed policy order.
func requireMixedEdgeEvents(t *testing.T, got, want []mixedEdgeEvent) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("events=%+v want %+v", got, want)
	}
	for index, event := range want {
		actual := got[index]
		if event.Order == "order:portable" != (actual.Order == "order:portable") || actual.Kind != event.Kind || actual.Disposition != event.Disposition ||
			!slices.Equal(actual.Loss, event.Loss) || event.Kind != "decision" && event.Kind != "attempt" && !slices.Equal(actual.Evidence, event.Evidence) {
			t.Fatalf("event %d=%+v want %+v", index, actual, event)
		}
	}
}

// test_portable_services_drive_the_shared_runtime.
func TestMixedPortableServicesDriveTheSharedRuntime(t *testing.T) {
	ref := readMixedEdge(t)
	for _, name := range []string{"succeeded", "partial", "missing-delivery", "time"} {
		t.Run(name, func(t *testing.T) {
			h := newMixedEdgeCase(t, func(s *mixedEdgeServices, _ *MixedRuntimeInstallation) {
				switch name {
				case "partial":
					s.status = "partial"
				case "missing-delivery":
					s.missingDelivery = true
				case "time":
					s.coordinatorFail = true
				}
			})
			requireMixedEdge(t, h, ref.Cases[name])
		})
	}
}

// test_contextual_refusal_is_audit_only_before_claim (edge form). The
// refusal grants no claim and starts no effect. The audit names the
// participant-crossing operation kind of governed action ingress.
func TestMixedEdgeContextualRefusalIsAuditOnlyBeforeClaim(t *testing.T) {
	want := readMixedEdge(t).Cases["refused"]
	h := newMixedEdgeCase(t, func(s *mixedEdgeServices, _ *MixedRuntimeInstallation) { s.refuse = true })
	records, err := h.store.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	audits, err := h.store.ReadAudit(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	before := committedSnapshot(t, h.owner)
	var ids []string
	for attempt := range 2 {
		ids = append(ids, requireRefusedReceipt(t, h, attempt, want))
	}
	// The refused receipt is not stored, so a retry is not a replay.
	if (ids[0] == ids[1]) != want.ReplaySame {
		t.Fatalf("retry receipt ids %v", ids)
	}
	s := h.services
	if len(s.calls) != len(want.Calls) || s.starts != want.ReplayStarts || h.sim.calls != want.Admissions["sim"] || h.emu.calls != want.Admissions["emu"] {
		t.Fatalf("calls=%v starts=%d sim=%d emu=%d", s.calls, s.starts, h.sim.calls, h.emu.calls)
	}
	after, err := h.store.LoadRecords(t.Context())
	if err != nil || len(after) != len(records) || !sameWire(committedSnapshot(t, h.owner), before) {
		t.Fatalf("the refusal claimed an operation or changed the snapshot: %d -> %d %v", len(records), len(after), err)
	}
	requireTwoRefusalAudits(t, h, len(audits), want)
}

func requireRefusedReceipt(t *testing.T, h mixedEdgeHarness, attempt int, want mixedEdgeCase) string {
	t.Helper()
	receipt := h.submit(t)
	id, _ := receipt.OperationId.Value()
	accepted, _ := receipt.Accepted.Value()
	var codes []string
	diagnostics, _ := receipt.Diagnostics.Value()
	for _, item := range diagnostics {
		code, _ := item.Code.Value()
		codes = append(codes, code)
	}
	context, _ := receipt.Context.Value()
	kind, _ := context.OperationKind.Value()
	if accepted != want.Accepted || !slices.Equal(codes, want.ReceiptCodes) || string(kind) != participantCrossingKind {
		t.Fatalf("attempt %d: accepted=%v codes=%v kind=%s", attempt, accepted, codes, kind)
	}
	return id
}

// requireTwoRefusalAudits requires each refused submission to append one
// refusal audit and no other record.
func requireTwoRefusalAudits(t *testing.T, h mixedEdgeHarness, prior int, want mixedEdgeCase) {
	t.Helper()
	events, err := h.store.ReadAudit(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var refusals []string
	for _, event := range events[prior:] {
		refusals = append(refusals, event.Action+":"+event.Reason)
		if event.Allowed {
			t.Fatalf("refusal audit allowed: %+v", event)
		}
	}
	reference := want.Audits[0]
	wantAudit := reference.Action + ":" + reference.Reason
	if !slices.Equal(refusals, []string{wantAudit, wantAudit}) {
		t.Fatalf("refusal audits=%v want two of %s", refusals, wantAudit)
	}
}

// test_optional_observation_timeout_preserves_verified_success_and_no_observation.
// The observation budget bounds each observation-lane call. Only the optional
// observation reader overruns it. The verified delivery stays. As in the
// reference, the budget leaves headroom for the healthy observation-lane calls
// (time readback, effect validation, stage reads, native result boundary); the
// race detector slows those calls, so the Go budget is larger than 1s.
func TestMixedOptionalObservationTimeoutPreservesVerifiedSuccess(t *testing.T) {
	const observation = 5 * time.Second
	release := make(chan struct{})
	h := newMixedEdgeCase(t, func(s *mixedEdgeServices, _ *MixedRuntimeInstallation) {
		s.readObservation = func(*mixedEdgeServices) error {
			select {
			case <-release:
			case <-time.After(4 * observation):
			}
			return nil
		}
	})
	defer close(release)
	h.owner.supervision.Observation, h.owner.supervision.Execution = observation, 10*observation
	requireMixedEdge(t, h, readMixedEdge(t).Cases["observation-timeout"])
}

// test_edge_order_grant_rejects_reversed_microsteps (portable edge form). The
// coordinator claims an ordered grant for reversed microsteps. The runtime
// refuses the grant before the bridge or any provider call.
func TestMixedEdgeOrderGrantRejectsReversedMicrosteps(t *testing.T) {
	ref := readMixedEdge(t)
	h := newMixedEdgeCase(t, func(s *mixedEdgeServices, _ *MixedRuntimeInstallation) {
		s.claimOrdered, s.timeState = true, ref.ReversedTime
	})
	requireMixedEdge(t, h, ref.Cases["reversed-microsteps"])
}

// test_invalid_native_result_cannot_publish_delivery_or_observation. The
// bridge changes the native result after it starts. The runtime retains every
// stage report but publishes no delivery or observation event and no state.
func TestMixedInvalidNativeResultCannotPublishDeliveryOrObservation(t *testing.T) {
	h := newMixedEdgeCase(t, func(s *mixedEdgeServices, _ *MixedRuntimeInstallation) {
		s.afterStart = func(s *mixedEdgeServices) {
			if err := setField(&s.result.Snapshot.EvaluationResults, map[string]any{"evaluation.foreign": map[string]any{"success": true}}); err != nil {
				t.Error(err)
			}
		}
	})
	requireMixedEdge(t, h, readMixedEdge(t).Cases["corrupt"])
}

// test_foreign_producer_keeps_prior_execution_without_inventing_delivery.
func TestMixedForeignProducerKeepsPriorExecutionWithoutInventingDelivery(t *testing.T) {
	h := newMixedEdgeCase(t, func(s *mixedEdgeServices, _ *MixedRuntimeInstallation) { s.foreignDelivery = true })
	requireMixedEdge(t, h, readMixedEdge(t).Cases["foreign"])
}

// test_shared_provider_progress_does_not_settle_the_mixed_operation_early.
// The first observation reports progress. The runtime observes again.
func TestMixedSharedProviderProgressDoesNotSettleTheMixedOperationEarly(t *testing.T) {
	observations := 0
	h := newMixedEdgeCase(t, func(s *mixedEdgeServices, _ *MixedRuntimeInstallation) {
		s.observe = func(s *mixedEdgeServices, _ binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
			s.mutex.Lock()
			observations++
			first := observations == 1
			s.mutex.Unlock()
			if first {
				return s.respond(s.request, map[string]any{"kind": "progress", "phase": "executing"})
			}
			return s.outcome()
		}
	})
	requireMixedEdge(t, h, readMixedEdge(t).Cases["progress"])
	if observations != 2 {
		t.Fatalf("observations=%d want 2", observations)
	}
}

// test_unavailable_optional_observation_does_not_erase_confirmed_delivery.
func TestMixedUnavailableOptionalObservationDoesNotEraseConfirmedDelivery(t *testing.T) {
	h := newMixedEdgeCase(t, func(s *mixedEdgeServices, _ *MixedRuntimeInstallation) {
		s.readObservation = func(*mixedEdgeServices) error { return errors.New("private reader unavailable") }
	})
	requireMixedEdge(t, h, readMixedEdge(t).Cases["unavailable"])
}

// test_known_execution_failure_needs_no_delivery_or_observation.
func TestMixedKnownExecutionFailureNeedsNoDeliveryOrObservation(t *testing.T) {
	h := newMixedEdgeCase(t, func(s *mixedEdgeServices, _ *MixedRuntimeInstallation) { s.status = stateFailed })
	requireMixedEdge(t, h, readMixedEdge(t).Cases["failed"])
}

// test_stage_retransmission_is_idempotent_and_changed_duplicates_are_refused.
// The bridge reports its execution stage twice. An equal duplicate is
// idempotent. A changed duplicate makes the operation indeterminate.
func TestMixedStageRetransmissionIsIdempotentAndChangedDuplicatesAreRefused(t *testing.T) {
	ref := readMixedEdge(t)
	for name, changed := range map[string]bool{"retransmit": false, "retransmit-changed": true} {
		t.Run(name, func(t *testing.T) {
			h := newMixedEdgeCase(t, func(s *mixedEdgeServices, _ *MixedRuntimeInstallation) {
				s.stageReports = func(s *mixedEdgeServices, _ binding.BackendOperationControlV1) ([]binding.MixedBackendStageReportV1, error) {
					return duplicatedExecutionReports(s, changed)
				}
			})
			requireMixedEdge(t, h, ref.Cases[name])
			requireOneExecutionReport(t, h)
		})
	}
}

// duplicatedExecutionReports sends the execution report twice. A changed
// duplicate carries other evidence.
func duplicatedExecutionReports(s *mixedEdgeServices, changed bool) ([]binding.MixedBackendStageReportV1, error) {
	stage := s.executionStage()
	report, err := mixedEdgeReport(s.request, 2, stage)
	if err != nil {
		return nil, err
	}
	duplicate := report
	if changed {
		stage["evidence_refs"] = []any{"evidence:changed"}
		if duplicate, err = mixedEdgeReport(s.request, 2, stage); err != nil {
			return nil, err
		}
	}
	return []binding.MixedBackendStageReportV1{report, duplicate}, nil
}

func requireOneExecutionReport(t *testing.T, h mixedEdgeHarness) {
	t.Helper()
	records, err := h.store.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records {
		ledger := provider.OperationData(record).Invocation
		if ledger == nil {
			continue
		}
		executions := 0
		for _, report := range ledger.MixedReports {
			if mixedStage(report)["stage"] == "execution" {
				executions++
			}
		}
		if len(ledger.MixedReports) != 0 && executions != 1 {
			t.Fatalf("retained execution reports=%d want 1", executions)
		}
	}
}

// test_native_artifact_digest_is_verified_before_publishing_its_state. The
// outcome names a native result digest that differs from the result.
func TestMixedNativeArtifactDigestIsVerifiedBeforePublishingItsState(t *testing.T) {
	h := newMixedEdgeCase(t, func(s *mixedEdgeServices, _ *MixedRuntimeInstallation) {
		s.observe = func(s *mixedEdgeServices, _ binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
			response, err := s.outcome()
			if err != nil {
				return response, err
			}
			document, err := transportObject(response)
			if err != nil {
				return response, err
			}
			requireType[map[string]any](t, requireType[map[string]any](t, document["message"])["result"])["digest"] = "sha256:" + strings.Repeat("0", 64)
			var mismatched binding.BackendOperationResponseV1
			return mismatched, encodeTo(document, &mismatched)
		}
	})
	requireMixedEdge(t, h, readMixedEdge(t).Cases["mismatched"])
}

// test_nonidentity_affine_mapping_controls_actual_dispatch. The coordinator
// maps the source tick 2 through the scale 2/1. Destination tick 4 is ordered
// and dispatches once. Destination tick 3 is not ordered and fails before the
// bridge.
func TestMixedNonidentityAffineMappingControlsActualDispatch(t *testing.T) {
	ref := readMixedEdge(t)
	for _, destination := range []string{"4", "3"} {
		t.Run(destination, func(t *testing.T) {
			want := ref.Cases["affine-"+destination]
			h := newMixedEdgeCase(t, func(s *mixedEdgeServices, _ *MixedRuntimeInstallation) { s.affine = destination })
			id := requireMixedEdge(t, h, want)
			records, err := h.store.LoadRecords(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			grant := mixedStage(provider.OperationData(records[id]).Invocation.MixedReports[0])
			tick := func(field string) string { return jsonText(requireType[map[string]any](t, grant[field])["tick"]) }
			if got := []string{tick("source_coordinate"), tick("destination_coordinate")}; got[0] != jsonText(want.GrantTicks[0]) ||
				got[1] != jsonText(want.GrantTicks[1]) || grant["comparison"] != want.GrantComparison {
				t.Fatalf("grant ticks=%v comparison=%v want %v %s", got, grant["comparison"], want.GrantTicks, want.GrantComparison)
			}
		})
	}
}

// test_local_reopen_retains_stages_and_never_reissues_a_consumed_effect. The
// first owner settles the edge action in a durable SQLite ledger. A new owner
// over the reopened ledger replays the original receipt with a refusing
// bridge. It starts no effect and keeps the retained invocation unchanged.
func TestMixedLocalReopenRetainsStagesAndNeverReissuesAConsumedEffect(t *testing.T) {
	ref := readMixedEdge(t)
	for name, first := range map[string]string{"reopen": "succeeded", "reopen-partial": "partial"} {
		t.Run(name, func(t *testing.T) {
			checkMixedLocalReopenRetainsStagesAndNeverReissuesAConsumedEffect(t, ref, name, first)
		})
	}
}

func checkMixedLocalReopenRetainsStagesAndNeverReissuesAConsumedEffect(t *testing.T, ref mixedEdgeReference, name string, first string) {
	t.Helper()
	want := ref.Cases[name]
	directory := t.TempDir()
	store, lease := openMixedEdgeLedger(t, directory)
	h := newMixedEdgeCaseOn(t, store, lease, func(s *mixedEdgeServices, _ *MixedRuntimeInstallation) {
		if first == "partial" {
			s.status = "partial"
		}
	})
	// As in the reference, the test checks persistence and replay, not
	// the observation deadline.
	h.owner.supervision.Observation = 10 * time.Second
	id := requireMixedEdge(t, h, ref.Cases[first])
	before, err := h.store.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = h.owner.Close(); err != nil {
		t.Fatal(err)
	}
	starts := h.services.starts
	h.services.refuse = true
	ledger, owner := openMixedEdgeLedger(t, directory)
	reopened := h.reopen(t, ledger, owner)
	receipt := reopened.submit(t)
	replayed, _ := receipt.OperationId.Value()
	after, err := ledger.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	original, restored := provider.OperationData(before[id]), provider.OperationData(after[id])
	state, _ := original.Status.State.Value()
	var stages []string
	for _, report := range restored.Invocation.MixedReports {
		stages = append(stages, requireType[string](t, mixedStage(report)["stage"]))
	}
	if (replayed == id) != want.ReplaySame || sameWire(original.Invocation, restored.Invocation) != want.RestoredEqual ||
		h.services.starts-starts != want.ReopenStarts || restored.Invocation.Reserved != want.Reserved || string(state) != want.State ||
		!slices.Equal(stages, want.Stages) {
		t.Fatalf("replay=%s restored=%v starts=%d reserved=%v state=%s stages=%v", replayed, sameWire(original.Invocation, restored.Invocation),
			h.services.starts-starts, restored.Invocation.Reserved, state, stages)
	}
}

// test_blocked_bridge_has_responsive_controls_and_no_late_completion. The
// bridge blocks after it starts. Admission stop and cancellation answer while
// the submission is still blocked. The execution budget then settles the
// operation as indeterminate. The late bridge return publishes nothing.
func TestMixedBlockedBridgeHasResponsiveControlsAndNoLateCompletion(t *testing.T) {
	want := readMixedEdge(t).Cases["blocked-bridge"]
	started, release, stopped := make(chan struct{}), make(chan struct{}), make(chan struct{})
	h := newMixedEdgeCase(t, func(s *mixedEdgeServices, _ *MixedRuntimeInstallation) {
		s.started, s.release, s.stopped = started, release, stopped
	})
	// The blocked submission returns only when this execution budget ends.
	// The budget starts at admission. Under the race detector, admission and
	// both controls take up to 5 seconds, so the budget must be much longer.
	h.owner.supervision.Execution = 15 * time.Second
	var once sync.Once
	releaseBridge := func() { once.Do(func() { close(release) }) }
	defer releaseBridge()
	before := len(mixedEvents(t, h.owner))
	done := make(chan mixedSubmission, 1)
	go func() {
		receipt, err := h.owner.Submit(context.Background(), h.identity, h.action)
		done <- mixedSubmission{receipt, err}
	}()
	awaitBridgeStart(t, h, started, done)
	s := h.services
	s.mutex.Lock()
	bound, _ := s.request.Binding.Value()
	s.mutex.Unlock()
	id, _ := bound.OperationId.Value()
	if err := h.owner.StopAdmission(t.Context(), h.identity); err != nil {
		t.Fatal(err)
	}
	control, err := h.owner.SuperviseOperation(t.Context(), h.identity, SupervisionRequest{OperationID: id, ControlID: "cancel:blocked", Action: Cancel})
	if err != nil {
		t.Fatal(err)
	}
	// Both controls answered before the execution budget released the
	// blocked submission, so neither waited for the bridge or the deadline.
	var alive bool
	select {
	case result := <-done:
		done <- result
	default:
		alive = true
	}
	s.mutex.Lock()
	cancels := s.cancels
	s.mutex.Unlock()
	action, _ := control.Action.Value()
	controlID, _ := control.ControlId.Value()
	if alive != want.AliveAfterControls || cancels != want.Cancels || action != want.ControlAction || controlID != want.ControlID {
		t.Fatalf("alive=%v cancels=%d control=%s %s", alive, cancels, action, controlID)
	}
	var result mixedSubmission
	select {
	case result = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("the execution budget did not release the blocked submission")
	}
	if result.err != nil {
		t.Fatal(result.err)
	}
	accepted, _ := result.receipt.Accepted.Value()
	status, err := h.owner.Operation(t.Context(), h.identity, id)
	if err != nil {
		t.Fatal(err)
	}
	if state, _ := status.State.Value(); accepted != want.Accepted || string(state) != want.Status {
		t.Fatalf("accepted=%v state=%s", accepted, state)
	}
	releaseBridge()
	select {
	case <-stopped:
	case <-time.After(30 * time.Second):
		t.Fatal("the released bridge did not return")
	}
	requireMixedEdgeLedger(t, h, id, want)
	requireMixedEdgeEvents(t, h.edgeEvents(t, before), want.Events)
	requireBlockedBridgeCalls(t, h, want)
	requireInvocationControls(t, h, id, want)
}

type mixedSubmission struct {
	receipt binding.OperationReceiptV1
	err     error
}

func awaitBridgeStart(t *testing.T, h mixedEdgeHarness, started <-chan struct{}, done <-chan mixedSubmission) {
	t.Helper()
	select {
	case <-started:
	case result := <-done:
		id, _ := result.receipt.OperationId.Value()
		status, err := h.owner.Operation(t.Context(), h.identity, id)
		t.Fatalf("the submission returned before the bridge started: %s %v %v calls=%v", requireJSON(t, status), result.err, err, h.services.calls)
	case <-time.After(30 * time.Second):
		t.Fatal("the bridge did not start")
	}
}

func requireBlockedBridgeCalls(t *testing.T, h mixedEdgeHarness, want mixedEdgeCase) {
	t.Helper()
	s := h.services
	s.mutex.Lock()
	calls, starts := slices.Clone(s.calls), s.starts
	s.mutex.Unlock()
	if !slices.Equal(calls, want.Calls) || starts != want.Starts || h.sim.calls != want.Admissions["sim"] || h.emu.calls != want.Admissions["emu"] {
		t.Fatalf("calls=%v starts=%d sim=%d emu=%d", calls, starts, h.sim.calls, h.emu.calls)
	}
}

func requireInvocationControls(t *testing.T, h mixedEdgeHarness, id string, want mixedEdgeCase) {
	t.Helper()
	data := provider.OperationData(mixedEdgeRecords(t, h)[id])
	var controls, responses []string
	for _, item := range data.Invocation.Controls {
		value, _ := item.Action.Value()
		controls = append(controls, value)
	}
	for _, response := range data.Invocation.Responses {
		var message struct {
			Kind string `json:"kind"`
		}
		body, _ := response.Message.Value()
		if json.Unmarshal(body, &message) == nil && message.Kind == "control" {
			responses = append(responses, message.Kind)
		}
	}
	if !slices.Equal(controls, want.Controls) || !slices.Equal(responses, want.ControlResponses) {
		t.Fatalf("controls=%v control responses=%v", controls, responses)
	}
}

// test_unbound_mixed_edge_refuses_before_bridge_or_provider_call. The binding
// installs no portable services for the edge. The edge action is refused as a
// conflict before any component or service call.
func TestMixedUnboundEdgeRefusesBeforeBridgeOrProviderCall(t *testing.T) {
	h := newMixedEdgeCase(t, func(_ *mixedEdgeServices, input *MixedRuntimeInstallation) { input.Backends = nil })
	records, err := h.store.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.owner.Submit(t.Context(), h.identity, h.action)
	if category, ok := fault.CategoryOf(err); !ok || category != fault.Conflict {
		t.Fatalf("unbound edge = %v, want conflict", err)
	}
	after, err := h.store.LoadRecords(t.Context())
	if err != nil || len(after) != len(records) || len(h.services.calls) != 0 || h.sim.calls != 0 || h.emu.calls != 0 {
		t.Fatalf("records %d -> %d calls=%v sim=%d emu=%d %v", len(records), len(after), h.services.calls, h.sim.calls, h.emu.calls, err)
	}
}

// TestMixedEdgeAuthorityMustMatchTheAuthorizedCrossingBeforeEffect ports
// test_edge_authority_must_match_the_authorized_crossing_before_effect. Python
// reseals a profile whose edge differs. The Go profile, plan and backend
// binding pin that digest, so the test changes the admitted edge after
// installation. The same edge check then refuses before any effect.
func TestMixedEdgeAuthorityMustMatchTheAuthorizedCrossingBeforeEffect(t *testing.T) {
	for _, change := range []struct{ field, replacement string }{
		{"audience_scope_ref", "audience:unrelated"},
		{"crossing_subject.subject_ref", "participant-action-admission:unrelated"},
		{"policy.policy_decision_ref", "decision:unrelated"},
		{"disclosure_authority_ref", "authority:unrelated"},
	} {
		t.Run(change.field, func(t *testing.T) {
			h := newMixedEdgeCase(t)
			edges := requireType[map[string]any](t, h.owner.mixedRuntime.document["edges"])
			edge := requireType[map[string]any](t, edges["edge.sim-to-emu"])
			if parent, child, nested := strings.Cut(change.field, "."); nested {
				requireType[map[string]any](t, edge[parent])[child] = change.replacement
			} else {
				edge[change.field] = change.replacement
			}
			_, err := h.owner.Submit(t.Context(), h.identity, h.action)
			var refusal *fault.Error
			if !errors.As(err, &refusal) || refusal.Code() != "runtime-mixed-dispatch-refused" {
				t.Fatalf("changed edge = %v, want the mixed dispatch refusal", err)
			}
			if len(h.services.calls) != 0 || h.sim.calls != 0 || h.emu.calls != 0 {
				t.Fatalf("calls=%v sim=%d emu=%d", h.services.calls, h.sim.calls, h.emu.calls)
			}
		})
	}
}
