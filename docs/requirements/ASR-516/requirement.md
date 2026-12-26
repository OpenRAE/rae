---
id: ASR-516
title: "RAES Authoring Adapter Semantic Consistency"
status: ACTIVE
type: FUNCTIONAL
priority: SHOULD
wave: 3
created_at: 2026-04-03T07:17:05.483661Z
updated_at: 2026-09-16T02:12:52Z
---

# ASR-516 — RAES Authoring Adapter Semantic Consistency

## Statement

RAES shall publish conformance vectors that let CLI, agent or MCP, graphical, and documentation-driven adapters prove that they produce equivalent canonical RAES artifacts, diagnostics, and semantic results for the same admitted inputs. Concrete user journeys, pack files, and runtime outcomes remain under their owning repositories.

## Rationale

Retains the RAES conformance responsibility while HUB-6 owns cross-product task and acceptance coordination.

## Traceability

- DOCUMENTS → GITHUB_ISSUE `1005` (ASR-516 — RAES Authoring Adapter Semantic Consistency)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1005-asr-516-authoring-adapter-semantic-consistency-preflight.md` (ASR-516 authoring adapter semantic consistency architecture preflight)
- IMPLEMENTS → DOCUMENTATION `specs/conformance/authoring-adapters.md` (Bounded authoring observation and independent comparison-axis contract)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/analysis/authoring.go`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/contract.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/analysis/authoring_observation.go`
- IMPLEMENTS → CONFIG `tools/policy/requirement_order.yaml` (Bounded conformance delivery ownership with retained prerequisites)
- IMPLEMENTS → SPEC `contracts/schemas/authoring-adapters/authoring-adapter-vector-v1.json` (Portable vector contract)
- IMPLEMENTS → SPEC `contracts/schemas/authoring-adapters/authoring-adapter-comparison-v1.json` (Portable independent-axis comparison contract)
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/authoring-adapter-conformance.md` (Consumer API and finite-evidence boundaries)
- TESTS → TEST `implementations/go/processor/analysis/authoring_test.go`
- TESTS → TEST `implementations/tooling/go/governance/requirement_record_test.go`
- TESTS → TEST `implementations/tooling/go/governance/specification_coverage_semantics_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_boundary_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_semantics_test.go`
- TESTS → TEST `implementations/go/processor/analysis/exploit_test.go`
- IMPLEMENTS → SPEC `contracts/schemas/authoring-adapters/authoring-adapter-profile-v1.json` (authoring-adapter-profile-v1 published schema)
