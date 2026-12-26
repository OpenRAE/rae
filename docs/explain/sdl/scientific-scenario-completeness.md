# Scientific-scenario completeness

An SDL document can be valid but not ready for deployment or for scientific
use. REV1 lets you examine this difference through five intended-use profiles.
The profiles go from a valid fragment to a reproducible input for a benchmark
or study.

Completeness depends on the selected abstraction and the intended-use claim.
An abstract scenario with two computers and three actions can be complete with
no OS, image, or package inventory. An effective open materialization scope
gives choices to the backend. The author does not have to write a complete,
concrete deployment recipe.

Scenario specificity also does not select the
experimental capture or the strength of the evidence. [#1201](https://github.com/OpenRAE/rae/issues/1201)
deliberately corrects design drift that went against this. See the
[clarified intent](../../research/language-extensibility/design-intent.md).
This clarification does not raise the current delivery assessment below.

The normative
{download}`scientific-scenario completeness specification <../../../specs/sdl/scientific-scenario-completeness.md>`
defines the calculation. It links the canonical taxonomy and the delivery
assessment. The complete concern matrix is in those files, which a machine can
read. This guide does not copy it.

The current assessment is deliberately conservative. Only
`valid-sdl-fragment` is complete. The four stronger profiles show their
blocking concerns directly. These include the binding of authored and observed
state, specificity, teardown, and credentials.

They also include time and clocks, participant budgets, verifiers, hidden assets, and trajectories. The
semantics of behavioral relations are now implemented as
`raes-behavioral-relations@rev14`. Each stronger formal relation keeps its
explicit status on the assurance axis. The participant-opacity entry records
one exact result for a finite model. It does not raise this result to a
mathematical proof or to a runtime or backend result.

These profiles are scope contracts. They are not validators that quietly make
normal SDL parsing stricter. They do not certify a backend or an experiment
result. They do not certify reproducibility or behavioral equivalence.

## Participant control delivery

The canonical delivery assessment keeps `participant-action-observation`
partial. The shipped surface now has these parts:

- SEM-230 information-flow semantics relative to the participant.
- API-423 crossing facts.
- RUN-319 mediation and persistence in the reference runtime, with deny first.
- API-407 capability selection.
- ASR-535 finite falsification evidence.
- Issue #802 migration guidance.
- The issue #803 [reader guide with routes by role](../../public/participant-control.md).

That evidence does not raise the concern to implemented. The reference backend
declares all six participant-policy features as not supported. Native backend
realization is still not established. The finite cases do not establish
universal noninterference or equality of projected histories.

They do not establish trace inclusion, simulation, or refinement. They do not establish
strong or weak bisimulation, model checking, or proof. The documentation
explains the assessed status. It does not change the canonical profile or the
assessment.

Issue #1804 publishes the 2026-12-25 assessment.
It binds each evidence claim to Go code and tests.
It does not change a delivery status or a profile outcome.

Issue #976 publishes the 2026-10-31 assessment.
It adds the reproduced finite model check of participant crossing to the
evidence for behavioral relations.
That result covers only the complete `participant-crossing-dpbb-finite-v1@rev2` carrier.
It does not raise `participant-action-observation` or any profile outcome.
The [participant control guide](../../public/participant-control.md) states its limits and nonclaims.

Issue #1008 adds harness evidence for deliberate subversion to this
assessment. This evidence is bound to the source.
The [evaluation guide](../reference/adversarial-control-evaluation.md) keeps
the observed RAE runtime behavior apart from the protocol declarations and the
conditions that are not supported.
This RAE evaluation does not need backend realization first.
This evidence does not certify a backend. It does not raise the completeness of
the whole scenario.

## Use through MCP

Agents that use `raes-mcp` should call `raes_intended_use_profiles` before
they write a scenario or claim that it is ready. With no argument, the tool
lists the five profiles and the OpenRAE delivery outcome that it calculates for
each. With a `profile_id`, the tool gives these items for that intended use:

- The required concerns.
- The current delivery status.
- The evidence references.
- The limits.
- The references to blocking issues.
- The explicit nonclaims.
- The current authoring tools that apply.

For example:

```json
{"profile_id": "controlled-experiment-scenario"}
```

The result is an assessment of **what the current OpenRAE ecosystem delivers**.
It deliberately reports `scenario_assessment.status` as `not-assessed`. The
tool does not examine or certify one SDL document, experiment specification,
backend, or run. Authors use the result to select the correct SDL and
`experiment_*` tools. They also use it to see which stronger claims are still
blocked.
