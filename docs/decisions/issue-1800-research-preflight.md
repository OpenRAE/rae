# Research instruments architecture preflight

Issue #1800 is the delivery contract. It has no requirement UID.
This note supplements the [instrument design](issue-1800-research-instruments-design.md).
It records repository boundaries and acceptance risks, not an implementation plan.
No additional ADR, schema family, or framework is needed.

## Readiness and ownership

The inspected base is `4f45c9d6ed13b458be9a73d2355987e715ba4074`, with staged instrument code and design changes.
On entry, `docs/develop/go-architecture.md` contained merge-conflict markers.
The first `archcheck -design` failed `ARCH-014` for a stale view.
A later check passed after that file changed during this preflight.

By final inspection, the checkout had advanced to `e83ee3d4e7c8c05487e83193d50408a6fa8f38bf` and the merge was resolved.
The final design check passed. This preflight changed only this note.
This does not prove that the design gate passed before the staged code was written.

[ADR-124](adrs/adr-124-go-architecture-model.md) remains the architecture authority.
Declare changed packages, imports, build settings, and exported names in `implementations/architecture.json` before further code changes.
Update its bound API records and owning-design commitments through the existing tools.
Review the resolved system view and pass `archcheck -design` on that model.
Do not treat passing an unchanged model as approval for a new interface.

`tooling/go/governance` owns research rules and returns its existing `Report` and `Finding`.
`tooling/go/cmd/researchcheck` owns argument admission, output formatting, and exit behavior.
`go/cmd/researchobserve` obtains candidate behavior through existing product owners.
All three paths start under `implementations/`.
The observer remains a private development executable, outside the published command inventory.

The [runtime split](issue-1891-runtime-repository-boundary.md) keeps language, processor, and contract checks in `rae`.
Runtime inventory descriptions remain SDL metadata even when their names contain `runtime`.
Issue #1894 moves the completed execution-dependent producers into the runtime repository.
The current protocol references constructed snapshots and scripted probes. They establish no live deployment claim.
The instrument design now specifies their native adapters before extraction; no external runtime bundle is a prerequisite.

## Required boundaries across the data path

The table names existing owners and required checks.
It does not certify the staged code.
Go package paths below are relative to `implementations/`.

| Layer | Canonical incumbent and required protection |
| --- | --- |
| Repository files | `tooling/go/governance/repository.go` owns rooted resolution and secret-path exclusion. Preserve containment across links and parent components. Research descriptor checks in `research.go` also refuse special files, replacement, and changed reads. Use nonblocking opens and reference-specific byte bounds before decoding. Apply admission to explicit evidence paths too. |
| JSON, YAML, Markdown, Python source | Reuse governance `json.go`, `yaml.go`, `parsing.go`, `repo_python.go`, and `repo_python_validity.go`. Their reference profiles differ from product ingress. Preserve duplicate-member behavior, integer and depth limits, newline handling, aliases, and discovery order per instrument. Parse Python as inert source; never execute candidate tests to recover facts. |
| Observer envelopes | Reuse `go/base/ingress` and the existing observer protocol. Check version, operation, exact required members, duplicates, trailing data, and result/refusal exclusivity. Enforce lower operation limits inside the outer envelope limit. A malformed response, timeout, nonzero exit, or unexpected stderr cannot count as a scientific result. |
| Shapes and semantic admission | `contracts/schemas/` remains normative. Reuse `go/contract/binding`, `validation`, `admission`, `concept`, and `profile`, plus the packaged corpus. Schema validation alone does not establish semantic admission. Use existing sealed fixtures and family predicates. Do not copy model rules into the research verifier. |
| SDL and processor observations | Reuse `go/sdl`, its internal source and authoring owners, `go/processor`, and `go/processor/analysis`. Production CLI observations use `go/command/authoring`. Model metadata comes from its canonical descriptors and schemas. Never compare a generated table against another copy of that table. |
| Configuration and environment | Validate `ResearchRequest` tool/mode combinations and observer operation inputs. Keep note overrides repository-relative. Reuse `sdl.ParseOptions.Validate`, source limits, and admission's `sdl_environment.go`. Authored environment bindings, locators, and command strings remain data. Do not introduce ambient configuration lookup or arbitrary solver options. |
| Authentication and secrets | These local instruments add no principal, token, or service endpoint. Trusted callers select executable and evidence identities; candidate records grant no authority. Do not resolve logical secret references or read secret files. Runtime authentication and authorization stay with runtime. A digest or successful analysis grants no execution permission. |
| OS execution | Reuse the observer's verified executable-descriptor handoff and bounded streams. Admit solver bytes through existing artifact policy and `analysis.OpenSolver`. Clear inherited environment; pass document bytes on stdin or through private staging. Keep payloads and credentials out of argv and diagnostics. Fixed operations never become shell commands or record-selected programs. Preserve deadlines, cancellation, child cleanup, and offline behavior. |
| Errors and output | Reuse `go/base/fault`, governance `errors.go`, and product diagnostics. Keep standard error wrapping and the six existing categories. Preserve safe reference findings and per-command stream/exit behavior. Separate normal rejection from transport or operational failure. Do not print arbitrary wrapped causes, source bodies, or subprocess output as error text. |
| Operational observation | ADR-116 and ADR-066 separate logs, audit, research evidence, and provenance. Reuse `log/slog` with `go/internal/base/logrecord` where accessible. Do not bypass Go visibility or add a new public logging API for tooling. Keep machine-readable stdout clean. A research finding is not an operational log record. |
| Evidence and persistence | `tooling/go/internal/researchcapture` owns discovery, retention, selection, source binding, and publication under the [capture design](issue-2084-go-proof-and-research-captures-design.md). Instruments own protocol checks and replay. Reuse existing canonicalization profiles and raw-byte pins. Add no database, capture index, publication counter, or independent retention writer. |

