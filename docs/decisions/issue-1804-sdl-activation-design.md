# SDL source and verification after extraction

This design covers delivery 2 of #1804.

Delivery 2 has two pull requests into `go-cutover`.
The first adds the Go installer, license evaluation and Go traceability while Python stays active.
The second pins the protected jobs to the merged result and removes Python.

The [source index](issue-1804-sdl-activation-index.md) identifies the inputs at `7dbfca0e7b2a90152bf8ed059f4381070d4ec4a2`.
The [migration procedure](../migration/go-cutover.md) separates activation from publication.
This design gives no publication authority.

## Product boundary

The SDL owns the language, processor, contract admission, public modules, portable conformance and `raes-mcp`.
Any conformant runtime can use the public interfaces.
The SDL has no execution client, runtime installation or runtime service.
The module path stays `github.com/OpenRAE/rae/implementations/go`.
The GitHub repository identity is `OpenRAE/sdl`.
A repository rename cannot change an import path.

```mermaid
flowchart LR
  Consumer[External consumer] --> API[SDL public packages]
  Other[External runtime] --> API
  Client[MCP client] --> Server[raes-mcp]
  Server --> Adapter[MCP adapter]
  Adapter --> API
  API --> Language[Language and processor]
  Language --> Contract[Contract admission and bindings]
  Contract --> Data[(Schemas and embedded corpus)]
  Checks[Go verification tools] --> Model[(Architecture and policy)]
  Checks --> Reader[researchobserve]
  Reader --> API
```

The [original inventory](issue-1891-runtime-extraction-inventory.json) uses the longest matching path prefix.
Its five planned Go areas predate the completed implementation.
The [completed selection](issue-1896-sdl-only-builds.md) uses the model, executable names and mixed inputs.
The original record stays immutable.
A current inventory supplements it with the final source tree, dispositions and transfer evidence.
The extraction joins SDL `67d84de8d1` to runtime `1aee4a442f` through `release/sdl-source.json`.

| Path below `implementations/go/` | Ownership and dependency |
| --- | --- |
| `runtime/**` | Execution, live conformance, resources, stores, control, HTTP, release and commands leave together. Path takes precedence over adapter and base layers. |
| `internal/runtime/{delivery,crossingobserve}` | Runtime only. The proof build and model job currently use the observer. |
| `internal/testdata/consoleworker`, `cmd/raes` | The worker and combined executable import runtime packages. Their tests leave with them. |
| `internal/parity` | Temporary comparison outside the release module. Ten files import execution packages or identify the worker. |
| `internal/{app,adapter,conformance}` | Authoring, MCP and portable checks stay. No execution implementation moves into them. |
| `contract/runtime`, `internal/contract/runtimestate`, `backend`, `conformance` | Data, validation, interfaces, inert stubs and portable tests stay. |
| `testdata/consumer` | Independent module fixture outside the source archive. Its clean installation proves import resolution. |
| `go.mod`, `go.sum` | Exact reviewed SDL pair from `implementations/tooling/release/sdl/`. No workspace or local override in released metadata. |

The four removal roots contain 715 tracked files, including nine Python generators.
Nine runtime paths differ from the extraction baseline.
They are `command/command.go`, `conformance/target_test.go`, `control/inject_delivery_runtime_test.go` and `httpapi/openapi.json`.
The other five are in `experiment/`.
They are `assignment_test.go`, `experiment_terms.go`, `fixtures_test.go`, `record_authority_boundaries_test.go` and `record_validation.go`.
A difference needs transfer evidence or an approved disposition before removal.

The nine files were compared with the `dev` branch of `OpenRAE/runtime`.
The maintainer approves these dispositions with the merge of the activation change.

| Files | Difference from the runtime repository | Disposition |
| --- | --- | --- |
| `experiment/{experiment_terms,record_validation}.go`, `experiment/record_authority_boundaries_test.go` | Module paths only | Transferred |
| `command/command.go`, `httpapi/openapi.json` | The runtime displays the name `OpenRAE` where the SDL copy displayed `RAES`. | The runtime copy stays. |
| `conformance/target_test.go`, `control/inject_delivery_runtime_test.go`, `experiment/{assignment,fixtures}_test.go` | Test code only | The runtime tests stay. |

