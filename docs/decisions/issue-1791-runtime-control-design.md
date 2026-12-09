# Go runtime control-plane design

This design covers issue #1791 on `go-cutover`.
The maintainer approved the additions for recovery, observation, and explicit time control.
The Python implementation supplies the behavior reference.

## Runtime owner

One owner admits mutations for one target and run.
It validates the actor, registered plan, and observed snapshot before it claims an operation.
It makes the running claim authoritative before it calls a backend.
The invocation and supervision paths use the same operation record.

The store commits terminal state, snapshot changes, and actor-bound audit together.
Snapshot-bearing commits compare the revision that the operation observed.
Operation-only commits retain the revision.

| Owner | Boundary |
| --- | --- |
| `runtime/control` | Target composition, plan registration, admission, recovery, execution, publication, and actor-bound reads. |
| `runtime/profile` | Closed profile declarations and store capability facts. |
| `runtime/provider` | Store and lease contracts. The core uses the atomic claim, revision, audit, and terminal commit interfaces. |
| `runtime/execution` | Bounded local calls, supervision, and the worker dispatch boundary. |
| `runtime/experiment` | Existing experiment coordinator and run record owner. The core supplies its host and journal. |
| `contract/admission` and `contract/binding` | Published schema, typed payloads, and semantic validation. |
| `processor/planning` and `backend` | Planner-issued execution artifacts and portable backend interfaces. |

The profile catalog retains ADR-104's guarantees and nonclaims.
P0 uses an ephemeral store.
P1 requires a durable store and a live owner lease before startup recovery.
The store uses `OwnerBinding` to confirm that the lease belongs to the store.
P2 adds host authentication, bounded admission, one service worker, and revision-carrying reads.

The HTTP adapter owns P2 transport admission.
P3 retains the lease, revision, and execution boundaries for a future decision.
The runtime rejects a missing required capability.

The host supplies each component.
The runtime checks those components against the manifest before it starts.
It uses `base/clock.Clock` for wall time and the existing monotonic clock for operational budgets.
Semantic time uses the exact ticks and microsteps of the admitted declaration.

## Consumer API additions

The approved `control.Components` declaration has no input for `backend.RecoveryObserver`.
The Python target accepts this observer as an independent component.
P1 and P2 must use a supported observation to classify interrupted effects at startup.
`NewTargetWithOptions` accepts the existing `backend.RecoveryObserver` interface.

The Python target also accepts an independent observation runtime.
It owns selector production, description, redaction, integrity, and evidence verification.
`TargetOptions.Observation` installs that owner.
`ObservationReader` supplies actor-bound readback for committed observation results.
The evidence resolver validates provider operation outcomes.

The runtime checks each selector against the manifest and the installed provider before it runs the plan.
If the plan changes state and requires collection, it must also support compensation.
Only protected values selected for retention enter the terminal transaction.
The metadata readback has no retained values.

The backend `TimeRuntime` port supplies time operations to the core.
The approved control package has no caller entry for explicit time control and readback.
`TimeControl` accepts a `TimeRequest` with bounded arguments for each supported time intent.
The core validates the result against the admitted declaration and committed snapshot.

The provider owns the sealed operation record.
`NewOperationRecord` seals the invocation and checkpoint facts that determine recovery.
`OperationData` returns an independent copy of those facts.
`AdmitStepResult` checks a response against the trusted workflow step dispatch.

Keep the existing public signatures and published wire payloads.
The new entries use the same target admission, operation authority, and snapshot publication as existing calls.
The plane returned by `New` implements `TimeControl` and `ObservationReader`.
Callers can use a type assertion to reach either interface.

## Data flow and trust boundaries

```mermaid
flowchart LR
    Caller[Embedder or served caller]
    Planner[Planner]
    subgraph Host[Trusted runtime host]
        Auth[Identity and operation authority]
        Core[Runtime owner]
        Commit[Result admission and publication]
        Recovery[Startup recovery]
    end
    subgraph Storage[Scoped provider boundary]
        Lease[Owner lease]
        Store[(Authoritative operation and snapshot store)]
    end
    Backend[Installed backend]
    Caller -->|identity and request| Auth
    Auth -->|actor scope and authorized request| Core
    Planner -->|registered execution plan| Core
    Lease -->|ownership assertion| Core
    Core -->|claim and predecessor revision| Store
    Core -->|admitted effect and bounded invocation| Backend
    Backend -->|result and evidence| Commit
    Commit -->|terminal record snapshot and audit| Store
    Store -->|interrupted records and snapshot| Recovery
    Recovery -->|scoped observation request| Backend
    Recovery -->|classified outcome| Commit
    Store -->|revision and committed state| Core
    Core -->|authorized receipt and readback| Caller
```

