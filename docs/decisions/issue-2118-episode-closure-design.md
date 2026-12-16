# Episode closure design

This design fixes [issue #2118](https://github.com/OpenRAE/rae/issues/2118).
It covers SEM-222 and DSL-120.
The [preflight](issue-2118-episode-closure-preflight.md) names the owners and trust boundaries.
The [episode model](../../specs/formal/participant-episode-model/README.md) defines lifecycle meaning.

## Assertion comparison

Python `EpisodePolicyValidator` owns the check in `raes.validator._participant_episode_policies`.
Go `semanticEpisodeCheck` owns it in `internal/sdl/authoring`.
Callers use the same `parse_sdl`, `compile_runtime_model`, and `Parser.Validate` interfaces.
No exported Go identifier, package, dependency, or schema changes.
The architecture model records the Go owner's new duty before code changes.

Each assertion key contains its proposition reference, role, and polarity.
Omitted polarity means `positive`.
A condition key is the set of its assertion keys.
Names, descriptions, evidence names, and repeated aliases do not change this set.
The check builds an index of completion keys once.
An equal truncation key causes a fatal semantic error.

An incomplete key waits for reference resolution.
The check runs again after binding.
Missing declarations keep their existing errors.
Distinct proposition declarations remain distinct.
There is no predicate solver.

## Module reference ownership

Native composition must qualify every nested episode-policy reference through the existing owned-reference table.
This covers assertions, evidence, actions, time constraints, and reset authority.
Condition keys stay local to their policy.

Use the existing named-reference rule for reset authority.
Reject an ambiguous reset authority within its unit before rewriting names.
Exported and private names must not remove that ambiguity.

The module and host can have the same declaration names.
Those names must still resolve within their respective namespaces.
The admission tests check these boundaries with local in-memory modules.

## Data and trust boundaries

```mermaid
flowchart LR
    A[Untrusted authored SDL] -->|bounded YAML or JSON| B[Source parser and closed models]
    B -->|typed declarations and references| C[Semantic admission]
    D[Scenario assertion declarations] -->|proposition, role, polarity| C
    C -->|fatal diagnostics| E[Existing diagnostic collector]
    C -->|admitted intent| F[Compiler]
    F -->|policy references| G[Bound realization policy]
    H[Admitted state and evidence] -->|one episode generation and decision cut| G
    G -->|authorized evidenced transition| I[Existing episode state and history]
```

Source admission protects the boundary from untrusted SDL to compiled intent.
The new check closes the assertion-alias bypass.
Existing role, evidence, owner, input-budget, and reference checks remain in force.
Tests drive the real parser and native Go semantic admission.
The check needs no network, store, credential, or new service.
It does not execute predicates.

Existing grants and generation checks protect live state changes.
Compilation cannot prove that a condition held or that a choice occurred.

## Competing closure conditions

The bound realization policy uses one admitted state cut for one participant and episode generation.
It must declare a deterministic choice before adoption when different reasons compete.
The model supplies no default priority.
Map order, condition names, and callback arrival cannot decide the reason.

A missing rule cannot establish one unique reason.
It cannot authorize multiple terminal transitions.
Interruption keeps its external authority and history order.

These examples describe policy choices.
They do not claim an implemented evaluator.

| Common state cut | Required treatment |
| --- | --- |
| Completion at a deadline's full end coordinate | The deadline is inclusive. Completion is on time. Equality alone does not establish timeout. |
| Completion at a later microstep of the end tick | The full coordinate can be late. Apply the shared-time contract before selection. |
| Completion and an independently eligible timeout | A policy with completion priority selects `completed`. Another declared rule can select the eligible timeout. |
| Completion and a different truncation condition | A policy with completion priority selects `completed`. Map order has no effect. |
| Timeout and truncation, or all three reasons | The policy must cover each tie. A declared timeout priority selects `timed_out` when timeout is eligible. |
| Multiple conditions for one reason | Produce one evidenced terminal transition. |
| External interruption | Apply the authorized control transition and history order. An unresolved tie cannot become `interrupted`. |

## Compatibility and evidence

The schema, compiled refs, and closure-record shape stay the same.
The structural name check still rejects exact reference reuse.
The semantic check now rejects aliases that previously compiled.
Opposite polarity, different roles, and different conjunctions remain admissible.
Their admission does not prove that they cannot hold together.

Targeted tests cover aliases, order, repeated aliases, defaults, evidence, missing members, imports, and binding.
Existing policy and SEM-222 tests check lifecycle and interruption behavior.
The existing prose checks cover the changed pages.
CI owns full verification and runtime integration.
