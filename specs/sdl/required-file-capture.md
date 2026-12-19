# Required whole-file capture

`whole-file-v1` selects exact retained file bytes.
It uses the existing capture and artifact contracts.
It checks bytes, not file format.
Its `field_selectors` MUST be empty.
JSON Pointer field selectors still select fields in structured output.

A whole-file declaration MUST name concrete media types.
The backend MUST offer the same output contract and a matching media type.
Admission still checks all capture terms.
Unknown contracts MUST fail before effects.
Unsupported checks and integrity claims MUST also fail before effects.

Final satisfaction MUST join the original capture spec, record, run, source channel, and exact emitted file descriptor.
The consumer MUST supply an immutable reader for that file.
It MUST also supply the original backend manifest through `backend_manifest`.
The manifest MUST match the run apparatus identity and any declared manifest digest.

The emitted media type MUST match a coherent original offer for the full capture requirement.
A different declared media alternative cannot use an offer that does not support it.
The validator MUST check the actual size and checksum through bounded reads.
A JSON record, URI, checksum string, summary, or associated-artifact result alone MUST NOT satisfy required capture.

The record has a separate `collection_coverage` assertion.
It states collector status and start/end times.
Its `configuration_digest` is the canonical JSON digest of this object:

```json
{"apparatus": "the original apparatus context object", "parameter_set": "the original run parameter array"}
```

The strings above describe the values.
Producers supply the validated models' JSON values, including defaults and explicit nulls.
The apparatus context holds channels, component identities, configuration parameters, and setup evidence.
The record keeps its run, task, source, provenance, and raw file references.

Runtime publication MUST compare records with retained original observations.
Standalone consumers MUST supply original trusted records.
A matching digest shows consistent configuration.
It does not prove authenticity.

Complete capture requires explicit `complete` status, the full admitted period, and no loss disclosure.
Incomplete or unknown collection can retain verified bytes.
It MUST NOT gain complete satisfaction.

Only one required window is supported for each whole-file requirement.
Multiple windows MUST fail before effects.
An unbounded or unsupported period MUST fail closed.
The backend remains responsible for collector qualification, loss detection, and reporting.

Matching media types, sizes, and checksums MUST NOT imply a valid format or an executed content check.
A selected content check needs a supported implementation.
Its result must bind to the exact file and original execution context.
This contract advertises no file-format check implementation.
Unknown check contracts are rejected.
Structured contracts still require schema, owning-model, and field-selector validation.

The validator MUST NOT fetch locators or infer readers from host paths.
Metadata locators MUST reject inline-content schemes such as `data:`.
This rule applies to the artifact locator and to each record locator.

Count, per-file, and total byte limits apply before reads.
Callers can supply `AssociatedArtifactValidationLimits` through `ExperimentRunEvidenceInputs.limits` or final validation's `limits` argument.
Structured parsing keeps its existing 64 MiB limit.
Existing owners still govern retention, export, redaction, sensitivity, authorization, and archive availability.

No redaction verifier exists for whole files.
A whole-file requirement with a redaction policy MUST fail before effects, even when an offer has the same policy.

Absent collection coverage stays absent from serialized legacy records.
Supplied capture specs and supplied evidence records MUST each have distinct identities.
Supplied records MUST match original copies retained in run execution accounting.
