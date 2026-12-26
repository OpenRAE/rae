---
id: RUN-320
title: "Modular Participant-Control Orchestration and Governed Trigger Execution"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 4
created_at: 2026-09-06T00:00:00Z
updated_at: 2026-09-20T00:00:00Z
---

# RUN-320 — Modular Participant-Control Orchestration and Governed Trigger Execution

## Statement

The RAES runtime shall invoke admitted participant-control providers through
the public protocol, compose their exact-cut results under SEM-235, and admit
and commit every effective decision and typed effect intent through existing
crossing/control and operation-store authority before backend effect or
participant disclosure. It shall preserve append-only contribution, provider
state, causal and realization evidence; fresh derived identities; stable
logical effect keys; finite root/depth/firing/retry budgets; predecessor and
subsequent effect distinctions; and ordinary downstream admission. Missing
mandatory support, unaccepted weakening, stale state, conflict, exhausted
required triggers and failed commit shall cause no prohibited dispatch.
Recovery shall distinguish intent, dispatch, observed application and external
uncertainty without blind duplicate execution or unsupported exactly-once
claims. Runtime orchestration shall not select or load scenario-designated
code, implement backend-specific mechanism branches, or take ownership of
out-of-world provider integrity.

## Rationale

RUN-319 and RUN-310 supply crossing/control enforcement and ADR-104 supplies
operation durability. The new owner adds mechanism-neutral composition and
bounded triggered execution while retaining those boundaries.

## Fulfillment boundary

The reference runtime retains the explicitly selected provider/v1 path and
adds explicitly negotiated provider/v2 evaluation under ADR-111. V2 preserves
the complete apparatus, resolves total applicability/required support and
invokes slots in dependency order through bounded supervision. Accepted scoped
state, evaluation, causal consumption, operation and audit share the incumbent
atomic crossing transaction. Newly appended v2 transaction records bind the
actual commit owner and dispatchable intents; historical prepared records stay
immutable. Store readback supplies durable acceptance. Versioned readers preserve
v1 evidence. V2 supports exactly bound compiled handoffs, fresh world injects
and evidenced execution-attempt cancellation through their installed owners.
Required unsupported combinations refuse admission. Realization receipts,
parent-outcome prerequisites, causal depth and replay remain independently
validated; no effect permission or backend realization is inferred from
eligibility.
Typed immutable continuations advance committed effect dependencies only from
exact owner outcomes and renewed effect-authority validation. Parent admission
and cancellation application use distinct owner facts. Unresolved cancellation
does not exclude an ordinary pass when normal mutation and recovery gates allow it.
Synthetic providers establish reference-runtime behavior, not production
mechanisms, distributed atomicity or external exactly-once execution.

## Traceability

- DOCUMENTS → GITHUB_ISSUE `https://github.com/OpenRAE/rae/issues/1068` (Architecture)
- DOCUMENTS → GITHUB_ISSUE `https://github.com/OpenRAE/rae/issues/1069` (Runtime orchestration)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-108-modular-participant-control-and-governed-effects.md` (ADR-108)
- DOCUMENTS → DOCUMENTATION `docs/research/modular-participant-control/composition.md` (PC-05 through PC-12 and PC-15)
- IMPLEMENTS → GITHUB_ISSUE `1069` (Runtime orchestration of participant-control mechanisms and triggered effects)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/control_composition_projection.go`
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1069-run-320-runtime-orchestration-preflight.md` (Issue #1069 runtime orchestration architecture preflight)
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/modular-participant-control-contracts.md` (Runtime orchestration reference and verification map)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/runtimestate/shared.go`
- TESTS → TEST `implementations/go/contract/admission/crossing_context_test.go`
- TESTS → TEST `implementations/go/processor/analysis/exploit_test.go`
- TESTS → TEST `implementations/tooling/go/governance/specification_coverage_semantics_test.go`
- DOCUMENTS → DOCUMENTATION `docs/research/specification-coverage/index.md` (Release 40.0.0 coverage capture for this source state)
- DOCUMENTS → DOCUMENTATION `docs/research/formal-semantic-validation/index.md` (Release 41.0.0 formal retest for this source state)
- DOCUMENTS → DOCUMENTATION `docs/research/specification-coverage/captures/capture-08a9c99e27c3f7d197d6564c8a5c5852833b33625c2d265ecac7775566b7cde9/manifest.json` (Fresh offline source-bound research replay for dependency-ordered provider evaluation; retained protocol limits)
- DOCUMENTS → DOCUMENTATION `docs/research/formal-semantic-validation/captures/capture-76fee14b79cd734502e7498d05fbf5c8d17c34e46dc2ba55bbb94f57d213bec7/manifest.json` (Fresh offline source-bound research replay for dependency-ordered provider evaluation; retained protocol limits)
- DOCUMENTS → DOCUMENTATION `docs/research/formal-semantic-validation/captures/capture-76a22200630a0f623823cce738ef5d90a5984d9d4a69208005548975c980698b/manifest.json` (Offline research replay after provider-evaluation quality cleanup; retained protocol limits)
- DOCUMENTS → DOCUMENTATION `docs/research/specification-coverage/captures/capture-c5e6610f7d0058be6715fe2f5c7ef89ebd468a8ea7177b1ee58298f2b12a9b81/manifest.json` (Offline research replay after provider-evaluation quality cleanup; retained protocol limits)
