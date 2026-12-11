# Issue 1793 Temporal execution preflight

This preflight uses `go-cutover` source at `377f9a5c3f`, which includes #1791 and #1792.
The checkout pins `temporalio` 1.35.0. The issue's review cited 1.34.0 at `036d1af96`.
Temporal sits outside the runtime state authority. See [ADR-113](adrs/adr-113-reusable-execution-machinery.md) and [the public Go API decision](issue-1825-public-go-api.md).

## Ownership and open design decisions

`runtime/temporal` implements the planned API and uses `execution.Dispatcher` for delivery.
Workers receive `execution.WorkerAuthority` and, for operation activities, `backend.OperationProvider`.
Keep SDK types inside the adapter. Keep plans, policy, evidence admission, recovery, and state changes in `runtime/control` and `runtime/experiment`.

`Host identity and configuration → Temporal client → reference-only workflows → activity workers → authenticated runtime owner → scoped ledger`

The worker checks backend capabilities and admission before requesting a grant.
It starts an effect only after the owner commits and returns a live, one-use grant.
The owner admits the returned evidence and settles the operation against its ledger.
Temporal records delivery, timing, and a state label. The ledger records authority, effect evidence, outcomes, and audit.

- **Sequence binding.** `control/sequence.go` admits and advances runs only. Experiments already have `admittedExperiment` and `AdvanceExperiment` in `control/experiment_owner.go`. Use the admitted experiment's exact commitment and actor, then delegate progress to its coordinator. Bind runs to the exact admitted plan, owner, and run scope. Preserve the distinction between an experiment ID, a run scope, a runtime execution ID, and a Temporal Workflow ID or Run ID.
- **State-worker authentication.** `ControlPlane.WorkerAuthority` currently gates acquisition on the configured operation worker ID. Python can bind a different state worker. Preserve that distinction through the existing authenticated owner boundary. Bind the worker to the exact reference, store identity, target, and execution scope. On owner restart, require restoration of the admitted artifact and actor before advancing it. Worker replacement can resume the same binding and reconcile existing claims. A retained decision or Temporal history cannot restore live authority by itself.
- **Atomic decision batches.** `runtime_decision_store.py` admits 1–64 unique decisions against the exact retained ID set. Go `provider.Store` and `experiment.Journal` expose single claims. The existing remote and assigned-trial callers use batch admission for capacity, cancellation, and outcome ordering. Resolve parity at the existing `store.ledger.withState` transaction and sealed `RuntimeDecision` boundary. Compare existing rows by ID and canonical content. Exact replay returns false before the expected-set check. Reject a stale set or changed content without writing any row. Share the transaction boundary with single claims. A loop of single claims cannot provide this guarantee.
- **Operation authority.** Use `control/worker_authority.go`, `worker_control.go`, `worker_delivery.go`, and `provider/invocation.go`. Check parity where Go currently refuses `Indeterminate` before consumption and requires live reservation or control-budget state. Python settles an unconsumed accepted invocation as cancelled and a consumed running invocation as indeterminate. Follow the retained owner and transcript rules when allowing supervision after the effect workflow finishes. Check response binding and control ID, allowed response kind, grant expiry, one-use consumption, and late publication fencing. Keep readback and settlement with the owner when acknowledgement is lost.
- **Composition seam.** Keep client endpoint, namespace, queues, worker identity, budgets, and capacities in the typed options from #1825. Inject scoped effect, control, and state authorities there. A host can place a worker on another approved queue or rotate credentials without editing workflow definitions. Preserve separate capacity and transport for effect and control. Reuse mounted-run store selection and the experiment coordinator for different deployments.

Select local or distributed execution at host composition. Once the owner binds distributed delivery, an unavailable or ambiguous Temporal start follows the owner's recovery path. Switching to a local effect after a lost reply can deliver it twice.

The experiment commitment is the canonical digest of the retained `runtime-experiment/v1` admission. It includes the realization digests, actor, and scopes. Use the existing coordinator and journal. Hashing only the plan or the decision ID loses those commitments. For runs, validate the sequence options before retaining a plan binding. Resolve a mounted run to its own owner and ledger.

Split grant admission from retained supervision inside the owner. Python requires current deployment and owner generation at dispatch. Go currently applies those checks to every invocation method. Preserve exact retained request, worker, target, run, and transcript checks for status, settlement, and supervision. After restart, a retained invocation still grants no permission to start an effect. A control on a retained invocation needs its own live authorization and budget.

