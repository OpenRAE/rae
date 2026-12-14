# Replace the ledger driver

Issue: [#2137](https://github.com/OpenRAE/rae/issues/2137).
Source revision: `d5d39c574548a5c19a8fe4ff30bd692fac37c4e3`.
This note gives design rules.
It does not describe shipped behavior or give an implementation plan.

## Decision and required checks

Keep `PostgreSQLControlPlaneStore` as the provider.
Use a maintained synchronous DB-API driver.
Evaluate `pg8000==1.31.7` as the first candidate.
Its published interface and dependency metadata support that choice.
The checks below remain necessary.

ADR-104, ADR-116, ADR-036, ADR-117, and the [namespace design](issue-2044-postgresql-ledger-design.md) already govern the boundaries.
No new ADR is needed.
The Psycopg examples in that design become historical mechanics.
Its isolation and ownership rules still apply.

Published dependency metadata gives this candidate closure:

| Distribution | Version evaluated | Declared license | Dependency edge |
| --- | --- | --- | --- |
| [pg8000](https://pypi.org/pypi/pg8000/1.31.7/json) | 1.31.7 | BSD-3-Clause | `python-dateutil>=2.8.2`, `scramp==1.5.0` |
| [Scramp](https://pypi.org/pypi/scramp/1.5.0/json) | 1.5.0 | MIT-0 | `asn1crypto>=1.5.1` |
| [python-dateutil](https://pypi.org/pypi/python-dateutil/2.9.0.post0/json) | 2.9.0.post0 | Apache-2.0 or BSD-3-Clause | `six>=1.5` |
| [asn1crypto](https://pypi.org/project/asn1crypto/1.5.1/) | 1.5.1 | MIT | No runtime dependency reported by its project documentation |
| [six](https://pypi.org/project/six/1.17.0/) | 1.17.0 | MIT | No runtime dependency reported by its project documentation |

These declared licenses are permissive.
This table does not approve unexamined package contents.
Check the resolved versions, shipped licenses, bundled material, and notices before final driver selection.
Check the whole installed dependency set, including unchanged dependencies.
Do this before claiming the distributed extra satisfies a permissive-library policy.

Keep legal notices verbatim.
Metadata permits Python 3.14.
Tests on that interpreter must prove compatibility.

This review read the issue, repository code, driver documentation, and dependency metadata.
Network restrictions blocked wheel downloads and access to the tagged driver source.
Review package contents and test the live driver before delivery.

## Module ownership and reuse

Module names below belong to `implementations/python/packages/raes_runtime/` unless another package is named.

| Concern and canonical owner | Required boundary |
| --- | --- |
| Public storage: `control_plane_store.py`, `control_plane_profiles.py`, `control_plane_store_compatibility.py` | Keep store methods, capability admission, and atomic terminal commits. Expose no driver types through the published backend protocol. |
| Provider: `control_plane_store_postgresql.py` | Keep settings, connection ownership, and admission here. Own transactions here too. A small SQL/session helper stays private to this provider. Limit it to the operations this store needs. |
| SQL mechanics: `control_plane_store_postgresql_mutations.py`, `control_plane_store_postgresql_projection.py`, `control_plane_store_postgresql_schema.py` | Use DB-API cursors. Close resources on all exits. Do not copy domain logic into another store. |
| History: `control_plane_store_history_rows.py`, `HistorySQLConnection`, `HistorySQLRows`; projection `HistoryConnection` | Keep the existing narrow history interface and fixed SQL translation. Do not introduce a general SQL translator. |
| Decisions: `runtime_decision_store.py`, `SQLRuntimeDecisionStoreMixin`; `runtime_decisions.py` | Keep append-only identity checks, decision-cut comparison, and the PostgreSQL decision-table lock. Type changes or a private connection seam must leave SQLite and memory behavior unchanged. |
| Durable values: `control_plane_store_local_codec.py`, `control_plane_store_records.py`, `control_plane_store_claim_columns.py`, `control_plane_store_snapshots.py` | Reuse canonical JSON, bounded decoding, and digests. Keep record reconstruction, durable-key checks, claim-column agreement, and snapshot validation. Do not add a second DTO or payload validator. |
| Domain invariants: `control_plane_store_revision.py`, `inject_claims.py`, `operation_ledger_transactions.py`, `operation_invocation_ledger.py` | Keep revision checks, scoped idempotency, and inject replay. Keep supervisory cuts and reservations. Write snapshot, record, and audit in one transaction. |
| Runtime identity: `runtime_resource_ownership.py`, `ledger_identity`; `runtime_decisions.py`, `runtime_store_digest` | Keep legacy and named identity tuples exactly. Driver, TLS context, credentials, and certificate rotation must not change durable ledger identity. |

Keep optional imports lazy and driver annotations out of shared runtime imports.
Use the existing protocols where they fit; do not broaden them into a database framework.
A private helper can normalize rows and own transactions without impersonating Psycopg's public `Connection` API.
It must use the driver's documented DB-API operations, not private connection or socket fields.
Keep existing package dependency directions and structural checks.

## Security and configuration layers

The trusted host gives settings to the provider.
The admitted runtime uses that provider to access the ledger over TLS.
Decoded state returns through the existing integrity checks.
The driver introduces no service, public route, or new trust authority.

| Layer and canonical gate | How the design satisfies it |
| --- | --- |
| Host configuration: `PostgreSQLStoreConfiguration.__post_init__`, `_require_connection_configuration`, `_require_namespace`; `require_budget_ms` | Keep typed settings fixed and bounded. Port and budgets remain exact integers. Keep the closed TLS-mode set. Check new transport settings before connection. Reject conflicts; never silently weaken settings. |
| API authentication: `ControlPlaneSecurityConfig`, `_require_principal_shape`, `control_plane_api/_auth.py`, `control_plane_plan_authorization.py` | Keep principal shapes, roles, target/run scope, subject bindings, and plan checks. Only the trusted host selects endpoint, namespace, credentials, and TLS policy. A database login grants no runtime authority. |
| Secrets and operating system | Keep passwords as `SecretStr`, unwrapped only for the driver call. Use Python arguments, never a URL, shell, or process argv. Keep credentials and key passphrases out of subprocess environments and workflow payloads. Keep them out of logs, audit, and errors too. Hosts load protected client keys into the standard TLS context. |
| Environment and configuration shapes | No ledger CLI/env-binding schema exists to extend. Add no SDL field, free-form options map, or second settings model. Explain how hosts replace libpq environment variables, password/service files, and default certificate paths. Use explicit host settings. Never assume pg8000 reads libpq inputs. |
| TLS: standard `ssl.SSLContext` and the provider connection boundary | Apply the mode rules below to every connection, including bootstrap and the owner lease. The default must continue to verify the server identity. |
| SQL names and namespace binding: `_connect`, schema bootstrap | Quote names with `pg8000.native.identifier` if selecting pg8000. Bind values as parameters. Set the selected schema followed by `pg_temp`. Keep implicit `pg_catalog` precedence. Keep no `$user` or public fallback for named stores. |
| Persisted schema and integrity | Keep private schema version 5 and all stored objects. Keep payload text/digests and supported reopen paths. Reuse table/column checks and reconstruction validators. The driver change needs no published schema or publication record. |
| Error envelopes: `raes_contracts.errors`, `control_plane_api/_responses.py`; ADR-116 | Keep integrity, conflict, revision, and operational errors distinct. HTTP details remain fixed. CLI, MCP, and Temporal boundaries must not expose driver messages or server error dictionaries. |
| Observability: `raes_contracts.operational_logging`, `docs/develop/exceptions-and-logging.md` | Reuse value-free logging at the handling boundary. No new logger setup or duplicate logging. Driver notices, SQL parameters, raw payloads, environment maps, and exception text are not safe diagnostics. Logs do not replace ledger audit evidence. |

Put the transport seam on `PostgreSQLStoreConfiguration`.
An optional host-created `ssl.SSLContext` supports private CAs and client certificates.
Keep the existing `sslmode` parameter as the policy authority.
Use system trust when no custom context is supplied for verification modes.
Document this trust-store change explicitly.

Certificate rotation must require no edits to canonical configuration or CI scripts.
The host must not mutate a shared context during use.
Check its policy at construction and before connecting.
A frozen dataclass does not freeze an `SSLContext`.

| Existing mode | Required transport behavior |
| --- | --- |
| `verify-full` | Require TLS, `CERT_REQUIRED`, and hostname verification against the configured host. Reject a weaker supplied context. |
| `verify-ca` | Require TLS and `CERT_REQUIRED`; hostname checking is optional. Reject a context that skips chain validation. |
| `require` | Require TLS without promising server identity validation. A supplied context can enforce stronger checks. Never pass the driver's fallback-enabled default. |
| `disable` | Explicitly disable TLS. Reject a supplied TLS context as contradictory configuration. |

pg8000 documents plaintext fallback when `ssl_context=None`.
The provider must never pass that value for a TLS-required mode.
See [pg8000 connection documentation](https://pypi.org/project/pg8000/1.31.7/#connect-to-postgresql-over-ssl).
Use [Python's TLS context interface](https://docs.python.org/3.14/library/ssl.html#ssl.SSLContext) for trust and client-certificate loading.
Document [libpq's certificate and `require` conventions](https://www.postgresql.org/docs/17/libpq-ssl.html), including implicit CA validation when a root file exists.
Do not silently remove verification that an existing deployment obtained through those conventions.

Database grants remain separate from schema selection.
Keep untrusted roles from creating ledger objects.
Keep invoker trigger functions with their bound search path.
Keep explicit operator bootstrap.
No admission-time database, role, or schema provisioning belongs here.

Ledger TLS authenticates the database peer.
It does not set HTTP proxy identity or Temporal transport policy.

## Transaction and driver traps

Use the standard [DB-API transaction and cursor interfaces](https://peps.python.org/pep-0249/).
Do not assume connection or cursor context managers commit transactions.
Do not assume `execute()` returns a cursor.
Keep explicit commit, rollback, and close on all exits.
This includes interrupts and failed connection setup.
Cleanup must not hide the original error.

Outer transactions commit once after the complete ledger operation succeeds.
Nested scopes use PostgreSQL savepoints, never inner commits or rollback of unrelated outer work.
This matters in schema initialization and `SQLRuntimeDecisionStoreMixin._decision_transaction()` inside `_connection()`.

An inner failure must support rollback to its savepoint.
An outer failure must undo released inner work.
See [PostgreSQL savepoint semantics](https://www.postgresql.org/docs/17/sql-savepoint.html).
Publish `_pending_snapshots` to `_snapshot_cache` only after confirmed outer commit.
Discard pending state on failure.

An unknown commit outcome must fail closed through existing recovery.
Do not automatically replay side effects.

Normalize result rows at the provider boundary if retaining the existing tuple contract.
The documented pg8000 examples return lists.
`(True,)`, `(None,)`, version-set membership, and owner-generation comparisons currently assume tuples.

Keep `None` for absent rows and retain cursor iteration.
Keep integer revisions/sequences, booleans, and text payloads.
Decision claims need meaningful `rowcount` values.
Do not change stored JSON into driver-specific JSON objects.

Keep `%s` value binding; never change module-global `paramstyle` in a shared process.

Keep connection, statement, and lock budgets independent.
Convert milliseconds with care.
Do not copy Psycopg's keyword names.
Do not treat a connect timeout as the statement deadline.

Apply the server-side statement and lock limits before ledger access on every session.
Verify the driver's socket timeout lifetime, TLS/authentication timeout coverage, and stalled-peer behavior.
A short connect budget must not unexpectedly shorten a longer statement budget.

Use documented driver options and standard socket APIs if needed.
Do not mutate private sockets or add a timeout thread.
The [PostgreSQL client defaults reference](https://www.postgresql.org/docs/17/runtime-config-client.html) defines server deadline and search-path behavior.

Keep the dedicated autocommit owner session and exact advisory-lock keys.
Keep serialized assertion/close, the namespace-local generation fence, and bootstrap exclusion.
Do not put the lease through transaction pooling or reconnect a lost lease automatically.
Transactions continue to use separate connections.
pg8000 advertises thread-safety level 1.

Test the existing serialized owner-session access across host threads with the pinned driver.
Do not infer Psycopg's concurrency guarantees or remove concurrent access from the store contract.
If the candidate cannot support the required use, reject it.
A new worker design is outside this change.

Match corruption by SQLSTATE at the existing `refuse_corrupted_ledger` boundary.
`XX001` and `XX002` remain `EvidenceIntegrityError`.
Keep the distinction between missing tables/columns and storage that was never initialized.
Check the shape of the driver's error metadata before reading its SQLSTATE.
Unknown or malformed metadata must not become an integrity failure.

Never parse server message text or label every database error as corruption.
Keep other failures and their causes distinct.
This includes serialization, timeout, authentication, and unavailable service.
Any translation to `OperationalError` belongs at the owning dependency boundary, not in every cursor helper.
Decide how existing non-corruption propagation tests apply to the new driver.
Do not broaden catches to make them pass.

## Repository delivery and evidence boundaries

Reuse these canonical artifacts and checks:

- `implementations/python/pyproject.toml` and `uv.lock` own the optional `distributed` extra and product dependency resolution.
  At the inspected revision, the project declares Psycopg 3.3.10 while its lock and smoke closures select 3.3.9.
  Treat these as separate inputs that must agree after replacement.
- `tools/generate_python_closures.py` owns generated smoke requirements and wheelhouse manifests in `implementations/tooling/python/smoke/`.
  Regenerate all affected platform closures; do not hand-edit hashes or leave Psycopg in a released installed environment.
- `implementations/tooling/profiles/development-profiles.json`, `implementations/tooling/schemas/profiles.schema.json`, `tools/python_closure_profiles.py`, and `tools/python_closure.py` own admitted sources and isolated installations.
  Preserve their closed environment shapes, frozen locks, and artifact validation.
- `tools/nox_support/compatibility_lanes.py`, `.github/workflows/ci.yml`, and `.github/workflows/canonical-verification.yml` own compatibility and native tests.
  Reuse `postgresql_ledger_fixtures.py` and the PostgreSQL image pin in `implementations/tooling/artifacts.lock.json`.
- `THIRD_PARTY_NOTICES.md`, `implementations/python/hatch_build.py`, `tools/release_evidence*.py`, and `.github/workflows/release-please.yml` own shipped notices and release evidence.
  Check wheel and sdist notices, installed metadata, dependency inventory, and normal release qualification together.
  Reuse `tools/release_evidence_sbom.py` to reconcile wheel metadata, reviewed locks, and observed packages.
  A developer environment's package list is not the shipped runtime inventory.
  Use a consumer-visible `fix:` release classification; do not edit the version or `CHANGELOG.md` manually.
- `docs/migration/runtime-lifetime.md` and `docs/public/guides/supervised-execution.md` own host migration guidance.
  State the driver/license, explicit trust and credentials, loss of implicit libpq configuration, and unchanged ledger data.
  Follow the documentation style guide and explicit-path `docs-prose` checks.
- `.ground-control.yaml`, `.gc/plan-rules.md`, and `tools/check_repo_policy.py` retain policy authority.
  Issue #2137 supplies no requirement UID; do not invent one.

Build on configuration/admission tests in `test_issue_1362_postgresql_store.py` and namespace tests in `test_issue_2044_postgresql_namespaces.py`.
Reuse integrity tests in `test_issue_1678_cycle2_store.py`, `test_issue_1435_profile_clause_verification.py`, and `test_issue_1689_operation_claim_columns.py`.
Keep native history, decision, resource-ownership, experiment, and process-loss witnesses from issues #1373, #1629, and #1362.
Driver-shaped mocks alone cannot prove transaction, TLS, or session-lock behavior.

The current native fixture uses `sslmode="disable"`; it supplies no TLS acceptance evidence.
Use the established `cryptography.x509` certificate-fixture pattern from `test_issue_1479_oci_anonymous_token.py` for disposable test identities.
Native TLS witnesses must cover trusted hostname/client certificate success, wrong hostname/CA, missing or rejected client credentials, and a server refusing TLS.
Verify the server's client-certificate policy.
A call to `load_cert_chain()` does not prove that the server required or checked the certificate.

Bind fixture services to loopback, restrict temporary key permissions, and keep test credentials disposable.
Do not use production files or create a PostgreSQL wire-protocol test server.

Required native evidence also covers lock/statement expiry, connection failure, nested rollback, failed commit/cache behavior, concurrent claims, namespace decoys, fencing, and restart recovery.
Run the selected witnesses against the installed wheel with the distributed extra on Python 3.14.
Prevent source-tree imports from substituting for installed packages; reuse the existing isolated-consumer pattern in the compatibility lane.
Assert the absence of both Psycopg distributions from installed metadata and dependency inventories.
Use targeted mutation checks for removed TLS enforcement, rollback, fencing, and corruption translation.
Local checks remain targeted; integration, full suites, and full policy lanes remain in CI/CD.

## Non-goals and anti-patterns

No SQLite or memory behavior changes, ledger-format migration, portable schema change, backend protocol change, or Temporal-history database change belongs here.
No ORM, driver registry, general Psycopg compatibility layer, parallel exception hierarchy, credential resolver, or second migration framework is needed.
Do not add automatic retries, plaintext fallback, local-store fallback, automatic failover, multi-writer semantics, or a stronger availability/profile claim.
Do not conflate TLS identity, database roles, ledger namespaces, runtime scopes, and API authorization.
No new hosting, service, external processing, or publication is authorized by this preflight.
