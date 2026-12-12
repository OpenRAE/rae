package control

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/delivery"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type supervisionProposal struct {
	operation, id string
	action        SupervisionAction
	carrier       *binding.BackendOperationControlV1
	automatic     bool
}

type admittedSupervision struct {
	control   binding.BackendOperationControlV1
	request   binding.BackendOperationRequestV1
	remaining func() time.Duration
	local     bool
}

type supervisionMessage struct {
	Kind        string `json:"kind"`
	ControlID   string `json:"control_id"`
	Disposition string `json:"disposition"`
}

func (p *runtimeOwner) SuperviseOperation(ctx context.Context, identity Identity, request SupervisionRequest) (binding.BackendOperationControlV1, error) {
	return valueFree(p.superviseOperation(ctx, identity, request))
}

func (p *runtimeOwner) superviseOperation(ctx context.Context, identity Identity, request SupervisionRequest) (binding.BackendOperationControlV1, error) {
	return p.supervise(ctx, identity, supervisionProposal{operation: request.OperationID, id: request.ControlID, action: request.Action})
}

func (p *runtimeOwner) SubmitOperationControl(ctx context.Context, identity Identity, control binding.BackendOperationControlV1) (binding.BackendOperationControlV1, error) {
	return valueFree(p.submitOperationControl(ctx, identity, control))
}

func (p *runtimeOwner) submitOperationControl(ctx context.Context, identity Identity, control binding.BackendOperationControlV1) (binding.BackendOperationControlV1, error) {
	var detached binding.BackendOperationControlV1
	if admission.CheckTransport(control, snapshotLimits()) != nil || encodeTo(control, &detached) != nil {
		return binding.BackendOperationControlV1{}, invalidCommand()
	}
	bound, _ := detached.Binding.Value()
	operation, _ := bound.OperationId.Value()
	id, _ := detached.ControlId.Value()
	action, _ := detached.Action.Value()
	return p.supervise(ctx, identity, supervisionProposal{operation: operation, id: id, action: SupervisionAction(action), carrier: &detached})
}

func (p *runtimeOwner) authorizeSupervisor(ctx context.Context, identity Identity) error {
	if err := p.authorize(ctx, identity, "operation_supervision"); err != nil {
		return err
	}
	if !slices.Contains(identityScopes(identity), operatorScope) {
		return supervisionForbidden()
	}
	return nil
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) invocationForSupervision(ctx context.Context, identity Identity, operation string) (provider.OperationRecord, *provider.InvocationState, error) {
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return nil, nil, err
	}
	record := retainedOperationAt(records, operation)
	if record == nil {
		return nil, nil, fault.New(fault.NotFound, "runtime-supervision-operation-not-found", nil)
	}
	scope := record.AdmissionContext()
	visible := identityScopes(identity)
	if scope.TargetScope != p.targetRef() || scope.RunScope != p.scope ||
		slices.ContainsFunc(scope.AuthorizationScope, func(subject string) bool {
			return strings.HasPrefix(subject, "participant-control:") && !slices.Contains(visible, subject)
		}) {
		return nil, nil, supervisionForbidden()
	}
	return record, provider.OperationData(record).Invocation, nil
}

func (p *runtimeOwner) supervise(ctx context.Context, identity Identity, proposal supervisionProposal) (binding.BackendOperationControlV1, error) {
	if !validReference(proposal.operation) || !validReference(proposal.id) ||
		proposal.action != Observe && proposal.action != Cancel && proposal.action != Reconcile {
		return binding.BackendOperationControlV1{}, invalidCommand()
	}
	if !proposal.automatic {
		if err := p.authorizeSupervisor(ctx, identity); err != nil {
			return binding.BackendOperationControlV1{}, err
		}
	} else if proposal.action != Observe {
		return binding.BackendOperationControlV1{}, supervisionForbidden()
	}
	admitted, err := p.admitSupervision(ctx, identity, proposal)
	if err != nil || admitted.remaining == nil {
		return admitted.control, err
	}
	defer func() {
		p.mutation.Lock()
		p.supervising--
		p.mutation.Unlock()
	}()
	return admitted.control, p.deliverSupervision(ctx, identity, admitted)
}

