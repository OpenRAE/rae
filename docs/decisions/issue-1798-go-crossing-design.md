# Go crossing formal tools

This design implements [issue #1798](https://github.com/OpenRAE/rae/issues/1798).
The [preflight](issue-1798-go-crossing-preflight.md) defines the unchanged claim and security boundaries.
The [private recorder decision](issue-1798-crossing-observation-decision.md) defines approved runtime instrumentation.
Python remains the released reference until #1804.

## Components and interfaces

Tooling `governance.CheckResearch` owns the native crossing instruments.
`ResearchRequest.Tool` selects model export, counterexample corpus, machine check, or runtime mapping.
The existing `Report`, `Finding`, and command renderer preserve safe results and exit status.
`ResearchRequest.ProofToolPath` and `ProofToolSHA256` select the independently pinned proof adapter.
The candidate supplies neither value.
`cmd/researchcheck` accepts the matching command flags.

Private abstract and concrete constructors derive their transitions separately.
Each constructor implements single-operation and two-operation profiles with its own rules.
Only inert state storage, enumeration, encoding, and vocabulary are shared.
No gate, retry decision, or successor authority is shared between constructors.
Go tests inspect those dependencies and compare complete graphs with the Python reference.

The exporter loads the exact profile through the existing contract owner.
It checks domains, closure, reachability, hidden ranks, and complete initial states.
It preserves Python successor ordering and sidecar fields.
The multi-operation exporter retains its ledger dictionary and sharded state maps.
Only declared mediation labels project to `internal`.
The codec retains separate general, native-checker, and multi-operation budgets.

The corpus constructor applies the five exact reversible edge changes to the complete concrete graph.
It retains the three independent calibrations and unchanged-input controls.
The machine check repeats that corpus before admitting a positive baseline result.
Neither an incomplete run nor a tool failure produces an equivalence result.

An independently pinned `prooftool` process admits and invokes mCRL2.
The caller uses private AUT files, a fixed mode, and an optional formula request.
The process receives no candidate command or environment hook.
Its closed JSON response contains `equivalent` and nullable base64 `formula` fields.
Independent bounded HML evaluation checks the formula against the ordered input graphs.
The divergence checker separately validates the reachable prefix and closed internal cycle.

`internal/runtime/cmd/crossingobserve` owns fresh runtime observations.
It uses the versioned request/result protocol and the private recorder.
It accepts the fixed crossing case and integrity operations.
It uses synthetic identities, local stub backends, and existing stores.
The synthetic admission, observation, commit, and drain deadlines are each 15 seconds.
These test settings allow bounded collection under the race detector.

It exports observed events, snapshots, records, audits, and validation context.
It does not classify model agreement.
Operation records use the provider owner's canonical sealed wire format.
The store observer retains participant, control, invocation, and terminal commit witnesses.

It also retains readback when a committed write loses its acknowledgment.
An operation-only commit retains its unchanged snapshot revision.
A lost acknowledgment keeps its durable readback witness without changing the returned error.
The governance mapper admits these carriers before it assesses the witnessed path.

The private command also accepts `validate-crossing-integrity`.
This operation checks supplied observations with the runtime's contract and provider owners.
It returns safety findings for each case. It does not assess finite-model agreement.

The governance mapper invokes it again on the collected wire values before classification.
A field in a candidate report cannot replace this check.
This keeps provider imports within the runtime layer and preserves the repository split.


The tooling module pins the product library to the immutable base revision `8fb99e09c7808d9da8e2246e36f1be74acb3c03d`.
Its earlier pin predates the live-source crossing profile rule.
Use the base implementation of that rule. Preserve the current profile bytes.
The proof producer identifies this same module version and full commit in its build-source record.
A regression check compares that identity with the selected tooling module dependency.

## Source identity and capture lifecycle

Subject manifests bind actual Go source bytes and unchanged normative inputs.
The exporter embeds its own package sources at compile time with Go's standard `embed` package.
Before a run, it compares current source names and bytes with that compiled identity.
A source rebind or stale binary stops the run before the checker starts.

The private observer supplies the same compile-time identity for its own package.
The mapper checks this identity against the selected source tree before accepting its observations.
Neither process sends source text through the observation protocol.
The qualified build closures continue to bind imported project and module dependencies.

[Go's `embed` documentation](https://pkg.go.dev/embed) defines this compiler-owned file capture.
Apparatus checks bind validators, profile readers, locks, admission policy, and tool inputs before and after each run.
Repository, commit, and relative paths identify the producer sources.
The existing Go source inventory binds build closures and module checksums.

Use the capture owner's `SourceDigest` helper for release-managed source identity.
Only the existing marked version literal is ignored; all other source bytes remain bound.
No old observation receives a replacement source digest.

The existing `researchcapture` owner gains one explicit `participant-crossing` family.
It retains the generic capture shell, exclusive creation, independent receipt, and source-bound replay controls.
The crossing adapter admits a closed inventory for its own model, corpus, machine, and mapping artifacts.
It does not impersonate formal semantic validation or specification coverage.
The trusted replay-tool allowlist gains `proof` beside `observer` and `solver`.
Each tool keeps its own independent executable digest and private mount.

New candidates remain outside the active Python evidence index.
The existing hosted artifact channel retains complete candidates and their receipts.
Cutover #1804 must replay selected candidates before promotion.

The crossing family starts from its authored protocol, not a historical observation.
The protocol fixes the family and four artifact groups.
These groups hold the machine check, corpus, multiple-operation model, and runtime mapping.

Preparation checks the Go build inputs and module checksums for all three commands.
The existing input inventory supplies the source and fixture bytes to the private replay bundle.
Crossing inputs exclude parity captures and historical schema tombstones.

Crossing replay source files retain the model collector's 16 MiB per-file limit and 128 MiB total limit.
The same source-file bound applies to compiled project files and authenticated module entries.
Replay inventories, capture documents, and produced artifacts retain their 2 MiB document limit.
Other capture families keep their existing limits.

The crossing collection response carries artifact bytes and a separate replay report.
Its transport limit is 128 MiB; each artifact retains its own 2 MiB limit.
The crossing sandbox has a 40-minute deadline. Other families keep their existing limits.
Crossing replay uses the existing Ubuntu 26.04 machine-check host.
A complete capture retains every corpus witness and artifact.

Artifact paths use a digest of the complete artifact inventory, outside the capture directory.
The capture identity binds those paths and digests, its source state, and observation run.
A second replay checks each candidate against its sources.
Export must not replace an existing path.

The trusted caller selects the proof cache.
Candidate data cannot select it.
Replay mounts only its mCRL2 installation namespace read-only at the normal private cache path.
`prooftool` still applies the current lock, tree, and installation checks before each comparison.
The replay request carries no cache path, tool command, or environment hook.

The crossing family has no historical release list; its inventory retains all captures and receipts.
It does not read or replace either Python research evidence index.

Numbered publication still requires a clean `dev` checkout.
Historical captures, retention records, formal models, proofs, and Python gates keep their existing bytes.

## Trust and data flows

```mermaid
flowchart LR
  Inputs[Repository profiles and normative inputs] -->|Bounded contained reads| G[Governance exporter and mapper]
  Sources[Go build and source closure] -->|Checked identities| G
  G -->|Pinned request and synthetic fixtures| O[Private runtime observer]
  O -->|Bounded observations| G
  G -->|Same wire values for independent admission| O
  O -->|Contract and provider safety findings| G
  G -->|Private AUT files and fixed mode| P[Admitted proof adapter]
  P -->|Offline bounded comparison| M[mCRL2 sandbox]
  M -->|Decision and candidate witness| P
  P -->|Closed checked result| G
  G -->|Fresh results and complete inventories| C[Existing capture lifecycle]
  C -->|Retained candidate and receipt| A[Established hosted artifact channel]
```

Untrusted file bytes cross bounded ingress and contract admission before model selection.
Source drift, unsafe paths, links, special files, and invalid inventories cause refusal.
The runtime observer has only synthetic fixture authority.
Its trace grants no authorization and cannot change a production result.
The mapper separately checks identity, histories, commits, and audit prefixes.
A missing phase remains an observation gap.

The native checker receives only its admitted tree and synthetic AUT inputs.
Bubblewrap blocks network access and unrelated host files.
Existing wall, CPU, memory, descriptor, and output limits remain in force.
No unavailable capability enables an unsandboxed fallback.
An executing-source mismatch invalidates the run before publication.
Only fixed safe diagnostics enter reports.

The artifact channel is the existing repository workflow destination.
The design adds no external service, signer, deployment, or repository transfer.
The repository split changes the runtime producer's owner without reversing product dependencies.
No new ADR or published schema is needed because semantic authority remains unchanged.

## Verification boundaries

Local tests select explicit cases for each changed owner.
They compare model bytes, findings, refusal classes, and witness decisions with the Python reference.
Negative tests retain every scoped input limit and defect case.
Recorder tests check correlation, copying, limits, concurrency, and lifecycle.

The machine lane runs the full fixed comparison inventory with the pinned checker.
Its job budget includes the 36-minute producer deadline and setup.
CI owns full suites, fuzzing, mutation testing, and complete regression coverage.

## Approved runtime admission extension

The maintainer expanded #1798 on 2026-12-15 to repair the provider parity case.
A mixed-control binding no longer blocks every governed action.
The runtime determines approval applicability from its installed model and retained control history.
Legacy control declarations, finite-script approval transitions, and selected actions keep their conservative refusal.
The runtime refuses these forms until it can verify linked approval.
A retained proposal, approval, or denial also requires refusal, regardless of the supplied selection.

A reusable policy edge declares a permission, not an occurrence or an action requirement.
An unselected action with no retained proposal or decision uses the existing crossing and provider checks.
This follows [MC-02 and MC-05](../../specs/formal/participant-semantics/reusable-mixed-control.md).
Omitting a selection cannot bypass a retained proposal's approval boundary.

The runtime still checks the principal, audience, declared action, authority, policy, and current snapshot.
It then admits final-sink and provider decisions before it claims an effect.
A denied parent retains its crossing and evaluation without calling the backend.
An independent effect uses its own claim, original principal, live cut, and owner checks.
Retries retain the existing record and perform no second effect.

Crossing authorization and finalization audits retain the actual crossing decision ID.
This binds backend authorization and retry evidence to that decision.

[NIST SP 800-162](https://csrc.nist.gov/pubs/sp/800/162/upd2/final) describes authorization with subject, object, operation, and environment attributes.
The existing runtime resolvers remain the policy owners for those facts.
Installing mixed control grants no authority by itself.
The change adds no public API or new policy engine.

```mermaid
sequenceDiagram
 participant Caller
 participant Runtime
 participant Policy as Crossing and provider policy
 participant Store
 participant Owner as Effect owner
 Caller->>Runtime: Governed action and scoped identity
 Runtime->>Policy: Exact action, identity, cut, and histories
 Policy-->>Runtime: Admitted parent decision and independent effect
 Runtime->>Store: Atomic crossing, evaluation, operation, and audit
 Runtime-->>Caller: Parent receipt
 Caller->>Runtime: Dispatch retained effects
 Runtime->>Owner: Separately authorized effect with original principal
 Owner->>Store: Atomic owner result and audit
```

Tests cover the public provider path, parent denial, owner dispatch, retries, and refusal without identity or audience authority.
A selected action with mixed control remains a negative control.
The producer uses the compiled action fixture with the existing mixed-control declarations.
It does not edit a compiled model or mutate a private runtime owner.

<!-- go-api implementations/tooling/go/governance ac2b0e2ce679174506bb7e3865cc1f6f278d57091e79204854a6053763d85634 -->

<!-- go-api implementations/go/internal/runtime/cmd/crossingobserve dd92019f9ac35814436893305a3163d7a7ce002936e9c6037a734e820cc1c2fa -->