The product import search found no direct runtime import in the retained SDL packages.
The migration readers are `cli_description.go`, `console_binary.go`, `console_worker.go`, `participant_http.go` and `store_operations.go`.
They also include the five `http_*_test.go` files that import runtime packages.
Their dependencies include command, control, HTTP, profile, provider and store.
The test graph, build graph and source archive each need a separate check.

The admission, contract, MCP and analysis tests use 31 local copies.
Their sources include materialization vectors, delivery records, the MCP registry and analysis cases.
The verifier compares each copy with its digest and the original Git blob.
Thirty originals use `94bda4061f`. The registry uses `d4b83ba858`.
A missing object is a refusal.

The processor reads three tool profiles through `processor/testdata/tool-support-reference.json`.
Local test data must preserve their relative imports.
The formal observer also reads reference pins.

## Completed contract operations

The comparison before removal found reference operations and contract rules without a Go owner.
Each operation in this table now has a Go owner and recorded Python verdicts.
The table names the operations in `contract/concept` and `contract/admission`.

| Requirement | Operations | Verdict test |
| --- | --- | --- |
| SEM-217 | `AlignmentEffects`, `RequiredBindingEffects` | `TestAdoptedFamilyAnnotatesAndAligns` |
| SEM-218 | `ComposeRealizationConstraints`, `RealizationConstraintRefines` | `TestConstraintCompositionMatchesIndependentPython` |
| SEM-218 | `ParseRealizationDescription`, `AssessRealizationDescription`, `PromoteDescription`, `ProjectDescription`, `CheckDescriptionEvidence` | `TestDescriptionPromotionMatchesIndependentPython` |
| SCE-003 | `ResolveDifficulty` | `TestDifficultyResolutionMatchIndependentPython` |
| GOV-918 | `ProjectSemanticConcepts` and its fact adapters | `TestSemanticProjectionMatchesIndependentPython` |
| SEM-224 | `ContractPlane`, `SDLSectionPlane`, `RuntimeFamilyPlane`, `SinglePrimaryPlane`, `ScenarioObservabilityRefs` | `TestEachCarrierHasOnePrimaryPlane`, `TestScenarioObservabilityRefsMatchIndependentPython` |
| Contract admission | The nested model rules in `embedded_models.go` | `TestModelRulesMatchIndependentPython` |

A semantic projection accepts only facts from its fixed owner adapters.
It runs each adapter again with the evidence boundary of its frame.
A fact from another boundary is refused.
The host supplies the evidence authority, and its error detail does not leave the call.
A participant perspective is refused, because the exposure-policy service owns that view.

A description promotion returns new constraints and leaves its inputs unchanged.
These operations grant no execution authority.
`contract/runtime.CheckSnapshotResults` keeps the replay of outcome history.

### Completed public operations

These public Go operations replace Python operations that had no Go equivalent.

| Requirement | Operation | Test |
| --- | --- | --- |
| DSL-125 | `sdl.ControlContextOwner` | `sdl/control_context_test.go` |
| DSL-125, ACT-620 | `processor.AuthoredExposureResolver`, `processor.DeliverParticipantDecisionSurfaceV2` | `processor/participant_authored_exposure_test.go` |
| ACT-620 | `processor.ResolveParticipantDecisionAnchor` | `processor/participant_event_reference_test.go` |
| Language | `sdl.AuthoringSpecificity`, `sdl.Migrate`, `sdl.Transform`, `sdl.LegacyClassificationDigest` | `sdl/specificity_test.go`, `sdl/transformation_test.go` |
| SCE-002 | `admission.ReconcileReplacementTrials` | `contract/admission/trial_replacement_accounting_test.go` |
| Language | `sdl.ReadVersionedSource`, `sdl.FormatVersionedSource` | `sdl/versioned_source_test.go` |
| Language | `sdl.ComposeTruth`, `sdl.QuantifySubjectTruth`, `sdl.EvaluateAssertion` | `sdl/truth_test.go` |

A v2 decision surface now refuses an authored asset without its disclosure record.
It also refuses a withheld asset.
The delivery operation resolves the records again with current authority.

