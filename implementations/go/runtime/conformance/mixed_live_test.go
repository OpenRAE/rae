package conformance

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

type liveMixedHarness struct {
	test     *testing.T
	last     *mixedStoreCapture
	paths    map[string]string
	targets  map[string]Target
	policies map[string]PolicyCase
}

func (*liveMixedHarness) EnvironmentDigest() string { return "sha256:" + strings.Repeat("a", 64) }
func (*liveMixedHarness) Control(context.Context, MixedRequest) (*MixedControlConfiguration, error) {
	return nil, nil //nolint:nilnil // This harness selects the independent edge fixture only.
}
func (h *liveMixedHarness) Composition(ctx context.Context, request MixedRequest) (*MixedConfiguration, error) {
	t := h.test
	reference := mixedReferenceForRequest(t, request)
	input := mixedLiveInstallation(t, reference)
	components, err := mixedReferenceComponents(t, reference, &input)
	if err != nil {
		return nil, err
	}
	target, policy, path, err := h.referenceIdentity(request) //nolint:contextcheck // The SDL parser and compiler used by the independent fixture have no context parameter.
	if err != nil {
		return nil, err
	}
	options := policy.Runtime
	options.Store = nil
	options.RunScope = "run:" + mixedRunID(input)
	initial := reference.Before
	if request.TimeState != nil {
		raw, marshalErr := json.Marshal(*request.TimeState)
		if marshalErr != nil {
			return nil, marshalErr
		}
		if err = initial.TimeModelState.UnmarshalJSON(raw); err != nil {
			return nil, err
		}
	}
	options.InitialSnapshot = &initial
	if request.RestartOf == "" {
		if closed, seedErr := seedModular(ctx, path, target, options); seedErr != nil || !closed {
			return nil, seedErr
		}
	}
	options.InitialSnapshot = nil
	ledger, err := store.NewSQLite(path)
	if err != nil {
		return nil, err
	}
	lease, err := ledger.Acquire(ctx, "target:"+targetName(target))
	if err != nil {
		return nil, err
	}
	captured := &mixedStoreCapture{DurableStore: ledger}
	h.last = captured
	options.Store, options.Lease, options.Profile = captured, lease, "P1"
	options.EnforceFinalSinkFlowControl = new(true)
	options.FlowSink = flowReferenceResolver{}
	service := &mixedReferenceServices{reference: reference, store: captured, participant: components["emu"].Components.Participant, action: policy.Action.Request}
	subject := mapValue(document(reference.Binding), "subject")
	input.Backends = map[string]control.MixedBackendInstallation{stringValue(document(reference.Binding), "binding_id"): {Binding: reference.Binding, Services: mixedReferenceServiceMap(service), Time: mixedReferenceTime{}, Evidence: mixedReferenceEvidence{service}}}
	return &MixedConfiguration{Target: target, Components: components, Installation: input, Runtime: options, Identity: policy.Identity, Obligation: mixedReferenceObligation(subject), Participant: referenceParticipant, Episode: "episode:governed", Action: policy.Action, ApplyCondition: func(_ context.Context, condition string) (bool, error) {
		if !slices.Contains([]string{conditionNominal, "willingness-withdrawn", "start-refused", "partial-execution", "missing-delivery", "stale-transfer"}, condition) {
			return false, nil
		}
		service.mu.Lock()
		service.condition = condition
		service.refused = condition == "willingness-withdrawn"
		service.mu.Unlock()
		return true, nil
	}}, nil
}
func mixedReferenceServiceMap(service *mixedReferenceServices) map[string]control.MixedBackendService {
	out := map[string]control.MixedBackendService{}
	contracts := []string{"backend-operation-request-v1", "backend-operation-response-v1", "backend-operation-control-v1", "backend-operation-capabilities-v1", "mixed-backend-execution-binding-v1", "mixed-backend-stage-report-v1"}
	roles := []string{"bridge", "coordinator", "delivery_reader", keyObservationReader}
	if mapValue(document(service.reference.Binding), "subject")["kind"] == mixedHandoffSubject {
		roles = []string{"transfer", "coordinator", "owner_reader"}
	}
	for _, role := range roles {
		pin := service.pin(role)
		identity := control.MixedServiceIdentity{Reference: stringValue(pin, "service_ref"), Version: stringValue(pin, "version"), Digest: stringValue(pin, "digest")}
		row := control.MixedBackendService{Identity: identity, DeclaredContracts: slices.Clone(contracts)}
		switch role {
		case "bridge", "transfer":
			row.Bridge = service
		case "coordinator":
			row.Coordinator = mixedReferenceCoordinator{service}
		case "owner_reader":
			row.Reader = mixedReferenceReader{service, "owner-readback"}
		case "delivery_reader":
			row.Reader = mixedReferenceReader{service, "delivery"}
		case keyObservationReader:
			row.Reader = mixedReferenceReader{service, "observation"}
		}
		out[identity.Reference] = row
	}
	return out
}
func TestMixedLiveEdgeUsesRetainedPortableStages(t *testing.T) {
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	harness := &liveMixedHarness{test: t}
	report, err := runner.CheckMixed(t.Context(), harness, []string{"edge-executes"})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Passed || len(report.Cases) != 1 {
		if harness.last != nil {
			for _, record := range harness.last.records {
				t.Logf("retained status:%+v", document(record.Status()))
			}
		}
		t.Fatalf("live edge failed: diagnostics:%+v case diagnostics:%+v", report.Diagnostics, report.Cases[0].Diagnostics)
	}
	result := report.Cases[0]
	if result.MixedBinding == nil || len(result.MixedBinding.Evidence) != 4 || result.MixedBinding.ObservedState == nil || *result.MixedBinding.ObservedState != "succeeded" || report.NativeConformance {
		t.Fatal("edge report lost its retained stage evidence")
	}
	if _, err = runner.checker.EncodeReport(report); err != nil {
		t.Fatal(err)
	}
}

