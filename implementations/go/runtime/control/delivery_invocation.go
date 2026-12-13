package control

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	keyFailureClass                 = "failure_class"
	keyParticipantImplementationRef = "participant_implementation_ref"
	keyTargetAddresses              = "target_addresses"
	phaseRuntimeMediated            = "runtime_mediated"
	observationTerminal             = "terminal"
	eventObservationEmitted         = "observation_emitted"
	eventActionAttempted            = "action_attempted"
	eventStateTransitionRecorded    = "state_transition_recorded"
	interactionActionProposal       = "action-proposal"
	keyOutcome                      = "outcome"
	keyDeliveryTool                 = "delivery_tool"
	keyAdmissionOrdinal             = "admission_ordinal"
	keyAdmission                    = "admission"
	keyBinding                      = "binding"
	keyDelivery                     = "delivery"
	keyExecutionGeneration          = "execution_generation"
	keyActionInstanceID             = "action_instance_id"
	keyActionContractAddress        = "action_contract_address"
	keyLifecyclePhase               = "lifecycle_phase"
	keySemantics                    = "semantics"
	keyToolAffordanceAddress        = "tool_affordance_address"
	keyObservationBoundaryAddress   = "observation_boundary_address"
	keyToolCallID                   = "tool_call_id"
	keyStateTransitionKind          = "state_transition_kind"
	keyExecutionScopeRef            = "execution_scope_ref"
	keyObservationPoint             = "observation_point"
	keyActionResult                 = "action_result"
	keyPostStateDigest              = "post_state_digest"
	keyTemporalEvidence             = "temporal_evidence"
)

const (
	deliveryInvocationContract  = "participant-delivery-invocation/v1"
	deliveryInvocationKeyPrefix = "delivery-invocation:"
	deliveryInvocationPrefix    = "participant.delivery-invocation."
	deliveryToolSemantics       = "participant-invocation-tool-actions/v2"
	deliveryInvocationFailed    = "runtime.participant-delivery-invocation-failed"
)

func deliveryInvocationUnavailable() error {
	return fault.New(fault.Conflict, "runtime-participant-delivery-invocation-unavailable", nil)
}

// deliveryInvocation is the decoded binding of one admitted delivery invocation.
type deliveryInvocation struct {
	context        binding.ParticipantDeliveryInvocationContextV1
	id, delivery   string
	participant    string
	episode        string
	implementation string
	scope          string
	generation     int64
	application    binding.ParticipantInjectApplicationV1
}

// decodeDeliveryInvocation reads the coordinates that every tool action binds.
func decodeDeliveryInvocation(document any) (deliveryInvocation, error) {
	var wire struct {
		ID         string `json:"invocation_id"`
		Delivery   string `json:"delivery_operation_ref"`
		Scope      string `json:"execution_scope_ref"`
		Generation int64  `json:"execution_generation"`
		Content    struct {
			Participant string          `json:"participant_address"`
			Episode     string          `json:"episode_id"`
			Application json.RawMessage `json:"application"`
		} `json:"delivery"`
		Selection struct {
			ManifestRef string `json:"manifest_ref"`
		} `json:"implementation_selection"`
	}
	var invocation deliveryInvocation
	if err := encodeTo(document, &wire); err != nil {
		return invocation, err
	}
	if err := encodeTo(document, &invocation.context); err != nil {
		return invocation, err
	}
	if err := json.Unmarshal(wire.Content.Application, &invocation.application); err != nil {
		return invocation, invalidCommand()
	}
	invocation.id, invocation.delivery, invocation.scope, invocation.generation = wire.ID, wire.Delivery, wire.Scope, wire.Generation
	invocation.participant, invocation.episode, invocation.implementation = wire.Content.Participant, wire.Content.Episode, wire.Selection.ManifestRef
	return invocation, nil
}

