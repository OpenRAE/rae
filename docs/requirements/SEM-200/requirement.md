---
id: SEM-200
title: "Shared Semantic Integrity"
status: DRAFT
type: FUNCTIONAL
priority: MUST
wave: 1
created_at: 2026-04-03T05:39:07.447647Z
updated_at: 2026-04-04T22:54:53.197510Z
---

# SEM-200 — Shared Semantic Integrity

## Statement

The ecosystem shall provide a shared semantic layer that gives scenario constructs explicit, consistent meaning across validation, instantiation, compilation, planning, execution, live observation, and experiment interpretation.

## Rationale

Current state: partially implemented. Semantic consistency is required so language constructs mean the same thing across authoring, processing, contracts, and experiment interpretation rather than drifting between stages or implementations.

## Traceability

- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/runtime-architecture.md` (SDL Runtime Architecture)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/index.md` (SDL Overview)
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/coding-standards.md` (Coding Standards for Semantic Systems)
- CONSTRAINS → ADR `ADR-007` (Lightweight Formal Methods Policy for Semantic Systems)
- CONSTRAINS → SPEC `specs/formal/README.md` (Formal Specs Overview)
- CONSTRAINS → SPEC `specs/formal/objectives/README.md` (Formal Objective Semantics Overview)
- CONSTRAINS → SPEC `specs/formal/workflows/README.md` (Workflow Semantics Overview)
- CONSTRAINS → SPEC `specs/formal/planner/README.md` (Planner Graph Semantics Overview)
- CONSTRAINS → SPEC `specs/formal/runtime-contracts/README.md` (Runtime Contract Semantics Overview)
- TESTS → TEST `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- TESTS → TEST `implementations/go/processor/planning/planning_test.go`
- TESTS → TEST `implementations/go/contract/admission/decision_test.go`
- TESTS → TEST `implementations/go/backend/stub/evaluation_test.go`
- DOCUMENTS → ADR `ADR-016` (Semantic Layer Scope and Coverage Model (SEM-200))
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/shared-semantic-integrity.md` (Shared Semantic Integrity — guardrails note and live coverage model)
- VERIFIES → CODE_FILE `implementations/tooling/go/governance/semantic_coverage.go`
- TESTS → TEST `implementations/tooling/go/governance/semantic_coverage_reference_test.go`
- TESTS → TEST `implementations/go/sdl/emitted_snapshot_test.go` (Check emitted Go snapshots with their schema and reader)
- TESTS → TEST `implementations/go/processor/planning/objective_agreement_test.go`
- IMPLEMENTS → GITHUB_ISSUE `2130` (Check emitted Go snapshots against their own schema and public reader)
