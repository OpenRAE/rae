package control

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const mixedBindingContract = "mixed-backend-execution-binding-v1"

// mixedInvocation is the transient cursor of one portable mixed invocation.
// The retained operation record holds every accepted fact.
type mixedInvocation struct {
	native                                 *mixedRuntimeBackend
	identity                               Identity
	request                                binding.BackendOperationRequestV1
	ledger                                 provider.InvocationState
	original                               provider.OperationRecord
	remaining                              func() time.Duration
	state                                  string
	release                                *string
	outcome                                *binding.BackendOperationResponseV1
	postTime                               *binding.TimeRuntimeStateV1
	dispatched, effectsVerified, uncertain bool
	// nativeValidated records that an edge native result passed the
	// participant action boundary. Only then may delivery and observation publish.
	nativeValidated bool
	// action is the governed action carrier of an edge invocation. Its
	// native result passes the participant action boundary of this carrier.
	action runtimecontract.ParticipantActionRequest
}

func mixedAdmissionRefused() error {
	return fault.New(fault.Conflict, "runtime-mixed-admission-refused", nil)
}

func mixedEvidenceInvalid() error {
	return fault.New(fault.EvidenceIntegrity, "runtime-mixed-stage-invalid", nil)
}

// mixedSchemas applies the published schema defaults before the binding digest.
var mixedSchemas = sync.OnceValues(func() (*validation.Validator, error) { return validation.New(nil) }) //nolint:gochecknoglobals // The compiled contract schemas are immutable.

// mixedReference is the content-bound command of a shared operation request.
func mixedReference(native *mixedRuntimeBackend) (map[string]any, error) {
	schemas, err := mixedSchemas()
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(native.binding)
	if err != nil {
		return nil, err
	}
	defaulted, err := schemas.Defaulted(mixedBindingContract, raw, snapshotLimits())
	if err != nil {
		return nil, invalidTarget()
	}
	digest, err := commitmentOf(defaulted)
	if err != nil {
		return nil, err
	}
	id, _ := native.binding.BindingId.Value()
	return map[string]any{keyContractID: mixedBindingContract, keyArtifactID: id, keyDigest: digest}, nil
}

// mixedSubject gives the installed subject and the pin of its effect service.
func mixedSubject(native *mixedRuntimeBackend) (map[string]any, map[string]any) {
	subject, _ := native.document["subject"].(map[string]any)
	field := keyBridge
	if subject["kind"] == handoffKind {
		field = "transfer"
	}
	pin, _ := subject[field].(map[string]any)
	return subject, pin
}

// prepareMixedInvocation builds the request and admits the installed bridge
// before the claim. A refusal grants no claim and starts no effect.
func (p *runtimeOwner) prepareMixedInvocation(ctx context.Context, native *mixedRuntimeBackend, identity Identity,
	candidate provider.OperationRecord, baseline provider.SnapshotState) (*mixedInvocation, error) {
	if componentPresent(p.distributed) || p.generation < 1 {
		// A mixed invocation has no worker authority. It runs only in its owner.
		return nil, mixedAdmissionRefused()
	}
	raw, present := baseline.Snapshot.TimeModelState.Value()
	var timeState binding.TimeRuntimeStateV1
	if !present || len(raw) == 0 || string(raw) == jsonNull || json.Unmarshal(raw, &timeState) != nil {
		return nil, provider.ErrConflict
	}
	state, err := p.mixedRuntime.state(baseline.Snapshot)
	if err != nil {
		return nil, err
	}
	composition, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	request, err := p.mixedRequest(candidate, native, baseline.Revision)
	if err != nil {
		return nil, err
	}
	var declared binding.MixedBackendExecutionBindingV1
	if err = encodeTo(native.binding, &declared); err != nil {
		return nil, err
	}
	m := &mixedInvocation{native: native, identity: identity, request: request, remaining: beginProviderBudget(p.supervision.Execution), state: stateIndeterminate}
	m.ledger = provider.InvocationState{Request: request, Reserved: true, MixedBinding: &declared, MixedTime: &timeState, MixedComposition: composition}
	response, err := p.admitMixed(ctx, m)
	if err != nil {
		return nil, mixedAdmissionRefused()
	}
	m.ledger.Responses = []binding.BackendOperationResponseV1{response}
	return m, nil
}