## Operation and recovery boundaries

```mermaid
flowchart TD
    Submit[Authorize and bind request] --> Claim{Atomic claim}
    Claim -->|matching retry| Receipt[Return retained receipt]
    Claim -->|new claim| Running[Record running before effect]
    Claim -->|conflict| Reject[Return scoped refusal]
    Running --> Invoke[Invoke admitted backend]
    Invoke --> Validate[Validate result and evidence]
    Validate --> Terminal[Commit terminal record and audit]
    Running -->|process loss| Observe[Observe interrupted effect]
    Observe -->|proved absent or applied| Validate
    Observe -->|uncertain| Quarantine[Commit indeterminate outcome]
```

Startup reconciles unresolved operations before the core admits new work.
Recovery checks the effect without running it again.
The observer can prove that no effect occurred. It can also supply a result for the runtime to check.
If the check fails, the runtime keeps the operation indeterminate and blocks new effects.

An interrupted mixed stage stays indeterminate until its own reconciliation establishes the result.
If startup cannot verify a recovery commit, only the same run and ledger can reopen the target.

A startup callback that remains active after its deadline keeps the target reserved.
The runtime checks the ledger identity before it permits the same run to reopen after all callbacks return.

If a commit might have failed, the runtime reads the record, revision, and audit from the store.
If these records disagree, the runtime requires a restart before a new effect can run.

`control.Readiness` reads lifecycle, lease, and recovery state from one owner cut.
It reports only a status and a list of fixed reason codes.
An indeterminate operation without a verified resolution prevents a ready result.
An unreadable ledger also prevents a ready result.
`control.Liveness` reports that the probe can respond.

The probe uses one deadline to acquire the owner cut, confirm the lease, and read the ledger.
If the runtime cannot confirm the lease, the probe reports that reason before it reads the ledger.

Caller admission checks the lease within the store call budget.
Store and effect calls check the lease again inside their supervised callbacks.

## Invocation supervision

An authorized operator can supervise operations in the same target and run.
The operator needs any participant control scopes on the original claim.
Each control binds the exact invocation, request digest, actor, and budget.
The store appends the control intent and audit before delivery.
Identical retries return the retained control without renewing its budget.
A changed request under the same control identifier fails.

The wall clock checks the submitted start time.
A monotonic deadline bounds delivery after admission.
For local provider delivery, the store records consumption before the callback.
The core checks the response against the invocation and control contracts before appending it.
Readback requires the same authority as the control.

Provider execution binds the plan to an owner-local keyed commitment.
The admission response must bind the exact request and declared capabilities.
The runtime checks the provider again after claiming the accepted operation.
An atomic transition consumes dispatch permission before the start callback.

The runtime needs the store's acknowledgement of this transition before it can grant dispatch.
If the acknowledgement is lost, the runtime stops admission and requires a reopen.
The retained claim then goes through startup recovery.
After the claim, the runtime checks owner authority again before a local effect or a worker grant.
The runtime uses one execution budget for admission, dispatch, observation, and evidence.
Each ledger commit and its readback share one commit deadline.

Unknown effects retain the reservation.
An independently checked result and effect commitment can release it.

The runtime binds the required operation guarantees to its run ledger.
A reopen must use the same guarantees.
A run program binds the exact plan and actor before a phase starts.
The ledger distinguishes a phase start from its terminal result.

Run startup binds each participant's compiled assertion addresses.
It starts a participant only when every bound assertion has an admitted true result.
The result must match the committed assertion and proposition entries.
Missing or false truth keeps that participant waiting while other participants can start.
A retry reads the original start receipt before it checks new evidence.

The program record retains the compiled starting assertions for each gated participant.
Direct episode initialization also checks this record.
A new initialization needs a durable start phase and current true evidence.
Run-program publication and episode claims share the mutation lock.
The claim uses the revision that supplied the assertion results.

The runtime validates backend truth results before it publishes a snapshot.
Each result key must match its assertion address.
The assertion must name the same proposition and polarity.
The proposition entry must use the evaluation basis in the truth result.
Evaluation, recovery, and provider readback use the same checks.

The submitted plan grants authority over listed resource transitions.
Each backend role can change only its own snapshot fields.
The runtime checks each changed resource, result, and history against the plan.
Only the runtime publishes its own metadata and provenance.

