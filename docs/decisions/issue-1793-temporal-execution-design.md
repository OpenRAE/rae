# Temporal delivery for the Go runtime

[Issue #1793](https://github.com/OpenRAE/rae/issues/1793) ports the Temporal delivery boundary.
ADR-104 owns runtime authority. ADR-106 governs dependencies. ADR-123 and ADR-124 govern Go implementation and architecture.

## Ownership

The `runtime/temporal` package implements `execution.Dispatcher`.
`Dial` connects the SDK client to the endpoint and namespace that the host selects.
The host supplies verified TLS and an optional authorization header provider.
Cleartext without credentials is confined to a numeric loopback address.
The host owns the client lifetime. Each adapter and worker owns its own shutdown.

`NewWorker` starts the workflow, effect, and control workers.
`NewRuntimeWorker` starts the state activity worker with the same namespace and queue configuration.
The dispatcher and state worker require a state queue that differs from the workflow, effect, and control queues.
The runtime owner checks that queue against its configured dispatcher before it commits a sequence binding.
The effect and control queues use the Python limit of 128 Unicode characters. The retained operation record uses the same limit.

The worker uses the existing `execution.WorkerAuthority` and `backend.OperationProvider` interfaces.
The workflow queue uses deterministic code. The other queues use bounded activities.

The `runtime/control` package retains authorization, claim consumption, and state publication.
Its `BindSequence` method commits the run plan digest or the admitted experiment decision digest before delivery.
Its `AdvanceSequence` method checks the worker, ledger identity, and exact reference before calling the native owner.
The caller restores the admitted plan or experiment and binds the same reference after owner restart.
A separate state worker can obtain authority for a bound sequence.
Operation grants still require the configured operation worker.

An existing Go host must grant the sequence actions before it enables sequence delivery.
Its existing dispatch and state APIs can continue to use local execution without those grants.

The private `internal/runtime/delivery` package shares the operation request projection and the run or experiment wire reference.
The `runtime/provider` package retains the existing durable decision format.

`store.ClaimRuntimeDecisions` appends 1 to 64 decisions in one ledger transaction.
It accepts exact replay before checking the expected set. Changed content and a stale set prevent writes.

The host must use a store with batch support before it enables batch-dependent work.
`ClaimRuntimeDecisions` rejects an unsupported store before it writes a decision. Single-claim callers can continue to use the existing store interface.
The runtime extraction in #1894 moves these runtime-owned files and their tests.

## Temporal contract

| Workflow | Query | Activity and task queue |
| --- | --- | --- |
| `raes.operation` | `operation_reference` | `raes.invoke` on `raes.effects`. `raes.observe` and `raes.indeterminate` on `raes.control`. |
| `raes.supervision` | `control_reference` | `raes.control` on `raes.control`. |
| `raes.run` | `runtime_reference` | `raes.runtime.advance` on the bound state queue. |
| `raes.experiment` | `runtime_reference` | `raes.runtime.advance` on the bound state queue. |

The default workflow queue is `raes.operations`. The default namespace is `default`.
The SDK JSON converter carries the Python field names and integer millisecond budgets.

An operation ID hashes the defaulted request binding and request digest.
A control ID hashes the supervision payload. A sequence ID hashes its reference.
The experiment sequence digest commits to the canonical JSON of the retained experiment decision.

Supervision and sequence workflows verify their execution IDs before scheduling activities.
Operation activities use the retained request to verify the execution ID before requesting a grant, calling the backend, or settling an operation.
Duplicate starts query the retained reference and accept an exact match.
Workflow starts and activities allow one attempt.

An operation invokes once and observes while the state and execution budget permit.
An ambiguous operation asks the control authority to settle the retained claim.
A supervision workflow can deliver after the operation workflow ends.
The runtime owner settles an unused claim as cancelled and a consumed claim as indeterminate when the effect is uncertain.

A sequence continues as new after 128 activity deliveries and carries the same reference.
The sequence waits after pending, indeterminate, or unavailable results.

## Data flow and trust boundaries

```text
 Operator -- scoped request --> Runtime owner -- reference --> Temporal service
                                    ^   |                    |   workflow history
                                    |   +-- atomic write --> Ledger
                                    |                        |
                      grant request |                        | reference on task queue
                      status or     |                        v
                      progress      +-------------------- Activity worker
                                                               |
                                                granted request |
                                                               v
                                                         Backend provider
```

The Temporal service stores references, state labels, and fixed failure messages.
The ledger stores the admitted request, authority decisions, and committed state.
The operator and worker cross separate authorization boundaries at the runtime owner.
The backend receives a request or control only after the owner grants that call.

| Threat | Control | Verification |
| --- | --- | --- |
| Foreign worker, reference, or ledger | Validate payload shape and limits. Match worker identity and retained authority before a claim. | Invalid, foreign, and changed-reference tests. |
| Duplicate delivery or lost acknowledgement | Reuse the workflow ID. Check the duplicate reference. Consume one-use effect and control grants. | Duplicate-start, lost-reply, and ledger transaction tests. |
| Slow provider or exhausted budget | Separate effect, control, and state capacity. Bound calls and retain the slot until the callback exits. | Timeout, capacity, and expired-grant tests. |
| Provider data in Temporal history | Use opaque references and fixed failures. Validate response binding before publication. | Payload and foreign-failure tests. |
| Divergent workflow on replay | Use SDK time, activities, sleep, and continue-as-new. | Replay histories from the locked Temporal server. |

The deployment owner selects and protects the Temporal endpoint and namespace.
References expose operational identifiers and commitments to that service.
The runtime owner controls all state changes. Temporal access alone grants no backend authority.
The deployment owner limits Temporal starts and queries to the RAES service principals that own that namespace.
Tenants and operators use the runtime owner interface and have no direct access to other executions in Temporal.

The host supplies the owner authorization provider.
The owner authorizes `worker_authority`, `bind_sequence`, `advance_sequence`, and `operation_supervision` on the existing runtime boundary.
The worker must also match the backend scope and its retained run or operation binding.
These checks use the existing authorization provider. This port adds no Cedar policy or direct Temporal access for a tenant.

The host must deny `bind_sequence` and `operation_supervision` to an identity without the corresponding permission for the target.
The owner also rejects a run or experiment outside that identity's admitted scope.
The host implements decisions for the new sequence actions through the existing `Authority.Authorize` interface.
The sequence worker must have the backend scope and match the retained worker, target, run or experiment, and ledger.
The host can deny `advance_sequence` for a matching worker. The owner checks that permission before it advances the retained run or experiment.

For `worker_authority`, the policy resource is the runtime owner's target reference.
The host must deny the action if the identity lacks that permission on the target.
The owner also denies any identity that lacks the backend scope or the configured operation or sequence binding.

RAE requires a host authorization provider at startup.
The host chooses the policy engine. This Go port has no installed Cedar engine or Cedar policy.
The existing interface is sufficient because the sequence actions only need a host decision about the actor, action, and target.
The owner checks the retained scope and ledger after that decision.

An existing host that has no permit for the new action must deny it. A host that uses Cedar makes this mapping in its own policy.

## State and recovery rules

An accepted operation can enter running only when the owner commits its one-use grant.
Cancellation or expiry can settle an unused accepted claim as cancelled.
Expiry can settle a consumed running claim as indeterminate when the owner cannot establish the effect.
The owner serializes these transitions against provider publication with the retained record revision.

A provider completion that commits first retains its terminal state.
If settlement commits first, a late ordinary completion cannot replace it.
An authorized supervision response can add audit or reconciliation evidence against the retained invocation.

A cancellation intent for a running operation uses the supervision path and does not settle the claim by itself.
The runtime owner commits the outcome on its existing record revision.
Run and experiment activities call the native owners, which decide the next state from the retained decisions.
A replacement worker must use the same bound sequence and resumes from those decisions.

Run advancement returns a retained non-success phase without advancing the next phase.
Experiment cancellation records the intent and asks the host to cancel active attempts.
The coordinator retains completed attempts and processes remaining cancellation on later advancement.
When an advance reads the cancellation decision, it does not start a new attempt or retry a terminal attempt.

The experiment coordinator serializes advances and claims a deterministic decision ID for each attempt.
Cancellation can commit while an advance is processing an earlier ledger read.
An advance can record that attempt and enter its normal execution path before it observes cancellation.
An advance that observes cancellation processes the retained attempt through cancellation and cleanup. It does not start another attempt.
The coordinator returns `cancelled` when its advance observes cancellation and finds no active slot that still needs progress.

A retained terminal decision stays attached to its attempt after cancellation. A later advance that sees cancellation skips retry.
An advance started before cancellation can record the next ordinal. The journal rejects changed content at an existing decision ID.

The run owner serializes advances and uses a stable operation key for each phase.
Redelivery reads the same operation receipt and status. An accepted or running operation leaves the phase pending.
A committed cancellation or other non-success result prevents advancement when the owner records it as the terminal phase decision.
Only a committed succeeded phase permits the next phase.

An expired grant, a changed owner generation, or an ambiguous grant response cannot authorize another backend call.
Grant time includes validation and admission to the backend executor.
The binding comparison applies contract defaults before it checks the commitment.

## Verification and supply chain

The product module pins `go.temporal.io/sdk` v1.52.0 and its API module in `go.mod` and `go.sum`.
The architecture allows SDK imports at the Temporal boundary.
The [Go dependency admission design](issue-1773-go-toolchain-admission-design.md) governs direct and transitive modules through those files.
CI checks the module inventory, runs `go mod verify`, and scans the locked modules.

The runtime-supervision CI job uses its existing verified Temporal CLI and its disposable ledger.
The tests compare Python wire values, replay all workflow types, and check committed ledger state.
The operation and sequence Temporal sources and their adapter and worker fixtures match the v12.0.0 source at the branch base.
On the locked Temporal server, each Python workflow returned the matching wire fixture through its query and used the matching activity name and queue.
The supervision test reads the ledger before and after the control activity and checks for one committed control decision.
It also checks that repeated delivery preserves that decision.

The HTTP worker routes belong to the HTTP composition port in #1797.
The Go port preserves the published contracts. The cutover assumes no in-flight Python Temporal histories.

### Operation query acceptance proof

Ground Control selects one critical behavior for the independent proof.
Start `raes.operation` on `raes.operations` with the request reference from the Python fixture.
Keep the provider fixture waiting while the Go workflow runs.
Query the execution with `operation_reference`.
Compare every field name, type, and value in the reply with the Python fixture.
That exact reply is the observable effect of this proof.

The test uses the local SDK client for both start and query in the disposable loopback namespace.
A deployment uses its authorized RAES service principal for these two operations.

The expected reply is the `starts[0].payload` value in the [Python wire fixture](../../implementations/go/runtime/temporal/testdata/python-wire-vectors.json).
The fixture uses the Python workflow, delivery, and backend operation test sources at the branch base.
Those source files match release [v12.0.0](https://github.com/OpenRAE/rae/releases/tag/v12.0.0), commit `a60375efead19f927a23450db669205beca8e0d8`.
The released workflow stores the validated reference in JSON form before the first activity.
Its query returns that stored object. The Python dispatcher uses the same JSON form for the fixture's start payload.

The focused witness is `TestTemporalReplay/raes.operation`.
It uses the verified Temporal CLI in the `runtime-supervision` lane.
With that server listening on loopback port 7233, run this case from the repository root.

```bash
RAES_TEST_TEMPORAL_ADDRESS=127.0.0.1:7233 go -C implementations/go test ./runtime/temporal -run '^TestTemporalReplay$/^raes\.operation$' -count=1 -v
```

### Supervision transaction

Use the Go dispatcher and workers with the locked Temporal server and a disposable PostgreSQL ledger.
First admit and consume one operation grant. Use a provider fixture that records control calls.
Admit one supervisor cancellation intent, then start `raes.supervision` with the bound reference and `control_id`.
That start is the delivery request. Read the operation record and audit before and after the activity.

The ledger must add one delivered control claim and its matching response.
The recorded provider action and response must match the Python cancellation fixture.
Repeat the start with the same payload as if its reply was lost.
The retained workflow reference, delivered control, response, and audit must stay the same.
The provider must still report one control call.

### Runtime and port coverage

The issue's complete acceptance criteria govern these verification cases.
The operation delivery test also releases the provider and observes settlement of the original claim.

| Python evidence | Go check and expected result |
| --- | --- |
| `test_issue_1362_temporal_adapter.py` and `test_issue_1360_backend_operations.py` | `TestPythonWireVectors` compares the Python starts, stable IDs, JSON fields, queue and retry options. It checks matching, conflicting, malformed and ambiguous duplicate starts. |
| `test_issue_1362_temporal_worker.py` | `TestActivityAuthority` checks one-use grants, exact binding, foreign worker refusal and physical capacity after a timeout. `TestCancellationProviderFailureIsRedacted` checks the serialized failure after a granted cancellation reaches a failing provider. Go replay replaces the Python sandbox-specific checks. |
| `test_issue_1362_temporal_input.py` | Go tooling `TestInstallTemporal` checks the same rejection of a substituted executable and a changed archive. The integration step passes the verified CLI path explicitly and never downloads a server through the SDK. |
| `test_issue_1362_distributed_integration.py` | `TestTemporalOperationProcessLoss` ends the Go worker and ledger owner process at each delivery boundary. It waits for the replacement worker to complete the retained workflow, then checks the PostgreSQL state, grant, provider witness and replayed receipt. |
| `test_issue_1629_temporal_runtime.py` | `TestRuntimeSequenceAuthority` checks the bound worker, target, ledger, scope, request digest, and kind. It denies operation grants to a state-only worker. Repeated state delivery cannot repeat an effect. |
| `test_issue_1629_temporal_integration.py` | `TestTemporalSequenceDelivery` uses PostgreSQL for the run, experiment, and trial stores. It replaces the state worker during a run and a two-trial experiment. Each keeps its Temporal execution and reaches completion. Reopen the experiment and both trial stores to verify decisions, snapshots, and operation receipts. The test also checks exact redelivery and experiment cancellation. |
| `test_issue_1373_postgresql_history.py` | `TestPostgreSQLIsolatesAndReopensLedgerSurfaces` reuses ledger IDs in two schemas. It verifies retained history, operation records, decisions, audit and admission state after reopen. `TestPostgreSQLCatalogRequiresTheConfiguredSchema` checks catalog admission with a populated neighboring schema and a temporary table. `TestRuntimeDecisionBatch` checks concurrent compare-and-append, exact replay, stale cuts, conflicts and rollback. |
| Operation and sequence workflow modules | `TestTemporalReplay` replays real event histories for `raes.operation`, `raes.supervision`, `raes.run` and `raes.experiment`. It checks polling, settlement and the 128-step rollover with the same reference. |
| Reference model and worker limits | Decoder and configuration tests check field names, types, extras, nulls, versions, digest bounds, queues, budgets, namespace, TLS and capacity. `TestRuntimeSequenceWireLimits` checks the sequence timing boundaries. `TestRuntimeSequenceTextWireLimits` checks sequence identifier and state queue lengths. `TestOperationReferenceWireLimits` checks operation identifiers and the safe-integer bounds for generation and budget fields. Replay tests check the query payloads and activity routing. |
| #1778 HTTP golden corpus | `POST /runtime/progress` and the operation invocation request, grant, observation, control, response, and indeterminate routes are HTTP cases. [#1797](https://github.com/OpenRAE/rae/issues/1797) covers their Go HTTP runner. This port tests the corresponding owner operations in `TestRuntimeSequenceAuthority`, `TestRuntimeWorkerGrantsAreConsumedBeforeDelivery`, and `TestTemporalLedgerDelivery`. |

### Regression cases

| Python case | Go case and observation |
| --- | --- |
| Stable identity, one attempt, opaque references | `TestPythonWireVectors/stable`. Each name, queue, ID, retry option and reference field matches. |
| Ambiguous start reply | `TestPythonWireVectors/lost-reply`. An exact duplicate retains its ID. A changed, absent, or malformed query reply fails. |
| Unbounded and shared configuration | `TestTemporalConfiguration` tests invalid names, a shared queue, fractional and excessive budgets, missing identity, foreign namespace, and exhausted capacity. `TestRuntimeStateQueueIsolation` tests custom queue separation at worker construction and sequence submission. |
| Repeated activity delivery | `TestActivityAuthority/redelivery`. An already consumed effect or control grant cannot produce a second provider call. |
| Foreign reference | `TestActivityAuthority/foreign`. A different worker or changed generation, queue, binding, or digest obtains no grant. |
| Native control failure | `TestCancellationProviderFailureIsRedacted`. The provider receives a valid cancellation grant and fails. The serialized Temporal failure has a fixed message and no cause or details. |
| SDK decoder and sandbox | Exercise operation, supervision, invoke, observe, control, indeterminate, and advance through registered entries. Replay all workflow types. Python coverage passthrough is specific to the Python SDK. |
| Callback times out before it exits | `TestActivityTimeoutRetainsPhysicalCapacity`. The blocked callback holds its effect slot and control work can still use its own slot. A new effect succeeds after the callback exits. |
| Observation grant carries the wrong action | `TestCancellationGrantBindingDefaults/wrong_observation_action`. The observation worker refuses a cancellation grant before calling the provider. |
| Process loss before grant, after grant, after dispatch, after terminal | `TestTemporalLedgerDelivery`. The owner retains cancellation, indeterminate, or terminal evidence as appropriate. Recovery issues no additional effect grant. |
| State worker scope and repeated delivery | `TestRuntimeSequenceAuthority`. Deny another worker, ledger, target, scope, kind, or digest. Deny an operation request from a state-only worker. Finish the bound sequence once. |
| Single state activity attempt and rollover | `TestTemporalReplay`. After 128 deliveries, the new execution uses its original reference. |
| Sequence polling after a nonterminal result | `TestTemporalReplay/sequence_polling`. Temporal history shows a timer with the configured interval after each pending, indeterminate and unavailable result. A failed activity also starts this timer. Each timer fires before the next advance is scheduled. |
| State endpoint authority and output | `TestRuntimeSequenceAuthority`. Return only the progress label to the bound worker. #1797 covers HTTP authentication, response size, and error mapping. |
| Real run and experiment delivery | `TestTemporalSequenceDelivery`. Read back retained state after state-worker replacement and repeated starts for both kinds. The `TestRuntimeSequenceRecoveryRequiresItsRetainedBinding` owner test checks exact rebinding after restart. |
| Decision concurrency and invalid cuts in #1870 | `TestRuntimeDecisionBatch` checks lengths 0, 1, 64 and 65, duplicate IDs, changed payload, stale set, replay and atomic rollback. `TestPostgreSQLRefusesMiskeyedRuntimeDecision` rejects a valid, checksum-correct decision under a different durable key during readback and reopen. |
| PostgreSQL history, namespaces and catalog decoys | `TestPostgreSQLIsolatesAndReopensLedgerSurfaces` verifies that operation-only writes leave the retained history intact in each namespace. Read back the committed rows after closing and reopening both stores. `TestPostgreSQLCatalogRequiresTheConfiguredSchema` checks schema selection. |

Before Go source edits, `archcheck -design` passed on the design tree based on `377f9a5c3f21e6cf6d0145cdea5d68d82c3e51de`.
The checked architecture model SHA-256 is recorded below.

`daf41e0b6c5663087167139921e24e4e893977dc48f65be85f628c4f0e2fc735`

The historical model is Git blob `0e8e05920be4df2769e672b057406fa3fd46f486`.
The model in archived tree `bf953d42c9944bd12938dc68364c27ec4c71d475` has the same digest.
A repeat of `archcheck -design` on that archive had no findings.

## Sources

- [Temporal Go workflow basics](https://docs.temporal.io/develop/go/workflows/basics), deterministic workflow operations.
- [Temporal Go testing](https://docs.temporal.io/develop/go/best-practices/testing-suite), workflow history replay.
- [Temporal Go SDK v1.52.0](https://github.com/temporalio/sdk-go/releases/tag/v1.52.0), dependency version.
- [Temporal retry policies](https://docs.temporal.io/encyclopedia/retry-policies), activity and workflow attempt limits.

## Typed API commitments

<!-- go-api implementations/go/internal/runtime/delivery 2f06af2e4004175b1e48a5cdb05a3d89af2327bc046e5b969d3b655f29d787e8 -->

<!-- go-api implementations/go/runtime/temporal f5c4ed3618469a6b162781a2d1236e2f014f281991b883cc24edff48bd57e360 -->
