# Issue 1796 verification record

The branch adds the runtime-dependent backend conformance runner.
Portable checks remain in `conformance` and `conformance/realization`.
The runtime runner imports those public owners. Portable checks do not import the runtime.
The existing backend command keeps its fixture-only behavior until #1797 and #1894 compose the runtime command.
Python and published schemas are unchanged.

## Acceptance mapping

- [x] Issue: shared cases, execution and results use `runtime/conformance/probe.go:21` and `conformance/report.go`.
  Family judgments inspect measured records, calls and independent observations.
- [x] Issue: typed harnesses replace object parameters in `runtime/conformance/types.go:74`.
  Host code supplies authority, disposable targets, independent observations and cleanup.
- [x] Issue: runtime probes use `Runner.CheckTarget`, `CheckModular`, `CheckMixed` and `CheckTemporal`.
  Their entry points are in `target.go:33`, `modular.go:119`, `mixed.go:59` and `temporal.go:17`.
- [x] Issue: reports keep their common owner and live bindings in `conformance/live_report.go` and `conformance/report.go`.
  Profile obligations come from published artifacts. Effects come from the governed union.
- [x] Issue: golden and source cases use `runtime/conformance/testdata/source-case-map.json`.
  That map links 283 source tests, 80 source modules and test files, and ten independent captures.
  It also links the existing #2079 map. A map entry is not an execution result.
- [x] Issue: limits, security, failure and recovery checks use the map's evidence groups.
  These include protected archives, exact replay, durable reopen, no-effect refusals, cancellation and safe foreign failures.
  Go's declared interfaces exclude untyped harness carriers.
- [x] Issue: the design check passed before implementation.
  The accepted API proposals, architecture model, declaration files and design markers retain the approved boundaries.
- [ ] Issue: all hosted checks pass. CI, coverage, mutation and fuzz results remain pending until publication.

Paths above are relative to `implementations/go`.
The source-case map gives full paths and test names for each evidence group.

## Independent evidence

The capture scripts are in `runtime/conformance/testdata/reference_*.py`.
Run them from the repository root with `implementations/python/.venv/bin/python -I`.
They read the released Python owners and synthetic source fixtures. They do not read Go results.

The modular capture runs four named source modules: 66 source tests and 57 measured judgments.
The opacity capture runs the opacity backend module: 37 source tests and 52 measured projections.
The policy capture enumerates 768 independent violation combinations.
Execution, realization and temporal captures retain their source inputs and native expected evidence.
The mixed captures retain the finite catalog, report metadata and reusable-control source verdicts.
Native handoff tests reuse the independent staged profile and handoff captures from the runtime owner.

The source emits the drain case identity twice across isolated lifecycle preconditions.
The later Go case uses `participant-execution-drain-after-reset`.
A duplicate identity cannot establish report coverage.
The source-case map records this source defect.

## Targeted local checks

The following checks passed before review:

- The runtime conformance test selection covers the changed probe families, authority, cleanup, replay and archive boundaries.
- Portable live-report and realization tests pass.
- Frozen contract corpus comparison and backend command argument tests pass.
- Shared materialization admission, opaque payload nulls and protected archive readback tests pass.
- Ordinary governed action, native refusal, final-sink enforcement and linked-selection refusal tests pass.
- Normal architecture and design checks pass. Targeted Go lint reports no findings.

CI owns full tests, integration, coverage, mutation and fuzz suites.
No live concrete backend qualification has run.
No concrete backend integration lesson is asserted from these test doubles.

## Changes found by live probes

The materialization probe exposed missing native serialization defaults in shared commitments.
The fix applies the native plan serializer only to closed model objects. Arbitrary payload nulls remain intact.
The protected archive renders SDL. The runtime now checks the stored bytes against their record and compares the complete original and retained models when rendering changes bytes.
This comparison includes materialization provenance.

The reusable-control probe exposed an overbroad guard on ordinary governed actions.
A reusable policy no longer blocks an unlinked ordinary action.
Actor, audience, crossing, final-sink and native-result checks still apply.
Linked selections still fail before dispatch when live proposal authorization is unavailable.

The temporal probe exposed a missing initial due pass, incomplete phase advancement and a native time declaration default.
It also exposed equivalent nested published defaults in native outcome evidence.
The shared owners now preserve the source behavior. Forged evidence remains refused.

## Review repairs

The first review found four defects. Each has a regression test.

- Runtime shutdown could be skipped after a harness panic. Each mixed and policy runtime now defers closure within its lifetime. Failed closure retains `cleanup-unverified` and prevents a passing case. The adjacent modular, opacity, target and temporal owners also attempt safe closure.
- The default source could not execute on a provisioning-only backend. The approved `planning.ProvisioningOnly` projection retains native plan authority and provisioning diagnostics. It excludes orchestration and evaluation. The default probe now makes a real provisioning call and produces snapshot entries.
- Policy probes disabled final-sink enforcement. They now require the existing resolver, including when a harness supplies the legacy false flag. Resolver refusal prevents native action effects.
- Arbitrary input errors could pass as policy denial. Only authorization errors from projection or delivery can be expected thrown refusals. Each negative case also requires a fresh matching policy decision and audit record. Harness `ExpectAudit=false` cannot waive this check. Input, conflict and integrity failures fail the case.

The 768 captured policy combinations remain the independent source judgment record.
The runtime adds the mandatory security evidence checks above these source predicates.
It does not copy the unsafe Python exception and enforcement shortcuts into a passing security claim.
Python and the published schemas remain unchanged.
The portable source-case map now points to the retained internal evidence package.

