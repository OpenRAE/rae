---
id: DSL-101
title: "Stable Identifiers And Parameterized Values"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 1
created_at: 2026-04-03T05:39:39.447109Z
updated_at: 2026-04-05T00:39:53.401396Z
---

# DSL-101 — Stable Identifiers And Parameterized Values

## Statement

The language shall preserve stable declared identifiers while allowing parameter values to specialize attributes without changing symbol identity.

## Rationale

Current state: implemented. Stable identifiers and parameterized values are required so reference resolution, composition, and validation remain deterministic across authoring and runtime stages.

## Traceability

- CONSTRAINS → ADR `docs/decisions/adrs/adr-003-workflows-targetable-subobjects-and-enum-variables.md` (ADR-003: leaf enum variables and stable symbol table policy)
- CONSTRAINS → SPEC `specs/formal/composition-readiness.md` (Composition readiness and canonical identity)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/parser.md` (SDL parser behavior and placeholder rules)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/index.md` (SDL overview: stable IDs, variable values)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/sections.md` (SDL sections reference: variable-capable fields)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/limitations.md` (SDL limitations and placeholder constraints)
- CONSTRAINS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json` (SDL authoring input schema)
- CONSTRAINS → SPEC `contracts/schemas/sdl/scenario-instantiation-request-v1.json` (Scenario instantiation request schema)
- TESTS → TEST `implementations/python/tests/test_sdl_parser.py` (Parser tests for stable keys and placeholder acceptance)
- TESTS → TEST `implementations/python/tests/test_sdl_models.py` (Model tests for variable-capable leaf fields and variable definitions)
- TESTS → TEST `implementations/python/tests/test_scenarios.py` (Scenario loading tests preserving placeholders in examples)
- TESTS → TEST `implementations/python/tests/test_runtime_planner.py` (Runtime planner tests for variable-backed OS and count values)

- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/substitution_scalar.go` (Render numbers and check their bounds.)

- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/instantiation_provenance.go` (Check derived fields.)

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/instantiate.py` (Bind typed root and module values.)

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/parameter_derivations.py` (Render numbers and list finite choices.)

- TESTS → TEST `implementations/go/sdl/numeric_derivations_test.go` (Check saved numbers and their revision.)

- TESTS → TEST `implementations/python/tests/test_issue_2116_numeric_derivations.py` (Check saved numbers, finite choices and typed values.)

- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-2116-numeric-parameter-derivations-design.md` (Define number identity and revisions.)

- IMPLEMENTS → GITHUB_ISSUE `2116` (Keep derived number fields.)

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/_source_profile.py` (Select the current revision and owner.)

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/scenario.py` (Select the current revision and owner.)

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/semantic_migration_context.py` (Select the current revision and owner.)

- IMPLEMENTS → CODE_FILE `tools/policy/requirement_order.yaml` (Select the current revision and owner.)

- TESTS → TEST `implementations/python/tests/test_issue_1210_semantic_comparison.py` (Check the revision and owner.)

- TESTS → TEST `implementations/python/tests/test_requirement_governance.py` (Check the revision and owner.)

- TESTS → TEST `implementations/go/internal/parity/corpus_test.go` (Check old revision refusals.)
- IMPLEMENTS → GITHUB_ISSUE `2121` (Variable tokens from the SDL reader)
- IMPLEMENTS → CODE `implementations/go/processor/analysis/satisfiability_translation.go` (Keep variable names in clauses and diagnostic records)
- TESTS → TEST `implementations/go/processor/analysis/satisfiability_tokens_regression_test.go` (Check names, count clauses, imports, and target errors)
- IMPLEMENTS → CODE `implementations/go/internal/sdl/authoring/references.go` (Use the shared SDL token grammar)
- IMPLEMENTS → CODE `implementations/go/sdl/scenario.go` (Expose the native SDL variable recognizer)
- TESTS → TEST `implementations/go/sdl/variable_names_test.go` (Check grammar bounds, name order, and copied results)
- IMPLEMENTS → CODE `implementations/python/packages/raes_processor/satisfiability/evidence.py` (Keep evidence variable names compatible)
- TESTS → TEST `implementations/python/tests/test_satisfiability_variable_names.py` (Check both evidence contracts and their bounds)
- CONSTRAINS → SPEC `contracts/schemas/satisfiability/scenario-satisfiability-evidence-v1.json` (Admit compatible evidence variable names)
- CONSTRAINS → SPEC `contracts/schemas/satisfiability/scenario-satisfiability-evidence-v2.json` (Admit compatible evidence variable names)
- TESTS → TEST `implementations/go/contract/binding/satisfiability_variable_test.go` (Keep evidence name fields as strings)
