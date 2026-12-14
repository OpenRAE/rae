# PostgreSQL ledger driver

Issue: [#2137](https://github.com/OpenRAE/rae/issues/2137).
This document explains the driver boundary of the PostgreSQL ledger.
The [preflight](issue-2137-postgresql-driver-preflight.md) gives the binding guardrails.
The [namespace design](issue-2044-postgresql-ledger-design.md) keeps its isolation and ownership rules.

## Driver selection

The ledger uses `pg8000==1.31.8` through its DB-API 2.0 interface.
Version 1.31.8 is the current maintained release; it corrects a `COPY FROM` regression in 1.31.7.
The ledger does not use `COPY`.
The driver is pure Python and supports Python 3.11 and later.

The installed `distributed` extra resolves this driver closure:

| Distribution | Version | Shipped license file |
| --- | --- | --- |
| pg8000 | 1.31.8 | BSD 3-Clause |
| scramp | 1.5.0 | MIT No Attribution |
| asn1crypto | 1.5.1 | MIT |
| python-dateutil | 4.0.0 | Apache 2.0, or BSD 3-Clause for earlier contributions |
| tzdata | 2026.5 | Apache 2.0 |

The `uv.lock` file and the generated smoke closures record the exact versions and hashes.
The Temporal closure of the same extra is unchanged.

## Components and contracts

`PostgreSQLControlPlaneStore` keeps the settings, admission, owner lease, and transaction ownership.
`control_plane_store_postgresql_configuration.py` owns `PostgreSQLStoreConfiguration`.
`control_plane_store_postgresql.py` exports it from its existing import path.

`control_plane_store_postgresql_session.py` is private to the provider.
Its interface is `open_ledger_session()`, `PostgreSQLLedgerSession`, and `ledger_sqlstate()`.
`PostgreSQLLedgerSession` satisfies the existing `HistorySQLConnection` protocol.
It returns tuple rows, owns explicit transactions, and closes the driver connection.
It is not a general database or Psycopg interface.

Each session runs the driver in autocommit mode.
`transaction()` sends `BEGIN` and `COMMIT` at the outer level.
Nested scopes use `SAVEPOINT`, `RELEASE SAVEPOINT`, and `ROLLBACK TO SAVEPOINT`.

A scope that exits with an exception rolls back its own work.
An outer rollback also removes the work of released inner scopes.
A scope that exits normally after a failed statement rolls back and raises `OperationalError`.
Thus an aborted transaction never reports a commit.

The store publishes a pending snapshot to its cache only after a confirmed outer commit.
A failed or unknown commit discards the pending snapshot and propagates the driver error.

Values bind as `%s` parameters with the driver's default `format` style.
A session refuses a process that changed the driver's module-wide parameter style.
Schema names use `pg8000.native.identifier()`.
The ledger format, schema version 5, advisory lock keys, and ledger identities are unchanged.

## Connection deadlines

The provider opens the TCP socket with `socket.create_connection()` and the connection deadline.
It passes that socket to the driver through the documented `sock` option.
Thus the connection deadline bounds the TCP connection, TLS handshake, and authentication.

After authentication, the provider sets the read deadline of the live socket.
That deadline is the statement deadline plus the connection deadline.
Thus a short connection deadline never shortens a statement.
A stalled peer fails after that deadline.

The server enforces the statement and lock deadlines from startup parameters.
These parameters apply before the first ledger statement on every session.
The provider keeps exact millisecond values.

## TLS

The provider creates one `ssl.SSLContext` for each connection.
It records the TLS socket that the driver creates from that context.
It uses only standard `ssl` and `socket` interfaces for this.
The configuration supplies certificate and key files, not a context object.
A shared host context cannot expose its TLS socket without a change to that host object.
File settings also give certificate rotation: each new connection reads the current files.

| `sslmode` | Transport behavior |
| --- | --- |
| `verify-full` | TLS is necessary. The server certificate must chain to the trust anchors and match `host`. |
| `verify-ca` | TLS is necessary. The server certificate must chain to the trust anchors. |
| `require` | TLS is necessary. With `sslrootcert`, the certificate chain is verified, as in libpq. |
| `disable` | No TLS. TLS file settings are refused. |

`sslrootcert` selects the trust anchors.
Without it, the verification modes use the system trust store.
`sslcert` and `sslkey` give the client certificate and must occur together.
`sslpassword` decrypts a protected key and stays a `SecretStr`.

The provider never passes the driver's fallback value.
A TLS mode always gives an `SSLContext`, so a server that refuses TLS fails the connection.
Contexts use the Python client defaults with strict X.509 checks and partial chains.
The minimum protocol is `ssl_min_protocol_version`, TLS 1.2 by default.

`sslcrl` and `sslcrldir` give revocation lists and need server chain verification.
The context checks every certificate in the chain, as libpq does.
OpenSSL also trusts certificates in these locations.
Thus a revocation list file must hold only PEM revocation lists, and a directory must hold no hashed certificate names.
`ssl_min_protocol_version` is `TLSv1.2` or `TLSv1.3`.

The driver does not read libpq environment variables or files.
Passwords come only from `password`.
The provider refuses to connect when a libpq security input has no matching setting.
This prevents a silent loss of a host security policy.

| libpq input | Refused when |
| --- | --- |
| `PGSSLROOTCERT` or default `root.crt` | A TLS mode has no `sslrootcert` |
| `PGSSLCRL`, `PGSSLCRLDIR`, or default `root.crl` | The mode verifies the chain and has no revocation list setting |
| `PGSSLMINPROTOCOLVERSION` stricter than TLS 1.2 | `ssl_min_protocol_version` differs |
| `PGREQUIREAUTH` | Always |
| `PGCHANNELBINDING=require` | Always |
| `PGSERVICE` | Always |

pg8000 cannot refuse an authentication method or require channel binding before it sends a password.
A provider equivalent would need the driver's private protocol handler, which is outside this design.

## Errors

`refuse_corrupted_ledger()` changes SQLSTATE `XX001` and `XX002` into `EvidenceIntegrityError`.
`ledger_sqlstate()` reads the code only from a well-formed driver error field map.
Other driver errors propagate unchanged.
No message text is parsed.

A driver `InterfaceError` or a `FATAL` or `PANIC` server error closes the session.
The session then sends no rollback, because the server ends the transaction of a lost backend.
An owner check on a lost session raises `OperationalError`, because the server released the advisory lock.

## Data flows and trust boundaries

```mermaid
flowchart LR
    Host[Trusted host configuration] -->|endpoint, role, SecretStr password, TLS file paths| Provider[PostgreSQL store]
    Files[(Host trust anchors, revocation lists, and client key files)] -->|certificates, revocation lists, and key| Session[Ledger session]
    Provider -->|open session| Session
    Engine[Admitted engine and run contexts] -->|scoped operations and decisions| Provider
    subgraph Network[Network trust boundary]
        Session -->|TLS: server identity check, client certificate, SCRAM| Server
    end
    subgraph Database[PostgreSQL service trust boundary]
        Server[PostgreSQL server] --> Ledger[(Selected ledger schema)]
    end
    Server -->|tuple rows and SQLSTATE| Session
    Session -->|validated rows| Provider
    Provider -->|validated records| Engine
```

## Security

Assets are ledger records, snapshots, audit, decisions, owner generations, credentials, and client keys.

| Threat | Control | Verification |
| --- | --- | --- |
| A server impersonates the ledger | Verification modes require a trusted chain; `verify-full` checks the host name | Native wrong-CA and wrong-host tests |
| A required TLS connection uses plaintext | TLS modes always give a context; the driver fallback value is never used | Native refusal test against a plaintext server |
| A client connects without its certificate | The server requires a verified client certificate; tests read `pg_stat_ssl` | Native missing and foreign certificate tests |
| A libpq trust anchor is silently ignored | Refusal when libpq root inputs exist without `sslrootcert` | Unit test |
| A revoked server certificate is accepted | `sslcrl` and `sslcrldir` with full-chain checks; refusal of unread libpq revocation inputs | Unit handshake and native tests |
| A revocation list location adds a trust anchor | Refusal of certificates in revocation list locations | Unit tests |
| A host authentication policy is silently lost | Refusal of `PGREQUIREAUTH`, `PGCHANNELBINDING=require`, `PGSERVICE`, and a stricter unread TLS minimum | Unit tests |
| A stalled peer blocks the owner | Connection and read deadlines on the live socket | Unit stalled-listener test |
| A lost owner session keeps ledger access | A lost session closes; owner checks then report ended ownership | Native terminated-backend test and unit tests |
| A failed transaction reports success | Failed-scope tracking and explicit rollback | Native and unit transaction tests |
| A driver error is reported as corruption | SQLSTATE match on a well-formed field map only | Unit tests |
| Secrets leak | `SecretStr` values pass only as Python arguments | Existing configuration tests |

Residual risks: the system trust store accepts any public CA for `verify-full` without `sslrootcert`.
Operators that use a private CA must set `sslrootcert`.
The driver sends a password by the method that the server selects.
Only `verify-full` or `verify-ca` with trusted anchors authenticates the server before that step.

## Packaging and tests

`pyproject.toml`, `uv.lock`, and the generated smoke closures remove `psycopg` and `psycopg-binary`.
`THIRD_PARTY_NOTICES.md` gives the pg8000 notice.
The runtime supervision CI job runs the native ledger tests from the installed wheel with the `distributed` extra.
That job also checks that the installed environment has no Psycopg distribution.
A disposable PostgreSQL container from the pinned test image gives the native TLS server.

No ADR change is necessary.
ADR-113 already requires pinned dependencies and permissive licenses for this composition.

## References

- [pg8000 1.31.8](https://pypi.org/project/pg8000/1.31.8/): DB-API interface, `sock`, `ssl_context`, `startup_params`, and `identifier()`.
- [PEP 249](https://peps.python.org/pep-0249/): DB-API 2.0 cursors and transactions.
- [Python 3.14 `ssl`](https://docs.python.org/3.14/library/ssl.html): `SSLContext`, `create_default_context()` defaults, and `wrap_socket()`.
- [PostgreSQL 17 libpq SSL support](https://www.postgresql.org/docs/17/libpq-ssl.html), section 32.19: `sslmode` and root certificate rules.
- [PostgreSQL 17 certificate authentication](https://www.postgresql.org/docs/17/auth-cert.html) and [SSL TCP/IP](https://www.postgresql.org/docs/17/ssl-tcp.html).
- [PostgreSQL 17 client defaults](https://www.postgresql.org/docs/17/runtime-config-client.html): `statement_timeout` and `lock_timeout`.
- [PostgreSQL 17 SAVEPOINT](https://www.postgresql.org/docs/17/sql-savepoint.html) and [error codes](https://www.postgresql.org/docs/17/errcodes-appendix.html).
