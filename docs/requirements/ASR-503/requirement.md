---
id: ASR-503
title: "Formal Semantic Artifacts"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 1
created_at: 2026-04-03T05:40:05.484258Z
updated_at: 2026-04-05T03:16:57.016627Z
---

# ASR-503 — Formal Semantic Artifacts

## Statement

The ecosystem shall maintain formal semantic artifacts that describe the normative meaning of key language and runtime constructs.

## Rationale

Current state: implemented. Normative semantic artifacts are required so high-risk constructs have documented meaning beyond code-level convention.

## Traceability

- TESTS → TEST `implementations/python/tests/test_semantics_objectives.py` (Objective Semantic Tests)
- TESTS → TEST `implementations/python/tests/test_semantics_planner.py` (Planner Semantic Tests)
- DOCUMENTS → DOCUMENTATION `specs/formal/README.md` (Formal Specs Overview)
- CONSTRAINS → ADR `ADR-007` (Lightweight Formal Methods Policy for Semantic Systems)
- CONSTRAINS → SPEC `specs/formal/workflows/state-machine.md` (Workflow State Machine)
- CONSTRAINS → SPEC `specs/formal/workflows/compensation.md` (Workflow Compensation Semantics)
- CONSTRAINS → SPEC `specs/formal/objectives/window-consistency.md` (Objective Window Consistency)
- CONSTRAINS → SPEC `specs/formal/planner/dependency-ordering.md` (Planner Dependency Ordering)
- CONSTRAINS → SPEC `specs/formal/runtime-contracts/workflow-results.md` (Workflow Result Contract)
- CONSTRAINS → SPEC `specs/formal/runtime-contracts/evaluator-results.md` (Evaluator Result Contract)
- TESTS → TEST `implementations/python/tests/test_fm2_semantics.py` (FM2 Semantic Tests)

- IMPLEMENTS → GITHUB_ISSUE `2121` (Variable tokens from the SDL reader)
- IMPLEMENTS → CODE `implementations/go/processor/analysis/satisfiability_translation.go` (Keep variable names in clauses and diagnostic records)
- TESTS → TEST `implementations/go/processor/analysis/satisfiability_tokens_regression_test.go` (Check names, count clauses, imports, and target errors)
- IMPLEMENTS → CODE `implementations/python/packages/raes_processor/satisfiability/evidence.py` (Keep evidence variable names compatible)
- TESTS → TEST `implementations/python/tests/test_satisfiability_variable_names.py` (Check both evidence contracts and their bounds)
- CONSTRAINS → SPEC `contracts/schemas/satisfiability/scenario-satisfiability-evidence-v1.json` (Admit compatible evidence variable names)
- CONSTRAINS → SPEC `contracts/schemas/satisfiability/scenario-satisfiability-evidence-v2.json` (Admit compatible evidence variable names)
- TESTS → TEST `implementations/go/contract/binding/satisfiability_variable_test.go` (Keep evidence name fields as strings)