func (p *runtimeOwner) mixedRequest(record provider.OperationRecord, native *mixedRuntimeBackend, revision int64) (binding.BackendOperationRequestV1, error) {
	receipt := record.Receipt()
	id, _ := receipt.OperationId.Value()
	authority, _ := receipt.Context.Value()
	_, pin := mixedSubject(native)
	reference, err := mixedReference(native)
	if err != nil {
		return binding.BackendOperationRequestV1{}, err
	}
	budget := p.supervision.Execution.Milliseconds()
	document := map[string]any{
		keySchemaVersion: "backend-operation-request/v1",
		keyBinding: map[string]any{
			keyOperationID: id, keyInvocationID: operationID(), keyAttemptID: operationID(),
			"worker_id": "local:" + p.deployment, "deployment_id": p.deployment, "owner_generation": p.generation,
			keyExecutionGeneration: 1, "backend_id": pin["service_ref"], "baseline_revision": string(decimal(revision)),
			"context": authority, "effect_scope": map[string]any{keyKind: "target-run", "addresses": []string{}, "independence": nil},
		},
		"command": reference, "requirement_refs": []any{},
		keyRequiredGuarantees: extendGuarantees(extendGuarantees(nil, p.guarantees...), "effect-observation", "cessation-evidence"),
		keyBudget:             map[string]any{keyOriginID: operationID(), keyStartedAt: referenceTimestamp(clock.Read(p.clock)), keyLimitMS: budget, keyRemainingMS: budget},
	}
	var request binding.BackendOperationRequestV1
	err = encodeTo(document, &request)
	return request, err
}

// mixedCall runs one foreign call under the invocation budget. A timeout of
// an effect-bearing call leaves the invocation uncertain.
//
//nolint:ireturn // The generic call returns the result type of its caller.
func mixedCall[T any](ctx context.Context, p *runtimeOwner, m *mixedInvocation, lane execution.Lane, limit time.Duration,
	uncertainOnTimeout bool, f func(context.Context) (T, error)) (T, error) {
	budget := m.remaining()
	if limit > 0 {
		budget = min(budget, limit)
	}
	var zero T
	if budget = budget.Truncate(time.Millisecond); budget <= 0 {
		m.uncertain = m.uncertain || uncertainOnTimeout
		return zero, context.DeadlineExceeded
	}
	out, err := boundedCall(ctx, p, lane, budget, f)
	if errors.Is(err, context.DeadlineExceeded) && uncertainOnTimeout {
		m.uncertain = true
	}
	return out, err
}

// mixedAdmissionContext joins backend admission to the installed binding set.
type mixedAdmissionContext struct {
	*mixedRuntimeContext
	providerAdmissionContext

	profile  []byte
	bindings [][]byte
}

func (c mixedAdmissionContext) MixedProfile() []byte    { return c.profile }
func (c mixedAdmissionContext) MixedBindings() [][]byte { return c.bindings }

// admitMixed confirms the installed binding and the bridge willingness.
func (p *runtimeOwner) admitMixed(ctx context.Context, m *mixedInvocation) (binding.BackendOperationResponseV1, error) {
	bridge := m.native.provider
	admit := p.supervision.Admission
	installed, err := mixedCall(ctx, p, m, execution.Effect, admit, true, bridge.ExecutionBinding)
	if err != nil || !sameWire(installed, m.native.binding) {
		return binding.BackendOperationResponseV1{}, invalidCommand()
	}
	caps, err := mixedCall(ctx, p, m, execution.Control, admit, true, bridge.OperationCapabilities)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	var detached binding.BackendOperationRequestV1
	if err = encodeTo(m.request, &detached); err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	response, err := mixedCall(ctx, p, m, execution.Control, admit, true, func(ctx context.Context) (binding.BackendOperationResponseV1, error) {
		return bridge.CheckOperation(ctx, detached)
	})
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	requestBody, err := json.Marshal(m.request)
	if err != nil || p.validator.CheckPortable("backend-operation-request-v1", requestBody, snapshotLimits()) != nil {
		return binding.BackendOperationResponseV1{}, invalidCommand()
	}
	willing, err := p.checkProviderWillingness(requestBody, caps, response, providerCommand{})
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	authority := mixedAdmissionContext{mixedRuntimeContext: p.mixedRuntime.context, profile: p.mixedRuntime.profile.JSON(),
		request: requestBody}
	if authority.capabilities, err = json.Marshal(caps); err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	if authority.response, err = json.Marshal(willing.response); err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	for _, installed := range p.mixedRuntime.backends {
		body, marshalErr := json.Marshal(installed.binding)
		if marshalErr != nil {
			return binding.BackendOperationResponseV1{}, marshalErr
		}
		authority.bindings = append(authority.bindings, body)
	}
	body, err := json.Marshal(m.native.binding)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	if _, err = p.validator.Validate(mixedBindingContract, body, snapshotLimits(), authority); err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	return willing.response, nil
}

