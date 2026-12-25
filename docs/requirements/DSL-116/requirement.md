---
id: DSL-116
title: "Participant Behavior Specification Surface"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
created_at: 2026-04-05T01:24:06.394920Z
updated_at: 2026-10-11T18:30:00Z
---

# DSL-116 — Participant Behavior Specification Surface

## Statement

The language shall support first-class specification of participant behavior beyond static participant framing, including reusable behavior definitions and scenario-local behavior declarations.

## Rationale

Primary-source refresh from OpenRange, Open Trajectory Gym, and OpenThoughts-Agent shows that participant behavior needs an explicit authoring surface rather than being inferred from runtime or benchmark conventions.

## Clause verification

- First-class specification beyond static framing: `behavior_specifications`
  entries are named, versioned, lifecycle-governed aggregates over participant,
  role, action, observation, outcome-rule and authority refs. Parser:
  `implementations/go/internal/sdl/authoring/authoring.go` builds the behavior specification
  (`implementations/go/contract/admission/sdl_models.go`). Schema: `$defs.ParticipantBehaviorSpecification` in
  `contracts/schemas/sdl/sdl-authoring-input-v1.json` admits the declaration
  and requires a nonblank `semantic_version` string. Validator:
  `implementations/go/internal/sdl/authoring/semantic_behavior_specs.go` rejects dangling and
  ungoverned refs, and `implementations/go/internal/sdl/authoring/semantic_behavior_specs.go` passes each
  authority scope to `implementations/go/internal/sdl/authoring/semantic_references.go`, which
  rejects dangling and ambiguous scopes. Composition: `implementations/go/internal/sdl/authoring/combine.go`
  lists `behavior_specifications` as an exportable, namespaced section. Compiler:
  `implementations/go/processor/participant_behaviors.go` emits
  `participant.behavior-specification.<name>` records with resolved addresses.
- Scenario-local declarations: a declaration in the importing scenario binds
  imported participants by role, and imported action contracts, observation
  boundaries, outcome rules and authority scopes by qualified name. Parser:
  `implementations/go/internal/sdl/authoring/authoring.go` reports an empty `semantic_version` or an unknown
  `lifecycle_state` as an `sdl.model.invalid` diagnostic at the declaration
  field. Schema: the same definition admits the scenario-local form.
  Validator: `implementations/go/internal/sdl/authoring/semantic_behavior_specs.go` rejects bare names of an imported unit and
  unknown roles, and `implementations/go/internal/sdl/authoring/semantic_behavior_specs.go` rejects bare authority scopes
  through `implementations/go/internal/sdl/authoring/semantic_references.go`. Composition: `implementations/go/internal/sdl/authoring/imports.go` merges the
  namespaced imports the declaration refers to, and `implementations/go/internal/sdl/authoring/combine.go`
  renames unexported declarations into the import's generated
  `<namespace>.__private` segment, so they are not reachable under their
  exported name. Compiler: `implementations/go/processor/participant_behaviors.go` resolves the role and
  qualified refs to the addresses of both imports.
- Reusable definitions: one unit that is also a valid standalone scenario,
  imported twice under distinct namespaces, yields two declarations whose
  participant, action, observation, outcome-rule and authority refs resolve
  only inside their own namespace through composition and compilation. Parser:
  `implementations/go/internal/sdl/authoring/authoring.go` parses the unit on its own and expands imports through
  `implementations/go/internal/sdl/authoring`. Schema: the unit validates against the authoring schema
  on its own. Validator: a ref inside the unit that names nothing the unit
  declares is reported once per import, under the namespaced declaration name,
  when the composed scenario declares nothing of that name; otherwise it binds
  that declaration. An ambiguous ref inside the unit is reported once per
  import. Composition: `implementations/go/internal/sdl/authoring/imports.go` namespaces each import and
  rejects a second unit that declares the same behavior name in one namespace,
  `implementations/go/internal/sdl/authoring/rewrite.go` rewrites the declaration's refs to the unit's
  own declarations into its namespace, and
  `implementations/go/sdl/module/verify.go` enforces the pinned and ranged import
  versions. Compiler: `implementations/go/processor/participant_behaviors.go` emits one record per
  namespace.

## Fulfillment boundary

ACTIVE records the DSL authoring contract and its delivery in #297. The
[composition decision](../../decisions/issue-297-behavior-authoring.md) settles
role and reference scope consistently with ADR-053: roles select matching
participants across the composed scenario, while explicit participant refs
retain their namespaced bindings. Cross-fragment refs may resolve root
declarations; unresolved and ambiguous refs fail against the complete symbol
table. Module exports govern authored name access, not role membership or
runtime permission.

Authored private behavior refs fail before composition, including on direct
`Scenario` construction. Generated private refs remain valid inside imported
units. Imported typed-model failures and malformed import constraints produce
source-anchored `SDLParseError` diagnostics. Published behavior version schemas
reject empty and whitespace-only labels, matching parser validation.

The tests cover reusable local bindings and intentional scenario-wide role
selection, including rejection when selected participants lack a declared tool
binding. These are executable authoring/compiler claims. They do not establish
backend execution or the repeatable control occurrences owned by #1363/#1364
under ADR-110. No issue-297 authoring acceptance criterion is deferred to those
runtime deliveries. Evidence becomes delivered when PR #1426 merges; CI must
verify its current head before merge.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `206` (First-Class Participant Behavior Specifications (ACT-606))
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_propositions.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_models.go`
- IMPLEMENTS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json` (Published authoring schema for behavior specifications)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_behavior_specs.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_references.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/rewrite.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/combine.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/declarations.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_tools.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_behaviors.go`
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/sections.md` (Behavior specification authoring reference)
- DOCUMENTS → SPEC `specs/formal/participant-behavior-model/README.md` (ACT-606 behavior specification aggregate)
- IMPLEMENTS → GITHUB_ISSUE `297` (Verify reusable and scenario-local behavior authoring)
- TESTS → TEST `implementations/go/internal/sdl/authoring/instantiate_test.go`
- TESTS → TEST `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-297-behavior-authoring.md` (Composition design, compatibility and runtime-refactor alignment)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/instantiate.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_boundary_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_semantics_test.go`
- TESTS → TEST `implementations/tooling/go/governance/specification_coverage_semantics_test.go`
- TESTS → TEST `implementations/go/processor/analysis/exploit_test.go`
