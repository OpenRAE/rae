# Issue 1792 runtime store preflight

This note records design guardrails for the checkout at `6bffe0b622`, which
includes #1791. It applies [ADR-104](adrs/adr-104-runtime-control-plane-architecture.md),
[ADR-113](adrs/adr-113-reusable-execution-machinery.md), and the
[runtime split decision](issue-1891-runtime-repository-boundary.md).

## Runtime authority and atomicity

- Build on `runtime/control.Options.Store` and the existing consumer contract in
  `runtime/provider`. Each backend implements `AtomicStore`. `Store` describes
  the underlying operations. Compose the matching `OwnerLease` for durable
  stores. Use `runtime/profile.NewStoreCapabilities` and `RequireCapabilities`.
  The memory store declares ephemeral state and enforces single in-process
  admission. SQLite and PostgreSQL declare durability and ownership leases.
  A PostgreSQL namespace admits one owner
  and binds one target and run. P2 still needs the authenticated host. P3 stays unavailable.
- Keep dispatch, retry permission, reconciliation, and shutdown in
  `runtime/control`. The stores supply atomic transactions and authoritative
  readback. Reuse `provider.IdempotencyClaimIdentity`, `ValidateIdempotencyReplay`,
  `ValidateNewClaim`, `ValidateInvocationTransition`,
  and `ValidateIdenticalDecision`. Use the same invariant checks for all three
  stores. Apply checks against the current state inside the lock or transaction.
  Keep SQL binding and transaction behavior specific to each database.
- Lookup of an exact retry comes before checks that apply only to a new claim.
  Bind every claim to immutable actor, authorization scopes, target, run, kind,
  and request commitment. A claim key alone grants no authority. Enforce
  uniqueness and check the stored record against its indexed columns on lookup
  and admission. Commit terminal state, audit, and any snapshot change together.
  Replay of a completed commit checks the exact record, revision, snapshot, and
  audit. An operation-only commit preserves the snapshot and revision. Compare both revision and
  relevant history heads for participant transitions. Preserve history prefixes,
  invocation consumption and reservation, decision identity, and the effect-stop marker.
- `control` checks `Options.Lease` before `Store.AdmitRuntime`. Acquire a live lease
  through the matching store before composition. Bind scope before startup
  recovery. An unrelated lease must never authorize a store. Reject partial
  scope metadata and changed scope. Reuse
  `provider.RuntimeStoreDigest` and keep identity stable across reopen. Keep lease
  identity, owner generation, snapshot revision, and operation history distinct.
  `Store.Close` leaves lease release to the existing drain and shutdown path.
- Tie failed-open cleanup to the same ownership transfer. `control.cleanupFailedOpen`
  closes its adapter. It does not generally close the supplied store and lease.
  Composition must handle refused startup without leaking either resource or
  releasing the lease while a timed-out startup call can still use the store.
- PostgreSQL establishes its owner generation before any recovery transaction.
  The Python memory and SQLite stores advance their execution generation on
  `AdmitExecutionGeneration`. Go calls that method after recovery for configured
  operation providers. Define the generation lifecycle explicitly in the design
  check so fencing covers startup and admission does not increment twice.
- Use `runtime/execution` and `control.storeCall` for runtime budgets and capacity.
  Apply context cancellation and database lock and statement budgets at the driver
  boundary. A deadline or lost acknowledgement can leave a committed write.
  Preserve the existing readback and poison behavior when the runtime cannot
  prove the outcome. A database fence rejects stale state writes. External effect
  fencing remains the backend's responsibility.

## Storage and trust boundaries

Use Go-owned format markers and versions for both databases. Check the format,
required tables and constraints, scope, and integrity before admitting existing
state. Refuse foreign, damaged, and unsupported stores. Bootstrap only an empty
store under the ownership boundary. A new filename must not silently open an
empty Go store in an occupied Python store directory. Keep a version seam in
private storage metadata for a future Go-only format change.

| Boundary | Guardrail |
| --- | --- |
| Actor and scope | `control.Identity`, `Authority`, worker grant checks, and actor-bound readback remain the authority for requests. SQL roles and namespaces govern database access. A configured role or namespace grants no runtime actor authority. Preserve the CLI target-name normalization and `run:<id>` grammar. Python `PlanScope` limits the identifier to 128 ASCII characters and a closed character set. The current Go reference check is broader. |
| Records and snapshots | Reuse `contract/binding`, `contract/admission`, and the runtime snapshot and result checks. Use `provider.OperationRecord` and `RuntimeDecision` codecs for sealed payloads. Validate stored text and structure, then join keys, scope, hashes, row projections, histories, and revisions. Use `base/ingress`, `base/canonjson`, and `base/digest` for bounded decoding and integrity. Preserve narrower carrier limits, the durable depth ceiling of 128, the 256-character printable ASCII retry key, the signed 64-bit revision ceiling, and the `2^53-1` generation ceiling. Reject exhaustion before changing state. Keep memory reads and writes detached. |
| PostgreSQL configuration and credentials | Keep typed operator input and explicit driver settings. Preserve host length and character checks, bounded database and role identifiers, port `1..65535`, and the positive millisecond budget ceiling `2147483647`. Keep `verify-full` as the default. Preserve the explicit options `verify-ca`, `require`, and `disable`. Validate and quote namespaces on every connection. Exclude reserved `public`, `information_schema`, and `pg_` names from explicit namespaces. Keep the optional namespace separate from the target and run. Pass configured secrets directly to the driver. Keep passwords out of command arguments, child environments, rendered DSNs, audit, logs, and diagnostics. |
| PostgreSQL ownership | Bootstrap explicitly under the same advisory lock key used for runtime ownership. Pin the session holding the lock. Derive lock identity from the database and namespace, independent of the client role or endpoint spelling. Check the persisted generation within every transaction that can race owner replacement. Cover the lock loss window between checking ownership and committing. Keep PostgreSQL state independent of Temporal's database and history. |
| Local files and host | Enforce the one-worker gate for `WEB_CONCURRENCY` and `UVICORN_WORKERS`. Use the same filesystem and lease checks for runtime and maintenance. Protect directories, the database, sidecars, temporary copies, and lock files. Preserve effective ownership, private modes, regular file types, and identity checks. Refuse symlinks, Windows reparse points, and unsafe hard links. Account for pathname replacement across SQLite opens and for OS lock lifetime. Use the `sdl/module` rooted file and lock code as a pattern without importing that domain or inheriting its platform constraints. |
| SQLite engine | Keep WAL, full synchronization, foreign keys, bounded busy waits, and `quick_check`. Set connection-local controls on every connection. Keep a snapshot and its revision in one read view. Use an engine-consistent copy that includes committed WAL data. A copy of the main file alone can omit committed state. |
| Faults, logs, and audit | Use [ADR-116](adrs/adr-116-shared-exceptions-and-operational-logging.md), `base/fault`, provider error identities, and the existing `internal/base/logrecord` pattern. Keep logging at the owning boundary and avoid a private dependency on `rae` after extraction. Classify corruption, stale state, invalid inputs, and unavailable storage at their boundaries. Keep paths, database queries, connection details, secrets, and retained values out of the outward error and log fields. The actor-bound audit is persisted with the change and is separate from operational logs. |

