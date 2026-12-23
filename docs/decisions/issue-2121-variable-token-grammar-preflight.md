# Variable tokens in satisfiability analysis

Issue: [#2121](https://github.com/OpenRAE/rae/issues/2121).
Requirements: DSL-101 and ASR-503. Date: 2026-12-14.
Source revision: `e10987428296472b747b48798721bcb1036f6cb8`.

Reuse the native SDL token recognizer for satisfiability translation.
The token repair alone does not fix public evidence admission at this revision.
The published evidence schemas also reject digit-leading and qualified names.
This note records the design boundary and the contract blocker.
It does not approve a schema change or give an implementation plan.

The [processor analysis design](issue-1789-processor-analysis-design.md) remains the architectural owner.
The [satisfiability specification](../../specs/formal/scenario-satisfiability/README.md) defines phase, outcomes, and bounded translation.
No new ADR is needed for reuse of that design.

## Ownership and the reuse boundary

The grammar owner is `implementations/go/internal/sdl/authoring/references.go`.
Its `variableTokens` accepts lowercase portable segments, digit-leading segments,
and `__private` in namespace positions. Each ordinary segment has at most 64 characters.
The final segment must be an ordinary portable identifier.

`semanticVariableNames` in `authoring/semantic_variables.go` already returns
unique names in first-occurrence order. The semantic checker, explicitness
analysis, import constraints, and instantiation already use it.
Token replacement and import rewriting use the same `variableTokens` owner.

Expose this existing operation through the established `sdl` facade.
The intended narrow seam is `VariableNames(value string) []string`, backed by
the authoring helper. Keep its matcher private and its results independent.
The operation finds tokens.

It does not admit a scenario or resolve a name.
It does not substitute a value or grant access to an import.
It consumes a scalar from the already bounded model in this analysis flow.
It needs no grammar option, registry, injected parser, or new package.

`processor/analysis` retains occurrence traversal, source addresses, target
membership, and unsupported diagnostics. Both uses of its current
`variableToken` need the shared owner: `variableOccurrences` and `validNodeTarget`.
The latter must still reject normalized node values containing unresolved tokens.

Whole-value classification compares the complete scalar with the recognized
`${name}` spelling. One unique name does not imply a whole-value occurrence:
`${n}${n}`, `text-${n}`, and a token followed by whitespace remain embedded.
One scalar keeps each name once.
The same name at different addresses keeps separate occurrences. Keep sorted map traversal, array order, and JSON Pointer escaping.

Keep reading `sdl.ModelBytes`, which includes the composed model.
`DocumentBytes` is not a substitute for imported variable identities.
Exclude `variables`, `imports`, `module`, and `expansion_provenance` as today.
Recognition must cover other authored values even when their addresses are unsupported.
Retain 128 symbols, 256 domain members, 512 clauses, and the 5000 ms solver-operation budget.
Keep the existing derived solver-check budget and canonical witness and core orders.

Do not substitute `base/address.Valid`: it validates compiled addresses,
requires multiple segments, and admits a final `__private` segment.
SDL variable references, authored local identifiers, JSON Pointers, and compiled
runtime addresses are distinct concepts.

## Evidence contract blocker

Both published schemas under `contracts/schemas/satisfiability/` give
`ConstraintSymbolModel.variable` this shape:

```json
{"pattern": "^[A-Za-z][A-Za-z0-9_-]*$", "maxLength": 128}
```

The generator owner is
`implementations/python/packages/raes_processor/satisfiability/evidence.py`.
Its shared `ConstraintSymbolModel` supplies both evidence revisions.
The schema rejects `1n`, `123`, and `kit.1n` before Go semantic predicates run.
Required variables still produce symbols even when the broken translator misses their occurrences.
Consequently, both completed and unsupported evidence can fail `admitOutput`.

This is a contract defect beyond token discovery. Translation tests alone cannot establish public success.
Do not bypass `admitOutput`, omit symbols, rename variables, or report a supported
token as unsupported to hide the failure.
Resolve the contract scope explicitly before claiming an end-to-end repair.
A separately governed correction can be a prerequisite; it must not remain an unstated dependency.

Any correction must follow ADR-009 and keep the published schemas and generated
bundle identical through `tools/check_generated_schemas.py`.
Reuse `raes_contracts.variable_references` and the existing qualified identity
rules in `raes_contracts.identifiers` rather than inventing another name grammar.
`QualifiedName`, `require_qualified_identifier`, and
`qualified_property_names_schema` already cover local and composed identities.
Keep the 128-character evidence limit distinct from the 2048-character qualified identity limit.
Also keep the parser namespace budgets.
Do not remove bounds or silently widen them during a regex repair.

The shared Python model affects v1 and v2 generation, so compatibility review must cover both.
Keep historical evidence and corpus captures unchanged. Preserve theory, target
coverage, solver settings, witness selection, core reduction, and outcome meanings.
An existing schema edit does not change its publication record.
A new or removed schema uses the existing entry or tombstone route.
No new evidence version or contract is selected by this preflight.

## Cross-cutting boundaries

Paths below are relative to `implementations/go/` unless stated otherwise.
These are consumers and gates to inspect, even when they need no edits.

| Layer | Canonical incumbent | Required behavior |
| --- | --- | --- |
| Source and configuration | `sdl.ParseOptions.Validate`, `processor/analysis.readAnalysisSource`, `internal/sdl/source`, `sdl.SourceContext` | Preserve format, migration, byte, depth, namespace, and composition limits. Keep explicit filesystem, source-map, lock, and trust authority. |
| Authored shape and semantics | Published `sdl-authoring-input-v1`, `contract/validation`, `internal/sdl/authoring` | Preserve local key validation, private-reference policy, and undefined-variable checks. Qualified identities come from admitted composition, not relaxed authored keys. |
| Token discovery | `authoring.variableTokens`, `semanticVariableNames` | Recognize the reader's exact grammar without case folding, digit coercion, or new syntax. |
| Translation and field validation | `scenarioSymbols`, `translateSymbol`, `translateTargets`, `targetDomain`, `sdl.NormalizeNodeValue` | Retain finite domains and native node normalization. Unsupported addresses and embedded tokens produce bounded findings. Nil target domains mean unsupported; empty nonnil domains mean unsatisfiable. |
| Evidence shape | `analysis.admitOutput`, `contract/admission.Validator`, published evidence v2 schema | Retain closed shapes and full admission. The variable-field blocker above must be resolved through contract governance. |
| Evidence semantics | `contract/admission/constraint_model.go`, `satisfiability_model.go`, `satisfiability_witness.go` | Preserve scalar types, ordered unique symbols and clauses, domain membership, digest joins, outcome exclusivity, and witness phase checks. |
| Instantiation and replay | `sdl.InstantiateWithProfile`, `analysis.witnessPhaseOwner`, `ReplayContext`, `ReplayBytesContext` | Revalidate the native concrete witness. Recompute exact source, model, configuration, and snapshot commitments. A corrected translation can invalidate replay of defective old evidence; never rewrite it to pass. |
| Errors and observability | `base/fault`, `contract/diagnostic`, `translationDiagnostics`, CLI `call.analyze`, host `internal/base/logrecord` | Preserve classified errors, fixed messages, escaped addresses, diagnostic deduplication, and the 64-item cap. Do not log source scalars, domains, parameters, raw schema failures, or solver stderr. No new exception family or logger is needed. |
| Host and solver | `analysis.OpenSolver`, `solver_process.go`, `modelScript`, `smtName`, CLI `FindSolver` | Keep executable identity and permissions, descriptor-based execution, fixed argv, minimal child environment, bounded pipes, cancellation, and process collection. Source data travels through generated SMT-LIB on stdin, with inert symbol encoding. |
| Credentials and environment shapes | `contract/admission/sdl_environment.go`, `service_materialization.go`, `materialization_models.go`, published snapshot schemas | SDL tokens are not shell or environment expansion. Keep credential classification, environment binding, and concrete-phase placeholder refusal. No secret lookup or new environment binding is needed. |
| Authority and persistence | `internal/app/processing.Analyze`, caller import trust, admitted evidence output | Analysis grants no login, runtime authorization, provisioning, or disclosure authority. Keep evidence as caller-owned output; add no repository, store, network service, or new persistence path. |

Lower contract validators already have matching placeholder checks in
`contract/validation/located.go`, `contract/admission/service_materialization.go`,
and `contract/admission/materialization_models.go`.
They must not import the higher SDL layer to share this code.
Consolidating those correct lower-layer checks is outside this repair.
Keep placeholder refusal in concrete snapshots even after authoring discovery changes.

## Extensibility and non-goals

Keep the scalar text as the recognizer parameter and the selected translation
profile as the target-policy boundary. Another supported target can reuse token
discovery without changing the grammar or special-casing variable names.
Preserve `targetDomain` as the existing target dispatch; add no strategy framework.

The token repair changes no solver, source grammar, target, or environment interpolation.
It adds no private-name authorization, runtime execution, storage migration, or schema validation bypass.
Do not copy the regex into analysis, export a mutable matcher, add a second
recursive model walker to SDL, or change all identifier validators together.
Do not shrink the reader's grammar to match the defective evidence field.

## Verification boundaries and workflow

The existing analysis tests supply the patterns:
`satisfiability_boundaries_test.go`, `satisfiability_test.go`,
`solver_test.go`, and `solver_process_test.go`.
Use table-driven names: `n`, `1n`, quoted `123`, and a reader-admitted qualified name.
Use real source parsing and composition for qualified cases; do not forge a scenario handle or admit a dotted local declaration.

Each count control requires one domain clause and one target clause, with only
`1` allowed by the target when the declared domain is `[0, 1]`.
Each embedded description control requires unsupported-target at `/description`.
Include optional referenced variables, repeated and adjacent tokens, multiple
addresses, 64/65-character segments, malformed tokens, uppercase, and private namespace positions.
Retain an all-zero domain control to distinguish unsatisfiable from unsupported.
Exercise the native node-value path as well as occurrence discovery.

Public evidence admission is a separate required check after the contract blocker is resolved.
Supported cases must reach witness admission and replay with the pinned solver.
Unsupported cases can exercise full evidence admission without a solver in the direct analysis service.
The CLI still requires an admitted solver before it calls that service.

Never count tests skipped for absent `RAES_TEST_Z3` as solver verification.
Targeted mutation probes must detect dropped occurrences and lost embedded classification.
Full test, fuzz, mutation, and corpus lanes remain in CI.

`.ground-control.yaml` selects `go-cutover` for this checkout.
Use the issue's requirement UIDs; set `RAES_REQUIREMENT_UID` when the branch lacks one.
Before Go implementation, ADR-126 requires intended APIs, declarations, design
commitments, and any changed imports in `implementations/architecture.json`.
The proposed helper changes the authoring and `sdl` APIs; the analysis API and its
existing `sdl` dependency need no new public operation or direct authoring import.
`archcheck -design` must pass before those source changes.
Keep required traceability and changed-path policy checks.

The source review and a standard-library pattern probe confirmed the grammar/schema mismatch.
They do not constitute solver, Go architecture, or end-to-end validation.
The repository's pinned documentation skill and local style guide govern this explanation.

The explicit-path file-local repository policy check passed before and after the documentation edit.
The configured `docs-prose` session failed during locked dependency setup because package-host DNS resolution failed; no prose-check stage ran.
The Go architecture check could not build because the shared Go cache is read-only.
No product source, schema, architecture model, or test changed in this preflight.

## Contract resolution

The approved delivery corrects both published evidence revisions and their shared Python reference model.
Each name can match the legacy local-name pattern or the existing qualified identity grammar.
The outer 128-character limit remains unchanged.
The processor analysis design records the final contract and its checks.
Go's embedded corpus follows these normative schema changes through the existing generator.