Compare the expected decision set over the same ledger namespace that admits the batch. The Go experiment journal filters out run and sequence decisions. Its filtered list cannot serve as the ledger's expected set. Keep single-claim callers supported. A store that lacks atomic batch admission must refuse that capability before admitting dependent work.

## Wire and workflow compatibility

Register by the retained names. The state queue comes from the admitted sequence reference and the runtime worker configuration.

| Workflow | Query | Activities and task queues |
| --- | --- | --- |
| `raes.operation` | `operation_reference` | `raes.invoke` on `raes.effects`. `raes.observe` and `raes.indeterminate` on `raes.control`. |
| `raes.supervision` | `control_reference` | `raes.control` on the same control queue. |
| `raes.run` and `raes.experiment` | `runtime_reference` | `raes.runtime.advance` on the bound state queue. |

All four workflows default to `raes.operations`. The namespace defaults to `default`.
The default operation worker identity is `rae-effect-worker`. The default RPC budget is 2,000 ms.

- **Private wire values.** Use ordinary Temporal JSON payloads containing `raes-engine-operation/v1`, `raes-runtime-sequence/v1`, or the supervision object `{"reference": ..., "control_id": ...}`. Preserve snake-case fields, integer milliseconds, defaults, exact query values, and string results. `execution.EngineReference` has Pascal-case JSON tags and duration fields for retained Go records. Its default encoding would change the wire contract. Reuse one codec and value validator per reference. Move the private sequence codec in `provider/decisions.go` to its owning execution boundary if needed so the ledger and Temporal share it. Preserve the Go ledger's existing representation when adding the Temporal wire mapping.
- **Bounds.** Reuse `base/ingress` and `contract/admission.CheckTransport` at their respective boundaries. Check raw payload structure before the SDK or JSON decoder can discard field information. Preserve exact names, types, versions, and defaults. Reject unknown reference fields and malformed SHA-256 digests. Allow up to 256 characters for identifiers and 128 for queues. Preserve the `2^53−1` carrier ceiling and `2^31−1` ms worker and RPC ceiling at their respective boundaries. Check ranges before converting milliseconds to Go durations. Use 1 through 300,000 ms for a state activity. Use 100 through 60,000 ms for a state poll. Their defaults are 60,000 and 1,000 ms. The state authority RPC budget must be less than the activity allowance. Keep the operation control budget within the owner's observation budget.
- **Identity and duplicate starts.** Use `base/canonjson` and `base/digest`. `raes-operation-` hashes the admitted binding plus request digest. `raes-control-` hashes the full supervision object. `raes-run-` and `raes-experiment-` hash the full sequence reference. Check the full normalized request digest, including default and optional fields. Use conflict `FAIL`, reuse `REJECT_DUPLICATE`, and one workflow attempt. Configure the Go SDK to return the duplicate error. Query and validate the identical reference within the same RPC budget before calling the duplicate successful. A missing, malformed, or different reply proves no binding. An ambiguous start can reuse only the same identity.
- **Orchestration.** Share one deterministic run and experiment loop, with an explicit kind check at each entry. Advance immediately after `progress` and wait after `pending`, `indeterminate`, and `unavailable`. Preserve terminal labels and Continue-As-New after 128 steps with the same reference. Preserve the operation deadline and polling cadence `max(250, ceil(execution_ms / 128))`. Bound waits by remaining time. Keep supervision an independent start so it can reach the control queue after operation completion. The operation workflow timeout is the execution budget plus three control budgets. The supervision timeout is three control budgets. Preserve start-to-close and schedule-to-close for every activity and one activity attempt. Disable eager activity execution and use regular queued activities. Follow the workflow cancellation path without turning cancellation or unknown status strings into successful delivery.
- **Replay and clocks.** Workflow code uses `workflow.Now`, `workflow.Sleep`, and `workflow.GetLogger`. Keep wall clocks, monotonic activity budgets, I/O, network calls, randomness, and native concurrency outside workflow code. Keep the workflow timer distinct from the owner's authorization deadline and SDL logical time. Use SDK workflow replay for all four names, including failure, polling, and rollover histories. Use Go histories from the admitted server and check Python wire fixtures separately. A same-process workflow test or byte comparison cannot establish replay determinism.

