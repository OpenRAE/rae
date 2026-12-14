# Participant scheduling and mixed execution preflight

Issue [#1795](https://github.com/OpenRAE/rae/issues/1795) ports behavior. It need not copy Python modules.
This note gives design rules for commit `061cc7a37d8803c0fcdf28fab4d0c34eb0fdbbfd`.
It supplements the [participant semantics design](issue-1794-participant-semantics-design.md) and [runtime design](issue-1791-runtime-control-design.md).
It declares no new APIs. It proves no runtime claims.

## Scope corrections and prerequisites

The issue's review describes an older Python revision.
Read the current contracts with the current Python code. Keep the rules for each version.
Report any conflict between code and a binding rule.

The issue requests `scheduler-isolation-proof-v1`, but #1940 removed that contract.
Its [publication tombstone](../../contracts/schema-publication/tombstones/scheduler-isolation-proof-v1.json) explicitly declares no replacement.
`processor/trial/schedule.go` uses authored `trial_parallelism` for trial scheduling.
Do not restore the removed schema.
Trial parallelism does not set participant concurrency, isolation, or resource admission.
Participant isolation and budget obligations remain applicable.

The duplicate Python clock readers still exist in `participant_scheduler_initialization.py` and `participant_scheduler_lifecycle.py`.
Use one Go clock reader for startup, due work, and reset.
It must refuse a read when the state is missing.
Do not change Python to address this finding.

`mixed_runtime_result.py` and `mixed_runtime_recovery.py` still read private control-plane state.
Pass the exact mixed binding, stored operation cut, and snapshot to Go helpers.
Do not port mixins or use reflection to read owner state.
A result helper does not need the whole control plane.

The model declares backend batch/control roles. It also declares the control, provider, result, and Temporal packages.
Some scheduling, hosted tool, and live mixed interfaces remain undeclared.
Before source changes, declare each changed package, import, exported identifier, and typed interface in `implementations/architecture.json`.
Update its API declarations and owning design, then pass `archcheck -design` under ADR-124.
An unchanged model passing that check would not approve missing interfaces.

## Ownership and reuse

Keep one runtime authority for a target and run.
Give each of the five tasks one owner. They need not become five public packages.
`runtime/control` remains the admission and commit owner.
Private scheduler and accounting code must use the shared store, authority, and backend registry.
Any extracted runtime package must follow the same declared dependency direction.

| Responsibility | Canonical incumbent and boundary |
| --- | --- |
| Scheduling | Read compiled intent through `processor.RuntimeModel`, `CompiledScenario.ParticipantResources`, and `ResourcePayload`. Select due work against admitted shared time. Do not recompile SDL. |
| Execution and episodes | Reuse `backend.AutonomousParticipantRuntime`, `ControlledAutonomousParticipantRuntime`, coordinated reset roles, and `contract/runtime.BindParticipantAction`. `runtime/control` owns claims, supervision, result checks, and recovery. |
| Resources | `processor/participant_budget.go` emits demands. `contract/admission/resource_*.go` owns portable rules. One runtime owner changes typed budget, pool, and event state. It uses the shared commit path. |
| Injects | Reuse `SubmitInject`, `InjectExecutionResolver`, `NewInjectDeliveryBinding`, and `DeliverParticipantInject`. Keep the existing occurrence, capture, and artifact readers. Extend these paths. |
| Mixed execution | Reuse `processor/trial`, `admission.MixedCompositionContext`, and mixed binding/stage checks. Keep `backend.MixedBridge`, `MixedTimeCoordinator`, `MixedStageReader`, operation roles, and the shared ledger. One live owner tracks phase, edge, and handoff progress. |

Mixed participant control policy is not mixed backend execution.
`NewMixedControlBinding` and `MixedControlPlanningAdmission` do not establish native edge execution, ownership transfer, or delivery.
An inject resolver supplies proposed facts. The runtime checks them before it grants effects.

The [repository split](issue-1891-runtime-repository-boundary.md) assigns live scheduling, accounting, execution, injects, and mixed coordination to runtime.
Published bindings and portable admission remain in `rae`.
After the split, runtime must use public `rae` types.
Do not copy schemas or import `rae/internal`.
This issue does not authorize extraction, a new destination, or source transfer.

## Trust boundaries

```mermaid
flowchart LR
  Caller[Caller or hosted tool] --> Auth[Host authentication and core authority]
  Model[Admitted model and installed bindings] --> Runtime[Shared runtime owner]
  Auth --> Runtime
  Runtime --> Admission[Portable and contextual admission]
  Runtime -->|Claim and exact predecessor| Store[(Atomic runtime store)]
  Runtime -->|Bounded admitted invocation| Backend[Installed backend]
  Backend -->|Proposed result and stage evidence| Result[Result admission]
  Result --> Runtime
  Runtime -->|State, history, receipt, audit| Store
  Runtime -->|Authorized projection| Caller
```

Treat backend and resolver output as untrusted. Check store reads, restored records, and hosted callbacks too.
A generated type does not grant admission or execution rights.
Keep `binding.Field` presence rules. Absent, null, false, zero, and an empty collection differ.

Keep each boundary's own limits. Do not raise a global limit to fit one result.
The control snapshot bound is eight MiB and depth 64.
Delivery content also has its own 65,536-byte bound.

| Layer | Required passage and canonical owner |
| --- | --- |
| Bytes and shape | Use `base/ingress.Parse`, `admission.CheckTransport`, and bounded tree checks. Keep duplicate-key, number, Unicode, depth, member, and byte rules. `encoding/json` alone is not enough. |
| Published contracts | Reuse `contract/binding`, `contract/validation`, and `admission.Validator.Validate`. Supply the exact family context. `CheckPortable` alone proves no owner join, actor grant, or live state. Keep schemas and publication records unchanged. |
| SDL and compilation | Reuse public `sdl`, `processor`, and `processor/planning`. Read owner-issued compiled payloads. Runtime projections must not become another compiler or public schema. |
| Configuration and bindings | Reuse `ValidateExperimentBindingTargets`, `RealizeParticipantConfiguration`, and the installed `ParticipantConfigurationValidator`. Keep complete settings, aliases, strict scalar types, and owner/version pins. Check normalization. Keep logical secret-reference identity. |
| Authentication | Reuse `runtime/control.authorize`, `Identity`, and `Authority`. Then check participant, audience, controller, target/run, and operation actor. Transport login does not grant these rights. |
| HTTP composition | #1797 owns transport. Preserve `control_plane_security.py` and `control_plane_api/_auth.py` rules. Keep strict booleans, positive limits, frozen principal maps, and one route authority. Invalid bearer credentials cannot fall back to proxy headers. |
| Manifest and planner gates | Reuse `participant_runtime_capabilities.go`, `resource_capabilities.go`, and planner support checks. Pin each implementation, action, and target. Keep support, capacity, and measured realization distinct. Refuse missing executable roles. |
| Live policy and disclosure | Reuse #1794's control, crossing, epoch, temporal, opacity, and final-sink checks. Check the exact content, episode, audience, policy revision, history heads, and live cut. Do this before dispatch or disclosure. |
| Callback isolation | Reuse `boundedCall` and `runtime/execution` lanes. Detach snapshots and carriers. Fence callback reentry and supervise cancellation. Effects cannot consume control/store capacity or commit after grant expiry. |
| Result envelopes | Reuse `runtime/result.Context`, `AdmitResult`, `AdmitApplyResult`, and context-bound evidence resolvers. The owning boundary checks missing action/stage facts. Snapshot admission alone proves no terminal action outcome. |
| Persistence and recovery | Reuse `provider.AtomicStore`, sealed `OperationRecord`, scoped claims, and owner leases. Compare revisions and history. Commit terminal state, snapshot, and audit atomically. Check stored records before reopening. Corrupt evidence is not caller invalid input. |
| Errors and logs | Reuse `base/fault`, fixed codes, portable diagnostic checks, and ADR-116. Keep logs bounded and value-free. The current helper is `internal/base/logrecord`. Respect the split's public import boundary. Keep audit, evidence, and logs distinct. |
| Host and operating system | ADR-115 keeps native credentials and resources with the host/backend. Add no shell launcher, environment binding scheme, or credential transport. Keep secrets out of argv, URLs, workflow payloads, snapshots, diagnostics, and child output. |

Resolve an existing environment binding's declared target and kind through its configuration owner.
Raw environment strings are not typed booleans, integers, authority, or secret references.
Temporal composition retains `Configuration.Validate`, separate queues, bounded RPC settings, and `Dial` transport checks.
Non-loopback connections require verified TLS; loopback fixture transport cannot carry authorization credentials without TLS.
Worker payloads carry admitted references, not credentials, copied control-plane state, or caller-minted authority.

Public errors keep stable categories and redacted details.
The Python `_responses.py` supplies the existing transport mapping; #1797 owns its Go equivalent.
Do not return backend exception text, validation payloads, private keys, or existence-sensitive operation details.
Log foreign failures once at their boundary. Propagate cancellation after required settlement.
Do not install a global logger or introduce a subsystem exception hierarchy.

`fault.New` accepts lowercase ASCII codes with digits and hyphens, limited to 64 bytes.
Do not pass dotted portable diagnostic identifiers as fault codes. The two namespaces have different validators.

## Scheduling, resource, and episode invariants

Schedule work by semantic segment, tick, and microstep. A wall timer grants no right to execute.
Pace work with injected clocks and exact admitted tick/pacing ratios.
Keep operational deadlines on their own monotonic budget.

Keep cadence misses and window bounds. Preserve random profiles, draw coordinates, dependencies, cooldowns, and retries.
Bound attempts, occurrences, and bursts as before.
Reuse the existing JSON and digest profiles. Sorted Python JSON and JCS differ.

Starting assertions gate each participant on its own.
Unknown or false readiness keeps it waiting. Unsupported readiness refuses execution.
Delayed release begins at the next authored cadence. Start its episode once.

Reset must not start a waiting participant. It must not reopen a drained service.
Keep episode identity, behavior progress, generation, and readiness distinct.
Keep desired and observed service lifecycle distinct too.

Reuse `processor`'s outcome rules and authorized report production.
Backend success cannot create evaluation or scoring authority.
Keep the contract meanings of unsupported, unknown, withheld, failed, terminated, and truncated observations.
Do not reduce these states to one success flag.

Reserve bounded capacity before concurrent native calls. Serialize result commits.
Give each worker an isolated predecessor. A callback cannot change the stored snapshot or another worker's input.
Assign an owner to every snapshot field, including future fields. Refuse missing owners.

Keep runtime control of time, scheduler/service state, control evaluations, mixed state, and outcome histories.
Protect budget counters from unsupported backend rewrites too.

Merge against the dispatch predecessor and current committed state.
Two writes to the same entry conflict even if their values match.
Only the admitted interaction contract can permit that merge.
Use one interaction-conflict rule for scheduler batches and hosted tool actions.
Check returned envelopes, identities, histories, measurements, and generation before the merge.
Keep valid committed siblings when another result fails.

Before dispatch, failure can restore the isolated predecessor. Release only this batch's reservation delta.
After dispatch starts, missing or malformed results consume attempts. Keep their uncertain status and refuse redispatch.

Settle each submitted occurrence once. Keep unrelated in-flight counters.
Fence stale completions against current and observed generation.

Blocked backend calls must not block pause, drain, reset, teardown, stop-admission, or close controls.
A timeout or context cancellation does not prove a native effect stopped.

Use one physical-pool ledger for the complete resource vector and its ancestor scopes.
Reserve all of it or none.
Preserve exact resource kind, unit, meter, owner, pool, operation, generation, evidence, and reset identity.
Use bounded exact arithmetic. Avoid floating-point counters and unchecked Go integer/duration overflow.
Logical budgets cannot claim OS or service enforcement without backend evidence.

Keep protected capacity, borrowing/reclaim policy, queue bounds, and fairness distinct.
One quota or boolean cannot express these rules.
Participant role and evaluation authority do not grant capacity or priority.
`resource_capabilities.go` requires `tenant_partitioned` isolation for pools shared across ranges.
A local mutex does not establish that isolation.

Commit only the complete admitted native measurement vector.
The owning transition releases or reconciles each reservation.
Keep capacity that still protects unresolved effects reserved.
Append resource history to its typed state. Do not store it in metadata, `details`, logs, or backend-private quota maps.
Episode reset cannot clear tenant/shared-service/fleet usage.

Persistent storage requires evidence of reclamation.
Generation changes reconcile only their declared reset boundaries. Keep historical use.

## Hosted invocations, injects, and mixed stages

Autonomous and delivery invocations share tool-action admission and conflict rules.
Implement the existing `backend.InvocationToolActionPort` and `InvocationToolParticipantRuntime` roles. Do not invent another tool protocol.
The reference owners are `participant_invocation_tool_claims.py`, `participant_tool_claim_payloads.py`, and `participant_delivery_invocation_records.py`.

A parent operation ID alone grants nothing.
Bind each child claim to the exact live parent and actor/scopes.
Pin participant, episode, tool/action/targets, execution scope, and generation too.

Attach the port before activation. Close it and revoke grants before settlement.

Persist claims before dispatch. Preserve call identity across restart and lost acknowledgements.
Keep the stopped-admission and unresolved-effect barriers.
No detached callback may keep a live tool port after its parent ends.

Two current gates need explicit design for hosted children.
`runtime/control.authorize` rejects extension callback reentry.
`provider.checkRetainedClaim` exempts specific cancellation claims from a reserved invocation, but not hosted tool claims.
Use a narrowly bound child port and extend the canonical transactional claim check with the exact child proof.
Do not clear the reentry marker, disable the reservation barrier, or write around `ClaimRecord`.
Reuse `contract/runtime.ToolActionRequest.Validate` for call grammar and generation bounds.

Keep the trigger request, logical occurrence, and authored schedule slot distinct.
Backend attempts, participant deliveries, and delivery invocations have their own identities too.
`inject-trigger-request-v1` and `inject-occurrence-v1` grant no authority and execute nothing by themselves.
Scheduled and external occurrences share the authoritative claim/order chain.
Environment-only injects require no synthetic participant or controller.

Participant direction still needs source-controller authority and delivery policy.
Check live temporal bounds and final-sink permission too.
Before readback, check stored artifact bytes, digests, scenario parent, and exact occurrence/result references.

Bind mixed activation to the exact admitted trial entry and profile digest.
Pin each component manifest/envelope and installed execution binding.
Freeze installed maps. Pin evaluator, edge, handoff, owner, and time-mapping identities.
Check nonidentity time mappings and their declared losses before dispatch.

Missing allocations must refuse work. Do not select another backend as a fallback.

Preserve willingness withdrawal and stage identity/order.
Make retransmission idempotent. Refuse changed duplicates.
Check native transfer artifacts and correlated source/destination owner readback.

Backend ownership is not controller authority. Directed addressing alone proves neither permission nor observation.
Revision 1 retains one acting controller per participant and episode.

Execution, delivery, observation, weakening, and cessation are separate stages.
A provider's successful operation or backend boolean cannot establish the others.
Keep confirmed delivery when optional observation is unavailable.
Keep partial/unknown execution indeterminate.
Recovery must reconcile the stored mixed stage cut.

A generic provider observation or operator resolution cannot replace missing stage proof.
An idempotent receipt does not permit automatic retry or implicit rollback.
It does not prove exactly-once remote execution.

## Extension boundaries and evidence

Add the next backend, resource meter, activity profile, or clock mapping through existing typed declarations and ports.
Select policy/profile versions and exact bindings through admitted inputs.
Do not switch on concrete backend names in the scheduler.
Use the governed kind/unit/meter descriptors for resource dimensions.
New dimensions do not justify an untyped quota map or schema edits here.

Use one interaction-conflict rule and one snapshot-field owner map for serial and concurrent paths.
These are explicit extension points.
New snapshot fields and hosted tools must pass the same accounting and isolation rules.

Some due-work/lifecycle, scoped hosted-tool, and live mixed entry points still need public seams.
Add narrow typed interfaces to the existing runtime composition.
`TimeControl` and `ParticipantServiceFor` show the pattern.
Do not expose backend internals or processor-private structs to bypass a boundary.
Reuse the public model/payload projection. Declare any needed typed projection at that owner before coding.

Use `implementations/go/internal/parity`. Do not add another Python runner or recapture defects as expected output.
The participant HTTP corpus leaves gaps in scheduler, resource, hosted-tool, and mixed-stage coverage.
Observe limits, refusal order, state ownership, and recovery in targeted Go tests.
Check cancellation and late completion too. Golden output alone is not enough.

The principal behavioral regression sources are:

- `test_participant_concurrent_batch_reservations.py` and `test_run_308_concurrent_participant_execution.py`: batch ownership, merge conflicts, cancellation, capacity, and uncertain settlement.
- `test_dsl_437_benign_participant_execution.py`, `test_issue_898_participant_execution_control.py`, and `test_issue_2020_participant_release.py`: deterministic activity, lifecycle, time, and readiness.
- `test_issue_899_participant_resource_budgets.py`: complete vectors, physical-pool overcommit, measurements, reset, and backend counter tampering.
- `test_issue_1740_invocation_tool_actions.py` and `test_issue_1829_delivery_tool_gates.py`: parent/child authority, temporal gates, durable claims, lost acknowledgements, and grant revocation.
- `test_issue_1367_inject_execution.py`, `test_issue_1367_inject_claims.py`, and `test_issue_1368_inject_delivery.py`: occurrence authority, order, artifacts, and participant delivery.
- `test_issue_1016_mixed_runtime_coordination.py`, `test_issue_1372_mixed_execution.py`, and `test_issue_1482_mixed_runtime_canonical_manifest.py`: exact installations, mixed stages, native owner readback, and recovery.

Reuse the Go control tests for provider execution, participant execution, inject submission/readback/delivery, and the `runtime/result` tests.
Store changes must satisfy `runtime/provider/providertest` across memory, SQLite, and PostgreSQL.
Run only relevant local cases and explicit-path policy/prose checks.
Full integration, mutation, fuzz, and repository-wide suites remain CI responsibilities.
Preserve the existing locks, architecture checks, regression mapping, coverage gates, and canonical verification workflow.

Repository gates remain in `.ground-control.yaml`, `.gc/plan-rules.md`, `implementations/architecture.json`, and `implementations/.golangci.yml`.
Tool and module locks and `.github/workflows/canonical-verification.yml` also apply.
The issue supplies no Requirements UID. Use the requirement-free route rather than invent one.

## Non-goals

No Python changes, published schema changes, new language concepts, concrete backend implementation, or service deployment belong here.
No second scheduler for tools/injects, operation runtime, workflow engine, store, validation framework, exception hierarchy, or observability stack is authorized.
Keep pure scheduling meaning in processor owners and live dispatch in runtime.
Do not expand #1794's policy semantics, #1797's HTTP scope, #1894's extraction, or #1804's cutover/publication work.
This preflight neither implements the port nor approves unmodeled APIs or runtime assurance claims.