// currentMixed reloads the retained record of an invocation and requires its
// original authority.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) currentMixed(ctx context.Context, m *mixedInvocation) (provider.OperationRecord, error) {
	current, err := p.currentProviderClaim(ctx, m.original)
	if err != nil {
		return nil, err
	}
	invocation := provider.OperationData(current).Invocation
	bound, _ := m.request.Binding.Value()
	generation, _ := bound.OwnerGeneration.Value()
	if invocation == nil || !sameWire(invocation.Request, m.request) || !sameWire(invocation.MixedBinding, m.ledger.MixedBinding) ||
		generation.String() != string(decimal(p.generation)) {
		return nil, provider.ErrConflict
	}
	m.ledger = *invocation
	return current, nil
}

// persistMixed retains one invocation change under the owner mutation.
func (p *runtimeOwner) persistMixed(ctx context.Context, m *mixedInvocation, change func(*provider.InvocationState) error) error {
	p.mutation.Lock()
	defer p.mutation.Unlock()
	ctx = context.WithoutCancel(ctx)
	current, err := p.currentMixed(ctx, m)
	if err != nil {
		return err
	}
	data := provider.OperationData(current)
	if err = change(data.Invocation); err != nil {
		return err
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return err
	}
	if err = p.updateProviderRecord(ctx, baseline, current, data); err != nil {
		return err
	}
	_, err = p.currentMixed(ctx, m)
	return err
}

func (p *runtimeOwner) acceptMixedResponse(ctx context.Context, m *mixedInvocation, response binding.BackendOperationResponseV1) error {
	if admission.CheckTransport(response, snapshotLimits()) != nil {
		return invalidCommand()
	}
	return p.persistMixed(ctx, m, func(invocation *provider.InvocationState) error {
		if !appendProviderResponse(invocation, response) {
			return provider.ErrConflict
		}
		return nil
	})
}

// runMixedInvocation consumes the grant once and collects independent stage
// evidence. The owning path publishes the result.
func (p *runtimeOwner) runMixedInvocation(ctx context.Context, m *mixedInvocation) {
	if _, err := p.currentMixed(ctx, m); err != nil {
		m.state = stateIndeterminate
		m.uncertain = true
	} else if err = p.coordinateAndDispatchMixed(ctx, m); err != nil {
		// A consumed or timed-out grant keeps its reservation and evidence.
		m.state = stateFailed
		if m.dispatched || m.uncertain {
			m.state = stateIndeterminate
		}
	}
	if !m.dispatched && !m.uncertain {
		m.confirmNoDispatch()
	}
}

// coordinateAndDispatchMixed admits the running invocation, coordinates its
// time and dispatches it when coordination proceeds.
func (p *runtimeOwner) coordinateAndDispatchMixed(ctx context.Context, m *mixedInvocation) error {
	if !p.admitMixedRunning(ctx, m, true) {
		return nil
	}
	proceed, err := p.coordinateMixed(ctx, m)
	if err != nil || !proceed {
		return err
	}
	return p.dispatchMixed(ctx, m)
}

func (m *mixedInvocation) confirmNoDispatch() {
	release, err := commitmentOf(map[string]any{keyRequest: m.request, "effect": "not-dispatched"})
	if err == nil {
		m.release = &release
	}
}

