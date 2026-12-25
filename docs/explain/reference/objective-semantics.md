# Objective semantics

This is the reference for developers who implement `SEM-207` (declarative
objective semantics). ADR-016 governs it. The formal file is
{download}`specs/formal/objectives/declarative-objective-semantics.md <../../../specs/formal/objectives/declarative-objective-semantics.md>`.
This note is the working summary.

## What an objective is

A declarative *objective* binds these items in one place:

- **Owner and assigned participant.** `owner` names an entity.
  `assigned_participant` names an agent. An objective has one or both. The two
  relations are independent. They do not identify the actor that did the work,
  or a beneficiary.
- **Actions.** Each `actions` entry must name a declared action contract. If the
  objective is assigned, the action must also be available to that participant.
- **Targets.** An objective has zero or more targets. They resolve through the
  objective-subject purpose of the named-reference index. A reference can be
  bare or can include its section. A target is a participant, organization,
  resource, relationship, proposition, or assertion.
- **Success.** The `mode` is `all_of`, `any_of`, or `at_least`. It applies to the
  invariant or postcondition assertions that the objective names. Assertions use
  typed propositions that do not depend on a backend. Executable `conditions`
  only bind probes.
  [ADR-073](../../decisions/adrs/adr-073-scoring-reward-language-scope.md)
  removed the OCR scoring surfaces `metrics`, `evaluations`, `tlos`, and `goals`.
- **Window.** An optional window limits when the objective matters. The rules
  for stories, scripts, events, workflows, and workflow steps are in the window
  helper. See
  {download}`specs/formal/objectives/window-consistency.md <../../../specs/formal/objectives/window-consistency.md>`.
- **Order.** `depends_on` puts objectives in order. The relation must have no
  cycle.

Objective semantics are declarative SDL meaning. They do not select participant
implementations, backend probes, evaluator queries, or execution adapters. They
also do not select prompts, credentials, polling loops, or live control-plane
behavior.

## Name-level source of truth

`raes.semantics.objective_semantics.analyze_objective_semantics(...)` is the
single name-level analyzer. Its inputs are the SDL constructs by name and the
objective-subject index. An optional `is_unresolved` predicate skips `${var}`
placeholders. They are checked again after instantiation.

The analyzer returns an `ObjectiveSemanticAnalysis` with these fields:

- `references` has the normalized `ObjectiveReference` edges. The kinds are
  owner, assignment, action constraint, target, success, window, and dependency.
  Each edge has its `dependency_roles` and a `namespace_path` slot. Module and
  import expansion use that slot.
- `issues` has the consistency problems in a form that a program can read. For
  each objective, the order is assignment, owner, action, target, success,
  window, dependency. If the `depends_on` graph has a cycle, one global
  `objective.dependency-cycle` issue comes last.
- `dependencies` has the ordering and refresh dependency *names* of each
  objective.
- `window_analyses` has the `ObjectiveWindowAnalysis` of each objective. Callers
  use it again and do not repeat the window resolution.

Callers translate the issue codes into their own format. The validator uses
`_OBJECTIVE_ISSUE_RENDERERS` to make authoring errors. The compiler emits its own
`evaluation.*` diagnostics for the window part.

This analyzer uses only the graph of names, which has meaning before bindings
resolve. It does not check if a proposition has a probe binding that a backend
can realize. Compilation and backend admission make that check. The compiler
emits separate diagnostics for `evaluation.proposition.*`,
`evaluation.assertion.*`, and bound conditions at the resolved addresses.

## Dependency roles

The two roles are ordering and refresh. Ordering means that the objective is
evaluated *after* its inputs. Refresh means that it is evaluated again *when* an
input changes.

| Reference | Roles |
| --- | --- |
| Success and `depends_on` | Ordering and refresh |
| Window | Refresh only |
| Owner, assignment, action constraint, and target | None |

References with no role are still normalized, and validation of them fails
closed. The compiler does not turn actor or target identity into ordering or
refresh dependencies. A role that never gets to the planner would be a false
claim. If a change compiles that identity into runtime addresses, change the
related `REFRESH` or `ORDERING` role constants at the same time.

The analyzer sets the roles of each reference from these constants:

- `OBJECTIVE_SUCCESS_DEPENDENCY_ROLES`
- `OBJECTIVE_DEPENDENCY_DEPENDENCY_ROLES`
- `OBJECTIVE_OWNER_DEPENDENCY_ROLES`
- `OBJECTIVE_ASSIGNMENT_DEPENDENCY_ROLES`
- `OBJECTIVE_ACTION_CONSTRAINT_DEPENDENCY_ROLES`
- `OBJECTIVE_TARGET_DEPENDENCY_ROLES`
- `OBJECTIVE_WINDOW_DEPENDENCY_ROLES`

`partition_objective_dependencies` uses the success, dependency, and window
constants to divide the names into ordering and refresh.

Each category has its own constant, so a role change is in one place only. The
validator, the `ObjectiveRuntime` tuples of the compiler, and the planner get
their behavior from these constants. Thus, a change to a success assertion or an
earlier objective refreshes each objective that depends on it.

The `ordering_names` and `refresh_names` of the analyzer include the kind:
`assertion.<n>`, `objective.<n>`, `story.<n>`, `script.<n>`, `event.<n>`, and
`workflow.<n>`. Thus, an assertion and an objective with the same SDL name stay
different. The compiler builds its canonical `evaluation.*` addresses
independently.

## Cross-stage agreement

- **Validation:** `SemanticValidator._verify_objectives` calls the analyzer and
  shows each issue as an authoring error.
- **Compilation:** `compile_runtime_model()` resolves success and `depends_on`
  references to canonical `evaluation.*` addresses. It runs the window helper for
  the window diagnostics. It uses `partition_objective_dependencies` to get the
  `ordering_dependencies` and `refresh_dependencies` of `ObjectiveRuntime`.
- **Planning:** `plan()` follows those edges. It uses ordering for the execution
  order and refresh for changes.

The cross-stage tests are `TestObjectiveSemanticAgreement` and
`TestObjectiveWindowAgreement` in
`implementations/python/tests/test_fm2_semantics.py`. The unit tests of the
analyzer are in `implementations/python/tests/test_semantics_objectives.py`.

## Anti-patterns

Do not do these things:

- Add a second objective schema beside `raes.objectives`.
- Add a second reference resolver. Use the named-reference index of
  `SemanticValidator` and the canonical address helpers of the compiler.
- Copy the window, dependency, or reference rules into the compiler, planner, or
  tests.
- Mix the actor binding of an objective with the participant episode lifecycle or
  apparatus realization.
- Use objective targets as backend execution targets.
- Put evaluator query language, probe commands, credentials, or polling behavior
  in objective `success`.
- Edit generated schemas under `contracts/schemas/` directly.
- Add an exception, logging, persistence, or audit stack only for `SEM-207`.
