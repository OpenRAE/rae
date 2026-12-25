---
id: SCE-002
title: "Scenario Composition, Parameterization, and Randomization"
status: ACTIVE
type: FUNCTIONAL
priority: SHOULD
wave: 2
created_at: 2026-07-15T03:17:25.688429Z
updated_at: 2026-07-20T02:07:08.261022Z
---

# Scenario composition, parameterization, and randomization

`SCE-002`

## Statement

Scenarios shall support the following to increase exercise variety and prevent rote memorization:

- Composition: combine atomic scenarios into larger campaigns.
- Parameterization: use variables for IPs, credentials, and paths.
- Randomization: vary attack order, target selection, and timing.

## Rationale

Static scenarios become predictable after one run.
CALDERA uses fact-based variable substitution.
Atomic Red Team uses input_arguments.
These show that the use of parameters is standard practice.

## Traceability

- TESTS → TEST `implementations/go/contract/admission/trial_replacement_accounting_test.go`
- TESTS → TEST `implementations/go/contract/admission/factorial_test.go`
- DOCUMENTS → DOCUMENTATION `docs/explain/scenario-family-admission.md` (Describe the pure family admission boundary and its security controls.)

- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/support.go`
- TESTS → TEST `implementations/go/processor/trial/controls_test.go`
- TESTS → TEST `implementations/go/contract/admission/cleanup_test.go`

- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_variation_structure.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/instantiate.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/selection_provenance.go`
- TESTS → TEST `implementations/go/contract/admission/selection_test.go`
- TESTS → TEST `implementations/go/sdl/snapshot_test.go`

- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/bindings.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/replacement.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/replacement_history.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/trial_replacement_history.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/experiment_local.go`
- TESTS → TEST `implementations/go/contract/admission/coverage_experiment_evidence_test.go`
- TESTS → TEST `implementations/go/contract/admission/evidence_relation_test.go`

- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#1014` (Bring selected scenario authority into the portable mixed-composition profile.)
- IMPLEMENTS → SPEC `contracts/schemas/plans/mixed-participant-composition-profile-v1.json` (Carry the scenario snapshot pinned by digest. Carry the compiled allocation.)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/mixed_local.go`
- TESTS → TEST `implementations/go/contract/admission/mixed_local_test.go`
- DOCUMENTS → GITHUB_ISSUE `OpenRAE/rae#1013` (Compose existing SCE-002 authority in SEM-234. Keep its runtime contract unchanged.)
- DOCUMENTS → SPEC `specs/formal/participant-semantics/cross-backend-participant-control.md` (Define the mixed-composition compatibility boundary. Give it a revision.)
- DOCUMENTS → GITHUB_ISSUE `788` (Publish the admitted experiment trial-plan contract for SCE-002.)
- DOCUMENTS → GITHUB_ISSUE `652` (Design scenario variation and deterministic trial realization for SCE-002.)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-084-scenario-variation-and-deterministic-trial-realization.md` (Record ADR-084. Define scenario variation and deterministic trial realization.)
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/scenario-variation-and-trial-realization.md` (Describe the reference architecture for scenario variation and trial realization.)
- DOCUMENTS → DOCUMENTATION `docs/research/scenario-variation-trial-realization/prior-art-and-design-criteria.md` (Review prior art for scenario variation and trial realization. State the design criteria.)
- DOCUMENTS → SPEC `specs/formal/scenario-variation-trial-realization/README.md` (State formal obligations for scenario variation and trial realization.)
- IMPLEMENTS → SPEC `specs/sdl/variation-points.md` (Specify SDL variation points.)
- IMPLEMENTS → GITHUB_ISSUE `786` (Implement the bounded variation points of an SDL scenario family for SCE-002.)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json` (Publish the SDL authoring schema. Include bounded variation points.)
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/runtime-fact-binding-plane-v1.json` (Publish the runtime fact binding plane contract.)
- IMPLEMENTS → GITHUB_ISSUE `791` (Implement typed runtime fact bindings for SCE-002 and SCE-004.)
- IMPLEMENTS → GITHUB_ISSUE `787` (Add policies for how an experiment selects variation for SCE-002. Add allocation bindings.)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/selection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/factorial.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/consumer.go`
- IMPLEMENTS → SPEC `contracts/schemas/experiment-core/experiment-authoring-input-v1.json` (Publish the schema for how authors select values in an experiment.)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/experiment_yaml.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/app/authoring/experiment.go`
- TESTS → TEST `implementations/go/contract/admission/experiment_yaml_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_variation_slots.go`
- TESTS → TEST `implementations/go/contract/admission/allocation_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_selection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/facts.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/fact_models.go`
- IMPLEMENTS → SPEC `contracts/schemas/plans/admitted-trial-plan-v1.json` (Publish the admitted trial-plan contract schema.)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/trial_plan.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/compiler.go`
- TESTS → TEST `implementations/go/contract/admission/trial_plan_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/fragment_ports.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/trial_fragment.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/types.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/policies.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/entry_compile.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/plan_compile.go`
- TESTS → TEST `implementations/go/contract/admission/whole_file_evidence_test.go`
- TESTS → TEST `implementations/go/internal/contract/capture/capture_test.go`
- VERIFIES → SPEC `contracts/fixtures/plans/trial-compiler-v1/identity-vectors.json` (Check trial compiler v1 coordinates and identity. Use conformance vectors.)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/mixed_apparatus.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/apparatus.go`
- IMPLEMENTS → GITHUB_ISSUE `789` (Compile and admit trial sets for SCE-002. Keep this process deterministic.)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/inputs.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/run_provenance.go`
- TESTS → TEST `implementations/go/contract/admission/trial_join_boundaries_test.go`
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-790-sce-002-trial-realization-provenance-preflight.md` (Define the authoritative boundary for trial realization and provenance integration.)
- IMPLEMENTS → GITHUB_ISSUE `790` (Integrate trial realization with SDL instantiation for SCE-002. Include run provenance.)
- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#1015` (Admit exact mixed and staged realization assignments. Scope them to each trial coordinate.)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/mixed.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/trial/mixed_source.go`
- IMPLEMENTS → DOCUMENTATION `docs/explain/reference/scenario-variation-and-trial-realization.md` (Describe mixed and staged admission. State the runtime nonclaim.)
- VERIFIES → SPEC `contracts/fixtures/plans/trial-compiler-mixed-composition-v1/identity-vectors.json` (Check mixed compiler identity with conformance vectors.)

- TESTS → TEST `implementations/go/contract/admission/accounting_boundaries_test.go`
- TESTS → TEST `implementations/go/contract/admission/evidence_owner_test.go`
- TESTS → TEST `implementations/tooling/go/internal/formalmodel/composition_test.go` (Test composition within bounds. Use existing SCE-002 authority.)