## Post-review artifact check

One adversarial consistency check compared the repairs with the accepted API decisions, architecture declarations, source-case maps and user documentation.
It found repeated design prose and Go-only security rules placed under an unrelated reference section.
The repair removes that repetition and puts those rules in the Go library section.
The check also removed stale processor CLI evidence claims from the portable map.
All recorded Go function references in both maps resolve to existing functions.

The review regressions and adjacent runtime checks pass.
The planning projection and its unchanged planning-owner boundaries pass.
Targeted lint, architecture, design and prose checks pass.
Repository file-local policy checks pass for the changed files.
Hosted checks remain pending until publication.

## Second review repairs

The second review found two defects.
The orchestration and evaluation helper checked submission alone. It now checks receipt acceptance and retained execution state.
The new regression first demonstrated that both failed native phases were hidden after successful submission.
Both cases now fail their target probe, while provisioning still succeeds.

Foreign diagnostics could reach durable status and reports with private fields intact.
The approved `diagnostic.FromExtension` function now supplies one fixed code, domain, address and message, with an allowlisted severity.
Backend result admission, backend findings, realization evidence and temporal report assembly use this function.
Synthetic private-value tests cover every diagnostic string field, a successful temporal warning, retained operation status and both report encodings.

Trusted runtime terminal records retain their fixed diagnostics. Malformed provider-result diagnostics remain refused.
The account and provider-advice tests now require the same safe public projection.

These fixes intentionally correct the unsafe Python receipt and diagnostic behavior.
The source fixtures and their independent expected judgments remain unchanged.

## Second review artifact check

One consistency check compared the second review repairs with the approved diagnostic API, runtime ownership, architecture and report contracts.
The fixed runtime clock-driver record keeps its own diagnostic. Extension records use the shared safe projection.
All recorded Go function references in the source-case maps resolve.
The Python runtime sources, published schemas and independent capture expectations remain unchanged.

The new privacy, phase-outcome and diagnostic API tests pass.
Provider, account, time, scheduling and concurrent-result boundary tests pass.
Targeted lint, architecture, design and prose checks pass. File-local policy checks pass for all changed files.
Hosted checks remain pending until publication.

## Hosted check repairs

The documentation job found a missing topic for the new public realization package.
The reference generator now maps `conformance/*` to the existing contracts topic.
Native reference generation and generated-prose STE checks pass.

The shared admission job found that native defaults could reconstruct an empty trusted predecessor document.
Materialization admission now requires an explicit `entries` object before that projection.
The trusted-document corruption regression passes, including both failed predecessor cases from CI.
A separate regression accepts explicit empty state with optional defaults and refuses absent owner state.
The live materialization probes still pass.

The runtime job found older tests for codes and messages from backend results.
These tests now check the fixed fields and the error or warning severity.
Each record in a backend result gets this safe form. This includes refusals built before result admission.

The tests still check failed outcomes, unchanged refused snapshots, tool history and exact advisory counts.
Attachment refusals still make no dispatch.
Direct runtime settlement records keep their runtime codes.

The next runtime job reached its 25-minute limit without an assertion failure.
It also ran the new conformance probes. The conformance job still selected the old internal path only.

Use the existing conformance job for public portable, runtime and internal conformance packages.
List the other runtime owners in the runtime job. Keep all package tests, coverage and existing time limits.
Check that every product package belongs to exactly one test group.
The local inventory check assigns all 70 product packages exactly once. The four targeted workflow policy tests pass.

The conformance job then found one old fixture path in the moved portable semantic test.
The test now reads the existing internal runtime-state capture from the Go module directory.
The capture and its expected judgments are unchanged.

All test jobs then passed. The product Go gate found import-order errors in 13 files affected by the package move.
The configured formatter sorted these imports. The repair changes no other code.

The product coverage gate then reported 89.5%, below its 90% floor.
Targeted boundary tests now exercise durable replay, required owner reads, callback failures and exact optional backend roles.
They also check mixed and temporal refusals, protected archive bytes, failed phase outcomes and report evidence.
Action replay alone still cannot prove modular control. Failed status reads and unresolved cleanup cannot supply passing observations.

The tests retain the source expectations and use the existing independent captures.
All source-case test references resolve. The source inventory still has 283 Python tests, 80 source files and 10 captures.

The local coverage union uses the retained hosted profile and only the new targeted tests.
The Go coverage tool projects 90.0% for that union. Hosted CI must confirm coverage for the published revision.
The coverage floor and production code are unchanged by this repair.

Hosted CI confirmed 90.0% product Go coverage at `ea7a0625e51f979234842eeee6b396c8b4ac1691`.
All test, integration, architecture and product Go jobs passed at that revision.

SonarCloud then reported 15 code-smell findings and no security hotspots.
Shared constants now replace the repeated literals. Three signatures group parameters of the same type.
One test uses its scope expression directly.

The opacity result builder derives observations and diagnostics from the measured pair, with six arguments instead of nine.
These changes preserve the measured evidence, diagnostic fields and report judgments.
Fresh hosted checks must confirm the repaired revision.

Base synchronization also retained the merged satisfiability variable-name fix.
The architecture source commitments and generated component view bind both changes.

The next product gate reported 89.9% Go coverage after base synchronization.
New boundary tests cover policy operation readback, setup failure, mixed condition hooks and protected archive storage.
They require observed outcomes and retained bytes before a probe can claim success.

The retained hosted profile and targeted test profile project 90.0% with the Go coverage tool.
The coverage floor and production code are unchanged. Fresh hosted checks must confirm the new revision.