// deliveryInvocationRuntime returns the installed delivery executor and its
// live-cut owner, or refuses when the composition does not claim v2 tools.
//
//nolint:ireturn // The installed components are role interfaces.
func (p *runtimeOwner) deliveryInvocationRuntime() (backend.DeliveryInvocationParticipantRuntime, InvocationCutResolver, error) {
	_, claimed, err := deliveryToolClaim(p.target.manifest)
	executor, executes := p.target.components.Participant.(backend.DeliveryInvocationParticipantRuntime)
	if err != nil || !claimed || p.delivery == nil || !executes || !componentPresent(executor) {
		return nil, nil, deliveryInvocationUnavailable()
	}
	resolver, _ := p.delivery.resolver.(InvocationCutResolver)
	return executor, resolver, nil
}

// InvokeParticipantDelivery runs one retained successful delivery once in
// its participant runtime. The invocation is a composition-phase claim keyed
// by the delivery operation. A missing outcome or an unresolved tool effect
// settles it as indeterminate.
func (p *runtimeOwner) InvokeParticipantDelivery(ctx context.Context, identity Identity, request binding.ParticipantDeliveryInvocationRequestV1) (binding.OperationReceiptV1, error) {
	return valueFree(p.invokeParticipantDelivery(ctx, identity, request))
}

func (p *runtimeOwner) invokeParticipantDelivery(ctx context.Context, identity Identity, request binding.ParticipantDeliveryInvocationRequestV1) (binding.OperationReceiptV1, error) {
	if err := p.authorize(ctx, identity, compositionPhaseKind); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	raw, err := json.Marshal(request)
	if err != nil || admission.CheckTransport(request, snapshotLimits()) != nil || p.validator.CheckPortable("participant-delivery-invocation-request-v1", raw, snapshotLimits()) != nil {
		return binding.OperationReceiptV1{}, invalidCommand()
	}
	executor, resolver, err := p.deliveryInvocationRuntime()
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	deliveryID, _ := request.DeliveryOperationId.Value()
	content, spec, err := p.retainedDeliveryContent(ctx, identity, deliveryID)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	var selection struct {
		Participant string `json:"participant_address"`
	}
	selected, _ := request.ImplementationSelection.Value()
	if json.Unmarshal(selected, &selection) != nil || selection.Participant != spec.Participant {
		return binding.OperationReceiptV1{}, fault.New(fault.Conflict, "runtime-participant-delivery-invocation-participant", nil)
	}
	commitment, err := p.requestCommitment(compositionPhaseKind, request, nil)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	claim, err := p.bindClaim(identity, compositionPhaseKind, deliveryInvocationKeyPrefix+deliveryID, commitment)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	claim.domain = participantDomain
	existing, err := storeCall(ctx, p, func(ctx context.Context) (provider.OperationRecord, error) {
		return p.store.FindByIdempotency(ctx, claim.key, &claim.scope)
	})
	if err != nil || existing != nil {
		return p.retainedInvocationReceipt(existing, claim, err)
	}
	if err = p.requireLiveDelivery(ctx, content, spec, resolver); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	return p.startDeliveryInvocation(ctx, identity, request, content, claim, executor)
}

func (p *runtimeOwner) retainedInvocationReceipt(existing provider.OperationRecord, claim operationClaim, err error) (binding.OperationReceiptV1, error) {
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if !sameWire(existing.AdmissionContext(), claim.scope) || existing.RequestFingerprint() != claim.fingerprint {
		return binding.OperationReceiptV1{}, fault.New(fault.Conflict, "runtime-participant-delivery-invocation-retry", nil)
	}
	return existing.Receipt(), nil
}

