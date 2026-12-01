# Portable conformance checks

This design covers issue #2079 on `go-cutover`.
The [preflight](issue-2079-portable-conformance-preflight.md) records the retained behavior and its limits.
On 2026-11-30 the maintainer expanded the scope.
The issue now also ports the runtime-state checks that the backend fixture suite uses, and the realization probe helpers.
Python and the published schemas stay unchanged.

## Owners

All new packages have internal Go paths.
The planned public `conformance` package also commits modular-report symbols that #1796 owns.
ARCH-015 checks the full declaration when a package occupies that path.
#1796 adds the public facade over these owners.
The model marks `internal/contract/runtimestate` and `internal/conformance` as visible to other layers.
The conformance layer uses runtime-state rules, and the parity layer uses the suites.

| Package | Layer | Purpose |
| --- | --- | --- |
| `internal/conformance` | conformance | Reports, the processor suite, the fixture suite, contract checks, time checks, observability checks and the artifact-transformation suite |
| `internal/conformance/evidence` | conformance | Shared verification admission and the necessity, repeatability and behavioral-probe comparisons |
| `internal/conformance/realization` | conformance | Realization probe records and their diagnostics |
| `internal/contract/runtimestate` | contract | Workflow, evaluation and participant-episode result rules, history-event rules and runtime-snapshot rules |

The conformance layer no longer lists `runtime` in its permitted dependencies.
It lists `go-cmp` as an external dependency for tests only.
The split decision in [issue-1891](issue-1891-runtime-repository-boundary.md) keeps pure conformance in `rae`.
The parity layer adds `conformance`, so the corpus runners call the real suites.

Existing owners keep their work:

- `sdl` parses source. `processor.Compile`, `processor.Manifest` and `planning.PlanWithManifest` compile and plan.
- `contract/admission` owns schema, family and contextual rules. `admission.SealFixture` derives fixture fields.
- `backend` loads packaged backend profiles. `contract/profile` supplies semantic and validation profiles and checks behavioral claims.
- `processor` owns participant behavior-history rules.
  It gains `ParticipantSnapshotHistoryViolations`, `ParticipantHistoryViolations` and `CheckParticipantHistoryEvent`.
  The snapshot entry point reads action contracts and observation boundaries from snapshot entries, as the reference does.
  A check whose authority is absent does not run.