Use the projection in `control.supervisionRequestDigest` as the incumbent for the shared request digest. It applies the `contract/validation.Validator.Defaulted` projection and handles `workflow_step` and `effect_scope`. Share that projection with the Temporal adapter through the runtime-owned boundary. Use `canonjson.JCS` on that value. Fixtures must cover default, omitted, and explicit null fields, and non-ASCII identifiers. Keep the Temporal Workflow ID distinct from the SDK Run ID across Continue-As-New.

Check JSON payload metadata and validate raw objects before binding to typed values. Go's default JSON decode can discard duplicate keys and accept case-insensitive field names. Check the supervision wrapper and returned query payloads as well as both reference types. Keep workflow registration, payload decoding, and activity scheduling identical between the worker and the replayer. Use `base/clock.StartElapsed` for activity-side transit budgets under ADR-118.

## Trust boundaries and their checks

| Layer | Incumbent and required behavior |
| --- | --- |
| Host and configuration | Use the #1825 options and Python `TemporalExecutionConfiguration` and `RemoteAuthorityConfiguration` as the compatibility reference. Check the approved endpoint, client namespace, distinct workflow/effect/control queues, state queue routing, bounded budgets, and lane capacity before polling. Configured operation names allow 1–128 characters and exclude whitespace and control characters. Validate the worker identity against the authority and the payload. SDK poller identity is operational metadata. Fail before publishing a binding if its configuration cannot be delivered. |
| Credentials, environment, and OS | The host supplies verified TLS, endpoint trust, and scoped credentials in memory. Keep Temporal service credentials separate from owner and database credentials. Keep secrets out of URL userinfo, argv, ambient configuration, child-process environments, workflow/activity data, SDK history, and logs. Keep cleartext confined to the existing explicit numeric-loopback fixture path. CI passes a verified executable path via `RAES_TEMPORAL_CLI` and a host via `RAES_TEST_PG_HOST`. Neither is a production worker binding. Use a private test directory, a bounded start/stop, and deterministic cleanup and reaping of child processes. |
| P2 HTTP boundary | Preserve the policy of `control_plane_security.py`, `control_plane_api/_auth.py`, `_runtime_routes.py`, and `_supervision_routes.py`. Resolve authenticated target-bound backend principals before constructing Go `control.Identity`. Refuse invalid credentials without proxy-header fallback. Keep HTTPS, bounded RPCs, and separate connection pools. Disable redirects and ambient proxies. Retain the identity content encoding, a response limit of 1,000,000 bytes, and exact path and body bindings. Preserve concealed 404, conflict 409, and unavailable 503 for `/runtime/progress`. The HTTP host owns route and error translation. Inject a scoped authority into the Temporal worker through the existing interface. |
| Owner, backend, and persistence | Reuse `control.Authority`, `WorkerAuthority`, `contract/binding`, `contract/admission`, and `runtime/result`. The existing schemas in `contracts/schemas/control-plane` govern backend requests, capabilities, controls, responses, and operation statuses. The owner checks evidence, actor, scopes, target and run, deployment, and generations. Only live, unexpired, committed grants authorize backend execution. Reuse `AtomicStore`, `OwnerLease`, transcript limits, and atomic audit with readback. Disallow effect start before receipt of a grant. Expiry or a lost grant response fences the attempt even if work later completes. Keep Temporal persistence separate from the RAES ledger and its lease. |
| Budget, lifecycle, and capacity | Use `execution.NewLocal` and its physical slot semantics. Timeouts abandon waiting while an unfinished callback keeps its slot. Bound and account for queue, transport, and grant transit time. Preserve default effect/control/state capacities of 1/2/1 and the owner's capacity ceiling. Drain workers on cancellation and account for partial startup. Close SDK clients and scoped transports through their owners after their users drain. The operation workflow timeout cannot prove external effect cessation. |
| Faults, logging, and audit | Apply [ADR-116](adrs/adr-116-shared-exceptions-and-operational-logging.md), `base/fault`, `errors.Is`, and the value-free pattern in `internal/base/logrecord`. Keep replay logs on the SDK workflow logger and configure logging at the host. Map errors at the SDK/HTTP edge. Keep provider, validator, credential, and endpoint causes out of Temporal failure chains, failure details, HTTP envelopes, and log attributes. Treat lost transport acknowledgement as unavailable or uncertain on its existing path. Keep invalid, forbidden, and conflicting requests distinct inside the owner. Persist actor-bound audit beside the state change. |

