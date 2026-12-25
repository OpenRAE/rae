---
id: EXP-736
title: "Experiment Authoring Input Specification"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 2
created_at: 2026-07-09T05:57:25.978357Z
updated_at: 2026-07-09T05:58:08.572458Z
---

# EXP-736 — Experiment Authoring Input Specification

## Statement

The ecosystem shall support authoring and validating an experiment specification (pre-run authoring input) that binds an experiment task to a run plan — stochastic controls/seeds, episode controls (turn order, step count, termination), red-variant selection, and either a condition allocation or a target run count — as an input artifact distinct from the archival run, study, and apparatus-context records it produces.

## Rationale

Requirement inventory expansion. The experiment-core contracts are archival provenance outputs; specifying an experiment before execution needs a first-class authoring-input surface analogous to SDL scenario authoring. Decided by ADR-074 (issue #675).

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `675` (Issue #675: experiment authoring surface)
- IMPLEMENTS → SPEC `contracts/schemas/experiment-core/experiment-authoring-input-v1.json` (experiment-authoring-input-v1 published schema)
- TESTS → TEST `implementations/go/contract/admission/experiment_yaml_test.go`
- TESTS → TEST `implementations/go/contract/admission/whole_file_evidence_test.go`
- TESTS → TEST `implementations/go/contract/admission/evidence_binding_boundaries_test.go`
- DOCUMENTS → ADR `docs/decisions/adrs/adr-074-experiment-authoring-input-contract-boundary.md` (ADR-074: Experiment Authoring-Input Contract Boundary)
- DOCUMENTS → SPEC `specs/formal/experiment-core/README.md` (Experiment-core formal spec)
