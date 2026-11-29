# SDL language and authoring preflight

Issue #1786 is the contract for this requirement-free change.
Keep one authoring flow in `rae` and use the existing Go owners for each phase.
Inspection baseline is `78762423bae33a15310beb240310175793484571`.
Go package paths below are relative to `implementations/go/`.
Python paths are relative to `implementations/python/packages/`.

## Ownership and shared flow

The `app` layer in the [Go model](../../implementations/architecture.json) is the owner for shared request handling, phase sequencing, failure classification and result projection.
It is declared but has no packages at this baseline.
SDL syntax, navigation and reference eligibility belong in the SDL layer.
Keep contract admission and processor behavior in their current owners.
The [runtime split](issue-1891-runtime-repository-boundary.md) forbids a dependency from these services to runtime, including through conformance or tests.
The broad pre-split layer permissions do not grant that dependency.

[ADR-123](adrs/adr-123-go-engineering-standards.md) governs contract-based development.
Admit outside input at its owning boundary and pass checked handles between phases.
Keep result projections separate from schema-derived carriers and preserve their existing field contracts.

CLI and MCP adapters under #1797 bind inputs, handle transport errors and render application results.
They share the parse-to-plan flow with the parity runners.
An operation chooses its terminal phase and its existing source and migration policy.
Structural parse stops before semantic admission. Editor operations can work with partial source.

For `semantic compile`, reuse the compiler's authored entry point.
For MCP compilation, preserve the explicit instantiation phase and its provenance. Pass the admitted instance to `processor.CompileInstantiated`.
A produced model or plan with error diagnostics is distinct from a refusal that yields no model or plan.

| Concern | Current Go owner |
| --- | --- |
| Ordered YAML, source ranges, duplicate keys, migration and parser work limits | `internal/sdl/source` and `internal/sdl/authoring`. Use native decode and migration instead of formatting and reparsing to select a policy. |
| Source context, loaded documents, admission, instantiation and document identity | `sdl` and `internal/sdl/authoring`. Use their sealed handles, copied projections and source snapshots. |
| Declaration purposes, ambiguity and runtime collection identities | `internal/sdl/authoring` declaration and semantic reference rules, plus `internal/contract/sdlrules`. |
| Published schema, generated carriers, presence, defaults and predicates | `contract/binding`, `contract/validation`, `contract/admission`, `contract/concept` and `internal/contract/corpus`. Use the schemas under `contracts/schemas/`. |
| Intended-use taxonomy, assessments and completeness | `contract/profile` owns the packaged source, current assessment revision and `EvaluateCompleteness`. The MCP summary reports RAES delivery capability. Individual scenario, backend and run claims require separate evidence. |
| Experiment specification | `contract/admission.ParseExperiment` owns the bounded YAML profile and optional exact task match. Authoring owns the review summary, scaffold and example selection. |
| Compilation, dry-run planning and capability declarations | `processor.Compile`, `processor.CompileInstantiated`, `processor/planning.PlanWithManifest`, `processor.Manifest` and `backend/stub.Manifest` are present. Use the existing result and manifest types. |
| Diagnostics, errors and logging | `contract/diagnostic`, `base/fault` and `internal/base/logrecord` under ADR-116. |
| Pointers, addresses, value bounds and identities | `internal/base/jsonpointer`, `base/address`, `internal/base/value`, `base/canonjson` and `base/digest`. |

The public `sdl` facade exists. The [planned language API](../../implementations/architecture-api/planned/rae/sdl/language.go.txt) declares edits, completions, diagnostics and format.
It lacks navigation and a structural-only diagnostics selector. Keep MCP-specific operations internal unless a consumer commitment requires an API change.
Reuse one SDL behavior behind the public facade and the MCP service.
Public signatures use types that downstream Go callers can import.

The existing `command/authoring.Commands` declaration belongs to #1797 and #1825. The combined executable uses its injected streams and returned statuses.

Use `stub.ManifestWithVersion(stub.DefaultOptions(), release)` as the reference default, through the application owner.
The existing `raes processor plan` also accepts an explicit manifest. It uses the same default and has a different result contract from MCP.
Pass the admitted target manifest to planning as a value. A future target can supply that value without changing stage sequencing.

Keep optional scenario-aware component selection with `processor.ScenarioComponentOptions` or `processor.CompiledComponentOptions`.
The default dry run uses fixed stub options.
Do not use zero-value stub options or a corpus fixture as the production default.
Where outputs expose versions, use the owning manifest APIs and release inputs. Verify the fallback against the recorded identity.

Portable semantic commands need the registered contract set, root shape and validation strength from the pure owner.
The planned `conformance` package under #1796 is absent here.
Existing `contract/validation` and `contract/admission` provide native primitives. Schema inventory membership alone cannot select a CLI phase or grant context.
Keep the registered object and event-stream array roots and the context-required verdicts.

The design check must settle the ownership seam with #1796 before coding the portable path.
Full parity requires that path. A schema-only fallback or blanket unsupported result would conceal the gap.