The digest of a history event now includes the default fields, as in Python.
A runtime that computed this digest from the raw row must use `ResolveParticipantDecisionAnchor`.

The MCP and command adapters replay recorded Python results from their own test data.
The recorded set is a small part of the golden corpus, and it covers each MCP tool.

### Replayed Python test inputs

The golden corpus does not contain each input of the Python tests.
A recorder kept the inputs of 285 Python test files that no design record cites.
Go then read the same SDL sources and contract documents.
The replay found these differences, and Go now gives the Python result.

| Difference | Test |
| --- | --- |
| Go refused to instantiate a scenario with an unnamed service. | `internal/sdl/authoring/concrete_source_test.go` |
| Go applied the authored token limits to a larger concrete document. | `internal/sdl/authoring/concrete_source_test.go` |
| Go left out the null fields of a mixed-control policy. | `processor/reference_compilation_test.go` |
| Go left out the default fields of a materialized node. | `processor/reference_compilation_test.go` |
| An invocation tool carried resolved evidence references, not the authored references. | `processor/reference_compilation_test.go` |
| Go classified a null field that the concrete scenario omits. | `sdl/omitted_field_test.go` |
| Six contract definitions did not apply their own rules as fragments. | `contract/admission/nested_owner_test.go` |

One difference stays.
Python writes `then_step`, `else_step`, `default_step` and `next_step` in snapshot profile v2.
The published schema permits only `then`, `else`, `default` and `next`, and Go writes these names.
Thus the v2 digest of a scenario with a workflow branch is different in Go.
The maintainer decided on 2026-12-25 that Go must not reproduce this Python bug, because OpenRAE is the authority.
`sdl/emitted_snapshot_test.go` checks the Go output against the schema.

### Python test files without an earlier record

This table gives the disposition of the other Python test files that no design record cites.
The paths are below `implementations/tooling/go/`.

| Python subject | Disposition |
| --- | --- |
| Privileged workflow exceptions for CodeQL, issue finalization, the queue label and SonarCloud | `governance/tooling_privileged_workflow_test.go` refuses each wider job. |
| Merge-group credentials and permissions | `governance/tooling_cases_test.go` |
| Queued pull request, SonarCloud target and mutation promotion steps | `internal/verification/merge_group_steps_test.go` runs the live steps. |
| Canonical gate results | `internal/verification/entrypoints_test.go` refuses each result other than success for each job. |
| Scorecard, documentation workflow and Read the Docs publication limits | `internal/verification/publication_authority_test.go` |
| Secret scanner exceptions | `internal/verification/secret_exceptions_test.go` runs the locked scanner. |
| Path ownership of GOV-903, SEM-218, SEM-225, SEM-234, SEM-235, API-424 and DSL-120 | `governance/requirement_ownership_policy_test.go` |
| Release evidence verifier | `internal/release/reference_test.go` replays the recorded results. |
| Tool archives, solver installation and documentation tools | `archive/archive_test.go` and `devtool/devtool_test.go` |
| Policy evaluation errors | `governance/repo_rego_test.go` |
| Corpus storage | `internal/verification/testdata/parity/storage_test.go` |
| Corpus recorders, corpus refresh and reference recorders | Retired with the Python recorders. The recorded corpus stays. |
| Python class ancestry, installed wheel, smoke sandbox and pull request body migration | Retired with the Python distribution and its checks. |
| Design record checks for #794, #811, #812, #813 and #1151 | History. The records stay unchanged. |

### Retired documentation checks

The native site builder replaced Sphinx in issue #2082.
Only the Sphinx extension supplied the page read records, so the `public-docs-reads` check is removed.
The `public-docs` check now accepts only the output of the native builder.
It refuses built output when the site configuration is absent.
`governance/docs_native_output_test.go` holds the refusal cases.

### Governed records that keep Python paths

`contracts/concept-authority/behavioral-relations-v1.json` is revision `rev14` of a governed catalog.
Its evidence references name the Python files that produced the evidence for that revision.
The published proof and crossing records bind this revision, so this change keeps its bytes.
The participant crossing profiles in `contracts/profiles/behavioral-relation/` have the same disposition.

