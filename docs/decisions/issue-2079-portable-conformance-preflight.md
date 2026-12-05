# Portable conformance architecture preflight

Issue #2079 covers finite processor checks, backend fixture checks, and evidence checks that can run on supplied data.
The issue is the contract for this slice. This review uses checkout `f63667bc38` and the recorded corpus for its compatibility evidence.

## Ownership

Keep suite selection, case verdicts, and report assembly in the Go conformance layer in RAE.
Keep schema and family rules with their existing contract owners.
Reuse SDL, processor, and backend APIs for the work the suite checks.
The command maps arguments and streams to the same core that the parity runner exercises.

The fixture suite reaches `raes_runtime.result_contracts` through the Python snapshot dispatcher.
The Python report also reaches live probe types and modular validation.
Preserve the portable snapshot and event checks through contract admission.
Keep live-only fields in the existing JSON shape when parity requires them, using their recorded null or empty values.
Use [the runtime split decision](issue-1891-runtime-repository-boundary.md) to check the full import graph, including tests.

Start with `implementations/go/internal/conformance` as the suite owner.
Remove the model's permitted runtime edge from the portable layer.
The planned public `conformance` package commits fixture, processor, and modular report symbols together.
ARCH-015 checks the full declaration when a new package occupies that path.
`ValidateProcessor(processor.Compilation)` also lacks the inputs needed to run the finite suite.

