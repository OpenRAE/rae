---
id: SCE-003
title: "Adaptive Difficulty Scaling"
status: ACTIVE
type: FUNCTIONAL
priority: COULD
wave: 3
created_at: 2026-07-15T03:17:25.744156Z
updated_at: 2026-07-30T16:57:15.380908Z
---

# SCE-003 — Adaptive Difficulty Scaling

## Statement

Scenarios shall support adaptive difficulty that scales based on agent or operator performance — providing harder challenges when objectives are met quickly and additional guidance when progress stalls.

## Rationale

Fixed difficulty doesn't serve the full range of users (novice students to advanced AI agents). Adaptive difficulty maximizes learning and produces more meaningful benchmark data.

## Traceability

- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/difficulty_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/difficulty_resolution.go`
- TESTS → TEST `implementations/go/contract/admission/difficulty_models_test.go`
- TESTS → TEST `implementations/go/contract/admission/difficulty_resolution_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/run_difficulty.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/accounting.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/experiment_evidence_files.go`
- IMPLEMENTS → SPEC `specs/formal/scenario-variation-trial-realization/README.md` (SCE-003 formal profile and validity boundary)
- DOCUMENTS → DOCUMENTATION `docs/research/scenario-variation-trial-realization/adaptive-difficulty-lineage-and-validity.md` (SCE-003 lineage and validity audit)
- IMPLEMENTS → GITHUB_ISSUE `784` (SCE-003 — Adaptive Difficulty Scaling)
- TESTS → TEST `implementations/go/contract/admission/run_difficulty_reference_test.go`
