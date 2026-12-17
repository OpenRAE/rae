package main

// The closed vocabulary is inert. Each model retains its own transition authority.
const (
	termDecisionID                 = "decision_id"
	termDeny                       = "deny"
	termDisposition                = "disposition"
	termFailed                     = "failed"
	termHistoryIntegrityInvalid    = "history-integrity-invalid"
	termInitialStateUnmapped       = "initial-state-unmapped"
	termOccurrence                 = "occurrence"
	termOperationRecordInvalid     = "operation-record-invalid"
	termPartialPublication         = "partial-publication"
	termParticipantControlHistory  = "participant_control_history"
	termParticipantCrossingHistory = "participant_crossing_history"
	termPermit                     = "permit"
	termStage                      = "stage"
	termUnsupported                = "unsupported"
)

const termNotApplicable = "not-applicable"
const termCrossingEvidence = "evidence:crossing-review"

const termCrossingRequirement = "requirement:crossing-review"