The runtime checks credential bindings in a backend result against the submitted account operation.
It keeps only the registered material-presence fields in the snapshot.
The runtime rejects a stored snapshot that contains unprojected credential material before returning it to a caller.

The realization evaluator checks a provisioning result against the plan and the independently selected apparatus.
Provisioning binds each temporary observation to the retained operation before using it as evidence.
The runtime projects the accepted values and keeps the provenance rows for live resources.
It removes temporary observations before snapshot publication.

Materialization reporting uses the plan's bound source and the installed manifest.
The runtime supplies the retained operation identity and exact predecessor.
The existing materialization admission owner validates the returned bytes.
The installed `MaterializationArchivePublisher` writes and reads those bytes.
The runtime publishes the archive reference after it verifies protected readback.

For descendant reporting, the runtime binds an inventory attempt to the operation.
The shared admission owner reads the report from the admitted materialized source.
It projects only descendants covered by the report and its predecessor.
The runtime commits the projected entries, provenance, and archive reference together.

Before inventory collection, the runtime checks that the snapshot has an accepted inventory for the same run, target, and source.
The collector returns the exact predecessor snapshot with a separate report.
An invalid refresh report leaves the operation indeterminate and the snapshot unchanged.

An augmentation needs a prospective report from the selected backend before a mutation runs.
The native SDL owner admits the proposed common content.
The installed `AugmentationContentCompiler` supplies its independent projection.
The runtime checks the report against the plan and composes it with protected prior content.
The final materialization must match the composed content before the runtime publishes it.

Before the first phase of a run, the runtime checks each selected backend's prospective effects.
The same check rejects conflicting effects across phases.
The private run record stores a digest of each admitted report's content and effects.
Each phase checks that digest again before dispatch.
An observation provider or time initializer can declare only an empty effect list because these calls have no materialization report.

Mixed-control planning requires the exact native model installed in the runtime.
Controlled participant delivery also requires the crossing and live-cut owners.
An admitted planner artifact cannot substitute another model or control owner at registration.
Participant control installation binds each selected instance to its declared protocol.
Version two binds every slot policy, its allowed state predecessor, and the exact selection and evaluation schema digests.
Readback verifies the version two commit receipt against the retained operation identifier and its admission context.

An inject claim binds a registered orchestration plan and the current snapshot revision.
The core checks the occurrence and revalidates it before consuming dispatch permission.
The inject result uses the operation-only terminal transaction.
It retains an admitted artifact manifest with bounded public or internal bytes.
Readback verifies the actor and returns an independent copy.

Post-effect capture has a separate outcome.
Capture failure keeps the verified world result and records no observation.

Participant episode transitions bind the actor, participant, revision, and history heads before dispatch.
The result can update only the installed participant's episode state and history.
The participant transition commit publishes those changes with the terminal operation and audit.

Run advancement claims an actor-bound program and uses a deterministic key for each phase.
Before a run can claim its first phase, the runtime checks the execution policy of every phase.
The local and provider paths both limit execution to the smallest admitted apparatus allowance.

A restarted owner recovers the phase result from its operation record.
A started phase without an operation can claim its first dispatch.
A retained indeterminate operation blocks a second dispatch.
Sequence delivery binds the same program to a worker, queue, and budget.
The worker needs separate runtime authorization and the restored plan.

The experiment coordinator owns the validation and identity of its decisions.
The provider uses the coordinator's decoder for those records.
The control plane passes the coordinator's decisions through the atomic store claim and read interfaces.

The target owner can mount a separate ledger for a run.
The root ledger binds the run scope to the store identity.
Every mounted run shares the same target reservation.
The runtime restores all recorded run mounts before admitting a new effect.
Retirement requires an empty resource snapshot and settled operation records.

Each trial callback uses its run ledger and a key derived from the attempt and phase.
The operation record retains the bounded phase observation in the same transaction as the snapshot.
Recovery reads that observation before it considers another callback.

Participant egress checks the live episode, projected subject, crossing policy, and any required flow decision.
The terminal commit appends the crossing history and retains the governed content for an identical retry.
The runtime releases the content after it confirms the commit.

Startup requires a crossing policy resolver if the retained snapshot has crossing history.
The runtime checks the retained crossing records against the resolver's known subjects, policies, evidence, and authority.
An interrupted mixed operation binds the validated prefix to its recorded decision and result heads.
The resolver receives that prefix with the remaining history withheld until reconciliation.
Startup refuses a saved opacity enforcement binding until the runtime can verify its exact profile.
New crossings also require that proof when the resolver declares active opacity support.

