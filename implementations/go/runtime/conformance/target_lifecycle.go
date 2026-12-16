package conformance

import (
	"context"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

func (r *Runner) targetLifecycle(ctx context.Context, plane control.ControlPlane, identity control.Identity) ([]portable.Case, error) {
	participant := "participant.conformance"
	actions := []struct {
		name  string
		input control.ParticipantCommandInput
	}{
		{"participant-initialize", control.ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{ParticipantAddress: participant}}},
		{"participant-reset", control.ParticipantCommandInput{Reset: &runtimecontract.EpisodeResetRequest{ParticipantAddress: participant}}},
		{"participant-terminate", control.ParticipantCommandInput{Terminate: &runtimecontract.EpisodeTerminateRequest{ParticipantAddress: participant, TerminalReason: "completed"}}},
		{"participant-restart", control.ParticipantCommandInput{Restart: &runtimecontract.EpisodeRestartRequest{ParticipantAddress: participant}}},
	}
	tasks := make([]caseTask, 0, len(actions))
	contract := "participant-episode-state-envelope-v1"
	for _, action := range actions {
		tasks = append(tasks, caseTask{action.name, contract, func(ctx context.Context) (portable.Case, error) {
			return targetLifecycleAction(ctx, plane, identity, participant, action.name, contract, action.input)
		}})
	}
	cases, err := runOrdered(ctx, tasks)
	if err != nil {
		return nil, err
	}
	snapshot, err := plane.Snapshot(ctx, identity)
	if err != nil {
		return nil, err
	}
	doc := snapshotDocument(snapshot.Snapshot)
	ds := []diagnostic.Diagnostic{}
	for _, key := range []string{"participant_episode_results", "participant_episode_history"} {
		if len(mapValue(doc, key)) == 0 {
			ds = append(ds, failed("conformance.participant-runtime-empty", "runtime.snapshot."+key+"."+participant))
		}
	}
	raw, err := admittedBytes(snapshot.Snapshot)
	if err != nil {
		return nil, err
	}
	checked, err := r.checker.CheckContract("runtime-snapshot-v1", raw, nil)
	if err != nil {
		return nil, err
	}
	ds = append(ds, checked...)
	return append(cases, makeCase("participant-snapshot-consistent", contract, ds)), nil
}
func driveTargetPhase(ctx context.Context, plane control.ControlPlane, identity control.Identity, registered control.RegisteredPlan, phase control.PlanPhase) error {
	command, err := control.PlanCommand(registered, phase, false)
	if err != nil {
		return err
	}
	receipt, err := plane.Submit(ctx, identity, control.Request{Command: command})
	if err != nil {
		return err
	}
	accepted, present := receipt.Accepted.Value()
	if !present || !accepted {
		return invalid()
	}
	_, state, err := operationState(ctx, plane, identity, receipt)
	if err != nil {
		return err
	}
	if state != stateSucceeded {
		return invalid()
	}
	return nil
}

func targetLifecycleAction(ctx context.Context, plane control.ControlPlane, identity control.Identity, participant, name, contract string, input control.ParticipantCommandInput) (portable.Case, error) {
	command, err := control.ParticipantCommand(input)
	if err != nil {
		return portable.Case{}, err
	}
	receipt, err := plane.Submit(ctx, identity, control.Request{Command: command})
	if err != nil {
		return portable.Case{}, err
	}
	_, state, err := operationState(ctx, plane, identity, receipt)
	ds := []diagnostic.Diagnostic{}
	if err != nil || state != stateSucceeded {
		ds = append(ds, failed("conformance.participant-runtime-failed", "runtime.control-plane.participant."+participant))
	}
	return makeCase(name, contract, ds), nil
}
