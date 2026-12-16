package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const observerParticipant = "participant.behavior.red-agent"
const observerEpisode = "episode:governed"
const observerAudience = "audience:red"
const observerController = "controller:red"

func observerLimits() ingress.Limits { return ingress.Limits{MaxBytes: 2 << 20, MaxDepth: 64} }

func observerClock() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

type observerIdentity struct{ participant, controller string }

func (id observerIdentity) controllerRef() string {
	if id.controller != "" {
		return id.controller
	}
	return observerController
}

func (id observerIdentity) participantAddress() string {
	if id.participant != "" {
		return id.participant
	}
	return observerParticipant
}

func (observerIdentity) ActorRef() string  { return observerTextOperatorRed }
func (observerIdentity) ScopeRef() string  { return "role:operator" }
func (observerIdentity) TargetRef() string { return observerTextTargetStub }
func (id observerIdentity) AuthorizationScopes() []string {
	return []string{"role:operator", "participant-control:" + id.participantAddress() + ":" + id.controllerRef()}
}
func (id observerIdentity) ParticipantAudienceSubjects() []control.ParticipantAudienceBinding {
	return []control.ParticipantAudienceBinding{{ParticipantAddress: id.participantAddress(), AudienceScopeRef: observerAudience}, {ParticipantAddress: id.participantAddress(), AudienceScopeRef: observerTextAudienceParticipantRedAgent}}
}

type observerAuthority struct{}

func (observerAuthority) Authorize(ctx context.Context, id control.Identity, _, target string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if id.ActorRef() != observerTextOperatorRed || id.TargetRef() != observerTextTargetStub || (target != "stub" && target != observerTextTargetStub) {
		return fault.New(fault.Authorization, "synthetic-observer-identity-refused", nil)
	}
	return nil
}

type observedBackend struct {
	backend.ParticipantRuntime

	calls atomic.Int64
	fail  bool
}

func (b *observedBackend) AdmitAction(ctx context.Context, request runtimecontract.ParticipantActionRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	b.calls.Add(1)
	if b.fail {
		return runtimecontract.ApplyResult{Snapshot: snapshot, Success: false}, nil
	}
	return b.ParticipantRuntime.AdmitAction(ctx, request, snapshot)
}

type observerFixture struct {
	plane    control.ControlPlane
	store    *observationStore
	adapter  execution.LocalAdapter
	policy   *observerPolicy
	backend  *observedBackend
	action   runtimecontract.ParticipantActionRequest
	identity observerIdentity
	input    observerInput
}

func newObserverFixture(ctx context.Context, input observerInput, item, cut string) (*observerFixture, error) {
	return newObserverFixtureWithProvider(ctx, input, item, cut, true)
}

func newObserverFixtureWithProvider(ctx context.Context, input observerInput, item, cut string, withProvider bool) (*observerFixture, error) {
	validator, err := admission.New()
	if err != nil {
		return nil, err
	}
	model, err := observerRuntimeModel(ctx, input, item)
	if err != nil {
		return nil, err
	}
	action, err := observerAction(validator, input.Implementation)
	if err != nil {
		return nil, err
	}
	target, observed, err := observerTarget(item)
	if err != nil {
		return nil, err
	}
	policy, err := newObserverPolicy(validator, item, cut, action)
	if err != nil {
		return nil, err
	}
	participantControl, mixedControl, err := observerControlBindings(validator, input, item, model, withProvider)
	if err != nil {
		return nil, err
	}
	adapter, err := execution.NewLocal(4, 4, 4)
	if err != nil {
		return nil, err
	}
	ledger := &observationStore{AtomicStore: store.NewMemory()}
	supervision := control.DefaultSupervision()
	supervision.Admission, supervision.Observation = 15*time.Second, 15*time.Second
	supervision.Commit, supervision.Drain = 15*time.Second, 15*time.Second
	finalSink := strings.HasPrefix(item, "egress/")
	var flow control.FlowSinkResolver
	if finalSink {
		flow = &observerFlowResolver{template: input.Flow, deny: item == "egress/deny"}
	}
	//nolint:contextcheck // The approved constructor has no context parameter; requests use their own contexts.
	plane, err := control.New(target, control.Options{Store: ledger, Clock: observerClock, Authority: observerAuthority{}, Execution: adapter, Supervision: supervision, Participants: control.ParticipantContexts{OutcomeModel: model}, ParticipantControl: participantControl, MixedControl: mixedControl, CrossingPolicy: policy, FlowSink: flow, EnforceFinalSinkFlowControl: new(finalSink)})
	if err != nil {
		_ = adapter.Close()
		return nil, fmt.Errorf("observer plane: %w", err)
	}
	fixture := &observerFixture{plane: plane, store: ledger, adapter: adapter, policy: policy, backend: observed, action: action, input: input}
	if item == observerTextProvider {
		fixture.identity.controller = observerParticipant
	}
	if err = fixture.initialize(ctx, strings.HasPrefix(item, "v2/")); err != nil {
		_ = fixture.close()
		return nil, err
	}
	return fixture, nil
}

