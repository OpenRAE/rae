---
id: MOD-001
title: "Codebase modularity and layering"
status: ACTIVE
type: NON_FUNCTIONAL
priority: SHOULD
wave: 3
created_at: 2026-05-09T19:09:48.679Z
updated_at: 2026-12-25T00:00:00Z
---

# MOD-001 — Codebase modularity and layering

## Statement

The Go code shall meet the architecture model in `implementations/architecture.json` (ADR-126):

- The model shall classify each Go package in a layer and list the permitted dependencies of each package and layer.
- CI shall fail on an unclassified package, on a dependency that the model does not permit, and on an ADR-126 rule without a check.
- Each failure shall name the rule and the location, and state how to fix it.
- Each change shall declare its packages and dependencies in the model and pass the design check before its Go code is written.
- The Go checks shall have no baseline.
- No non-test, non-generated Go source file shall have more than 1,000 lines. No allowlist shall exempt a file.

## Rationale

Layering rules across the codebase prevent the drift that makes modules tightly coupled. One initiative-level requirement anchors the CI gates and the ADRs that enforce the layers.

## Traceability

- IMPLEMENTS → ADR `docs/decisions/adrs/adr-015-sdl-processor-layering-and-source-file-size-cap.md` (ADR-015: SDL/Processor Layering And Source-File Size Cap)
- IMPLEMENTS → GITHUB_ISSUE `410` (Re-architect SDL, processor, authoring suite, and runtime module boundaries)
- CONSTRAINS → CONFIG `tools/policy/adr_policy.yaml` (ADR policy module-boundary configuration)
- IMPLEMENTS → PULL_REQUEST `412` (Implement runtime module boundaries)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-036-sdl-processor-runtime-module-boundaries.md` (ADR-036: SDL, Processor, Runtime Module Boundaries)
- IMPLEMENTS → PULL_REQUEST `759` (refactor: clear PR 753 Sonar findings)
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-117-ratcheted-structural-checks.md` (ADR-117: Ratcheted Structural Checks for Package Modules)
- IMPLEMENTS → GITHUB_ISSUE `1734` (Quality refactor 00: Add structural checks and a ratchet before the refactor starts)
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-126-go-architecture-model.md` (ADR-126: Go Architecture Model)
- IMPLEMENTS → GITHUB_ISSUE `1775` (Go port 02: Define the architecture model and check code and designs against it)
- CONSTRAINS → CONFIG `implementations/architecture.json` (Go architecture model)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/arch/model.go` (Architecture model and design checks)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/arch/code.go` (Code loading and code checks)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/arch/rules.go` (ADR-126 rule table check)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/archcheck/main.go` (Architecture check command)
- TESTS → TEST `implementations/tooling/go/arch/model_test.go` (Design check tests)
- TESTS → TEST `implementations/tooling/go/arch/code_test.go` (Code check tests)
- TESTS → TEST `implementations/tooling/go/arch/rules_test.go` (Rule table and rule coverage tests)
- TESTS → TEST `implementations/tooling/go/cmd/archcheck/main_test.go` (Architecture check command tests)

- IMPLEMENTS → GITHUB_ISSUE `1859` (Complete Go architecture contracts and current system views)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/arch/api.go` (Typed package interfaces and code comparison)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/arch/documents.go` (Design commitments and current-view checks)
- TESTS → TEST `implementations/tooling/go/arch/api_test.go` (Typed API regression tests)
- TESTS → TEST `implementations/tooling/go/arch/documents_test.go` (Stale API design and system-view tests)
- DOCUMENTS → DOCUMENTATION `docs/develop/go-architecture.md` (Current Go system and trust boundaries)
- IMPLEMENTS → POLICY `implementations/tooling/go/governance/repo_size.go` (Source-file size cap)

- IMPLEMENTS → CODE_FILE `implementations/tooling/go/arch/api_files.go` (Bounded shared snapshot fragments and exact canonical declaration comparison)
- TESTS → TEST `implementations/tooling/go/arch/api_files_test.go` (Shared fragment order, complete closures, duplicate declarations and unchanged snapshot bounds)
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-121-strict-package-layers.md` (ADR-121: Strict Package Layers and a Schema Composition Root)
- IMPLEMENTS → GITHUB_ISSUE `1711` (Quality refactor 02: Remove the import cycle between raes_contracts and raes)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/arch/rules.go` (Package layers and import direction)
- TESTS → TEST `implementations/tooling/go/arch/rules_test.go` (Package layer and import refusals)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1711-strict-layers-design.md` (Issue 1711 strict package layers design)