// retainedDeliveryContent returns the delivered content of a retained
// successful delivery that this caller may read.
func (p *runtimeOwner) retainedDeliveryContent(ctx context.Context, identity Identity, id string) (map[string]any, injectDeliverySpec, error) {
	refused := fault.New(fault.Conflict, "runtime-participant-delivery-invocation-delivery", nil)
	record, err := p.operation(ctx, identity, id)
	if err != nil {
		if category, _ := fault.CategoryOf(err); category == fault.NotFound {
			return nil, injectDeliverySpec{}, refused
		}
		return nil, injectDeliverySpec{}, err
	}
	data := provider.OperationData(record)
	state, _ := data.Status.State.Value()
	var stored participantProjection
	if data.ParticipantResult == nil || json.Unmarshal(data.ParticipantResult, &stored) != nil || stored.Contract != injectDeliveryContract || state != stateSucceeded {
		return nil, injectDeliverySpec{}, refused
	}
	var content map[string]any
	var application binding.ParticipantInjectApplicationV1
	if err = json.Unmarshal(stored.Payload, &content); err != nil || encodeTo(content["application"], &application) != nil {
		return nil, injectDeliverySpec{}, fault.New(fault.EvidenceIntegrity, "runtime-inject-delivery-invalid", nil)
	}
	spec, err := p.authorizedDeliverySpec(identity, application)
	if err != nil {
		return nil, injectDeliverySpec{}, err
	}
	return content, spec, nil
}

// requireLiveDelivery checks that the delivered episode is running, that the
// delivery window still holds and that a live-cut owner is installed.
func (p *runtimeOwner) requireLiveDelivery(ctx context.Context, content map[string]any, spec injectDeliverySpec, resolver InvocationCutResolver) error {
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return err
	}
	episodes, _ := baseline.Snapshot.ParticipantEpisodeResults.Value()
	live := episodes[spec.Participant]
	episode, _ := live.EpisodeId.Value()
	status, _ := live.Status.Value()
	if episode != content[keyEpisodeID] || status != stateRunning {
		return fault.New(fault.Conflict, "runtime-participant-delivery-invocation-episode", nil)
	}
	if err = p.requireDeliveryTime(baseline.Snapshot, spec.Temporal); err != nil {
		return err
	}
	if !componentPresent(resolver) {
		return fault.New(fault.Conflict, "runtime-participant-delivery-invocation-cut-owner", nil)
	}
	return nil
}

func (p *runtimeOwner) startDeliveryInvocation(ctx context.Context, identity Identity, request binding.ParticipantDeliveryInvocationRequestV1,
	content map[string]any, claim operationClaim, executor backend.DeliveryInvocationParticipantRuntime) (binding.OperationReceiptV1, error) {
	p.mutation.Lock()
	if p.inFlight {
		p.mutation.Unlock()
		return binding.OperationReceiptV1{}, provider.ErrConflict
	}
	p.inFlight = true
	p.mutation.Unlock()
	defer func() {
		p.mutation.Lock()
		p.inFlight = false
		p.mutation.Unlock()
	}()
	id := deliveryInvocationPrefix + operationID()
	manifest, _ := request.ImplementationManifest.Value()
	selection, _ := request.ImplementationSelection.Value()
	deliveryID, _ := request.DeliveryOperationId.Value()
	document := map[string]any{
		"invocation_id": id, "delivery_operation_ref": deliveryID, keyDelivery: content, "implementation_manifest": manifest,
		"implementation_selection": selection, keyExecutionScopeRef: id, keyExecutionGeneration: p.generation,
	}
	invocation, err := decodeDeliveryInvocation(document)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	raw, err := json.Marshal(invocation.context)
	if err != nil || p.validator.CheckPortable("participant-delivery-invocation-context-v1", raw, snapshotLimits()) != nil {
		return binding.OperationReceiptV1{}, invalidCommand()
	}
	record, err := p.claimDeliveryInvocation(ctx, claim, id, invocation)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if claimed, _ := record.Receipt().OperationId.Value(); claimed != id {
		return record.Receipt(), nil
	}
	return p.executeDeliveryInvocation(ctx, identity, invocation, record, executor)
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) claimDeliveryInvocation(ctx context.Context, claim operationClaim, id string, invocation deliveryInvocation) (provider.OperationRecord, error) {
	candidate, err := makeClaim(claim, id, referenceTimestamp(clock.Read(p.clock)), stateRunning)
	if err != nil {
		return nil, err
	}
	data := provider.OperationData(candidate)
	if data.ParticipantResult, err = json.Marshal(map[string]any{keyContractID: deliveryInvocationContract, keyPayload: map[string]any{keyBinding: invocation.context}}); err != nil {
		return nil, err
	}
	if candidate, err = provider.NewOperationRecord(data); err != nil {
		return nil, err
	}
	return storeCall(ctx, p, func(ctx context.Context) (provider.OperationRecord, error) {
		return p.store.ClaimRecord(ctx, candidate, provider.ClaimOptions{})
	})
}

