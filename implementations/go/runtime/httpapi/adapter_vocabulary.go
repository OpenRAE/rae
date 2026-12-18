package httpapi

// Retained command and wire vocabulary.
const (
	idempotencyKeyHeader  = "Idempotency-Key"
	effectLane            = "effect"
	controlLane           = "control"
	readLane              = "read"
	authLane              = "auth"
	auditLane             = "audit"
	anonymousIdentity     = "anonymous"
	forbiddenDetail       = "forbidden"
	supervisionFamily     = "supervision"
	schemaVersionKey      = "schema_version"
	participantFamily     = "participant"
	runtimeFamily         = "runtime"
	resolutionFamily      = "resolution"
	validationDetail      = "request validation failed"
	internalErrorDetail   = "internal server error"
	unavailableDetail     = "control-plane unavailable"
	validationAuditAction = "http-request-validation-failed"
	validationAuditReason = "request-validation-failed"
)
