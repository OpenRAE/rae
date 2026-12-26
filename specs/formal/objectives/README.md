# Objective semantics

Find exact declarative-objective rules here.
`SEM-202` covers objective windows.
`SEM-207` covers ownership, assignment, targets, success, and dependencies.
The [objective reference](declarative-objective-semantics.md) gives the complete contract.
The [truth algebra](proposition-and-assertion-semantics.md) defines assertion outcomes.

## Scope

- ownership and assignment: `owner`, `assigned_participant`, or both, under
  [ADR-109](../../../docs/decisions/adrs/adr-109-participant-identity-and-objective-assignment.md).
  Ownership resolves to an entity; assignment resolves to an `agents` declaration.
  Each action resolves to a declared action contract, including for an unassigned objective.
- target resolution through the objective-subject purpose of the
  named-reference index (bare or
  section-qualified), fail-closed on missing/ambiguous references
- success interpretation: `mode` (`all_of` / `any_of` / `at_least`) over
  invariant or postcondition `assertions`, under
  [ADR-079](../../../docs/decisions/adrs/adr-079-backend-neutral-proposition-and-truth-semantics.md).
  `at_least` requires a threshold from one to the assertion count.
  Other modes forbid the threshold.
  The former `success.conditions` field is rejected.
- windows: normalized story/script/event/workflow/workflow-step reference
  resolution; consistency between `window.stories`, `window.scripts`,
  `window.events`, `window.workflows`, and `window.steps`; reachability
  derivation from story -> script -> event chains; refresh-dependency derivation
  from workflow and workflow-step refs
- dependency ordering: `depends_on` is an objective-to-objective ordering
  relation, acyclic and fail-closed
- dependency roles: success and `depends_on` edges both order and refresh; window edges only refresh.
  Actor and target references are normalized for fail-closed validation but carry no runtime dependency role today.
  The compiler does not propagate ordering or refresh through actor/target identity.
  Thus they carry no role.
  A future change that compiles them into runtime addresses must add the applicable role
- fail-closed behavior for invalid, dangling, ambiguous, or out-of-window
  references
- composition-ready invariants for later namespace/module expansion

## Implementation mapping

- name-level reference rules:
  `implementations/go/internal/sdl/authoring/semantic_objectives.go`
- objective-window rules:
  `implementations/go/internal/sdl/authoring/semantic_objective_window.go`
- dependency roles and compiled window references:
  `implementations/go/processor/objectives.go`
- authoring models: `implementations/go/internal/sdl/authoring/semantic_objectives.go`
- semantic validation: `sdl.Validate`
- compiled runtime objective resource, addresses, diagnostics, and
  ordering/refresh derivation:
  - `implementations/go/processor/objectives.go`
- planner ordering/refresh reconciliation:
  - `implementations/go/processor/planning`
  - `implementations/go/processor/planning/ordering.go`

## Tests

- `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- `implementations/go/processor/planning/objective_agreement_test.go`
- `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
- `implementations/go/contract/admission/decision_test.go`

## Notes

- `window-consistency.md` captures the objective-window reference model and
  consistency rules (`SEM-202`).
- `declarative-objective-semantics.md` captures the `SEM-207` semantic boundary
  for objective actor binding, target resolution, success interpretation,
  windows, and dependency ordering, plus its implementation/test mapping.
