# Objective semantics

Implementer-facing reference for the declarative-objective semantics (`SEM-207`),
governed by ADR-016. The formal artifact is
{download}`specs/formal/objectives/declarative-objective-semantics.md <../../../specs/formal/objectives/declarative-objective-semantics.md>`;
this note is the working summary.

## What an objective is

A declarative *objective* binds these items in one place:

- An **owner** (entity), an **assigned participant** (agent), or both. The
  fields are `owner` and `assigned_participant`. The two relations are
  independent. They do not record who acted or who benefits.
- Its **actions**. Each `actions` entry must name a declared action contract.
  If a participant is assigned, that participant must also have the action.
- Zero or more **targets**. A target name can be bare or can include its
  section. It can name a participant, an organization, a resource, a
  relationship, a proposition or an assertion.
- A **success** rule. Its `mode` is `all_of`, `any_of` or `at_least`. It names
  invariant or postcondition assertions, which use typed propositions that do
  not depend on a backend.
- An optional **window**, which limits when the objective matters. See
  {download}`specs/formal/objectives/window-consistency.md <../../../specs/formal/objectives/window-consistency.md>`
  for the rules on stories, scripts, events and workflows.
- A `depends_on` **order** relation to other objectives. It must have no cycle.

Executable `conditions` only bind probes.
[ADR-073](../../decisions/adrs/adr-073-scoring-reward-language-scope.md)
removed the OCR scoring sections `metrics`, `evaluations`, `tlos` and `goals`.

An objective states SDL meaning only. It does not select a participant
implementation, a backend probe, an evaluator query or an execution adapter.
It does not set prompts, credentials, polling loops or live control behavior.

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

Do not do these things:

- Do not add a second objective schema. The owner is
  `implementations/go/internal/sdl/authoring`.
- Do not add a second reference resolver. Use the name index of `sdl.Validate`
  and the address helpers of the compiler.
- Do not copy the window, dependency or reference rules into the compiler, the
  planner or a test.
- Do not mix the actors of an objective with the participant episode lifecycle
  or the apparatus.
- Do not use an objective target as a backend execution target.
- Do not put a query language, a probe command, a credential or a polling rule
  in `success`.
- Do not edit the generated schemas in `contracts/schemas/` directly.
- Do not add an exception, logging, storage or audit stack for `SEM-207` only.
