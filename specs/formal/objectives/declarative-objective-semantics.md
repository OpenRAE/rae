# Declarative objective semantics

## Scope

This note defines the shared semantic boundary for `SEM-207`.

Objective semantics are declarative SDL meaning. They answer:

- which organization owns the objective and which participant is assigned to pursue it
- which declared scenario elements the objective names as targets
- which invariant and postcondition assertions define success
- which window bounds when the objective matters
- which other objectives must precede it

They do not choose participant implementations, backend probes, evaluator
queries, execution adapters, prompts, credentials, polling loops, or live
control-plane behavior.

## Canonical inputs

The implementation must build on these existing authorities:

- SDL structure: `implementations/go/internal/sdl/authoring`,
  `ObjectiveSuccess`, and `ObjectiveWindow`
- parser/model gates: `sdl-yaml/v1`, `sdl.Parse`, canonical-field enforcement,
  explicit migration, variable-key rejection, and `SDLParseError`
- static validation: `sdl.Validate` and `SDLValidationError`
- objective-window analysis: `implementations/go/processor`
- assertion resolution over declared backend-neutral propositions
- runtime compilation: `processor.Compile` and
  `implementations/go/processor`
- dependency graph semantics: `implementations/go/processor/planning`
- runtime diagnostics: `diagnostic.Diagnostic`
- contract/schema authority: `implementations/go/contract/admission`,
  generated `contracts/schemas/`, and fixture validation
- concept/profile authority: `contracts/concept-authority/`,
  `specs/concept-authority/`, controlled vocabularies, reference models, and
  semantic profiles

## Required semantics

Ownership and assignment ([participant contract](../../sdl/participant-identity.md)):

- an objective has `owner`, `assigned_participant`, or both
- `assigned_participant` resolves only to the SDL `agents` section
- `owner` resolves only to flattened SDL entities
- ownership is not assignment, beneficiary identity, or realized actor attribution
- every action resolves to a declared action contract, including when unassigned
- assigned objectives additionally constrain actions to the participant's `actions`

Target resolution:

- targets resolve through the objective-subject purpose of the existing
  named-reference index: participants, organizations, resources,
  relationships, propositions, and assertions
- target resolution remains fail-closed for missing or ambiguous references
- target meaning does not create runtime deployment dependencies unless a
  separately defined runtime contract says so
- targets must not include objectives, workflows, variables, secrets, or
  backend-private objects through a side channel

Success interpretation:

- success references only declared invariant or postcondition assertions. The OCR
  scoring surfaces `metrics`, `evaluations`, `tlos`, and `goals` were removed by
  [ADR-073](../../../docs/decisions/adrs/adr-073-scoring-reward-language-scope.md);
  objective success is no longer expressible against a graded score
- objective success mode composes the referenced assertion outcomes;
  it must not encode evaluator implementation mechanics
- runtime result and execution contracts remain the portable observation
  boundary for evaluated success
- graded scoring, reward, and evaluation outputs are an experiment/evaluator-plane
  concern (ADR-055/064/069), never authored SDL success criteria

Windows:

- window reference parsing, reachability, consistency, and refresh dependency
  derivation come from `implementations/go/processor`
- implementation must not duplicate window rules in validator, compiler,
  planner, or tests

Dependency ordering:

- `depends_on` is an objective-to-objective ordering relation
- the relation is acyclic and fail-closed
- compiled objective dependencies use canonical runtime addresses
- planner ordering and refresh behavior reuse
  `implementations/go/processor/planning`

Dependency roles (which references propagate through the planner):

- success and `depends_on` references carry both ordering and refresh roles
- window references carry only refresh
- owner, assignment, action-constraint, and target references are normalized for fail-closed validation but
  carry no runtime dependency role today.
    The compiler does not propagate ordering or refresh through actor or target identity.
    Thus the analyzer must not advertise a role that the planner will never see. A future change that
  compiles actor or target into runtime addresses lifts the role constant in
  lockstep