An inject delivery binds the authenticated audience to the compiled delivery specification.
The operation must reference the same instantiated SDL and the scheduled inject in the exact compiled event, script, and story.
The runtime uses the public SDL digest and the compiled time declaration to check the operation and its delivery window.
The live snapshot supplies the episode, clock positions, and crossing history heads.

A reusable control policy is admitted when the runtime creates an episode.
The lifecycle commit retains the exact compiled policy and the initial authority evidence with the new episode.
Later commands check the installed policy against that record and resolve current authority at the snapshot revision.
The terminal commit appends the control history and any required ingress decisions in one transaction.
The atomic claim lets a matching retry read the committed receipt after that transaction changes the snapshot.

A cancellation record retains the target operation identity and invocation binding when the attempt history identifies one owner.
Dispatch uses the original control actor and the retained control identifier.
Status requires a committed prevention witness or settled backend evidence before it reports a cancellation effect.

Provisioning preparation reads the pinned predecessor and the registered plan.
The planner checks the proposed operations against the authority of the original plan.
The runtime validates the selected plan before apply and checks its delivered snapshot before publication.

A workflow root binds the authorized plan before any step runs.
Each step claim retains the dispatch and predecessor revision.
The runtime checks the response against the retained dispatch before it writes the step result and history.
A step with an uncertain effect stops the workflow and preserves earlier checkpoints.

The workflow store records dispatch permission immediately before a backend call.
The runtime needs the store's acknowledgement before it uses that permission.
A checkpoint with an unconsumed permission proves that the backend call did not start.
Startup keeps an uncertain dispatch reserved for reconciliation.
A checkpoint without a dispatch marker uses the same conservative recovery.

Successful checkpoints retain the workflow cursors and their completed step evidence.
The runtime can restore that state when the original actor submits the same plan and retry key.
Restore requires the exact program digest and current snapshot revision.
The runtime reuses the retained dispatch when its permission was unconsumed.
It does not repeat completed steps.

Scripted decision and switch steps select edges from committed step state and evaluation results.
The runtime commits the exact observation digests to the dispatch and requires the response to return them.
Missing observations stop the workflow before dispatch.
A switch selects the first true case in compiled order.

Parallel steps retain one cursor for each branch.
The runtime reuses completed step results when two cursors reach the same step.
Each join checks that the cursor belongs to its barrier.
The runtime advances the parent only after all branches arrive.
An unhandled branch failure discards the remaining branches and follows the parent's failure edge.

The runtime reads the injected clock after each step.
It commits an expired workflow as timed out before any successor dispatch.

The dispatch carries the effective policy for its step.
The runtime uses the workflow policy when the step has no override.
The workflow's native execution allowance covers the whole invocation.
It does not renew at a successor step or after reopening the run.

The runtime checks each attempt against its dispatch before it records provenance.
An objective or scaffolded step needs provenance for every attempt.
For success, its references must resolve to current, admitted assertion results for that objective.
The selected true assertions must meet the objective's authored threshold.
The attempt can cite only evidence from those results.

The supervised provider receives the bound workflow step in its operation request.
The root operation owns each child claim.
The host's `WorkflowStepEvidenceResolver` returns the typed response artifact.
The runtime verifies the artifact digest and the exact dispatch before it advances.
A proved absent child effect stops the workflow with the child's terminal state.
Uncertain effects keep the root and child reserved.

Each call gets a child invocation bound to the root operation, parent invocation, and call step.
The runtime starts eligible root workflows and starts callees through their call steps.
The parent waits for the child result before it can advance.
A child start or return commits the affected histories and result rows together.
Calls to the same workflow keep separate invocation histories.

Automatic compensation visits successful steps in reverse completion order.
Each compensation workflow has its own invocation.
The runtime commits each compensation result before it marks the parent's compensation complete.
The declared failure policy determines whether the runtime tries earlier steps after a compensation failure.

`WorkflowCancellationCommand` binds the workflow address to the published cancellation request.
The runtime checks the caller and looks up the invocation in the run ledger.
The runtime can record cancellation while an admitted step is in flight.
One commit stores the cancellation receipt, state, and history.
The workflow driver waits for the active call to return before it can compensate.
It keeps the effect indeterminate if the return does not establish the outcome.

Before each effect, the runtime rechecks the predecessor after it records the dispatch claim.
If cancellation changed the predecessor, the runtime cancels the unused claim.
After that commit, the runtime prevents a new step for that invocation.

A retry returns the same receipt, even when the first cancellation advanced the revision.
The atomic claim applies predecessor and admission checks to new cancellations.
A completed workflow needs no new history.

