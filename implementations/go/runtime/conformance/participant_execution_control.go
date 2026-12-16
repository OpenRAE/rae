package conformance

import (
	"context"
	"encoding/json"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

func participantExecutionOperation(ctx context.Context, plane control.ControlPlane, identity control.Identity, action string, generation int64) (portable.Case, error) {
	result := makeCase("participant-execution-"+action, "participant-execution-service-state-v1", nil)
	result.Expected = []string{action}
	ds, err := isolated(ctx, func() ([]diagnostic.Diagnostic, error) {
		return executionControlDiagnostics(ctx, plane, identity, action, generation)
	})
	if err != nil {
		if canceled(ctx) != nil {
			return result, canceled(ctx)
		}
		ds = []diagnostic.Diagnostic{failed("conformance.participant-execution-lifecycle-failed", executionProbeScope)}
	}
	result.Diagnostics = ds
	result.Passed = !errorsPresent(ds)
	if result.Passed {
		result.Accounted = []string{action}
	}
	return result, nil
}
func executionControlDiagnostics(ctx context.Context, plane control.ControlPlane, identity control.Identity, action string, generation int64) ([]diagnostic.Diagnostic, error) {
	doc := map[string]any{keySchemaVersion: "participant-execution-control/v1", "execution_scope_ref": executionProbeScope, keyAction: action, "expected_generation": generation, "timeout_seconds": nil}
	if action == executionDrain {
		doc["timeout_seconds"] = 1
	}
	raw, err := admittedBytes(doc)
	if err != nil {
		return nil, err
	}
	var request binding.ParticipantExecutionControlV1
	if err = json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	command, err := control.ParticipantCommand(control.ParticipantCommandInput{ExecutionControl: &request})
	if err != nil {
		return nil, err
	}
	receipt, err := plane.Submit(ctx, identity, control.Request{Command: command})
	if err != nil {
		return nil, err
	}
	_, state, err := operationState(ctx, plane, identity, receipt)
	if err != nil {
		return nil, err
	}
	if state != stateSucceeded {
		return []diagnostic.Diagnostic{failed("conformance.participant-execution-lifecycle-failed", executionProbeScope)}, nil
	}
	readback, err := isolated(ctx, func() (binding.ParticipantExecutionServiceStateV1, error) {
		state, _, readErr := plane.ParticipantExecutionState(ctx, identity, executionProbeScope)
		return state, readErr
	})
	if err != nil {
		return []diagnostic.Diagnostic{failed("conformance.participant-execution-readback-missing", executionProbeScope)}, nil //nolint:nilerr // A case records a refused readback as a failed diagnostic.
	}
	refs, _ := readback.EvidenceRefs.Value()
	transition, _ := readback.LastTransitionRef.Value()
	if len(refs) == 0 || transition == "" {
		return []diagnostic.Diagnostic{failed("conformance.participant-execution-evidence-missing", executionProbeScope)}, nil
	}
	return nil, nil
}
