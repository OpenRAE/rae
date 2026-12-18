# Required file capture boundary

This design supports [issue #2163](https://github.com/OpenRAE/rae/issues/2163).
Source inspection uses commit `102129029e4d5fe104a6e0038325c56b3223eb02`.
It sets design rules. It does not describe shipped behavior or give an implementation plan.

## Decision

Add one generic whole-file output contract.
Use the existing required-capture path.
The existing artifact owner checks the retained bytes.
The declared media type must match the admitted requirement. It must also match the artifact descriptor.

It does not prove a file format. It cannot prove collection completeness or authenticity.
PCAP, memory images, disk images, and other files use this same contract.

Do not register one output contract or parser for each file format.

Keep three independent claims:

| Claim | Owner and evidence | Limit |
| --- | --- | --- |
| File identity and availability | Artifact descriptor, concrete reader, size, checksum, and original parent binding | Valid bytes do not prove complete collection or future archive availability |
| Collection coverage | Original collector records, admitted source and period, independent completion and loss disclosures | A file timestamp or checksum cannot establish interval coverage |
| Content check | Selected supported check, versioned method, exact input identity, and validated result | File retention alone cannot satisfy this check |

Keep the existing capture requirement and evidence record.
Keep the artifact reference and run as the other carriers.
A JSON wrapper that references a file is metadata, not verification of the referenced file.
Keep raw files outside JSON records.
Keep them outside operational logs and workflow history.
Do not put them in public diagnostics.

## Owners and public boundaries

Paths below are relative to `implementations/python/packages/`, unless stated otherwise.

| Concern | Canonical incumbent | Design obligation |
| --- | --- | --- |
| Authored capture intent | `raes_contracts/evidence_requirements.py` | Reuse `EvidenceRequirement`, its closed model, and shared declaration validation |
| Output eligibility | `raes_contracts/evidence_output_validation.py` and `contracts/evidence_output_contracts.py` | Keep one closed contract registry and atomic resolution of each verification owner |
| Portable capture and evidence | `raes_contracts/contracts/experiment_capture.py`, `experiment_evidence.py`, and `experiment_artifacts.py` | Reuse the requirement, raw-content reference, evidence record, checksum, and artifact descriptor |
| Backend promises | `raes_backend_protocols/observation_capture.py` and `raes_contracts/contracts/observation_capture.py` | Keep protocol and wire models equivalent, including selector rules |
| Projection and admission | `raes_contracts/capture_dimensions.py` and `raes_processor/capture_admission.py` | Reuse `CAPTURE_DIMENSIONS`, both demand compilers, and `capture_admission_diagnostics()` |
| Associated bytes | `raes_contracts/associated_artifacts.py` | Reuse bounded streaming, checksum support, limits, and stable diagnostics |
| Required-evidence join | `raes_contracts/contracts/evidence_satisfaction.py` | Keep `validate_experiment_run_evidence()` as the proof owner |
| Consumer validation | `raes_contracts/contracts/experiment_run_evidence_validation.py` | Preserve `ExperimentRunEvidenceInputs` and `validate_experiment_run_against_task()` |
| Original runtime records | `raes_runtime/runtime_record_validation.py` | Preserve retained-input comparison, completion checks, reader cleanup, supervision, and error translation |
| Persistence | `raes_runtime/runtime_record_publication.py`, `runtime_record_versions.py`, and `record_immutability.py` | Preserve immutable versions, source retention, conflict checks, and archive readback |
| Check execution and results | `raes_contracts/evaluation.py`, `raes_processor/compiler/evaluation.py`, and `raes_runtime/evaluation_result_contracts.py` | Reuse supported execution/result contracts; do not make a new check engine |

The whole-file check belongs beside the existing structured check owner.
Do not make `EvidenceOutputSchema.root` pretend that binary bytes are a JSON object or array.
Keep the file check separate from structured encoding and root rules.

The file check validates the existing artifact descriptor. It streams the bytes.
The structured check keeps both gates: the published schema and the model rules.

For files, a published schema describes descriptor metadata. Its semantic invariant requires concrete byte verification.
Do not pass binary bytes to a JSON Schema validator or treat descriptor validation as byte proof.
Extend the existing governed registration with a closed verification strategy. Do not add a parallel registry or dynamic parser loading.

Unknown contracts must fail. They cannot fall back to whole-file checks.

ADR-117 and ADR-121 govern module ownership and import direction.
`associated_artifacts.py` currently imports experiment models; it is not a dependency-free hashing utility.
Do not import that module into lower model validators or create a cycle through run and evidence models.

If sharing needs extraction, expose the existing bounded byte operation from a lower neutral owner.
Both callers must use that operation through one public interface.

Keep parent/set validation with associated artifacts and required-capture binding with evidence satisfaction.
Do not copy the loop, import a private helper across modules, or create a second artifact framework.

## Selector and admission rules

Use the generic whole-file contract with an empty `field_selectors` list.
This means that the entire artifact is selected; it does not select JSON fields.

Permit that combination consistently in SDL, capture requirements, protocol offers, wire offers, schemas, and refinement validation.
Existing structured contracts retain their current selector requirements and RFC 6901 interpretation.

Do not use `""`, `"*"`, a filename, a byte offset, or a packet filter as a whole-file field selector.
The existing offer matcher treats `""` as a pointer wildcard.
The capture model uses `NonEmptyString`, although offers can carry the empty JSON Pointer.

Those existing differences must not become a hidden binary selector protocol.
Observation-demand selectors remain separate: `ObservationSelector.data_kind="artifact"` selects an observation surface, not fields inside a file.

Backend admission still requires one coherent offer. That offer must cover every demand dimension.
Do not combine unrelated offers or infer support from legacy capability lists.
Media types are alternatives. An offer must overlap the declaration. The emitted artifact must match an admitted alternative.

The emitted type must also belong to a coherent offer from the exact admitted backend manifest.
An artifact cannot use an unoffered alternative merely because the requirement lists it.

The current admission function reports diagnostics. It does not return a selected-offer proof.
Use the retained manifest and the same matcher to verify this relation. Do not invent another offer-selection workflow.

Preserve exact scope refs, channel/window bindings, retention, export, sensitivity, redaction, availability, and fidelity checks.
Preserve scoped requirement conjunction and monotonic refinement in `experiment_evidence_refinement.py`.

Static capture offers and executable observation support are separate gates.
`raes_runtime/observation_admission.py` uses `observation_submission_diagnostic()` and installed `ObservationRuntimeCapability` records to check runtime support.
Reuse its capability resolver in `observation_capabilities.py` and its execution owner in `observation_execution.py`.

That gate rejects required observations alongside backend mutation without a compensating execution owner.
It also rejects export without a delivery owner and retention without a durable lifecycle owner.
Generic file support must not bypass these limits or turn an offer into an installed collector.

Resolve the generic verification owner before effects.
Unknown contracts must fail admission.
Unsupported integrity modes and coverage must also fail.
Unsupported required content checks must fail admission.
`evidence_integrity.py` owns supported integrity modes and `artifact_checksums.py` owns hashing algorithms.

Keep media eligibility specific to the selected contract. Generic file support must not widen the encodings of structured contracts.
Reuse the artifact model's media declaration rules; do not add a competing MIME parser or treat `"*"` as an emitted media type.
Redacted file capture needs an implemented policy verifier. A matching redaction-policy string alone cannot supply that verifier.

A checksum cannot stand in for custody, a signature, a timestamp, or an explicit format check.
Keep `none` as the absence of an additional integrity constraint; the artifact still needs its own verified checksum.

## Exact binding and coverage

The required join is:

```mermaid
flowchart LR
    D[Authored requirement] --> A[Existing capture admission]
    A --> S[Admitted capture specification]
    S --> E[Original evidence record]
    R[Original run and apparatus] --> E
    E --> F[Exact emitted artifact descriptor]
    B[Explicit immutable byte reader] --> V[Bounded byte verification]
    F --> V
    E --> J[Required-evidence join]
    V --> J
    J --> P[Existing run-bound proof]
    F --> C[Selected content check]
    C --> O[Separate result bound to exact input]
```

Keep the exact capture-spec and record sets and versions. Keep the requirement and run/task identity checks. Keep channel, role, media, sensitivity, and capture-window checks.
Join to the full emitted artifact descriptor. An id, URI, checksum string, or `satisfies_refs` alone is not enough.
Revalidate and copy metadata before reader callbacks, as the current code does.

Keep `ValidatedRunEvidence` context digests. Only the proof owner can create a proof. Proofs cannot be serialized.
An associated-artifact diagnostic tuple, boolean success, or manifest digest cannot directly mint this proof.

If a manifest is used, verify its exact set. Check the concrete original parent with `ExperimentArtifactParent`.
Do not introduce a mandatory second inventory merely to hash a file.

When sharing only the bounded byte operation, retain the original run/artifact binding in evidence satisfaction.
Do not weaken URI policy or fabricate a new locator to satisfy a manifest validator.

Bind collector settings through the original apparatus context's `configuration_parameters`. Keep the measurement-channel identity and record provenance.
Bind run parameters and original source records through the existing runtime retained-input checks.
Free text in `artifact.source` does not prove source identity.

Optional `provenance_refs` and a matching channel do not independently prove collector configuration.
A required configuration or provenance assertion must resolve to retained original records; otherwise reject the claim.

The current `_validate_record_window()` checks `captured_at`. It does not check collection start/end coverage.
The current disclosure check rejects loss for complete capture. Absence of loss text does not prove that no loss occurred.
Runtime `record_evidence()` independently requires a complete capture observation.

Preserve that observation and original collector disclosures without deriving either from byte verification.
Standalone contract checks cannot borrow runtime completion facts that were not supplied.
Do not repurpose descriptive enumeration coverage in `TypedRealizationDescriptionModel` as collector coverage authority.

If existing records cannot prove the requested source or period, fail closed.
Identify the unsupported guarantee.
Any minimal missing coverage assertion belongs to the existing capture/evidence owner and must remain distinct from retention validity.

Incomplete or unknown collection can retain verified bytes without gaining complete required-evidence satisfaction.
Backend collector qualification, startup ordering, isolation, and actual loss detection remain backend responsibilities.

An explicit content check needs a supported implementation before effects.
After execution, its result needs an exact versioned input binding.
Bind its result to the file checksum algorithm/value, size, artifact identity, original run, and applicable method/configuration.

`ExperimentDerivedMeasureModel` already carries method identity, parameters, source evidence refs, provenance, value status, and limitations.
Those fields do not prove that a check ran or read the exact bytes.
Use the existing evaluation execution/result validation and evidence join to establish that binding.

The current result envelope checks lifecycle and value shape. It does not check an arbitrary file-input digest.
Any missing exact-input rule belongs to that join, not free-form result details or a new result hierarchy.

Missing, failed, stale, differently configured, or differently bound results cannot satisfy a required check.
An unimplemented check must be refused; registering ordinary file retention must not advertise check support.

## Security and runtime surfaces

| Layer | Required control |
| --- | --- |
| Parser and shape validation | Reuse closed `SDLModel`/`ContractModel` shapes, strict JSON ingress, unique identifiers, typed references, and shared selector rules |
| Published contracts | Publish the generic contract rules without copying artifact/checksum schemas; retain schema and semantic validation for structured output |
| Capability and policy gates | Reuse capture dimensions and scoped observation policy; permission to retain a file does not grant capture or export permission |
| Authentication and authorization | No new endpoint or principal; existing runtime authorization, visibility projection, and installed reader/archive entitlement remain authoritative |
| Secret handling and locators | Retain `_validate_evidence_locator()` and `validate_safe_absolute_uri()`; reject credentials, secret query fields, traversal, controls, fragments, and file locators at the evidence boundary |
| Environment and configuration | No new environment binding, collector command, credential field, or arbitrary configuration loader; use existing typed apparatus parameters and secret-reference mechanisms where applicable |
| Host and operating system | Validators receive explicit streams; they do not fetch URIs, walk paths, extract archives, run subprocesses, or put secrets or file bodies in process arguments |
| Resource limits | Enforce count, per-file, and aggregate limits before reads; bounded streaming detects short or excess bytes without buffering whole captures |
| Error envelopes | Keep model `ValueError` conventions, stable `Diagnostic` codes, and existing `EvidenceIntegrityError`/`OperationalError` translation; do not add an exception family |
| Operational logging | Use `raes_contracts.operational_logging`, fixed messages, and `foreign_failure_record()` at provider boundaries; never log file bytes, protected configuration, or reader exceptions with values |
| Persistence and recovery | Callers own immutable staging, authorized retention, fresh readers, and durable availability; archive metadata alone does not establish retained payload availability |

The evidence locator policy is stricter than the associated-manifest absolute-URI policy.
Reuse the stricter policy at final satisfaction rather than broadening it to gain manifest reuse.
Packet captures and memory images can contain secrets even when their descriptors contain none.

Preserve sensitivity, redaction, participant visibility, and protected-source boundaries for the bytes as well as their records.
No new HTTP/MCP payload, workflow event, or log field should embed those bytes.

Structured satisfaction currently buffers each payload with a 64 MiB limit and a 256 MiB aggregate limit.
Associated verification streams with caller-supplied count, per-artifact, and total limits.
Reuse `AssociatedArtifactValidationLimits` for the file path. The caller supplies the policy.

Keep conservative defaults and align every outer runtime/input limit with the effective policy.
Do not raise only the local 64 MiB constant or remove aggregate accounting.

Limit each shared byte-check cache to one call. Key it by the full immutable descriptor identity.
Keep structured parse caches separate. Check each requirement even when bytes are shared.

Readers can be non-seekable. Reuse verified identity facts. Do not consume the same stream twice.
The runtime owner already closes transferred streams and supervises provider work.

## Compatibility, evidence, and boundaries

The generic file check is one extension point. Declared media alternatives, check method/settings, and caller-supplied resource policy are the others.
Another file format must need only a declaration and backend support, not an SDL grammar edit or framework parser.

Ordinary retention of an `application/json` file must not bypass a separately required structured contract.
Requested structured semantics select the structured verification owner explicitly.

Published schema authority remains under `contracts/schemas/` with the publication ledger under `contracts/schema-publication/`.
The composition root is `raes_schemas.schema_bundle()`. Generated output must match published schemas.

Keep schema invariants, public exports, corpus packaging, and consumer fixtures consistent.
Schema references must resolve locally through the existing registry. They cannot fetch network or filesystem resources.

Revise the universal JSON-content statement in `specs/sdl/observability-and-evidence.md` when introducing the generic file path.
Keep ADR-066 plane separation and ADR-077 associated-artifact claims. No new authority or store is needed.
Release-please owns versions and changelogs; do not edit them manually.

Existing regression owners include these explicit test modules under `implementations/python/tests/`:

- `test_issue_1401_media_type_coherence.py` and `test_issue_1237_output_registry.py`.
- `test_issue_1237_evidence_proof.py` and `test_associated_artifact_manifests.py`.
- `test_issue_1112_capture_admission.py`, `test_issue_1237_capture_dimensions.py`, and `test_exp_731_evidence_requirement_refinement.py`.

Conformance must distinguish PCAP and another binary media type from format validity and collection completeness.
Negative cases must cover missing/broken readers and short/excess bytes. They must cover checksum mismatch, substitution, media mismatch, source/configuration/run changes, and unsupported guarantees.

Include stale check results, selector misuse, resource exhaustion, metadata mutation during reads, and unchanged structured JSON/JSONL failures.
Only targeted tests run locally; full conformance, integration, and mutation suites remain CI work.

Non-goals are a packet collector, packet parser, generic parser plugin system, new experiment engine, new artifact store, archive implementation, and universal custody assurance.
This issue does not authorize new hosting, new services, automatic export, or data transfers.

It does not convert runtime history or operational logs into experimental evidence.
The scope is the missing required-capture join. Add only the contract rules needed to state and enforce its guarantees.

## Implementation selection

The generic contract id is `whole-file-v1`.
Empty field selectors select its entire artifact.
A separate `collection_coverage` assertion carries status, start, end, and a configuration digest.
The digest covers the original apparatus context and run parameter set.

The record's existing source, provenance, run, task, and artifact references supply the other bindings.
Complete satisfaction requires complete interval coverage and no loss disclosure.
Missing or unknown collection facts cannot satisfy a complete capture.
These are collector assertions, not independently measured loss or proof of authenticity.
The runtime compares them with retained original observations.
Standalone consumers must supply original trusted records.

The caller stages the bytes.
The validator reads that stream once.
It does not open a path or fetch a URI.
The file stays separate from its record.

No file-content check implementation is added or advertised.
Unknown check contracts remain unsupported before effects.
Existing structured output contracts still require their schema and owning semantic validation.
Whole-file retention cannot satisfy those contracts.
Caller resource limits apply to byte verification; structured parsing keeps its existing bounds.

The final file join requires the original backend manifest.
The apparatus owner checks its identity and any declared digest.
Admission and final validation share the capture-dimension projection.
Final validation narrows media to the actual emitted type before matching one coherent offer.
The runtime supplies its retained admitted backend and rejects a conflicting provider copy.

Only one required window is supported for each whole-file requirement.
Multiple windows fail before effects.
Absent coverage is omitted from legacy record serialization.
Supplied evidence cannot replace a different original record retained in run accounting.
The shared URI owner rejects inline-content schemes at metadata boundaries.