### Scientific completeness assessment

The published 2026-07-12 and 2026-10-31 assessments keep their bytes and their Python paths.
The 2026-12-25 assessment is the governed successor, and the package loader selects it.
It binds each evidence claim to the Go code and the Go test that establish the claim.
The delivery statuses and the profile outcomes do not change.

The corpus recorded the 2026-10-31 assessment in its MCP results.
The comparison first checks the recorded result against that published assessment.
It then checks the Go result against the successor.
The two results must agree in all other content.

The taxonomy stays at revision `rev1`, because its concerns and profiles keep their meaning.
Its evidence references name the current Go sources.

### Python functions without a Go operation of the same name

| Python function | Disposition |
| --- | --- |
| `validate_evidence_output_contract`, `reverse_delete_order`, `analyze_objective_window_step_refs`, `name_indicates_secret` | No Python code called them. |
| `find_scenarios`, `load_scenario`, `project_typed_runtime_concern`, `validate_raes_semantic_invariant_annotations` | Only Python tests called them. |
| `canonicalize_portable_contract` | `conformance/transformations.go` owns the conformance operation. |
| `generate_factorial_conditions` | `processor/trial` owns the factorial selection. |
| `refresh_impacted_nodes` | `processor/planning/ordering.go` owns the refresh order. |
| `inject_occurrence_effect` | `contract/admission/inject.go` owns the effect rule. |
| `selected_consumer_rows` | `internal/sdl/authoring/semantic_variation_structure.go` owns the consumer selection. |

## Comparison boundary

The [rehearsal](issue-1897-sdl-cutover-rehearsal.md) predates synchronization.
The current corpus has 28,394 cases and 23,042 inputs.
The manifest binds the interpreter, lock, recorder, Unicode version, commit and tree.
The final combined comparison checks every input, case, runner and result.
`TestCorpus` fails when a recorded key has no runner.

The second comparison checks compiled package identities and the staged server against that same candidate.
A case count alone cannot show equivalence.

The temporary harness belongs in a `testdata` directory below `implementations/tooling/go/internal/verification/`.
Release admission refuses Go source outside the product and tooling modules.
The Go command does not build packages in a `testdata` directory.
The harness has no released module or public API.

Go restricts access to internal packages.
The comparison therefore uses a private copy of the admitted module with the test package at its original internal path.
Only the comparison process sees this tree.

Release admission, normal compilation and the external consumer use the unmodified tree.
The architecture model describes the test composition separately from release inputs.
The same harness cannot import the removed runtime.

The migration inventory partitions keys by the operation they exercise.
The SDL runners call the existing authoring commands, processor, contracts and MCP.
The complete corpus, experiment inputs, format oracle and admission inventory stay together until #1872.

The #1896 record assigns 53 command or runtime keys to migration.
The three unmatched HTTP keys are `GET unmatched`, `HEAD unmatched` and `POST unmatched`.
The current runner list and the recorded inputs determine the final set.
The SDL keeps the vectors and the key map.

An immutable recording proves a past result only.
The final combined comparison is the last live result for the runtime commands, root registry and HTTP.
After the split, `OpenRAE/sdl` owns the migration comparison until #1872.
It uses only sources and recorded inputs in `OpenRAE/sdl`.
An unclassified key prevents activation.
No runtime source, service or download is an SDL prerequisite.

## Verification components

The [tool index](issue-1804-sdl-activation-index.md) groups all 257 files under `tools/`.
The following paths start at `implementations/tooling/go/` unless specified.
Existing interfaces define the target. A route alone does not establish equal protection.

