package governance

// Closed record members and sets from the reference evidence format.
const (
	specificationExpectedClassifications   = "deliberately-backend-specific directly-expressible missing profile-or-manifest-constraint"
	specificationExpectedStrata            = "agent-benchmark cyber-range-survey scenario-dsl simulation-emulation-platform"
	specificationSensitiveQueryKeys        = "access_token api_key apikey auth authorization client_secret key password secret sig signature token"
	specificationManifestKeys              = "analysis_path analysis_sha256 bundle_id protocol_path protocol_sha256 revision snapshot_path snapshot_sha256"
	specificationProtocolKeys              = "amendment_log artifact_stages carriers claim classification_rules concepts coverage_strata evidence_status_values execution_rules objective_fail_criteria objective_pass_criteria protocol_id registered_at requests research_question revision sources title validity_threats"
	specificationStratumKeys               = "label minimum_sources stratum_id"
	specificationStageKeys                 = "canonical_entrypoint stage_id"
	specificationSourceKeys                = "artifact_path content_sha256 kind locator revision source_id stratum_id title version"
	specificationRequestKeys               = "concept_ids paraphrase request_id source_refs stratum_id title"
	specificationCarrierKeys               = "artifact_id carrier_id description kind portable"
	specificationConceptKeys               = "artifact_stage_ids atomic concept_id expected_carrier_id expected_classification fail_rule load_bearing meaning request_id success_rule title"
	specificationExecutionRuleKeys         = "load_bearing_failure_forces_refuted missing_concepts_force_partial normal_execution_network_access stage_outcomes unallowed_backend_leakage_forces_refuted validation_strength_values"
	specificationSnapshotKeys              = "" + ("a" + "ces_revision") + " artifacts captured_at concept_results deviations execution_status implementation_surfaces limitations protocol_revision protocol_sha256 snapshot_id snapshot_revision"
	specificationImplementationSurfaceKeys = "content_sha256 path surface_id"
	specificationArtifactKeys              = "artifact_id kind path sha256 validator"
	specificationConceptResultKeys         = "backend_support backend_vocabulary_occurrences classification completeness_disposition concept_id rationale stage_results typed_pointer"
	specificationStageResultKeys           = "artifact_path diagnostic_codes note outcome pointer stage_id validation_strength"
	specificationBackendOccurrenceKeys     = "allowed artifact_path pointer reason term"
	specificationAnalysisKeys              = "analysis_id backend_leakage claim classification_counts evidence_status execution_status generated_at limitations load_bearing_results plain_language_outcome protocol_revision request_results snapshot_id snapshot_sha256"
	specificationRequestResultKeys         = "concept_count failed_stage_count missing_count request_id status"
	specificationClaimKeys                 = "allowed_evidence claim_id disallowed_evidence evidence_artifacts falsification_protocol objective_fail_criteria objective_pass_criteria statement threats_to_validity"
)