func (p *runtimeOwner) admitSupervision(ctx context.Context, identity Identity, proposal supervisionProposal) (admittedSupervision, error) {
	p.mutation.Lock()
	defer p.mutation.Unlock()
	original, invocation, err := p.invocationForSupervision(ctx, identity, proposal.operation)
	if err != nil {
		return admittedSupervision{}, err
	}
	if invocation == nil {
		return admittedSupervision{}, provider.ErrConflict
	}
	if proposal.automatic && (original.AdmissionContext().ActorID != identity.ActorRef() ||
		!slices.Equal(original.AdmissionContext().AuthorizationScope, identityScopes(identity))) {
		return admittedSupervision{}, supervisionForbidden()
	}
	index := slices.IndexFunc(invocation.Controls, func(previous binding.BackendOperationControlV1) bool {
		id, _ := previous.ControlId.Value()
		return id == proposal.id
	})
	if index >= 0 {
		previous := invocation.Controls[index]
		if !sameSupervisionIntent(previous, identity, proposal) {
			return admittedSupervision{}, provider.ErrConflict
		}
		return admittedSupervision{control: previous}, nil
	}
	return p.retainSupervision(ctx, identity, proposal, original, invocation)
}

func (p *runtimeOwner) retainSupervision(ctx context.Context, identity Identity, proposal supervisionProposal,
	original provider.OperationRecord, invocation *provider.InvocationState) (admittedSupervision, error) {
	control, err := p.newSupervisionControl(identity, proposal, invocation.Request)
	if err != nil {
		return admittedSupervision{}, err
	}
	remaining, err := p.supervisionBudget(control)
	if err != nil {
		return admittedSupervision{}, err
	}
	admitted := admittedSupervision{control: control, request: invocation.Request}
	delivery := invocation.Consumed && invocation.Reserved && !invocation.Native
	admitted.local = delivery && !componentPresent(p.distributed)
	if delivery && !p.supervisionDeliveryAvailable(invocation, admitted.local) {
		return admittedSupervision{}, provider.ErrConflict
	}
	grant := workerControlKey{proposal.operation, proposal.id}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return admittedSupervision{}, err
	}
	candidate, err := supervisionCandidate(original, proposal, control, admitted.local)
	if err != nil {
		return admittedSupervision{}, err
	}
	if delivery && !admitted.local && !p.reserveWorkerControl(grant, remaining) {
		return admittedSupervision{}, provider.ErrConflict
	}
	retained, err := p.persistSupervision(ctx, baseline, original, candidate, identity.ActorRef())
	if err != nil {
		p.controlCuts.Delete(grant)
		return admittedSupervision{}, err
	}
	state, _ := retained.Status().State.Value()
	if proposal.action == Cancel && state == stateAccepted && !invocation.Consumed {
		_, err := p.commit(ctx, baseline, retained, settlement{state: stateCancelled})
		return admitted, err
	}
	if delivery {
		p.supervising++
		admitted.remaining = remaining
	}
	return admitted, nil
}