| Group | Go interface | Limit or required evidence |
| --- | --- | --- |
| Migration comparison | `TestCorpus`, inventory and full admission tests in the private composition | Frozen inputs need native storage, inventory, format and result checks. The Python recorder cannot run after removal. |
| License evaluation | `governance.Check` for tooling policy and `internal/release.Run` for actual subjects | Grant and inventory evaluation exist in `governance`. The Go records and the call from the policy check remain. |
| Package closure | `go mod verify`, readonly builds, locked selections, OSV and archive admission | Interpreter, extras and wheel rules apply through deletion. Every retained dependency needs origin, hash, grant and consumer evidence. |
| Release admission | `cmd/releaseevidence` and `internal/release.Run` | SDL source, executable, inventories, attestations and installed behavior replace wheel and source distribution evidence. Publication stays separate. |
| Tool policy | `governance.Check`, `BindHost`, `SelectArtifact`, `ToolingPolicyDigest` | Selectors, OCI, workflow pins, profiles and installation identities need native inputs. |
| Tool acquisition | `cmd/devartifact`, `bootstrap.Fetch`, `InstallGo`, `acquire`, `archive`, `install`, `devtool` | The first compiler cannot depend on a candidate program. The container and hosted jobs still use Python. |
| Proof and crossing | `cmd/prooftool`, `cmd/crossingcheck`, `internal/researchcapture.Run` | The proof needs an approved history pin. Execution mapping belongs to runtime. Model, theorem and witness checks stay. |
| Research captures | `governance.CheckResearch`, product `cmd/researchobserve`, `cmd/researchcheck`, `cmd/researchcapture` | Current observations need real replay. Qualification fixtures alone cannot establish scientific results. |
| Documentation | `cmd/goverify` documentation lanes, `governance` readers and Hugo | Public examples, local routes, external links and locked prose checks stay. Hosted publication is currently disabled. |
| Architecture and generation | `cmd/archcheck`, `cmd/contractgen -check`, governance publication and schema checks | Binding generation alone cannot prove schema equality. The generated set and authoritative bytes must agree. |
| Verification graph | `internal/verification.Run` through `cmd/goverify` | Native selectors, shards, reports, latency, regression, fuzzing and coverage need the final ownership map. |
| Governance | `cmd/policycheck`, `governance.Check(Request)`, `arch`, `lint` and locked Conftest | Python import and syntax rules cannot enforce Go layers. Go analysis must cover every retained package and entry. |

The first compiler uses the reviewed host and archive record in `artifacts.lock.json`.
The trusted bootstrap selects the exact Go 1.27.5 platform archive and checks its size and SHA-256 before extraction.
It uses the approved locator, private storage and installed identity.
The compiler builds the reviewed native tools with automatic downloads disabled.

Candidate metadata cannot choose this compiler or the protected verifier.
An unavailable trusted compiler stops the job.

The script `implementations/tooling/install-go.sh` does this step and needs no Python or Go command.
It limits the expansion and admits only regular files and directories.
A refusal removes the directory that the script created, so a retry can use the same path.

A job that installs from a protected revision can use the script only after that revision contains it.
The [artifact design](issue-2080-development-artifact-admission-design.md) governs subsequent acquisition.

The license decision keeps the policy, the Blue Oak list and the grant rules.
The Python inventory describes the Python distribution and has no record of a Go module.
Activation replaces its consumer records with records of the shipped Go modules.

Each module in `implementations/tooling/release/sdl/sdl.mod` needs one consumer record.
The record must match the module version and the `h1` digest in `sdl.sum`.
The Go standard library needs a record of the selected Go version.
A missing record, an additional record or a module replacement stops admission.

The check also covers reachable consumers, SPDX alternatives, supplier notices, evidence digests and tool boundaries.
An unknown grant, a prohibited license family or a missing notice stops admission.

The inventory structure is checked before the grants.
Each profile and configuration needs one root, and each root must include the product.
A duplicate, an unresolved reference or an unsafe path stops the evaluation.
The walk includes embedded native code.
Each shipped module needs stored supplier notices, and its record must cite each of them.
Supplier metadata has no Go reader, so a consumer record that uses it is refused.

A tool license must name an identifier of the SPDX list.
The list is `governance/spdx_identifiers.json`, taken from the locked Python `packaging` 26.3 release.

The inventory has no native build evidence for Go, so a native consumer record is refused.
The findings keep the existing rule identifiers.

The two authorized exceptions apply to code in the Python `temporalio` distribution.
They leave the policy with that distribution.
`governance/tooling_policy_test.go` removes license and interpreter findings from the Python comparison.
Native tests cover the retained license rules, because the two inventories describe different products.

