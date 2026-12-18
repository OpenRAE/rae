# Go guides and assigned trials

Issue #1803 prepares Go use and contributor guides for the #1804 launch.
Issue #1894 imports the completed runtime into its repository.
The staged source copy remains here until #1804 removes it after pair qualification.
The user approved work on missing assigned-trial behavior on 18 December 2026.

## Documentation ownership

Reuse the [preflight](issue-1803-go-documentation-preflight.md), the #2082 site build, and the pinned documentation skill.
Public guides use the Go libraries, the composed `raes` command, the `raes-mcp` process, and the embedded HTTP handler.
Repository instructions give Go setup and targeted checks.
They name the active Python gate.
Issue #1804 replaces it with the prepared Go gate.

Keep public page addresses, useful fragments, assets, search, and the existing host.
Replace the Python API guide with a migration landing page at its existing address.
Keep historical evidence and normative specifications unchanged.
The prepared instructions record their tested source revision.
The #1897 rehearsal checks the final SDL and runtime releases before launch.
Thus #1803 precedes #1894 and #1897.

## Existing owners and interfaces

The public `runtime/experiment` package owns coordinator assignment and accepted remote facts.
The public `runtime/control` package binds an assignment to an installed execution host.
Both move with the runtime.
No SDL library gains a runtime dependency.

Extend the existing experiment coordinator with `Assign`, `Ingest`, `AssignmentControl`, and `AdvanceSelected`.
Add `AtomicJournal.ClaimBatch` to compare the stored cut and write the batch at once.
Add `OutcomeVerifier.VerifyOutcome` to require an installed reader of original native evidence.
Extend experiment options with `TargetScope` and `OutcomeVerifier`.

Add `BindAssigned` and a sealed `AssignedTrial` interface for worker state, outcome readback, request reads, and trial execution.
The worker reuses the existing phase engine and admitted realization.
It admits no second experiment or replacement policy owner.

Extend the control-plane public API with `AssignTrial`, `IngestTrialOutcome`, `AssignedTrialControl`, `AdvanceTrial`, and `BindAssignedTrial`.
Add an optional `TrialOutcomeVerifier` to `ExperimentRequest`.
Expose `ExperimentRecords` as a thin control-plane call to the existing coordinator record producer.
Assigned starts and accepted outcomes feed the original run counts through this public API.

Use a typed `AssignedTrialRequest` for the worker assignment, original inputs, services, and run-store factory.
Use the existing store batch call to check and append one cut.
Control imports `runtime/store` only for that existing operation.
Reuse the existing callbacks, clocks, budgets, faults, checks, and journal.

## Data flows and protection boundaries

```mermaid
flowchart LR
    Inputs[Original admitted trial inputs] --> Coordinator[Coordinator and assignment policy]
    Coordinator -->|Atomic attempt and assignment| Journal[(Coordinator ledger)]
    Coordinator -->|Portable assignment| Transport[Host-approved transport]
    Transport -->|Assignment and authenticated owner| Worker[Worker binding and existing trial engine]
    Worker -->|Original operations and observations| WorkerStore[(Worker ledger)]
    Worker -->|Portable outcome| Transport
    Transport -->|Candidate outcome| Verifier[Installed original-evidence reader]
    WorkerStore -->|Authorized native readback| Verifier
    Verifier -->|Verified original facts| Coordinator
    Coordinator -->|Accepted facts and terminal decision| Journal
    Journal --> Records[Existing run and study record producer]
```

The transport and payload are outside the trusted owner boundary.
An assignment ID and a matching digest grant no right to execute.
The host authenticates the worker and supplies its target, services, stores, and credentials.
No new transport, listener, secret channel, or publication destination is introduced.

## Invariants and failures

Assignments keep the canonical entry order and admitted parallelism.
They keep the original run IDs, attempt IDs, deadlines, and processor commitments.
Redelivery returns the stored assignment with its original budget.
A changed owner, grant, input, target, or commitment is refused before effects.
Unknown work and failed cleanup retain capacity.
The coordinator never executes an assigned entry locally.

Worker progress uses the existing bounded phase engine and run reservation.
Cancellation is retained; a later stale control cannot remove it.
Cancellation acknowledgement does not establish cessation or cleanup.
Retry preparation needs the original retry policy and verified reusable resources.
Only the coordinator allocates retries or replacement entries.

Every carried operation must settle before either allocation.
Accepted, running, and indeterminate operations keep the original attempt and occupied capacity.
Pending preparation reports pending.
Uncertain preparation reports indeterminate.

Failed or cancelled preparation reports cleanup-failed.
So does success without readiness.
These results stop preparation requests and keep the slot occupied.
Cancellation keeps the slot occupied when preparation evidence remains unsettled.

Outcome admission reuses the published handoff contracts and runtime value bounds.
It checks exact assignment, run, actor, target, observation times, configuration, cleanup, and operation joins.
The installed evidence reader must verify original observations before they enter the coordinator ledger.
An extension cannot remove or change accepted facts or settled operations.
Atomic journal comparison prevents acceptance against a stale state cut.
Errors retain existing value-free fault categories; callbacks retain bounded capacity and safe failure handling.

Worker exports join each phase key to a stored original attempt.
This retains pending and failed operations that have no observation yet.
The record's actor, target, run, attempt, and phase must agree.

The shared schema owner supplies carrier defaults.
Carried plans and observations keep their original representation.
Pending native phases use the published unobserved phase state until settlement or an indeterminate result.

General coordinator progress keeps assigned replacement entries remote.
It can allocate coordinator policy without dispatching worker phases.
A local start checks admitted capacity and the parallelism floor first.

## Verification

Use targeted native tests for assignment order, capacity, replay, owner checks, input substitution, evidence refusal, partial outcomes, and durable recovery.
Exercise worker execution and outcome ingestion through public control-plane APIs.
Check cancellation, retry, replacement, run accounting, and cleanup independently.
Use the Python assigned-trial tests as behavior references.
Keep Python product code unchanged.

Transfer executable documentation coverage to native test owners and preserve negative cases.
Run the CLI, tutorial, and scenario-plan examples in the runtime-owned `cmd/raes` tests.
Use the composed command in process, with isolated working directories and the original source blocks.

Keep the Python source-policy and diagnostic cross-checks until cutover.
The entry-point tests use the existing YAML library to merge the guide's raw steps before native admission.
They do not build or launch Go from a Python test.
The retained documentation lane runs the native example tests directly.
The full runtime coverage job has a 40-minute budget; each package keeps its 20-minute test deadline.

Run the existing architecture design check before implementation.
Run exact package cases locally; full, race, integration, fuzz, mutation, and coverage gates remain in CI.

Review rendered instructions, source claims, links, fragments, Vale findings, and STE meaning separately.
The existing native source and output guards remain enabled.
No new ADR, schema, policy gate, architecture framework, or documentation framework is needed.

<!-- go-api implementations/go/runtime/experiment 499d121b5522fbf63ad1d8bbc12327c737bfb9ca7b56346c2ed208dde6858ab9 -->
<!-- go-api implementations/go/runtime/control 1225106b9e684f655b48eaa03927ba97d5cd6c267586213e36dbf09dee918949 -->
