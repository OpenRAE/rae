---
id: DSL-438
title: "Target-Node CPU Architecture Semantics"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 1
created_at: 2026-08-02T14:43:12.079794Z
updated_at: 2026-10-21T00:00:00Z
---

# DSL-438 — Target-Node CPU Architecture Semantics

## Statement

The language shall represent a target-node CPU architecture requirement as a first-class, optional VM-node attribute drawn from a governed canonical vocabulary with authoring aliases, case-insensitive normalization, and a governed extension form for custom values, kept distinct from runtime-package artifact architecture and from backend host architecture; shall define deterministic, fail-closed compatibility between a target node and each architecture-constrained runtime package, including that a node without a target architecture may not carry an architecture-constrained package; shall give absence explicit no-requirement semantics that never infer the controller, host, runner, image, or emulator default architecture; and shall expose the requirement to backend realization-support disclosure so a conformant backend can report whether it can realize the target architecture without the processor selecting a runner.

## Rationale

Issue #674: the SDL Node model had no CPU architecture attribute — Resources carried only RAM and CPU count, and the runtime-package architecture field describes a package artifact, not the architecture the target node or guest requires. Without a first-class, governed target-node architecture, an authored environment cannot express a realization-relevant node constraint and cross-backend equivalence is ambiguous. RAES owns the controlled architecture value, schema placement, normalization, and target/package compatibility; env-packs, adapters, and backends retain physical host capability, selection, negotiation, and realization evidence.

## Traceability

- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_nodes.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/concerns.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/sdlrules/runtime_inventory.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_runtime_sensors.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/source_provenance.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/headers.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/instantiate.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/realization/compile.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_actions.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history_resources.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/projection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/provisioning.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/materialization_capabilities.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/capability_domains.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/capabilities.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/analysis/satisfiability_translation.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/backend_capability_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/manifest_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/backend_manifest_projection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/capability_authority.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/envelope.go`
- TESTS → TEST `implementations/go/processor/realization/concerns_test.go`
- TESTS → TEST `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- TESTS → TEST `implementations/go/contract/concept/concept_test.go`
- TESTS → TEST `implementations/go/contract/admission/capability_models_test.go`
- TESTS → TEST `implementations/go/backend/stub/manifest_test.go`
- IMPLEMENTS → GITHUB_ISSUE `674` (Add target-node CPU architecture semantics to SDL)
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-674-target-node-cpu-architecture-preflight.md` (Issue #674 target-node CPU architecture preflight decision note (defines vocabulary, normalization, compatibility rules, absence semantics))
- IMPLEMENTS → CONFIG `contracts/concept-authority/controlled-vocabularies-v1.json` (Concept-authority controlled vocabularies — provisioner-node-architectures governed vocabulary)