func (p *runtimeOwner) supervisionDeliveryAvailable(invocation *provider.InvocationState, local bool) bool {
	if local {
		return componentPresent(p.operationProvider(invocation.Request))
	}
	return invocation.Delivery != nil
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func supervisionCandidate(original provider.OperationRecord, proposal supervisionProposal, control binding.BackendOperationControlV1, local bool) (provider.OperationRecord, error) {
	data := provider.OperationData(original)
	data.Invocation.Controls = append(data.Invocation.Controls, control)
	if proposal.automatic {
		data.Invocation.Automatic = append(data.Invocation.Automatic, proposal.id)
	}
	if local {
		data.Invocation.Delivered = append(data.Invocation.Delivered, proposal.id)
	}
	return provider.NewOperationRecord(data)
}

func sameSupervisionIntent(control binding.BackendOperationControlV1, identity Identity, proposal supervisionProposal) bool {
	actor, _ := control.ActorId.Value()
	scope, _ := control.AuthorizationScope.Value()
	action, _ := control.Action.Value()
	return actor == identity.ActorRef() && slices.Equal(scope, identityScopes(identity)) && action == string(proposal.action) &&
		(proposal.carrier == nil || sameSupervisionCarrier(control, *proposal.carrier))
}

func sameSupervisionCarrier(left, right binding.BackendOperationControlV1) bool {
	expected, err := delivery.ControlDigest(left)
	actual, actualErr := delivery.ControlDigest(right)
	return err == nil && actualErr == nil && expected == actual
}

var supervisionSchemas = sync.OnceValues(func() (*validation.Validator, error) { return validation.New(nil) }) //nolint:gochecknoglobals // The compiled contract schemas are immutable.

func supervisionRequestDigest(request binding.BackendOperationRequestV1) (string, error) {
	raw, err := json.Marshal(request)
	if err != nil {
		return "", err
	}
	projection, err := delivery.ProjectRequest(raw)
	return projection.Digest, err
}

func (p *runtimeOwner) newSupervisionControl(identity Identity, proposal supervisionProposal, request binding.BackendOperationRequestV1) (binding.BackendOperationControlV1, error) {
	requestDigest, err := supervisionRequestDigest(request)
	if err != nil {
		return binding.BackendOperationControlV1{}, err
	}
	bound, _ := request.Binding.Value()
	if proposal.carrier != nil {
		incoming, _ := proposal.carrier.Binding.Value()
		incomingDigest, _ := proposal.carrier.RequestDigest.Value()
		expected, bindErr := delivery.BindingDigest(bound)
		actual, carrierErr := delivery.BindingDigest(incoming)
		if bindErr != nil || carrierErr != nil || expected != actual || incomingDigest != requestDigest ||
			!sameSupervisionIntent(*proposal.carrier, identity, proposal) {
			return binding.BackendOperationControlV1{}, supervisionForbidden()
		}
		return *proposal.carrier, nil
	}
	var control binding.BackendOperationControlV1
	limit := p.supervision.Observation.Milliseconds()
	err = encodeTo(map[string]any{
		keySchemaVersion: "backend-operation-control/v1",
		keyBinding:       bound, "request_digest": requestDigest, "control_id": proposal.id,
		"actor_id": identity.ActorRef(), keyAuthorizationScope: identityScopes(identity), keyAction: proposal.action,
		keyBudget: map[string]any{
			keyOriginID: "control:" + operationID(), keyStartedAt: referenceTimestamp(clock.Read(p.clock)),
			keyLimitMS: limit, keyRemainingMS: limit,
		},
	}, &control)
	return control, err
}

func (p *runtimeOwner) supervisionBudget(control binding.BackendOperationControlV1) (func() time.Duration, error) {
	budget, _ := control.Budget.Value()
	text, _ := budget.StartedAt.Value()
	started, err := time.Parse(time.RFC3339Nano, text)
	limit, _ := budget.LimitMs.Value()
	remaining, _ := budget.RemainingMs.Value()
	limitMS, limitErr := limit.Int64()
	remainingMS, remainingErr := remaining.Int64()
	if err != nil || limitErr != nil || remainingErr != nil || limitMS <= 0 || remainingMS <= 0 ||
		remainingMS > limitMS || limitMS > p.supervision.Observation.Milliseconds() {
		return nil, invalidCommand()
	}
	elapsed := clock.Read(p.clock).Sub(started)
	left := min(time.Duration(remainingMS)*time.Millisecond, time.Duration(limitMS)*time.Millisecond-elapsed)
	if elapsed < 0 || left < time.Millisecond {
		return nil, fault.New(fault.Conflict, "runtime-control-budget-unavailable", nil)
	}
	spent := clock.StartElapsed()
	return func() time.Duration { return left - spent() }, nil
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) persistSupervision(ctx context.Context, baseline provider.SnapshotState,
	previous, next provider.OperationRecord, actor string) (provider.OperationRecord, error) {
	return p.persistInvocation(ctx, baseline, previous, next, invocationAudit(p, next, "operation_supervision", actor))
}

func invocationAudit(p *runtimeOwner, record provider.OperationRecord, action, actor string) provider.AuditEvent {
	id, _ := record.Receipt().OperationId.Value()
	var details map[string]any
	switch action {
	case "record_participant_crossing", "record_participant_control", "authorize_participant_action":
		// These action families admit only their named decision fields.
	default:
		details = map[string]any{"count": 1}
	}
	return provider.AuditEvent{
		Timestamp: referenceTimestamp(clock.Read(p.clock)), Action: action,
		Identity: actor, Target: p.targetRef(), OperationID: id, Allowed: true, Details: details,
	}
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) persistInvocation(ctx context.Context, baseline provider.SnapshotState, previous, next provider.OperationRecord,
	event provider.AuditEvent) (provider.OperationRecord, error) {
	if err := provider.ValidateInvocationTransition(previous, next, event); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), p.supervision.Commit)
	defer cancel()
	committed, err := storeCall(ctx, p, func(ctx context.Context) (provider.SnapshotState, error) {
		return p.store.CommitInvocationTransition(ctx, previous, next, event)
	})
	if err == nil && committed.Revision == baseline.Revision && sameWire(committed.Snapshot, baseline.Snapshot) && ctx.Err() == nil {
		return next, nil
	}
	if !consumesInvocationGrant(previous, next) {
		if _, confirmed := p.confirmCommit(ctx, baseline, next, event); confirmed {
			return next, nil
		}
	}
	p.poisoned.Store(true)
	return nil, fault.New(fault.EvidenceIntegrity, "runtime-invocation-commit-unverified", nil)
}

