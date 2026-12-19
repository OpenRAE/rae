package experiment

const (
	termAborted            = "aborted"
	termCancellation       = "cancellation"
	termCancelled          = "cancelled"
	termCandidate          = "candidate"
	termCleanup            = "cleanup"
	termCleanupFailed      = "cleanup-failed"
	termCompleted          = "completed"
	termConfiguration      = "configuration"
	termEvidence           = "evidence"
	termExecution          = "execution"
	termExecutionAttemptID = "execution_attempt_id"
	termExperimentID       = "experiment_id"
	termFailed             = "failed"
	termIndeterminate      = "indeterminate"
	termNotPerformed       = "not-performed"
	termOperationRefs      = "operation_refs"
	termPassed             = "passed"
	termPending            = "pending"
	termPlanDigest         = "plan_digest"
	termProgress           = "progress"
	termRefDigest          = "ref_digest"
	termRefID              = "ref_id"
	termRetry              = "retry"
	termRun                = "run"
	termRunning            = "running"
	termStudy              = "study"
	termSucceeded          = "succeeded"
	termTimedOut           = "timed-out"
	termUnobserved         = "unobserved"
)

const (
	termCapture       = "capture"
	termCaptureStatus = "capture_status"
	termPlanEntryID   = "plan_entry_id"
	termPlanID        = "plan_id"
	termRefKind       = "ref_kind"
	termUnknown       = "unknown"
)

const (
	termBackend    = "backend"
	termRefVersion = "ref_version"
	termRunID      = "run_id"
)

const (
	termStartedAt = "started_at"
)

const (
	contractTrialCleanupReceipt = "trial-cleanup-receipt-v1"
	contractBackendManifest     = "backend-manifest-v2"
	contractExperimentRun       = "experiment-run-v1"
	contractExperimentStudy     = "experiment-study-v1"
)

const (
	termSchemaVersion = "schema_version"
	termPlan          = "plan"
	termAttempt       = "attempt"
	termDeadline      = "deadline"
	termActorID       = "actor_id"
	termObservation   = "observation"
	termReceipt       = "receipt"
	termCaptureState  = "capture_state"
	termCompensate    = "compensate"
)

const (
	termConfigurationState = "configuration_state"
	termRetryState         = "retry_state"
	termObservedAt         = "observed_at"
	termReset              = "reset"
)
