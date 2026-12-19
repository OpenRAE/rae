# Go whole-file capture boundary

This design supports [issue #2167](https://github.com/OpenRAE/rae/issues/2167).
It sets rules for the port. It does not give an implementation plan.

The Go baseline is `5a115951f2e8dafa2047dfd2344da2f93c5a3334`.
The Python authority is merged commit `ba39e24d0c5ddc4af64a69a0a2d2bd0ccb0ff1ab` from PR #2168, which closes #2163.
That delivery is on `dev`. Go code is on `go-cutover`, which keeps its own Python reference.

Read `specs/sdl/required-file-capture.md` and `docs/decisions/issue-2163-required-file-capture-design.md` at that commit.
Compare the final schemas, fixtures, and Python owners there; the initial issue discussion is insufficient.
Apply that one delivery commit to the `go-cutover` reference. Do not merge `dev` to obtain the contract.
Keep the schema and model forms that `go-cutover` already changed.

This delivery also corrects the Python reference on `go-cutover` in three places.
Supplied capture specs and evidence records need distinct identities.
A whole-file redaction policy fails at admission.
Each record locator gets the same check as the artifact locator.

## Decisions and ownership

Keep three claims separate. These are retained byte identity, collection coverage, and executed content checks.
`whole-file-v1` establishes the first through the existing required-evidence join.
It requires empty `field_selectors` and concrete declared media types.
It does not establish format validity, authenticity, collection completeness, or future archive availability.

Keep the existing capture specification, evidence record, artifact descriptor, and experiment run.
Add the reference delivery's optional collection assertion to the existing evidence record.
Do not introduce a binary evidence envelope, file-format registry, collector abstraction, or second proof carrier.

Unknown output contracts must fail. Do not fall back to whole-file verification.
Do not pass binary bytes to JSON Schema or fabricate an object/array schema for them.
Keep `ValidateExperimentRun` as the content-backed check boundary.
A transport DTO or schema check cannot replace it. Neither can a checksum string, associated-manifest result, or locator.

Paths in this table are relative to `implementations/go/`.

| Concern | Canonical incumbent | Required boundary |
| --- | --- | --- |
| SDL meaning | `internal/sdl/authoring`, public `sdl` facade; `contract/admission/model_validators.go` | Reuse `evidenceRequirementModel`, native schema construction, and existing semantic diagnostics. |
| Capture model and output eligibility | `contract/admission/experiment_local.go`, `model_validators.go`, `evidence_owner.go` | Extend the existing closed contract selection. Keep the structured encoding, selector, schema, and model checks. |
| Backend contract authority | `contract/admission/capability_authority.go`, `manifest_capability_joins.go`, `backend_manifest_projection.go` | Register the contract in supported backend versions. Keep offer coupling and full-manifest admission. |
| Capture projection | `processor/capture_spec.go`, `capture_inputs.go`, `evidence.go` | Reuse `CaptureDemand` and both authored/specification projection paths. |
| Offer matching | `internal/contract/capture`, from `processor/planning/capture.go` | Preserve coherent single-offer matching, dimensions, deterministic diagnostics, and work limits. |
| Refinement | `contract/admission/evidence_relation.go`, `evidence_relation_context.go` | Keep scope, lineage, and refinement rules. Empty file selectors do not weaken structured requirements. |
| Artifact bytes and limits | `contract/admission/associated.go`, `associated_public.go`; `base/digest.NewChecksum` | Share bounded reading and checksum construction. Reuse `AssociatedArtifactLimits`. |
| Required-evidence join | `contract/admission/experiment_evidence.go`, `experiment_evidence_records.go`, `experiment_evidence_content.go` | Extend `ExperimentEvidenceInputs` and `ValidateExperimentRun`. Keep exact original context and descriptor checks. |
| Original runtime authority | `runtime/experiment/record_validation.go`, `records.go` | Keep authorization and compare original inputs. Keep admitted manifest selection, bounded calls, and reader cleanup. |
| Durable records | `runtime/experiment/publication.go` and existing journal/archive interfaces | Keep frozen candidates, immutable versions, conflicts, retry reconciliation, and exact archive readback. |
| Error and log policy | `base/fault`, `contract/diagnostic`, existing reader failure and runtime foreign-call boundaries | Keep error classes and stable codes. Logs and provider failures must omit private values. |

### Shared matcher and reader boundaries

Final checks need the same capture match as admission. Narrow media to the actual emitted type.
One offer from the original backend must cover every required dimension.
Do not combine offers or accept another declared media alternative that the backend never offered.
A static offer does not install an executable observation owner or authorize capture, retention, or export.
Preserve the runtime's installed-owner and phase gates.

Check the original window references before projection.
`selectedCaptureWindows` collapses equal window kinds.
Two required windows of the same kind must still fail before effects.

`processor/planning` imports `contract/admission`; admission cannot import planning to reuse its private matcher.
The package `internal/contract/capture` owns the pure dimensions and the matcher below both callers.
It is internal, so the consumer API does not grow.
Keep plan diagnostics and demand compilation in their present processor owners.
Do not copy the matcher into evidence validation or add a new offer-selection workflow.

At the Go baseline, the associated-artifact reader streams, and structured evidence buffers through `readEvidence`.
Share one bounded byte operation inside the existing admission owner.
It accepts an explicit reader, declared size, and checksum algorithm. The caller also states whether to retain bounded content.
It does not acquire or close readers.

Keep associated parent/set validation and required-capture bindings at their respective callers.
Do not force a synthetic associated manifest or locator merely to reuse byte verification.

Check count, per-file, and total budgets before any reader callback.
Check for overflow. Include the declared-size-plus-one bound and platform-sized integers.

The shared loop must handle short/excess data and zero progress. It must handle invalid counts, typed nils, reader errors, and panics safely.
Preserve Go's valid final-read behavior when bytes and `io.EOF` arrive together.
Do not expose reader error values or execute foreign error inspection outside the existing protected lifetime.

Keep verification facts in an invocation-local cache keyed by full immutable descriptor identity.
Keep parsed structured documents separately, keyed by their contract.
Readers can be non-seekable. Do not consume a shared file twice.

A later structured claim still needs bounded retained bytes. It also needs its own schema, model, and pointer checks.
Account for that need before consuming the shared reader. A byte-only cache cannot prove structured semantics.

### Interfaces

`internal/contract/capture` is a contract-layer package. It imports only `base/fault` and `contract/binding`.

| Interface | Meaning |
| --- | --- |
| `Dimensions` | The governed terms of one required capture |
| `SpecDimensions(spec)` | The terms of each capture-spec requirement, for admission and final proof |
| `ParseOffers(observation, budget)` | The closed offers of one observation capability, with a work limit |
| `(*Offers).Failures(dimensions)` | The unmet terms of the closest single offer; an empty result is complete coverage |

`contract/admission.ExperimentEvidenceInputs` has two new public fields.

| Field | Meaning |
| --- | --- |
| `Limits *AssociatedArtifactLimits` | The caller resource policy; nil selects 1,024 items, 64 MiB for each artifact and 256 MiB in total |
| `BackendManifest validation.Value` | The original admitted backend manifest; whole-file proof requires it |

The item limit is the smaller of 1,024 and the caller's `MaxArtifacts`.
The record model rejects a collection period that ends before it starts.
The capture-spec model rejects a whole-file requirement without exactly one bounded window.

### Data flow

```mermaid
flowchart LR
    Caller[Run consumer]
    Provider[Evidence provider]
    subgraph Runtime[Runtime trust boundary]
        Retained[(Admitted inputs and original observations)]
        Records[Retained-input checks]
    end
    subgraph Contract[Contract trust boundary]
        Limits[Count and byte limits]
        Join[Original record, run, period and configuration join]
        Match[Single-offer match for the emitted media type]
        Bytes[Bounded byte verification]
        Structured[Structured schema, model and selector checks]
        Verdict[Validation result]
    end
    Provider -->|capture specs, records and readers| Records
    Retained -->|original specs, records and backend manifest| Records
    Records -->|checked evidence inputs| Limits
    Caller -->|trusted original inputs and resource policy| Limits
    Limits -->|bounded metadata| Join
    Join -->|requirement and exact artifact descriptor| Match
    Match -->|covered artifact descriptor| Bytes
    Provider -->|artifact bytes| Bytes
    Bytes -->|verified bytes of structured output| Structured
    Bytes -->|verified file identity| Verdict
    Structured -->|verified document| Verdict
```

| Threat | Boundary | Control | Verification |
| --- | --- | --- | --- |
| Artifact data uses too many resources | Provider to contract | Limits before reads; a read stops at the declared size plus one byte | Zero-read and excess-byte tests |
| A reader panics, gives a false count or makes no progress | Provider to contract | One contained read owner with fixed errors | Reader boundary tests |
| Two supplied records have one identity | Caller to admission | The supplied set needs distinct identities before the comparison with originals | Shared-identity tests |
| A provider supplies a different manifest or record | Provider to runtime | The runtime supplies its admitted manifest and compares each record with the original | Conflicting-copy tests |
| A file uses a media type that the backend did not offer | Contract | The match uses the emitted type and one original offer | Unoffered-media test |
| Partial collection gets complete satisfaction | Contract | Complete status, full period, matching configuration and no loss | Coverage tests |
| File content hides in a metadata locator | All metadata callers | `urisafety.Check` refuses `data`, `javascript` and `vbscript` | Tests at each caller |

Residual risk: a collector can make a false coverage assertion.
Backend qualification covers that risk. This contract does not.

## Required validation and protection layers

| Layer | How the intended design satisfies it |
| --- | --- |
| Source parsing and shapes | Keep bounded YAML/JSON ingress and reject duplicate keys. Keep depth/work limits and closed models. Use typed references and admitted handles. Update SDL, capture, wire offers, and backend profiles together. Include nested shapes. |
| Selector and media validation | Permit empty selectors only for the known whole-file contract. Require concrete media types. At the Go baseline, `evidenceRequirementModel` requires nonempty selectors with an output contract; a change to only the reader leaves SDL invalid. Preserve RFC 6901 behavior for structured contracts. |
| Capability and policy admission | Resolve supported output, check, integrity, and coverage guarantees before effects. Refuse unknown contracts, unsupported checks/redaction/integrity, and multi-window whole-file requirements. Keep all matching dimensions. These include scope, source, channel, and window. They also include sensitivity, retention, export, disclosure, and fidelity. |
| Original manifest | Supply the original backend through the existing evidence input boundary. Reuse apparatus identity and manifest digest checks. Runtime supplies its retained admitted backend. It rejects a conflicting provider copy. |
| Original evidence and source | Keep exact capture-spec/version and task/run/version joins. Join apparatus/channel, provenance, and source too. Match the full emitted descriptor. Reject supplied records conflicting with originals embedded in run execution accounting as well as runtime observations. Standalone callers supply trusted originals. Consistent records alone do not prove authenticity. |
| Independent coverage | Require explicit complete coverage of the entire bounded admitted period. Check RFC 3339 endpoints and their order. `captured_at` alone is insufficient. Preserve loss disclosures and the runtime's independent complete-capture observation. Unknown/incomplete collection can retain verified bytes without complete satisfaction. |
| Configuration identity | Digest the validated original apparatus object and original run parameter array as `{"apparatus": ..., "parameter_set": ...}`. Reuse model projections, defaults, explicit nulls, canonical JSON, and SHA-256 owners. Do not hash raw DTO serialization, caller-selected subsets, or a sorted parameter array. |
| Safe metadata locators | Extend shared `internal/base/urisafety.Check` to refuse inline-content schemes such as `data:`. Cover associated artifacts, final evidence locators, and `control_context_local.go` callers. Keep the stricter evidence policy for file schemes, traversal, credentials, secret queries, controls, and fragments. Never dereference a locator. |
| Authentication and authorization | Add no endpoint, principal, or permission. Preserve `Records` authorization, actor/scope checks, visibility, and authorized reader/archive installation. A matching digest grants no access. |
| Secrets, environment, and configuration | Add no environment binding, command template, credential carrier, or configuration loader. Reuse `manifestConfigurationTargets`: secret targets permit secret-reference values and no literal defaults. Keep typed apparatus configuration and existing secret resolution boundaries. |
| Host and operating system | Receive explicit immutable streams only. No path inference, URI fetch, archive extraction, subprocess, or file body/token in process arguments. Raw captures can contain secrets even when metadata passes validation. |
| Error envelopes and operational logs | Reuse `fault.InvalidInput`, `fault.EvidenceIntegrity`, and `fault.Operational` according to existing caller boundaries. Preserve diagnostic codes and HTTP error mapping. Logs carry fixed classifications, never payloads, protected settings, locators, or foreign exception text. Logs and workflow progress are not scientific evidence. |
| Persistence and resource lifetime | Detach metadata before callbacks. Keep retained inputs immutable. Bound owner calls and close readers on every exit. Check archive readback. Do not put raw files in journal/history, HTTP/MCP envelopes, or logs. Metadata retention does not prove payload availability. |

For an explicit content check, require an implemented execution/result owner before effects.
Bind its result to the exact artifact, checksum algorithm/value, and size. Bind the original run and method/configuration too.
Free-form details, derived measures, or a method name do not establish that the check executed.
Ordinary whole-file retention advertises no file-format check implementation.

## Compatibility and future changes

Use the reference delivery's schema changes, including nested copies in run, trial outcome, and backend profile contracts.
`contracts/schemas/` remains normative; `contracts/schema-publication/` governs additions and removals.
Do not add a publication entry merely because an existing schema changes.
Keep the reference `schema_bundle()` and published corpus identical.
Regenerate Go transport bindings and embedded corpus through the existing `contractgen` owner; do not hand-edit generated files.
Keep invariant dispatch and local model checks aligned with the final schemas.

Align constructor defaults and predicate crosswalks too.

Absent or null optional coverage must follow the reference's omission rule in model serialization.
Preserve legacy archival run digests, including records nested in execution accounting and publication/replacement history.
Go `binding.Field[T]` presence alone is not enough. Inspect `ExperimentModelProjection` and manifest/model projection paths too.

A new default `collection_coverage: null` can break old identities without changing a supplied record.

The next file format uses a media declaration and backend support, without a new parser or SDL grammar.
Resource policy belongs in `ExperimentEvidenceInputs` using the existing `AssociatedArtifactLimits` type.
Keep caller limits effective through outer runtime checks; do not retain hidden 64 MiB/256 MiB file limits.
Structured parsing retains its existing 64 MiB bound and bounded aggregate accounting.
Contract selection, media alternatives, caller limits, and future supported check methods are the extension seams.
Multiple required windows remain unsupported until admission and final proof can establish all-window coverage together.

ADR-066, ADR-077, ADR-117, ADR-123, and ADR-124 retain their respective plane, artifact, ownership, and Go model rules.
They cover this change, so it needs no new ADR.

`implementations/architecture.json` and its typed API records declare the interfaces above.
`archcheck` compares those records with the code.
Keep portable contract owners free of runtime imports. Preserve the planned runtime repository split.

## Verification boundaries and non-goals

The Go `io.Reader` documentation governs short reads, data with `io.EOF`, and empty reads.
An empty read without an error is not end of file. A fixed number of successive empty reads fails.

Reuse published fixture admission and the existing evidence, associated-byte, capture planning, refinement, and runtime record tests.
Compare against the final Python PCAP/binary examples and negative cases, not only new Go happy paths.
Required counterexamples include unoffered media, composite offers, unknown contracts, selector misuse, unsupported checks, and multiple windows.
They include source/run/configuration/descriptor substitution, incomplete coverage, loss, forged originals, and legacy digest drift.

Exercise zero-read budget rejection and short/excess bytes. Check shared non-seekable readers, callback mutation, safe errors, and closer cleanup.
Retain JSON/JSONL schema, semantic, pointer, encoding, and malformed-input failures.
Test full manifest normalization and round trip before testing admission.
Schema-only or metadata-only success cannot demonstrate content-backed proof.

Use explicit targeted Go tests and changed-path checks locally.
CI owns full test, integration, fuzz, mutation, and completion suites.
Use the existing native verification, schema publication, generated-corpus, architecture, and documentation checks.
Do not install the prepared hook or activate Go publication before #1804.
Release-please owns versions and changelogs.

Non-goals are collectors, PCAP parsers, format plugins, a new artifact store, an archive service, and an experiment engine.
This work does not add custody/signature assurance, loss detection, automatic export, hosting, or new services.
Backend qualification and trustworthy original collection assertions remain backend responsibilities.
Keep the change within the existing contract/admission path and its runtime handoff. Include schemas, fixtures, and consumer guidance.

<!-- go-api implementations/go/internal/contract/capture 28133e13ebcbabffe72527e587b1c38ffe31197488be165b707fbc80716fad50 -->