// executeDeliveryInvocation runs the bounded participant call, closes the
// tool port and settles the invocation once, also after a cancelled caller.
func (p *runtimeOwner) executeDeliveryInvocation(ctx context.Context, identity Identity, invocation deliveryInvocation,
	record provider.OperationRecord, executor backend.DeliveryInvocationParticipantRuntime) (binding.OperationReceiptV1, error) {
	port, err := p.newDeliveryToolPort(identity, invocation, record)
	var outcome *binding.ParticipantDeliveryInvocationOutcomeV1
	if err == nil {
		outcome = p.invokeDelivery(ctx, invocation, port, executor)
	}
	if port != nil {
		port.finish(context.WithoutCancel(ctx))
	}
	unresolved := port == nil || port.hasUnresolvedEffects()
	if settleErr := p.settleDeliveryInvocation(context.WithoutCancel(ctx), invocation, record, outcome, unresolved); settleErr != nil {
		return binding.OperationReceiptV1{}, settleErr
	}
	return record.Receipt(), ctx.Err()
}

func (p *runtimeOwner) invokeDelivery(ctx context.Context, invocation deliveryInvocation, port *deliveryToolPort,
	executor backend.DeliveryInvocationParticipantRuntime) *binding.ParticipantDeliveryInvocationOutcomeV1 {
	returned, err := boundedCall(ctx, p, execution.Effect, p.supervision.Execution, func(ctx context.Context) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
		var detached binding.ParticipantDeliveryInvocationContextV1
		if encodeErr := encodeTo(invocation.context, &detached); encodeErr != nil {
			return binding.ParticipantDeliveryInvocationOutcomeV1{}, encodeErr
		}
		return executor.InvokeDelivery(ctx, detached, port)
	})
	if err != nil {
		return nil
	}
	raw, err := json.Marshal(returned)
	var outcome binding.ParticipantDeliveryInvocationOutcomeV1
	if err != nil || p.validator.CheckPortable("participant-delivery-invocation-outcome-v1", raw, snapshotLimits()) != nil || json.Unmarshal(raw, &outcome) != nil {
		return nil
	}
	return &outcome
}

// settleDeliveryInvocation commits the terminal invocation record without a snapshot change.
func (p *runtimeOwner) settleDeliveryInvocation(ctx context.Context, invocation deliveryInvocation, record provider.OperationRecord,
	outcome *binding.ParticipantDeliveryInvocationOutcomeV1, unresolved bool) error {
	state := stateIndeterminate
	if outcome != nil && !unresolved {
		state, _ = outcome.Status.Value()
	}
	result := settlement{state: state}
	if state != stateSucceeded {
		result.diagnostics = []portableDiagnostic{{Code: deliveryInvocationFailed, Domain: participantDomain, Address: pointerAddress(invocation.participant), Severity: severityError,
			Message: "The delivery invocation did not establish a successful terminal outcome."}}
	}
	terminal, event, err := p.terminalRecord(record, result)
	if err != nil {
		return err
	}
	data := provider.OperationData(terminal)
	payload := map[string]any{keyBinding: invocation.context, keyOutcome: nil}
	if outcome != nil {
		payload[keyOutcome] = outcome
	}
	if data.ParticipantResult, err = json.Marshal(map[string]any{keyContractID: deliveryInvocationContract, keyPayload: payload}); err != nil {
		return err
	}
	if terminal, err = provider.NewOperationRecord(data); err != nil {
		return err
	}
	return p.commitOperationOnly(ctx, terminal, event)
}