//nolint:ireturn // Only the processor owner mints the sealed runtime model.
func observerRuntimeModel(ctx context.Context, input observerInput, item string) (processor.RuntimeModel, error) {
	source := input.Scenario
	if item == observerTextProvider {
		var err error
		source, err = observerProviderSource(input)
		if err != nil {
			return nil, err
		}
	}
	scenario, err := sdl.ParseWithContext(ctx, source, sdl.DefaultParseOptions())
	if err != nil {
		return nil, err
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		return nil, err
	}
	return compiled.Model(), nil
}

//nolint:ireturn // Only the runtime contract mints this sealed action.
func observerAction(validator *admission.Validator, raw json.RawMessage) (runtimecontract.ParticipantActionRequest, error) {
	var implementation struct {
		Manifest  binding.ParticipantImplementationManifestV1 `json:"manifest"`
		Selection map[string]any                              `json:"selection"`
	}
	if err := observerDecode(raw, &implementation); err != nil || implementation.Selection == nil {
		return nil, errObservation
	}
	implementation.Selection[observerTextParticipantAddress] = observerParticipant
	selection, err := admission.AdmitFragment(validator, admission.ParticipantImplementationSelection, implementation.Selection, observerLimits())
	if err != nil {
		return nil, err
	}
	return runtimecontract.BindParticipantAction(runtimecontract.ParticipantActionInput{ParticipantAddress: observerParticipant, ActionContractAddress: "participant.action-contract.scan", ObservationBoundaryAddress: "participant.observation-boundary.red-view", ActionInstanceID: "action-1", StateTransitionKind: "participant_action_admitted", ImplementationManifest: implementation.Manifest, ImplementationSelection: selection})
}

//nolint:ireturn // The approved target constructor returns the sealed runtime target.
func observerTarget(item string) (control.Target, *observedBackend, error) {
	manifest, err := stub.Manifest(stub.DefaultOptions())
	if err != nil {
		return nil, nil, err
	}
	if item != observerTextUnsupported {
		manifest, err = observerManifest(manifest)
		if err != nil {
			return nil, nil, err
		}
	}
	config := stub.Configuration{Clock: observerClock}
	provisioner, err := stub.NewProvisionerWithConfiguration(config)
	if err != nil {
		return nil, nil, err
	}
	orchestrator, err := stub.NewOrchestratorWithConfiguration(config)
	if err != nil {
		return nil, nil, err
	}
	evaluator, err := stub.NewEvaluatorWithConfiguration(config)
	if err != nil {
		return nil, nil, err
	}
	participant, err := stub.NewParticipantRuntimeWithConfiguration(config)
	if err != nil {
		return nil, nil, err
	}
	observed := &observedBackend{ParticipantRuntime: participant}
	target, err := control.NewTarget(manifest, control.Components{Provisioner: provisioner, Orchestrator: orchestrator, Evaluator: evaluator, Participant: observed})
	return target, observed, err
}

