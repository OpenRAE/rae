# Current Go architecture

This is the current system view for the Go port.
[The model](../../implementations/architecture.json) owns package placement, dependencies, build contexts and intended interfaces.
[ADR-124](../decisions/adrs/adr-124-go-architecture-model.md) owns the checking rules.
The generated view lists the code that exists now.
An empty layer is planned, not implemented.
Python remains the behavioral reference for components not yet ported.

The [runtime repository split](../decisions/issue-1891-runtime-repository-boundary.md) takes effect at the common #1804 Go launch.
The [SDL build design](../decisions/issue-1896-sdl-only-builds.md) defines the source selection and integration boundary.
`OpenRAE/sdl` retains SDL, the processor, canonical contracts, portable backend interfaces, stubs and pure conformance.
`OpenRAE/runtime` owns execution, control, HTTP, stores, workers and live conformance.
Runtime imports the public SDL APIs.
Released SDL products have no runtime dependency.

The [original inventory](../decisions/issue-1891-runtime-extraction-inventory.json) preserves the source baseline.
The SDL build design identifies the completed transfer record and four open differences.

## Components and consumer boundary

Environment packs and LilRAE consume the relevant public language/processor/contract/backend APIs.
Coldlight embeds the shared runtime from `OpenRAE/runtime`.
[The consumer API reference](../decisions/issue-1825-public-go-api.md) names their package owners, operations, command composition and compatibility policy.
The nine packages that #1892 moved are downstream-importable at their public paths.
These are `base/fault`, `base/ingress`, `base/canonjson`, `base/digest`, `base/address`, `base/clock`, `contract/binding`, `contract/validation` and `contract/admission`.

Implemented SDL, processor and shared contract packages also expose their declared public APIs.
Other base helpers and product implementation details stay below `internal`.
The `public` flag is for layers.
It does not bypass Go's `internal` rule.
The tooling module is a development dependency, not the consumer product API.

The [proof and research capture design](../decisions/issue-2084-go-proof-and-research-captures-design.md)
adds two planned tooling commands.
The proof tool uses the reviewed installer and runs Isabelle inside its offline sandbox.
The capture tool keeps evidence and its receipts in `rae`.

The [research instruments design](../decisions/issue-1800-research-instruments-design.md)
declares a tooling check and a product observation command for development.
The planned check reads repository evidence. The observation command will use
the SDL, processor, and contract owners from the candidate build. Formal
validation and specification coverage use the shared capture owner. Formal
validation uses the scripted reference adapters from the independently pinned observer build.

```mermaid
flowchart TB
    Consumers[Environment packs / LilRAE / Coldlight]
    subgraph Host[Embedding host boundary - planned]
        Providers[Store / lease / clock providers]
        API[Consumer API - issue 1825 - planned]
    end
    subgraph RAES[OpenRAE/sdl - language and contract authority]
        Transport[Authoring CLI / MCP adapters - implemented]
        App[Authoring services - implemented]
        SDL[SDL admission - implemented, public facade]
        Contracts[Published contract admission - implemented, public]
        Processor[Compilation / planning / realization / comparison - implemented]
        Trial[Trial compilation - planned]
        Backend[Backend interfaces - planned]
        Base[Shared base primitives - implemented, required types public]
    end
    subgraph RuntimeRepo[OpenRAE/runtime - execution authority]
        Runtime[Shared runtime control plane - implemented in this checkout]
        HTTP[HTTP adapter - implemented in this checkout]
        CLI[Combined raes command - implemented in this checkout]
    end
    Consumers --> API
    API --> App
    Transport --> App
    App --> SDL
    App --> Processor
    App --> Trial
    CLI --> Transport
    HTTP --> Runtime
    SDL --> Contracts
    Processor --> SDL
    Runtime --> Processor
    Runtime --> Contracts
    Runtime --> Backend
    Runtime --> Providers
    Contracts --> Base
    Runtime --> Temporal[Temporal workflows and workers - implemented in this checkout]
```

Published contract admission is implemented.
It compiles the packaged schemas offline and checks family rules against explicit owner records.
Caller payloads cannot create trusted context, and validation performs no network retrieval.
The [contract design](../decisions/issue-1780-contract-validation-design.md) records its interfaces and failure controls.

The [source decoder](../decisions/issue-1782-source-loading-design.md) now lives in `internal/sdl/source`.
It bounds YAML work, collects key conflicts, retains source ranges and emits YAML presentation.
It returns decoded source, without granting model, semantic or import admission.
The native authoring owner performs those checks through the public `sdl` facade.

The processor compiles admitted scenarios into one typed model.
Planning, realization and semantic comparison use their declared processor owners.
Trial compilation remains planned.

The authoring adapters are implemented.
`cmd/raes-mcp` serves the authoring tools over MCP on stdio.
`command/authoring` exports the authoring leaf commands that the runtime `raes` command composes.
The [adapter design](../decisions/issue-2083-mcp-sdl-commands-design.md) records their boundaries.

Consumers need bounded SDL reads.
They also need checks, edits, errors, locks and digests.
They also include normalized contract round trips, artifact admission, compilation, planning and runtime result admission.
Diagnostics preserve code, pointer, source range, stage and severity.

Typed handles and caller validators cannot be replaced with JSON-only shims.
RAES owns semantic admission, defaults, schemas, vocabulary and address grammar.
Consumer adapters must not call Python.
They must not copy core checks.

Coldlight embeds the shared runtime selected by ADR-104 and ADR-113, using the new runtime repository's released API after cutover.
Its planned API includes actor-bound submissions, idempotent receipts, snapshots, participant transitions and audit.
It also includes store, lease and clock interfaces and Temporal execution adapters.
In this checkout, `runtime/control` implements `BindSequence` and `AdvanceSequence` on its sequence owner interface.
ADR-104's P0/P1/P2 profiles describe reference capabilities, not proof of Go delivery.
P3 coordinated multi-process, multi-tenant service remains a nonclaim.

The [native release design](../decisions/issue-1802-go-release-design.md) adds `releaseevidence` in the tooling module.
It prepares Go archives, SBOMs and admission evidence with protected policy.
The active Python publisher remains until #1804.

## Data flows and protection boundaries

```mermaid
flowchart LR
    Documents[Untrusted documents and imports]
    Requests[Untrusted requests and identities]
    subgraph Host[Host authority boundary - planned]
        Auth[Authentication and route authority]
        Secrets[Native credentials and resources]
    end
    subgraph Core[rae language and contract authority]
        Ingress[Bounded ingress - implemented primitive]
        Admission[Contract and SDL admission - implemented]
        Plan[Compilation and planning - implemented]
    end
    subgraph RuntimeRepo[Runtime repository - existing protection boundary preserved]
        Policy[Actor / scope / target policy - planned]
        Runtime[Shared operation runtime - implemented in this checkout]
    end
    Documents -->|bounded JSON bytes| Ingress
    Documents -->|bounded YAML bytes| Source[SDL source decoding - implemented]
    Source -->|source-checked values| Admission
    Ingress -->|parsed values| Admission
    Requests -->|credentials and operation request| Auth
    Auth -->|authenticated principal| Policy
    Admission -->|validated scenario values| Plan
    Plan -->|admitted execution plan| Runtime
    Policy -->|actor-bound operation| Runtime
    Runtime -->|atomic state and receipts| Store[(Authoritative runtime store)]
    Runtime -->|admitted effects| Backend[Injected backend - planned]
    Secrets -->|host-owned handles| Backend
    Backend -->|observed result| Runtime
    Runtime -->|admitted results and audit| Evidence[(Evidence and audit - planned)]
    Runtime -->|value-free events| Logs[(Operational logs - planned)]
```

| Asset / threat | Boundary and control | Evidence / verification |
| --- | --- | --- |
| Source containment and parser exhaustion | Bounded supplied sources; strict ingress before semantic admission | Base ingress, native SDL authoring and public facade tests; source parity vectors; transitive local import trust regressions |
| Cross-actor operations | Transport authenticates; core binds actor, scope, target and idempotency | ADR-104; future runtime conformance tests |
| Confused transport authority | One route authority; invalid bearer credentials cannot fall back to proxy headers | ADR-104; reference security configuration and route tests |
| Uncertain effects and corrupt state | Backend admission, atomic terminal commits, CAS and leases | ADR-104 and ADR-113; Go ledger and Temporal integration tests |
| Secret disclosure | Logical secret references; native credentials stay in the host | ADR-115 and ADR-116; future adapter redaction tests |
| Audit confusion | Operational logs carry no values and cannot replace evidence or audit | ADR-066 and ADR-116 |
| Architectural drift | Exact typed API, package graph, design commitments and source-bound view checks | ADR-124; arch and archcheck negative tests |
| Documentation inputs and network access | Curated static build inputs and bounded public HTTP requests | [Go documentation build](../decisions/issue-2082-go-documentation-build-design.md) and documentation guard cases |

Snapshots prove structural consistency. They do not prove semantic equivalence or service readiness.
Review checks these trust explanations whenever bound evidence changes.

## Ownership and reuse

