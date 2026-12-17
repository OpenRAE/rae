package control

import (
	"context"
	"strings"
	"unicode"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// WorkerReference resolves the retained worker delivery in this runtime's run.
// The result grants no execution authority; workers still claim each delivery.
func WorkerReference(ctx context.Context, plane ControlPlane, identity Identity, operationID string) (execution.EngineReference, error) {
	return valueFree(workerReference(ctx, plane, identity, operationID))
}

func workerReference(ctx context.Context, plane ControlPlane, identity Identity, operationID string) (execution.EngineReference, error) {
	p, err := admittedOwner(plane)
	if err != nil {
		return execution.EngineReference{}, err
	}
	if err = p.authorizeWorker(ctx, identity); err != nil {
		return execution.EngineReference{}, err
	}
	if !validReference(operationID) {
		return execution.EngineReference{}, workerForbidden()
	}
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return execution.EngineReference{}, err
	}
	record := retainedOperationAt(records, operationID)
	if record == nil {
		return execution.EngineReference{}, workerForbidden()
	}
	scope := record.AdmissionContext()
	invocation := provider.OperationData(record).Invocation
	if scope.TargetScope != p.targetRef() || scope.RunScope != p.scope || invocation == nil || invocation.Delivery == nil || invocation.Delivery.Reference.WorkerID != identity.ActorRef() {
		return execution.EngineReference{}, workerForbidden()
	}
	return invocation.Delivery.Reference, nil
}

// AdmissionAudit carries one transport admission decision. Its target and time
// come from the runtime, rather than request headers or authored input.
type AdmissionAudit struct {
	Action      string
	Identity    string
	OperationID string
	Reason      string
	Allowed     bool
}

// RecordAdmissionAudit retains an adapter decision through the owner's store.
func RecordAdmissionAudit(ctx context.Context, plane ControlPlane, event AdmissionAudit) error {
	_, err := valueFree(recordAdmissionAudit(ctx, plane, event))
	return err
}

func recordAdmissionAudit(ctx context.Context, plane ControlPlane, event AdmissionAudit) (struct{}, error) {
	p, err := admittedOwner(plane)
	if err != nil {
		return struct{}{}, err
	}
	if err = p.readyForRequest(ctx); err != nil {
		return struct{}{}, err
	}
	for _, value := range []string{event.Action, event.Identity, event.OperationID, event.Reason} {
		if value != "" && (!validReference(value) || strings.ContainsFunc(value, unicode.IsControl)) {
			return struct{}{}, invalidCommand()
		}
	}
	if event.Action == "" || event.Identity == "" {
		return struct{}{}, invalidCommand()
	}
	audit := provider.AuditEvent{Timestamp: referenceTimestamp(clock.Read(p.clock)), Target: p.targetRef(), Action: event.Action, Identity: event.Identity, OperationID: event.OperationID, Reason: event.Reason, Allowed: event.Allowed}
	return storeCall(ctx, p, func(ctx context.Context) (struct{}, error) { return struct{}{}, p.store.AppendAudit(ctx, audit) })
}

// RecordWorkerObservation validates and retains the worker's supplied observation
// control before returning its one live delivery grant.
func RecordWorkerObservation(ctx context.Context, plane ControlPlane, identity Identity, command binding.BackendOperationControlV1) (execution.ControlDeliveryGrant, error) {
	return valueFree(recordWorkerObservation(ctx, plane, identity, command))
}
func recordWorkerObservation(ctx context.Context, plane ControlPlane, identity Identity, command binding.BackendOperationControlV1) (execution.ControlDeliveryGrant, error) {
	p, err := admittedOwner(plane)
	if err != nil {
		return execution.ControlDeliveryGrant{}, err
	}
	var detached binding.BackendOperationControlV1
	if admission.CheckTransport(command, snapshotLimits()) != nil || encodeTo(command, &detached) != nil {
		return execution.ControlDeliveryGrant{}, invalidCommand()
	}
	bound, _ := detached.Binding.Value()
	id, _ := bound.OperationId.Value()
	reference, err := workerReference(ctx, plane, identity, id)
	if err != nil {
		return execution.ControlDeliveryGrant{}, err
	}
	worker := workerAuthority{p, identity}
	return worker.observation(ctx, reference, &detached)
}
