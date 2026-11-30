package control

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const workflowDispatchAudit = "operation_workflow_dispatch"

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (driver *workflowDriver) consumeWorkflowDispatch(ctx context.Context, claim provider.OperationRecord) (provider.OperationRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p := driver.owner
	data := provider.OperationData(claim)
	if data.Workflow == nil || data.Workflow.DispatchStarted == nil || *data.Workflow.DispatchStarted {
		return nil, provider.ErrConflict
	}
	data.Workflow.DispatchStarted = new(true)
	audit := invocationAudit(p, claim, workflowDispatchAudit, claim.AdmissionContext().ActorID)
	if err := setField(&data.Status.UpdatedAt, audit.Timestamp); err != nil {
		return nil, err
	}
	record, err := provider.NewOperationRecord(data)
	if err != nil {
		return nil, err
	}
	p.mutation.Lock()
	defer p.mutation.Unlock()
	return p.persistInvocation(ctx, driver.state, claim, record, audit)
}
