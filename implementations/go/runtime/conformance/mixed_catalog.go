package conformance

const mixedProbeRevision = "mixed-backend-probes/rev1"
const mixedProfile = "mixed-backend-execution"

type mixedCaseDef struct{ id, subject, claim, condition, conditionPoint, timeVariant, bindingVariant, expectedState string }

func mixedCatalog() []mixedCaseDef {
	return []mixedCaseDef{
		{"edge-executes", mixedEdgeSubject, "The admitted edge executes once through its pinned services with separate stage facts.", conditionNominal, conditionBeforeSubmission, conditionNominal, "", stateSucceeded},
		{"edge-time-mapped-incomparable", mixedEdgeSubject, "A cut whose mapped source passes the destination starts no effect.", conditionNominal, conditionBeforeSubmission, "mapped-past-destination", "", stateFailed},
		{"edge-time-segment-incomparable", mixedEdgeSubject, "A cut across clock segments starts no effect.", conditionNominal, conditionBeforeSubmission, "destination-new-segment", "", stateFailed},
		{"edge-unbound-refused", mixedEdgeSubject, "An edge without installed portable services refuses before any call.", conditionNominal, conditionBeforeSubmission, conditionNominal, "unbound", ""},
		{"edge-missing-mapping-refused", mixedEdgeSubject, "A binding that names an absent mapping refuses before any call.", conditionNominal, conditionBeforeSubmission, conditionNominal, "missing-mapping", ""},
		{"edge-reversed-mapping-refused", mixedEdgeSubject, "A binding that reverses the bound clocks refuses before any call.", conditionNominal, conditionBeforeSubmission, conditionNominal, "reversed-mapping", ""},
		{"edge-undeclared-loss-refused", mixedEdgeSubject, "A binding that declares another mapping loss refuses before any call.", conditionNominal, conditionBeforeSubmission, conditionNominal, "undeclared-loss", ""},
		{"edge-refused-before-claim", mixedEdgeSubject, "Withdrawn willingness before the claim leaves an audit-only refusal.", "willingness-withdrawn", conditionBeforeSubmission, conditionNominal, "", ""},
		{"edge-refused-after-time-grant", mixedEdgeSubject, "Willingness withdrawn after the grant cancels the operation before the one-use start.", "willingness-withdrawn", conditionAfterGrant, conditionNominal, "", "cancelled"},
		{"edge-start-refused", mixedEdgeSubject, "A refused start keeps the consumed grant unresolved and creates no later stage.", "start-refused", conditionBeforeSubmission, conditionNominal, "", stateIndeterminate},
		{mixedEdgePartialExecution, mixedEdgeSubject, "Partial execution stays indeterminate and retains its residual state.", "partial-execution", conditionBeforeSubmission, conditionNominal, "", stateIndeterminate},
		{"edge-missing-delivery", mixedEdgeSubject, "A missing destination receipt keeps execution and creates no delivery or observation.", "missing-delivery", conditionBeforeSubmission, conditionNominal, "", stateIndeterminate},
		{mixedEdgeRestart, mixedEdgeSubject, "A reopened store returns the original operation and calls no service again.", conditionNominal, conditionBeforeSubmission, conditionNominal, "", stateSucceeded},
		{"handoff-commits", mixedHandoffSubject, "A native transfer commits the next phase only after destination-owner readback.", conditionNominal, conditionBeforeSubmission, conditionNominal, "", stateSucceeded},
		{"handoff-stale-transfer", mixedHandoffSubject, "A stale transfer fails with source-owner readback and keeps the phase.", "stale-transfer", conditionBeforeSubmission, conditionNominal, "", stateFailed},
		{mixedHandoffRepeated, mixedHandoffSubject, "Repeated attempts fence on the current cut and never transfer twice.", "stale-transfer", conditionBeforeSubmission, conditionNominal, "", stateSucceeded},
		{mixedControlRepeatedCycles, mixedControlSubject, "Repeated control cycles advance one revision each and the next action dispatches once.", conditionNominal, conditionBeforeSubmission, conditionNominal, "", stateSucceeded},
		{"control-dispatch-refused", mixedControlSubject, "A backend refusal at the dispatch boundary fails the action without a control change.", "dispatch-refused", conditionBeforeSubmission, conditionNominal, "", stateFailed},
		{"combination-reusable-control-with-mixed-runtime", mixedCombinationSubject, "Reusable control combined with a mixed runtime has no supported path.", conditionNominal, conditionBeforeSubmission, conditionNominal, "", ""},
		{"combination-distributed-portable-mixed", mixedCombinationSubject, "A distributed dispatcher combined with portable mixed services has no supported path.", conditionNominal, conditionBeforeSubmission, conditionNominal, "", ""},
	}
}
