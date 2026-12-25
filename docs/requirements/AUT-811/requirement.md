---
id: AUT-811
title: "Agent-Usable Invariants, Scope, And Review Guidance"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 2
created_at: 2026-04-03T07:16:00.222627Z
updated_at: 2026-05-23T16:20:21.075142Z
---

# AUT-811 — Agent-Usable Invariants, Scope, And Review Guidance

## Statement

The ecosystem shall provide machine-usable guidance capturing scope boundaries, invariants, review priorities, and safe-operating expectations for agentic contributors and operators.

## Rationale

Requirement inventory expansion. Agent-facing operation needs explicit guardrails and review guidance in machine-usable form.

## Traceability

- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/agent-guidance.md` (Agent guidance profile user documentation)
- DOCUMENTS → DOCUMENTATION `docs/explain/getting-started.md` (Getting started guidance for agent tool discovery)
- TESTS → TEST `implementations/go/internal/adapter/mcp/server_test.go`
- IMPLEMENTS → GITHUB_ISSUE `225` (Issue #225 Agent-Usable Invariants, Scope, And Review Guidance)
