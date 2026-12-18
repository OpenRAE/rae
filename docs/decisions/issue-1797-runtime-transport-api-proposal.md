# Runtime adapter design

Status: accepted direction. The user approved the domain-owner approach on 17 December 2026.
The earlier broad HTTP service and authoring version accessor are withdrawn.

Issue [#1797](https://github.com/OpenRAE/rae/issues/1797) needs runtime services that the current public API does not expose.
The [preflight](issue-1797-http-cli-preflight.md) identifies these gaps at revision `98e50ccc89f9aa38a9c9d2dbbc26adaa8e1f8429`.
The [consumer API reference](issue-1825-public-go-api.md) fixes the existing declarations.
It says that port issues do not design replacement consumer APIs.
This design adds services to their existing owners. Existing signatures and meanings stay intact.

## Accepted direction

Implement the missing operations through their existing domain owners within #1797.
The runtime owner checks plans, finds worker requests, and records transport audits.
It also builds operational summaries and reconciles workflow timeouts.
The HTTP adapter binds requests and encodes results through these services.
The same change adds a persistent run archive through the existing archive contracts.

An adapter that constructs trusted plan handles or worker references from request fields cannot satisfy the security contract.
The full API review is separate work in [#2153](https://github.com/OpenRAE/rae/issues/2153).

## Runtime service owner

Keep plan admission, worker lookup, audits, summaries, and timeout reconciliation with their existing owners.
The adapter calls these functions and the existing public service protocols.
New package functions bind to the existing runtime-owned control plane and reject foreign implementations.
They expose no store, lease, backend, or mutable runtime configuration.
Existing `ControlPlane` and `WorkerAuthority` method sets retain their signatures.

The added operations are:

| Operation | Typed inputs and result | Owner behavior |
| --- | --- | --- |
| `PlanDocumentCommand` | `ControlPlane`, phase, bounded JSON document to existing `Command` | Match admitted content against a registered planner-issued phase. Preserve the exception for plans that cannot cause effects. |
| `OwnerInfo` | `ControlPlane` to admitted target, run scope, core profile, and supervision facts | Supply construction facts from admitted owner state. |
| `RecordAdmissionAudit` | `AdmissionAudit` fields to an error | Supply target and timestamp from the owner. Accept no arbitrary detail payload. |
| `OperationalSummary` | `Identity` to a typed summary, snapshot revision, and error | Project resources, runtime surfaces, operations, and audit from one state cut. |
| `ReconcileWorkflowTimeouts` | `Identity`, retry key to `binding.OperationReceiptV1` | Apply the reference timeout rules through normal admission and atomic commit. |
| `RecordWorkerObservation` | `Identity`, supplied control to an existing worker grant | Preserve the supplied control identity. Check its binding, actor, scopes, deadline, and observation budget before a durable claim. |
| `WorkerReference` | `Identity`, operation ID to existing `execution.EngineReference` | Resolve retained invocation state and verify worker authority. Existing worker methods perform the operation. |

Every request operation also takes `context.Context` and returns an error.
The signature declarations use the existing shared Go types.
The summary uses typed resource, operation, and audit records with the reference JSON field names.
It retains the reference limits of ten recent operations and ten recent audit events.
No new published schema is required for these private HTTP service records.

### Plan authority

`RegisterPlannerProducedPlan` retains the admitted phase documents with their existing sealed handles.
The HTTP service compares a submitted document with that owner's retained phase.
It reuses the existing canonical commitment rules and checks exact admitted content.
A digest supplied by a caller grants no authority.

A plan without effects needs no planner handle.
A registered plan is required for operations, observation demands, materialization, augmentation, preparation, or inventory refresh.
An unregistered plan gets 403 before dispatch.
This rule still applies when its operations list is empty.
The path for plans without effects uses the runtime's existing claim, execution, and commit mechanisms.
It does not create a forged `planning.ExecutionPlan` or `RegisteredPlan`.

For a provisioning plan, `inventory_refresh` changes how the owner submits it.
The owner still checks the exact stored plan.
That check ignores only the refresh flag.
The command keeps the requested flag and calls the existing inventory collector.

### Worker authority

The service derives `execution.EngineReference` from retained invocation state.
It checks the request binding against that state before calling `WorkerAuthority`.
The existing worker identity, target, run, deployment, generation, and request-digest checks remain mandatory.
The adapter encodes the reference grant schemas and remaining budgets in milliseconds.
Transport roles alone grant no invocation authority.

### Audits and reads

The owner accepts bounded audit fields.
The HTTP adapter uses fixed action and reason codes.

The HTTP host applies the separate rejection-audit capacity bound before calling that owner.
An audit failure never changes a selected refusal or dispatches a rejected request.
Operational summaries and their revision headers come from the same protected state cut.
Existing participant services continue to own governed disclosure and its evidence commits.

## Persistent archive owner

Add a runtime-owned archive package for the `raes_operations` behavior in scope.
Its constructor takes an explicit output directory and the existing `admission.MaterializationCompiler`.
Its publisher and reader use `binding.MaterializationArchiveRecordV1` and the existing materialization admission contracts.
Closing the archive releases handles and retains files.

Move shared protected-file operations out of the temporary conformance archive into this owner.
The conformance owner retains its temporary directory and cleanup policy.
The shared owner preserves bounded SDL, safe labels, private file modes, immutable publication, digest checks, and synchronization.
It rejects symbolic links and special files before reading their content.

A host without the necessary file primitive refuses the archive before any write.
[The build design](issue-2155-go-cross-platform-build-design.md) lists the supported hosts.
It introduces no alternate record format or persistence protocol.

## Adapter and executable ownership

HTTP construction receives an existing runtime owner, copied security settings, and an optional P2 profile selection.
It returns a private immutable handler without starting a listener.
An immutable route table fixes each method, path, authority, and response policy.
Construction checks its paths and methods against the retained OpenAPI document.
Domain operations remain in their service owners.

The runtime executable composes `command/authoring.Commands()` with runtime store commands.
The authoring registry includes the backend fixture command.
Application services call the existing conformance owner; adapters do not acquire new domain dependencies.
Store maintenance continues to use its existing owner, with unexpected failures mapped to status 70.

Executable version metadata stays with its runtime publisher.
There is no `command/authoring.Version` addition.
The runtime-owned `runtime/release.Version` reads build metadata and retains an honest unknown-version sentinel.
Authoring reports retain their own package version.
Authoring retains its ban on runtime imports.

| Go package owner | Public interface and responsibility |
| --- | --- |
| `runtime/httpapi` | `New`, `DefaultSecurity`, `Handler.ServeHTTP`, and `Handler.Close` construct the bounded HTTP adapter without starting a listener. |
| `runtime/command` | `Run` composes public authoring leaves and existing runtime maintenance with root options and status 70. |
| `runtime/archive` | `Open` and `Archive` implement the existing materialization publisher, reader, and close contracts. |
| `runtime/release` | `Version` supplies the runtime executable's release metadata. |
| `internal/app/processing` | `CheckBackendFixtures` reuses the existing pure conformance checker and report encodings. |
| `internal/adapter/cli` | The existing registry adds the fixture-only `conformance backend` leaf through the processing owner. |
| `cmd/raes` | The sole executable publisher supplies process streams, logging, cancellation, and process exit. |

The fixture leaf has no live runtime dependency and remains with pure conformance.
Runtime packages import public RAE consumer packages across the split.
The concrete HTTP handler and archive keep invariant-bearing fields private.
The adapter uses the existing bounded execution owner for effect, control, read, and authentication calls.
The reference capacities remain configurable effects, four controls, eight reads, and four authentication calls.

Rejection audits retain their separate configurable bound, default eight.
Caller cancellation does not release a reservation while its callback still runs.
Shutdown stops admission, drains within the configured budget, and closes the supplied plane once.

The handler uses `net/http` and a private immutable route inventory.
Each route has one method, path, authority, binding, response policy, and OpenAPI entry.
The body guard precedes authentication and independently bounds declared and streamed input.
Authentication precedes detailed validation errors.

Bearer failure never falls back to trusted proxy headers.
Construction checks and copies credentials, principal roles, subject bindings, and header names.
All application responses have `Cache-Control: no-store`.
The existing route-specific status mappings, revision headers, byte limits, and depth limits remain in force.

Administrative participant reads check the runtime authority and read role.
An uncrossed read requires no controller subject.
A governed read still requires the exact audience and evidence.
The adapter must not invent a controller binding to obtain a read.

## Data flow and protection boundaries

```mermaid
flowchart LR
    Host[Trusted embedding host] -->|Admitted owner and copied security settings| HTTP[HTTP adapter]
    Client[Untrusted HTTP client] -->|Bounded request bytes and credentials| HTTP
    HTTP -->|Authenticated identity and typed request| Service[Existing domain owners]
    Planner[Trusted planner] -->|Genuine execution plan| Service
    Service -->|Admitted operation and atomic transition| Ledger[(Existing runtime store)]
    Service -->|Existing scoped grant| Worker[Configured backend worker]
    Service -->|Admitted SDL and archive record| Archive[(Protected run archive)]
    Service -->|Result from committed state cut| HTTP
    HTTP -->|Fixed status, payload, and revision| Client
```

Credentials cross the client boundary only through the existing bearer or explicitly trusted proxy mechanisms.
Request fields cannot create planner provenance, worker authority, host configuration, or trusted admission context.
The host retains listener, TLS, provider, clock, and credential ownership.
Logs omit private values. Audit and evidence retain their separate purposes.

## Verification and compatibility

Before implementation, declare the accepted signatures, imports, API commitments, and ownership in the existing architecture model.
The updated model must pass `archcheck -design`.
The #1797 design check passed before implementation.
Later interface additions passed that check before their code changed.

Tests replay all in-scope corpus cases through production HTTP and composed CLI dispatch.

Authoring replays share an isolated process so that they can reuse the immutable schema owners.
Each call uses its own working directory, arguments, and streams.
Runtime and conformance cases retain direct executable coverage.
Separate checks compare shared dispatch with the executable and verify process reuse and directory isolation.

The corpus and focused tests cover plan forgery, worker-binding substitution, cross-actor reads, request limits, capacity, cancellation, shutdown, and redacted failures.
Independent route and OpenAPI checks cover the 43-entry authority matrix.
Persistent archive tests cover traversal, symbolic links, file modes, conflicting retries, corrupt content, and reopen behavior.

Local checks remain targeted. Full, mutation, fuzz, and integration suites run in CI.
Python, published schemas, command names, flags, and machine-readable behavior retain their current authority through #1804.
This design authorizes no repository transfer or additional executable publisher.

The design follows the standard [Go HTTP interfaces](https://pkg.go.dev/net/http),
[Google Go interface guidance](https://google.github.io/styleguide/go/decisions#interfaces), and
[least mechanism](https://google.github.io/styleguide/go/guide#least-mechanism).
The existing ADR-123 and ADR-124 rules remain controlling.
Existing decisions cover ownership, authorization, errors, and execution; no new ADR or policy gate is needed.

## API commitments

The model and declaration files record the intended signatures before implementation.

## Metadata processing decision

On 17 December 2026, the user chose to remove metadata size budgets and share repeated declarations.
The earlier proposed increase to 48 MiB is withdrawn.
The `go-architecture` CI job already has a 25-minute timeout on a GitHub-hosted runner.

Remove custom model, snapshot, declaration, aggregate-byte, file-count, and metadata nesting budgets.
Keep path confinement, JSON shape and duplicate checks, source commitments, exact API checks, and cycle detection.
Keep all HTTP, JSON, archive, and runtime input limits.
CI job timeouts and runner capacity constrain checker execution.

Store declarations shared by packages in common plaintext fragments.
The loader streams snapshots into the JSON decoder.
It parses each shared file once per model load and keeps the parsed text for reuse.
Each package gets one list of declarations. The lists share the same string data.
Duplicate declarations remain visible to exact comparison.

Tests cover growth beyond the old limits.
They also check shared reads, separate package lists, and the retained checks.

<!-- go-api implementations/go/internal/app/processing 6732792a31ff6699ea8eab24dcf5c788ab3aa6929a98383c289af9b6e2698ed3 -->
<!-- go-api implementations/go/runtime/control 782ee9f4bd33599f1663f9ba97aa9f7a4b18278b4d66761a5ef587fcb7621709 -->
<!-- go-api implementations/go/runtime/httpapi dab02a47e28cfa777cdbc6a19cb3fda2c729687e5f8dccbf000d7f66c43ef77f -->
<!-- go-api implementations/go/runtime/archive 91be19db4a58b31721074dad70b5244750b12e5af8c19c26dc3da96a1a956024 -->
<!-- go-api implementations/go/runtime/release e7ba82044fa9421f0b82dea5f3dc7a6274ef1148d9eb51920ba35ee4c18a0437 -->
<!-- go-api implementations/go/cmd/raes dd92019f9ac35814436893305a3163d7a7ce002936e9c6037a734e820cc1c2fa -->

## Governed participant reads

`OwnerDescription.ParticipantViewsGoverned` reports whether the runtime has a crossing-policy resolver.
The HTTP host cannot override this owner-issued fact.
Participant reads that commit crossing evidence use the effect lane and its mutation deadline.
Legacy projections use the independent read lane.

The HTTP identity implements the existing typed participant-audience binding interface.
Each binding comes from the copied host configuration.
The runtime checks the participant, audience, evidence, and revision before disclosure.
The adapter retains each read's idempotency key and successful-read audit.
