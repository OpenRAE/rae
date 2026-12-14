package conformance

// Local vocabulary for the existing runtime contracts and finite probe catalogs.
const (
	callbackFailedCode             = "conformance-callback-failed"
	callbackFailedMessage          = "conformance callback failed"
	mixedCombinationUnsupported    = "conformance.mixed-combination-unsupported"
	modularRecoveryPolicyFailed    = "conformance.modular-recovery-policy"
	policyProbeFailed              = "conformance.participant-policy-probe-failed"
	materializationArchiveContract = "materialization-archive-record-v1"
	policyCasePrefix               = "participant-policy-"
	realizationProbeScope          = "runtime.target.realization-probe"
	targetScopePrefix              = "target:"
	callTransferStart              = "transfer.start_operation"
	keyAction                      = "action"
	conditionAfterGrant            = "after-time-grant"
	modularApplicableSubset        = "applicable-subset"
	modularAuthoredRecovery        = "authored-recovery"
	modularAuthority               = "authority"
	manifestContract               = "backend-manifest-v2"
	conditionBeforeSubmission      = "before-submission"
	callBridgeStart                = "bridge.start_operation"
	cleanupUnverified              = "cleanup-unverified"
	mixedCombinationSubject        = "combination"
	modularConflict                = "conflict"
	mixedControlSubject            = "control"
	mixedControlRepeatedCycles     = "control-repeated-cycles"
	callCoordinatorGrant           = "coordinator.grant"
	crossingDecided                = "decided"
	keyDecision                    = "decision"
	ownerDeclaration               = "declaration-only"
	stageDelivery                  = "delivery"
	keyDeliveryReader              = "delivery_reader"
	resultDenied                   = "denied"
	decisionDeny                   = "deny"
	executionDrain                 = "drain"
	mixedEdgeSubject               = "edge"
	mixedEdgePartialExecution      = "edge-partial-execution"
	mixedEdgeRestart               = "edge-restart-no-reissue"
	compositionEligible            = "eligible"
	keyEvidenceRefs                = "evidence_refs"
	stageExecution                 = "execution"
	stateFailed                    = "failed"
	profileFullControlPlane        = "full-remote-control-plane"
	runtimeImplementation          = "github.com/OpenRAE/rae/implementations/go/runtime/control"
	mixedHandoffSubject            = "handoff"
	mixedHandoffRepeated           = "handoff-repeated-transition"
	keyImplementation              = "implementation"
	timeIncomparable               = "incomparable"
	stateIndeterminate             = "indeterminate"
	modularIntegrity               = "integrity"
	modularMandatoryCoverage       = "mandatory-coverage"
	probeModularControl            = "modular-control"
	conditionNominal               = "nominal"
	originObserved                 = "observed"
	originExecuted                 = "observed-execution"
	profileOrchestrationEvaluation = "orchestration-evaluation"
	crossingContract               = "participant-crossing-occurrence-v1"
	roleProvisioner                = "provisioner"
	profileProvisioningOnly        = "provisioning-only"
	resultReleased                 = "released"
	executionReset                 = "reset"
	episodeRestart                 = "restart"
	executionResume                = "resume"
	keyRevision                    = "revision"
	stateRunning                   = "running"
	keySchemaVersion               = "schema_version"
	modularStaleCut                = "stale-cut"
	modularStrictDenial            = "strict-denial"
	stateSucceeded                 = "succeeded"
	stageTimeGrant                 = "time-grant"
	supportUnsupported             = "unsupported"
	keyVersion                     = "version"
	projectionView                 = "view"
	deliveryWithheld               = "withheld"
	decisionWithhold               = "withhold"
)

// Local vocabulary for the existing runtime contracts and finite probe catalogs.
const (
	modularDependency         = "dependency"
	valueNone                 = "none"
	keyObservationReader      = "observation_reader"
	controlEvaluationContract = "participant-control-evaluation-v2"
	executionPause            = "pause"
	stateQuiescent            = "quiescent"
	keyRaesVersion            = "raes_version"
	keyRuntime                = "runtime"
)

// Local vocabulary for the existing runtime contracts and finite probe catalogs.
const (
	modularNonIFC     = "non-ifc"
	keyOwnerReader    = "owner_reader"
	executionTeardown = "teardown"
)

// Local vocabulary for the existing runtime contracts and finite probe catalogs.
const (
	modularPermissiveInfluence = "permissive-influence"
)

// Local vocabulary for the existing runtime contracts and finite probe catalogs.
const (
	modularSupportStrength = "support-strength"
)