The traceability check in `governance/requirement_evaluation.go` examines Go and Python files.
It uses the `_test.go` suffix to separate Go tests from Go code.
The second pull request changes the required roots in `tools/policy/requirement_order.yaml` to Go roots.

The governance interface retains requirement order, scope, exceptions, traceability, assurance levels and ADR history.
It also retains authority, identity, vocabulary, deprecation, JSON, merge, guidance and publication checks.
The research interface covers the catalog, examples, semantic coverage, lineage, completeness, claims, related work and language evaluation.
The existing readers preserve strict parsing, bounded input and finding order.

The requirement client keeps the existing timeout and credential boundary.
The policy result distinguishes an unavailable service from a successful evaluation.
The process owner reports a bounded diagnostic and a nonzero exit for either refusal or operational failure.
No new network client, persistent service or retry loop is necessary.

The private package `internal/formalmodel` holds bounded models of the participant specifications.
It has test files only, so no command or release can use a model.
A model gives falsification evidence for its finite domain. It is not a proof.

## Local checks

The hook reads the tree from the Git index. It checks only the staged bytes.
The scanner and its rules come from a trusted build. The hook does not fetch tools.
A user hook or a custom `core.hooksPath` stays intact.
A missing tool stops the check.

The edit hook checks one path in the checkout that owns the file.
It rejects a path that leaves that root. A file name cannot set a flag.
The stop hook reports both policy and requirement errors through its existing output channel.
The file guard still protects local settings and secrets.

The test and completion commands select changed files.
A source change needs the exact Go package and test name.
An unknown change needs a CI result. It cannot start a full local run.

Each module has a 90 percent statement coverage floor.
The reports must account for all packages in that module.
The development builds use Linux amd64, macOS arm64 and Windows amd64 without CGO.
The release target remains Linux amd64.

## Job and evidence ownership

The [ownership record](../../implementations/tooling/release/sdl-checks.json) describes the combined tree.
The [entry point design](issue-1801-verification-entrypoints-design.md) maps individual sessions.
The following table describes the final producers and the remaining differences.

| Current producer | Continuing producer and acceptance condition |
| --- | --- |
| `trust-ref`, `queued-pull-request`, `canonical`, `verify`, `gate` | Same identities. The aggregate checks the exact event, source, dependency results and complete artifact set. |
| `checks`, `native-graph`, `fast-feedback` | Native static, contract, governance and selected test lanes. The hook checks the index tree with a reviewed verifier and locked Gitleaks. |
| `test-shard`, `go-test`, `coverage-reduce`, `go`, both Sonar jobs | Go coverage and race groups, validated reports, module coverage and SonarCloud. No execution shard or crossing coverage. Thresholds and changed-line protection stay. |
| `integration`, `runtime-supervision` | Runtime owns live execution. SDL retains independent consumer, archive, MCP and conformance checks. No SDL result depends on a runtime job. |
| `proof-archive`, `generic-tool-local-inputs`, `go-proof-build`, `proof`, `go-proof` | Admitted archives, closures, proof result, qualification and coverage. The runtime observer build and digest leave. |
| `model-check`, `go-model-check` | Native crossing candidate, mCRL2 coverage and independent validation. No runtime closure, observer arguments or runtime coverage. |
| `parity-inputs`, `parity-corpus`, `governance-parity` | Complete final reference comparison, then migration replay and native negative fixtures. Reference findings retain ordering and failure status. |
| `native-research-capture` | Verified source inventory, build and replay artifacts for both families. |
| `sdl-candidate` | Activated source admission, ordinary tests, consumer installation and distribution checks replace staging. |
| `go-regression`, `go-architecture`, `fuzz` | Base verifier, isolated regression replay, model checks and bounded fuzz targets. The required fuzz result depends on actual fuzz execution. Mutation remains in CI. |
| `distribution`, free-threaded preview | Native clean build, race checks, supported platform installation and consumer execution. The preview alone never supplied a required result. |
| `supply-chain` | Locked scanner reports for product and tooling plus retained npm dependencies. Scanner failure prevents success. |
| CodeQL | Go extraction covers all modeled modules. The read-only job saves SARIF with `upload: never` and fails when the output has a finding. |
| Title, body and closing audit | Trusted Go policy binary, event data and limited issue lookup. The body guard runs from the reviewed base revision and has no early return. |
| Bootstrap platforms and development image | Native host, container, local tool and proof qualification. Each supported platform needs real installation and refusal results. |
| Documentation, classification and Scorecard | Native setup, current path filters and unchanged trust restrictions. The GitGuardian and maintainer applications retain their own checks. |
| Release Please, build, attest, admit, publish and synchronization | The active SDL dry run ends at admission. Only delivery 3 can install draft, tag, publication and synchronization authority. |

