package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// These finite services use the request/stage protocol of the independent
// mixed-edge capture. They propose effects; the runtime owns admission and verdicts.
type mixedReferenceServices struct {
	backend.OperationProvider

	mu          sync.Mutex
	reference   mixedLiveReference
	store       provider.AtomicStore
	participant backend.ParticipantRuntime
	action      runtimecontract.ParticipantActionRequest
	request     binding.BackendOperationRequestV1
	result      runtimecontract.ApplyResult
	sequence    int
	refused     bool
	condition   string
}

func (s *mixedReferenceServices) pin(role string) map[string]any {
	subject := mapValue(document(s.reference.Binding), "subject")
	if role == "coordinator" {
		return mapValue(mapValue(subject, "time"), role)
	}
	return mapValue(subject, role)
}
func referenceRequestDigest(request binding.BackendOperationRequestV1) (string, error) {
	raw, err := json.Marshal(request)
	if err != nil {
		return "", err
	}
	schemas, err := liveSchemas()
	if err != nil {
		return "", err
	}
	defaulted, err := schemas.Defaulted("backend-operation-request-v1", raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64})
	if err != nil {
		return "", err
	}
	doc, ok := defaulted.(map[string]any)
	if !ok {
		return "", invalid()
	}
	if doc["workflow_step"] == nil {
		delete(doc, "workflow_step")
	}
	return commitment(doc)
}
func (s *mixedReferenceServices) respond(request binding.BackendOperationRequestV1, message map[string]any) (binding.BackendOperationResponseV1, error) {
	s.mu.Lock()
	s.sequence++
	sequence := s.sequence
	s.mu.Unlock()
	var response binding.BackendOperationResponseV1
	digest, err := referenceRequestDigest(request)
	if err != nil {
		return response, err
	}
	raw, err := json.Marshal(map[string]any{"schema_version": "backend-operation-response/v1", "binding": mapValue(document(request), "binding"), "request_digest": digest, "sequence": sequence, "message": message})
	if err != nil {
		return response, err
	}
	return response, json.Unmarshal(raw, &response)
}
func referenceStage(request binding.BackendOperationRequestV1, sequence int, stage map[string]any) (binding.MixedBackendStageReportV1, error) {
	var report binding.MixedBackendStageReportV1
	digest, err := referenceRequestDigest(request)
	if err != nil {
		return report, err
	}
	raw, err := json.Marshal(map[string]any{"schema_version": "mixed-backend-stage-report/v1", "binding": mapValue(document(request), "binding"), "request_digest": digest, "sequence": sequence, "stage": stage})
	if err != nil {
		return report, err
	}
	return report, json.Unmarshal(raw, &report)
}
func (s *mixedReferenceServices) ExecutionBinding(context.Context) (binding.MixedBackendExecutionBindingV1, error) {
	return s.reference.Binding, nil
}
func (s *mixedReferenceServices) OperationCapabilities(context.Context) (binding.BackendOperationCapabilitiesV1, error) {
	return s.reference.Capabilities, nil
}
func (s *mixedReferenceServices) CheckOperation(_ context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	s.mu.Lock()
	refused := s.refused
	s.mu.Unlock()
	message := map[string]any{"kind": "admission", "disposition": "willing", "reason": nil, "capability_digest": s.reference.CapabilityDigest}
	if refused {
		message["disposition"], message["reason"] = "refused", "context-refused"
	}
	return s.respond(request, message)
}

func (s *mixedReferenceServices) StartOperation(ctx context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	bound := mapValue(document(request), "binding")
	records, err := s.store.LoadRecords(ctx)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	invocation := provider.OperationData(records[stringValue(bound, "operation_id")]).Invocation
	if invocation == nil || !invocation.Consumed || !equalValue(document(invocation.Request), document(request)) || len(invocation.MixedReports) == 0 {
		return binding.BackendOperationResponseV1{}, errors.New("no retained one-use grant")
	}
	grant := mapValue(document(invocation.MixedReports[0]), "stage")
	if grant["comparison"] != "ordered" {
		return binding.BackendOperationResponseV1{}, invalid()
	}
	predecessor, err := s.store.LoadSnapshot(ctx)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	s.request = request
	if s.condition == "start-refused" {
		return s.respond(request, map[string]any{"kind": "acknowledgement", "disposition": "refused", "reason": "context-refused"})
	}
	if mapValue(document(s.reference.Binding), "subject")["kind"] == mixedHandoffSubject {
		s.result = runtimecontract.ApplyResult{Success: true, Snapshot: predecessor}
	} else {
		s.result, err = s.participant.AdmitAction(ctx, s.action, predecessor)
	}
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	return s.respond(request, map[string]any{"kind": "acknowledgement", "disposition": "accepted"})
}
func (s *mixedReferenceServices) ObserveOperation(context.Context, binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	digest, err := commitment(snapshotDocument(s.result.Snapshot))
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	evidence := map[string]any{"contract_id": "runtime-snapshot-v1", "artifact_id": "native-result", "digest": digest}
	effects := map[string]any{"effect": "absent", "cessation_established": true, "residual_scope": []any{}, "residual_state": nil, "evidence_refs": []any{map[string]any{"contract_id": "runtime-snapshot-v1", "artifact_id": "effects", "digest": digest}}}
	proposed, satisfaction, released := "succeeded", "satisfied", true
	var result any = evidence
	if s.condition == "stale-transfer" {
		proposed, satisfaction, released = "failed", "unsatisfied", false
	}
	if s.condition == "partial-execution" || s.condition == "missing-delivery" {
		proposed, satisfaction, released = "indeterminate", "unknown", false
	}
	if s.condition == "partial-execution" {
		result = nil
		effects["effect"], effects["residual_scope"], effects["residual_state"], effects["cessation_established"] = "partial", []any{mapValue(document(s.reference.Binding), "subject")["destination_action_address"]}, evidence, false
	}
	return s.respond(s.request, map[string]any{"kind": "outcome", "proposed_state": proposed, "satisfaction": satisfaction, "release_gates_satisfied": released, "cancellation_established": false, "result": result, "effects": effects})
}
func (s *mixedReferenceServices) StageReports(ctx context.Context, _ binding.BackendOperationControlV1) ([]binding.MixedBackendStageReportV1, error) {
	subject := mapValue(document(s.reference.Binding), "subject")
	if subject["kind"] == mixedHandoffSubject {
		snapshot, err := s.store.LoadSnapshot(ctx)
		if err != nil {
			return nil, err
		}
		cut := mixedCut(snapshotDocument(snapshot), mixedReferenceRun(s.reference))
		status := "committed"
		if s.condition == "stale-transfer" {
			status = "stale"
		}
		report, err := referenceStage(s.request, 2, map[string]any{"stage": "handoff", "producer": s.pin("transfer"), "status": status, "predecessor_history_head": cut["history_head"], "phase_revision": cut["phase_revision"], "order_ref": "order:portable", "evidence_refs": subject["required_evidence_refs"]})
		return []binding.MixedBackendStageReportV1{report}, err
	}
	status := "succeeded"
	if s.condition == "partial-execution" {
		status = "partial"
	}
	report, err := referenceStage(s.request, 2, map[string]any{"stage": "execution", "producer": s.pin("bridge"), "source_action_address": subject["source_action_address"], "destination_action_address": subject["destination_action_address"], "status": status, "evidence_refs": []any{"evidence:execution"}, "mapping_loss_refs": []any{mapValue(subject, "mapping_loss")["limitation_ref"]}, "cessation_evidence_refs": []any{}})
	return []binding.MixedBackendStageReportV1{report}, err
}

