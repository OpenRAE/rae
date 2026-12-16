# Backend target identity in conformance

Status: accepted. The user approved this addendum in chat on 2026-12-13 for issue [#1796](https://github.com/OpenRAE/rae/issues/1796).
The accepted [conformance API proposal](issue-1796-public-api-proposal.md) remains in force.

## Problem

Python separates the configured target name from the backend manifest identity.
Its materialization probe binds `PlanScope.target_name` to `RuntimeTarget.name`.
The source test `test_issue_1667_target_materialization_conformance.py` uses target `attesting` with backend `designation-test`.
It also requires an unsafe target name to fail before backend execution.

The approved Go `conformance.Target` has a `Name` field.
The current `control.NewTargetWithOptions` always derives its target scope from the manifest identity.
Ignoring the configured name changes report coordinates and materialization bindings.
Changing only the planner scope would make the runtime reject that binding.

## Decision

Add one optional field to the existing public type:

```go
type TargetOptions struct {
    Name string
    RecoveryObserver backend.RecoveryObserver
    Observation ObservationProvider
}
```

An empty `Name` retains the manifest-name default.
A supplied name identifies this admitted target and its authority, store and evidence scope.
The constructor applies its existing reference bounds to that name.
It retains the original manifest identity for backend declarations and commitments.

The conformance runner passes its declared `Target.Name` to this constructor.
Materialization planning applies its existing safe-label check before execution.
Conflicting names in `Target` and its provider options are invalid input.

## Verification

Test a target name that differs from its manifest identity.
Require the runtime authority scope, plan source, report and archived attestation to bind the configured name.
Test the empty-name default and refusal of conflicting or unsafe inputs.
Keep the existing cross-target authorization tests.
Update the architecture declarations and pass the design check before implementing this addition.

Mixed component report coordinates and configuration commitments use supplied configured target names.
Manifest identity remains the backend identity.
A sealed component without supplied raw configuration retains the manifest-name fallback.
