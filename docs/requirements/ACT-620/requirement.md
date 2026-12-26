---
id: ACT-620
title: "Participant Control Context Artifacts"
status: ACTIVE
type: FUNCTIONAL
priority: SHOULD
created_at: 2026-04-05T01:24:07.005101Z
updated_at: 2026-04-05T01:24:07.005101Z
---

# ACT-620 — Participant Control Context Artifacts

## Statement

The ecosystem shall support participant control-context artifacts, including directives, policies, instructions, and similar execution-guiding context, as first-class participant assets.

## Rationale

Primary-source refresh shows that participant execution is often shaped by explicit control context that should be modeled as a first-class ecosystem concern.

## Traceability

- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_authored_exposure.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_event_reference.go`
- TESTS → TEST `implementations/go/processor/participant_event_reference_test.go`
- IMPLEMENTS → GITHUB_ISSUE `302`
- IMPLEMENTS → SPEC `specs/supply-chain/participant-control-context-assets.md`
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-control-context-asset-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-control-context-change-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-control-context-record-v1.json`
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/participant-context-view-v1.json`
- IMPLEMENTS → CODE `implementations/go/contract/admission/control_context_local.go`
- IMPLEMENTS → CODE `implementations/go/contract/admission/control_context_record.go`
- IMPLEMENTS → CODE `implementations/go/conformance/contract.go`
- IMPLEMENTS → CODE `implementations/go/contract/admission/control_context.go`
- TESTS → TEST `implementations/go/contract/admission/control_context_test.go`
- TESTS → TEST `implementations/go/processor/participant_authored_exposure_test.go`
- TESTS → TEST `implementations/go/contract/admission/associated_public_test.go`
- TESTS → TEST `implementations/go/contract/admission/associated_test.go`