func consumesInvocationGrant(previous, next provider.OperationRecord) bool {
	beforeData, afterData := provider.OperationData(previous), provider.OperationData(next)
	oldWorkflow, newWorkflow := beforeData.Workflow, afterData.Workflow
	if oldWorkflow != nil && newWorkflow != nil && oldWorkflow.DispatchStarted != nil && newWorkflow.DispatchStarted != nil &&
		!*oldWorkflow.DispatchStarted && *newWorkflow.DispatchStarted {
		return true
	}
	prior, after := beforeData.Invocation, afterData.Invocation
	return prior != nil && after != nil && !prior.Consumed && after.Consumed
}

func (p *runtimeOwner) deliverSupervision(ctx context.Context, identity Identity, admitted admittedSupervision) error {
	budget := admitted.remaining().Truncate(time.Millisecond)
	if budget <= 0 {
		return nil
	}
	control := admitted.control
	if !admitted.local {
		_, _ = boundedCall(ctx, p, execution.Control, budget, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, p.distributed.DeliverControl(ctx, admitted.request, control)
		})
		return nil
	}
	action, _ := control.Action.Value()
	operation := p.operationProvider(admitted.request)
	if !componentPresent(operation) {
		return provider.ErrConflict
	}
	method := operation.ObserveOperation
	switch SupervisionAction(action) {
	case Observe:
	case Cancel:
		method = operation.CancelOperation
	case Reconcile:
		method = operation.ReconcileOperation
	default:
		return invalidCommand()
	}
	var detached binding.BackendOperationControlV1
	if err := encodeTo(control, &detached); err != nil {
		return err
	}
	response, err := boundedCall(ctx, p, execution.Control, budget, func(ctx context.Context) (binding.BackendOperationResponseV1, error) {
		return method(ctx, detached)
	})
	if err != nil || admission.CheckTransport(response, snapshotLimits()) != nil {
		return nil //nolint:nilerr // Keep the admitted control pending until it has verified response evidence.
	}
	controlID, _ := control.ControlId.Value()
	message, valid := supervisionResponseMessage(response)
	if !valid || !allowedSupervisionResponse(SupervisionAction(action), controlID, message) {
		return nil
	}
	return p.retainSupervisionResponse(context.WithoutCancel(ctx), identity, control, response)
}

func supervisionResponseMessage(response binding.BackendOperationResponseV1) (supervisionMessage, bool) {
	raw, _ := response.Message.Value()
	var message supervisionMessage
	err := json.Unmarshal(raw, &message)
	return message, err == nil
}

func allowedSupervisionResponse(action SupervisionAction, control string, message supervisionMessage) bool {
	switch message.Kind {
	case controlPhase:
		return message.ControlID == control
	case reconciliationAction:
		return action != Cancel && message.ControlID == control
	case stateProgress, responseOutcome:
		return action == Observe && message.ControlID == ""
	default:
		return false
	}
}

func (p *runtimeOwner) retainSupervisionResponse(ctx context.Context, identity Identity, control binding.BackendOperationControlV1, response binding.BackendOperationResponseV1) error {
	p.mutation.Lock()
	defer p.mutation.Unlock()
	bound, _ := control.Binding.Value()
	id, _ := bound.OperationId.Value()
	record, invocation, err := p.invocationForSupervision(ctx, identity, id)
	if err != nil || invocation == nil {
		return err
	}
	sequence, _ := response.Sequence.Value()
	for _, item := range invocation.Responses {
		previous, _ := item.Sequence.Value()
		if sequence == previous {
			return nil
		}
	}
	data := provider.OperationData(record)
	data.Invocation.Responses = append(data.Invocation.Responses, response)
	next, err := provider.NewOperationRecord(data)
	if err != nil {
		// A malformed or out-of-order response has no authority over the retained cut.
		return nil
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return err
	}
	_, err = p.persistSupervision(ctx, baseline, record, next, identity.ActorRef())
	return err
}

func (p *runtimeOwner) ControlResponse(ctx context.Context, identity Identity, id, controlID string) (*binding.BackendOperationResponseV1, error) {
	return valueFree(p.controlResponse(ctx, identity, id, controlID))
}

func (p *runtimeOwner) controlResponse(ctx context.Context, identity Identity, id, controlID string) (*binding.BackendOperationResponseV1, error) {
	if !validReference(id) || !validReference(controlID) {
		return nil, invalidCommand()
	}
	if err := p.authorizeSupervisor(ctx, identity); err != nil {
		return nil, err
	}
	_, invocation, err := p.invocationForSupervision(ctx, identity, id)
	if err != nil {
		return nil, err
	}
	if invocation == nil {
		return nil, fault.New(fault.NotFound, "runtime-supervision-operation-not-found", nil)
	}
	for _, response := range slices.Backward(invocation.Responses) {
		message, valid := supervisionResponseMessage(response)
		if valid && message.ControlID == controlID {
			return &response, nil
		}
	}
	return nil, nil //nolint:nilnil // A control can be admitted before its response exists.
}
