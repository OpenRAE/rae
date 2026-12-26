# Planner graph semantics

This directory holds the formal artifacts for dependency ordering and
reconciliation semantics.

## Scope

- typed dependency-edge semantics (`ordering` vs `refresh`)
- ordering dependency normalization
- cycle detection
- stable topological order for create/start
- reverse topological order for delete/teardown
- transitive refresh propagation
- reconciliation action semantics over desired resources vs snapshot state
- composition-ready identity invariants for future module/import expansion

## Implementation mapping

- shared graph helpers: `implementations/go/processor/planning/ordering.go`
- planner use sites:
  - `implementations/go/processor/planning`
  - `OpenRAE/runtime/implementations/go/runtime/control`

## Tests

- `implementations/go/processor/planning/planning_test.go`
- `implementations/go/processor/planning/objective_agreement_test.go`
- `implementations/go/processor/planning/capability_refusals_test.go`
- `OpenRAE/runtime/implementations/go/runtime/control`
