package httpapi

import "github.com/OpenRAE/rae/implementations/go/runtime/control"

// Native owner records are distinct from their HTTP representations.
func wireResponse(value any) any {
	switch body := value.(type) {
	case control.ParticipantCancellationStatus:
		return map[string]any{"control_operation_id": body.ControlOperationID, "occurrence_ref": body.OccurrenceRef, "control_disposition": body.ControlDisposition, "target_operation_id": body.TargetOperationID, "backend_control_id": body.BackendControlID, "backend_disposition": body.BackendDisposition, "cancellation_effect": body.CancellationEffect, "evidence_refs": append([]string{}, body.EvidenceRefs...)}
	case *control.InjectCaptureResult:
		if body == nil {
			return nil
		}
		return map[string]any{schemaVersionKey: body.SchemaVersion, "status": body.Status, "observation": body.Observation}
	default:
		return value
	}
}
