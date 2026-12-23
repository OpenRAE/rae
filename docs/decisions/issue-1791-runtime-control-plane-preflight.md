# Runtime control-plane core port boundaries

Issue #1791 ports one runtime authority for operation admission, execution and publication.
The [public Go API](issue-1825-public-go-api.md) already defines `runtime/control`,
`runtime/profile` and their [typed seams](https://github.com/OpenRAE/sdl/tree/91c414c9f177ffdba01d92405f9248c0e2567ff7/implementations/architecture-api/planned/runtime/runtime).
The [repository split](issue-1891-runtime-repository-boundary.md) keeps this code
and its live tests together for #1894. Its dependencies on `rae` use public APIs
while it is staged on `go-cutover`. Normative contracts stay in `rae`.

This review uses `f63667bc38`. The issue's findings use `036d1af96`.
The [workflow dispatch decision](issue-2041-runtime-step-dispatch-design.md)
and the current Python behavior also govern the port. In particular, whole-plan
installation and step dispatch have distinct roles in the current backend API.

## One lifecycle and one state authority

- The engine owns shared backend instances, execution capacity, resource claims,
  and shutdown. A fixed run context owns one target/run scope, store, generation,
  and operation state. Bind callbacks to that context before dispatch. Let
  `runtime/experiment` drive it through the existing `Host`, `Journal`, and
  `OwnerCaller` ports. Experiment decisions, trial allocation, attempts, runtime
  operation records, backend invocation records and evidence retain their own identities.
- All mutations share one authority, including cancellation, timeout
  reconciliation, verified absence, participant transitions and linked
  resolution. Admission denials get a bounded rejection audit and claim no
  idempotency key. Accepted claims precede effects. The terminal transaction
  commits the operation, any snapshot change and its actor-bound audit together.
  `SnapshotBearing` and `OperationOnly` have different revision effects. Preserve
  snapshot CAS and applicable history-head and generation checks. Treat revision
  overflow as a failure. Return the snapshot with the revision from the same
  read. Keep published snapshots and histories safe from caller and backend edits.
- An authorized replay returns the retained receipt. The claim key binds the
  store, actor, operation kind and idempotency key. Compare the original authority, the
  exact supplied base snapshot when applicable, and the request commitment.
  Perform claim and replay decisions atomically, preserving the precedence of a
  matching replay over guards for new work. Use `base/canonjson.JCS`, `base/digest`
  and the existing value-free projection and commitment domains. Keep exact
  credential-sensitive retry proof in memory only. If proof is lost, the retry
  fails closed and the authorized status path remains available.
- External work holds the conflicting-effect reservation while the short state
  permit is released. Retain separate effect, control and store capacity. A
  timeout, cancellation acknowledgement, disconnect, lease loss or stale
  revision does not prove cessation. Keep uncertain effects blocked. Read back
  an uncertain commit and fail readiness when authoritative state cannot be established.
- Assert the durable lease before state access and publication. Refuse a store
  bound to a different target or run. Drain live callbacks before releasing the
  lease and store. Keep shared resources reserved when safe reuse is unproved.
- Reconcile durable interrupted work before readiness. Preserve the distinction
  between accepted claims with proven pre-effect ordering and unattributed legacy
  claims. Bind recovery observations to the original operation and request
  commitment. Validate applied evidence against the trusted predecessor. Record
  indeterminacy when absence or valid application cannot be established. Recovery
  never redispatches uncertain effects or rewrites terminal parents. A workflow
  checkpoint and its native child invocation have distinct recovery rules.

These invariants are already owned by [ADR-104](adrs/adr-104-runtime-control-plane-architecture.md),
the [operation model](../../specs/formal/runtime-control-plane/README.md) and its
[supervision supplement](../../specs/formal/runtime-control-plane/supervision.md).

## Admission and disclosure boundaries

| Boundary | Existing owners and required behavior |
| --- | --- |
| Configuration and profile | Use the `control.Options` and `profile.Select` seams. Follow `control_plane_configuration.py`, `control_plane_profiles.py` and `operation_supervision_configuration.py`. Apply defaults at setup. Check run scope, time and capacity limits, and required guarantees. Check that installed participant, crossing, inject, mixed and evidence services fit the compiled model. Check capabilities before state access or backend work. Refuse weaker profiles and unsupported combinations. |
| Caller and worker identity | Use `control.Identity` and `Authority`, and the rules in `control_plane_security.py`, `control_plane_operation_context.py` and `operation_worker_authority.py`. Authorize mutations, status, replay, audit and projections for the applicable actor, role, target/run, participant, episode and audience. Bind worker grants to the current invocation and generation, and separate effect and control grants. Operation IDs, a delivery reference and a client-supplied actor name grant no authority. |
| Wire shape and native values | Use `base/ingress`, `base/address`, generated `contract/binding` types, and the offline `contract/validation` and `contract/admission` validators. A binding is a transport shape. Admit untrusted input once at its boundary, then carry typed values. A later trusted-context check establishes a different fact. Enforce byte, depth, collection and numeric limits before copying, encoding or hashing native values. Preserve omission, null, defaults, exact numbers and stream ordering. Reuse the compiled snapshot schema and its fragments. Keep receipt lookup independent of full snapshot encoding. |
| Plan and target authority | Consume `planning.ExecutionPlan`, `processor.RuntimeModel` and typed trial inputs. Bind the registered plan, phase and scope to the request. Reuse `NormalizeBackendManifest`, `backend.RequireOperationProvider` and the #1790 role interfaces. A declared capability must match the installed component and, where applicable, current willingness. Inventory refresh is a readback path. A backend cannot confer planning or dispatch authority on itself. |
| Backend and persisted results | Treat `contract/runtime.ApplyResult` and backend responses as proposals. Use `runtime/result` for runtime-bound correspondence and existing `contract/admission` owners for portable rules. Check the admitted predecessor, permitted changes, changed addresses, history prefixes and evidence provenance before commit. Preserve `backend_call_contracts.py` limits, including snapshot and materialization budgets, 1,024 diagnostics, 16,384 changed addresses and the 64 MiB details limit. Strictly decode persisted data at the provider boundary. |
| Observation and participant disclosure | Reuse `NormalizeObservationDemands` and the existing capability, crossing, final-sink and projection owners. Keep demanded, supported and actually observed evidence distinct. Apply selector, lifecycle, redaction, integrity and scope checks before release. A valid truth result or backend success claim cannot substitute for operation settlement, cessation, or a participant disclosure decision. |
| Secrets and environment shapes | Reuse `ValueFreeAccountPlacement`, `backend_account_credentials.py`, the `runtime_fact_*` sinks, and the existing environment and secret-reference validators. Require unique environment names. A literal and `value_from` are mutually exclusive. Keep the rules for generated values, classification and freshness. Resolve authorized references only at the selected execution sink. Keep raw secrets and sensitive retry proof out of durable commands, snapshots, audit, delivery history and public errors. |
| Host, OS and network | Native process, filesystem and network access stays with configured backend, store and host owners. Core inputs create no argv, shell interpolation, ambient environment reads, process launches or endpoint selection. Credentials stay out of argv, URLs, environment dumps and child output. The store provider retains private directory, database and sidecar checks, link and ownership checks, and the real process lease. The served adapter retains trusted proxy header handling, TLS deployment boundaries and single-owner admission. |
| Errors, logs and audit | Use `base/fault`, `contract/diagnostic` and `log/slog` under ADR-116 and ADR-123. Translate foreign failures at their boundary into stable codes and bounded diagnostics. Use constant, value-free log messages and leave logger setup to the host. Keep the audit action/detail allowlist in `control_plane_audit.py`. Success, denial and recovery must keep secrets, raw causes, paths and payloads out of public records. Logging and actor-bound audit serve different purposes. |
| Served envelopes | #1797 owns `_auth.py`, `control_plane_api_guards.py` and `_responses.py` behavior. Keep validated proxy header names and identity bindings, constant-time token checks, route roles and body and concurrency limits. Invalid bearer credentials cannot fall through to proxy identity. Keep fixed error bodies, `Cache-Control: no-store` and the observed `X-RAES-Snapshot-Revision`. Administrative P2 credentials can access the full snapshot. A participant host keeps those credentials private and releases authorized projections. |

## Workflow, time and provider seams

- Use the compiled workflow program and the published step dispatch and response
  bindings. The run owner selects successors from admitted observations. Preserve
  joins, authored retry allowances, checkpoints, compensation, and append-only
  history through the same owner on every delivery path. Keep checkpoint state
  in the admitted operation records. A transport retry grants no new effect or trial.
- Use `base/clock.Clock` for wall time, including timestamps and expiry decisions.
  Budget, deadline and drain decisions use the time source of the injected
  `execution.Adapter`. Exercise both through controlled clocks or timers.
  Reuse `processor.TimeModelContract` and ADR-090/091 for semantic time. Its exact
  ticks, microsteps, explicit mappings and segment transitions stay distinct from
  UTC timestamps and monotonic execution budgets. Validate backend readback
  before publishing a time transition.
- Reuse the declared `AtomicStore`, `OwnerLease`, execution adapter and dispatcher
  seams. Keep revision CAS and ownership explicit so a future coordination
  provider can enforce its own contract without changing workflow decisions.
  P0 is ephemeral. P1 adds one leased durable store and startup reconciliation.
  Only the authenticated single-owner composition can claim P2. P3 is unavailable.

An execution dispatcher carries stable references under ADR-113. Workers still
need a current one-use grant. Keep the native command commitment keyed to the
live owner. A reopened ledger retains the commitment, and the key stays private.
Re-admit exact artifacts before remote sequence advancement after reopening.
Keep distinct automatic and manual transcript limits and room for recovery responses.

Use the existing invocation tool port for authorized child work. Its grants bind
the live parent invocation and expire when that scope closes. A foreign callback
has no general right to reenter the state writer.

The [planned provider API](https://github.com/OpenRAE/sdl/blob/91c414c9f177ffdba01d92405f9248c0e2567ff7/implementations/architecture-api/planned/runtime/runtime/provider.go.txt)
seals operation records. It exposes receipt, status and claim data. The design
must show how the core writes and reads invocation and checkpoint facts for recovery.

Python targets install recovery and observation collaborators separately.
The baseline `control.Components` has no corresponding inputs. It has a backend
time port, but `ControlPlane` has no caller entry for explicit time control or
live readback. Resolve these parity gaps through the #1825 API boundary.
An omitted collaborator must not silently disable an advertised capability.

The [planned result context](https://github.com/OpenRAE/sdl/blob/91c414c9f177ffdba01d92405f9248c0e2567ff7/implementations/architecture-api/planned/runtime/runtime/result.go.txt)
must carry the trusted step request through settlement. Check the response against
that request and the active checkpoint. Resolve any gaps with the existing API
owners before coding. A private JSON channel, record setters or another ledger
would bypass those owners.

P2 readiness depends on live core facts. Reuse the projection in
`control_plane_health.py` for startup, drain, lease, uncertainty and stop state.
Settle the typed read seam with #1797. HTTP cannot infer readiness from a process
probe or rebuild it with direct store access.

## Evidence and scope

The [golden corpus](issue-1778-parity-corpus-design.md) has control-plane HTTP cases
and multi-request traces. The Go runner inventory has no live HTTP entries at this
revision. Reuse its fixtures, comparison and inventory. Keep runtime runners with
their code for #1894 and use public `rae` imports across that boundary.

Core checks cover receipts, revisions, snapshots, results and history. Served
parity needs the #1797 composition. A fake store can check the core's recovery
logic. Real reopen, crash atomicity and owner exclusion need #1792 provider tests.

Reuse process-loss, idempotency, revision, authority and capacity cases from
#1180–#1189 and #1362. Check the later defects in #1678, #1884 and #2041 and the
participant release cases in #2020. These are starting points for tracing every
in-scope check and limit in the issue.

The provider, execution and result declarations are type-checked design inputs.
They still need real Go packages at this revision. Keep one owner per seam when
coordinating the changes across issues. Core tests must cover local bounded calls.

Existing design declarations are input to the #1775 gate. Record the actual
package/import/API intent in `implementations/architecture.json` before code and
run `archcheck -design` on that change.

Use the [Go standards](adrs/adr-123-go-engineering-standards.md)
and the [canonical CI graph](../../.github/workflows/canonical-verification.yml).
Keep `.golangci.yml`, `.gremlins.yaml`, module sums and the tooling lock as the
existing policy inputs. Use `raesvet` and `regressiontest`. Run only targeted
checks locally. Full coverage, mutation and fuzz runs belong in CI.

Production stores and migrations (#1792), Temporal delivery (#1793), HTTP routes
(#1797), repository extraction (#1894) and release cutover (#1804) have their own
owners. Keep #1794/#1795 result enforcement with the declared result owner while
requiring result checks at settlement. Schema changes, Python changes, new
backend behavior, public deployment configuration, P3, multitenancy and a second
workflow engine are outside this port.