## Evidence and policy authority

The [capture design](issue-2084-go-proof-and-research-captures-design.md) separates publication history from current observations.
The 230 retention records per family, manifests, bundles, baselines, receipts and recovery records keep their exact bytes.
The families are `formal-semantic-validation` and `specification-coverage`.
The proof manifest, theory, ROOT, historical crossing mappings and witnesses retain their original meaning.

The approved release configuration pins the last combined revision.
The verifier reads historical files from that revision or the original recorded revision in local Git.
It checks paths, object identity, bytes and digests against the recorded inventory.
It compares the archived proof manifest with the live manifest.
Missing history prevents admission. Historical commands are data.

The current index accepts fresh Go observations with a verified source inventory and offline module cache.
Each record binds the instrument, observer, inputs, output, analysis and replay result.
A release receipt still requires clean `dev` integration.
A current claim cannot use a historical execution result as evidence of a new run.

The 15 research scripts include execution experiments, the language audit and the modular control check.
Their original blobs need durable commit and digest bindings before removal.
Published research text and evidence stay unchanged.
The eleven generators in retained Go test directories need equivalent Go checks of the recorded vectors.
The remaining generators leave with the runtime.
Go compatibility routines for wire values and regular expressions remain when the contracts require them.

The normative schemas, identifiers and wire behavior stay fixed.
Historical concept revisions, lineage ledgers, dated assessments and published profile bytes retain their pins.
A changed current claim uses its governed successor and a new binding.
This includes the opacity nonclaim and both crossing profiles.
A new implementation cannot enlarge the theorem claim.

The [Go architecture](../develop/go-architecture.md) and [runtime view](../explain/sdl/runtime-architecture.md) need current ownership labels at activation.
The published evidence diagrams still describe their recorded systems.

ADR-127 is accepted and supersedes ADR-014.
ADR-125 supersedes ADR-103 and keeps the 90 percent coverage floor.
ADR-126 supersedes ADR-117 and ADR-121. The model and analyzers keep their structural rules.

An amendment and the ADR index preserve decision history.
The activation changes no language rule or formal claim. The tooling decision has classification FM0.
Existing proof obligations keep their classifications.

## Data flows and protection

```mermaid
flowchart TB
  PR[Contributor] -->|candidate SHA and tree| Tree[(Candidate Git objects)]
  Admin[Maintainer] -->|approved revision and identities| Policy[(Protected policy and history)]
  Host[Approved suppliers] -->|locked archives| Install
  subgraph Trusted[Protected tools]
    Install[Verify and install]
    Admit[Admit source and evidence]
    Reduce[Check job and evidence inventory]
  end
  Policy -->|hashes and host| Install
  Policy -->|profile and historical blobs| Admit
  Install -->|verified tools| Run
  Tree -->|source and fixtures| Run
  Tree -->|exact source objects| Admit
  subgraph Isolated[Read only candidate jobs]
    Run[Build and compare]
    Store[(Private outputs)]
    Run -->|reports and subjects| Store
  end
  Store -->|subject digests| Sign[Attestation job]
  Sign -->|signed provenance| Admit
  Store -->|archives and reports| Admit
  Run -->|Go SARIF without findings| Reduce
  Admit -->|verified inventory| Reduce
  Reduce -->|commit bound results| GH[Branch protection]
  Store -->|isolated installation| Consumer[Clean consumer]
  Consumer -->|compile and plan results| Reduce
```

