# SDL language and authoring services

This design covers issue #1786 on `go-cutover`.
The [preflight note](issue-1786-language-authoring-preflight.md) sets the guardrails.
Python, the published schemas and SDL behavior do not change.
The `raes semantic` commands and the MCP tools keep their machine-readable results.

## Components

| Package | Layer | Purpose |
| --- | --- | --- |
| `internal/app/pipeline` | app | The one parse-to-plan flow and its one failure classification. |
| `internal/app/semantic` | app | The `raes semantic` result for SDL and portable contracts, with its exit status. |
| `internal/app/authoring` | app | One service for each MCP tool. Each service returns the tool text. |
| `internal/app/resources` | app | The read-only embedded guidance, reference documents and examples. |
| `internal/sdl/language` | sdl | Completion, navigation, format, diagnostics and structured edit. |
| `sdl/language` | sdl | The public facade over `internal/sdl/language`. |

The CLI and MCP adapters of #1797 bind arguments and render protocol output.
They call these services and add no domain logic.
The parity runners use the same services.
Parity runners only bind corpus inputs and compare results.

Existing owners get these additions:

| Owner | Addition | Reason |
| --- | --- | --- |
| `internal/sdl/authoring` | An editor view of normalized, possibly incomplete source | Completion and navigation need the declaration index, purposes and partial indexes. These rules stay with their owner. |
| `internal/sdl/authoring` | Declaration records and semantic axes of an admitted document | `semantic inspect` lists declarations from the same index as validation. |
| `internal/sdl/authoring` | `SourceContext` and `CaptureContext`, moved from `sdl` | `sdl.ParseContext` and the public language facade must apply the same root, lock and trust authority. |
| `internal/sdl/authoring` | The reference model locations and refusal order | `sdl_parse` reports each diagnostic at the reference location. |
| `internal/sdl/source` | `CheckStructure`, `FloatText`, `LiteralKeys` and the reference scanner marks | The language service and the edit renderer use them. The marks match the reference parse diagnostics. |
| `contract/validation` | Located construction refusals and the recorded union labels | A contract refusal names the input instance that the reference names. |
| `contract/admission` | The portable contract registry: root shape and validation strength | `CheckPortable` already owns the portable checks. The recorded portable validation cases of the golden corpus pass. |
| `tooling/go/contractgen` | A second generated archive for the authoring resources | Go embedding cannot read files outside the module. The existing generate-and-check pattern keeps the copy exact. |

The conformance package of #1796 depends on runtime.
The portable semantic commands must not depend on runtime.
So the portable registry stays in `contract/admission`. #1796 can use it.

## The parse-to-plan flow

`pipeline.Run` accepts one request.
The request holds the source, the migration policy, optional parameters, the terminal phase and an admitted target manifest.
The phases run in this order: parse, semantic validation, instantiation, compilation and planning.
A request stops at its terminal phase.

| Phase | Owner |
| --- | --- |
| Parse and semantic validation | `sdl.ParseWithContext` |
| Instantiation | `sdl.Instantiate` |
| Compilation | `processor.CompileInstantiated`, or `processor.Compile` for `semantic compile` |
| Planning | `planning.PlanWithManifest` |

The result names the completed stages and the first failed stage.
A failure has one class: invalid input, operational or internal.
`fault.CategoryOf` and the typed diagnostic carriers select the class once.
Each surface maps the class to its own envelope.
A compiled model or plan with error diagnostics is a result, not a refusal.

The default target is `stub.ManifestWithVersion(stub.DefaultOptions(), release)`.
The application supplies the release version.
A caller can supply a different admitted manifest.
The flow and the adapters do not change for a new target.

## Semantic commands

`semantic.Run` gives one typed result for each of the eight operations.
The exit statuses are success 0, invalid 1, usage 2, unsupported 3, operational 4 and internal 70.
An unknown contract selector fails before the input is read.
SDL `conformance` is unsupported.

The SDL operations use the pipeline.
`parse` stops after structural admission.
`inspect` lists the declaration records and the semantic axes.
At most 20 parse diagnostics are reported.

A portable contract uses `ingress.Parse` with an 8 MiB limit and the registered root shape.
Then it uses `CheckPortable`.
A refusal maps to `conformance.schema-invalid` or `conformance.semantic-context-required`.
An event stream reports each refused member at its index.

## MCP tool services

Each MCP tool has one service function with typed arguments.
Each function returns the same text as the reference tool.
The families are reference, authoring, inspection, language service, operations, assessment, guidance and experiment authoring.

The services keep the input limits:

| Input | Limit |
| --- | --- |
| SDL content for authoring, inspection and language tools | 64 KiB of UTF-8, with operation-specific sums |
| Section and context text for section validation | 64 KiB combined |
| Experiment specification | 64 KiB, enforced by `admission.ParseExperiment` |
| Inspection recursion | 20 levels |

