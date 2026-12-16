package conformance

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type temporalCapture struct {
	Name        string            `json:"name"`
	Source      string            `json:"source"`
	Manifest    backend.Manifest  `json:"manifest"`
	Initial     json.RawMessage   `json:"time_initial"`
	Declaration json.RawMessage   `json:"time_declaration"`
	Bindings    []json.RawMessage `json:"bindings"`
	Outcomes    []json.RawMessage `json:"outcomes"`
	Passed      bool              `json:"passed"`
	Diagnostics []string          `json:"diagnostics"`
}

type temporalReferenceRuntime struct {
	backend.ParticipantRuntime

	reference temporalCapture
	calls     int
	cancel    context.CancelFunc
}

//nolint:ireturn // Only the contract owner constructs the backend action request.
func (r *temporalReferenceRuntime) BindAutonomousAction(_ context.Context, bound backend.AutonomousActionBinding, _ binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionRequest, error) {
	if r.cancel != nil {
		r.cancel()
		return nil, context.Canceled
	}
	request, err := runtimecontract.UnmarshalParticipantAction(r.reference.Bindings[0])
	if err != nil {
		return nil, err
	}
	input, err := runtimecontract.ParticipantActionInputFor(request)
	if err != nil {
		return nil, err
	}
	input.ParticipantAddress = bound.ParticipantAddress
	input.ActionContractAddress = bound.ActionContractAddress
	input.ObservationBoundaryAddress = bound.ObservationBoundaryAddress
	input.ActionInstanceID = bound.ActionInstanceID
	input.TemporalContexts = bound.TemporalContexts
	return runtimecontract.BindParticipantAction(input)
}

func (r *temporalReferenceRuntime) AdmitAutonomousAction(ctx context.Context, request runtimecontract.ParticipantActionRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionApplyResult, error) {
	r.calls++
	owner, err := liveAdmission()
	if err != nil {
		return runtimecontract.ParticipantActionApplyResult{}, err
	}
	input, err := runtimecontract.ParticipantActionInputFor(request)
	if err != nil {
		return runtimecontract.ParticipantActionApplyResult{}, err
	}
	outcomeDoc := document(r.reference.Outcomes[0])
	context := document(input.TemporalContexts[0].Document())
	shared := mapValue(context, "shared_time")
	outcomeDoc["participant_address"] = input.ParticipantAddress
	outcomeDoc["episode_id"] = shared["episode_id"]
	outcomeDoc["action_instance_id"] = input.ActionInstanceID
	outcomeDoc["observation_point"] = context["observation_point"]
	for _, evidence := range objectRows(listValue(outcomeDoc, "temporal_evidence")) {
		evidence["context"] = shared
	}
	outcome, err := admission.AdmitFragment(owner, admission.ParticipantActionResult, outcomeDoc, ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64})
	if err != nil {
		return runtimecontract.ParticipantActionApplyResult{}, err
	}
	input.ActionResult = outcome
	completed, err := runtimecontract.BindParticipantAction(input)
	if err != nil {
		return runtimecontract.ParticipantActionApplyResult{}, err
	}
	applied, err := r.AdmitAction(ctx, completed, snapshot)
	return runtimecontract.ParticipantActionApplyResult{ApplyResult: applied, ActionResult: outcome}, err
}

type temporalReferenceClock struct {
	backend.TimeRuntime

	initial json.RawMessage
}

func (r temporalReferenceClock) Initialize(_ context.Context, _ binding.TimeModelV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	err := snapshot.TimeModelState.UnmarshalJSON(r.initial)
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot, ChangedAddresses: []string{"time.clock.scenario-clock"}}, err
}
func (temporalReferenceClock) State(_ context.Context, snapshot binding.RuntimeSnapshotV1) (binding.TimeRuntimeStateV1, error) {
	var state binding.TimeRuntimeStateV1
	raw, _ := snapshot.TimeModelState.Value()
	return state, json.Unmarshal(raw, &state)
}

func temporalLiveFixture(t *testing.T, reference temporalCapture) (Target, TemporalRequest, *temporalReferenceRuntime) {
	t.Helper()
	target, options := targetFixture(t, stub.DefaultOptions())
	participant, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	native := &temporalReferenceRuntime{ParticipantRuntime: participant, reference: reference}
	target.Manifest, target.Components.Participant = reference.Manifest, native
	target.Components.Time = temporalReferenceClock{initial: reference.Initial}
	options.Runtime.Store = &temporalStoreCapture{AtomicStore: options.Runtime.Store}
	return target, TemporalRequest{Source: []byte(reference.Source), Envelope: options.Envelope, Runtime: options.Runtime, Identity: operator("target:" + targetName(target))}, native
}

func temporalReferences(t *testing.T) []temporalCapture {
	t.Helper()
	raw, err := os.ReadFile("testdata/temporal-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []temporalCapture
	if err = json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestTemporalLiveDeadlineMatchesIndependentPython(t *testing.T) {
	for _, reference := range temporalReferences(t) {
		t.Run(reference.Name, func(t *testing.T) {
			target, request, native := temporalLiveFixture(t, reference)
			runner, err := New("12.0.0")
			if err != nil {
				t.Fatal(err)
			}
			result, err := runner.CheckTemporal(t.Context(), target, request)
			if err != nil {
				t.Fatal(err)
			}
			checkTemporalReferenceResult(t, reference, request, result, native.calls)
		})
	}
}

type temporalStoreCapture struct {
	provider.AtomicStore

	records  map[string]provider.OperationRecord
	snapshot binding.RuntimeSnapshotV1
}

func (s *temporalStoreCapture) Close() error {
	snapshot, readErr := s.LoadSnapshot(context.Background())
	if readErr == nil {
		s.snapshot = snapshot
	}
	rows, err := s.LoadRecords(context.Background())
	if err == nil {
		s.records = rows
	}
	return s.AtomicStore.Close()
}

func TestTemporalFiniteAdvancesReachTheRuntimeWithoutAnUnrelatedLimit(t *testing.T) {
	target, request, native := temporalLiveFixture(t, temporalReferences(t)[0])
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	native.cancel = cancel
	request.Advances = slices.Repeat([]ClockAdvance{{Clock: "time.clock.scenario-clock", Ticks: 1}}, 4097)
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	_, err = runner.CheckTemporal(ctx, target, request)
	if err == nil || ctx.Err() == nil {
		t.Fatal("finite advances were rejected before the explicit native cancellation boundary")
	}
}

func TestTemporalTimeDeclarationMatchesIndependentPython(t *testing.T) {
	reference := temporalReferences(t)[0]
	scenario, err := sdl.Parse([]byte(reference.Source), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	declaration, err := processor.TimeModelContract(compiled)
	if err != nil {
		t.Fatal(err)
	}
	if !equalValue(document(*declaration), document(reference.Declaration)) {
		t.Fatal("compiled shared-time declaration differs from the independent Python declaration")
	}
}

func checkTemporalReferenceResult(t *testing.T, reference temporalCapture, request TemporalRequest, result portable.Case, calls int) {
	t.Helper()
	if result.Passed != reference.Passed || calls != 1 {
		capture, ok := request.Runtime.Store.(*temporalStoreCapture)
		if ok {
			for _, row := range capture.records {
				if recordState(row) != "succeeded" {
					t.Logf("temporal failed status:%+v", document(row.Status()))
				}
			}
		}
		t.Fatalf("passed:%v calls:%d diagnostics:%+v", result.Passed, calls, result.Diagnostics)
	}
}
