---
id: DSL-118
title: "Participant Control Context And Instruction Surface"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
created_at: 2026-04-05T01:24:06.664729Z
updated_at: 2026-04-05T01:24:06.664729Z
---

# DSL-118 — Participant Control Context And Instruction Surface

## Statement

The language shall support participant control-context artifacts such as directives, policies, instructions, and similar execution-guiding context without binding the ecosystem to one participant implementation style.

## Rationale

Primary-source refresh shows that participant execution often depends on authored control context, but the ecosystem should model that context generically rather than around one prompting or policy framework.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `299`
- IMPLEMENTS → SPEC `specs/sdl/participant-control-context.md`
- IMPLEMENTS → SPEC `contracts/schemas/backend-manifest/backend-manifest-v2.json`
- IMPLEMENTS → SPEC `contracts/schemas/participant-implementation-configuration/participant-configuration-result-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/participant-implementation-manifest/participant-implementation-manifest-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/plans/admitted-trial-plan-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/processor-manifest/processor-manifest-v2.json`
- IMPLEMENTS → SPEC `contracts/schemas/satisfiability/scenario-satisfiability-evidence-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/sdl/instantiated-scenario-snapshot-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/sdl/instantiated-scenario-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/sdl/materialized-scenario-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/references.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/combine.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/declarations.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/editor_purposes.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_references.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/instantiate.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_propositions.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_control_context.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_behavior_specs.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/participant_configuration.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/control_occurrence.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/control_local.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/control_context_local.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/control_context_record.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_mixed.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/control_fold_targets.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/control_occurrence_joins.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/control_fold.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/flow_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/flow_bindings.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/participant_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_tools.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_behaviors.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/projection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/bindings.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/entry_compile.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/plan_compile.go`
- TESTS → TEST `implementations/go/internal/sdl/authoring/editor_complete_test.go`
- TESTS → TEST `implementations/go/contract/admission/configuration_control_boundaries_test.go`
- IMPLEMENTS → DOCUMENTATION `docs/explain/sdl/control-context-migration.md`
- IMPLEMENTS → SPEC `contracts/provenance/sdl-lineage-ledger-v2.json`
- TESTS → TEST `implementations/tooling/go/governance/sdl_lineage_reference_test.go`
- TESTS → TEST `implementations/tooling/go/governance/sdl_catalog_parity_reference_test.go`
- TESTS → TEST `implementations/go/internal/contract/sdlrules/runtime_inventory_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/import_constraints.go`