Restrict access to the Temporal namespace. Task queues route work. Verify the worker identity in a reference against the bound principal. Validate SDK endpoint and TLS options before dialing. Keep certificate and host verification enabled, and require explicit approval for any proxy that handles worker credentials. Keep SDK startup and task failure logs value-free.

The P2 host retains request size and concurrency limits, fixed response envelopes, and `Cache-Control: no-store` through `control_plane_api_guards.py` and `_responses.py`.

## Evidence and scope

The implementation design needs `implementations/architecture.json`, typed API intent and hashes, and `docs/develop/go-architecture.md`. See [ADR-124](adrs/adr-124-go-architecture-model.md).
Use the existing planned `runtime/temporal` declarations. Record any required additions to existing execution, owner, or ledger APIs before code.
Pass `archcheck -design` on the resulting design. Keep all import edges valid after #1894 moves the runtime.

Admit the selected Temporal Go SDK and transitive closure under [#1773](issue-1773-go-toolchain-admission-design.md) and ADR-106.
Use the product `go.mod` and `go.sum`, declared external imports, `implementations/.golangci.yml`, and the existing dependency and license gates.
Keep `tools/check_go_module_inventory.py`, `go-test`, `go-architecture`, OSV, race, coverage, mutation and regression consumers in scope.
The canonical runtime test group selects `./runtime/...`. Include the private delivery package in the package inventory if its path is under `./internal/runtime/...`. Transitive code coverage alone does not run that package's tests.

Use `runtime-supervision` and the existing `temporal-cli-runtime-test` entry in `implementations/tooling/artifacts.lock.json` for CLI 1.9.1.
Reuse the verified acquisition and installation through `tools.bootstrap_profile` and `implementations/tooling/runtime_execution_ci.py`. Avoid the SDK test server auto-download.
Reuse the digest-pinned PostgreSQL fixture and the `verify` aggregate. Keep the released Python lane.
Fail the required Go integration step if the locked server or ledger fixture is unavailable.

Exercise real Go operation and supervision delivery as well as run and experiment advancement, worker replacement, and exact restart binding.
Carry the four loss points from #1362 and the namespace, reopen, and history cases from #1373 into Go evidence.
Use `provider/providertest` for backend-independent ledger guarantees and #1870 for concurrent batch refusal, exact replay, and rollback.
Keep defect, redaction, malformed wire, grant theft, late completion, and oversized input cases from #1362 and #1629.
The Python sandbox and coverage passthrough are Python-specific. Go registration, deterministic execution, and replay supply the corresponding evidence.

Use the [#1778 parity corpus](issue-1778-parity-corpus-design.md) for existing surfaces and targeted wire fixtures for Temporal-specific behavior.
The HTTP corpus already contains `/runtime/progress` and worker route cases. Issue #1797 owns authenticated HTTP and the Go runner for served golden traces.
Keep the current Python Temporal, HTTP, and PostgreSQL test.

The Go lane must prove real Temporal delivery and ledger transactions through the Go owner and scoped worker authority. If a Python HTTP fixture supplies a wire witness, Go ledger and recovery tests still need the Go owner.
Keep local verification targeted. Run full suites, fuzzing, and exhaustive mutations in canonical CI.

Keep the Python implementation, SDL, and published schemas. This issue has no requirement UID.
P3, a new auth service or worker CLI, general HTTP host work, new distributed ownership, and Python or Temporal history migration are outside scope.
Participant temporal evidence and SDL logical time keep their existing contract, admission, and processor owners.
#1894 moves the Go runtime workers and tests. #1897 rechecks the supplied no-deployment premise before the joint launch at #1804.

## References

- [Temporal Go workflow registration and deterministic APIs](https://docs.temporal.io/develop/go/workflows/basics)
- [Temporal Go Continue-As-New](https://docs.temporal.io/develop/go/workflows/continue-as-new)
- [Temporal Go SDK client options](https://pkg.go.dev/go.temporal.io/sdk/client)
- [Temporal Go SDK worker replay](https://pkg.go.dev/go.temporal.io/sdk/worker)
