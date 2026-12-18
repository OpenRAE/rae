package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

func buildRoutes() []route {
	routes := []route{
		{method: http.MethodGet, path: "/health/live", public: true, lane: readLane, run: func(routeContext, *http.Request, []byte) (any, string, int, error) {
			return control.Liveness(), "", 200, nil
		}},
		{method: http.MethodGet, path: "/health/ready", public: true, lane: readLane, run: func(f routeContext, r *http.Request, _ []byte) (any, string, int, error) {
			health := control.Readiness(r.Context(), f.plane)
			status := 200
			if health.Status != "ready" {
				status = 503
			}
			return health, "", status, nil
		}},
	}
	add := func(key string, run routeFunc, family string) {
		method, path, _ := strings.Cut(key, " ")
		lane := effectLane
		if method == http.MethodGet {
			lane = readLane
		}
		routes = append(routes, route{method: method, path: path, run: run, lane: lane, family: family})
	}
	for key, run := range participantRoutes() {
		add(key, run, participantFamily)
	}
	for key, run := range injectRoutes() {
		add(key, run, "inject")
	}
	for _, phase := range []control.PlanPhase{control.Provisioning, control.Orchestration, control.Evaluation} {
		add("POST /operations/"+string(phase), planRoute(phase), "plan")
	}
	add("POST /operations/{operation_id}/resolution", resolveOperation, resolutionFamily)
	add("GET /operations/{operation_id}", readOperation, "operation")
	add("GET /snapshot", readSnapshot, "snapshot")
	add("GET /apparatus/operational-summary", readApparatus, "summary")
	add("POST /workflows/{workflow_address}/cancel", cancelWorkflow, "workflow")
	add("POST /workflows/reconcile-timeouts", reconcileTimeouts, "workflow")
	for key, run := range supervisionRoutes() {
		add(key, run, supervisionFamily)
	}
	add("POST /runtime/progress", runtimeProgress, runtimeFamily)
	for index := range routes {
		classifyRoute(&routes[index])
	}

	// Static paths take precedence over a parameter in the same position.
	slices.SortFunc(routes, func(a, b route) int {
		if countA, countB := strings.Count(a.path, "{"), strings.Count(b.path, "{"); countA != countB {
			return countA - countB
		}
		return strings.Compare(a.path+" "+a.method, b.path+" "+b.method)
	})
	return routes
}

func classifyRoute(current *route) {
	if current.family == supervisionFamily || current.family == "workflow" || strings.Contains(current.path, "participant-cancellation") {
		current.lane = controlLane
	}
	if current.method == http.MethodGet {
		current.lane = readLane
	}
	current.resolution = current.family == resolutionFamily || current.path == "/execution/stop" || strings.HasSuffix(current.path, "/absence-resolution") || strings.HasSuffix(current.path, "/participant-cancellation/dispatch") || current.method == "POST" && strings.HasSuffix(current.path, "/controls")
	if strings.Contains(current.path, "participant-cancellation") {
		current.family = supervisionFamily
	}
}

func planRoute(phase control.PlanPhase) routeFunc {
	return func(f routeContext, r *http.Request, raw []byte) (any, string, int, error) {
		normalized, status, err := phaseRequestDocument(raw, phase)
		if status != 200 {
			return nil, "", status, err
		}

		command, err := control.PlanDocumentCommand(r.Context(), f.plane, phase, normalized)
		if err != nil {
			category, _ := fault.CategoryOf(err)
			if category == fault.Authorization {
				return routeRefusal{detail: string(phase) + " plan is not planner-authorized", audit: control.AdmissionAudit{Action: "submit_" + string(phase), Identity: f.identity.ActorRef(), Reason: "planner-authorization-mismatch"}}, "", 403, nil
			}
			if category == fault.InvalidInput {
				return nil, "", 409, nil
			}
			status, err = participantRefusalStatus(err)
			return nil, "", status, err
		}
		receipt, err := f.plane.Submit(r.Context(), f.identity, control.Request{Command: command, IdempotencyKey: r.Header.Get(idempotencyKeyHeader)})
		status, err = participantRefusalStatus(err)
		return receipt, "", status, err
	}
}

func phaseRequestDocument(raw []byte, phase control.PlanPhase) ([]byte, int, error) {
	normalized, ok := normalJSON(raw)
	if !ok {
		return nil, 422, nil
	}
	schemas, err := httpSchemas()
	if err != nil {
		return nil, 500, err
	}
	if schemas.CheckSchema(string(phase)+"-plan-v1", normalized, ingress.Limits{MaxBytes: 1_000_000, MaxDepth: 64}) != nil {
		return nil, 422, nil //nolint:nilerr // Validation refusal is carried by the fixed HTTP status.
	}
	if !compatibleIngress(raw) {
		return nil, 409, nil
	}
	return normalized, 200, nil
}

func compatibleIngress(raw []byte) bool {
	_, err := ingress.Parse(raw, ingress.Limits{MaxBytes: 1_000_000, MaxDepth: 64}, ingress.Object)
	if err == nil {
		return true
	}
	var rejected *ingress.Error
	return errors.As(err, &rejected) && rejected.Code == ingress.DuplicateMember
}

func resolveOperation(f routeContext, r *http.Request, raw []byte) (any, string, int, error) {
	var body struct {
		Disposition string `json:"disposition"`
	}
	if !decodeBody(raw, &body) || body.Disposition != string(control.AcceptCurrentSnapshot) {
		return nil, "", 422, nil
	}
	receipt, err := f.plane.ResolveIndeterminateOperation(r.Context(), f.identity, control.ResolutionRequest{OperationID: r.PathValue("operation_id"), Disposition: control.ResolutionDisposition(body.Disposition), IdempotencyKey: r.Header.Get(idempotencyKeyHeader)})
	status := 200
	if err != nil {
		status = 409
		if category, _ := fault.CategoryOf(err); category == fault.NotFound || category == fault.Authorization {
			status = 404
		}
	}
	return receipt, "", status, nil
}