| Concern | Canonical owner / reuse decision |
| --- | --- |
| SDL source decoding and presentation | `internal/sdl/source`; ordered YAML graph, Core scalars, key diagnostics, copied sources and request budgets |
| Strict bounded JSON | `base/ingress.Parse`; standard encoding/json alone does not enforce the published ingress policy |
| Canonical bytes | `base/canonjson`; JCS and sorted Python JSON are distinct compatibility profiles |
| Digests | `base/digest`; reuse crypto/sha256, not local digest wrappers in each slice |
| Random streams | `base/randstream`; admitted BLAKE3 adapter preserves profiles and seek behavior |
| Addresses and pointers | `base/address` and `base/jsonpointer`; published grammars remain authoritative |
| URI safety | `base/urisafety`; standard URL parsing plus documented Unicode and error-precedence compatibility |
| Clock and timestamp policies | `base/clock` and `base/timestamp`; inject wall-clock reads and reuse the four named grammars |
| Errors and logging | `base/fault` and `base/logrecord`; value-free codes and bounded log records through standard error wrapping and log/slog |
| Graphs | `base/graph`; shared iterative cycle, ordering and component operations |
| Versions and scalar domains | `base/softwareversion` and `base/domain`; closed typed descriptors and bounded comparisons |
| Snapshot values | `base/value`; bounded closed JSON values without foreign callbacks |
| Secret reference identities | `base/secretref`; bounded inert identities, with no secret resolution |
| Contract admission and defaults | `contract/admission` and `contract/validation`; published schemas, full family rules and explicit trusted context |
| Required capture matching | `internal/contract/capture`; planning and final evidence proof use one offer match |
| Typed compilation and planning | `processor` and `processor/planning`; one compiled model, ordered diagnostics and published phase plans |
| Realization relations | `processor/realization`; compilation, selection, evaluation and portable plan authority; shared recursive constraints stay in contract admission |
| Semantic comparison | `processor/comparison`; bounded analysis of sealed native artifacts and explicit scopes |
| Analysis services | The #1789 design assigns typed input admission, bounded analysis, and replay to `processor/analysis`; implementation is pending |
| Operation and persistence semantics | Implemented runtime layer; the store and Temporal adapter share the same control plane |
| Architecture checks | Tooling `arch`; standard Go types and existing model/findings, no product-internal imports |
| Governance patterns | Tooling `governance`; the [#1983 target](../decisions/issue-1799-go-governance-design.md#issue-1983-pattern-boundary) uses Go regex syntax and classified configuration errors. Product contract matching keeps its separate profile. |
| Development-artifact admission | Tooling `governance` owns the policy check and exact selection; `acquire`, `archive`, `install`, `devtool` and `bootstrap` own acquisition, archive admission, private installation, tools and host kits ([#2080 design](../decisions/issue-2080-development-artifact-admission-design.md)) |

These primitive owners stay in `rae`.
The model's `consumer_api` section declares the public imports.
#1892 moved the required existing packages to their public paths; later port issues implement their named interfaces.
The other base helpers and `contract/corpus` stay below `internal`.
The model's `public` flag does not override Go `internal` visibility.
Pure conformance, authoring services and MCP remain in `rae`; live conformance, execution services, HTTP and combined `raes` publication belong with runtime.

The [backend conformance design](../decisions/issue-1796-public-api-proposal.md) exposes the portable checks at `conformance` and `conformance/realization`.
The runtime-owned `runtime/conformance` runner uses those checks through their public imports.
Its typed harnesses supply inputs and independent observations.
The runner owns invocation, measured facts and verdicts.

The current graph shows the combined checkout until #1804.
The approved runtime module is `github.com/OpenRAE/runtime/implementations/go`.
The SDL module remains `github.com/OpenRAE/rae/implementations/go`.

The layer descriptions and the split decision define future ownership.
The generated consumer tables show the public package plan and the sole executable publishers.
ARCH-015 keeps implemented runtime code on public `rae` packages and keeps `rae` consumer packages away from runtime code.
The [external consumer fixture](../../implementations/go/testdata/consumer) imports the public packages at a pinned module version.
The [#1892 design](../decisions/issue-1892-public-go-packages-design.md) records the moves and their controls.

Compatibility reasons and parity evidence:
[canonical JSON](../decisions/issue-1779-canonical-json-design.md),
[ingress and URI](../decisions/issue-1779-ingress-design.md),
[random streams](../decisions/issue-1779-random-streams-design.md), and
[parity harness](../decisions/issue-1778-parity-corpus-design.md).
The architecture check does not alter those semantics.
The [shared-primitives completion design](../decisions/issue-1779-shared-primitives-completion.md) owns the newly merged base helpers and their compatibility reasons.

The [crossing evidence design](../decisions/issue-1798-participant-crossing-design.md) declares private model and runtime observation commands.
The shared capture owner coordinates model generation, native comparison, and independent admission through separate offline sandboxes.

## Maintenance

The [Go verification graph design](../decisions/issue-2081-go-verification-graph-design.md) defines native tooling lanes and their evidence boundary.

The [Go store design](../decisions/issue-1792-runtime-store-design.md) describes the provider implementations and their protection boundaries.
The [Go Temporal design](../decisions/issue-1793-temporal-execution-design.md) describes the workflow and worker boundaries.

Each port slice changes the model before code.
Do not copy shared helpers.
Use the owner listed above.
Keep source limits in place.
Keep secrets out of logs.

It records typed APIs and updates the owning design's API commitment.
It reviews this overview when source commitments change.
`archcheck -view` prints the generated section for review; it does not overwrite the overview.
`archcheck -api` prints actual interfaces for comparison; it does not approve them.
The existing go-architecture CI job checks documentation and code changes.

The model and API declaration files have no custom byte, file-count, or nesting budgets.
The generic added-file size check skips these files and the captured OpenAPI description.
Syntax and secret scans still check them.
`archcheck` also checks architecture paths, hashes and Go types.
The checker shares parsed declarations within each model load.

Before running the architecture checker or its consumer API tests, run `go -C implementations/go mod download`.

This prepares the pinned product dependencies for offline type inspection.
The tooling test job and architecture job run this preparation before their checks.
Contract admission's independent model tests retain their recorded inputs in `admission/testdata/retained-model-inputs`.
Parity corpus refreshes preserve these original test baselines.
Product CI decodes and scans this retained store before running its Go tests.

<!-- The generated view lists package paths and API names. It is not prose. -->
<!-- ste-disable STE-5.1 -->



<!-- go-view -->

| Layer | Status | Allowed dependencies |
| --- | --- | --- |
| `base` | implemented packages |  |
| `contract` | implemented packages | base |
| `sdl` | implemented packages | contract, base |
| `processor` | implemented packages | sdl, contract, base |
| `backend` | implemented packages | contract, base |
| `runtime` | implemented packages | backend, processor, sdl, contract, base, conformance |
| `conformance` | implemented packages | backend, processor, sdl, contract, base |
| `app` | implemented packages | conformance, runtime, backend, processor, sdl, contract, base |
| `adapter` | implemented packages | app, runtime, contract, base |
| `command` | implemented packages | adapter, base, contract, sdl, processor, conformance |
| `parity` | implemented packages | adapter, conformance, app, base, contract, sdl, processor, runtime, backend |
| `tooling` | implemented packages | base, contract |

```mermaid
flowchart BT
    L0["base"]
    L1["contract"]
    L1 --> L0
    L2["sdl"]
    L2 --> L1
    L2 --> L0
    L3["processor"]
    L3 --> L2
    L3 --> L1
    L3 --> L0
    L4["backend"]
    L4 --> L1
    L4 --> L0
    L5["runtime"]
    L5 --> L4
    L5 --> L3
    L5 --> L2
    L5 --> L1
    L5 --> L0
    L5 --> L6
    L6["conformance"]
    L6 --> L4
    L6 --> L3
    L6 --> L2
    L6 --> L1
    L6 --> L0
    L7["app"]
    L7 --> L6
    L7 --> L5
    L7 --> L4
    L7 --> L3
    L7 --> L2
    L7 --> L1
    L7 --> L0
    L8["adapter"]
    L8 --> L7
    L8 --> L5
    L8 --> L1
    L8 --> L0
    L9["command"]
    L9 --> L8
    L9 --> L0
    L9 --> L1
    L9 --> L2
    L9 --> L3
    L9 --> L6
    L10["parity"]
    L10 --> L8
    L10 --> L6
    L10 --> L7
    L10 --> L0
    L10 --> L1
    L10 --> L2
    L10 --> L3
    L10 --> L5
    L10 --> L4
    L11["tooling"]
    L11 --> L0
    L11 --> L1
```

| Package owner | Layer | Cross-layer visibility | Consumer importable | Actual dependencies |
| --- | --- | --- | --- | --- |
| `implementations/go/base/address` | base | true | true | implementations/go/base/fault |
| `implementations/go/base/canonjson` | base | true | true | implementations/go/base/fault |
| `implementations/go/base/digest` | base | true | true |  |
| `implementations/go/base/ingress` | base | true | true | implementations/go/base/fault |
| `implementations/go/internal/base/jsonpointer` | base | true | false |  |
| `implementations/go/internal/base/randstream` | base | true | false | implementations/go/base/fault |
| `implementations/go/internal/base/urisafety` | base | true | false | implementations/go/base/fault |
| `implementations/go/internal/parity` | parity | false | false | implementations/go/backend/stub, implementations/go/base/address, implementations/go/base/canonjson, implementations/go/base/clock, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/command/authoring, implementations/go/conformance, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/validation, implementations/go/internal/adapter/cli, implementations/go/internal/adapter/mcp, implementations/go/internal/base/domain, implementations/go/internal/base/graph, implementations/go/internal/base/jsonpointer, implementations/go/internal/base/logrecord, implementations/go/internal/base/randstream, implementations/go/internal/base/secretref, implementations/go/internal/base/softwareversion, implementations/go/internal/base/timestamp, implementations/go/internal/base/urisafety, implementations/go/internal/base/value, implementations/go/internal/contract/corpus, implementations/go/internal/sdl/source, implementations/go/runtime/command, implementations/go/runtime/control, implementations/go/runtime/httpapi, implementations/go/runtime/provider, implementations/go/runtime/store |
| `implementations/tooling/go/arch` | tooling | false | true |  |
| `implementations/tooling/go/cmd/archcheck` | tooling | false | false | implementations/tooling/go/arch |
| `implementations/tooling/go/cmd/raesvet` | tooling | false | false | implementations/tooling/go/lint/getprefix, implementations/tooling/go/lint/gotwant, implementations/tooling/go/lint/wrapverb |
| `implementations/tooling/go/cmd/regressiontest` | tooling | false | false |  |
| `implementations/tooling/go/lint/getprefix` | tooling | false | true |  |
| `implementations/tooling/go/lint/gotwant` | tooling | false | true |  |
| `implementations/tooling/go/lint/wrapverb` | tooling | false | true |  |
| `implementations/go/base/clock` | base | true | true |  |
| `implementations/go/base/fault` | base | true | true |  |
| `implementations/go/internal/base/timestamp` | base | true | false | implementations/go/base/fault |
| `implementations/go/internal/base/softwareversion` | base | true | false | implementations/go/base/canonjson, implementations/go/base/digest, implementations/go/base/fault |
| `implementations/go/internal/base/domain` | base | true | false | implementations/go/internal/base/softwareversion, implementations/go/base/fault |
| `implementations/go/internal/base/value` | base | true | false | implementations/go/base/fault, implementations/go/base/canonjson |
| `implementations/go/internal/base/logrecord` | base | true | false | implementations/go/base/fault |
| `implementations/go/internal/base/graph` | base | true | false | implementations/go/base/fault |
| `implementations/go/internal/base/secretref` | base | true | false | implementations/go/base/fault |
| `implementations/go/internal/contract/corpus` | contract | true | false |  |
| `implementations/go/contract/binding` | contract | true | true |  |
| `implementations/go/contract/validation` | contract | true | true | implementations/go/internal/contract/corpus, implementations/go/contract/binding, implementations/go/base/ingress, implementations/go/base/fault, implementations/go/base/canonjson, implementations/go/internal/base/jsonpointer |
| `implementations/tooling/go/contractgen` | tooling | false | true |  |
| `implementations/tooling/go/cmd/contractgen` | tooling | false | false | implementations/tooling/go/contractgen |
| `implementations/go/contract/diagnostic` | contract | true | true | implementations/go/base/fault |
| `implementations/go/contract/concept` | contract | true | true | implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/diagnostic, implementations/go/contract/validation, implementations/go/internal/base/urisafety, implementations/go/internal/contract/corpus, implementations/go/internal/contract/packaged |
| `implementations/go/contract/profile` | contract | true | true | implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/binding, implementations/go/contract/concept, implementations/go/contract/diagnostic, implementations/go/contract/validation, implementations/go/internal/contract/corpus, implementations/go/internal/contract/domainprofile, implementations/go/internal/contract/packaged |
| `implementations/go/internal/contract/domainprofile` | contract | false | false | implementations/go/base/canonjson, implementations/go/base/digest, implementations/go/internal/base/urisafety |
| `implementations/go/internal/contract/capture` | contract | true | false | implementations/go/base/fault, implementations/go/contract/binding |
| `implementations/go/internal/contract/packaged` | contract | false | false | implementations/go/base/ingress, implementations/go/contract/validation |
| `implementations/go/contract/admission` | contract | true | true | implementations/go/base/address, implementations/go/base/canonjson, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/binding, implementations/go/contract/concept, implementations/go/contract/profile, implementations/go/contract/validation, implementations/go/internal/base/domain, implementations/go/internal/base/graph, implementations/go/internal/base/jsonpointer, implementations/go/internal/base/randstream, implementations/go/internal/base/softwareversion, implementations/go/internal/base/timestamp, implementations/go/internal/base/urisafety, implementations/go/internal/base/value, implementations/go/internal/contract/domainprofile, implementations/go/internal/contract/sdlrules, implementations/go/contract/diagnostic, implementations/go/internal/base/pyrepr, implementations/go/internal/contract/capture |
| `implementations/go/internal/sdl/source` | sdl | true | false | implementations/go/base/fault, implementations/go/internal/base/jsonpointer |
| `implementations/go/internal/sdl/authoring` | sdl | true | false | implementations/go/base/canonjson, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/concept, implementations/go/contract/diagnostic, implementations/go/contract/validation, implementations/go/internal/base/domain, implementations/go/internal/base/graph, implementations/go/internal/base/jsonpointer, implementations/go/internal/base/value, implementations/go/internal/contract/corpus, implementations/go/internal/contract/sdlrules, implementations/go/internal/sdl/source, implementations/go/sdl/module |
| `implementations/tooling/go/governance` | tooling | false | true | implementations/go/base/canonjson, implementations/go/base/clock, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/validation, implementations/tooling/go/acquire, implementations/tooling/go/internal/researchcapture |
| `implementations/tooling/go/cmd/policycheck` | tooling | false | false | implementations/go/base/canonjson, implementations/go/base/fault, implementations/tooling/go/governance |
| `implementations/tooling/go/acquire` | tooling | false | true | implementations/go/base/fault |
| `implementations/tooling/go/archive` | tooling | false | true | implementations/go/base/canonjson, implementations/go/base/fault |
| `implementations/tooling/go/install` | tooling | false | true | implementations/go/base/canonjson, implementations/tooling/go/archive, implementations/tooling/go/governance |
| `implementations/tooling/go/devtool` | tooling | false | true | implementations/go/base/fault, implementations/tooling/go/acquire, implementations/tooling/go/archive, implementations/tooling/go/governance, implementations/tooling/go/install |
| `implementations/tooling/go/bootstrap` | tooling | false | true | implementations/go/base/fault, implementations/tooling/go/acquire, implementations/tooling/go/archive, implementations/tooling/go/devtool, implementations/tooling/go/governance, implementations/tooling/go/install |
| `implementations/tooling/go/cmd/devartifact` | tooling | false | false | implementations/go/base/canonjson, implementations/go/base/fault, implementations/tooling/go/bootstrap, implementations/tooling/go/devtool, implementations/tooling/go/governance |
| `implementations/tooling/go/cmd/prooftool` | tooling | false | false | implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/concept, implementations/go/contract/profile, implementations/go/contract/validation, implementations/tooling/go/acquire, implementations/tooling/go/archive, implementations/tooling/go/governance, implementations/tooling/go/install |
| `implementations/tooling/go/cmd/researchcapture` | tooling | false | false | implementations/tooling/go/internal/researchcapture |
| `implementations/go/internal/contract/sdlrules` | contract | true | false | implementations/go/base/fault, implementations/go/contract/binding, implementations/go/internal/base/jsonpointer, implementations/go/internal/base/pyrepr |
| `implementations/go/sdl/module` | sdl | true | true | implementations/go/base/canonjson, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/internal/sdl/source |
| `implementations/go/sdl` | sdl | true | true | implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/concept, implementations/go/contract/diagnostic, implementations/go/internal/base/jsonpointer, implementations/go/internal/sdl/authoring, implementations/go/internal/sdl/source, implementations/go/sdl/module, implementations/go/base/canonjson, implementations/go/base/digest |
| `implementations/go/processor` | processor | true | true | implementations/go/base/address, implementations/go/base/canonjson, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/diagnostic, implementations/go/internal/base/jsonpointer, implementations/go/internal/base/pyrepr, implementations/go/internal/base/randstream, implementations/go/internal/base/value, implementations/go/processor/realization, implementations/go/sdl, implementations/go/internal/contract/capture |
| `implementations/go/processor/realization` | processor | true | true | implementations/go/base/address, implementations/go/base/canonjson, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/diagnostic, implementations/go/internal/base/domain, implementations/go/internal/base/jsonpointer, implementations/go/internal/base/softwareversion, implementations/go/internal/base/value, implementations/go/internal/contract/sdlrules, implementations/go/sdl, implementations/go/internal/base/pyrepr |
| `implementations/go/processor/planning` | processor | true | true | implementations/go/base/canonjson, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/diagnostic, implementations/go/contract/validation, implementations/go/internal/base/graph, implementations/go/internal/base/value, implementations/go/processor, implementations/go/processor/realization, implementations/go/sdl, implementations/go/internal/base/jsonpointer, implementations/go/internal/base/domain, implementations/go/internal/contract/capture |
| `implementations/go/internal/base/pyrepr` | base | true | false |  |
| `implementations/go/processor/comparison` | processor | true | true | implementations/go/base/canonjson, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/profile, implementations/go/contract/validation, implementations/go/internal/base/value, implementations/go/sdl |
| `implementations/go/processor/trial` | processor | true | true | implementations/go/base/canonjson, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/diagnostic, implementations/go/contract/validation, implementations/go/sdl, implementations/go/processor, implementations/go/processor/planning, implementations/go/internal/base/randstream |
| `implementations/go/runtime/experiment` | runtime | true | true | implementations/go/base/canonjson, implementations/go/base/clock, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/validation, implementations/go/processor/trial |
| `implementations/go/backend` | backend | true | true | implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/diagnostic, implementations/go/contract/profile, implementations/go/contract/runtime, implementations/go/contract/validation |
| `implementations/go/backend/stub` | backend | true | true | implementations/go/backend, implementations/go/base/clock, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/diagnostic, implementations/go/contract/runtime, implementations/go/internal/base/pyrepr, implementations/go/internal/base/timestamp, implementations/go/internal/base/value, implementations/go/internal/contract/corpus |
| `implementations/go/contract/runtime` | contract | true | true | implementations/go/base/address, implementations/go/base/canonjson, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/diagnostic, implementations/go/internal/base/value, implementations/go/internal/contract/runtimestate |
| `implementations/go/processor/analysis` | processor | true | true | implementations/go/base/canonjson, implementations/go/base/clock, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/concept, implementations/go/contract/diagnostic, implementations/go/contract/profile, implementations/go/contract/validation, implementations/go/internal/base/jsonpointer, implementations/go/processor, implementations/go/processor/comparison, implementations/go/sdl, implementations/go/internal/base/release |
| `implementations/go/internal/app/resources` | app | true | false | implementations/go/internal/contract/corpus |
| `implementations/go/internal/sdl/language` | sdl | true | false | implementations/go/base/fault, implementations/go/contract/diagnostic, implementations/go/internal/base/jsonpointer, implementations/go/internal/sdl/authoring, implementations/go/internal/sdl/source |
| `implementations/go/sdl/language` | sdl | true | true | implementations/go/contract/diagnostic, implementations/go/internal/sdl/language, implementations/go/sdl, implementations/go/internal/sdl/authoring, implementations/go/internal/sdl/source |
| `implementations/go/internal/app/pipeline` | app | true | false | implementations/go/base/fault, implementations/go/contract/binding, implementations/go/contract/diagnostic, implementations/go/processor, implementations/go/processor/planning, implementations/go/sdl, implementations/go/internal/sdl/authoring, implementations/go/internal/sdl/source |
| `implementations/go/internal/app/semantic` | app | true | false | implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/internal/app/pipeline, implementations/go/internal/sdl/authoring, implementations/go/internal/sdl/source, implementations/go/sdl, implementations/go/internal/base/logrecord |
| `implementations/go/internal/app/authoring` | app | true | false | implementations/go/base/fault, implementations/go/backend/stub, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/diagnostic, implementations/go/contract/profile, implementations/go/internal/app/pipeline, implementations/go/internal/app/resources, implementations/go/internal/sdl/authoring, implementations/go/internal/sdl/language, implementations/go/internal/sdl/source, implementations/go/processor, implementations/go/sdl, implementations/go/base/canonjson, implementations/go/base/ingress, implementations/go/contract/validation |
| `implementations/go/internal/contract/runtimestate` | contract | true | false | implementations/go/base/address, implementations/go/contract/admission, implementations/go/contract/diagnostic, implementations/go/internal/base/pyrepr, implementations/go/internal/base/timestamp |
| `implementations/go/conformance` | conformance | true | true | implementations/go/backend/stub, implementations/go/base/canonjson, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/concept, implementations/go/contract/diagnostic, implementations/go/contract/profile, implementations/go/contract/validation, implementations/go/internal/contract/corpus, implementations/go/internal/contract/runtimestate, implementations/go/internal/sdl/authoring, implementations/go/internal/sdl/source, implementations/go/processor, implementations/go/processor/planning, implementations/go/sdl, implementations/go/internal/base/pyrepr |
| `implementations/go/internal/conformance/evidence` | conformance | false | false | implementations/go/base/canonjson, implementations/go/base/digest, implementations/go/base/fault, implementations/go/contract/admission, implementations/go/contract/diagnostic, implementations/go/contract/validation, implementations/go/conformance |
| `implementations/go/conformance/realization` | conformance | true | true | implementations/go/contract/binding, implementations/go/contract/diagnostic |
| `implementations/go/cmd/raes-mcp` | command | false | false | implementations/go/internal/adapter/mcp, implementations/go/internal/base/logrecord, implementations/go/internal/base/release |
| `implementations/go/command/authoring` | adapter | true | true | implementations/go/internal/adapter/cli, implementations/go/internal/base/release |
| `implementations/go/internal/adapter/cli` | adapter | true | false | implementations/go/base/fault, implementations/go/internal/app/modules, implementations/go/internal/app/processing, implementations/go/internal/app/semantic, implementations/go/internal/base/logrecord, implementations/go/base/canonjson, implementations/go/contract/binding, implementations/go/contract/diagnostic |
| `implementations/go/internal/adapter/mcp` | adapter | true | false | implementations/go/internal/app/authoring, implementations/go/internal/base/logrecord |
| `implementations/go/internal/app/modules` | app | true | false | implementations/go/base/fault, implementations/go/internal/sdl/authoring, implementations/go/internal/sdl/source, implementations/go/sdl/module, implementations/go/base/canonjson |
| `implementations/go/internal/app/processing` | app | true | false | implementations/go/backend/stub, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/diagnostic, implementations/go/conformance, implementations/go/processor, implementations/go/processor/analysis, implementations/go/processor/planning, implementations/go/sdl, implementations/go/internal/app/modules |
| `implementations/go/internal/base/release` | base | true | false |  |
| `implementations/go/runtime/profile` | runtime | true | true |  |
| `implementations/go/runtime/execution` | runtime | true | true | implementations/go/base/fault, implementations/go/contract/binding |
| `implementations/go/runtime/provider` | runtime | true | true | implementations/go/base/address, implementations/go/base/canonjson, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/runtime, implementations/go/contract/validation, implementations/go/runtime/execution, implementations/go/runtime/experiment, implementations/go/internal/runtime/delivery, implementations/go/runtime/profile |
| `implementations/go/runtime/result` | runtime | true | true | implementations/go/base/address, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/runtime, implementations/go/contract/validation, implementations/go/processor |
| `implementations/go/runtime/control` | runtime | true | true | implementations/go/backend, implementations/go/base/address, implementations/go/base/canonjson, implementations/go/base/clock, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/diagnostic, implementations/go/contract/runtime, implementations/go/contract/validation, implementations/go/internal/runtime/delivery, implementations/go/processor, implementations/go/processor/planning, implementations/go/processor/realization, implementations/go/processor/trial, implementations/go/runtime/execution, implementations/go/runtime/experiment, implementations/go/runtime/profile, implementations/go/runtime/provider, implementations/go/runtime/result, implementations/go/runtime/store, implementations/go/sdl |
| `implementations/go/runtime/store` | runtime | true | true | implementations/go/base/address, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/runtime/profile, implementations/go/runtime/provider |
| `implementations/go/runtime/provider/providertest` | runtime | true | true | implementations/go/contract/binding, implementations/go/runtime/profile, implementations/go/runtime/provider |
| `implementations/tooling/go/cmd/researchcheck` | tooling | false | false | implementations/go/base/ingress, implementations/tooling/go/governance |
| `implementations/go/cmd/researchobserve` | command | false | false | implementations/go/base/canonjson, implementations/go/base/ingress, implementations/go/command/authoring, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/concept, implementations/go/contract/diagnostic, implementations/go/contract/profile, implementations/go/contract/validation, implementations/go/internal/base/pyrepr, implementations/go/conformance, implementations/go/conformance/realization, implementations/go/internal/contract/sdlrules, implementations/go/internal/sdl/authoring, implementations/go/internal/sdl/source, implementations/go/processor, implementations/go/processor/analysis, implementations/go/processor/planning, implementations/go/sdl |
| `implementations/tooling/go/internal/researchcapture` | tooling | false | false | implementations/go/base/canonjson, implementations/go/base/fault, implementations/go/base/ingress |
| `implementations/tooling/go/cmd/goverify` | tooling | false | false | implementations/tooling/go/internal/verification |
| `implementations/tooling/go/internal/verification` | tooling | false | false | implementations/go/base/clock, implementations/go/base/fault, implementations/tooling/go/arch, implementations/tooling/go/devtool, implementations/tooling/go/governance, implementations/tooling/go/internal/release |
| `implementations/go/internal/runtime/delivery` | runtime | false | false | implementations/go/base/canonjson, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/validation, implementations/go/runtime/execution |
| `implementations/go/runtime/temporal` | runtime | true | true | implementations/go/backend, implementations/go/base/clock, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/internal/runtime/delivery, implementations/go/runtime/execution |
| `implementations/go/runtime/conformance` | runtime | true | true | implementations/go/backend, implementations/go/base/canonjson, implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/conformance, implementations/go/conformance/realization, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/diagnostic, implementations/go/contract/runtime, implementations/go/contract/validation, implementations/go/processor, implementations/go/processor/planning, implementations/go/runtime/archive, implementations/go/runtime/control, implementations/go/runtime/provider, implementations/go/runtime/store, implementations/go/sdl |
| `implementations/go/runtime/httpapi` | adapter | true | true | implementations/go/base/address, implementations/go/base/canonjson, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/runtime, implementations/go/contract/validation, implementations/go/runtime/control, implementations/go/runtime/execution, implementations/go/runtime/profile, implementations/go/runtime/release |
| `implementations/go/runtime/archive` | runtime | true | true | implementations/go/base/digest, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/validation, implementations/go/sdl |
| `implementations/go/runtime/command` | adapter | true | true | implementations/go/command/authoring, implementations/go/runtime/store |
| `implementations/go/runtime/release` | base | true | true |  |
| `implementations/go/cmd/raes` | command | false | false | implementations/go/command/authoring, implementations/go/runtime/command, implementations/go/runtime/release |
| `implementations/tooling/go/cmd/crossingcheck` | tooling | false | false | implementations/go/base/canonjson, implementations/go/base/fault, implementations/go/base/ingress, implementations/go/contract/admission, implementations/go/contract/concept, implementations/go/contract/profile, implementations/go/contract/validation, implementations/tooling/go/governance |
| `implementations/go/internal/runtime/crossingobserve` | runtime | false | false | implementations/go/base/canonjson, implementations/go/base/ingress, implementations/go/backend/stub, implementations/go/contract/admission, implementations/go/contract/binding, implementations/go/contract/runtime, implementations/go/runtime/control, implementations/go/runtime/provider, implementations/go/runtime/store, implementations/go/runtime/profile |
| `implementations/tooling/go/internal/release` | tooling | false | false | implementations/go/base/fault, implementations/go/base/ingress, implementations/tooling/go/archive, implementations/tooling/go/governance |
| `implementations/tooling/go/cmd/releaseevidence` | tooling | false | false | implementations/tooling/go/internal/release |

| Consumer repository owner | Module |
| --- | --- |
| rae | `github.com/OpenRAE/rae/implementations/go` |
| runtime | `github.com/OpenRAE/runtime/implementations/go` |

| Planned public package | Owner | Operations / types | Public dependencies | Consumers | Delivery issues |
| --- | --- | --- | --- | --- | --- |
| `github.com/OpenRAE/rae/implementations/go/base/fault` | rae | Error, Category, CategoryOf, New |  | environment-packs, lilrae, runtime | #1892 |
| `github.com/OpenRAE/rae/implementations/go/base/ingress` | rae | Limits, Parse | rae:base/fault | environment-packs, lilrae, runtime | #1892 |
| `github.com/OpenRAE/rae/implementations/go/base/canonjson` | rae | JCS, Sorted | rae:base/fault | environment-packs, lilrae, runtime | #1892 |
| `github.com/OpenRAE/rae/implementations/go/base/digest` | rae | SHA256, NewChecksum |  | environment-packs, lilrae, runtime | #1892 |
| `github.com/OpenRAE/rae/implementations/go/base/address` | rae | Valid, Render, PlanRoot | rae:base/fault | environment-packs, lilrae, runtime | #1892 |
| `github.com/OpenRAE/rae/implementations/go/base/clock` | rae | Clock, Read, StartElapsed, System |  | environment-packs, lilrae, runtime | #1892 |
| `github.com/OpenRAE/rae/implementations/go/contract/binding` | rae | Field, MaterializationArchiveRecordV1, RuntimeSnapshotV1, BackendManifestV2, AdmittedTrialPlanV1, BackendRuntimeDescendantsV1 |  | environment-packs, lilrae, coldlight, runtime | #1892 |
| `github.com/OpenRAE/rae/implementations/go/contract/validation` | rae | New, Validator, Value, Validator.CheckSchema, Validator.DecodeSchema, Validator.Defaulted, Value.JSON, Value.Transport | rae:base/ingress | environment-packs, lilrae, coldlight, runtime | #1892 |
| `github.com/OpenRAE/rae/implementations/go/contract/admission` | rae | AdmitFragment, ApparatusManifest, ApparatusManifestKey, ArtifactSatisfaction, AssociatedArtifactLimits, AssociatedArtifactSetDigest, AssociatedArtifactsContext, BackendPreparationCommitments, BindingOwner, BindingValue, CheckAugmentationPreparation, CheckBackendContractVersions, CheckDomainProfileBindings, CheckEvidenceRequirementRelations, CheckFragment, CheckFragmentBudget, MaxParticipantControlOccurrences, CheckPlanProfileAuthority, CheckPlanProfileSelection, CheckPortableNodeInventory, CheckPreparationOperations, CheckPreparedSnapshot, CheckTransport, CheckTransportTree, ComparisonCoordinate, ComparisonImpactScope, ComposeMaterializationContent, ConfigurationOverride, ConstraintLimits, ConstraintLimits.Validate, ControlContextAssetReference, ControlContextSelection, DefaultAssociatedArtifactLimits, DefaultConstraintLimits, DiscoverExperiments, DomainProfileContextDigest, EnvelopeProbeCandidate, EnvelopeProbeCandidates, EnvelopeProbeField, EnvelopeProbeScope, EnvelopeSubsumptionDiagnostics, EnvelopeWitnessProjection, EvaluateRealizationConstraint, EvidenceScenario, ExactRepresentation, ExecutionPolicyCapabilityGaps, ExperimentEvidenceInputs, ExperimentEvidenceRequirementRelation, ExperimentModelProjection, ExperimentProjection, Fragment, FragmentProfile, ImplementationIdentity, LoadAssociatedManifest, LoadExperiment, ManifestModelProjection, MaterializationArchive, MaterializationCompiler, MaterializationContentMatches, MaterializationInventoryContext, New, NormalizeBackendManifest, NormalizeObservationDemands, NormalizeRealizationLiteral, ObservationDemandResolution, ObservationDemandSelection, ObservationFieldSelector, ParseExperiment, ParsePythonPattern, ParticipantConfiguration, ParticipantConfigurationRequest, ParticipantConfigurationValidator, ParticipantControlContextValidator, ParticipantFeatureSupportGaps, ParticipantManifestKey, ParticipantOutcomeInterpretationRecord, ParticipantResourceMeasureSupported, ProcessResourceLimitCapabilityAdmits, ProjectProcessIdentity, ProjectProcessResourceLimit, PythonPatternSyntax, PythonPatternSyntax.NamedCharacter, RealizationClosure, RealizationCollectionProfile, RealizationConstraintBinding, RealizationConstraintBuildResult, RealizationMemberDiagnostics, RealizationNormalizationMetadata, RealizationOfferAdmits, RealizationOpenOfferDiagnostics, RealizationScope, RealizeParticipantConfiguration, RealizedConfigurationValue, ResolveExecutionPolicy, ResolvePlanProfileAuthority, ResolveSDLObservationScopeWithProfiles, ResolvedImportProvenance, RestoreMaterializationArchive, AdmitRuntimeDescendantInventory, SDLPhaseOwner, ScenarioBindingResolution, ScenarioBindingTargetResolver, SealTrialPlan, SelectObservationDemand, SupersedeTrialRunJSON, TrialEntryOrder, TrialPlanProjection, TrialRunInputs, TrialStudyInputs, ValidateAssociatedManifest, ValidateExperimentBindingTargets, ValidateExperimentRun, ValidateParticipantConfigurationSelection, ValidateTrialRun, ValidateTrialRunJSON, ValidateTrialStudy, Validator, Validator.CheckPortable, Validator.Validate, ValueFreeAccountPlacement, DeriveControlComposition, ParticipantControlEffectRequest, ParticipantControlEffectRequestV2, CheckMixedBackendBindings, AssessParticipantTemporalGuarantee | rae:base/ingress, rae:contract/binding, rae:contract/diagnostic, rae:contract/validation | environment-packs, lilrae, coldlight, runtime | #1781, #1787, #1788, #1892, #1963, #1790, #1794, #1795 |
| `github.com/OpenRAE/rae/implementations/go/contract/concept` | rae | Load, Authority, Document, Authority.Documents, Vocabulary, Authority.Vocabulary, Authority.ScopeVocabulary, Authority.Permits, Authority.CheckScope, Family, Authority.Family, Authority.Families, Relation, RelationCatalog, RelationCatalog.Relation, Authority.RelationCatalog, Authority.CurrentRelationCatalog, Subject, SnapshotTerm, SchemeSnapshot, BindingResolution, ResolutionOutcome, ResolutionOutcome.Admitted, Authority.AdmitBindings, Authority.PinnedSnapshots | rae:contract/diagnostic, rae:contract/validation | environment-packs, lilrae, runtime | #1781 |
| `github.com/OpenRAE/rae/implementations/go/contract/profile` | rae | Load, Profiles, Profiles.Documents, RelationProfile, BehavioralClaim, Profiles.RelationProfileIDs, Profiles.RelationProfile, Profiles.CheckBehavioralClaim, ValidationCatalog, ValidationProfile, Profiles.ValidationCatalog, Profiles.SelectValidationProfile, CompletenessTaxonomy, CompletenessAssessment, CompletenessResult, Profiles.CompletenessTaxonomy, Profiles.CompletenessAssessment, EvaluateCompleteness, ComparisonProfile, Profiles.ComparisonProfile, DomainLimits, DefaultDomainLimits, DomainLimits.Validate, DomainCoordinate, DomainResolution, DomainAdmissionReport, DomainAdmissionReport.Admitted, DomainDefinitionDigest, Profiles.ResolveDomainProfile, Profiles.AdmitDomainBindings, Profiles.ParseDomainBinding, AdmitComparisonProfile, Profiles.CheckBehavioralClaimInCatalog | rae:contract/binding, rae:contract/concept, rae:contract/diagnostic, rae:contract/validation | environment-packs, lilrae, runtime | #1781, #1787, #1789 |
| `github.com/OpenRAE/rae/implementations/go/contract/diagnostic` | rae | Diagnostic, Range, Error, FromExtension | rae:base/fault | environment-packs, lilrae, coldlight, runtime | #1781, #1782, #1783, #1796 |
| `github.com/OpenRAE/rae/implementations/go/sdl` | rae | AdmitFamily, AdmitInstantiated, AdmitProspectiveContent, ArtifactRequirements, AuthoredScenario, CanonicalBytes, CanonicalDigest, ComparisonProjection, ComparisonSubject, ConceptSubjects, DefaultLimits, DefaultParseOptions, DescriptorProfiles, DocumentBytes, EnvelopeMembershipDiagnostics, EnvelopeProbe, EnvelopeProbes, EnvelopeWitness, EvidenceScenario, Instantiate, InstantiatedScenario, Limits, Limits.Validate, MigrationPolicy, ModelBytes, NormalizeCapabilityValue, NormalizeConcernValue, NormalizeNodeValue, ObservationScopes, ParameterDerivationImage, Parse, ParseContext, ParseFile, ParseFileWithContext, ParseOptions, ParseOptions.Validate, ParseSourceWithContext, ParseSources, ParseWithContext, ProjectComparison, ProspectiveContent, ReferenceBindings, ReferenceBindingsFor, Requirement, ResolveBindingTarget, ResolveRealizationDesignation, ResolveRealizationDesignationForNamespace, Scenario, Select, SourceContext, Validate, ValidateExperimentSelectionAgainstFamily, ValidateNodeRealizationContext, ValidateTreatment, VariationOutcomes, InstantiateWithProfile, RenderSource, AdmitSnapshotWithContext | rae:contract/admission, rae:contract/binding, rae:contract/concept, rae:contract/diagnostic, rae:sdl/module | environment-packs, lilrae, runtime | #1782, #1783, #1784, #1785, #1790, #1789 |
| `github.com/OpenRAE/rae/implementations/go/sdl/module` | rae | LockfileName, Lockfile, Admitter, TrustPolicy, LoadLockfile, ResolveLock, LockRecord, VerificationFacts, RegistryTrust, Policy, DefaultPolicy, Policy.AdmitModule, DecodeLockfile, PublicationAdmitter, SourceAdmitter |  | environment-packs, lilrae, runtime | #1785 |
| `github.com/OpenRAE/rae/implementations/go/sdl/language` | rae | Edit, EditResult, ApplyEdit, Completions, Diagnostics, Format | rae:contract/diagnostic, rae:sdl | environment-packs, lilrae | #1786 |
| `github.com/OpenRAE/rae/implementations/go/processor` | rae | Compilation, Compile, CompileInstantiated, RuntimeModel, TimeModelContract, ScenarioComponentOptions, ComponentOptions, CompiledComponentOptions, CompileOptions, CompileWithOptions, CompileMaterialized, Manifest, CompiledScenario, Resource, ResourcePayload, NodeCapabilities, Definition, ObservationDemand, CaptureDemand, ExecutionPolicy, AdmitCompilation, AdmitRuntimeModel, EvaluationFacts, CapabilityConstraint, TimeDomain, Clock, TimeMapping, TimePolicy, TemporalConstraint, CompiledTimeModel, DomainTopology, ArtifactConsumer, ArtifactFacts, ServiceMaterialization, Scalar, ResolveRealization, ResolveParticipantActionArguments, ParticipantFailureClass, ParticipantActionResultViolations, ParticipantOutcomeInterpretationViolations, ParticipantTemporalStateMachineViolations, ParticipantBehaviorHistoryViolations, ParticipantJointActionViolations, GeneratedArtifactConsumers, CaptureInputs, CompileCaptureDemands, PreparedResourceContext, DecisionExposureScope, DecisionExposurePolicy, DecisionExposureQuery, DecisionExposureAuthorization, DecisionExposureResolver, ProjectParticipantDecisionSurfaceV1, ProjectParticipantDecisionSurfaceV2, ParticipantDecisionAnchorOrder, ParticipantActivityInteger, ParticipantInvocationTools | rae:contract/binding, rae:contract/diagnostic, rae:sdl, rae:contract/admission, rae:processor/realization | environment-packs, lilrae, runtime | #1787, #1794, #1795 |
| `github.com/OpenRAE/rae/implementations/go/processor/planning` | rae | Plan, Result, PlanWithManifest, ExecutionPlan, IsPlannerProduced, Scope, Closure, ApparatusDefaultResolver, ArtifactAvailability, MixedControlAdmission, Options, RequirementKey, PlanningContext, NewMixedControlAdmission, Actions, Reconciliation, Reconcile, AssumedSnapshot, PreparedSelection, CheckPreparedSelection, CheckPreparedDelivery, SanitizePreparedSnapshot, ProvisioningOnly | rae:contract/admission, rae:contract/binding, rae:contract/diagnostic, rae:contract/validation, rae:processor, rae:processor/realization | environment-packs, lilrae, runtime | #1787, #1796 |
| `github.com/OpenRAE/rae/implementations/go/processor/trial` | rae | Request, Compile, PlanBatchSchedule, ScheduledEntry, BatchSchedule, ParticipantManifestKey, ApparatusManifestKey, ConfigurationValidatorKey, Limits, MixedCompositionLimits, Result, DefaultLimits, DefaultMixedCompositionLimits, Limits.Validate, MixedCompositionLimits.Validate, RealizationInputs, Realization, RealizationOptions, InstantiateEntry, RealizeEntry, ControlContextProvider, ReplacementRequest, ReplacementResult, CompileContext, Readmit, CompileReplacement, RealizationAssignmentKey, PlanBatchScheduleValue | rae:contract/admission, rae:contract/binding, rae:contract/diagnostic, rae:contract/validation, rae:processor/planning, rae:sdl | environment-packs, lilrae, runtime | #1788 |
| `github.com/OpenRAE/rae/implementations/go/processor/realization` | rae | ProjectConcern, ConcernDescriptors, HasRequiredObservationSupport, Descriptor, Requirement, Authority, Resolution, Compile, Resolve, Equivalent, SanitizeSnapshot, Decision, ResolveOptions, ValueConstraint, ProcessResourceLimit, AdmitRequirement, EvaluationOptions, Provenance, Evaluation, Evaluate, ArtifactAvailability, ArtifactSupport, SelectionAdmits, CompilePreparedNode, SanitizePreparedNodeSnapshot, PlannedAuthorityDiagnostics, PlannedRequirements, EvaluatePlanned, CleanupPlannedDiagnostics | rae:contract/admission, rae:contract/binding, rae:contract/diagnostic, rae:sdl | environment-packs, lilrae, runtime | #1787 |
| `github.com/OpenRAE/rae/implementations/go/processor/analysis` | rae | Analyze, AnalyzeContext, ReplayContext, OpenSolver, Request, Result, SourceInput, JSONInput, ComparisonInput, AuthoringOutput, AuthoringInput, Solver | rae:contract/diagnostic, rae:contract/profile, rae:contract/validation, rae:processor, rae:processor/comparison, rae:sdl | lilrae, runtime | #1789 |
| `github.com/OpenRAE/rae/implementations/go/backend` | rae | AugmentationPreparer, AutonomousActionBinding, AutonomousParticipantRuntime, ControlledAutonomousParticipantRuntime, CoordinatedParticipantResetRuntime, CoordinatedParticipantTimeRuntime, DeliveryInvocationParticipantRuntime, DeliveryToolActionPort, Evaluator, InventoryReporter, InvocationToolActionPort, InvocationToolParticipantRuntime, LoadProfile, Manifest, MixedBridge, MixedStageReader, MixedTimeCoordinator, OperationProvider, Orchestrator, ParticipantControlProvider, ParticipantControlProviderV2, ParticipantRuntime, ParticipantStageResolver, PreparingProvisioner, ProfilePreparingProvisioner, Provisioner, RecoveryObserver, RequireInjectOccurrenceProvider, RequireMixedService, RequireOperationProvider, TimeRuntime | rae:contract/admission, rae:contract/binding, rae:contract/diagnostic, rae:contract/runtime, rae:contract/validation | environment-packs, lilrae, runtime | #1790 |
| `github.com/OpenRAE/rae/implementations/go/backend/stub` | rae | Configuration, DefaultOptions, Evaluator, Manifest, ManifestWithVersion, NewEvaluator, NewEvaluatorWithConfiguration, NewOrchestrator, NewOrchestratorWithConfiguration, NewParticipantRuntime, NewParticipantRuntimeWithConfiguration, NewProvisioner, NewProvisionerWithConfiguration, Options, Orchestrator, ParticipantRuntime, Provisioner | rae:backend, rae:base/clock, rae:contract/binding | environment-packs, lilrae, runtime | #1790 |
| `github.com/OpenRAE/rae/implementations/go/conformance` | rae | ValidateFixture, ValidateProcessor, ValidateModularReport, ModularControlEvidence, ModularOwnerObservation, NewChecker, Checker, Report, Case, Claim, Fixtures, BoundedClaim, ClaimScope | rae:contract/admission, rae:contract/binding, rae:contract/diagnostic, rae:contract/validation, rae:processor, rae:processor/planning | lilrae, runtime | #1796 |
| `github.com/OpenRAE/rae/implementations/go/command/authoring` | rae | Command, Commands, Parameter, Streams |  | runtime | #2083, #1797 |
| `github.com/OpenRAE/runtime/implementations/go/runtime/control` | runtime | AdmissionAudit, AdmitTrialUnitRequest, ApparatusSummary, AssignedTrial, AssignedTrialRequest, AugmentationContentCompiler, Authority, Command, Components, ControlInstallation, ControlPlane, ControlPlane.AdvanceTrial, ControlPlane.AssignTrial, ControlPlane.AssignedTrialControl, ControlPlane.Audit, ControlPlane.BindAssignedTrial, ControlPlane.ExperimentRecords, ControlPlane.IngestTrialOutcome, ControlPlane.Operation, ControlPlane.Snapshot, ControlPlane.Submit, ControlPlane.TransitionParticipant, ControlResolution, ControlResolver, ControlResolverV2, ControlStageBinding, CrossingActionTransformer, CrossingControlTransformer, CrossingCut, CrossingEvidence, CrossingGates, CrossingIntent, CrossingResolution, CrossingResolver, CrossingTransformation, CrossingValidation, CrossingView, CrossingViewTransformer, CutResolver, DefaultSupervision, DeliveryCutResolver, EffectKind, EffectOperation, EffectRealization, ExperimentProgress, ExperimentReplacement, ExperimentRequest, FlowSinkRequest, FlowSinkResolution, FlowSinkResolver, Health, Identity, InjectAdmission, InjectCaptureResult, InjectDeliveryBinding, InjectDeliveryResolver, InjectExecutionResolver, InjectResolution, InvocationCutResolver, LiveCut, Liveness, MaterializationArchivePublisher, MixedBackendInstallation, MixedBackendService, MixedControlBinding, MixedRuntimeBinding, MixedRuntimeInstallation, MixedRuntimeRequest, MixedRuntimeService, MixedRuntimeServiceFor, MixedServiceIdentity, MixedTransitionEvaluation, MixedTransitionEvaluator, New, NewInjectDeliveryBinding, NewMixedControlBinding, NewMixedRuntimeBinding, NewParticipantControlBinding, NewParticipantEpisodeBinding, NewSchedulingBinding, NewTarget, NewTargetWithOptions, ObservationCapability, ObservationItem, ObservationProvider, ObservationReader, ObservationRequest, ObservationSelector, OperationalSummary, Options, OwnerDescription, OwnerInfo, Pacer, ParticipantAudienceBinding, ParticipantCancellationStatus, ParticipantCommand, ParticipantCommandInput, ParticipantContextRequest, ParticipantContexts, ParticipantControlBinding, ParticipantControlSubmission, ParticipantDecisionResolver, ParticipantDecisionSelection, ParticipantEpisodeBinding, ParticipantEpisodeImplementation, ParticipantOutcomeRequest, ParticipantSelectionRequest, ParticipantService, ParticipantServiceFor, ParticipantTransition, ParticipantViewScope, PlanCommand, PlanDocumentCommand, PlanPhase, Readiness, ReconcileWorkflowTimeouts, RecordAdmissionAudit, RecordParticipantControls, RecordWorkerObservation, RegisteredPlan, Request, ResolutionDisposition, ResolutionRequest, ResolvedInjectOutcome, RetryTrialRuntimeServices, RunContext, RunProgress, SchedulingBinding, SchedulingRequest, SchedulingService, SchedulingServiceFor, SequenceOptions, Supervision, SupervisionAction, SupervisionRequest, Target, TargetOptions, TimeAction, TimeControl, TimeRequest, TrialArchiveOwner, TrialCaptureObservation, TrialCleanupObservation, TrialConfigurationObservation, TrialExecutionObservation, TrialObservation, TrialOutcomeVerifier, TrialRetryObservation, TrialRuntimeServices, TrialUnitRequest, TrialUnitRequest.CleanupPlan, TrialUnitRequest.ExecutionControls, TrialUnitRequest.ParticipantConfigurations, TrialUnitRequest.RunID, TrialUnitResult, ViewEvidenceRequest, WorkerReference | rae:backend, rae:base/clock, rae:contract/admission, rae:contract/binding, rae:contract/runtime, rae:contract/validation, rae:processor, rae:processor/planning, rae:processor/realization, rae:processor/trial, rae:sdl, runtime:runtime/execution, runtime:runtime/experiment, runtime:runtime/profile, runtime:runtime/provider, runtime:runtime/result | coldlight, lilrae | #1791, #1794, #1795, #1796, #1797, #1803 |
| `github.com/OpenRAE/runtime/implementations/go/runtime/provider` | runtime | Store, AtomicStore, OperationChangeReader, OperationChanges, LeaseProvider, OwnerLease, Capabilities, SnapshotState, AuditEvent, OperationRecord, OperationAdmissionContext, ClaimIdentity, ClaimState, Transition, NewClaimBlock, ClaimOptions, TerminalCommitMode, TerminalCommit, DecodeOperationRecord, RecordsEqual, IdempotencyClaimIdentity, ValidateIdempotencyReplay, ValidateNewClaim, ValidateInvocationTransition, LedgerIdentity, SequenceDecision, RuntimeDecision, RuntimeStoreDigest, NewSequenceDecision, DecodeRuntimeDecision, ValidateIdenticalDecision, ObservationMetadata, ObservationResult, InvocationState, WorkflowState, OperationRecordData, NewOperationRecord, OperationData, RetainedObservation, ValidateOperationTransition, HistoryHead, OwnerBinding, OwnerBinding.MatchesOwner | rae:contract/admission, rae:contract/binding, rae:contract/runtime, rae:contract/validation, runtime:runtime/execution, runtime:runtime/profile | coldlight, lilrae | #1791, #1792, #1794 |
| `github.com/OpenRAE/runtime/implementations/go/runtime/execution` | runtime | Adapter, Request, LocalAdapter, Lane, EngineReference, DeliveryBinding, RuntimeSequenceReference, Dispatcher, InvocationGrant, ControlDeliveryGrant, WorkerAuthority, NewLocal | rae:contract/binding | coldlight, lilrae | #1793 |
| `github.com/OpenRAE/runtime/implementations/go/runtime/temporal` | runtime | New, Adapter, Configuration, Worker, ClientOptions, Client, WorkerOptions, DefaultConfiguration, Dial, NewWorker, Configuration.Validate, RuntimeWorkerOptions, NewRuntimeWorker | rae:backend, runtime:runtime/execution | coldlight | #1793 |
| `github.com/OpenRAE/runtime/implementations/go/runtime/result` | runtime | AdmitResult, Context, EvidenceResolver, WorkflowStepEvidenceResolver, AdmitApplyResult, AdmitStepResult | rae:contract/admission, rae:contract/binding, rae:contract/runtime, rae:contract/validation, rae:processor | lilrae, coldlight | #1791, #1794, #1795 |
| `github.com/OpenRAE/runtime/implementations/go/runtime/profile` | runtime | ID, P0, P1, P2, P3, Capability, Claim, Declaration, StoreCapabilities, DeclarationFor, Select, RequireCapabilities, CoreCapabilities, ErrProfileUnavailable, NewStoreCapabilities, StoreCapabilities.Values, ActorBoundary, RecoveryObservationRequirement |  | coldlight, lilrae | #1791, #1792 |
| `github.com/OpenRAE/rae/implementations/go/contract/runtime` | rae | ApplyResult, BindParticipantAction, CheckParticipantOutcomeHistory, CheckSnapshotResults, EpisodeInitializeRequest, EpisodeResetRequest, EpisodeRestartRequest, EpisodeTerminateRequest, InvocationToolIdentity, MarshalParticipantAction, MaterializationSubmission, NativeActionExecution, NativeActionInvoker, NativeActionOutcome, NewMaterializationSubmission, NormalizeParticipantBehaviorEvent, ObservedOperatingSystemIdentity, ParticipantActionApplyResult, ParticipantActionInput, ParticipantActionInputFor, ParticipantActionRequest, ParticipantBehaviorHistoryDigest, ParticipantModelOmitsEmpty, ParticipantModelWireForm, ParticipantOutcomeObservationRef, ParticipantOutcomeProjection, PrepareForRequest, ProjectParticipantOutcome, ProvisionOperation, RealizationObservationDisclosure, RealizationPreparation, RecoveryObservationRequest, RecoveryObservationResult, ToolActionDecision, ToolActionReceipt, ToolActionRequest, UnmarshalParticipantAction | rae:contract/admission, rae:contract/binding, rae:contract/diagnostic | lilrae, runtime | #1790, #1791 |
| `github.com/OpenRAE/rae/implementations/go/processor/comparison` | rae | Artifact, Options, FromScenario, FromDocument, FromModule, Coordinate, BuildImpactScope, Analyze | rae:contract/admission, rae:contract/profile, rae:contract/validation, rae:sdl | environment-packs, lilrae, runtime | #1787 |
| `github.com/OpenRAE/runtime/implementations/go/runtime/experiment` | runtime | Accounting, Archive, AssignedTrial, AtomicJournal, BindAssigned, Coordinator, Decision, DecodeDecision, EvidenceInputs, EvidenceReader, Host, Identity, Journal, New, Observation, Options, OutcomeVerifier, OwnerCaller, Phase, Progress, RecordBundle, RecordOptions, RecordSource, RunMetadata, Trial | rae:base/clock, rae:contract/admission, rae:contract/binding, rae:processor/trial | lilrae, coldlight | #1788, #1791, #1803 |
| `github.com/OpenRAE/runtime/implementations/go/runtime/store` | runtime | DurableStore, PostgreSQLConfig, NewMemory, NewSQLite, NewPostgreSQL, InitializePostgreSQL, ClaimRuntimeDecisions, RunMaintenance, DurableStore.MatchesOwner | runtime:runtime/provider | coldlight, lilrae | #1792 |
| `github.com/OpenRAE/runtime/implementations/go/runtime/provider/providertest` | runtime | TestStore | runtime:runtime/provider | coldlight, lilrae | #1792 |
| `github.com/OpenRAE/rae/implementations/go/conformance/realization` | rae | Request, Evidence, Harness, OperationInventoryDiagnostics, ObservationDiagnostics, TransformationDiagnostics | rae:contract/binding, rae:contract/diagnostic | runtime | #1796 |
| `github.com/OpenRAE/runtime/implementations/go/runtime/conformance` | runtime | New, Runner, Target, TargetOptions, Runner.CheckTarget, Runner.CheckModular, Runner.CheckMixed, Runner.CheckTemporal, PolicyHarness, OpacityHarness, ModularHarness, MixedHarness | rae:backend, rae:conformance, rae:conformance/realization, rae:contract/admission, rae:contract/binding, rae:contract/runtime, rae:processor, rae:processor/planning, runtime:runtime/archive, runtime:runtime/control | lilrae | #1796 |
| `github.com/OpenRAE/runtime/implementations/go/runtime/httpapi` | runtime | New, Options, Security, DefaultSecurity, Principal, Role, SubjectBinding, Handler | rae:base/address, rae:base/canonjson, rae:base/fault, rae:base/ingress, rae:contract/admission, rae:contract/binding, rae:contract/runtime, rae:contract/validation, runtime:runtime/control, runtime:runtime/execution, runtime:runtime/profile, runtime:runtime/release | runtime | #1797 |
| `github.com/OpenRAE/runtime/implementations/go/runtime/archive` | runtime | Open, Archive | rae:base/digest, rae:base/fault, rae:base/ingress, rae:contract/admission, rae:contract/binding, rae:contract/validation, rae:sdl | runtime | #1797 |
| `github.com/OpenRAE/runtime/implementations/go/runtime/command` | runtime | Commands, Run | rae:command/authoring, runtime:runtime/store | runtime | #1797 |
| `github.com/OpenRAE/runtime/implementations/go/runtime/release` | runtime | Version |  | runtime | #1797 |

| Executable | Publisher | Entry point | Public composition dependencies |
| --- | --- | --- | --- |
| `raes` | runtime | `github.com/OpenRAE/runtime/implementations/go/cmd/raes` | rae:command/authoring, runtime:runtime/command, runtime:runtime/release |
| `raes-mcp` | rae | `github.com/OpenRAE/rae/implementations/go/cmd/raes-mcp` | rae:sdl/language, rae:processor, rae:contract/admission |

<!-- go-consumer 7c13c818c0fdc279d84349b9f0d7d40b329a657094042417de4c54ce8bb94c2a -->

| Trust-view evidence | SHA-256 |
| --- | --- |
| `contracts/schemas/experiment-core/materialization-archive-record-v1.json` | `fb61b1d9bb70ffedf7fec94325c3751a29ef7db7f6e8bea8fc96c064d101ba90` |
| `docs/decisions/adrs/adr-036-sdl-processor-runtime-module-boundaries.md` | `c5201fa70c4ec42ba652acd92b92bb98493c107f273ec3e319477ad58d9febb9` |
| `docs/decisions/adrs/adr-066-observability-evidence-plane-separation.md` | `938ce2443ce7bd9e5cfa151d9740610ac23fa4338efa48c3cb022c7543bab24a` |
| `docs/decisions/adrs/adr-104-runtime-control-plane-architecture.md` | `790d2c4119d2c37562aaad3d5cee3ffa4740ac150511f035f3376dd46d28e4b0` |
| `docs/decisions/adrs/adr-107-artifact-promotion-and-release-admission.md` | `054bcf18e86c99aaa979cab7eac10b895ce7d068fc02ffa5fa8d24aff25f02e3` |
| `docs/decisions/adrs/adr-113-reusable-execution-machinery.md` | `6d904befc0d37d44b07ed083d297c7a0e3ba0d520d79f9ddce1999477c78e91d` |
| `docs/decisions/adrs/adr-115-concrete-backends-owned-outside-raes.md` | `e7994a017f64937bfa48edfb8600b933e2acca330a2d5ebaef8a6ae95fcc91be` |
| `docs/decisions/adrs/adr-116-shared-exceptions-and-operational-logging.md` | `a4e20904762d23ff25162b910ab91032fdaac84b38ef727401c7fe501dde6ffa` |
| `docs/decisions/adrs/adr-119-consumer-parse-of-supplied-sdl-sources.md` | `b29df4c1c6dcb690d540532011f498a0a1afbe794877ec38e5b80d8cb66b5442` |
| `docs/decisions/adrs/adr-124-go-architecture-model.md` | `7c03ad0a5c1717dda3b2c66a86ffa5194f1141ef60182648903a9f0857c6ab70` |
| `docs/decisions/issue-1775-go-architecture-model-design.md` | `ecec300b7fa695ba7c549e91379a4fccfaee90bf899e37fbcf6636c328064be5` |
| `docs/decisions/issue-1778-parity-corpus-design.md` | `c3197d51b64c8b2684096ad8d4ed4df223457b2e811a16e68bf31e9babc15830` |
| `docs/decisions/issue-1779-canonical-json-design.md` | `28f5cff66fdc26e01392d143e5ad52ba23072c2bd6010a35fb4f1e0c0162e8f0` |
| `docs/decisions/issue-1779-ingress-design.md` | `0dcde22676a7429a0c92d01ed2e8d0eaf15da84d5be800404e12c9414348bed1` |
| `docs/decisions/issue-1779-random-streams-design.md` | `dae79083acb2909a63a43849e9aeb0ddf4594d3e7d54d118b2a1dd54f68cdb8b` |
| `docs/decisions/issue-1779-shared-primitives-completion.md` | `3a1f75caee0cbdafd1810d93b8a3f31dcc800ebfde9152f5efb505e045a29335` |
| `docs/decisions/issue-1780-contract-validation-design.md` | `c755152efb3f648c1bc47f819276f773154f02200145164fa4b0f4161b78b9a0` |
| `docs/decisions/issue-1781-concept-profile-design.md` | `e7911e06ae11a8fdf3855975cbbc0e318781fba74efdc205544d34a8275db4fd` |
| `docs/decisions/issue-1783-sdl-semantics-design.md` | `1ff7e382c7099d8273b4b27fc2f8997a4a58d8f36909c63b7a34c313ba064be7` |
| `docs/decisions/issue-1784-runtime-inventory-design.md` | `fee6b20e3e9fd9a25dacfe5115c9d62bd2305e48b02a1d6e7ade05e06382403d` |
| `docs/decisions/issue-1785-sdl-operations-design.md` | `57825e30f3973cd73e673f78850260b139cab64ee7d4e5edbd48f7691dbaec6a` |
| `docs/decisions/issue-1787-processor-design.md` | `f16dfc4a040660740c7aa163636888c945823fe7639e731fd2ac2e30d7e2c31a` |
| `docs/decisions/issue-1787-processor-semantics-preflight.md` | `0b5dba13afc68f5d82fc0b922828e3fad39ccf6d8b18ca623d6529c77d07d54c` |
| `docs/decisions/issue-1788-experiments-design.md` | `d2cab480daf7fe8b198011f9d10295dde808339a68a046bcce1407b787997c7e` |
| `docs/decisions/issue-1788-experiments-trials-preflight.md` | `42f84802fc0ca48c9b8551d31c07808e40ee1e5ae66710617384ca47784be483` |
| `docs/decisions/issue-1788-validator-key-decision.md` | `c781e3ca480df4429459b7ef51fc932ddbf14ee500b8ed8e5cae5b4c15f271af` |
| `docs/decisions/issue-1789-processor-analysis-design.md` | `120f38e1ef1d5a48aa56699993594f477d1c8ed373e121feb204cff67b81665f` |
| `docs/decisions/issue-1790-backend-design.md` | `67848a6b441850276e831c9193a2ac09ee32ce2aee2e48f5082ee0061c484379` |
| `docs/decisions/issue-1794-participant-semantics-design.md` | `121f14ef8bf007b47b034059d8b4fd460cddb95ebd9231c3818f09c47717a0ee` |
| `docs/decisions/issue-1795-participant-runtime-design.md` | `69ffde08c88b2532c60f2e2973c74073c8dd3256cac9f1eae25e9968e169f0c3` |
| `docs/decisions/issue-1796-public-api-proposal.md` | `830c1ac0956e2423429a3bee8315fb26821ebe87451355c3602c07eeaaf18138` |
| `docs/decisions/issue-1797-cli-completion-decision.md` | `888a4f7cd7b2f77646fc2990408235bdd055a8ae823470bb127e09ba9dd331ea` |
| `docs/decisions/issue-1797-runtime-transport-api-proposal.md` | `8684453c1eef2259f024df803d9e0b9fb19864fdbf015edb15cff3367e2f7f72` |
| `docs/decisions/issue-1798-participant-crossing-design.md` | `c51a59bc9e8c137ad57eb61b7795123db71c6caed4665e8286fb0eacabd4205e` |
| `docs/decisions/issue-1799-go-governance-design.md` | `8d6942e51ff6a25a4bddf073f85c8d7f07ed6b8abb37ad0e03c1c3d3b8cc996d` |
| `docs/decisions/issue-1800-research-instruments-design.md` | `c138c50fafc5c7fb63d84c7f1f1863457d2e5173f02feb162668425ac32c15a8` |
| `docs/decisions/issue-1802-go-release-design.md` | `404e1fd3289fd8783c45ff89fb0407cc854955f345b618f8d90793cbabac1181` |
| `docs/decisions/issue-1803-go-documentation-design.md` | `a3c048a61864e0e4d3667a63fe65fc1cb187718af5beeab5cb4441261442109b` |
| `docs/decisions/issue-1825-public-go-api.md` | `b929812e519a7f82bae3eb0a11234d4995300e1d4b874ce92f8479d3ba1fd36b` |
| `docs/decisions/issue-1859-go-architecture-contract-design.md` | `83d4bcf9bc2dfd9b311d529311c9fb2474cefe2de0b9a3f495dfd3d4bd2e6c5f` |
| `docs/decisions/issue-1891-runtime-repository-boundary.md` | `e8233ecdf836dbbad4dda9ef373572dd466f1cf59ad0eeb4ab01cc9fd476e406` |
| `docs/decisions/issue-1892-public-go-packages-design.md` | `edef70ce16e60d2d92ea261e00693b513c71d3ff7b47b81d4f85a386b1519547` |
| `docs/decisions/issue-1896-sdl-only-builds.md` | `c827ffeab576ea5f5d2ffd8a64793f929bbea5ad1b0ba89e86f8952c4adc00f8` |
| `docs/decisions/issue-2008-sdl-semantic-fixtures-design.md` | `93ee0f27747f5adce6296d00f5190a7f5b7a917d9a6ad1afaa7d1ca2554c53b6` |
| `docs/decisions/issue-2084-go-proof-and-research-captures-design.md` | `d70ad5e7149edf40ebe1b75fe554e5dfd8b61cfe960fb6f6248c1e4c1e6746f7` |
| `docs/decisions/issue-2116-numeric-parameter-derivations-design.md` | `548f2221e251d43a53c80d67504ea8ddbbc62a63a46ed8d72aae5e6f31ab2e86` |
| `specs/sdl/diagnostics.md` | `899a8b8328e73928cbd4fb927a67145a4b6e231a0b07048e87904ad87aa2ddef` |
| `specs/sdl/document-model.md` | `aa417cd591477a475189da692a0959955fdb38959769c47183fb91577c6e4e88` |
<!-- go-component base 81f217620568c65edb6c537850cf5884501a231559889a4e1b93b0119a9ceaa5 -->
<!-- go-component contract 3d33da026500653b37fa62fce70314c40b1311638b4e3fd9f5c4182af5198c99 -->
<!-- go-component sdl 0b4db306c5389233a55db0bf6506eb2503ab2ec97246bce36cf476c04b859c1f -->
<!-- go-component processor 3c7befbe7475ff842f16e4eccf88f19bfe18266ff3268e074df9c2e1ebb14ea6 -->
<!-- go-component backend 537fc2cb0bf85ceac648fe4914c465786af2f83e39eeaa8577cb7f687d6246cd -->
<!-- go-component runtime 3d4c15e5a29a53b5c96dd8108abfdafd117c90719ff8bd4cc677a5ac9995e2e2 -->
<!-- go-component conformance bcb788c925190eaff6fb5c14d1b9d4ea95fb83eaa4ea89d5d1dc5dd44a5e6204 -->
<!-- go-component app 1eb1baebbd0aa0854b4509ff15d6057a5b222f80f60804dffb0d45028a5efd2f -->
<!-- go-component adapter 7dc5ecd726cbc6415991f26a87ffcae66c23d172e5761dd1b715ea4c47352f21 -->
<!-- go-component command c24e9fce41542afc56da780aa467c03b47272abad58b50ea51e8db06904a9f99 -->
<!-- go-component parity f7eccc56ef2ba8313054212e91aab0de3af1328a8a94ae241614ee5d7688e506 -->
<!-- go-component tooling 7c4ffbf063c86d790bcc0e6cc3223096ac1dc8e70a53656da390801baa91669f -->

<!-- /go-view -->

<!-- ste-enable STE-5.1 -->
