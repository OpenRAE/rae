# Workflow semantics

This directory holds the repo-native formal artifacts for SDL workflow control semantics.

## Scope

- workflow step kinds and their observable state contracts
- legal transitions for `objective`, `decision`, `switch`, `parallel`, `join`, `retry`, `call`, and `end`
- branch interleaving and parallel barrier release
- join ownership and legal join entry
- step-state visibility before predicate evaluation
- portable workflow result envelopes
- explicit compensation / rollback registration and observation semantics
- scripted, objective, and scaffolded realization semantics

## Invariants

- every `join` has exactly one owning `parallel`
- only the owning parallel's branch closure may enter its `join`
- every explicit branch path converges on the declared `join`
- only observable step kinds may be referenced in step-state predicates
- step-state predicates may only ask for outcomes legal for the referenced step kind
- post-join visibility contains only step state guaranteed on every path to the join
- compensation executes only for successfully completed compensable steps
- compensation order is reverse completion order
- compensation workflows remain acyclic relative to normal `call` edges
- goal-oriented success requires evidence-bearing assertion truth and cannot be
  established by participant self-report

## Implementation mapping

- shared rules: `implementations/go/internal/contract/runtimestate/workflow_contract.go`
- join convergence and guaranteed branch state: `workflow_join_states()` in the shared rules
- general graph mechanics: `implementations/go/internal/base/graph`, through Python `graphlib`
- validator enforcement: `implementations/go/internal/sdl/authoring`
- compiled contracts: `implementations/go/processor`
- typed runtime results and contract checks:
  - `implementations/go/processor`
  - `OpenRAE/runtime/implementations/go/runtime/control`
- smoke/regression coverage:
  - `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`
  - `implementations/go/contract/admission/decision_test.go`
  - `OpenRAE/runtime/implementations/go/runtime/control`
  - `OpenRAE/runtime/implementations/go/runtime/httpapi`
  - `implementations/go/backend/stub/components_test.go`
  - `implementations/go/internal/contract/runtimestate/workflow_contract_test.go`

See also [goal-oriented-steps.md](goal-oriented-steps.md) for SCE-004 mode,
admission, provenance, and success invariants.

## Notes

This first wave uses Markdown as the abstract model format. TLA+ or Alloy can be added later for especially risky changes without changing the code-facing contract described here.
