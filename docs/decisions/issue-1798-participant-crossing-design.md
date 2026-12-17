# Go participant crossing evidence

This design covers [issue #1798](https://github.com/OpenRAE/rae/issues/1798).
The [preflight](issue-1798-participant-machine-check-preflight.md) defines its guardrails.
The Python implementation remains the behavior reference until #1804.
Historical captures, retention records, formal models, proofs, and Python gates keep their exact bytes.

## Components and interfaces

The existing tooling `internal/researchcapture` owner coordinates the machine check.
Its `Run` command gains a fixed `crossing` operation.
This operation uses local programs and build inventories.
Each one has its own approved pin.

The approved build inventories include project file hashes captured in the build job.
The coordinator compares these hashes with the source inventory before any stage executes.
A caller cannot pair an old executable with newly read source bytes by rebinding a source path.

It does not accept a pipeline definition or a candidate-selected command.

The private tooling command `cmd/crossingcheck` owns model generation and result admission.
Its fixed operations generate the single-operation models, export the two-operation models, or admit a completed machine run.
Abstract and concrete rules have separate implementations and helper dependencies.
They share only inert storage, ordering, traversal, encoding, and limits.

The admission stage rebuilds all single-operation models and mutations.
Two-operation exports run in separate generation and regeneration stages.
The coordinator requires equal inventories and bytes before it retains these exports.
It evaluates each formula and divergence witness against the exact ordered graphs.

The existing `cmd/prooftool mcrl2 compare` owns native comparison.
It keeps tool selection, installation admission, AUT admission, arguments, sandboxing, and per-call limits.
The coordinator calls this command on the host for each fixed comparison.
Each native checker execution has its own offline sandbox.
The complete pipeline does not run inside a replay sandbox.

Runtime observations belong to the product-built private command `internal/runtime/crossingobserve`.
It uses `runtime/control`, `runtime/provider`, and `runtime/store` through their declared interfaces.
Provider decoding, record transitions, occurrence admission, and snapshot checks retain their existing owners.
Its fixed `record` operation constructs a local stub target and calls the public participant status service.
It records denied and unsupported status cuts through a wrapping native store.
The wrapper observes atomic commits without adding runtime instrumentation or inferring hidden phases.

These recordings retain explicit observation gaps.
The observer exports witnessed events and integrity findings.
It omits private payloads and exception text.
The tooling checker maps these observations to the concrete graph.
Missing transitions remain observation gaps.

This command and its runtime-bound tests follow #1894 to the runtime repository.
The tooling commands, normative material, and historical evidence remain in `rae`.

There is no new product API, schema, profile, relation, or proof.
All three commands have private `main` package interfaces.
The existing capture command retains its `Run(context.Context, []string, io.Writer, io.Writer) int` interface.

The tooling product dependency must include the current crossing profile schema.
Its prior pin predates #1929 and requires removed source-digest fields.
Pin the existing dependency to integration revision `98e50ccc89f9aa38a9c9d2dbbc26adaa8e1f8429`.
Keep its module checksum and source inventory in each build record.
No local module replacement supplies release compatibility.

## Data flow and trust boundaries

```mermaid
flowchart LR
    Build[Approved build and independent executable digests]
    Inputs[(Checked source, contract, and lock bytes)]
    Coordinator[Host researchcapture coordinator]
    subgraph Generator[Offline model sandbox]
        Models[Independent abstract and concrete authorities]
    end
    Graphs[(Private bounded models and mutation inputs)]
    subgraph Native[Offline native sandbox per comparison]
        Checker[Pinned mCRL2]
    end
    Raw[(Raw decisions and witness candidates)]
    subgraph Admission[Offline admission sandbox]
        Validator[Closed inventory and independent witness validation]
    end
    Candidate[(Immutable Go candidate and run identity)]
    Build -->|approved identities| Coordinator
    Inputs -->|selected and checked bytes| Coordinator
    Coordinator -->|fixed generation request| Models
    Models -->|graphs and sidecars| Graphs
    Graphs -->|two admitted AUT inputs| Checker
    Checker -->|bounded raw output| Raw
    Graphs -->|exact model bytes| Validator
    Raw -->|decisions and witnesses| Validator
    Validator -->|admitted result and claim| Coordinator
    Coordinator -->|atomic complete export| Candidate
```

```mermaid
flowchart LR
    Driver[Approved synthetic runtime driver]
    Runtime[Public runtime control interface]
    Store[(Memory store: snapshots, records, and audit)]
    Observer[Runtime observation and integrity checks]
    Mapping[Tooling witnessed-edge mapping]
    Report[(Source-bound mapping report)]
    Driver -->|synthetic identity and action| Runtime
    Runtime -->|atomic commit| Store
    Runtime -->|witnessed calls and result| Observer
    Store -->|before and after views| Observer
    Observer -->|events and checked integrity facts| Mapping
    Mapping -->|classification and explicit gaps| Report
```

No stage mounts the live checkout, Git metadata, home directory, credentials, or database endpoint.
The coordinator stages only approved source and data bytes.
Input files and executables use private read-only mounts.
Output files use a separate private writable directory.
Large exports pass through bounded files, not stdout.
Stdout carries a small closed report.

## Security and failure behavior

| Threat and boundary | Control | Verification |
| --- | --- | --- |
| Candidate chooses code or resource policy | Fixed stage roles, operations, paths, and budgets; independently approved executable hashes. | Substituted executables, commands, results, and resource fields fail. |
| Input escape or host disclosure | Rooted regular-file reads; reject links in each path component, traversal, special files, and oversized input. | Link, FIFO, device, traversal, encoding, depth, and byte-limit cases. |
| Graph truncation or common semantic authority | Complete reachable closure, exact initial state, unique states and edges, independent semantic dependencies. | Exhaustion, removed edges, duplicate rows, and shared-authority regressions. |
| Checker always returns success | Fixed five mutations, unchanged control, and three four-mode calibrations on every run. | Always-positive checker and altered matrix tests. |
| Native output becomes a claim | Closed result admission; independently evaluate four formulas and a reachable nonempty internal cycle. | Reversed inputs, false witnesses, malformed syntax, unbounded formulas, and unreachable cycles fail. |
| Source substitution or stale evidence | Complete approved build inventories and module checksums; before/after source checks; exact stage input/output hashes. | Changed, missing, extra, or rebound source and output cases. |
| Partial or changed publication | Existing immutable capture identities, locks, exclusive writes, private staging, and atomic export. | Cancellation, interrupted stage, collision, retry, and retained-history checks. |
| Runtime evidence hides a defect | Reuse contract and provider validators; preserve identities, history, records, receipts, audit, revisions, and atomicity. | Port the mapping defect cases for #972 and prefix cases for #1373. |
| Resource exhaustion | Kernel CPU, memory, process, descriptor, file, and wall limits; process-group cleanup. | Deadline, cancellation, output, and inherited-limit cases. |

Use `base/ingress` before shape admission, with depth 32 at the crossing boundary.
Use `base/canonjson` for canonical bytes and existing newline conventions.
Use existing `base/fault` categories and command exit conventions.
Public errors contain no rejected values or native diagnostic text.
Unexpected defects remain distinct from expected input refusals.

## Semantic and resource contracts

The machine claim covers the complete single-operation rev2 carrier only.
Two-operation exports keep their distinct profile and do not extend that claim.
Python successor ordering determines state numbers and artifact order.
Only declared hidden mediation labels project to `internal`.
Keep semantic edge counts separate from deduplicated AUT edge counts.

| Boundary | Limit |
| --- | --- |
| Single-operation construction | 4,096 states; 2 MiB per artifact. |
| Native AUT input | 512 states; 65,536 bytes. |
| Corpus and machine bundles | 2 MiB per artifact; 8 MiB total; exact inventory. |
| Two-operation export | 100,000 states; 32 MiB per artifact; 64 MiB total. |
| Formula validation | 65,536 bytes; 512 nodes; depth 64; 2,000,000 work units. |
| Mapping source inventory | 10,000 files; 16 MiB per source; 128 MiB total. |
| Native comparison | 45 seconds wall; 30 seconds CPU; 2 GiB address space; 1 MiB files; 64 descriptors. |
| Complete machine production | 47 comparisons; 2,160 seconds wall. |

Existing research replay defaults remain unchanged.
The coordinator applies a separate fixed budget to each crossing stage and one aggregate deadline.
Tool absence, unavailable isolation, malformed output, and incomplete execution fail closed.
Failed runs publish no decision or partial bundle.

## Evidence identity and claim limits

Each stage binds its repository, full commit, selected source paths and bytes, executable, inputs, and exact outputs.
The approved build inventory includes compiler inputs, embeds, lock files, toolchain, profiles, selectors, admission rules, and validation schemas.
The record separates graph subjects from apparatus and checks both for stability.
A fresh Go run uses a new content identity.
The export contains a `capture-<sha256>` directory named by the canonical run manifest.
Changing a digest cannot renew an old observation.

An explicit synthetic input file selects validation replay.
That mode records no current runtime execution and establishes no original producer identity.
Only the fixed native `record` operation records a current runtime call.

Current Python code rebuilds its models and corpus on each run after #1929.
The Go check preserves this behavior.
It does not restore removed publication commands described in older formal prose.
Fresh Go candidates use the existing source-inventory and atomic export controls.
The candidate retains raw comparison outputs and native inputs for validation replay.

The build approval includes the existing proof owner's compiler input record.
It also includes per-file source hashes, module checksums and command binary digests.
#1804 selects current evidence.
Numbered publication remains a separate clean-`dev` operation.

The four auxiliary formulas establish their ordered branching distinctions only.
The divergence witness applies only against an abstract graph without internal edges.
A negative baseline has no positive claim.
Unsigned evidence cannot satisfy an authenticity requirement.
No result establishes runtime realization, backend conformance, opacity, noninterference, or independent reproduction.

## Supporting artifacts and references

The architecture model declares each new package and its imports before code.
The current Go architecture view records these owners and their data flows.
ADR-124 already defines the design gate; no new ADR or policy authority is required.
The existing canonical workflow retains Python gates and extends the Go model-check lane.
The Go job budget must include the complete producer budget and setup.
Hosted jobs retain exact binary and source identities and collect native coverage.

Each module has its own coverage output.
Only an explicit output mount and `GOCOVERDIR` enter a covered stage.

The [case map](issue-1798-participant-crossing-case-map.md) links the scoped reference cases to Go checks.
Local checks use explicit relevant cases.
CI owns live complete machine execution and repository-wide coverage, regression, mutation, and fuzz checks.

- [mCRL2 202607.0 ltscompare](https://www.mcrl2.org/web/user_manual/tools/release/ltscompare.html).
- [Go rooted file operations](https://pkg.go.dev/os#Root).
- [Bubblewrap security model](https://github.com/containers/bubblewrap).
- [ASD-STE100 Issue 9](https://www.asd-ste100.org/assets/files/ASD-STE100_ISSUE9.pdf).


<!-- go-api implementations/tooling/go/cmd/crossingcheck dd92019f9ac35814436893305a3163d7a7ce002936e9c6037a734e820cc1c2fa -->

<!-- go-api implementations/go/internal/runtime/crossingobserve dd92019f9ac35814436893305a3163d7a7ce002936e9c6037a734e820cc1c2fa -->
