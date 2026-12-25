# Execute assigned trials

Execute one original plan entry on another trusted host and return checked observations to its coordinator.

## Before you start

Use the same tested Go checkout on both hosts during preparation.
After the Go release, use the same SDL and runtime versions on both hosts.
Keep the original `trial.RealizationInputs`, processor commitments, and a separate store for each run.
Install the selected target, settings, capture, execution, and cleanup owners on each host.
Authorize the coordinator and worker identities through the host application.

These steps change runtime state and can invoke native effects.
Use an approved target with a verified cleanup procedure.
The fragments require application-owned objects; they do not create a deployment.

A coordinator can admit an experiment once.
It can send the plan entries to separate workers.
RAE keeps the original scenario, settings, and run IDs.
It also owns attempts, cleanup, and replacement policy.
The application supplies hosts, trusted identities, and transport.

## Compose the owners

Each host needs an explicitly installed `control.Target` and `control.TrialRuntimeServices`.
The coordinator needs a `control.TrialOutcomeVerifier` to ingest remote facts.
That verifier reads original native execution records and resolves evidence through authorized owners.
It checks request commitments and checked state changes.
It checks applied settings, cessation, capture, and cleanup.

A matching digest or remote success assertion does not establish those facts.
The installed verifier returns `nil` only after successful native evidence checks.
An error or panic refuses the candidate before its facts are retained.
The host supplies it through `ExperimentRequest.OutcomeVerifier`.
The public administration API refuses callback reentry; the verifier uses its authorized native evidence reader.

The coordinator admits the complete original `trial.RealizationInputs` once:

<!-- example-skip: Requires a host-owned coordinator, original inputs, installed services, evidence reader, and trusted identity. -->
```go
package example

import (
    "context"
    "errors"
    "github.com/OpenRAE/rae/implementations/go/processor/trial"
    "github.com/OpenRAE/runtime/implementations/go/runtime/control"
    "github.com/OpenRAE/runtime/implementations/go/runtime/provider"
)

func executeAssigned(
    ctx context.Context,
    coordinator, worker control.ControlPlane,
    actor, workerActor control.Identity,
    request control.ExperimentRequest,
    services control.TrialRuntimeServices,
    stores func(context.Context, string) (provider.AtomicStore, error),
) error {
    experimentID, err := coordinator.AdmitExperiment(ctx, actor, request)
    if err != nil {
        return err
    }
    schedule, err := trial.PlanBatchSchedule(request.Inputs.Plan)
    if err != nil {
        return err
    }
    if len(schedule.Entries) == 0 {
        return errors.New("no admitted trial entry")
    }
    assignment, err := coordinator.AssignTrial(
        ctx, actor, experimentID, schedule.Entries[0].PlanEntryID, workerActor.ActorRef(), 1,
    )
    if err != nil {
        return err
    }
    bound, err := worker.BindAssignedTrial(ctx, workerActor, control.AssignedTrialRequest{
        Assignment: assignment, Inputs: request.Inputs, Services: services, StoreFactory: stores,
    })
    if err != nil {
        return err
    }
    if _, err = bound.ExecuteTrial(ctx, workerActor, bound.Request()); err != nil {
        return err
    }
    outcome, err := bound.Outcome(ctx, workerActor)
    if err != nil {
        return err
    }
    _, err = coordinator.IngestTrialOutcome(ctx, actor, experimentID, outcome)
    return err
}
```

`coordinator`, the services, identities, and evidence reader above are trusted application composition.
Actor names and assignment IDs carry no authority.
The application checks each caller through its own trusted identity system.
The application checks access to the whole handoff before it sends data.
This includes private trial history in execution snapshots.
It resolves secret references only through existing authorized backend sinks.

## Assign an original entry

`trial.PlanBatchSchedule(inputs.Plan)` exposes the original canonical entry order.
`AssignTrial` admits assignments in that order and atomically checks occupied capacity.
Serial execution is the default.
Parallel execution requires an explicit downstream host allocator authorization.
The SDL `trial_parallelism` value sets the admitted floor and ceiling.
The explicit parallelism argument must be inside them.

