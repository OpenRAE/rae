---
id: DSL-111
title: "Entity And Exercise Timeline Modeling"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 1
created_at: 2026-04-03T05:55:58.251562Z
updated_at: 2026-10-21T00:00:00Z
---

<a id="dsl-111--entity-and-exercise-timeline-modeling"></a>

# DSL-111 entity and exercise timeline modeling

## Statement

The language shall model entities, injects, events, scripts, and stories.
These models shall support exercise organization and timeline structure.

An authorized external request shall instantiate an authored inject.
Each such occurrence shall have its own identity.
Each occurrence shall bind to these exact inputs:

- An admitted plan and source.
- A target and run.
- Concrete realization bindings.
- A bounded input contract.
- Applicable preconditions.
- Trusted order and time.

Retry keys, occurrence identities, and scheduled slots shall prevent duplicate logical execution.
They shall preserve permitted fresh repeats.
Each outcome shall retain distinct evidence:

- Admission and dispatch.
- Backend refusal and effect absence.
- Application and partial application.
- Indeterminate outcomes.

A participant declaration shall not be required.
The only exception is when participant-specific semantics are selected.
The language shall keep portable invocation and outcome semantics distinct from how a backend realizes them.
This shall keep legacy authoring and its historical meaning intact.

## Rationale

This requirement belongs to the inventory phase.
The status audit waits until the full canonical graph is complete.

Issue #1353 defines how authored orchestration leads to a world effect from an external trigger.
Plan installation does not establish that an inject occurred in the world.
Participant status delivery does not establish it either.

## Semantic amendment and evidence boundary

[ADR-112](../../decisions/adrs/adr-112-external-inject-triggering-and-execution.md)
and [EI-01–EI-06](../../../specs/sdl/external-injects.md) define the amendment.
ACTIVE means that the contract is accepted.
It does not certify that the code has adopted it.
The existing model and compiler give evidence for legacy narrative authoring.
The new tests exercise a projection of the design within stated bounds.
The [compatibility contract](../../explain/sdl/external-inject-compatibility.md) governs how production code adopts the design.

Issue #1367 adds the shared-runtime path.
It also adds optional synchronous realization through the OCI entrypoint.
The operator guide states which forms of admission are supported.
It states the limits of native readback and recovery.
Portable carriers can describe more than the installed realizations.
They do not imply that every realization is installed.

## Traceability

- IMPLEMENTS → SPEC `specs/sdl/external-injects.md` (Defines the external occurrence amendment. Does not claim runtime conformance.)
- IMPLEMENTS → GITHUB_ISSUE `1353` (Records the accepted external-trigger design and its canonical requirement amendment.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/adrs/adr-112-external-inject-triggering-and-execution.md` (Records the execution decision accepted on merge.)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/external-inject-compatibility.md` (Defines how producers, readers, and evidence stay compatible.)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/external-inject-cases.md` (Shows worked occurrences and outcomes with bounded claims.)
- TESTS → TEST `implementations/tooling/go/governance/tooling_cases_test.go`

- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/sections.md` (Describes SDL sections for entities, injects, events, scripts, and stories.)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/validation.md` (States the rules for checking entity references and the orchestration timeline.)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/parser.md` (Normalizes timeline fields in the parser, including start-time and end-time.)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/runtime-architecture.md` (Describes how the runtime executes orchestrated injects, events, scripts, and stories.)
- CONSTRAINS → ADR `docs/decisions/adrs/adr-001-scenario-description-language.md` (Makes entities and timeline orchestration first-class SDL sections in ADR-001.)
- CONSTRAINS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json` (Defines the SDL authoring schema for entities and orchestration sections.)
- CONSTRAINS → SPEC `contracts/schemas/sdl/instantiated-scenario-v1.json` (Defines the instantiated SDL schema with normalized entities and timeline structures.)
- TESTS → TEST `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- TESTS → TEST `implementations/go/contract/admission/decision_test.go`
- TESTS → TEST `implementations/go/processor/planning/capability_refusals_test.go`
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/inject-trigger-request-v1.json` (Publishes the schema for `inject-trigger-request-v1`.)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/inject-occurrence-v1.json` (Publishes the schema for `inject-occurrence-v1`.)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/inject-occurrence-outcome-v1.json` (Publishes the schema for `inject-occurrence-outcome-v1`.)

- IMPLEMENTS → GITHUB_ISSUE `1367` (Executes authored external occurrences through the shared runtime.)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/associated.go`
- TESTS → TEST `implementations/go/processor/planning/descendants_test.go`
- TESTS → TEST `implementations/tooling/go/internal/formalmodel/inject_test.go` (Tests bounded claims and lifecycle states. Does not execute a backend.)
