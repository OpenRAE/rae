# Go control-plane stores

The runtime stores one authoritative state for each target and run.
The Go store format has version 1.
The format starts with a new ledger.
It refuses Python store files, unsupported versions, or incomplete metadata.

## Components and interfaces

| Owner | Interface | Responsibility |
| --- | --- | --- |
| `runtime/control` | `Options.Store` and `Options.Lease` | Authorize commands, supervise calls, reconcile interrupted operations, and drain before releasing ownership. |
| `runtime/provider` | `AtomicStore`, `LeaseProvider`, `OwnerLease`, and `OwnerBinding` | Define the consumer contract and validate native records, retry identity, and record transitions. |
| `runtime/store` | `NewMemory`, `NewSQLite`, `NewPostgreSQL`, `InitializePostgreSQL`, and `RunMaintenance` | Construct providers and run the offline SQLite commands. |
| `runtime/provider/providertest` | `TestStore` | Exercise each store against the provider contract. |

Memory uses an in-process lock.
SQLite and PostgreSQL use database transactions.
Each backend uses the same validation for scope, claims, revisions, history, and audit.

Durable stores supply an owner lease for composition with the control plane.
An active lease is necessary to admit a durable store.
The control plane checks that the supplied lease belongs to the durable store.
A P1 provider supplies `OwnerBinding` to give this confirmation before recovery.
A changed or closed lease stops store access.

Before successful control-plane construction, the host owns the store and lease.
A failed store admission closes its incomplete database resources.

A new claim checks current state after looking up an exact retry.
A conflicting retry cannot change a record or disclose its result.
Operations keep the immutable receipt and admission context.
The store compares a participant transition with its expected revision and history heads.
It publishes the new state, record, and audit together.

An operation-only commit keeps the snapshot revision.
A snapshot-bearing commit increments it once.
An exact commit retry verifies the retained record, audit, revision, and snapshot.
Invocation cuts also compare the complete predecessor record.
The first stop of effect admission commits with its audit.
The stop survives reopen and blocks new effects.

## Stored data

The scope record binds the format version, target, run, snapshot revision, and execution generation.
A committed snapshot and its revision come from one database view.
The store keeps separate rows for operations, audits, runtime decisions, and history entries.

Audit rows retain the target that owns the ledger.
Effect-drain audit rows can also carry `participant_address` to identify the requested participant.
The store validates that detail as a compiled address.

The claim index binds each nonempty key to an actor and operation kind within the store scope.
The store checks each lookup against the sealed record.

The snapshot stores presence markers for account credential material.
Readback refuses a snapshot that contains unprojected account material.
It verifies a digest and bounded JSON before it admits a durable payload.
The store keeps admitted JSON object key order and number spellings in raw snapshot fields.
The control plane uses these values to confirm a commit after loss of acknowledgement.

Retained history streams keep their admitted prefixes.
The snapshot records the length and digest of each history stream.
A full read fetches all history rows in one ordered query.
A commit checks only its required history heads and the snapshot projection.
Writes append new history entries in the same transaction that updates the snapshot.

A workflow deletion can retire its orchestration history stream.
The replacement snapshot removes the workflow inventory entry and result at the same address.
The transaction removes only the rows for the retired stream.

SQLite uses WAL, full synchronization, foreign keys, and a bounded busy timeout.
Admission runs SQLite `quick_check` before it accepts a Go database.
An operating system lock covers runtime and maintenance access.
The store checks the directory, database, lock, and sidecar identities.

Private files use mode 0600 and the store directory uses mode 0700 on Unix.
Windows refuses the SQLite store before any write.
[The build design](issue-2155-go-cross-platform-build-design.md) lists the supported hosts.

PostgreSQL uses an explicit schema initialization operation.
A session advisory lock excludes a second owner within the namespace.
Each store transaction uses that session.
If the session ends, its transactions cannot commit and its advisory lock is released.

Admission pins the scope before recovery while the lease already excludes other owners.
The control plane advances the execution generation once before it enables delivery.
Statements use schema-qualified names and bound parameters.

The provider builds its PostgreSQL statements from the admitted namespace before it opens a session.
It quotes each identifier and passes the caller context to each statement.
The namespace, connection settings, and time limits come from the host.
The password goes to the driver and stays out of store identity and errors.

Remote PostgreSQL connections require `verify-full`.
Numeric loopback addresses and Unix sockets also permit the local connection modes.

## Data flow

```mermaid
flowchart LR
    Caller[Authorized runtime caller]
    Operator[Host operator]
    Backup[(Private SQLite backup)]
    subgraph Process[Runtime process]
        Owner[Runtime control plane]
        CLI[Store maintenance command]
        Store[Provider transaction and validation]
        Memory[(In-process ledger)]
    end
    subgraph Host[Private host directory]
        Lease[(Owner lock)]
        SQLite[(SQLite ledger and WAL)]
    end
    subgraph Database[PostgreSQL database namespace]
        Session[Owner session]
        SQL[(PostgreSQL ledger)]
    end
    Caller -->|Authorized command or read| Owner
    Owner -->|Scoped claim expected revision audit| Store
    Store -->|Committed state or refusal| Owner
    Store -->|Detached values| Memory
    Store -->|Exclusive lock and checked transaction| Lease
    Store -->|Sealed rows and snapshot cuts| SQLite
    Store -->|Bound statements and lease check| Session
    Session -->|Atomic transaction| SQL
    Operator -->|Path target scope and replace choice| CLI
    CLI -->|Lease-admitted check or copy| Store
    CLI -->|Validated SQLite image| Backup
    Backup -->|Restore candidate| CLI
```

