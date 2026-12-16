# Go research instruments design for issue 1800

[Issue #1800][issue] ports the repository research checks to Go.
The checks keep the research protocols, measures, verdicts, and claim limits.
RAES describes scenarios and checks the evidence about their results.
These instruments check that evidence and the repository facts that support it.

[README.md](../../README.md) and the [research guide](../public/research.md)
give the project purpose. This revision has no root `PURPOSE.md`.
The [acceptance proof][proof] sets the comparison and provenance requirements.
The inspected tree is commit `7d84639e2d`.
[ADR-124][architecture] governs package declarations and design checks.
The [repository split][split] assigns runtime-specific replay to the runtime owner.

## Package ownership

The tooling layer owns `implementations/tooling/go/cmd/researchcheck` and
`implementations/tooling/go/governance`. The command selects a check and writes
its report. `governance.CheckResearch(ctx, request)` returns the existing
`Report` and an error. `ResearchRequest` carries `Tool`, `Root`, `Mode`, and
`NotePath`. Only semantic coverage uses `NotePath`.

The caller supplies `ObserverPath` and `ObserverSHA256` for checks
that use the product observer. Formal replay also uses `SolverPath`,
`ManifestPath`, and `SolverSHA256`. Reject unknown tools and
modes. A check must finish before it can
return a success verdict. Cancellation returns an error.

Reuse these files under `implementations/tooling/go/governance/`:

| File | Reuse |
| --- | --- |
| `repository.go` | Open the caller's root and resolve evidence and fixture paths. Reuse its bounded read and path checks. Open with the existing `unix.O_NONBLOCK` flag and check the opened descriptor before reading. Refuse special files, including FIFOs. Apply the same file admission to explicit evidence paths. |
| `json.go`, `yaml.go`, `parsing.go` | Use `decodeJSON`, `yamlValue`, and `yamlDocument` with each reference's limits and duplicate-key rules. Preserve raw bytes for pins. |
| `check.go`, `errors.go`, `exceptions.go` | Use `Finding`, `Report`, classified read errors, and the reference exception machinery. Use the existing clock for exception expiry. |
| `publication_catalog.go` | Use `publicationCatalog` to resolve schema records. Keep historical schema paths and revisions exact. |
| `parsing.go`, `repo_python.go`, `repo_python_validity.go` | Use `pythonSyntax` and the existing import and syntax facts. Extend the same parser traversal for test definitions, assertion evidence, and package re-exports. |

Keep the instrument rules in their subject areas. Use `cmd/policycheck` as the
command pattern. Use the standard library for finite calculations, hashing, and
report encoding. Keep expected findings separate from the parser and validator.

The product module owns `implementations/go/cmd/researchobserve`.
Build it from the candidate revision for repository verification.
It calls SDL and processor owners and the existing contract admission owner.
It also calls the production authoring command adapter for the CLI observation.

The tooling module keeps its existing product dependency pin for shared primitives.
Both modules keep standalone builds with `GOWORK=off`.
Keep the command outside the published consumer executable list.

The two commands keep the module dependency graph and the product API small.
A Go import from the tooling module would need a prior product release.
The observation command gives the candidate's actual behavior in the same CI run.
CI builds the two commands from the same commit.
CI supplies the reviewed binaries from its trusted build step.

### Observation command contract

The caller selects an absolute executable path in a private build directory.
It verifies the exact executable against the independent build digest.
The candidate fixture tree has no access to write in that directory.

The command reads one bounded JSON request from standard input. It has exactly
`version` (integer `1`), `operation` (a table key), and `input` (an object).
The response repeats `version` and `operation`. It has exactly one `result`
object or one `refusal` object. Reject unknown or duplicate members, missing
required members, and trailing data in either envelope.

A checked input can be rejected as a normal observation. Return a refusal
with `code`, `message`, and `diagnostics` in that case. Use the existing owner
diagnostic records when available and an empty array otherwise. Malformed
requests and operational failures exit nonzero without a response. The
verifier treats those exits as check failures.

The verifier starts one observer process for each request.
Cap each JSON envelope at 64 MiB and 1024 nesting levels.
Keep the lower limits of each input and result profile.
The verifier bounds both output streams as it reads them.
It requires one response on stdout, empty stderr, and successful exit.

Give the process a deadline of 600 seconds or the caller's shorter deadline.
Keep the shorter deadlines for individual operations.
Cancellation or an output overflow stops and reaps the process.
Any timeout, truncated result, or invalid response fails the check.

| `operation` | `input` members | `result` members |
| --- | --- | --- |
| `catalog-facts` | Empty object | `fields` has ordered rows with `name`, `required`, `has_default`, `default`, `identity`, and `kind`. A row without a default has `has_default` false and `default` null. `mapping_sections` and `module_sections` list names. `phase_fields` maps each phase and field to required, optional, or forbidden. |
| `runtime-families` | Empty object | `runtime_families` has ordered records with `collection`, `identity`, and `children`. SDL lineage uses these facts to check the current subjects. |
| `runtime-reference-facts` | Empty object | `runtime_families` has ordered records with `collection`, `identity`, and `children`. `reference_edges` has `source`, `target`, `phase`, `owner`, and `failure`. `completion_domains` maps source paths to target lists. |
| `observe-reference-paths` | `paths` lists up to 512 unique model paths within the existing request byte limit. | `paths` maps every requested path to its native model traversal result. |
| `admit-sdl-example` | `entry` names the root input. `sources` maps each allowed relative path to its Base64 bytes. `kind` selects scenario, fragment, or template. | `document` holds the admitted SDL projection or decoded fragment. `authored_fields` lists the root keys before composition. `diagnostics` carries advisory records, in order. |
| `admit-experiment-example` | `entry` and `sources` carry the exact input and its allowed local files. | `document` holds the admitted experiment input. |
| `check-relation-catalog` | `document` is the checkout catalog's Base64 bytes. | Empty object after admission. |
| `check-claim-binding` | `document` is the binding's Base64 bytes. | Empty object after shape, strength, and exact packaged-revision checks. |
| `evaluate-completeness` | Empty object | `assessment_revision` identifies the packaged current assessment. `taxonomy` and `assessment` contain the packaged objects. `profiles` has ordered `profile_id`, `complete`, and `blocking_concerns` records. |
| `check-contract-fixture` | `contract_id`, `kind`, and `document` carry the fixture selector and Base64 bytes. | Empty object after sealing and validation. |
| `observe-portable-sdl` | `entry` and `sources` carry the fixed local source map. `kind` selects `parse` or `compile`. Optional `case_id` can select an exact historical migration pin. | `authored` and `semantic` contain the validated source projection. Compilation also returns `instantiated` and `compiled`. |
| `observe-coverage-contract` | `kind` selects a task, apparatus context, or backend profile. `document` contains the Base64 bytes. | `contract` or `profile-manifest` contains the admitted JSON. |
| `observe-formal-analysis` | `entry`, `kind`, and `sources` carry one fixed satisfiability or path control. `evidence` carries its archived JSON bytes. `solver_path` and `solver_sha256` come from the trusted caller. | `direct`, `replay`, and `cli` carry native evidence from the three production paths. `historical` preserves the admitted archived bytes. |
| `observe-formal-participant` | `obligation_id`, `positive_test_ref`, and `negative_test_ref` select one fixed reference pair. | `positive_outcome`, `negative_outcome`, and `claim_scope` report the executed bounded probes. Unknown references fail closed. |

Each operation requires its listed members. Source paths and contract selectors
use the reference's allowed shapes. The observer uses only the supplied source
map for SDL and experiment input files. Its other authorities are the packaged
schemas and model facts.

Reject remote imports or registry lookup in the source
map path.

Formal replay adds fixed observer operations for SDL parse and compile, direct
processor analysis, processor replay, production CLI replay, and local
participant probes. Define their private input and result records alongside
the corresponding replay rules before coding those operations. They use the
same envelope and refuse arbitrary paths, operations, and probe IDs.

Read field defaults from the native normalization layout and packaged schemas.
Expose that data through the internal authoring owner.
Use the phase model and phase contracts for membership.
Use the runtime collection descriptors for family and child identities.
Use the module mapping and editor target tables for maps and completion.
Exercise the existing model owners for facts that require admission or resolution.

Check defaults against native admission. Reject a mismatch with the packaged data.
Test a changed model default with the same catalog row and layout.

Check phase field states as required, optional, or forbidden.

Compare source, target, phase, owner, and failure terms in reference edge rows.
Keep the independent edge expectations from the reference registry.
Candidate prose and schema files cannot supply their own expected values.

The product command admits the checkout relation catalog with `Validator.Validate`
for `behavioral-relations-v1`. It checks each structured binding with
`Validator.CheckModelFragment` for `BehavioralClaimBindingModel`. It then uses
`Profiles.CheckBehavioralClaim` with the packaged `concept.Authority` and exact
catalog and profile revisions. The checkout catalog never supplies that join.
Test a checkout catalog that passes admission but differs from the packaged
revision used for a claim.

Load the packaged concept and profile owners with `contract/validation.New`.
The completeness check uses the packaged taxonomy and current assessment with
`profile.EvaluateCompleteness`. The repository checker verifies the surrounding
paths, contract fixture pins, prose, exclusions, and nonclaims.
It uses the embedded taxonomy and assessment that `Profiles.Documents` returns.
Their evidence paths, example paths, and nonclaims stay bound to the same build
that computed the outcomes.

The lineage and catalog checks both use `sdlrules.RuntimeFamilies` from
`internal/contract/sdlrules/runtime_inventory.go`. It supplies SDL metadata.
The example check uses the `sdl` facade and `contract/admission.LoadExperiment`.
It reads SDL templates with the SDL source owner in literal key mode.
It reads SDL fragments with structural keys.
It uses the native catalog operation to recognize section names.

The library checker validates template metadata and sends the body to the
matching native admission owner. It checks declared sections against the
authored fields, which excludes imported sections and model defaults.
Experiment template metadata uses strict YAML keys and forbids aliases and
merge keys. The observer admits its body through the experiment input loader.

Scientific completeness uses `contract/admission.SealFixture` and the existing
`CheckPortable` operation for the referenced contract. This preserves the
standalone checks for the witnesses. These operations need no live runtime.

Use source maps for SDL inputs. Pass the exact bounded bytes and paths that the
reader admitted. For a CLI operation that needs a file, stage those bytes in a
private temporary directory. Preserve the reference relative paths.
The adapter receives only fixed command names, arguments, and profiles.
Neither command trusts arguments, a solver path, or a program name from a record.

For the production CLI observation, keep the 120-second deadline.
Cap the leaf stdout at 512 KiB and stderr at 16 KiB while reading.
Require successful exit, empty stderr, and one admitted JSON object.
Start the observer offline in the staged directory with a cleared environment.
For the solver operation, set `RAES_Z3` to the approved absolute path.
Use a private `XDG_CACHE_HOME` for the fixed command adapter.

The scripted realization adapter supplies both the backend manifest and its
independent realization envelope to the native planner. It implements the
existing conformance processor interface for this fixed fixture pair.
The generic reference processor has no envelope input.

The observer calls the fixed leaf through `command/authoring.Commands`.
Use the leaf's own context and bounded streams.
Keep other replay limits specific to the reference operation.

Retained compile fingerprints include Python model strings. Use a fixed
formatting descriptor for the model classes exercised by these controls.
Record each descriptor's Python source digest. It supplies field order,
representation flags, container types, and enum spellings only.
Every rendered value comes from the admitted native model or compiled result.
Unknown model shapes fail closed.

Do not store expected result digests in
this adapter. Read parse defaults through the existing `sdl.ModelBytes` owner.

The native solver has a distinct package and solver profile identity.
Verify the archived configuration digest before projecting this declared
identity change. Preserve all remaining evidence fields. Re-admit the native
projection and compare direct, replay, and command evidence exactly.
Keep archived bytes and their original configuration identity unchanged.

For satisfiability, CI supplies Z3 from the existing reviewed tool lock.
Pass the approved absolute path to the product command.
Use `analysis.OpenSolver` for direct analysis and replay.
Use the same pinned solver through the production adapter.
Apply the original deadlines, size limits, exit status, and cancellation rules.
A missing or invalid tool fails the observation.

Native version 2 replay has a private 128 MiB memory filesystem at `/tmp`.
The command adapter uses it for bounded temporary inputs and its empty cache.
The evidence root, host tools, and source mounts remain read-only.
Version 1 replay retains its existing read-only temporary path.

The Ubuntu CI host loads the packaged `bwrap-userns-restrict` AppArmor profile.
It grants Bubblewrap the namespace setup capabilities and denies capabilities to its children.
The existing namespace smoke check must pass before collection.

### Native capture preparation

`researchcapture inputs FAMILY --output PATH` pins the family data, contracts,
examples, formal specifications, inert reference tests and package sources, and
supporting prose.
The caller can narrow this list with explicit `--input-root` options.
The data allowlist, regular-file rules, and aggregate limits apply before reads.

`researchcapture prepare FAMILY` uses an indexed template and the independently
pinned native instrument, observer, and solver. The trusted build supplies
pinned `go list -deps -json` streams for both native commands.
The capture owner reads the selected Go files, assembly files, and embedded
resources from those streams. It adds both module manifests and lock files.
It checks external source bytes against their locked Go module checksums.

Use the standard Go module ZIP checker and checksum implementation for cached
module archives. Preserve its 500 MiB archive ceiling. Compare each compiled
input with the corresponding authenticated archive entry. The smaller source
closure still uses the existing 128 MiB and 10,000-file limits.

It rejects local dependency replacements and incomplete command selections.
The streams and all outputs have fixed byte and file-count limits.

The owner runs the native instrument before it writes prepared inputs.
It emits a Go source state, source inventory, snapshot, analysis, and observation
run. The source state binds the exact project and dependency closure.

The snapshot profile is `go-research-observations/v1`. It records the collection
time, source state, pinned historical template, and actual native replay report.
The analysis profile is `go-research-analysis/v1`. It binds `@snapshot`, the
historical template, and the canonical native report digest.
These records do not copy Python runtime version labels into native evidence.

For Go capture replay, the instrument validates these closed records and the
pinned template. It reruns the original family check on that template and compares
the complete native report. The lifecycle owner validates observation-run and
source-inventory provenance. Candidate export then repeats source-bound replay.
Keep these candidates outside the active Python evidence index until cutover.
Use the existing GitHub Actions artifact destination for CI evidence.

## Instrument contracts

Invoke `researchcheck --tool NAME --repo-root ROOT` for one check.
Use each reference mode and output selector on the equivalent check.
Trusted observer, solver, and runtime inputs are separate command options.

Each check retains the reference discovery order, input limits, and error cases.
A result preserves its exit status and ordered findings.
Findings retain the rule ID, nullable path, and exact message.
Preserve the distinction between an empty JSON array and no JSON output.

Related-work and lineage JSON adds `waivable: true` in its command formatter.
The reference uses the default value for those findings.
Check both outputs against independent JSON fixtures.
Keep the existing governance finding type and output.

Keep text-only reference outputs on their normal path.
The comparison harness uses the structured evaluation result for text-only
references. It checks exit status and output channels for every command.

The command defaults to check mode. `report` is for semantic coverage and
`render-publication` is for related-work comparison. These modes return their
text and exit status through `Report`. Keep the semantic coverage note override
repository-relative. Report and render modes keep the reference's validation
order and never write files.

DSL evaluation, specification coverage, related work, lineage, and behavioral
claims emit a JSON array when JSON output is selected. Semantic coverage, SDL
catalog parity, and the example library emit JSON only when there are findings.
Keep text findings on the stream each reference uses.

Formal validation prints
its success line on stdout and its findings on stderr. Scientific completeness
prints findings on stdout. Preserve the reference exit codes and error prefixes.
Apply exceptions only in the reference checks and modes that use them.

| Check | Reference entry point | Required result |
| --- | --- | --- |
| DSL language evaluation | `tools/check_dsl_language_evaluation.py` | Check the protocol, execution snapshot, claim strata, completion observations, and recomputed measures. |
| Formal semantic validation | `tools/check_formal_semantic_validation.py` | Check all retained releases and supplements. Replay selected cases through their declared boundary. |
| Specification coverage | `tools/check_specification_coverage.py` | Check coverage units, source and artifact pins, baseline deviations, and recomputed analysis. |
| Semantic coverage | `tools/check_semantic_coverage.py` | Check row ownership, test and phase links, source imports, and evidence. Keep the read-only report and note override. |
| SDL catalog parity | `tools/check_sdl_catalog_parity.py` | Compare field, phase, runtime, and reference tables with independent model and schema facts. Check counts and prose links. |
| Related-work comparison | `tools/check_related_work_comparison.py` | Check the protocol, snapshot, baseline joins, measures, and generated publication block. Keep the read-only render mode. |
| Example library | `tools/check_example_library.py` | Check metadata, templates, patterns, links, validation steps, SDL advisories, and experiment input admission. |
| SDL lineage | `tools/check_sdl_lineage.py` | Check the ledger, source pins, family and field identities, and schema publication links. |
| Behavioral relation claims | `tools/check_behavioral_relation_claims.py` | Check the binding, relation, evidence, and revision joins before accepting a claim. |
| Scientific scenario completeness | `tools/check_scientific_scenario_completeness.py` | Check shape, taxonomy, fixtures, reported outcomes, exclusions, and nonclaims. |
| Partial description oracle | `implementations/python/research/partial_description.py` | Keep the finite oracle, bounds, typed values, lexical scope, conjunction, and reference failures. |
| Description lifecycle oracle | `implementations/python/research/description_lifecycle.py` | Keep version bounds, knowledge states, choice and promotion, capture demands, and bounded abstract schedules. |

Semantic coverage reads Python source and test references as inert data when the
pinned note names them. A Go executable does not import or run those files.

Both finite oracles stay private in `governance` test code.
An exhausted bound returns an error. Capture producers are injected test doubles.
Test preflight, selection, and retention. Preserve the distinction between an
absent value, a null value, and no supported choice.

## Evidence selection and replay

Check the whole release inventory and the retention records before replay.
Use the capture owner from #2084 for discovery, identity, source binding, and
selection in formal validation and specification coverage. The instruments own
their protocol, claim, and artifact validation. Issue #1798 owns the participant
crossing model exporter and mCRL2 machine check. Formal validation replays the
SDL, processor, and participant cases its own protocol names.

Check historical records against their pinned bytes and archival rules.
Preserve the reference joins, including historical source identities and revisions.

Routine replay uses the latest recorded cases with the current evaluator.
The age of a package digest alone does not invalidate this use.
A replay result does not make the retained observation current.
Current Go evidence needs a fresh run and the capture owner's live source binding.
This binding includes repository, commit, and paths.

Record the actual verifier and observer build identities, module dependencies,
CLI implementation, and any solver or runtime replay identity.
A missing binding or stale pin fails. A new source digest cannot renew an observation.

Native formal replay uses SDL admission, instantiation, and processor compilation.
Preserve parse, compile stability, and compile distinction results and digests.
Accept a historical migration only for the reference case, path, and byte digest.

The product command supplies the native parse, diagnostic, and compile facts.
A private verifier projection retains the historical result encoding.
Preserve the reference diagnostic kind, masked repository path, and JSON shape.

Preserve the reference's omission of empty compile members.
Use its compact sorted UTF-8 encoding for legacy result digests.
Compare exact historical digests for accepted and rejected parse cases and both
compile modes. Use the existing contract digest for production evidence.

Use processor analysis and replay plus the native CLI path for production evidence.
Compare the stored, direct, and CLI results. Keep their source and configuration joins.
Check retained archival evidence with its own closed shape.

Participant replay checks each positive and negative obligation independently.
Map retained Python test references to fixed native case identifiers.
The historical files keep their original names and bytes.
Run language, processor, and contract cases in `rae`.

The shared-state positive reference validates a constructed snapshot and its schema.
It checks joint-action and time-context values. It makes no live publication claim.
The negative reference refuses unordered conflicting writes.
Replay both through the existing contract admission owner.

The realization-honesty references use a scripted harness.
Replay both probe kinds with the native realization and report owners.
Keep the hermetic basis, envelope and probe-set digest checks, and claim carrier checks.
The negative reference checks hermetic rejection and native-basis acceptance with that scripted harness.
The selected basis does not establish a live deployment observation.
Keep the same native-conformance flags and the same finite claim boundary.

The private observer owns these fixed reference adapters before extraction.
Identify its runtime-specific harness files for #1894 when the extraction inventory freezes.
Issue #1894 moves completed producers. It is not a publication prerequisite for this port.

The trusted build supplies the observer executable digest independently of checked fixtures.
Each response binds a fixed obligation ID and polarity to the native assertions it executes.
Unknown, missing, duplicate, or mismatched case IDs fail replay.
No external runtime bundle is needed for these scripted reference cases.

The verifier reads evidence. The capture owner records and publishes it.
Use the [approved capture process][captures] for any saved Go observation.
Preserve published bytes, retention records, and numbered publication receipts.
Only the approved integration process allocates a new numbered receipt.
Python tools and their existing gates stay in force until #1804.

## Data flow and security

```mermaid
flowchart LR
    Candidate[Candidate repository and explicit inputs] --> Reader[Bounded rooted readers]
    Pins[Published history and capture records] --> Evidence[Pin and binding checks]
    Reader --> Evidence
    Reader --> Rules[Instrument rules]
    Evidence -->|Verified record and case IDs| Rules
    Rules -->|Fixed operation and admitted bytes| Native[Native observation command]
    Native -->|Fresh observations| Rules
    Host[Trusted integration caller] -->|Build identity and locked solver| Native
    Harness[Scripted reference harness] -->|Fixed probe outcomes| Native
    Rules --> Report[Ordered findings and verdict]
    Native -->|Deliberate fresh run| Capture[Approved capture process]
```

The caller selects the repository root and the trusted tool and integration inputs.
The checked files supply data. They grant no authority to open unrelated files
or run recorded commands. The native owners supply execution results.
The observer executable carries no trust before its independent build digest matches.

The capture process supplies and checks the provenance of saved observations.

| Threat | Control | Verification |
| --- | --- | --- |
| Read outside the repository | Resolve and open through the governed root. Check regular files and bound explicit inputs at admission. | Parent paths, escaping links, special files, and file replacement |
| Exhaust memory or work | Keep each reference byte, depth, member, integer, alias, and replay limit. Enforce the finite oracle budget. | Exact limits and the first rejected value |
| Execute repository content | Parse source and commands as data. Use fixed native operations and arguments. | Unknown case IDs, option injection, arbitrary paths, and runtime input substitution |
| Replace pinned evidence | Check the bytes read and all document and artifact joins. Keep historical and current modes distinct. | Changed pinned bytes, missing retention records, and stale or unbound evidence |
| Expand a scientific claim | Recompute measures and outcomes. Keep protocol exclusions and unsupported or withheld results. | Changed denominators, missing controls, and claims outside the protocol |

Residual risks include a wrong compatibility projection or a missing test case.
Independent reference outcomes and deliberate negative cases cover these risks.

## Acceptance checks

Compare all ten checks and both finite oracles with the unchanged Python reference.
Use the same accepted inputs and deliberately rejected inputs.
Match verdicts, findings, measures, and claim limits.
Keep the reference output separate from the Go candidate.
A comparison fails if a configured check or mapped reference case is missing.

The implementation inventory maps reference case IDs to Go tests, inputs, and
independent expected results. Include the instrument test modules and callers
in the numbered issue regressions. Use test discovery and source references
to include indirect and parameterized cases.
Include bounds, error order, modes, paths, pin tampering, and replay failures.
Exercise the oracle with the finite universes and typed counterexamples from
`test_issue_1201_partial_description.py`.

The first inventory includes the direct instrument test modules.
It includes the coverage unit and formal review modules.
Use these numbered files as starting points for indirect reference cases:

| Area | Python test files under `implementations/python/tests/` |
| --- | --- |
| Formal release and replay | `test_issue_1241_materialization_evidence.py`, `test_issue_1885_explicitness_work.py`, `test_issue_307_dsl_120_participant_episode_policy.py`, `test_issue_309_episode_runtime_binding.py` |
| Specification coverage and pinned records | `test_issue_989_versioned_evidence.py`, `test_research_capture.py` |
| Catalog and example library | `test_issue_378_scenario_templates.py`, `test_issue_380_experiment_templates.py`, `test_issue_381_example_catalog_metadata.py` |
| Semantic coverage | `test_issue_219_participant_semantic_coverage.py` |
| Cross-instrument limits and regressions | `test_issue_1678_sweep_t.py` |
| Partial descriptions | `test_issue_1201_partial_description.py`, `test_issue_1201_description_lifecycle.py`, `test_sem_234_mixed_composition.py` |

CI runs the full comparison and required coverage, mutation, and regression gates.
Mutations include removed checks, inverted outcomes, and skipped evidence joins.
Use targeted checks locally. Confirm that the Go command works without Python.
Compare the published research and Python paths with their base bytes.

## Implementation order and pending interfaces

Keep all ten checks and both oracles in #1800. Use the following order within
the issue branch. Issue #1800 is ready for its full comparison when the native
capture and runtime dependencies are available.

| Work that can start | Boundary |
| --- | --- |
| DSL language evaluation, semantic coverage, and related-work comparison | Use the rooted reader and each specific reference gate. DSL evaluation uses its own manifest. Related work uses its fixed bundle paths. Semantic coverage reads the cited Python tests as source text. |
| SDL catalog parity, example library, SDL lineage, behavioral relation claims, and scientific completeness | Use the candidate's Go observer and the named SDL and contract owners. Their references use repository facts, fixture admission, and recorded claims. They require neither live runtime probes nor discovery of formal or specification captures. |
| Both finite oracles | Keep the reference operations and counterexamples in Go test code. Supply synthetic producers only to the lifecycle oracle. |
| Specification coverage and formal validation rules for one supplied bundle | Implement protocol checks, pinned artifact joins, archive shapes, measure recomputation, and portable replay against explicit fixtures. Exercise these rules through targeted tests. The release selector and provenance checks stay with the capture owner. |

Complete the eight independent commands through their normal evaluation and
report paths. A partially implemented check must fail if called. The full
comparison requires all ten checks and both oracles. Keep the existing Python
gates and the same acceptance proof for the complete issue.

## Capture owner and replay handoff

The tooling module owns `internal/researchcapture`.
Move the existing capture implementation and its tests there without changing its rules.

Its `Run` function keeps the existing command behavior.
`cmd/researchcapture` remains the thin executable entry point.
The shared owner must compile on qualified tooling hosts.
Candidate directory publication keeps the Linux no-overwrite primitive and refuses other platforms.

Its `Inspect` function returns the admitted records and selected recorded release.
`Inventory` holds `Records` and `Selected`. Each `Record` holds `Path`, `SHA256`, and `Revision`.

Governance uses this owner for discovery, pins, retention, and recorded selection.
It does not copy those rules or maintain another index.
`RecordedSourceValid` checks the historical source identity shape for both instruments.
It grants no claim that recorded sources are current.

The normal research entry point validates every release before replaying the selected record.
Historical records keep archive validation. The selected record uses native replay.

`ResearchRequest.ManifestPath` selects one admitted bundle only in capture replay mode.
That mode emits the existing versioned cases and findings report.
The capture owner admits the whole inventory before it starts this mode.
A single-bundle report alone is not a normal repository check or a publication receipt.

Keep the version 1 capture request for instruments without external tools.
Version 2 adds the closed `tools` object for the native observer and optional solver.
Each tool record has exactly `path` and `sha256`.

The caller supplies executable paths and independent expected digests through explicit capture options.
The capture owner copies verified regular executable bytes into private staging.
It mounts them read-only at fixed `/tools/observer` and `/tools/solver` paths.
Candidate records cannot select these tools or their pins.

The caller can also supply `--replay-inputs` and its independent SHA-256.
This closed version 1 input inventory lists repository-relative `path` and `sha256` records.
The capture owner stages only those exact regular-file bytes under the bounded bundle root.
Allow only `contracts`, `specs`, `examples`, `docs`, and inert Python reference paths under `implementations`.
Reject links, parent traversal, secret paths, duplicate names, and conflicting pins.

Keep all existing isolation, environment, process cleanup, and resource limits.
The native observer receives solver access only through this explicit trusted handoff.

The research command reads one bounded capture request from standard input when invoked without arguments.
It validates the version, family, mode, manifest path, source-root map, and tool records before replay.
Requests with arguments keep the existing command flags and output rules.
Malformed requests, absent required tools, invalid responses, and execution failures fail the check.

The CI launcher, tool bootstrap, and capture control binary come from `github.workflow_sha`.
They use a separate workflow checkout. Record that revision beside the candidate revision.

The candidate checkout starts at the triggering revision and admits only its exact history.
The local check disables Git replacement objects and checkout hooks, as the proof job does.
The selected checkout supplies research source and evidence inputs.
Candidate-built observers and checkers execute inside the replay sandbox.

CI builds verifier and observer from the same immutable candidate revision.
It passes their separately calculated executable digests through the trusted job outputs.
The existing capture owner binds saved results to those builds and their source inventories.
Historical observations keep their original bytes and identities.
Go candidates stay outside the active Python evidence index until #1804.

[architecture]: adrs/adr-124-go-architecture-model.md
[captures]: ../develop/research-captures.md
[split]: issue-1891-runtime-repository-boundary.md
[issue]: https://github.com/OpenRAE/rae/issues/1800
[proof]: https://github.com/OpenRAE/rae/issues/1800#issuecomment-7556430610

<!-- go-api implementations/tooling/go/cmd/researchcheck dd92019f9ac35814436893305a3163d7a7ce002936e9c6037a734e820cc1c2fa -->

<!-- go-api implementations/go/cmd/researchobserve dd92019f9ac35814436893305a3163d7a7ce002936e9c6037a734e820cc1c2fa -->

<!-- go-api implementations/tooling/go/internal/researchcapture 41df8815dd27587ca55a7411be98cf4c78125740439c36344358cc48555e7d18 -->

## Review corrections

The authoring owner exposes `Parser.ResearchModelPath(path string) bool`.
It traverses the native construction schemas and model-name projections.
It checks field aliases, union members, map values, sequence elements, and terminal keys.
A field absent from its native construction schema fails traversal.
The observer applies this operation to every source path in the checked catalog.
The reference registry supplies expected edges only; it grants no model membership.

Compare decoded evidence with the existing Python-compatible publication equality.
Preserve arbitrary-size integers and exact binary floating-point comparisons.

Count aggregation retains integer observations and sums before floating-point promotion.
Stored aggregate comparisons preserve one-unit differences above `2^53`.


## Crossing capture source identity extension

The [#1798 design](issue-1798-go-crossing-design.md) adds the crossing capture family.
The internal capture owner exposes `SourceDigest(name string, data []byte) (string, error)`.
It reuses the existing source digest rule, including the marked release version exception.
The mapper uses this helper so a version bump cannot rewrite the recorded model subject.
The helper reads no file. It adds no product API.