//nolint:ireturn // The control owner returns the two approved sealed bindings.
func observerControlBindings(validator *admission.Validator, input observerInput, item string, model processor.RuntimeModel, withProvider bool) (control.ParticipantControlBinding, control.MixedControlBinding, error) {
	if item != observerTextProvider {
		return nil, nil, nil
	}
	var participant control.ParticipantControlBinding
	if withProvider {
		var err error
		participant, err = newObserverControls(validator, input.Control)
		if err != nil {
			return nil, nil, fmt.Errorf("observer controls: %w", err)
		}
	}
	mixed, err := control.NewMixedControlBinding(model, observerLiveCut{}, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("observer mixed controls: %w", err)
	}
	return participant, mixed, nil
}
func (f *observerFixture) initialize(ctx context.Context, v2 bool) error {
	if v2 {
		var reference observerDecision
		if err := observerDecode(f.input.Decision, &reference); err != nil {
			return err
		}
		_, err := f.store.SaveSnapshot(ctx, reference.Snapshot, 0)
		return err
	}
	command, err := control.ParticipantCommand(control.ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{ParticipantAddress: observerParticipant, EpisodeID: new(observerEpisode)}})
	if err == nil {
		_, err = f.plane.Submit(ctx, f.identity, control.Request{Command: command})
	}
	if err != nil {
		return fmt.Errorf("observer initialization: %w", err)
	}
	return nil
}

func observerManifest(manifest binding.BackendManifestV2) (binding.BackendManifestV2, error) {
	raw, err := json.Marshal(manifest)
	if err != nil {
		return manifest, err
	}
	var document map[string]any
	if err = observerDecode(raw, &document); err != nil {
		return manifest, err
	}
	capabilities, _ := document["capabilities"].(map[string]any)
	participant, _ := capabilities["participant_runtime"].(map[string]any)
	if participant == nil {
		return manifest, errObservation
	}
	features := []string{"participant_ingress_admission", "participant_transformation", "participant_declassification", "participant_egress_projection", "participant_directed_inject_delivery", "participant_modular_control", "participant_intervention"}
	supported, _ := participant["supported_behavior_features"].([]any)
	for _, feature := range features {
		if !slices.Contains(supported, any(feature)) {
			supported = append(supported, feature)
		}
	}
	participant["supported_behavior_features"] = supported
	rows, _ := participant["feature_support"].([]any)
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		feature, _ := row["feature"].(string)
		if slices.Contains(features, feature) {
			row["support_level"] = observerTextExact
			row["evidence_refs"] = []string{"evidence:exact-support"}
			row["limitation_refs"], row["disclosure_refs"] = []string{}, []string{}
		}
	}
	contracts, _ := document["supported_contract_versions"].([]any)
	for _, id := range []string{"participant-observation-envelope-v1", "participant-crossing-occurrence-v1"} {
		if !slices.Contains(contracts, any(id)) {
			contracts = append(contracts, id)
		}
	}
	document["supported_contract_versions"] = contracts
	raw, err = json.Marshal(document)
	if err != nil {
		return manifest, err
	}
	err = observerDecode(raw, &manifest)
	return manifest, err
}
func observerErrorType(err error) (string, error) {
	if err == nil {
		return "", nil
	}
	if category, ok := fault.CategoryOf(err); ok {
		switch category {
		case fault.Authorization:
			return "AuthorizationError", nil
		case fault.Conflict:
			return "ConflictError", nil
		case fault.InvalidInput:
			return "InvalidInputError", nil
		case fault.NotFound:
			return "NotFoundError", nil
		case fault.EvidenceIntegrity:
			return "EvidenceIntegrityError", nil
		case fault.Operational:
			return "OperationalError", nil
		}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "OperationalError", nil
	}
	return "", errObservation
}