func readOperation(f routeContext, r *http.Request, _ []byte) (any, string, int, error) {
	id := r.PathValue("operation_id")
	status, err := f.plane.Operation(r.Context(), f.identity, id)
	if err == nil {
		err = control.RecordAdmissionAudit(r.Context(), f.plane, control.AdmissionAudit{Action: "get_operation", Identity: f.identity.ActorRef(), OperationID: id, Allowed: true})
		if err != nil {
			return nil, "", 500, err
		}
	}
	code, err := participantRefusalStatus(err)
	return status, "", code, err
}

func readSnapshot(f routeContext, r *http.Request, _ []byte) (any, string, int, error) {
	err := control.RecordAdmissionAudit(r.Context(), f.plane, control.AdmissionAudit{Action: "get_snapshot", Identity: f.identity.ActorRef(), Allowed: true})
	if err != nil {
		return nil, "", 500, err
	}
	state, err := f.plane.Snapshot(r.Context(), f.identity)
	if err != nil {
		status, checkErr := participantRefusalStatus(err)
		return nil, "", status, checkErr
	}
	body, err := snapshotResponse(state.Snapshot)
	return body, strconv.FormatInt(state.Revision, 10), 200, err
}

func readApparatus(f routeContext, r *http.Request, _ []byte) (any, string, int, error) {
	err := control.RecordAdmissionAudit(r.Context(), f.plane, control.AdmissionAudit{Action: "get_operational_apparatus_summary", Identity: f.identity.ActorRef(), Allowed: true})
	if err != nil {
		return nil, "", 500, err
	}
	summary, revision, err := control.OperationalSummary(r.Context(), f.plane, f.identity)
	status, err := participantRefusalStatus(err)
	return summary, strconv.FormatInt(revision, 10), status, err
}

func cancelWorkflow(f routeContext, r *http.Request, raw []byte) (any, string, int, error) {
	var body binding.WorkflowCancellationRequestV1
	if len(raw) == 0 || string(raw) == "null" {
		raw = []byte(`{}`)
	}
	if !portableBody(raw, "workflow-cancellation-request-v1", &body) {
		return nil, "", 422, nil
	}
	if !compatibleIngress(raw) {
		return nil, "", 409, nil
	}
	matches, err := cancellationRunMatches(f.plane, body)
	if err != nil {
		status, classified := participantRefusalStatus(err)
		return nil, "", status, classified
	}
	if !matches {
		return nil, "", 409, nil
	}

	command, err := control.WorkflowCancellationCommand(r.PathValue("workflow_address"), body)
	if err != nil {
		status, checkErr := participantRefusalStatus(err)
		return nil, "", status, checkErr
	}
	receipt, err := f.plane.Submit(r.Context(), f.identity, control.Request{Command: command, IdempotencyKey: r.Header.Get(idempotencyKeyHeader)})
	status, err := participantRefusalStatus(err)
	return receipt, "", status, err
}
func cancellationRunMatches(plane control.ControlPlane, body binding.WorkflowCancellationRequestV1) (bool, error) {
	value, present := body.RunId.Value()
	if !present || body.RunId.Null() {
		return true, nil
	}
	var runID string
	if json.Unmarshal(value, &runID) != nil {
		return false, nil //nolint:nilerr // Invalid run identifiers are an HTTP conflict, not a cause-bearing error.
	}
	info, err := control.OwnerInfo(plane)
	if err != nil {
		return false, err
	}
	return runID == "" || "run:"+runID == info.RunScope, nil
}

func reconcileTimeouts(f routeContext, r *http.Request, _ []byte) (any, string, int, error) {
	receipt, err := control.ReconcileWorkflowTimeouts(r.Context(), f.plane, f.identity, r.Header.Get(idempotencyKeyHeader))
	status, err := participantRefusalStatus(err)
	return receipt, "", status, err
}

func snapshotResponse(snapshot binding.RuntimeSnapshotV1) (any, error) {
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	// The reference DTO emits factory-default containers even when the native
	// carrier omits them. Private trial history is projected separately below.
	for _, key := range []string{"entries", "evaluation_history", "evaluation_results", "information_state_history", "joint_action_records", "metadata", "mixed_composition_history", "mixed_composition_states", "orchestration_history", "orchestration_results", "participant_autonomous_execution_states", "participant_behavior_history", "participant_control_evaluation_history", "participant_control_history", "participant_crossing_history", "participant_episode_closure_records", "participant_episode_history", "participant_episode_results", "participant_execution_services", "participant_outcome_history", "participant_resource_budget_events", "participant_resource_budget_states", "participant_resource_pool_states", "proposition_truth_results", "shared_state_history", "shared_state_records", "time_management_contexts"} {
		if _, present := doc[key]; !present {
			doc[key] = map[string]any{}
		}
	}
	for _, key := range []string{"materialization_attestations", "realization_observations", "realization_provenance"} {
		if _, present := doc[key]; !present {
			doc[key] = []any{}
		}
	}
	for _, key := range []string{"time_model_state", "realization_envelope"} {
		if _, present := doc[key]; !present {
			doc[key] = nil
		}
	}
	for _, key := range []string{"participant_episode_closure_records", "participant_outcome_history", "mixed_composition_states", "mixed_composition_history"} {
		doc[key] = map[string]any{}
	}
	entries, _ := doc["entries"].(map[string]any)
	for _, raw := range entries {
		entry, _ := raw.(map[string]any)
		entry["profile_bindings"] = []any{}
	}
	return doc, nil
}
