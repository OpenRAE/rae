package admission

const (
	termArchitecture        = "architecture"
	termAutoremoved         = "autoremoved"
	termClosed              = "closed"
	termConfiguration       = "configuration"
	termConstrained         = "constrained"
	termEnum                = "enum"
	termForbidden           = "forbidden"
	termGovernedReference   = "governed-reference"
	termInteger             = "integer"
	termLiteral             = "literal"
	termNetwork             = "network"
	termNumericInterval     = "numeric-interval"
	termOpen                = "open"
	termOsDistribution      = "os_distribution"
	termReady               = "ready"
	termRecord              = "record"
	termRefreshDependencies = "refresh_dependencies"
	termTerminated          = "terminated"
	termUnchanged           = "unchanged"
	termUndefined           = "undefined"
)

const (
	termOsFamily  = "os_family"
	termOsVersion = "os_version"
)

const (
	termExperimentRunV1 = "experiment-run-v1"
)

const termParticipantEpisodeStateEnvelopeV1 = "participant-episode-state-envelope-v1"

const (
	termBackendMaterializationAttestationV1 = "backend-materialization-attestation-v1"
	termBackendOperationCapabilitiesV1      = "backend-operation-capabilities-v1"
	termBackendOperationControlV1           = "backend-operation-control-v1"
	termBackendOperationRequestV1           = "backend-operation-request-v1"
	termBackendOperationResponseV1          = "backend-operation-response-v1"
	termCleanup                             = "cleanup"
	termEvaluationPlanV1                    = "evaluation-plan-v1"
	termEvidenceRequirements                = "evidence_requirements"
	termExperimentApparatusContextV1        = "experiment-apparatus-context-v1"
	termExperimentDerivedMeasureV1          = "experiment-derived-measure-v1"
	termParticipantControlSelectionV1       = "participant-control-selection-v1"
	termExperimentEvidenceRecordV1          = "experiment-evidence-record-v1"
	termExternal                            = "external"
	termInjectOccurrenceOutcomeV1           = "inject-occurrence-outcome-v1"
	termLinux                               = "linux"
	termMixedBackendStageReportV1           = "mixed-backend-stage-report-v1"
	termMonotonic                           = "monotonic"
	termParticipantControlEvaluationV1      = "participant-control-evaluation-v1"
	termParticipantControlOccurrenceV1      = "participant-control-occurrence-v1"
	termParticipantExecutionBindingV1       = "participant-execution-binding-v1"
	termParticipantExecutionControlV1       = "participant-execution-control-v1"
	termParticipantExecutionServiceStateV1  = "participant-execution-service-state-v1"
	termParticipantObservationEnvelopeV1    = "participant-observation-envelope-v1"
	termParticipantSharedStateRecordV1      = "participant-shared-state-record-v1"
	termPreconditions                       = "preconditions"
	termPropositionTruthResultV1            = "proposition-truth-result-v1"
	termProvisioningPlanV1                  = "provisioning-plan-v1"
	termRealizedTimeModelV1                 = "realized-time-model-v1"
	termRuntimeSnapshotV1                   = "runtime-snapshot-v1"
	termScopedToolAffordances               = "scoped_tool_affordances"
	termSupportedAutonomousActionContracts  = "supported_autonomous_action_contracts"
	termTimeModelV1                         = "time-model-v1"
	termTimeRuntimeStateV1                  = "time-runtime-state-v1"
	termToolAffordances                     = "tool_affordances"
	termTrialCleanupReceiptV1               = "trial-cleanup-receipt-v1"
	termWindow                              = "window"
	termWindows                             = "windows"
)

const (
	termExperimentBindingDescriptorsV1           = "experiment-binding-descriptors-v1"
	termSupportedAutonomousObservationBoundaries = "supported_autonomous_observation_boundaries"
	termWallClock                                = "wall_clock"
)

const (
	termAccelerator                       = "accelerator"
	termBackendManifestV2                 = "backend-manifest-v2"
	termIdentity                          = "identity"
	termItems                             = "items"
	termParticipantResourceBudgetPolicyV1 = "participant-resource-budget-policy-v1"
	termProfileID                         = "profile_id"
	termReconcile                         = "reconcile"
	termRevision                          = "revision"
	termSchemaVersion                     = "schema_version"
	termWindowedCounter                   = "windowed_counter"
)

const (
	termActionRate         = "action_rate"
	termOperationReceiptV1 = "operation-receipt-v1"
)

const (
	termActions                                = "actions"
	termAssociatedArtifactManifestV1           = "associated-artifact-manifest-v1"
	termBackendRuntimeDescendantsV1            = "backend-runtime-descendants-v1"
	termBlake3XofV1                            = "blake3-xof-v1"
	termConcurrentActions                      = "concurrent_actions"
	termExperimentAuthoringInputV1             = "experiment-authoring-input-v1"
	termExperimentTaskV1                       = "experiment-task-v1"
	termMixedBackendExecutionBindingV1         = "mixed-backend-execution-binding-v1"
	termMixedParticipantCompositionProfileV1   = "mixed-participant-composition-profile-v1"
	termOperationStatusV1                      = "operation-status-v1"
	termParticipantContextViewV1               = "participant-context-view-v1"
	termParticipantCrossingOccurrenceV1        = "participant-crossing-occurrence-v1"
	termParticipantDecisionSurfaceV2           = "participant-decision-surface-v2"
	termParticipantEpisodeHistoryEventStreamV1 = "participant-episode-history-event-stream-v1"
	termParticipantImplementationManifestV1    = "participant-implementation-manifest-v1"
	termParticipantInformationStateRecordV1    = "participant-information-state-record-v1"
	termProcessorManifestV2                    = "processor-manifest-v2"
	termRealizationEnvelopeV1                  = "realization-envelope-v1"
	termTrialCleanupPlanV1                     = "trial-cleanup-plan-v1"
)

const (
	termStorageGrowth    = "storage_growth"
	termInferenceTokens  = "inference_tokens"
	termImageGenerations = "image_generations"
)

const (
	termMicrostep = "microstep"
)

const (
	termInstantiatedScenarioV1 = "instantiated-scenario-v1"
)

const (
	termFalse              = "false"
	termNotApplicable      = "not_applicable"
	termObservationEmitted = "observation_emitted"
)

const (
	termTrue = "true"
)

const (
	termParticipantTimeManagementContextV1 = "participant-time-management-context-v1"
	termRaesSdlMaterializedV1              = "raes-sdl-materialized/v1"
	termWallClockOnly                      = "wall_clock_only"
)

const (
	termParticipantJointActionRecordV1 = "participant-joint-action-record-v1"
	termRetry                          = "retry"
	termWorkflow                       = "workflow"
)