- `contract/validation` gains `Validator.Schema`, which returns one published schema for the contract digests.
- `internal/base/pyrepr` gains the reference conversions of free JSON values: text, representation, integer and truth value.
- `internal/sdl/authoring` gains `Parser.TransformContext`, so a transformation uses caller cancellation.
- `processor/analysis` already ports the authoring-adapter comparison (#1789). This issue does not port it again.
- `internal/sdl/authoring` owns SDL declaration rename and removal.

## Reports

`Report` and `Case` hold the machine-readable report.
A `Checker` from `NewChecker(version)` owns the compiled schemas, the admission rules and the profiles.
`Checker.ValidateReport` binds the verdict to unique case identities, required coverage and the bounded claim.
It refuses a universal claim with finite evidence, a native claim without native evidence, and a cited case that is absent.

`Checker.EncodeReport` validates first and then writes the recorded field set, order, nulls and empty lists.
The probe-family fields (`mixed_binding`, `modular_control` and `policy_binding`) stay null in this slice.
#1796 adds their typed carriers and checks.

The library writes no text report.
The JSON report is the only machine-readable surface.
The command adapter (#2083) renders text from the same report and exit status.
This addresses the `report_text.py` finding.

The caller supplies the producer version.
Contract digests hash sorted compact UTF-8 schema JSON.
Profile and probe identities use the JCS digest.
Fixture references hash the raw file bytes.

A manifest digest hashes the model projection from `admission.ManifestModelProjection`.
The backend payload then omits an absent realization envelope and time declaration, as the reference payload does.
A run digest hashes the model projection from `admission.ExperimentProjection`.

## Processor suite

`Checker.CheckProcessor(ctx, Processor, ProcessorRequest) (Report, error)` runs the finite suite.
`Processor` is a small interface with `Manifest` and `Realize` methods.
The reference implementation composes the existing SDL and processor owners.
The backend manifest is a planning input. No backend runs.

The suite keeps the 64-character probe grammar, the 1 MiB SDL cap, unique probe names and a nonempty unique feature list.
A syntax-negative probe needs a parse refusal.
A semantic-negative probe needs its declared compilation error codes.
A planning refusal cannot stand in for a compilation result.
Each phase plan passes the contract check.
The plan must contain the expected addresses and the selected backend manifest.

Declared, exercised and unsupported features stay distinct.
Missing contract versions, missing concept bindings and a missing positive probe stay report gaps.
An unexpected processor failure gives a fixed diagnostic and one value-free log record.
A canceled run gives an operational fault and no report.

## Contract checks

`Checker.CheckContract(id, data, context) ([]diagnostic.Diagnostic, error)` replaces the Python contract-validator registry.
A fixed registry names each supported contract, its JSON root and its validation strength.
`admission.CheckPortable` is the schema gate. A refusal gives `conformance.schema-invalid`.
An event stream checks each event against its event definition and reports the event index.
An unknown contract gives `conformance.contract-unknown`.

A context-dependent contract needs explicit trusted context.
Without it, the check gives `conformance.semantic-context-required`.
A control-context asset also needs the content binding of its context.

With context, `admission.Validate` applies the contextual rules.
A context that does not support the payload gives `conformance.semantic-invalid`.
For a control-context contract, the reference returns the agreement code of its owner instead.
No command or corpus case exposes this contextual result.

An operational fault of a control-context resolver gives `conformance.context-resolution-failed`.
For the other contracts, an operational fault is an error, as the reference raises it.

## Fixture suite

`Checker.CheckFixtures(Fixtures) (Report, error)` reads one backend profile and its fixtures.
The caller supplies two `fs.FS` values for the fixtures and the profiles.
The default is the embedded contract corpus.
A command adapter roots a host override with `os.OpenRoot`, which refuses traversal and symbolic-link escapes.

The profile ID must pass the published grammar, and the file name must match the payload ID.
A missing or malformed profile gives `conformance.profile-load-failed` with a fixed reason.
A missing valid-fixture directory gives `conformance.fixture-missing`.
Reads keep at most one byte past each limit and still digest every fixture byte.
An unreadable fixture stops the run with an operational fault.
Malformed fixture content gives a case diagnostic.

Each fixture case runs the schema gate first.
A context-required contract then gives `conformance.semantic-context-required`.
Other contracts run their semantic phase:

- workflow, evaluation and participant-episode result rules;
- history-event rules, including participant behavior history;
- experiment-run observability evidence rules;
- runtime-snapshot rules.

## Runtime-state rules

`internal/contract/runtimestate` ports the Python rules that check runtime-state documents.
Its functions take bounded, schema-checked carriers and return ordered diagnostics.
They read no files, call no backend and keep no state.

The snapshot check keeps the reference order.
Autonomous-state violations stop the check first.
The workflow result, evaluation result, episode, closure, behavior-history, shared-state, concurrency and information-state rules follow.
The information-state rule needs a trusted resolver. Without one, it applies only its context-free part.

Diagnostic codes and addresses match the reference. Messages are free text.
Sequence numbers and attempt counts keep their exact integer value.
`admission.JointActionConflict` classifies joint action conflicts for model admission and for the snapshot rules.

Free payload values use the reference text, integer and truth-value conversions from `internal/base/pyrepr`.
Go decodes a JSON object into an unordered map.
A rule can iterate an object, or convert it to text, where the reference expects a list or text.
For that object, Go uses the keys in sorted order, and the reference uses document order.
The order of findings for such a payload can differ.

#1791 consumes these rules for its apply path.
It promotes the package to a public path when the runtime moves to its own repository.

## Evidence checks

`internal/conformance/evidence` has one implementation of the shared checks:

- nonblank text, unique references and the lowercase `sha256:` pin grammar;
- the producer and validator binding and the record identity;
- claim admission against the behavioral-relation catalog;
- run-bound evidence resolution through the run's traceability;
- assembled evidence that only the package can construct.

This addresses the duplicated `_require_text` finding.
Necessity, repeatability and behavioral probes keep their own outcome rules and check order.
Unsupported, inconclusive, refuted and missing outcomes stay distinct.

Go assembles evidence through unexported fields, so a caller cannot forge it from values or JSON.
The zero value fails as unauthenticated evidence.
`AssembleNecessity` and `AssembleRepeatability` check each run against its task and bind it by its run digest.
Sealed evidence copies every list that it keeps, and a comparison returns a copy of the record identities.

`RunProbe` applies the case field rules before the executor runs.
A host validator interface supplies truth, projections and dispositions. Go types refuse an untyped result.

`Checker.CheckTimeModel` checks a backend time capability, the runtime clock readback and the run disclosure as one claim.
It uses the existing admission time rules.

## Realization and transformation helpers

`internal/conformance/realization` holds the probe request, evidence and expected-observation records.
It ports the operation-inventory, observation and transformation diagnostics.
#1796 composes them in the realization probe.

`Checker.CheckTransformations(ctx, fs.FS) (TransformationReport, error)` runs the checked-in artifact-transformation cases.
It keeps the 32 KiB case limit, the 1 MiB portable artifact limit and source confinement.
The canonicalization case re-admits its output and requires the source canonical digest.
A case failure stays local to that case.

## Data flows

```mermaid
flowchart LR
  Caller[Command adapter or parity runner] -->|probe and feature selection| Suite[Conformance suites]
  Host[(Host fixture and profile roots)] -->|rooted bounded reads| Suite
  Corpus[(Embedded contract corpus)] -->|fixtures, profiles and schemas| Suite
  Suite -->|SDL bytes and backend manifest| Processor[SDL, compiler and planner]
  Processor -->|compilation, plan and diagnostics| Suite
  Suite -->|fixture bytes and contract ID| Admission[Contract admission]
  Admission -->|admitted value or refusal| Suite
  Suite -->|schema-checked state documents| State[Runtime-state rules]
  State -->|ordered diagnostics| Suite
  Evidence[Trusted evidence assembler] -->|sealed evidence| Compare[Evidence comparisons]
  Suite -->|validated report| Caller
  Suite -->|value-free failure record| Logs[(Operational log)]
```

```mermaid
stateDiagram-v2
  [*] --> Selection
  Selection --> Refused: invalid probe or feature selection
  Selection --> Running: valid selection
  Running --> Failed: unreadable corpus or missing schema
  Running --> Reported: all cases checked
  Reported --> Rejected: report claim exceeds evidence
  Reported --> Published: report validation passes
```

## Security controls

| Threat | Control | Verification |
| --- | --- | --- |
| Path traversal or symbolic-link escape in host roots | Callers supply `fs.FS`; adapters use `os.OpenRoot`; profile IDs pass the grammar | Traversal, symbolic-link and special-file cases |
| Parser or memory exhaustion | Existing ingress limits, the 1 MiB SDL cap, the 32 KiB case cap and the 1 MiB artifact cap | One-over-limit cases from the Python tests |
| Disclosure through diagnostics or logs | Fixed messages, redacted locations and value-free log records | Secret-sentinel and caller-named-key cases |
| Overstated conformance | Report validation of claims, coverage, outcomes and native evidence | Report refusal cases from the #222 tests |
| Forged evidence or authority | Package-sealed evidence, exact producer and validator pins, run-bound references | Zero-value, swapped-binding and foreign-run cases |
| Trusted context from payload claims | Context comes only from explicit caller interfaces | Context-required and resolver-failure cases |

The suites add no network access, credential, process launch or persistent store.
A report grants no runtime authority.

## Checks and supporting artifacts

ADR-123 and ADR-124 keep their decisions. No new ADR is needed.
The architecture model adds the four packages, removes the conformance layer's runtime edge and adds the parity edge.
It records each package's typed API snapshot and this design as the owner.
The generated view in `docs/develop/go-architecture.md` changes with the model.
No policy rule changes.

Parity runners cover `conformance processor` and `conformance backend`.
A corpus test compares `CheckContract` with the recorded `semantic conformance` diagnostics.

Python-recorded vectors cover the runtime-state rules, the semantic phase and report validation.
They also cover the evidence checks, the time check, the transformation suite, the realization diagnostics and the value conversions.
Each recorder script stays in its package `testdata` directory and records from targeted reference tests.
`internal/conformance/testdata/source-case-map.json` links each scoped Python test to its evidence group and Go tests.

Local runs select explicit tests. CI runs full tests, coverage, mutation testing and fuzzing.
The shared Go test group in CI includes `internal/conformance`.

<!-- go-api implementations/go/internal/contract/runtimestate 9542f0edcd83ee90e163d17877f1c65583d50d8143d76fc06e189bdf8f774c0e -->

<!-- go-api implementations/go/internal/conformance e015df6ceb8c56656c7a6443b57262863aa99521a2003e1819c6ab9aa9c04538 -->

<!-- go-api implementations/go/internal/conformance/evidence aef2ea3d3213b326761401e416121ae4593d9f98d58f723cea7bc2000b80bddd -->

<!-- go-api implementations/go/internal/conformance/realization d9412ebd9866a156cac3b1f8962ae3708b0c5d1556240079e0bb3362c73d88d7 -->

## Sources and review

- Go 1.27 `os.Root` documentation: https://pkg.go.dev/os#Root. The Root section defines traversal-resistant access for host roots.
- Go 1.27 `io/fs` documentation: https://pkg.go.dev/io/fs. The FS section defines the read-only filesystem interface for corpus inputs.
- Google Go style best practices: https://google.github.io/styleguide/go/best-practices. The error handling and interface sections shape the small interfaces and value-free errors.
- W3C QA Framework: Specification Guidelines: https://www.w3.org/TR/qaframe-spec/. The conformance section frames conformance claims and their scope.

This document explains components, trust boundaries and failure behavior.
The prose review checked sentence length, consistent terms and the purpose of each section.
Vale checks style. It does not prove full STE conformance.