## Security and host boundaries

| Layer | Gate and required control |
| --- | --- |
| CLI and MCP transport | Bind declared names, types, enums and defaults at the boundary. Keep exit and stream ownership in the CLI. Preserve the MCP stdio boundary's argument names and expected types without rejected values or nested error locations. Transport failure and a tool's domain refusal have distinct envelopes. |
| Bounded input and option shapes | Check the controlling byte budget before decode. Count the inputs each operation combines. Reuse `sdl.ParseOptions.Validate`, `Limits.Validate` and the decoder's revision, scalar, depth, node, alias and import budgets. Keep zero limits invalid. Bound opened input streams and check cancellation where owners accept it. |
| Source, JSON and experiment decoding | Use native SDL decode, `base/ingress` for strict portable JSON, and `admission.ParseExperiment` for experiment YAML. Keep the reference profiles for root type, UTF-8, duplicate keys, aliases and numbers. Reject malformed input before phase admission. |
| Schema, model and trusted context | Use generated `binding.Field` presence and null semantics, published schemas, constructor defaults and owner predicates. Keep structural checks, semantic admission and context-dependent admission distinct. Request data cannot grant trusted context. |
| References and authored authority | Use typed declaration purposes, qualified addresses, namespace and ambiguity checks. Target eligibility grants no participant authority or visibility. Inspect allowlisted sections and fields. Avoid reflection over internal model state. |
| Filesystem, configuration and import trust | Reuse `sdl.SourceContext`, `module.DecodePolicy`, `module.LoadLockfile` and the existing trust checks. Use either a source map or an explicit filesystem. A source map has no host fallback. Keep root overrides and original import locations. Host-file access needs a contained filesystem such as `os.OpenRoot` and bounded reads of regular files. Path checks and `os.DirFS` alone cannot enforce symlink containment. Avoid blocking on special files. |
| Network and authentication | MCP content and `raes semantic` grant no registry or host import access. Editor path mode allows local imports only. Keep lock and unsigned-local-source checks active in that mode. `SourceContext.Trust` can take a registry, so editor composition must avoid granting that capability. CLI processor planning keeps its separately authorized file and module policy. Runtime authentication, principals and tenants stay with their owners. |
| Environment, secrets and OS exposure | Reuse `contract/admission/sdl_environment.go` for environment-name and literal versus `value_from` rules. Reuse `sdl_secrets.go` and SDL semantic checks for logical selectors and their evidence. Keep reference and URI checks in `internal/base/secretref` and `internal/base/urisafety`. Treat bindings as inert data. The service needs no host credential lookup, process environment resolution, child process, script execution or secret in argv. |
| Faults, diagnostic envelopes and logs | Classify typed faults once by phase with standard error traversal. Map them to the existing surface result. Keep raw OS, parser, compiler and planner causes out of envelopes and logs. Use `log/slog` with constant messages and known safe attributes through `logrecord`. Log unexpected failures once at the outer boundary. Use stderr for MCP logs and stdout for the protocol. |
| Persistence and publication | Keep editor edits in the root buffer and return owned copies. Module registry owners retain verified source copies, lock and cache persistence and recovery. Authoring grants no cache write, workspace write, autosave, publication or execution authority. |

Screens and wire results may show authored identifiers where their diagnostic contract permits it.
Semantic refusals and operational logs use value-free messages.
Keep the fixed MCP unexpected-error response. Avoid returning a panic or a foreign error as invalid input or empty success.
Reuse diagnostic codes as data. Fault codes have their own syntax and must not be derived from diagnostic messages.

For processor plan output, preserve credential-safe account projection through `admission.ValueFreeAccountPlacement`, as the parity runner does.

## Compatibility traps

- Keep the ordering of checks and diagnostics. Semantic exit statuses are success `0`, invalid `1`, usage `2`, unsupported `3`, operational `4` and internal `70`.
  Unknown contract selectors fail before reading input. For a known selector, bounded reading precedes operation dispatch.
  SDL conformance is unsupported. Portable conformance runs the pure registered check.
  Preserve validation strength, provenance, advisories and absent, null and empty fields.
- MCP source and language operations use 64 KiB limits with operation-specific input accounting.
  Keep the 8 MiB semantic input limits and the 20-level inspection projection limit.
  Preserve the 20-diagnostic cap for semantic parse failures.
  The existing processor plan adapter has a separate 1 MiB manifest limit and a v2 realization-envelope refusal.
- Parameter and edit inputs historically use Python's JSON decoding. Portable JSON uses strict ingress.
  Keep operation-specific root, duplicate-member, number, recursion and failure order.
  The edit tool decodes its value before the language service checks the source limit.
  Resolve any incompatibility at the owning ingress seam with reference cases. Avoid both a universal decoder policy and duplicate generic parsers.
