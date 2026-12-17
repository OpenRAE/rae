package parity

import "strings"

const participantPath = "/participants/{participant_address}"
const injectTriggerRoute = "POST /injects/trigger"
const executionControlRoute = "POST /participant-executions/{execution_scope_ref}/control"

// controlPlanePatterns names the complete reference route inventory.
var controlPlanePatterns = []string{ //nolint:gochecknoglobals // Immutable compiled data or a synchronized process-level cache.
	"GET /apparatus/operational-summary",
	"GET /health/live",
	"GET /health/ready",
	"GET /operations/{operation_id}",
	"GET /operations/{operation_id}/controls/{control_id}",
	"GET /operations/{operation_id}/inject-artifacts/{artifact_id}",
	"GET /operations/{operation_id}/inject-capture",
	"GET /operations/{operation_id}/inject-correlation",
	"GET /operations/{operation_id}/inject-delivery",
	"GET /operations/{operation_id}/inject-occurrence",
	"GET /operations/{operation_id}/inject-outcome",
	"GET /operations/{operation_id}/inject-result",
	"GET /operations/{operation_id}/invocation",
	"GET /operations/{operation_id}/participant-cancellation",
	"GET /participant-executions/{execution_scope_ref}",
	"GET /participants/{participant_address}/context",
	"GET /participants/{participant_address}/episodes/{episode_id}/history",
	"GET /participants/{participant_address}/status",
	"GET /snapshot",
	"POST /execution/stop",
	"POST /injects/deliver",
	"POST /injects/trigger",
	"POST /operations/evaluation",
	"POST /operations/orchestration",
	"POST /operations/provisioning",
	"POST /operations/{operation_id}/absence-resolution",
	"POST /operations/{operation_id}/controls",
	"POST /operations/{operation_id}/invocation/controls/{control_id}",
	"POST /operations/{operation_id}/invocation/grant",
	"POST /operations/{operation_id}/invocation/indeterminate",
	"POST /operations/{operation_id}/invocation/observations",
	"POST /operations/{operation_id}/invocation/responses",
	"POST /operations/{operation_id}/participant-cancellation/dispatch",
	"POST /operations/{operation_id}/resolution",
	"POST /participant-executions/{execution_scope_ref}/control",
	"POST /participants/{participant_address}/control-occurrences",
	"POST /participants/{participant_address}/episodes/initialize",
	"POST /participants/{participant_address}/episodes/reset",
	"POST /participants/{participant_address}/episodes/restart",
	"POST /participants/{participant_address}/episodes/terminate",
	"POST /runtime/progress",
	"POST /workflows/reconcile-timeouts",
	"POST /workflows/{workflow_address}/cancel",
}

func receiptHTTPCase(c Case) bool {
	if c.Surface != "http" {
		return false
	}
	switch c.Command {
	case "POST /operations/provisioning", "POST /operations/orchestration", "POST /operations/evaluation", "POST /workflows/reconcile-timeouts", "POST /workflows/{workflow_address}/cancel", injectTriggerRoute, "POST /injects/deliver", executionControlRoute:
		return true
	}
	return strings.HasPrefix(c.Command, "POST "+participantPath+"/episodes/")
}