`GovernedParticipantActionCommand` binds an admitted action to detached crossing evidence.
The runtime checks the live episode, actor, audience, and subject.
It stores the crossing decision and prior history heads before the backend runs.
It checks the backend result against the admitted action and live snapshot.
A retry of the same request reads the stored operation without a new backend call.

Execution control checks the declared action and the service generation before it calls the backend.
The result must show the requested lifecycle, readiness, and generation.
The service must supply fresh transition evidence.
The runtime checks that the result changes only the service and the schedulers it owns.

Operation delivery binds the worker and deployment generation to the retained invocation.
The worker can claim dispatch only while the original plan and monotonic budget are live.
The store consumes each invocation or control grant before it returns general backend authority.
The runtime admits worker responses against the same retained transcript and predecessor.

| Threat | Control at the boundary | Verification |
| --- | --- | --- |
| Cross-actor or cross-run access | Exact actor and scope checks precede claims and result disclosure. The store pins the target and run. | Actor, scope, and wrong-target retry and read tests. |
| Duplicate or conflicting effects | Atomic claim and exact retry binding precede backend calls. The store checks the expected revision and current history heads. | Concurrent claims, stale revision, stale head, and replay tests. |
| Data or credential disclosure | Persist the value-free commitment. Keep exact sensitive retry proof in process. Bound audit details to approved keys. | Sensitive retry, audit, invalid identity, and leaking failure tests. |
| Invalid backend result | Bound and validate native input against the original request, predecessor, and admitted semantic context. | Oversize, false evidence, mismatched result, and corrupt state tests. |
| Unbounded work or callback re-entry | Separate effect, control, and store capacity. Hold a physical slot while a timed-out callback still runs. | Saturation, deadline, cancellation, and shutdown tests. |
| False effect absence | Use the selected recovery observer and a bounded observation call. Quarantine uncertain outcomes. | Crash and restart cases for absent, applied, and unknown effects. |

P1 and P2 depend on the store for crash atomicity and lease ownership.
The core depends on the backend for truthful observation and on the host for authenticated identity.
CI exercises the store and transport boundaries in their owning deliveries.
Issue #1791 uses core contract tests for these boundaries.
Issue #1792 tests process loss and reopen with the production store.
Issue #1797 tests authenticated HTTP behavior and served golden traces.

## Architecture and verification

ADR-090 and ADR-091 govern shared time and readback.
ADR-104 governs profiles, mutation authority, and recovery.
ADR-124 governs typed APIs, imports, and the pre-code architecture check.
Use the existing architecture and policy checks for changes to the model and Go packages.
The [preflight](issue-1791-runtime-control-plane-preflight.md) lists the related controls and Python sources.

Every retained limit, security check, and refusal needs a targeted Go case.
Tests also cover Python defect cases and compare emitted contracts with the golden corpus.
Use actual Go runtime operations and bound test collaborators for comparison.
The source corpus supplies the expected output.

See [Go context](https://pkg.go.dev/context) for callback deadlines and cancellation.
See [Go transaction documentation](https://go.dev/doc/database/execute-transactions) for the atomic store boundary.
See [Scheduler Agent Supervisor](https://learn.microsoft.com/en-us/azure/architecture/patterns/scheduler-agent-supervisor) for recovery through a durable progress record.
See [Making retries safe with idempotent APIs](https://aws.amazon.com/builders-library/making-retries-safe-with-idempotent-APIs/) for scoped retry tokens and matching intent.

## Typed API commitments

The runtime interfaces name their parameters. The parameter types and order stay the same.
Private ledger records use explicit JSON tags for their existing field names.
The worker authority uses `Request` for reads and `ClaimControl` for control grant consumption.
These names replace the planned getter names before the Go API ships.

<!-- go-api implementations/go/runtime/profile 31e42382e1e75e090c609ff08d8042c5fb75849f0a6429bcd5b515d171147d01 -->

<!-- go-api implementations/go/runtime/execution 8189520937f719c7ef0e1a94953467895ece400d0fb4163aeb8f7a9b04ffb610 -->

<!-- go-api implementations/go/runtime/provider e83a27e204bcf15f86475c51e9c2e136a862429b26c395ac578028f5ffcc859a -->

<!-- go-api implementations/go/runtime/result 64e252a13d8954c0c87f826df409c106e8575c515bae6e1e9e5f5b47910ee8f8 -->

<!-- go-api implementations/go/runtime/control eff64df55eace5d204ed41ad965ff7eeb18c96072880770ab5c3a1cad1846222 -->