SQL columns may index sealed payloads. They must agree with the payload on reads.
Keep revisions in exact integer storage. Encoding revision metadata through a
floating-point JSON number can lose valid revisions above `2^53-1`.
Caches and history projections are derived and can publish only after commit.

Keep the core's existing request commitment compatibility behavior. Old record
fixtures exercise that behavior without granting permission to import Python data.

Preserve bounded append and exact committed change ordering from #1373. The Go
consumer does not yet expose Python's optional change cursor. Keep cursor
semantics within the store unless a concrete Go caller needs that interface.
Account for rollback, deduplication, and invalid cursors in the regression evidence.

## Offline maintenance and command parity

Use the SQLite store's ownership and validation path for `check`, `backup`, and
`restore`. Check and backup require an existing store and exact scope. They must
leave the runtime generation and effect-admission state intact. Restore admits
the backup and the existing destination under the applicable path and scope
checks. Publish via a private destination-side working file. Keep default
refusal atomic against competing publishers.

Honor explicit `--replace` and reject source aliases and stale sidecars. Close
both copy connections on every path. Keep published backups standalone. Sync
files and directories, keep the prior durable copy, and hold the lease if
rollback cannot be proved. Use `base/clock.Clock` for the retained copy's timestamp.

Persist stopped effect admission in the restored image before publication. An
older backup can omit grants whose external effects still exist.

Follow the [CLI reference](../public/api/cli.rst) and `raes_cli/runtime.py`
for path order, required flags, and `--replace`. Success uses stdout and exit
`0`. Store refusal uses stderr and exit `1`. Keep usage errors on the CLI
parser path. Preserve the entry point's unexpected-failure exit `70`.

The current corpus captures `exit_code` and `stdout`. Assert the fixed
`control-plane-store-<operation>-failed` stderr label separately. The Python
maintenance result's `operation` and `outcome` fields are distinct from the
CLI's fixed text.

Use the #1825 command and stream boundary for #1797 to compose. HTTP admission,
caller authentication, and transport error envelopes stay with the HTTP host.
At this revision the combined Go command tree is pending. Exercise the same
runtime command code through the corpus runner and the command boundary.

Use [the existing parity harness](issue-1778-parity-corpus-design.md) and its
runner inventory. The store cases carry logical setup instructions. Create
fresh Go stores for those cases and run their setup commands. Compare the
recorded outputs without converting a Python file, bypassing validation, or
relaxing the corpus comparison. Keep paths contained in the test root.

## Verification and ownership

Use one contract suite parameterized by a store factory, its declared
capabilities, and the operations for reopen and owner loss. Keep platform and
database integration tests beside that suite. Map Python store checks and
issue-named regressions to Go evidence. Include crash and lease cases
(#1092, #1179–#1184), lost acknowledgement and invocation limits (#1362), and
history and rollback (#1373). Include durable record failures (#1630 and #1678),
tampered indexes (#1689), workflow recovery (#2041), and namespace isolation
(#2044). Include restore and backup failure paths (#1186 and #1710).

Run the PostgreSQL contract against the digest-pinned service in
`.github/workflows/ci.yml` `runtime-supervision`. Keep the Python lane through
cutover. Use the current
artifact lock, Go module lock and verification inventory, `.golangci.yml`, and
canonical CI gates for production dependencies. No Go SQL driver is admitted
for this runtime layer yet. Evaluate SQLite backup and cancellation, platform
support, CGO, licensing, and supply-chain impact before declaring driver imports.

Declare the final package, imports, external entries, and API in
`implementations/architecture.json` and the applicable API declarations. Pass
`archcheck -design` before writing Go code. The current parity layer has no
runtime dependency. Account for any new runner edge in that same check, with
no reverse dependency from authoring or contracts. Keep local verification
targeted and run full, mutation, fuzz, and regression suites in CI. Use the
canonical `exhaustive-mutations` input when mutation evidence is required.

#1894 moves the stores and maintenance with runtime. Keep public schemas,
SDL, Python, and the cutover behavior outside this change. Legacy JSON import,
Python SQL migrations, cross-language restore, new persistence backends,
distributed ownership, and a second command tree are outside its scope.
