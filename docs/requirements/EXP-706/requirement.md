---
id: EXP-706
title: "Trial And Replication Model"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 3
created_at: 2026-04-03T06:39:28.417112Z
updated_at: 2026-06-25T18:25:28.797981Z
---

# EXP-706 — Trial And Replication Model

## Statement

The ecosystem shall support repeated runs, replications, and controlled variation across runs of the same task or study.

## Rationale

Requirement inventory expansion. Experiment systems must represent repeat trials and controlled variation explicitly.

## Traceability

- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/experiment_local.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/trial_supersession.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/comparison/document.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/replacement.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/replacement_history.go`
- IMPLEMENTS → DOCUMENTATION `docs/explain/reference/trial-replacement-migration.md` (Author migration, explicit allocation and coordinator durability prerequisites)
- TESTS → TEST `implementations/go/contract/admission/coverage_experiment_evidence_test.go`
- TESTS → TEST `implementations/go/contract/admission/evidence_relation_test.go`

- DOCUMENTS → ADR `docs/decisions/adrs/adr-068-experiment-trials-replication-and-replay-claims.md` (ADR-068: Experiment Trials, Replication, and Replay Claims)
- DOCUMENTS → SPEC `specs/formal/experiment-core/README.md` (Experiment Core Formal Specification)
- DOCUMENTS → DOCUMENTATION `docs/research/experiment-core/traceability-matrix-exp-706-712.md` (EXP-706/EXP-712 Clause Matrix)
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-068-experiment-trials-replication-and-replay-claims.md` (ADR-068: Experiment Trials, Replication, and Replay Claims)
- IMPLEMENTS → SPEC `specs/formal/experiment-core/README.md` (Experiment Core Formal Specification)
- IMPLEMENTS → DOCUMENTATION `docs/research/experiment-core/traceability-matrix-exp-706-712.md` (EXP-706/EXP-712 Clause Matrix)
- IMPLEMENTS → DOCUMENTATION `docs/research/experiment-core/issue-105-exp-706-712-reproducibility-replay-preflight-guardrails.md` (Issue #105 Experiment Reproducibility and Replay Preflight Guardrails)
- IMPLEMENTS → DOCUMENTATION `docs/research/experiment-core/issue-267-exp-706-trial-replication-preflight-guardrails.md` (Issue #267 EXP-706 Trial Replication Preflight Guardrails)
- TESTS → TEST `implementations/go/contract/admission/whole_file_evidence_test.go`
- TESTS → TEST `implementations/go/contract/admission/evidence_binding_boundaries_test.go`
- IMPLEMENTS → GITHUB_ISSUE `267` (Trial And Replication Model (EXP-706))