type mixedStoreCapture struct {
	store.DurableStore

	records map[string]provider.OperationRecord
}

func (s *mixedStoreCapture) Close() error {
	if s.records == nil {
		records, err := s.LoadRecords(context.Background())
		if err == nil {
			s.records = records
		}
	}
	return s.DurableStore.Close()
}

func TestMixedLiveIncomparableCutsStartNoBridge(t *testing.T) {
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"edge-time-mapped-incomparable", "edge-time-segment-incomparable"} {
		t.Run(id, func(t *testing.T) {
			report, runErr := runner.CheckMixed(t.Context(), &liveMixedHarness{test: t}, []string{id})
			if runErr != nil {
				t.Fatal(runErr)
			}
			if !report.Passed {
				t.Fatalf("incomparable cut was not proved: %+v", report.Cases[0].Diagnostics)
			}
			result := report.Cases[0]
			if !slices.Contains(result.Accounted, "bridge.start_operation=0") || result.MixedBinding == nil || len(result.MixedBinding.Evidence) != 1 {
				t.Fatal("incomparable cut gained a native stage")
			}
		})
	}
}

func TestMixedLiveBindingVariantsRefuseBeforeEffects(t *testing.T) {
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"edge-unbound-refused", "edge-missing-mapping-refused", "edge-reversed-mapping-refused", "edge-undeclared-loss-refused"} {
		t.Run(id, func(t *testing.T) {
			report, runErr := runner.CheckMixed(t.Context(), &liveMixedHarness{test: t}, []string{id})
			if runErr != nil {
				t.Fatal(runErr)
			}
			if !report.Passed {
				t.Fatalf("invalid binding was not proved: %+v", report.Cases[0].Diagnostics)
			}
			if !slices.Contains(report.Cases[0].Accounted, "bridge.start_operation=0") {
				t.Fatal("a refused binding reached the bridge")
			}
		})
	}
}
func TestMixedLiveWillingnessIsRecheckedBeforeTheOneUseStart(t *testing.T) {
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"edge-refused-before-claim", "edge-refused-after-time-grant"} {
		t.Run(id, func(t *testing.T) {
			report, runErr := runner.CheckMixed(t.Context(), &liveMixedHarness{test: t}, []string{id})
			if runErr != nil {
				t.Fatal(runErr)
			}
			if !report.Passed {
				t.Fatalf("withdrawn willingness was not proved: %+v", report.Cases[0].Diagnostics)
			}
			if !slices.Contains(report.Cases[0].Accounted, "bridge.start_operation=0") {
				t.Fatal("withdrawn willingness reached the bridge")
			}
		})
	}
}

func mixedReferenceComponents(t *testing.T, reference mixedLiveReference, input *control.MixedRuntimeInstallation) (map[string]Target, error) {
	t.Helper()
	components := make(map[string]Target, len(reference.Components))
	for id, manifest := range reference.Components {
		raw, _ := targetFixture(t, stub.DefaultOptions())
		raw.Manifest = manifest
		identity, _ := manifest.Identity.Value()
		raw.Name, _ = identity.Name.Value()
		participant, err := stub.NewParticipantRuntime()
		if err != nil {
			return nil, err
		}
		raw.Components.Participant = participant
		if mapValue(mapValue(document(manifest), "capabilities"), "time") != nil {
			raw.Components.Time = mixedReferenceTime{}
		}
		sealed, err := control.NewTargetWithOptions(manifest, raw.Components, raw.Providers)
		if err != nil {
			return nil, err
		}
		input.Components[id] = sealed
		components[id] = raw
	}
	return components, nil
}

func TestMixedLiveDurableRestartDoesNotReissueBridge(t *testing.T) {
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	report, err := runner.CheckMixed(t.Context(), &liveMixedHarness{test: t}, []string{"edge-restart-no-reissue"})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Passed {
		t.Fatalf("durable replay failed:%+v", report.Cases[0].Diagnostics)
	}
}

func TestMixedLiveFailuresRetainOnlyEstablishedStages(t *testing.T) {
	for _, id := range []string{"edge-start-refused", "edge-partial-execution", "edge-missing-delivery"} {
		t.Run(id, func(t *testing.T) {
			runner, err := New("12.0.0")
			if err != nil {
				t.Fatal(err)
			}
			report, err := runner.CheckMixed(t.Context(), &liveMixedHarness{test: t}, []string{id})
			if err != nil {
				t.Fatal(err)
			}
			if !report.Passed || report.Cases[0].MixedBinding == nil || valueOf(report.Cases[0].MixedBinding.ObservedState) != "indeterminate" {
				t.Fatalf("failure boundary was not established:%+v", report.Cases[0].Diagnostics)
			}
		})
	}
}

func (h *liveMixedHarness) referenceIdentity(request MixedRequest) (Target, PolicyCase, string, error) {
	t := h.test
	target, policy := participantLiveFixture(t, "permit")
	if request.RestartOf != "" {
		target = h.targets[request.RestartOf]
		policy = h.policies[request.RestartOf]
	}
	path := filepath.Join(t.TempDir(), "ledger")
	if request.RestartOf != "" {
		var present bool
		path, present = h.paths[request.RestartOf]
		if !present {
			return Target{}, PolicyCase{}, "", invalid()
		}
	}
	if h.paths == nil {
		h.paths = map[string]string{}
		h.targets = map[string]Target{}
		h.policies = map[string]PolicyCase{}
	}
	h.paths[request.CollectionID] = path
	h.targets[request.CollectionID] = target
	h.policies[request.CollectionID] = policy

	return target, policy, path, nil
}