// admitMixedRunning re-establishes bridge willingness for a running claim.
func (p *runtimeOwner) admitMixedRunning(ctx context.Context, m *mixedInvocation, uncertainState bool) bool {
	cancelled := func() bool {
		m.state = stateCancelled
		if uncertainState && m.uncertain {
			m.state = stateIndeterminate
		}
		return false
	}
	response, err := p.admitMixed(ctx, m)
	if err == nil {
		err = p.acceptMixedResponse(ctx, m, response)
	}
	if err != nil {
		m.state = stateCancelled
		if m.uncertain {
			m.state = stateIndeterminate
		}
		return false
	}
	current, err := p.currentMixed(ctx, m)
	if err != nil {
		return cancelled()
	}
	state, _ := current.Status().State.Value()
	stopped, err := storeCall(ctx, p, p.store.EffectAdmissionStopped)
	if err != nil || stopped || state != stateRunning {
		return cancelled()
	}
	if stopped, err = p.directory.effectAdmissionStopped(ctx, p); err != nil || stopped {
		return cancelled()
	}
	return true
}

// timeReadback reads the trusted clock and requires the committed time cut.
func (p *runtimeOwner) mixedTimeReadback(ctx context.Context, m *mixedInvocation) (binding.TimeRuntimeStateV1, error) {
	current, err := p.loadSnapshot(ctx)
	if err != nil {
		return binding.TimeRuntimeStateV1{}, err
	}
	detached, err := isolatedSnapshot(current.Snapshot)
	if err != nil {
		return binding.TimeRuntimeStateV1{}, err
	}
	value, err := mixedCall(ctx, p, m, execution.Effect, p.supervision.Observation, true, func(ctx context.Context) (binding.TimeRuntimeStateV1, error) {
		return m.native.time.State(ctx, detached)
	})
	if err != nil {
		return binding.TimeRuntimeStateV1{}, err
	}
	raw, err := json.Marshal(value)
	if err != nil || p.validator.CheckPortable("time-runtime-state-v1", raw, snapshotLimits()) != nil {
		return binding.TimeRuntimeStateV1{}, invalidCommand()
	}
	committed, _ := current.Snapshot.TimeModelState.Value()
	var expected binding.TimeRuntimeStateV1
	if json.Unmarshal(committed, &expected) != nil || !sameWire(value, expected) {
		return binding.TimeRuntimeStateV1{}, mixedEvidenceInvalid()
	}
	return value, nil
}

// coordinateMixed requests the time grant. Only an ordered grant permits dispatch.
func (p *runtimeOwner) coordinateMixed(ctx context.Context, m *mixedInvocation) (bool, error) {
	readback, err := p.mixedTimeReadback(ctx, m)
	if err != nil {
		return false, err
	}
	if !sameWire(&readback, m.ledger.MixedTime) {
		return false, provider.ErrConflict
	}
	var request binding.BackendOperationRequestV1
	var timeState binding.TimeRuntimeStateV1
	if err = encodeTo(m.request, &request); err != nil {
		return false, err
	}
	if err = encodeTo(m.ledger.MixedTime, &timeState); err != nil {
		return false, err
	}
	grant, err := mixedCall(ctx, p, m, execution.Effect, p.supervision.Admission, true, func(ctx context.Context) (binding.MixedBackendStageReportV1, error) {
		return m.native.coordinator.Grant(ctx, request, timeState)
	})
	if err != nil {
		return false, err
	}
	subject, _ := mixedSubject(m.native)
	timeBinding, _ := subject["time"].(map[string]any)
	if err = p.retainMixedStage(ctx, m, grant, timeBinding["coordinator"], "time-grant"); err != nil {
		return false, err
	}
	if stage := mixedStage(grant); stage["comparison"] != "ordered" {
		m.state = stateFailed
		return false, nil
	}
	return p.admitMixedRunning(ctx, m, false), nil
}

// dispatchMixed starts the bridge once and collects its stages.
func (p *runtimeOwner) dispatchMixed(ctx context.Context, m *mixedInvocation) error {
	if _, err := p.currentMixed(ctx, m); err != nil {
		return err
	}
	var detached binding.BackendOperationRequestV1
	if err := encodeTo(m.request, &detached); err != nil {
		return err
	}
	m.dispatched = true
	acknowledgement, err := mixedCall(ctx, p, m, execution.Effect, 0, true, func(ctx context.Context) (binding.BackendOperationResponseV1, error) {
		return m.native.provider.StartOperation(ctx, detached)
	})
	if err != nil {
		return err
	}
	if err = p.acceptMixedResponse(ctx, m, acknowledgement); err != nil {
		return err
	}
	message, ok := supervisionResponseMessage(acknowledgement)
	if !ok || message.Kind != responseAcknowledgement {
		return invalidCommand()
	}
	if message.Disposition == stateAccepted {
		return p.collectMixedStages(ctx, m)
	}
	return nil
}