Keep the public commitment governed by [the consumer API design](issue-1825-public-go-api.md).
Review that commitment explicitly if this slice needs an early public surface. Avoid placeholder modular APIs.
The [command composition](issue-1825-public-go-api.md#combined-command-composition) belongs to #1797.

## Existing owners and trust boundaries

| Boundary | Owner and guardrail |
| --- | --- |
| SDL and processor | Use the public `sdl` parser and limits, `processor.Compile`, `processor.Manifest`, and `planning.PlanWithManifest`. Use the typed phase plans for the three plan checks. Use `backend/stub` manifest defaults for planning. |
| Manifest and config | Use `base/ingress`, `contract/validation`, `contract/admission`, and the generated `contract/binding` types. Preserve the 1 MiB manifest limit and the envelope refusal. The existing plan and reconcile parity adapter records that boundary. Use a shared manifest loader at the command boundary. |
| Profile selection | Reuse `backend.LoadProfile` for packaged profiles and `contract/profile` for packaged profile documents and validation-profile selection. Keep the backend profile grammar and filename-to-payload identity check with the existing loader. Admit override documents against `backend-profile-v1` and preserve defaults, including an omitted `schema_version`. |
| Files and operating system | Use the embedded `internal/contract/corpus` by default. Accept explicit profile and fixture filesystems. Root host overrides at the adapter using the `os.OpenRoot` pattern from `sdl/module`. Check containment at open time. Use bounded reads and reject paths to special files before reading. Cover symlink escapes and a directory named as a fixture. |
| Evidence and workflow state | Use `contract/admission.ValidateExperimentRun`, `contract/profile.CheckBehavioralClaim`, and existing workflow, snapshot, time, and result contract rules. Keep supplied artifacts inert. Take trusted resolvers and verification authorities from explicit owner inputs. |
| Authentication and secrets | This path has no HTTP authentication, runtime actor, credential lookup, environment bindings, or process launch. Report and fixture values grant no authority. Keep any logical secret reference inert under its existing contract rules. Keep source and credential values out of argv and logs. |
| Faults and logs | Use `base/fault`, `contract/diagnostic`, and `internal/base/logrecord` with `log/slog`. Emit safe codes, approved locations, and fixed message text at the boundary. Log a foreign failure once where it is handled. `logrecord` escapes strings, so callers still own value redaction. |
| Persistence | Keep the runner read-only. The host owns any storage of reports. Use the existing content digests and claim references as evidence, with operational logs as a separate surface. |

Resolve schema IDs through the [publication manifest](../../contracts/schema-publication-manifest.json).
Use the existing admission rules for supported contract IDs, concept bindings, capability vocabulary, and capability prerequisites.
Apply the portable parts of the [backend conformance guardrails](../explain/reference/backend-conformance.md#security-and-runtime-gates).

Use the profile ID and supplied filesystem as the variation points.
A new governed profile can drive fixture checks from its published contract list.
The packaged profile owner currently lists six backend profiles.
If packaged discovery needs to grow, change that owner to discover published files.
Avoid a second profile enum, a second schema catalog, and path discovery from the working directory.

Use fixed built-in processor probes by default. Explicit typed probe and feature inputs support specialist checks and regressions.
Keep implementation selection in process and under caller control if an alternate processor is needed.

## Verdict and report guardrails

- Keep the 64-character case ID grammar and 1 MiB SDL probe cap. Require unique probe IDs and a nonempty unique feature selection.
- Keep declared features, exercised features, and unsupported features distinct. Preserve required contract and concept binding gaps. Require a positive probe.
- A syntax-negative probe needs a parse refusal. A semantic-negative probe needs the declared compilation error codes. Preserve stage ordering and deduplication. A planning failure cannot stand in for a compilation result.
- Check every phase plan with its contract owner. Confirm required operation addresses and the returned planning backend digest. Planning performs no backend I/O.
- Preserve fixture order, raw-byte digests, and positive coverage. Apply `admission.SealFixture` before validation where the fixture kind allows it. Keep the expected rejection and its diagnostic as separate facts.
- Preserve the fixture suite's schema gate and semantic phase. `CheckSchema`, `CheckPortable`, and full `Validate` make different claims. Use the existing local and contextual rules at the matching strength. Keep context-required outcomes when fixture inputs lack trusted context.
- A runtime snapshot is a portable document here. Check its semantic cases against the contract owner, including seeded failures beyond field shape.
- Check JSON ingress differences against the reference cases. Preserve the Go ingress policy and resolve any verdict difference through the existing parity process.
- An unreadable fixture aborts the suite with a sanitized operational failure. Malformed fixture content has a case diagnostic. A missing or malformed profile has a report diagnostic. An unexpected defect has the application failure envelope, including exit status 70 where the reference uses it.
- A missing published schema for a required contract aborts the run. Never omit it from the report's contract set.
- Report validation binds the verdict to unique case identities, required coverage, and bounded claims. Preserve failure and unsupported cases as evidence. Preserve JSON field names, nulls, empty lists, summary counts, diagnostic codes, and order. Text is a terminal-safe view of the same result and exit status.
- Use `base/canonjson` with `base/digest`. Schema content uses sorted compact UTF-8 JSON. Artifact and profile identities use the reference canonical form. Fixture references hash raw bytes. Hash each normalized document in its own format.
- Supply release identity from the existing producer version seam. The golden recorder pins the comparison version. Keep build identity, processor identity, and the planning backend identity distinct.

## Shared evidence checks

Use one implementation for common evidence admission. Share nonblank text, unique references, exact verification binding, and evidence identity checks where the acceptance rules match.
Preserve the narrower lowercase `sha256:` grammar for verification pins. The general `digest.Valid` accepts more forms.
Python's whitespace set includes U+001C through U+001F. Preserve the reference check at this boundary.

Retain typed, immutable assembled evidence with an authority that callers cannot forge from booleans or JSON.

Keep bounded necessity, repeatability, and behavioral probe outcomes under their own rules.
Preserve the order of case, claim, capability, evidence, and disposition checks.
Bind both runs or worlds, their artifact references, and their exact producer and validator identities.
Missing, unsupported, inconclusive, and refuted outcomes carry different evidence.
Reset, cleanup, residual state, freshness, and observation provenance remain meaningful checks even when the runner only reads records.

Reuse `processor/analysis` and `processor/comparison` for authoring path comparisons.
Keep source edits with `internal/sdl/authoring` and portable document operations with the contract owner.
Preserve the authoring profile and vector digest checks, the 16 KiB profile and 128 KiB vector caps, and the 64 KiB SDL limit.
Preserve the vector count limit from the profile and the parser limits from `processor/analysis`.
Reuse the limits on diagnostic count, key and message size, and the transformation report.

Keep the 32 KiB transformation case and 1 MiB portable artifact limits and case-level failure behavior.
For portable realization observations, reuse existing `processor/realization` and contract checks where their evidence scope matches.

## Architecture and compatibility evidence

ADR-123 governs Go engineering and contract-based development.
ADR-124 requires package owners, imports, exact typed API commitments, and a current architecture view before code.
The implementation design belongs in `implementations/architecture.json` and its bound evidence. It must pass `archcheck -design` before coding.
Record the parity dependency edge and enforce the runtime boundary for test imports.
This note records the preflight only.

The recorded corpus contains five processor command cases. Three carry JSON and two retain the exit status of text invocations.
It also contains fixture-only backend command records, including an override profile outside the built-in names.
Neither command has a registered Go runner at this revision.
Reuse the parity runner inventory, filesystem inputs, result envelope, and comparison policy from [the corpus design](issue-1778-parity-corpus-design.md).
Use the existing contract generator if packaged input wiring needs adjustment.

Carry over the in-scope issue-numbered defect cases as well as evidence-family tests.
The #222 tests cover verdicts and reporting. The #1678 sweep and isolation tests cover error boundaries and sanitization.
The #1711 tests cover missing published schemas. The #1365 and #1870 tests cover validation strength and context.

Use targeted local verification. Canonical CI owns full tests, coverage, mutation testing, fuzzing, and regression checks.

## Non-goals

Excluded work includes native backend qualification, live probe families, runtime realization and materialization runners, and runtime repository migration.
Published schemas, fixtures, Python behavior, and the CLI release switch follow their existing authorities.
No new plugin system, execution workflow, storage layer, or conformance-specific exception hierarchy belongs in this slice.
