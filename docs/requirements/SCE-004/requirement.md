---
id: SCE-004
title: "Flexible Tooling Selection in Scenario Steps"
status: ACTIVE
type: FUNCTIONAL
priority: COULD
wave: 3
created_at: 2026-07-15T03:17:25.848251Z
updated_at: 2026-07-20T19:04:49.525045Z
---

# SCE-004 — Flexible Tooling Selection in Scenario Steps

## Statement

Scenario steps shall allow agents or operators to choose their own tools and techniques to achieve step objectives, rather than prescribing specific hardcoded commands. Steps shall define goals and success criteria, not implementation details.

## Rationale

Hardcoded commands prevent agents from demonstrating creative problem-solving and make scenarios brittle to tool version changes. Goal-based steps are prerequisite for meaningful agent benchmarking.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `791` (SCE-002/SCE-004: implement typed runtime fact bindings)
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/runtime-fact-binding-plane-v1.json` (Published runtime fact binding plane contract)
- TESTS → TEST `implementations/go/backend/stub/components_test.go`
- IMPLEMENTS → SPEC `specs/formal/workflows/goal-oriented-steps.md` (Goal-oriented workflow step semantics)
- IMPLEMENTS → GITHUB_ISSUE `653` (SCE-004 — Goal-oriented and tool-flexible scenario steps)
