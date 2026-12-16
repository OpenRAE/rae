# Private Go crossing observation

The maintainer approved a private recorder for [issue #1798](https://github.com/OpenRAE/rae/issues/1798) on 2026-12-14.
This replaces the proposed public recorder in `runtime/control.Options`.
The runtime consumer API keeps its current shape.

## Purpose and ownership

The recorder reports observed crossing phases to the private runtime observation producer.
It supplies no authorization, audit replacement, or formal verdict.
The producer uses public control, provider, and store interfaces for synthetic runs.
Tooling governance checks the resulting observations against independently built models.

`implementations/go/internal/runtime/crossingtrace` owns the recorder.
The existing runtime architecture layer admits its imports.
The private runtime producer owns each observation session.
Both move with runtime under #1894. No repository transfer occurs here.

## References and selected pattern

Go's [task annotations](https://pkg.go.dev/runtime/trace#NewTask) correlate operation events through a request context.
The [context guidance](https://pkg.go.dev/context) permits request-scoped values with private keys and typed accessors.
This design carries the current observation session. It carries no general runtime configuration.
Go's [internal package rules](https://go.dev/doc/go1.4#internalpackages) prevent downstream consumers from importing the recorder.
The architecture model further restricts its callers to runtime owners.

Go's [flight recorder](https://pkg.go.dev/runtime/trace#FlightRecorderConfig) retains a moving diagnostic window.
Its byte bound is a hint. It does not provide this evidence contract.
OpenTelemetry's [span limits](https://opentelemetry.io/docs/specs/otel/trace/sdk/#span-limits) permit dropped events.
Its [data guidance](https://opentelemetry.io/docs/security/handling-sensitive-data/) supports an explicit field allowlist.

The selected design uses a small typed buffer and the standard context and synchronization packages.
It adds no tracing dependency, exporter, endpoint, or callback.
Resolver and store wrappers supply separate witnesses. They cannot alone observe each internal crossing phase.

## Typed boundary

`Start(ctx)` creates one recorder and returns its request context.
`Begin(ctx)` derives a child context with a recorder-local call number.
`Record(ctx, event)` records an event for that call.
A context without a recorder causes no collection.

`Enabled(ctx)` reports whether that private observation context is present.
`Invalidate(ctx)` marks evidence incomplete when an observation read fails.
Neither helper performs I/O.

`Recorder.Finish()` seals the recorder and returns copied events and a completeness flag.

`Event` has six fields: `Ordinal uint64`, `Call uint64`, `Phase string`, `Cut string`, `Revision int64`, and `Decision string`.
The recorder assigns ordinal and call numbers. Callers cannot select either value.
Phase values come from the closed crossing vocabulary.
Decision values come from the closed decision vocabulary.

The zero revision value supplies no store-revision evidence.
The separate store witnesses establish revisions.
A projection records delivery and observation only from its newly committed crossing rows.
It does not add either phase when the runtime retains no such row.

With an observation context, the runtime also checks the store cut after a policy callback.
A changed revision produces `runtime.state-cut.changed` at that boundary.
A failed read invalidates completeness and preserves the runtime result.
Without that private context, this check performs no store read.

A cut reference has at most 512 ASCII bytes. The recorder copies it.
No event contains payloads, actor names, credentials, errors, or arbitrary attribute maps.
Policy references remain potentially sensitive metadata within the trusted host.

Each recorder retains at most 4,096 events and 1 MiB of event content.
Fixed event fields and retained string bytes count toward the byte bound.
Any invalid event, exhausted limit, missing call identity, or record after sealing marks the session incomplete.
The recorder stops accepting events after a limit failure.
It never changes the runtime result because collection failed.
The mapper rejects incomplete evidence.

Call numbers separate overlapping operations. Ordinals give buffer append order only.
They do not prove causal order across concurrent calls.
The finite mapping cases use isolated runtimes and preserve concurrency exclusions.
An observation must drain or close its runtime before it finishes the trace.
Unsettled background work and timeouts cannot yield a complete positive mapping.

## Data flows and protection

```mermaid
flowchart LR
  H[Trusted synthetic host] -->|Request context with private session| R[Runtime control]
  R -->|Observed phase and cut values| T[(Bounded recorder)]
  R -->|Authoritative transition| S[(Atomic store)]
  T -->|Copied events and completeness| O[Private observation producer]
  S -->|Commit and audit witnesses| O
  O -->|Bounded pinned process response| G[Tooling governance]
  G -->|Checked fresh results| C[Existing capture lifecycle]
```

The recorder lock protects only its private buffer.
It performs no callback, store access, network access, logging, or file write.
No recorder method obtains a runtime lock. This prevents a reverse lock order.
Copied fields prevent readers from changing runtime state or retaining large source buffers.

The disabled path performs only a context lookup.
Enabled recording can affect timing. The evidence makes no timing or schedule-equivalence claim.

Commit events follow authoritative success. A prepared candidate is not a committed transition.
Store and audit witnesses independently check publication and retained prefixes.
A missing event stays missing. The mapper never inserts a formal transition to complete a runtime trace.

## Verification

Targeted tests cover context isolation, call correlation, copied fields, limits, overflow, and seal failures.
They cover concurrent writes and snapshots under the race detector.
Runtime tests compare disabled and enabled receipts, histories, audit, and backend effects.
Benchmarks report disabled and enabled overhead without a zero-overhead claim.
The observer checks cancellation, runtime drain, and missing contexts.
The 25 runtime mapping cases retain their exact observed evidence and claim limits.

The architecture declaration and design check precede Go implementation.
The [preflight](issue-1798-go-crossing-preflight.md) governs the remaining model, witness, and capture boundaries.

<!-- go-api implementations/go/internal/runtime/crossingtrace 490c4d006632ae1145739601bc0e9fc15404f0c51f697783684d4a08e6be2d05 -->