// collectMixedStages observes the shared outcome through retained controls and
// collects the bridge and reader stages with the last observation control.
func (p *runtimeOwner) collectMixedStages(ctx context.Context, m *mixedInvocation) error {
	attempt := providerAttempt{command: providerCommand{budget: p.supervision.Execution}, request: m.request, remaining: m.remaining}
	outcome, err := p.observeProviderOutcome(ctx, m.identity, attempt, m.original)
	if err != nil {
		m.uncertain = m.uncertain || errors.Is(err, context.DeadlineExceeded) || m.remaining() <= 0
		return err
	}
	if _, err = p.currentMixed(ctx, m); err != nil {
		return err
	}
	m.outcome = &outcome
	request, response, err := detachProviderEvidence(m.request, outcome)
	if err != nil {
		return err
	}
	verified, err := mixedCall(ctx, p, m, execution.Effect, p.supervision.Observation, true, func(ctx context.Context) (bool, error) {
		return m.native.evidence.ValidateEffects(ctx, request, response)
	})
	m.effectsVerified = err == nil && verified
	control, err := m.observationControl()
	if err != nil {
		return err
	}
	reports, err := mixedCall(ctx, p, m, execution.Control, p.supervision.Observation, true, func(ctx context.Context) ([]binding.MixedBackendStageReportV1, error) {
		return m.native.provider.StageReports(ctx, control)
	})
	if err != nil {
		return err
	}
	if len(reports) > 64 {
		return invalidCommand()
	}
	subject, producer := mixedSubject(m.native)
	kind := executionPhase
	if subject["kind"] == handoffKind {
		kind = handoffKind
	}
	for _, report := range reports {
		if err = p.retainMixedStage(ctx, m, report, producer, kind); err != nil {
			return err
		}
	}
	if err = p.readMixedStages(ctx, m, reports); err != nil {
		return err
	}
	return p.settleMixedStages(ctx, m)
}

// observationControl gives the last retained automatic observation control.
func (m *mixedInvocation) observationControl() (binding.BackendOperationControlV1, error) {
	for _, control := range slices.Backward(m.ledger.Controls) {
		id, _ := control.ControlId.Value()
		action, _ := control.Action.Value()
		for _, automatic := range m.ledger.Automatic {
			if automatic == id && action == string(Observe) {
				var detached binding.BackendOperationControlV1
				return detached, encodeTo(control, &detached)
			}
		}
	}
	return binding.BackendOperationControlV1{}, provider.ErrConflict
}

// readMixedStages reads the delivery, observation or owner stages. An
// unavailable reader stops collection and adds no stage.
func (p *runtimeOwner) readMixedStages(ctx context.Context, m *mixedInvocation, reports []binding.MixedBackendStageReportV1) error {
	subject, _ := mixedSubject(m.native)
	if len(reports) == 0 || subject["kind"] == edgeKind && mixedStage(reports[0])[keyStatus] == stateFailed {
		return nil
	}
	readers := mixedStageReaders(subject)
	control, err := m.observationControl()
	if err != nil {
		return err
	}
	for _, item := range readers {
		read, err := p.readMixedStage(ctx, m, item, control)
		if err != nil || !read {
			return err
		}
	}
	return nil
}

// mixedStageReader is one pinned stage reader and the stage it reads.
type mixedStageReader struct {
	pin  any
	kind string
}

// mixedStageReaders lists the readers of the binding subject: the owner
// readback of a handoff, or the delivery and optional observation of an edge.
func mixedStageReaders(subject map[string]any) []mixedStageReader {
	if subject["kind"] != edgeKind {
		return []mixedStageReader{{subject["owner_reader"], "owner-readback"}}
	}
	readers := []mixedStageReader{{subject["delivery_reader"], mixedDeliveryStage}}
	if subject["observation_reader"] != nil {
		readers = append(readers, mixedStageReader{subject["observation_reader"], mixedObservationStage})
	}
	return readers
}

