# Architecture preflight for HTTP and the composed CLI

This note constrains [issue #1797](https://github.com/OpenRAE/rae/issues/1797).
It records a source review of `98e50ccc89f9aa38a9c9d2dbbc26adaa8e1f8429`.
It adds no code and does not establish that coding can start.
The service gaps below need exact public APIs before adapter code starts.

## Ownership and boundaries

The runtime owner supplies the HTTP adapter, runtime commands, root command dispatch,
and the combined `raes` executable.
It imports `command/authoring.Commands`, `Command`, and `Streams` for the authoring leaves.
Issue #2083 already supplies those leaves and `raes-mcp`.
The four blocking issues named by #1797 were closed when this review read them.
That status alone does not establish adapter coverage.

Keep the [public API boundary](issue-1825-public-go-api.md),
[repository split](issue-1891-runtime-repository-boundary.md), and
[authoring adapter design](issue-2083-mcp-sdl-commands-design.md).
Work stays in this checkout until the approved move.
Runtime alone will publish `raes`; `rae` alone will publish `raes-mcp`.
Do not introduce a reverse authoring-to-runtime import or a forwarding service.

Use `net/http` for HTTP and the already admitted `spf13/pflag` for CLI argument grammar.
The latter preserves options between operands, repeated options, `--name=value`, and `--`.
The executable owns process exit and root options.
It also owns log setup and shutdown.
Leaf commands retain their parsing, streams, output, and exit status.
No leaf calls `os.Exit`, changes the working directory, or replaces process streams.

The Go model allows adapter imports of app, runtime, contract, and base layers.
It does not permit direct adapter imports of processor, backend, or conformance layers.
An app package owned by runtime composes calls that need those owners.
Do not widen layer permissions to put composition or domain policy in route handlers.
Do not add a generic service dispatcher, repository layer, or parallel command framework.

## Required service seams

These are concrete gaps in the current public surface, not reasons to copy runtime logic.

| Boundary | Existing owner and required resolution |
| --- | --- |
| Wire plans to runtime commands | `control.PlanCommand` accepts a sealed `RegisteredPlan`. `RegisterPlannerProducedPlan` accepts a genuine `planning.ExecutionPlan`. A wire DTO is not such a plan. HTTP must match a submitted phase to planner authority retained by that runtime owner. It must not mint a plan handle from JSON. Preserve the exception only for plans that cannot cause effects. Operations, observation demands, materialization, augmentation, preparation, and inventory refresh require retained planner authority, even when the operations list is empty. Normalize only the provisioning `inventory_refresh` modifier when matching the registered plan, and preserve its requested value for dispatch. Refuse unauthorized documents with 403. Admission and matching belong with the runtime owner. |
| Worker RPCs | `ControlPlane.WorkerAuthority` and `execution.WorkerAuthority` already own claims, observations, control delivery, publication, and uncertain results. They use an exact `EngineReference`; HTTP receives operation IDs and binding DTOs. Resolve those inputs against retained owner state. Never invent generation, deployment, worker, or request-digest fields in the adapter. |
| Refusal audit | `ControlPlane.Audit` reads events. It cannot append them. `provider.Store.AppendAudit` owns that write. Give transport denials an audit path bound to the owner, with bounded work. Route handlers must not receive the store or create a transaction. |
| Host identity and profile | `ControlPlane` exposes neither its target nor its selected core profile. The HTTP constructor needs a trusted way to check both. Use owner-issued facts or runtime app composition that already holds the admitted settings. Caller assertions alone cannot prove a P1 core or bind credentials to it. |
| Additional reads and controls | Compare all 43 route entries with `ControlPlane`, `ParticipantService`, `WorkerAuthority`, `Liveness`, and `Readiness`. The current `ControlPlane` has no public operational-summary or workflow-timeout reconciliation method. Missing behavior needs its owner interface; a canned response is not a port. |
| Protected materialization archive | `control.MaterializationArchivePublisher` and `admission.AdmitMaterializationArchive` already define publication and admission. `runtime/conformance/probe_archive*.go` implements protected archive behavior for temporary probes. Its directory cleanup is unsuitable for a persistent run archive. Reuse an appropriately owned storage implementation rather than copy it into HTTP or create a second record schema. |

The Python reference for plan admission is `control_plane_api/_operation_routes.py`.
Its DTO conversion is in `control_plane_api_models.py`.
The worker reference is `_supervision_routes.py`; the Go authority is `runtime/control/worker_authority.go`.
Retain the distinction between schema-valid data, trusted planner provenance, authenticated authority, and committed execution permission.
None grants the others.

## Security and validation layers

Each layer below remains in scope even when its implementation is outside the adapter package.

| Layer | Required behavior and incumbent |
| --- | --- |
| Host configuration | Preserve `ControlPlaneSecurityConfig` checks from `control_plane_security.py`. Booleans must be booleans. Capacity and byte limits must be positive integers. Check distinct HTTP identity-header names that cannot alias `Authorization`. Reject empty or padded credential keys. Copy maps, roles, and subject bindings so callers cannot change authority after construction. |
| Principal shape and scope | Check configured identities against the published operation-context actor and scope bounds before serving. Preserve participant binding validation and scope derivation. Go uses `control.Identity`, `Authority`, and the runtime scope conventions; target references use `target:<name>`. Do not accidentally compare the Python target name with that prefixed reference. Preserve every scope, including controller and audience bindings, rather than reducing a principal to its first role. |
| Credential transport | Defaults admit no credentials and do not trust proxy identity headers. A presented invalid bearer token gets 401 without proxy fallback. Preserve UTF-8 token handling and full token-map comparison without an early match return. Proxy trust requires explicit host configuration and a proxy that removes caller identity headers. TLS and proxy deployment stay host responsibilities. |
| Route authority | Reuse the four reference authorities: public probe, administrative read, administrative mutation, and operator resolution. Each method/path has exactly one authority. Reads admit backend, operator, or auditor; mutations admit backend or operator; resolutions require operator. P2 credentials remain privileged administrative credentials. Audience or controller bindings do not make them participant-limited. |
| Composition | Construct a private, immutable route table and guard chain. Do not expose a mutable mux or middleware override surface. Any supported composition mutation must fail closed, as `_auth.py` and `control_plane_api_guards.py` require. OpenAPI and documentation routes cannot become runtime-state bypasses. |
| Request framing and bytes | Preserve `RequestSizeLimitMiddleware`. Its default limit is 1,000,000 bytes. It bounds streamed reads, accepts the exact limit, returns 413 on overflow, and returns 400 for invalid declared lengths. Check bytes independently of a declared length. A disconnect or incomplete body dispatches nothing. This guard precedes route execution even for probes or missing credentials. |
| JSON and transport binding | Reuse `base/ingress`, then the applicable `contract/validation` and `contract/admission` entry. Strict JSON routes retain 413 for ingress size failures and 422 for other ingress failures. Preserve each reference DTO's defaults, coercion, null/absent distinction, and unknown-field policy. Do not apply a blanket strict decoder to routes that used different binding rules. Detailed body-validation refusal follows authentication; unauthenticated callers still get the selected 401 or 403. |
| Contract and runtime admission | Generated `contract/binding` types are transport carriers, not proof of admission. Reuse published schema IDs, offline validators, defaulting, admitted values, and trusted owner contexts. Runtime keeps planner authorization, actor/target/run binding, participant crossing policy, idempotency, revisions, leases, and evidence checks. Never accept caller JSON as a trusted validation context. |
| Secrets and environment | Supply credentials through the host's approved secret channel, outside command arguments and URLs. Do not add a credential flag, environment dump, or new dotenv/config loader. No new environment-binding shape is needed for these adapters. Preserve inherited authoring flags through `command/authoring`; do not reinterpret secret references as values. Existing store credentials and TLS settings remain governed by `runtime/store/postgresql_config.go`. |
| Worker and profile configuration | `runtime/profile` owns profile declarations and capability checks. Explicit P2 requires an explicitly selected P1 core and all HTTP capabilities; `control` deliberately refuses P2 as a core profile. P3 stays unavailable. Preserve the single-worker check for `WEB_CONCURRENCY` and `UVICORN_WORKERS`, including non-SQLite HTTP compositions. Do not rely solely on the private SQLite check. |
| OS and protected storage | Reuse the store's lease, protected files, sidecar checks, and offline maintenance. Archive paths require safe run/artifact labels, contained roots, no symlink following, private directories/files, bounded reads, immutable publication, digest verification, and file/directory synchronization. `os.Root` containment alone does not establish all these properties. |
| Output and error envelopes | Reuse `base/fault` categories and `internal/base/logrecord`. Return fixed public labels. Never return cause text, rejected values, headers, paths, SQL errors, or stacks in an error. Add `Cache-Control: no-store` to every application response. This includes guard refusals and panic recovery. Preserve route-specific status mapping and revision headers. |

The HTTP path first bounds bytes and finds route authority.
It checks identity, binds input, admits contracts, checks runtime authority, and projects the committed result.
Size rejection precedes authentication.
Detailed validation errors do not.
Runtime authority guards provider calls and store writes.
The adapter never calls a backend or writes operation state directly.

Read authority does not imply a service call without side effects.
`control_plane_api_participant_retrieval.py` commits governed egress before disclosing a participant view.
That GET uses mutation admission and crossing evidence.
Only the legacy pure projection uses the read lane.
Preserve `X-RAES-Snapshot-Revision` from the exact state cut that produced each view, snapshot, or summary.
Do not fetch a later revision separately or encode a Go field-presence wrapper as a new response envelope.

## Bounded work and failure handling

Preserve `_offload.py` semantics without copying its Python executor structure.
Its lanes are effect (`max_pending_mutations`, default 32), control (4), read (8), and auth (4).
Rejection audits have a separate default bound of 8.
Saturation returns the fixed 503 capacity refusal with `Retry-After: 1`.
A single mutex around every HTTP call would block supervision behind a stalled effect.
Unbounded goroutines or queues would lose the admission guarantee.

Reuse `runtime/execution`, injected `base/clock` clocks, and `control.DefaultSupervision` budgets.
The HTTP call budget derives from execution, admission, and commit budgets.
The control, read, and auth lanes keep the reference's shorter ceiling.
Client cancellation does not prove that an effect stopped.
Once work owns a durable mutation, retain its reservation until settlement or recorded uncertainty.
Do not free capacity on client timeout while its callback still runs.

Shutdown stops admission, drains within the configured budget, and closes the owned plane once.
No transport retry may replay an effect or renew a claim's budget.

Expected errors use `fault.CategoryOf` and existing sentinel matching.
Do not create another exception hierarchy or collapse every failure to 409.
`_responses.py` supplies the common mapping; route families retain their deliberate exceptions.
For example, resolution and supervision hide forbidden operation existence with 404.
The indeterminate-resolution route retains its special 409 for other core refusals.
Unexpected failures produce a redacted 500 or CLI status 70.

Logs and durable audit events have distinct roles.
Audit failure cannot change an already selected refusal or dispatch a rejected request.
Use one bounded, value-free operational failure record when secondary audit fails.
Log messages must be constant.
`logrecord` escapes strings but does not remove secrets from arbitrary string attributes.

Configure the handler only at the executable or host boundary.
Check output encoding before committing response headers, and treat failed CLI output writes as unexpected failures.

## CLI reuse and extensibility

`runtime/store.RunMaintenance` already supplies `check`, `backup`, and `restore`.
Reuse its maintenance behavior, lease, conflict policy, and argument conventions.
It currently collapses maintenance errors and failed output writes to status 1.
Keep ADR-116's status 70 for unexpected failures when reusing this helper.
Do not hide the mismatch behind another parser or claim the helper satisfies the full boundary.

`raes conformance backend` currently calls the published fixture suite.
Use `conformance.Checker.CheckFixtures` through application composition, with `conformance.Fixtures` for overrides.
Do not substitute `runtime/conformance.Runner` and start live backend probes from this command.
Retain profile-load diagnostics, unreadable-fixture failure, JSON/text reports, and pass/fail exit status.

The profile ID remains a string loaded from the selected profile corpus, not a closed CLI enum.
That seam permits another published profile without editing the command.
Root override trees with the existing contained filesystem pattern.

The root composes leaf records by path and rejects collisions.
It preserves group help, root version probes (`--version`, `-V`), and case-insensitive `--log-level` choices.
The accepted design uses runtime executable metadata through `runtime/release`.
Do not introduce a second release-version constant or an authoring version accessor.
A new authoring leaf must compose through the public registry without editing a second hard-coded authoring registry.

HTTP setup takes an existing runtime owner, security settings, and optional profile.
Keep listener address, TLS, credentials, clocks, and runtime providers under host control.
The reference returns an app without starting a server.
This issue adds no `serve` command.

Represent route path, method, authority, transport binding, response policy, and OpenAPI metadata together.
Use that private description to register routes and check their inventory.
Do not create a generic endpoint language.
Another runtime route must not require edits to independent authority and OpenAPI inventories that can silently diverge.

## Verification boundaries and non-goals

The 43-entry authority matrix in `test_issue_1359_runtime_api_trust_boundary.py` is the route baseline.
The body boundary matrix is `test_issue_1091_request_limit_boundary.py`.
Also inspect the #1093 audit/saturation cases, runtime API tests, #1186 recovery cases,
and #1187 process-loss/profile/security cases for each affected behavior.
Preserve defect assertions in Go using ADR-123's regression naming and merge-base checks where applicable.
Keep expected outputs independent of the production route description.

`internal/parity/participant_http*.go` and `runtime_http.go` currently simulate transport around real runtime calls.
Their fixture authentication and response mapping do not establish production HTTP security.
Replay in-scope HTTP cases through the production handler and CLI cases through composed dispatch.
Retain only the recorder's defined projections, including volatile identifiers.
Never return stored expected output or keep a second HTTP implementation for parity.

Test `net/http` behavior that an in-process handler test misses: malformed framing, disconnects,
automatic HEAD handling, method refusals, path cleaning, redirects, and server-generated errors.
Do not silently replace JSON errors with `http.Error` text or broaden a GET route to HEAD.
Distinguish raw-server framing rejection from the application-level ASGI boundary when comparing the #1091 matrix.
Any unavoidable server-level difference needs explicit evidence and acceptance, not an unexplained skipped test.
OpenAPI must describe the same paths, methods, status codes, defaults, and payloads, using the existing published contract authority.
A JSON Schema contract is not itself a complete OpenAPI operation description.

Before code, declare exact packages, imports, exported identifiers, and external entries in `implementations/architecture.json`.
Update the applicable consumer declarations and API pins when a service seam changes.
Run `archcheck -design` on that model; this note does not substitute for the check.

Keep `.ground-control.yaml`, `.gc/plan-rules.md`, and ADR-123/124 in scope.
The host checks include `.github/workflows/canonical-verification.yml`, `.pre-commit-config.yaml`,
`implementations/.golangci.yml`, and `implementations/.gremlins.yaml`.
Keep the reviewed tools from `implementations/tooling/artifacts.lock.json`.
Schema publication rules and release ownership still apply.

Use the requirement-free route for this issue's current body, which lists no requirement UID.
Do not invent a UID from related test requirements.

Python remains the released reference until #1804.
Do not edit Python, published schemas, release versions, evidence baselines, or historical ADRs for this port.
Public guides must distinguish candidate Go behavior from the supported release.
No new auth system, participant-facing P2 access, multi-worker capability, persistence format,
deployment service, command name, flag, or repository transfer is authorized here.
Local verification stays targeted; full, mutation, fuzz, and integration suites remain in CI.