// settleDeliveryInvocationPayload records a missing outcome on a delivery
// invocation that settles. A terminal invocation always states its outcome.
func settleDeliveryInvocationPayload(data *provider.OperationRecordData) error {
	payload, ok := deliveryInvocationPayload(data.ParticipantResult)
	if !ok {
		return nil
	}
	if _, settled := payload[keyOutcome]; settled {
		return nil
	}
	payload[keyOutcome] = nil
	raw, err := json.Marshal(map[string]any{keyContractID: deliveryInvocationContract, keyPayload: payload})
	data.ParticipantResult = raw
	return err
}

// deliveryInvocationPayload decodes the payload of a delivery invocation record.
func deliveryInvocationPayload(result json.RawMessage) (map[string]any, bool) {
	var stored struct {
		Contract string         `json:"contract_id"`
		Payload  map[string]any `json:"payload"`
	}
	if result == nil || json.Unmarshal(result, &stored) != nil || stored.Contract != deliveryInvocationContract || stored.Payload == nil {
		return nil, false
	}
	return stored.Payload, true
}

// commitOperationOnly commits a terminal record and its audit. A changed
// revision is read again a bounded number of times.
func (p *runtimeOwner) commitOperationOnly(ctx context.Context, terminal provider.OperationRecord, event provider.AuditEvent) error {
	for range toolRevisionRetries {
		state, err := storeCall(ctx, p, p.store.LoadSnapshotState)
		if err != nil {
			return err
		}
		_, err = storeCall(ctx, p, func(ctx context.Context) (provider.SnapshotState, error) {
			return p.store.CommitTerminalOperation(ctx, provider.TerminalCommit{Snapshot: state.Snapshot, Record: terminal, Audit: &event, Mode: provider.OperationOnly, ExpectedRevision: state.Revision})
		})
		if !errors.Is(err, provider.ErrConflict) {
			return err
		}
	}
	return provider.ErrConflict
}

// deliveryOutcomeStatuses returns the terminal statuses of an action outcome.
func deliveryOutcomeStatuses() []string {
	return []string{stateSucceeded, stateFailed, statePartialSuccess, stateRejected, controlEffectWithheld}
}

// deliveryToolClaim decodes the v2 delivery tool-action claim of a manifest.
// It reports false when the manifest does not claim it.
func deliveryToolClaim(manifest binding.BackendManifestV2) (deliveryToolConfiguration, bool, error) {
	capabilities, _ := manifest.Capabilities.Value()
	raw, _ := capabilities.ParticipantRuntime.Value()
	if !declared(capabilities.ParticipantRuntime) {
		return deliveryToolConfiguration{}, false, nil
	}
	var runtime struct {
		Tools *struct {
			Versions      []string `json:"semantic_versions"`
			MaxActions    *int64   `json:"max_tool_actions_per_invocation"`
			MaxConcurrent int64    `json:"max_concurrent_tool_actions_per_invocation"`
		} `json:"invocation_tool_actions"`
		Offers []deliveryToolOffer `json:"execution_bindings"`
	}
	if err := json.Unmarshal(raw, &runtime); err != nil {
		return deliveryToolConfiguration{}, false, invalidCommand()
	}
	if runtime.Tools == nil || !slices.Contains(runtime.Tools.Versions, deliveryToolSemantics) {
		return deliveryToolConfiguration{}, false, nil
	}
	return deliveryToolConfiguration{maxActions: runtime.Tools.MaxActions, maxConcurrent: runtime.Tools.MaxConcurrent, offers: runtime.Offers}, true, nil
}