- the derived per-objective `ordering_names` / `refresh_names` tuples are
  kind-qualified (`assertion.<n>`, `objective.<n>`, `story.<n>`, `script.<n>`,
  `event.<n>`, `workflow.<n>`) so an assertion and an objective with the same SDL
  name remain distinguishable

## Cross-cutting gates

The design must satisfy every layer it passes through:

- Parser gate: variable substitution may not create or rename objective,
  actor, target, success, or dependency identities.
- SDL model gate: new objective shape belongs in closed SDL models, not in
  untyped dictionaries.
- Validation gate: missing, ambiguous, cyclic, or out-of-scope references are
  collected through `SDLValidationError`.
- Instantiation gate: concrete scenarios rerun semantic validation after
  substitution/defaulting.
- Compiler gate: canonical addresses and diagnostics are emitted through
  existing compiler helpers and `Diagnostic`.
- Planner gate: ordering and refresh semantics use typed dependency helpers,
  not a local topological-sort variant.
- Contract gate: externally visible payload changes go through contract model
  inputs, generated schemas, and fixtures; generated schemas are not edited
  directly.
- Manifest/profile gate: capability, binding-scope, controlled-vocabulary, and
  semantic-profile checks stay in the existing authority helpers.
- Control-plane gate: live operations stay authenticated, authorized,
  idempotent, audited, size-limited, and redacted by existing control-plane
  surfaces.
- Persistence and host/OS gate: objective metadata, diagnostics, audit events,
  snapshots, process arguments, and logs must not carry bearer tokens, secrets,
  raw credentials, backend-private payloads, or full tracebacks.

## Extensibility seam

`implementations/go/internal/sdl/authoring/semantic_objectives.go` owns the reference rules.
`implementations/go/processor/objectives.go` owns the ordering and refresh roles.
A rule change or a role change therefore has one owning location.
The planner reads the compiled edges and adds no objective rule.

Each compiled window reference carries a `namespace_path` slot reserved for module/import expansion.
Namespacing may extend a reference's identity.
It must not change the reference kind, dependency-role set, or acyclicity/fail-closed rules above.

## Anti-patterns

Avoid:

- a second objective schema beside `implementations/go/internal/sdl/authoring`
- a second reference resolver beside `sdl.Validate`'s named-reference
  index or the compiler's canonical address helpers
- a second objective-dependency graph implementation
- mixing objective actor binding with participant episode lifecycle or
  apparatus realization
- treating objective targets as backend execution targets
- encoding evaluator query language, probe commands, credentials, or polling
  behavior in objective success
- changing generated schemas without changing their contract inputs and
  regenerating
- adding SEM-207-specific exception, logging, persistence, or audit stacks

## Implementation mapping

- name-level reference rules:
  `implementations/go/internal/sdl/authoring/semantic_objectives.go`
- objective-window rules:
  `implementations/go/internal/sdl/authoring/semantic_objective_window.go`
- dependency roles and compiled window references:
  `implementations/go/processor/objectives.go`
- authoring models (closed shape; owner and/or assignment; non-empty
  `success`): `implementations/go/internal/sdl/authoring/semantic_objectives.go`
- semantic validation:
  `sdl.Validate`, which gives one diagnostic for each refused reference
- compiled runtime objective resource, canonical addresses, diagnostics, and
  ordering/refresh derivation:
  - `implementations/go/processor/objectives.go`
- planner ordering/refresh reconciliation over the compiled edges:
  - `implementations/go/processor/planning`
  - `implementations/go/processor/planning/ordering.go`
- implementation-facing reference note:
  `docs/explain/reference/objective-semantics.md` (governed by ADR-016)

## Tests

- `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- `implementations/go/processor/planning/objective_agreement_test.go`
- `implementations/go/contract/admission/decision_test.go`

## Non-goals

This note does not introduce new SDL syntax, add runtime adapters, or define
participant behavior semantics; those are governed elsewhere (the runtime
result/execution contracts, the participant-episode and participant-behavior
requirements). It fixes the semantic boundary and the repo-wide guardrails for
the declarative-objective construct family under `SEM-207`.
