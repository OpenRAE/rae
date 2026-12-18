---
id: EXP-708
title: "Captured Artifact And Observation Model"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 2
created_at: 2026-04-03T06:39:28.640175Z
updated_at: 2026-06-22T02:15:38.425669Z
---

<a id="exp-708--captured-artifact-and-observation-model"></a>

# EXP-708 captured artifact and observation model

## Statement

The ecosystem shall support first-class models for raw captured evidence.
These models shall cover observations, traces, telemetry, artifacts, and other run evidence.

## Rationale

This requirement expands the inventory.
Raw captured evidence needs an explicit model.
Backend-local logs and result blobs must not be its only form.

## Traceability

- TESTS → TEST `implementations/python/tests/test_issue_1547_capture_reference_version.py` (Keeps content proof when capture-spec versions are optional. Rejects explicit version mismatches.)
- TESTS → TEST `implementations/python/tests/test_exp_732_evidence_provenance.py` (Keeps apparatus provenance in the content proof bound to its context.)

- TESTS → TEST `implementations/python/tests/test_formal_semantic_validation.py` (Replays retained production cases to check the source state of the evidence implementation.)
- TESTS → TEST `implementations/python/tests/test_specification_coverage.py` (Binds the current capture to the evidence contracts and processor source.)
- TESTS → TEST `implementations/python/tests/test_issue_989_versioned_evidence.py` (Keeps current replay separate from immutable historical evidence.)
- DOCUMENTS → DOCUMENTATION `docs/research/formal-semantic-validation/bundles/retest-v20.json` (Records a replay of production cases against the integrated source for issue #1237 within stated bounds.)
- DOCUMENTS → DOCUMENTATION `docs/research/specification-coverage/bundles/raes-standardized-specification-coverage-issue-1237-v19.json` (Records a replay of coverage against the bound source. Keeps the existing claim limits.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/capture_dimensions.py` (Shares the semantics for each dimension of captured-evidence admission.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_backend_protocols/observation_capture.py` (Declares which collection outputs can qualify as evidence.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_backend_protocols/observation_manifest.py` (Keeps evidence collection offers intact through a round trip.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/observation_capture.py` (Defines closed declarations of the capabilities for collecting evidence.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/capture_admission.py` (Checks required-evidence admission before effects.)
- TESTS → TEST `implementations/python/tests/test_issue_1237_capture_dimensions.py` (Tests each capture dimension and its diagnostic to protect evidence admission.)
- TESTS → TEST `implementations/python/tests/test_issue_1237_capture_ingress.py` (Tests required-evidence admission through entrypoints that can cause effects.)
- TESTS → TEST `implementations/python/tests/test_issue_1237_governance.py` (Tests that evidence owners keep prerequisites and traceability intact.)
- IMPLEMENTS → GITHUB_ISSUE `1237` (Gives capture admission and evidence proof one source of authority.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/evidence_satisfaction.py` (Keeps immutable content proof for consumers of tasks, runs, metrics, studies, and conditions.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/evidence_output_validation.py` (Resolves the published schema and its semantic validator together before evidence can qualify.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/evidence_output_contracts.py` (Resolves the published schema and its semantic validator together before evidence can qualify.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/evidence_satisfaction.py` (Checks emitted bytes within bounds through the registered output owner.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/experiment_study_run_validation.py` (Keeps the validated evidence proof for each run in a study.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/experiment_analysis.py` (Uses proof-bound condition evidence for study allocation.)
- TESTS → TEST `implementations/python/tests/test_issue_1237_evidence_proof.py` (Tests immutable proof and negative content cases shared by tasks, runs, and studies.)
- TESTS → TEST `implementations/python/tests/test_issue_1237_output_registry.py` (Fails closed if the schema or semantic owner is missing.)
- DOCUMENTS → DOCUMENTATION `docs/migration/required-capture-admission.md` (Explains how to use proof and extend evidence output.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1237-capture-proof-authority-preflight.md` (Sets the authority rules for capture and evidence.)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-064-experiment-evidence-and-measure-contract-boundary.md` (ADR-064 Experiment Evidence and Measure Contract Boundary)
- DOCUMENTS → SPEC `specs/formal/experiment-core/README.md` (Experiment Core Formal Specification)
- TESTS → TEST `implementations/python/tests/test_runtime_contracts.py` (Tests evidence records that conform and records that must be rejected.)
- IMPLEMENTS → GITHUB_ISSUE `88` (Experiment evidence & measures (EXP-707, EXP-708, EXP-709, EXP-715))
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/experiment_run.py` (Checks task and run structure. Keeps evidence satisfaction claims separate.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/experiment_conditions.py` (Matches conditions without accepting unsupported evidence-id claims.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/evidence_satisfaction.py` (Checks evidence satisfaction against the emitted content.)
- TESTS → TEST `implementations/python/tests/test_issue_1112_capture_admission.py` (Tests proof for evidence records, artifact bytes, digests, and fields.)
- TESTS → TEST `implementations/python/tests/test_issue_1401_media_type_coherence.py` (Tests that registered media declarations reach proof backed by content.)

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/artifact_bytes.py` (Checks artifact size and checksum through bounded reads.)
- TESTS → TEST `implementations/python/tests/test_issue_2163_required_file_capture.py` (Tests whole-file evidence joins. Keeps collection coverage independent.)
