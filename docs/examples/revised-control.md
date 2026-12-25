# Run the revised control examples

Run tests of reusable control, injects, recovery policy, and mixed execution.
Complete the [first-scenario tutorial](../public/tutorials/first-scenario.md) before working with runtime examples.
These commands run the tests of the [runtime repository](https://github.com/OpenRAE/runtime) against controlled providers.
They test RAE parsing, plans, admission, stores, and public calls.
They need no backend installation, daemon, credential, or external service.

Use a checkout of the runtime repository and its pinned Go toolchain.
Get the test inputs one time from the root of that checkout:

```sh
bash tools/fixtures.sh
```

Run each command below from the same root.
Exit code `0` means the selected assertions passed; failures exit nonzero.

The support requirements are the same for all four groups below.
The results below describe what each test checks.
They are not native deployment logs.
The [support reference](../explain/reference/revised-control-semantics.md) defines the limits of these results.

## Repeat two control edges

The [executable case](https://github.com/OpenRAE/runtime/tree/dev/implementations/go/runtime/control)
uses the compiled policy and trusted cut owner in
[`OpenRAE/runtime/implementations/go/runtime/control`](https://github.com/OpenRAE/runtime/tree/dev/implementations/go/runtime/control).
The conformance case repeats the `take` and `return` transitions in one episode.
Each request has a fresh key and names the current history head.

```sh
go -C implementations/go test ./runtime/control ./runtime/conformance \
  -run '^(TestRuntimeParticipantControlGroupOrdersStaleContenders|TestMixedReusableControlMatchesIndependentPython)$'
```

The cases assert that each control change advances the revision by one.
The stale contender retains its attempted coordinates and is rejected.
An exact retry adds no transition.
This exercises reusable control alone.
It establishes no combined reusable-control/mixed-runtime support.

## Execute an inject without participants

The [executable cases](https://github.com/OpenRAE/runtime/tree/dev/implementations/go/runtime/control)
install a release fixture over an in-memory store.
The fixture supplies an authored plan, an admitted request, and the outcome evidence.
The case calls `ControlPlane.SubmitInject` with the exact trigger request.

```sh
go -C implementations/go test ./runtime/control \
  -run '^(TestRuntimeInjectReleaseRetainsOneResult|TestRuntimeInjectKeepsReservationWhenEvidenceBelongsToAnotherScenario|TestRuntimeControlWorldEffectDoesNotRetryAnUncertainRelease)$'
```

The successful case retains one result, and its correlation names the exact occurrence.
An exact retry returns the same receipt without a second admission.

Evidence of another scenario cannot establish success.
The operation then stays indeterminate and keeps its reservation.
A retry does not release an uncertain effect again.
These fixtures do not qualify a deployment backend.

## Preserve authored failure and recovery choices

The [planning test](../../implementations/go/processor/planning/execution_policy_test.go) in this repository
compiles an SDL policy and inspects the native plan.
It exercises `terminate` with and without target support.
The [conformance case](https://github.com/OpenRAE/runtime/tree/dev/implementations/go/runtime/conformance)
independently checks `terminate` and `resume` through parse, compile, and public plan projection.

```sh
go -C implementations/go test ./runtime/conformance \
  -run '^TestModularAuthoredRecoveryUsesThePlanner$'
```

Run the planning test from the root of this repository:

```sh
go -C implementations/go test ./processor/planning \
  -run '^TestPlanRetainsExecutionPolicyAndRefusesMissingSupport$'
```

The cases assert that the requested policy survives projection.
Unsupported recovery produces an explicit admission diagnostic.
The request is not silently changed.
The conformance evidence is `fixture-only`.
These cases perform no native retry or checkpoint resume.
The [recovery guide](../explain/reference/execution-recovery-migration.md) gives the authoring and provider obligations.

## Run simultaneous mixed execution and staged handoff

Use the [mixed-control demonstration](../explain/reference/mixed-control-demonstration.md).
The tests call separate runtimes and readers.
They use a non-identity mapping and coordinate time.
They also test refusal and incomparable order.
Other cases cover partial effects, lost delivery, and stale handoff.

```sh
go -C implementations/go test ./runtime/conformance -run '^TestMixed'
```

The cases compare the fixed probe catalog with observed runtime and store facts.
Denied and invalid-order cases dispatch zero prohibited actions.
Partial effects and missing delivery retain their incomplete outcomes.
Unsupported combinations remain explicit, including reusable control with mixed runtime.
The mixed report therefore retains `passed: false` even when the demonstration checks pass.

For the configuration matrix and the retained evidence, use the [mixed-control guide](../explain/reference/mixed-control-demonstration.md).
The [retained record](mixed-control-demonstration/record.json) keeps the prior source pins and bounded comparison evidence.
Do not replace that historical record merely to document it.
Agreement between fresh processes does not prove independent reproduction.
It establishes neither native backend equivalence nor simulation-to-operation transfer.
Native realization belongs to separate backend distributions under [ADR-115](../decisions/adrs/adr-115-concrete-backends-owned-outside-raes.md).
