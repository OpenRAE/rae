# Dependency ordering

## Graph model

Planner semantics operate on canonical compiled resource identities, not on
source-file locality or authoring layout.

Resources expose two typed dependency classes:

- `ordering`
- `refresh`

`ordering` edges define create/start and delete/teardown semantics.
`refresh` edges define recomputation/update propagation when upstream state
changes.

## Required properties

- dependency graphs are normalized to known nodes only
- ordering dependencies are evaluated per domain for cycle detection and stable
  topological order
- create/start order is the ordering topological order
- delete/teardown order is the reverse of ordering topological order
- refresh propagation is transitive over the refresh graph
- refresh propagation does not create cross-domain startup ordering
- ordering cycles are reported fail-closed and invalidate the plan

## Reconciliation semantics

Given desired resources and a prior snapshot:

- missing resources become `create`
- changed resources become `update`
- removed resources become `delete`
- unchanged resources remain `unchanged` unless refresh propagation promotes
  them to `update`

Refresh promotion uses the shared refresh graph closure rather than local
planner heuristics.

## provenance and applicability

The planner produces a plan bound to:

- the validated backend manifest
- the target name when known
- the base snapshot used for reconciliation

Applicability checks compare those provenance anchors before apply. This keeps
semantic planning and runtime execution aligned even when snapshots or targets
change.

## Composition-ready invariants

- dependency semantics operate on resolved canonical identities
- later module/import expansion may change how identities are produced, but not
  how typed dependency edges are interpreted
- planner ordering and refresh semantics must remain independent of source-file
  boundaries

## Implementation mapping

- shared semantic source of truth: `implementations/go/processor/planning/ordering.go`
- planner use sites:
  - `implementations/go/processor/planning`
  - `OpenRAE/runtime/implementations/go/runtime/control`
- property and agreement tests:
  - `implementations/go/processor/planning/planning_test.go`
  - `implementations/go/processor/planning/capability_refusals_test.go`
  - `implementations/go/processor/planning/objective_agreement_test.go`
