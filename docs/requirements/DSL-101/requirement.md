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
- TESTS → TEST `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- TESTS → TEST `implementations/go/processor/planning/capability_refusals_test.go`

- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/substitution_scalar.go` (Render numbers and check their bounds.)

- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/instantiation_provenance.go` (Check derived fields.)

- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/instantiate.go`


- TESTS → TEST `implementations/go/sdl/numeric_derivations_test.go` (Check saved numbers. Refuse an old revision.)


- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-2116-numeric-parameter-derivations-design.md` (Define number identity and revisions.)

- IMPLEMENTS → GITHUB_ISSUE `2116` (Keep derived number fields.)




- IMPLEMENTS → CODE_FILE `tools/policy/requirement_order.yaml` (Select the current revision and owner.)

- TESTS → TEST `implementations/go/contract/admission/observation_normalization_test.go`

- TESTS → TEST `implementations/tooling/go/governance/requirement_http_test.go`

- IMPLEMENTS → GITHUB_ISSUE `2121` (Variable tokens from the SDL reader)
- IMPLEMENTS → CODE `implementations/go/processor/analysis/satisfiability_translation.go` (Keep variable names in clauses and diagnostic records)
- TESTS → TEST `implementations/go/processor/analysis/satisfiability_tokens_regression_test.go` (Check names, count clauses, imports, and target errors)
- IMPLEMENTS → CODE `implementations/go/internal/sdl/authoring/references.go` (Use the shared SDL token grammar)
- IMPLEMENTS → CODE `implementations/go/sdl/scenario.go` (Expose the native SDL variable recognizer)
- TESTS → TEST `implementations/go/sdl/variable_names_test.go` (Check grammar bounds, name order, and copied results)
- IMPLEMENTS → CODE `implementations/go/processor/analysis/satisfiability.go`
- TESTS → TEST `implementations/go/processor/analysis/satisfiability_test.go`
- CONSTRAINS → SPEC `contracts/schemas/satisfiability/scenario-satisfiability-evidence-v1.json` (Admit compatible evidence variable names)
- CONSTRAINS → SPEC `contracts/schemas/satisfiability/scenario-satisfiability-evidence-v2.json` (Admit compatible evidence variable names)
- TESTS → TEST `implementations/go/contract/binding/satisfiability_variable_test.go` (Keep evidence name fields as strings)