type mixedReferenceCoordinator struct{ service *mixedReferenceServices }

func (c mixedReferenceCoordinator) Grant(_ context.Context, request binding.BackendOperationRequestV1, state binding.TimeRuntimeStateV1) (binding.MixedBackendStageReportV1, error) {
	subject := mapValue(document(c.service.reference.Binding), "subject")
	time := mapValue(subject, "time")
	clocks := mapValue(document(state), "clocks")
	source := mapValue(mapValue(clocks, stringValue(time, "source_clock_address")), "coordinate")
	destination := mapValue(mapValue(clocks, stringValue(time, "destination_clock_address")), "coordinate")
	comparison := "incomparable"
	if source["segment"] == destination["segment"] && (stringNumber(source["tick"]) < stringNumber(destination["tick"]) || source["tick"] == destination["tick"] && stringNumber(source["microstep"]) <= stringNumber(destination["microstep"])) {
		comparison = "ordered"
	}
	return referenceStage(request, 1, map[string]any{"stage": "time-grant", "producer": c.service.pin("coordinator"), "mapping_ref": time["mapping_ref"], "ordering_basis": time["ordering_basis"], "order_ref": "order:portable", "comparison": comparison, "source_coordinate": source, "destination_coordinate": destination, "mapping_evidence_refs": []any{"evidence:mapping"}, "timing_evidence_refs": subject["required_evidence_refs"]})
}

type mixedReferenceReader struct {
	service *mixedReferenceServices
	kind    string
}

func (r mixedReferenceReader) ReadStage(context.Context, binding.BackendOperationControlV1) (binding.MixedBackendStageReportV1, error) {
	s := r.service
	subject := mapValue(document(s.reference.Binding), "subject")
	if r.kind == "owner-readback" {
		prefix := "destination"
		revision := 1
		if s.condition == "stale-transfer" {
			prefix = "source"
			revision = 0
		}
		return referenceStage(s.request, 3, map[string]any{"stage": "owner-readback", "producer": s.pin("owner_reader"), "owner_component_id": subject[prefix+"_component_id"], "owner_ref": subject[prefix+"_owner_ref"], "phase_revision": revision, "evidence_refs": []any{"evidence:owner"}})
	}
	if r.kind == "delivery" {
		if s.condition == "missing-delivery" {
			return binding.MixedBackendStageReportV1{}, fault.New(fault.EvidenceIntegrity, "fixture-missing-delivery", nil)
		}
		return referenceStage(s.request, 3, map[string]any{"stage": "delivery", "producer": s.pin("delivery_reader"), "destination_component_id": subject["owner_component_id"], "receipt_ref": "receipt:destination", "evidence_refs": []any{"evidence:delivery"}})
	}
	return referenceStage(s.request, 4, map[string]any{"stage": "observation", "producer": s.pin(keyObservationReader), "participant_address": subject["participant_address"], "audience_scope_ref": subject["audience_scope_ref"], "observation_ref": "observation:participant", "evidence_refs": []any{"evidence:observation"}})
}

type mixedReferenceTime struct{ backend.TimeRuntime }

func (mixedReferenceTime) State(_ context.Context, snapshot binding.RuntimeSnapshotV1) (binding.TimeRuntimeStateV1, error) {
	var state binding.TimeRuntimeStateV1
	raw, _ := snapshot.TimeModelState.Value()
	return state, json.Unmarshal(raw, &state)
}

type mixedReferenceEvidence struct{ service *mixedReferenceServices }

func (e mixedReferenceEvidence) ValidateEffects(_ context.Context, request binding.BackendOperationRequestV1, _ binding.BackendOperationResponseV1) (bool, error) {
	return equalValue(document(request), document(e.service.request)), nil
}
func (e mixedReferenceEvidence) ResolveResult(context.Context, binding.BackendOperationRequestV1, binding.BackendOperationResponseV1, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return e.service.result, nil
}
