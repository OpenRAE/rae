# Objective semantics

Implementer-facing reference for the declarative-objective semantics (`SEM-207`),
governed by ADR-016. The formal artifact is
{download}`specs/formal/objectives/declarative-objective-semantics.md <../../../specs/formal/objectives/declarative-objective-semantics.md>`;
this note is the working summary.

## What an objective is

A declarative *objective* binds, in one place:

- an organizational **owner** and/or an **assigned participant**, using `owner`
  (entity) and `assigned_participant` (agent). These are independent relations,
  not realized actor attribution or beneficiary identity. Every `actions` entry
  must name a declared action contract; when assigned, it must also be available
  to that participant;
- zero or more **targets**, resolved through the objective-subject purpose of
  the named-reference index (bare or section-qualified): participants,
  organizations, resources, relationships, propositions, and assertions;
- a **success** interpretation — `mode` (`all_of` / `any_of` / `at_least`) over
  referenced invariant or postcondition assertions. Assertions use typed,
  backend-neutral propositions; executable `conditions` only bind probes. The
  OCR scoring surfaces `metrics`, `evaluations`, `tlos`, and `goals` were
  removed by
  [ADR-073](../../decisions/adrs/adr-073-scoring-reward-language-scope.md);
- an optional **window** that constrains when the objective matters (the
  story/script/event/workflow/workflow-step reachability and consistency rules
  live with the window helper — see
  {download}`specs/formal/objectives/window-consistency.md <../../../specs/formal/objectives/window-consistency.md>`);
- a `depends_on` **ordering** relation onto other objectives, which must be
  acyclic.

Objective semantics are declarative SDL meaning. They do not choose participant
implementations, backend probes, evaluator queries, execution adapters, prompts,
credentials, polling loops, or live control-plane behavior.

## Owners of the rules

Each stage has one owner:

- `implementations/go/internal/sdl/authoring/semantic_objectives.go` checks the
  assignment, owner, action, target, success, window and dependency references.
  It then reports one diagnostic when the `depends_on` graph has a cycle.
  It ignores an unresolved `${var}` placeholder. Instantiation checks the
  value after substitution.
- `implementations/go/processor/objectives.go` resolves the admitted references
  to canonical addresses. It supplies the dependency roles and the
  `window_references` of the compiled objective. Each window reference carries
  its `dependency_roles` and a `namespace_path`.

Whether a proposition has a realizable probe binding is a compilation and
backend-admission concern. The compiler gives different
`evaluation.proposition.*`, `evaluation.assertion.*`, and bound-condition
diagnostics for the resolved addresses. The authoring check uses only the
name-level reference graph, which has a meaning before binding resolution.

## Dependency roles

A success reference and a `depends_on` edge carry **both** roles. The processor
evaluates the objective after its inputs (ordering). It evaluates the objective
again when an input changes (refresh). A window edge carries **only** refresh.
It gives no execution-order constraint.

The authoring check resolves the owner, assignment, action and target
references. They carry **no** role, because the compiler makes no runtime
ordering or refresh dependency from actor or target identity. If a change
compiles that identity into runtime addresses, the same change must add the
applicable role.

`compileObjectives` in `implementations/go/processor/objectives.go` is the one
location of these roles. The planner uses the compiled edges without a second
rule. Thus a change to a success assertion refreshes the objective and each
objective that depends on it.

A compiled address has a kind, such as `evaluation.objective.<n>` or
`orchestration.story.<n>`. Thus a condition and an objective with the same SDL
name stay different.

## Cross-stage agreement

- **validation**: `sdl.Validate` gives one diagnostic for each refused reference;
- **instantiation**: `sdl.Instantiate` gives the same diagnostics;
- **compilation**: `processor.Compile` accepts only an admitted scenario. It
  sets `ordering_dependencies` and `refresh_dependencies`;
- **planning**: `planning.Plan` uses ordering edges for execution order and
  refresh edges for change propagation.

`implementations/go/processor/planning/objective_agreement_test.go` is the
cross-stage agreement suite.
`implementations/go/internal/sdl/authoring/semantic_corpus_test.go` tests the
authoring rules.

## Anti-patterns

- a second objective schema beside `implementations/go/internal/sdl/authoring`, or a second reference
  resolver beside `sdl.Validate`'s named-reference index / the compiler's
  canonical address helpers;
- duplicating the window, dependency, or reference-resolution rules in compiler,
  planner, or tests;
- mixing objective actor binding with participant episode lifecycle or apparatus
  realization, or treating objective targets as backend execution targets;
- encoding evaluator query language, probe commands, credentials, or polling
  behavior in objective `success`;
- editing generated schemas under `contracts/schemas/` directly;
- a `SEM-207`-specific exception, logging, persistence, or audit stack.