<!-- example-skip: Requires the retained coordinator admission, selected entry, authenticated owner, and allocator grant. -->
Use the corresponding Go call in the [complete composition](#compose-the-owners).

An assignment keeps the full sealed plan.
It also keeps the exact processor and scenario commitments.
They retain the original attempt ID and UTC deadline.
An uncertain assignment keeps its capacity after recovery.
Redelivery returns the same assignment and cannot renew its allowance.
A different owner or grant for an existing attempt is refused.

## Bind and advance on the execution host

The worker receives `binding.AssignedTrialV1` after bounded contract validation of the original JSON bytes.
Use the contract admission owner before typed JSON decoding; decoding alone can discard invalid fields.
It reads the original pinned inputs through existing portable carriers.

Only authorized readers can open those sources.
Public SDL family admission uses `sdl.Parse` and `sdl.AdmitFamily`.
The handoff contains portable data, with no live objects or credentials.
Targets, stores, and capabilities stay in the host process.

<!-- example-skip: Requires a host runtime, original pinned inputs, delivered assignment, installed services, and authenticated worker identity. -->
Use the corresponding Go call in the [complete composition](#compose-the-owners).

The binding realizes only the selected original entry.
It checks the whole plan and its sources before effects.
It checks the installed target, settings, capture needs, controls, and cleanup support.
It creates no worker experiment or run identity.
Replacement assignments retain the original root commitment and use the same source inputs.
The worker does not allocate replacements.

`bound.Request()` is a detached `control.TrialUnitRequest`.
`bound.ExecuteTrial(ctx, identity, request)` provides the existing in-process trial-unit handoff.
Go calls pass the authenticated identity explicitly.

It returns a `control.TrialUnitResult` when execution and cleanup observations exist.
It returns `assigned-trial-pending` when more evidence is needed.
The caller must check the original ledger before a retry.
Neither that refusal nor a lost reply authorizes another attempt.

Each host uses the existing scoped runtime ledger and budgets.
Native result checks and resource claims remain in force.
Binding two entries to one shared target does not make their resources independent.

After verified cleanup, call the worker's `RetireRun` for the exact run scope.
Read that run ID from the bound original plan entry.
Later work on that target waits for this retirement.

Durable hosts need a durable engine store and an explicit durable run-store factory.
Recovery uses those original stores and installed owners.
Redelivery reads the retained terminal decision after retirement or retry preparation.
Concurrent deliveries return the same fully attached binding.

## Return original facts

`bound.Outcome(ctx, identity)` exports `binding.TrialOutcomeV1` at any lifecycle cut.
An incomplete outcome can have no execution or cleanup fact.
It needs no fabricated receipt, end time, or successful result.
The carrier keeps original timestamps and evidence.

It also keeps checked snapshots, receipts, and operation states.
It includes operations that are still running or indeterminate.
The caller can read those facts while an advance waits for native work.
A completed outcome requires both execution and cleanup facts.

<!-- example-skip: Requires the live worker binding and original coordinator admission with its installed evidence verifier. -->
Use the corresponding Go call in the [complete composition](#compose-the-owners).

Ingestion checks the stored assignment first.
It then calls the installed evidence verifier.
It refuses another run, attempt, owner, configuration, or commitment.
It checks the result and cleanup joins before it stores terminal facts.

New reports can add facts.
They cannot change accepted evidence or settled operations.
Duplicate delivery reconciles the same cut.

If the ledger changed, ingestion can return a conflict.
The caller reads current progress and retries the same delivery.
Evidence checks do not hold the lock for the whole plan.

Accepted facts feed `ExperimentResults` and `ExperimentRecords`.
Run and study records keep their existing content checks and fixed versions.
The scientific eligibility rules still apply.

Started work remains visible even without a result.
Execution, capture, cleanup, and scientific outcomes stay separate.
Incomplete capture keeps failed evidence validation visible in run and study records.
Indeterminate work retains its observed evidence without an invented end time or cleanup receipt.
Completed execution with failed cleanup does not release occupied capacity.

## Deliver controls and advance policy

`CancelExperiment` records intent and closes new assignment admission.
It cannot deliver a network message to a remote host.
The application reads `AssignedTrialControl` with the original experiment and canonical assignment digest.
Read that digest from the `AssignmentDigest` field of `bound.Outcome`, including before execution.

It sends that carrier through its trusted transport.
The host passes it as `bound.Advance(ctx, identity, &control)`.
Cancellation is retained locally; a later stale control cannot undo it.
Stop acknowledgement does not establish cessation or permit cleanup to be reported as complete.

`AdvanceTrial` with the original experiment and entry advances only that entry's coordinator policy.
It shares the existing terminal, retry, archive, and replacement rules.
It never dispatches another entry's native phases.

Required reset or compensation is requested through `control.PrepareRetry`.
The worker performs that preparation through the existing supervised lifecycle and returns its original evidence.
Only the coordinator can then authorize a new attempt.
A pending retry keeps its slot.

An indeterminate preparation reports `indeterminate` and keeps its slot.
Failed or cancelled preparation, or success without readiness, reports `cleanup-failed`.
It stops preparation requests and retains occupied capacity.
The outcome carrier represents a pending native phase as `unobserved`.
Cancellation keeps the slot occupied when preparation evidence remains unsettled.

Every carried operation must settle before a retry or replacement can be allocated.
Accepted, running, and indeterminate operations keep the original attempt and occupied capacity, even after execution and cleanup complete.

A `ready` progress result can identify an authorized attempt or a newly allocated replacement entry.
The coordinator uses `AssignTrial` to assign that work.
The original lineage and dispatch order still apply.
Owner generation is fixed at one.
This interface does not reassign an uncertain attempt to a new owner.
Host placement and its release remain downstream responsibilities.

## Supported versions and bounds

The composition publishes `assigned-trial/v1`, `assigned-trial-control/v1`, and `trial-outcome/v1`.
Their schema IDs are `assigned-trial-v1`, `assigned-trial-control-v1`, and `trial-outcome-v1`.
Child plans, snapshots, receipts, evidence, and cleanup carriers keep their existing versions.

Unsupported versions and unknown fields are refused.
Portable conformance checks the carrier shape and its internal joins.
It makes no claim about live permission or native effects.

JSON ingress refuses duplicate members and non-finite numbers.
It also bounds nesting, total size, and collection size.
The existing trial/runtime value limits apply before copying or hashing.
The maximum JSON input is 16 MiB, with stricter aggregate scalar and collection limits.

The normal feature release publishes the API and these artifacts.
Package versions and release notes remain owned by the release workflow.

## Finish

Success means the coordinator retained verified facts for the original run and attempt.
Read `ExperimentResults` and [experiment records](experiment-records.md) before dependent work.
Failed cleanup keeps capacity occupied. Unknown effects require the original owner's reconciliation path.
Do not allocate a new attempt to recover a lost reply.

External transport and native execution remain unverified by these portable examples.
Qualification needs the exact backend release, OpenRAE pairing, installed services, authorized delivery, readback, and cleanup evidence.
Read the [Go runtime API reference](../api/runtime.md)
and [runtime lifetime explanation](https://github.com/OpenRAE/sdl/blob/main/docs/decisions/issue-1629-shared-runtime-design.md).
