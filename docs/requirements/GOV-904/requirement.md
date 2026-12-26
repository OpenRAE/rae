---
id: GOV-904
title: "RAES Semantic Diff and Impact Analysis"
status: ACTIVE
type: FUNCTIONAL
priority: SHOULD
wave: 3
created_at: 2026-04-03T07:16:01.048495Z
updated_at: 2026-08-02T02:51:16.276043Z
---

# GOV-904 — RAES Semantic Diff and Impact Analysis

## Statement

RAES shall publish machine-readable semantic diff and impact-analysis contracts and APIs over admitted RAES scenarios, modules, tasks, runs, evidence specifications, and studies, preserving canonical identity, provenance, uncertainty, and explicit semantic loss. Presentation and pack-aware orchestration belong to consuming repositories.

## Rationale

Narrowed to the RAES semantic contract and analysis kernel consumed by Hub, env-packs, adapters, and backends.

## Traceability

- TESTS → TEST `implementations/go/contract/admission/source_provenance_test.go`
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-110-gov-904-semantic-diff-impact-analysis-preflight.md` (GOV-904 semantic comparison architecture preflight)
- IMPLEMENTS → CONFIG `contracts/profiles/semantic-comparison/reference-v1.json` (GOV-904 governed semantic comparison profile)
- IMPLEMENTS → SPEC `contracts/schemas/semantic-comparison/semantic-comparison-request-v1.json` (GOV-904 semantic comparison request contract)
- IMPLEMENTS → SPEC `contracts/schemas/semantic-comparison/semantic-comparison-result-v1.json` (GOV-904 semantic comparison result contract)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/profile/comparison.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/comparison/subjects.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/comparison/document.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/comparison/impact.go`
- IMPLEMENTS → GITHUB_ISSUE `110` (Issue 110: semantic diff and impact analysis)
- DOCUMENTS → GITHUB_ISSUE `OpenRAE/rae#110` (Machine-readable RAES semantic diff and impact analysis (GOV-904))

- TESTS → TEST `implementations/go/contract/admission/observation_normalization_test.go`
