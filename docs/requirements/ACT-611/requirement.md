---
id: ACT-611
title: "Autonomous Service And Agent Behavior Vocabularies"
status: ACTIVE
type: FUNCTIONAL
priority: SHOULD
wave: 2
created_at: 2026-04-03T06:14:53.234945Z
updated_at: 2026-07-31T04:03:21.544823Z
---

# ACT-611 — Autonomous Service And Agent Behavior Vocabularies

## Statement

The ecosystem shall support behavior vocabularies for autonomous services and agents that act within scenarios as independent participants.

## Rationale

Requirement inventory expansion. Scenarios need to describe autonomous system behavior, not only human-team proxies.

## Traceability

- IMPLEMENTS → SPEC `specs/concept-authority/autonomous-behavior-vocabularies.md` (Autonomous behavior vocabularies specification)
- IMPLEMENTS → SPEC `contracts/concept-authority/fipa-communicative-acts-source-v1.json` (FIPA communicative-act source contract)
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/contract.go`
- TESTS → TEST `implementations/go/contract/concept/concept_test.go`
- IMPLEMENTS → SPEC `contracts/concept-authority/w3c-activitystreams-activity-types-source-v1.json` (W3C ActivityStreams Activity-type source contract)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/concept/bindings.go`
- IMPLEMENTS → GITHUB_ISSUE `211` (Autonomous Service And Agent Behavior Vocabularies (ACT-611))
- TESTS → TEST `implementations/go/contract/concept/bindings_test.go`
- IMPLEMENTS → SPEC `contracts/schemas/concept-authority/fipa-communicative-acts-source-v1.json` (fipa-communicative-acts-source-v1 published schema)
- IMPLEMENTS → SPEC `contracts/schemas/concept-authority/w3c-activitystreams-activity-types-source-v1.json` (w3c-activitystreams-activity-types-source-v1 published schema)