// readMixedStage reads one stage and retains its report. It reports false
// when the reader is unavailable: such a reader adds no stage fact, and
// settlement decides the state.
func (p *runtimeOwner) readMixedStage(ctx context.Context, m *mixedInvocation, item mixedStageReader, control binding.BackendOperationControlV1) (bool, error) {
	pin, _ := item.pin.(map[string]any)
	reference, _ := pin["service_ref"].(string)
	service := m.native.readers[reference]
	if !componentPresent(service) {
		return false, provider.ErrConflict
	}
	var detached binding.BackendOperationControlV1
	if err := encodeTo(control, &detached); err != nil {
		return false, err
	}
	report, readErr := mixedCall(ctx, p, m, execution.Control, p.supervision.Observation, item.kind != mixedObservationStage, func(ctx context.Context) (binding.MixedBackendStageReportV1, error) {
		return service.ReadStage(ctx, detached)
	})
	if readErr != nil {
		return false, nil //nolint:nilerr // An unavailable reader adds no stage fact; settlement decides the state.
	}
	return true, p.retainMixedStage(ctx, m, report, pin, item.kind)
}

// settleMixedStages takes the post-effect time readback and the contract
// stage model. Only a verified, certain, matching proposal settles.
func (p *runtimeOwner) settleMixedStages(ctx context.Context, m *mixedInvocation) error {
	if readback, err := p.mixedTimeReadback(ctx, m); err == nil {
		m.postTime = &readback
		if err = p.persistMixed(ctx, m, func(invocation *provider.InvocationState) error {
			invocation.MixedPostTime = &readback
			return nil
		}); err != nil {
			return err
		}
	}
	m.state = stateIndeterminate
	if m.outcome == nil || !m.effectsVerified || m.uncertain {
		return nil
	}
	var message providerOutcome
	body, _ := m.outcome.Message.Value()
	if json.Unmarshal(body, &message) != nil || message.State != stateSucceeded && message.State != stateFailed ||
		p.checkMixedStages(m, m.ledger.Responses, m.ledger.MixedReports) != nil {
		return nil //nolint:nilerr // An unverified outcome or stage set keeps the invocation indeterminate.
	}
	// The stage model accepts a proposed success or failure only when the
	// stages and trusted readbacks establish the same state.
	effects, err := transportObject(message.Effects)
	if err != nil {
		return nil //nolint:nilerr // Unreadable effects keep the invocation indeterminate.
	}
	release, err := commitmentOf(effects)
	if err != nil {
		return nil //nolint:nilerr // An unbound effect commitment keeps the invocation indeterminate.
	}
	m.state, m.release = message.State, &release
	return nil
}

// mixedStageContext supplies one invocation transcript to the stage model.
type mixedStageContext struct {
	request, binding             []byte
	responses, controls, reports [][]byte
	snapshot                     admission.MixedBackendStageSnapshot
}

func (c mixedStageContext) OperationRequest() []byte     { return c.request }
func (c mixedStageContext) OperationResponses() [][]byte { return c.responses }
func (c mixedStageContext) OperationControls() [][]byte  { return c.controls }
func (c mixedStageContext) MixedStageBinding() []byte    { return c.binding }
func (c mixedStageContext) MixedStageReports() [][]byte  { return c.reports }
func (c mixedStageContext) MixedStageSnapshot() admission.MixedBackendStageSnapshot {
	return c.snapshot
}

func encodedRows[T any](rows []T) ([][]byte, error) {
	out := make([][]byte, 0, len(rows))
	for _, row := range rows {
		raw, err := json.Marshal(row)
		if err != nil {
			return nil, err
		}
		out = append(out, raw)
	}
	return out, nil
}