Parameter and edit values use the reference JSON decoding rules.
A decode failure is an invalid result at its stage.
It never becomes an internal error.

The inspection services project selected edges for display.
One table of section and field descriptors replaces the four repeated extractors.
The table keeps the reference edge selection and order.
It is not a second reference graph.

## Language service

`internal/sdl/language` builds editor results from the authoring editor view and the source ranges.
An incomplete document uses a partial index.
The partial index holds the top-level entries that validate alone, plus the names of other entries.
A partial index grants no semantic admission.

Completion and navigation use the same field-purpose table.
A value is an occurrence of a qualified symbol only when it resolves to exactly that declaration.

Relationship candidates use the endpoint, placement and scope rules and the semantic validator of the authoring owner.
The rules and the candidate trial use the trial data.
The trial data is the full document when it validates structurally, else the entries that validate alone.

A candidate trial changes one relationship field.
As in the reference, the trial checks only that relationship structurally.
Then it puts the relationship into the baseline model and runs semantic validation.
A candidate is kept when it adds no semantic finding to the baseline.
The reference also reuses the validation passes that the edit does not change.
The Go validator runs all passes for each candidate.

An edit changes only the root buffer.
It returns content and diagnostics.

Editor pointers treat empty text and `/` as the root.
List positions must be canonical array indices.
Refusals use fixed reasons and never echo the pointer.

## Resources

`contractgen` writes the resource archive from a fixed file list:

- `specs/agent-guidance/agent-guidance.yaml`
- `docs/explain/sdl/sections.md`, `parser.md` and `validation.md`
- the three allowlisted scenarios under `examples/scenarios/`
- the three allowlisted experiments under `examples/experiments/`

`resources.Open` returns a read-only `fs.FS`.
Services select files by fixed IDs only.
A missing resource gives the reference "not found" text.
The CI generation check fails when a copy differs from its source.

## Reference diagnostic locations

The golden corpus records the location and code of each parse diagnostic.
The Go owners report the same locations with these rules:

| Rule | Owner |
| --- | --- |
| A model with a removed field is refused at the model, before its fields. | `internal/sdl/authoring` |
| Fields that a model parses itself are refused at the model. | `internal/sdl/authoring` |
| Every refused list item and every refused field is reported, in model order. | `internal/sdl/authoring` |
| A contract refusal names the refused instance, not the document root. | `contract/validation` |
| A member is checked before the model that holds it. | `contract/validation` |
| A tagged union reports only the selected member, below its tag. A recorded union of models reports every member, below its label. | `contract/validation` |
| A missing or an undeclared field is refused at the field. Undeclared fields follow the authored key order. | `contract/validation`, `internal/sdl/authoring` |
| A model rule does not run when a field of the model failed. | `contract/validation` |
| A portable identifier failure has the code `sdl.identifier.invalid`. | `contract/validation` |
| A tab where a token starts, a malformed indicator and a dedent below the root have the reference scanner marks. | `internal/sdl/source` |

`tools/parity_sdl_union_labels.py` records the union labels in `contract/validation/sdl-union-labels.json`.
The CI check of that recorder keeps the labels exact.

## Public language facade

`sdl/language` implements `ApplyEdit`, `Completions`, `Diagnostics` and `Format`.
Each operation captures its `sdl.SourceContext` through `CaptureContext`.
The trust policy and the lock govern each local import.
A refused source is a result with diagnostics.
An invalid context or invalid options is an error.

## Corpus decision

The reference inspection tools report a parse refusal as free text.
Some of that text parses as YAML, so the recorder once stored it as machine data.
Decision `maintainer-1786-2026-11-29` records the reference text and the Go result for each such case.
`tools/parity_surfaces.py` writes the decision.
The corpus comparison uses the Go result.

## Language vectors

The corpus requests use few argument values for the language and inspection tools.
`tools/parity_language_vectors.py` records reference results for more values:

- Completions at each reference cursor shape of the corpus inputs.
- Completions in documents that the reference relationship tests build, in `internal/parity/language-inputs`.
- Lookups of the qualified symbol of the first entry of each section.
- An edit matrix, the element of the first entry of each section, each section filter and each section check.

The recorder applies decision `maintainer-1786-2026-11-29` to prose refusals.
`TestLanguageVectorsMatchTheReference` runs each vector through the Go tool runner.
The CI recorder check fails when a recorded result differs from the reference.

## Data flows

