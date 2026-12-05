package control

import (
	"context"
	"slices"
	"time"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type recoverableWorkflow struct {
	checkpoint *provider.WorkflowState
	pending    provider.OperationRecord
	sequence   int64
}

func recoverableWorkflowRoot(snapshot provider.SnapshotState, records map[string]provider.OperationRecord) string {
	var root provider.OperationRecord
	for _, record := range records {
		if record == nil {
			return ""
		}
		state, _ := record.Status().State.Value()
		workflow := workflowCheckpointRecord(record)
		if state == stateRunning && workflow != nil && workflow.Kind == workflowRootKind {
			if root != nil {
				return ""
			}
			root = record
		}
	}
	if root == nil {
		return ""
	}
	if recovery := workflowRecoveryCut(root, snapshot.Revision, records); recovery.sequence == 0 {
		return ""
	}
	id, _ := root.Receipt().OperationId.Value()
	return id
}

func workflowRecoveryCut(root provider.OperationRecord, revision int64, records map[string]provider.OperationRecord) recoverableWorkflow {
	identity := workflowCheckpointRecord(root)
	if identity == nil || identity.Kind != workflowRootKind {
		return recoverableWorkflow{}
	}
	var recovery recoverableWorkflow
	sequences := map[int64]bool{}
	for id, record := range records {
		workflow := workflowCheckpointRecord(record)
		if workflow == nil || workflow.Kind != checkpointKind || workflow.RootOperationID != identity.RootOperationID {
			continue
		}
		if workflow.Sequence < 1 || sequences[workflow.Sequence] || retainedOperationAt(records, id) == nil ||
			!workflowCheckpointAuthority(root, record, identity, workflow) || !recovery.accept(record, workflow) {
			return recoverableWorkflow{}
		}
		sequences[workflow.Sequence] = true
	}
	if int64(len(sequences)) != recovery.sequence || !recovery.matchesRevision(revision) {
		return recoverableWorkflow{}
	}
	return recovery
}

func workflowCheckpointAuthority(root, record provider.OperationRecord, identity, checkpoint *provider.WorkflowState) bool {
	owner, child := root.AdmissionContext(), record.AdmissionContext()
	return identity.ProgramDigest == checkpoint.ProgramDigest && child.ParentOperationID != nil && *child.ParentOperationID == identity.RootOperationID &&
		owner.ActorID == child.ActorID && owner.TargetScope == child.TargetScope && owner.RunScope == child.RunScope &&
		slices.Equal(owner.AuthorizationScope, child.AuthorizationScope)
}

func (recovery *recoverableWorkflow) accept(record provider.OperationRecord, checkpoint *provider.WorkflowState) bool {
	state, _ := record.Status().State.Value()
	switch state {
	case stateSucceeded:
		if len(checkpoint.Continuation) == 0 {
			return false
		}
		if recovery.checkpoint == nil || checkpoint.Sequence > recovery.checkpoint.Sequence {
			recovery.checkpoint = checkpoint
		}
	case stateRunning:
		if recovery.pending != nil || checkpoint.DispatchStarted == nil || *checkpoint.DispatchStarted {
			return false
		}
		recovery.pending = record
	case stateCancelled:
		if checkpoint.DispatchStarted == nil || *checkpoint.DispatchStarted {
			return false
		}
	default:
		return false
	}
	recovery.sequence = max(recovery.sequence, checkpoint.Sequence)
	return true
}

func (recovery *recoverableWorkflow) matchesRevision(revision int64) bool {
	checkpoint := recovery.checkpoint
	pending := workflowCheckpointRecord(recovery.pending)
	if checkpoint == nil {
		return pending != nil && recovery.sequence == 1 && pending.Sequence == 1 && pending.Dispatch == nil &&
			pending.PredecessorRevision != nil && *pending.PredecessorRevision == revision
	}
	if checkpoint.PredecessorRevision == nil || revision < 1 || *checkpoint.PredecessorRevision != revision-1 {
		return false
	}
	if pending != nil {
		return pending.Sequence == recovery.sequence && checkpoint.Sequence == recovery.sequence-1 &&
			pending.PredecessorRevision != nil && *pending.PredecessorRevision == revision
	}
	return checkpoint.Sequence == recovery.sequence
}

func (driver *workflowDriver) tryResume(ctx context.Context, request effectRequest) (bool, error) {
	state, _ := driver.root.Status().State.Value()
	if state != stateRunning {
		return false, nil
	}
	p := driver.owner
	p.directory.gate.Lock()
	defer p.directory.gate.Unlock()
	p.mutation.Lock()
	defer p.mutation.Unlock()
	if p.inFlight {
		return false, nil
	}
	if err := p.checkWorkflowResumeAdmission(ctx); err != nil {
		return false, err
	}
	current, err := p.loadSnapshot(ctx)
	if err != nil {
		return false, err
	}
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return false, err
	}
	id, _ := driver.root.Receipt().OperationId.Value()
	if !provider.RecordsEqual(driver.root, records[id]) {
		return false, provider.ErrConflict
	}
	if err := driver.restoreWorkflowDriver(current, records, request.workflow); err != nil {
		return false, err
	}
	p.inFlight, p.directory.reserved = true, p
	return true, nil
}

func (p *runtimeOwner) checkWorkflowResumeAdmission(ctx context.Context) error {
	stopped, err := p.directory.effectAdmissionStopped(ctx, p)
	if err != nil {
		return err
	}
	if stopped || !p.directory.permits(p) {
		return provider.ErrAdmissionStopped
	}
	stopped, err = storeCall(ctx, p, p.store.EffectAdmissionStopped)
	if err != nil {
		return err
	}
	if stopped {
		return provider.ErrAdmissionStopped
	}
	return nil
}

func (driver *workflowDriver) restoreWorkflowDriver(current provider.SnapshotState, records map[string]provider.OperationRecord, program *workflowProgram) error {
	recovery := workflowRecoveryCut(driver.root, current.Revision, records)
	root := workflowCheckpointRecord(driver.root)
	if recovery.sequence == 0 || root == nil || root.ProgramDigest != program.digest {
		return provider.ErrConflict
	}
	driver.state, driver.pending = current, recovery.pending
	if recovery.checkpoint == nil {
		submitted, _ := driver.root.Receipt().SubmittedAt.Value()
		start, err := time.Parse(time.RFC3339Nano, submitted)
		if err != nil {
			return err
		}
		driver.deadline = start.Add(driver.owner.supervision.Execution)
		return nil
	}
	driver.sequence = recovery.checkpoint.Sequence
	return driver.restoreWorkflowContinuation(recovery.checkpoint.Continuation, program)
}