## Security and recovery

| Boundary and threat | Control | Verification |
| --- | --- | --- |
| Runtime actor changes intent under a retry key | Bind claim identity and immutable context before admission. Compare existing records inside the transaction. | Exact replay, changed intent, and concurrent claim cases. |
| Writer changes a predecessor or loses acknowledgement | Compare revision, history, and record inside the transaction. Read back committed state before retrying an effect. | Stale predecessor, lost acknowledgement, and terminal retry cases. |
| A second process writes after owner loss | Require a live local lock or the PostgreSQL owner session. Fail closed if the owner changes. | Process loss, reopen, second owner, and namespace isolation cases. |
| Damaged state or an unsafe path enters the store | Check scope, schema, digests, indexes, depth, file type, links, ownership, and permissions. | Foreign format, damaged rows, and unsafe path cases. |
| Backup publication loses state or replaces another file | Use a validated private copy. Publish atomically and sync the directory. Retain the old store on replacement. | Restore rollback, destination race, and WAL copy cases. |
| Logs expose sensitive values | Return fixed categorized faults and command labels. | Redaction cases with sentinel path and credential values. |

The stores do not prove that an external backend matches a restored state.
The operator establishes the matching state before it allows effect admission.
The store does not defend against an administrator who can replace both data and digests.
It assumes a private host directory or an authorized PostgreSQL role.

## Offline maintenance

Check and backup require an existing store with the requested scope.
Both take the runtime lease and keep the execution generation and effect-stop state.
Backup uses a consistent SQLite copy that includes committed WAL data.
The command checks the copy before it publishes it.
A backup destination cannot use a runtime database, database sidecar, or owner lock name.

On the admitted Linux platform, no-replace rename publishes the complete file without overwriting a competing destination.
Other hosts refuse backup and restore before any write.

Restore checks the source, destination, and scope before publication.
Replacement keeps a validated pre-restore copy.
The copy includes committed changes in the WAL of the existing store.
The source stays immutable.

The restored image records stopped effect admission before it becomes authoritative.
A publication failure restores the previous state when the store can prove rollback.
If it cannot prove rollback, it retains the lock.

The command handler preserves `check`, `backup`, `restore`, `--target`, `--run-scope`, and `--replace`.
It gives the combined `raes` command its existing fixed output labels and exit meanings.
Issue #1797 owns composition of that executable.

## Architecture and policy

ADR-104 governs runtime guarantees and limits.
ADR-116 governs faults and operational logs.
ADR-125 and ADR-126 govern Go dependencies, typed interfaces, and verification.
Their decisions cover this store implementation.
The architecture model declares the packages, imports, and SQL drivers.

The SQLite driver is modernc.org/sqlite v1.64.0 under the BSD 3-Clause License.
It supplies SQLite without CGO and exposes consistent backup through the SQLite engine.
The PostgreSQL driver is pgx v5.13.0 under the MIT License.
Its standard library adapter supplies cancellable commands on a pinned connection.
The Go module lock records the versions and digests for both drivers.

The Go runtime test group runs the PostgreSQL contract in its race and coverage jobs.
It uses the same pinned PostgreSQL image as the runtime-supervision job.

| Reference | Version and section | Design use |
| --- | --- | --- |
| [Go transaction guide](https://go.dev/doc/database/execute-transactions) | Go 1.27, Executing transactions | Keep validation and writes on one transaction. |
| [SQLite write-ahead logging](https://www.sqlite.org/wal.html) | SQLite 3.51.3 or later, Sections 2 and 11 | Set durable WAL options and use an engine with the WAL-reset fix. |
| [SQLite backup API](https://www.sqlite.org/backup.html) | SQLite 3, Section 1 | Copy the committed database through SQLite. |
| [PostgreSQL explicit locking](https://www.postgresql.org/docs/18/explicit-locking.html) | PostgreSQL 18, Advisory Locks | Pin the exclusive owner to the database session. |
| [Traversal-resistant file APIs](https://go.dev/blog/osroot) | Go 1.24 or later, Introducing os.Root | Bind host filesystem operations to the admitted directory. |
| [Making retries safe with idempotent APIs](https://aws.amazon.com/builders-library/making-retries-safe-with-idempotent-APIs/) | Builders' Library, Same client request ID, different intent | Preserve exact replay and refuse changed intent. |

### Typed API commitments

<!-- go-api implementations/go/runtime/store e375cacdcc377de30130bc7978eb295d0b283dd5978eafcbfe6ad15b0f096d01 -->

<!-- go-api implementations/go/runtime/provider/providertest bc06aba85e631e4ab8c51ed905024f16f41bcf830e22034cccbf09eea973a371 -->