```mermaid
flowchart LR
    Client[CLI or MCP client] -->|arguments and source text| Adapter[Adapters, issue 1797]
    Corpus[(Golden corpus)] -->|recorded inputs| Parity[Parity runners]
    Adapter -->|typed request| App[App services]
    Parity -->|typed request| App
    App -->|source, policy, phase| SDL[SDL owners and language service]
    App -->|admitted instance| Processor[Compiler and planner]
    Stub[(Stub manifest)] -->|target value| Processor
    Resources[(Embedded resources)] -->|fixed IDs| App
    Contracts[(Packaged contracts)] -->|schemas and rules| SDL
    App -->|result text or typed result| Adapter
    Adapter -->|protocol output| Client
```

The trust boundary is between the client and the adapters.
All source text, parameters and arguments are untrusted.
The services read no host file, network or environment value.
The embedded resources and packaged contracts are trusted build inputs.

```mermaid
stateDiagram-v2
    [*] --> Parsed: parse
    Parsed --> Validated: semantic validation
    Validated --> Instantiated: instantiation
    Instantiated --> Compiled: compilation
    Compiled --> Planned: planning
    Parsed --> Failed: refusal
    Validated --> Failed: refusal
    Instantiated --> Failed: refusal
    Compiled --> Failed: refusal
    Planned --> [*]
    Failed --> [*]
```

## Security controls

| Threat | Control | Verification |
| --- | --- | --- |
| Resource exhaustion from large or deep input | Size checks before parsing; existing source, ingress and work limits | Limit tests at the boundary and one byte above it |
| Value leakage in errors and logs | Fixed refusal reasons; stage-only messages for compiler and planner refusals; no raw causes in results | Sentinel tests for edits, parameters and refusals |
| Host access through imports or resources | Content-only requests compose no imports; fixed resource IDs over an embedded `fs.FS`; facade imports only through the captured context | Traversal, unknown-ID and invalid-context tests |
| Memory exhaustion from an alias cycle in reference search | Structural source checks refuse alias cycles before any traversal | Alias-cycle test |
| Template injection in scaffolds | Literal brace replacement; no template evaluation | Brace and format-verb tests |
| Unexpected defects shown as valid results | Failure classes keep internal errors distinct from invalid input | Classification tests with foreign errors |
| Stale embedded resources | Generated archive with a CI equality check | Generator check tests |
| Data race on service state that requests share | Requests copy shared catalog values before they change them | Race-detector runs of the parallel corpus; catalog regression test |

No new credential, store, network path or service is needed.
The remaining risk is behavioral drift from the reference.
The corpus and the regression tests address this risk.

## Checks and supporting artifacts

The architecture model declares the new packages, their imports and their exported APIs before code.
The parity layer gains a dependency on `app`.
The CI authoring test group runs `internal/sdl/language` and `internal/app`.

The parity tests run their corpus cases and language vectors in parallel.
The CI product job runs the language vector recorder check.
The fuzz steps build only the packages that declare a fuzz target, with the same targets and fuzz time.

ADR-116, ADR-121, ADR-122, ADR-123 and ADR-124 apply without change.
No new ADR is needed: the decisions follow the existing layer and ownership rules.
No policy gate changes.

Sources: [Effective Go](https://go.dev/doc/effective_go), package names and errors;
[Google Go best practices](https://google.github.io/styleguide/go/best-practices), package size and error handling;
[`embed`](https://pkg.go.dev/embed), embedded file systems;
[JSON Pointer, RFC 6901](https://www.rfc-editor.org/rfc/rfc6901), pointer syntax.
These references apply to the Go 1.27.3 module.

## Typed interface commitments

The architecture model holds the reviewed API snapshots.

<!-- go-api implementations/go/internal/app/resources 9ea7c7e7b7df04513e1959c0e6b3f3318dffd7b67266b31e62ffc23d709c9bf4 -->

<!-- go-api implementations/go/internal/sdl/language 798984e0fa40ff9f333aec9ff4c2c0494bbb759c13eadf9f3ea1d999814541c2 -->

<!-- go-api implementations/go/sdl/language c54e5983f784d4926907c9357e574b33687691a45ef3ce052a98f27769070a6f -->

<!-- go-api implementations/go/internal/app/pipeline ebecc7a9befa30c26136d50f3edb6bb0b162413b11271752104ec47f892d98b3 -->

<!-- go-api implementations/go/internal/app/semantic c4fa2e4eb23a8faba06549b67dbb86182dd323b9488f0456555305bff5f34e7a -->

<!-- go-api implementations/go/internal/app/authoring 4cb8a382898a0519711b6a6dc0d58e8e5bef6c1952fcf4aadf004157326265f5 -->

The language service API includes its constructor parameter type, `authoring.Parser`.
Its declared reachable API includes `ResearchModelPath` from the authoring owner.
The research observer uses that operation to check native model membership.