| Boundary and asset | Threat and control | Verification |
| --- | --- | --- |
| Candidate to trusted tools | A candidate selects its own verifier. A protected revision fixes the verifier, flags and policy. | `TestSDLReleaseUsesSeparateCandidateAndProtectedHistory`, `TestSDLStageRefusesFlagInjection` |
| Supplier to installation | A substituted tool or linked file changes the build. Locked hashes, bounded extraction and private roots protect the tool tree. | `TestFetchPublishesOnlyVerifiedPayloads`, `TestInstallRefusesUnsafeArchives`, `TestSDLPolicyRefusals` |
| Index to hook | Unstaged changes alter the check. The reviewed binary reads the immutable index and approved scanner settings. | `TestNativeHookScansIndexAndPreservesUnstagedBytes`, `TestNativeHookRequiresReviewedExternalScanner` |
| Build to privileged job | Candidate code can read credentials. The build has no write token. Signing jobs execute no candidate code. | The `tooling-action-permissions` policy check and hosted permission evidence |
| Git to verifier | A missing object or changed record produces a false claim. Exact blob and replay checks protect provenance. | `TestSDLFixtureRecordRefusals`, `TestRetiredSourceRecordMatchesHistory` |
| Artifacts to consumer | A foreign subject, license gap or partial output reaches a consumer. Exact inventory and new private output prevent reuse. | `TestLicenseCheckOfShippedModules`, `TestSDLStageInterruptionPermitsRetry`, `TestSDLReleaseInventory` |
| Results to protection | A missing shard, scan or skipped producer appears successful. The aggregate requires all expected results for the same SHA. | `TestSDLGateOwnership`, `TestCanonicalGateRequiresEachJobSuccess` and live check readback |
| Installed server to client | A stale module or unavailable process passes a build. An external consumer checks resolution and real MCP results. | `implementations/tooling/release/sdl/distribution.sh` |

The [release design](issue-1802-go-release-design.md) retains input limits, process deadlines, atomic output and refusal codes.
The dry run has no contents write permission.
Residual risks include missing historical objects, stale branch rules and an unavailable module version.
Each condition stops the affected transition.
No SDL control can establish the state of an operator's Temporal histories.

The [Go module reference](https://go.dev/ref/mod) defines version tags for a module in a subdirectory.
The [Go command reference](https://go.dev/cmd/go/#hdr-Internal_Directories) defines access to internal packages.
GitHub can bind a check to its [source application](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets).
The [merge group event](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#merge_group) has its own commit identity.

## Typed API commitments

These records bind the reviewed interface of each changed package.

<!-- go-api implementations/go/contract/concept 56e094beede49812b188f4ad4534027a0bec98cdb94add4e1b0971310964f2bd -->

<!-- go-api implementations/tooling/go/internal/formalmodel aced27286a149412088cd1202ecd95c4669dc457ce616804760e2839359a8d0f -->

<!-- go-api implementations/go/internal/base/value 6bd0b44effb8e454d34053b85412eb0a8eed58085754da3a8937f815670d43c9 -->

<!-- go-api implementations/go/contract/admission 1e894d9edceb0824c3d7ce0caa55aa51c48e2d33fe7549e9eab9ab79e8108912 -->

<!-- go-api implementations/go/internal/sdl/authoring 4a5e14335641c2f1da34d274f2a5a04eac85cedb0789d2ef1c7588dc6f0071cd -->

<!-- go-api implementations/go/processor a76905596badff65961312a1d887832efad76add1ef55a46aa4faf318769b5a2 -->

<!-- go-api implementations/go/internal/sdl/language 0b7adf1c191006f9b36062bee7863663792c78c06c03e7abe19b119d6652f6d7 -->

<!-- go-api implementations/go/internal/app/pipeline 4c06663995db8e792d32870dfe3b9e5bee38ad240e94612bb9535761915ed550 -->

<!-- go-api implementations/go/sdl 363187cf0a2256eedf8ec08fbbea764752ba12abed9f711e87592bcc30c0f714 -->

<!-- go-api implementations/tooling/go/governance 688e102bcb331ef4d825c2406fad11080020aee72d209314399343e7d3801448 -->

<!-- go-api implementations/go/contract/profile e8e0bbcac1b3ede891bcc44ee5d137480d93288150edaf361bed298404217444 -->