- Experiment YAML uses its own 64 KiB, single-document profile.
  It rejects aliases, duplicate keys, non-string keys and non-finite values.
  Reuse native admission and preserve the observable details of invalid-date recovery (#1563) and the 32-detail cap.
  Native admission currently returns coarse fault codes for some of these failures. Extend diagnostic detail at its owner if needed for the tool result.
  An optional admitted task can be matched without discovering or fetching a task.
- Completion and navigation need entries from incomplete documents. Keep top-level names and valid declaration fragments available.
  The admitted `Document.ReferenceBindings` view is insufficient for this use.
  Reuse the declaration owner for partial indexes. Preserve endpoint conjunctions, operating scope, ambiguous-name refusals and imported provenance.
  Preserve the source owner's line and Unicode column convention.
- Editor pointers treat both empty text and `/` as the root. The general JSON Pointer helper treats `/` as an empty member.
  Reuse token helpers and retain the editor's root rules, canonical array indices and fixed refusals.
  An edit can return changed content with diagnostics. Imported bytes and caller buffers stay outside the edit.
- Keep canonical semantic bytes, formatted YAML and sorted Python-compatible JSON distinct.
  Preserve formatter migration, field order and literal map keys.
  Section validation checks duplicates before merging. It sets the synthetic name after merging context and installs the chosen section.
  Empty context selects structural validation. Scaffold substitution is literal.
- The four inspection extractors cited in #1786 project selected edges for display.
  Reuse typed owner facts and simple field descriptors where they preserve edge selection and order.
  Keep this display independent of the full semantic reference graph. Avoid generic traversal or a second graph model.

## Resources and extension seams

Select guidance, reference documents, examples and templates from a read-only `fs.FS` using fixed IDs and allowlists.
Preserve the authority of `specs/agent-guidance/` and `examples/library/`.
The Python tools also read specific files under `docs/explain/sdl/`, `examples/scenarios/` and `examples/experiments/`.
Library membership does not grant MCP access. Preserve audience and section filters, example IDs and each missing-resource result.

Use the existing packaged-corpus pattern for shipped assets.
The source checks are `tools/check_agent_guidance.py` and `tools/check_example_library.py`.
Test the installed artifact with no checkout or working-directory dependency.

The extension seams are the existing source context, requested phase and migration policy, an explicit target manifest and a read-only resource filesystem.
When a runtime inventory family grows, extend eligibility in its SDL owner so the validator and editor see the same rules.
Keep immutable shared assets and validators separate from request-local input, budget and diagnostic state.
Avoid a service locator, plugin registry, generic workflow engine or global mutable session.

## Architecture and parity gates

The [architecture decision](adrs/adr-124-go-architecture-model.md) requires the proposed package and import graph, external entries, exact typed API and design commitments before code.
Use `implementations/architecture.json`, its `implementations/architecture-api/` declarations and [the generated architecture view](../develop/go-architecture.md).
The model does not currently allow the parity layer to import `app`. Declare that dependency if the harness calls the shared services.
Run `archcheck -design` on the proposed model. A clean baseline only establishes that the current model passes.

Use the requirement-free route under `.ground-control.yaml` and `.gc/plan-rules.md`.
Keep accepted ADR pins and the existing merge-queue gates.

Use `tools/parity_corpus.py`, `tools/parity_surfaces.py` and `internal/parity` with its runner and coverage inventories.
The current harness handles SDL `compile`, `normalize`, `resolve` and `transform`, plus the MCP `experiment_validate` projection.
The semantic runner short-circuits portable contracts, uses a separate workflow and parses again for compile.
Keep its case keys and move in-scope behavior behind the app owner.

The live Python registry determines MCP coverage. Confirm all eight semantic commands across supported and refused selectors.
Keep parity adapters limited to input binding and comparison.
The comparator can omit human text and project embedded JSON or YAML. Native tests still need to verify refusals, leakage, limits, recovery and prose behavior where it matters.
Do not change expected outputs or comparison rules to make the port pass.

Use the Python language, MCP and semantic CLI tests and their issue-named regressions as the behavioral inventory.
Include #1339 editor import and eligibility cases, #1543 argument privacy, #1563 date recovery, #1678 failure boundaries and applicable #1710 pointer and JSON cases.
Each in-scope defect, security check, limit and recovery path needs a native Go test.
Follow ADR-123 regression naming and its merge-base failure rule where applicable.

Use the locked tools, `implementations/.golangci.yml`, `implementations/.gremlins.yaml` and `.github/workflows/canonical-verification.yml`.
Keep local checks targeted. CI owns full standards, corpus, coverage, race, regression, fuzz and mutation suites.

## Non-goals

This preflight records guidance. The issue implementation stays in Go and preserves the Python release, published schemas, SDL behavior and the #1804 cutover.
Runtime execution, live conformance, new authentication, transport registration and cross-repository extraction have separate owners.

Use existing parser, compiler, planner, manifest and contract services. Avoid substitute implementations or calls to Python.
The public composition boundary remains the declared authoring commands and consumer APIs. No service store or new transport is required.