## Integration seams that need an explicit contract

The revised design moves the existing capture owner into tooling `internal/researchcapture`.
The command delegates to that owner. Governance reuses its admitted inventory through `Inspect`.
At entry, the staged `CheckResearch` refused formal validation and specification coverage at their normal entry points.
The completed implementation admits the whole inventory and replays its selected record through the native observer.
Single-bundle helpers alone do not satisfy issue acceptance.

The capture owner's `replay.go` already defines a versioned stdin request.
It contains `version`, `family`, `mode`, `bundle_root`, `manifest_path`, and `source_roots`.

Its result contains `version`, `findings`, and `cases` with validation, verdict, measures, and claim scope.
At entry, the `researchcheck` flag interface did not implement that exchange.
The completed command admits the versioned stdin exchange as well as its existing flags.
Use this existing process contract for capture replay; keep observer requests distinct.
Do not send an observer envelope to the capture runner or copy its inventory reader into governance.

The capture sandbox supplies a read-only bundle and independently pinned instrument.
Version 2 replay receives an independently pinned observer and optional solver at fixed read-only tool paths.
Record their exact handoff in the owning design before wiring the boundary.
A host absolute path is not automatically visible inside the sandbox.
Keep its environment, mounts, size limits, source inventories, and binary identities consistent.
Do not weaken isolation to make a local replay work.

The observer's descriptor execution uses Linux `/proc/self/fd`.
Check that the chosen host profile and nested sandbox provide that path.
This runner alone establishes no support for other operating systems.
Keep the existing host checks; add no silent fallback to a path-selected executable.

The extension seam belongs at the existing request boundary.
Use explicit family, mode, selected manifest, source roots, and trusted dependency pins.
Keep protocol versions and case identifiers explicit, with closed admission per version.
A new capture must not require extending hard-coded release lists in each instrument.
Do not add a generic registry, plugin loader, callback dispatcher, or second workflow engine.

## Scientific identity and compatibility

Keep retained evidence, current replay, and fresh observation distinct.
A new source digest cannot renew an old observation.
New Go evidence uses the capture owner's collection and source-binding rules.
Keep Go candidates outside the active Python evidence index until #1804.
Published research bytes, historical Python identities, and retention receipts remain unchanged.

Preserve each protocol's population, denominator, exclusions, controls, and claim strength.
Keep scientific negative outcomes separate from failed validation or incomplete execution.
Budget exhaustion, missing runtime evidence, and unavailable solvers cannot become success or unsupported-result claims.

Legacy result hashes use their reference encoding and omission rules.
Production contract hashes use their existing canonicalization owner.
Do not replace either with an arbitrary JSON serialization.
Preserve absent versus null values, booleans versus integers, exact strings, and ordered findings.
Keep exception eligibility, expiry, and application order specific to the reference tool and mode.

Both research oracles remain finite test instruments with no I/O or production solver role.
Preserve lexical scope, typed values, knowledge states, budgets, and synthetic producer boundaries.
Do not interpret their rules as public SDL or as runtime guarantees.

## Verification and non-goals

Reuse the instrument design's Python case inventory, including numbered defect regressions and indirect callers.
Every reference limit, security check, and failure case needs an independently expected Go case.
Check failure order, messages, nullable paths, JSON omissions, empty arrays, report modes, streams, and exit codes.
An independent Python comparison must cover the same candidate repository state.
Clean-input verdict equality alone is insufficient.

Reuse `.github/workflows/canonical-verification.yml`, the parity corpus, ADR-123, and existing module inventories.
The parity job selects governance comparisons, capture comparisons, and `cmd/researchcheck` live comparison tests explicitly.
It supplies their frozen reference interpreter and trusted observer inputs.
A green job that skips these comparisons is not research parity evidence.

Keep both modules independently buildable with `GOWORK=off` and their reviewed dependency pins.
CI must bind observer and verifier to the same candidate commit and retain their distinct build identities.
Keep full tests, mutation, fuzzing, coverage, and regression gates in CI; use targeted checks locally.
Python tools and gates remain authoritative until #1804.

The canonical workflow remains `.ground-control.yaml` with `.gc/plan-rules.md`.
Its configured integration branch is `go-cutover`; this run invents no requirement UID.
Reuse `implementations/.golangci.yml`, `.gremlins.yaml`, and the existing coverage and module checks.
Artifact admission keeps the existing lock, host profiles, selector bindings, and policy validators.
Prose uses the pinned doc-tools skill and explicit-path checks from the documentation style guide.

This issue adds no runtime service, authorization mechanism, public research API, or production description solver.
It rewrites no published schema, scientific claim, historical research record, or Python gate.
It does not publish captures, perform the runtime split, or execute the Go hard cutover.
Avoid live network discovery, cross-checkout imports, copied validators, and self-reported trust pins.