// checkMixedStages validates the stage transcript against the binding, the
// trusted time model, the committed time and composition cut.
func (p *runtimeOwner) checkMixedStages(m *mixedInvocation, responses []binding.BackendOperationResponseV1, reports []binding.MixedBackendStageReportV1) error {
	if len(reports) == 0 {
		return mixedEvidenceInvalid()
	}
	subject, _ := mixedSubject(m.native)
	timeBinding, _ := subject["time"].(map[string]any)
	ref, _ := timeBinding["time_model_ref"].(string)
	digest, _ := timeBinding["time_model_digest"].(string)
	model, known := p.mixedRuntime.context.snapshot.TimeModels[ref]
	if !known {
		return mixedEvidenceInvalid()
	}
	c := mixedStageContext{snapshot: admission.MixedBackendStageSnapshot{TimeModelRef: ref, TimeModelDigest: digest, TimeModel: model, CompositionState: m.ledger.MixedComposition}}
	var err error
	if c.snapshot.TimeState, err = p.timeStateValue(m.ledger.MixedTime); err != nil {
		return err
	}
	if m.postTime != nil {
		if c.snapshot.PostTimeState, err = p.timeStateValue(m.postTime); err != nil {
			return err
		}
	}
	if c.request, err = json.Marshal(m.request); err != nil {
		return err
	}
	if c.binding, err = json.Marshal(m.ledger.MixedBinding); err != nil {
		return err
	}
	if c.responses, err = encodedRows(responses); err != nil {
		return err
	}
	if c.controls, err = encodedRows(m.ledger.Controls); err != nil {
		return err
	}
	if c.reports, err = encodedRows(reports); err != nil {
		return err
	}
	_, err = p.validator.Validate("mixed-backend-stage-report-v1", c.reports[len(c.reports)-1], snapshotLimits(), c)
	return err
}

func (p *runtimeOwner) timeStateValue(state *binding.TimeRuntimeStateV1) (validation.Value, error) {
	raw, err := json.Marshal(state)
	if err != nil {
		return validation.Value{}, err
	}
	return p.validator.Validate("time-runtime-state-v1", raw, snapshotLimits(), nil)
}

func mixedStage(report binding.MixedBackendStageReportV1) map[string]any {
	raw, _ := report.Stage.Value()
	stage, _ := transportObject(raw)
	return stage
}

// nonOutcomeResponses returns the readable responses that are not outcomes.
func nonOutcomeResponses(all []binding.BackendOperationResponseV1) []binding.BackendOperationResponseV1 {
	var responses []binding.BackendOperationResponseV1
	for _, response := range all {
		if message, ok := supervisionResponseMessage(response); ok && message.Kind != responseOutcome {
			responses = append(responses, response)
		}
	}
	return responses
}

// retainMixedStage retains one stage report from its installed producer. A
// proposed outcome cannot block retention, and a retransmission is idempotent.
func (p *runtimeOwner) retainMixedStage(ctx context.Context, m *mixedInvocation, report binding.MixedBackendStageReportV1, producer any, kind string) error {
	stage := mixedStage(report)
	if stage == nil || !sameWire(stage["producer"], producer) || stage["stage"] != kind || admission.CheckTransport(report, snapshotLimits()) != nil {
		return mixedEvidenceInvalid()
	}
	var normalized binding.MixedBackendStageReportV1
	if err := encodeTo(report, &normalized); err != nil {
		return mixedEvidenceInvalid()
	}
	return p.persistMixed(ctx, m, func(invocation *provider.InvocationState) error {
		if slices.ContainsFunc(invocation.MixedReports, func(prior binding.MixedBackendStageReportV1) bool { return sameWire(prior, normalized) }) {
			return nil
		}
		responses := nonOutcomeResponses(invocation.Responses)
		reports := append(append([]binding.MixedBackendStageReportV1{}, invocation.MixedReports...), normalized)
		m.ledger = *invocation
		if err := p.checkMixedStages(m, responses, reports); err != nil {
			return mixedEvidenceInvalid()
		}
		invocation.MixedReports = reports
		return nil
	})
}

// operationProvider resolves the provider of a retained invocation. A mixed
// invocation uses only the bridge or transfer service of its original
// installed binding, never the target provider.
//
//nolint:ireturn // The provider is a backend port.
func (p *runtimeOwner) operationProvider(request binding.BackendOperationRequestV1) backend.OperationProvider {
	command, _ := request.Command.Value()
	if contract, _ := command.ContractId.Value(); contract != mixedBindingContract {
		return p.target.components.Operations
	}
	if p.mixedRuntime == nil {
		return nil
	}
	id, _ := command.ArtifactId.Value()
	native := p.mixedRuntime.backends[id]
	if native == nil {
		return nil
	}
	reference, err := mixedReference(native)
	bound, boundErr := transportObject(command)
	if err != nil || boundErr != nil || !sameWire(reference, bound) {
		return nil
	}
	return native.provider
}
