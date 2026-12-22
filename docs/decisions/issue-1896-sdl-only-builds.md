# SDL builds after runtime extraction

## Decision and limits

[Issue #1891](issue-1891-runtime-repository-boundary.md) defines ownership.
Issue #1896 prepares a separate SDL build.
The combined checks, Python reference, hooks and release path stay active until #1804.
Issue #1897 must verify the release pair before activation.
Issue #1804 removes the runtime source and activates the separate builds.
Issue #1872 retires the migration harness after joint acceptance.

| Owner | Current repository | Go module | Executable |
| --- | --- | --- | --- |
| SDL | `OpenRAE/sdl` | `github.com/OpenRAE/rae/implementations/go` | `raes-mcp` |
| Runtime | `OpenRAE/runtime` | `github.com/OpenRAE/runtime/implementations/go` | `raes` |

The repository name identifies the authenticated producer.
The module path preserves one Go type identity for each contract.
The architecture owner key `rae` stays stable.

The current checker requires the old repository field and the symbolic import prefix `RUNTIME/`.
Those values describe the original API declarations only.
They cannot authorize a build.

The checker and the consumer module fields must change together.
The type checker must map the exact symbolic prefix in the original declarations to the approved runtime module.
It must reject other aliases and unresolved imports.
The generated view must then show both approved modules.

The [public API decision](issue-1825-public-go-api.md) still governs compatibility.
Only public imports can cross this boundary.
Go internal package restrictions still apply.
The split adds no package, exported identifier, product import, service or protocol.

The tooling module keeps the existing interfaces of `arch`, `internal/verification`, `internal/release` and `internal/researchcapture`.
Their existing commands own the checks.

The [Go component view](../develop/go-architecture.md) and [runtime view](../explain/sdl/runtime-architecture.md) show the product boundaries.
ADR-124 and ADR-107 still govern architecture and release admission.
Their rules do not change.

## Source and evidence flow

```mermaid
flowchart LR
    Git[Candidate Git objects] -->|commit, tree, modes and blobs| Select
    Runtime[Runtime module source] -->|module and go.mod| Fetch
    Actions[GitHub Actions] -->|workflow SHA, source SHA and run identity| Verify
    subgraph Policy[Protected policy boundary]
        Rules[(Reviewed model, inventory, profile and locks)]
        Rules -->|owners and source selection| Select[Select SDL files]
        Rules -->|exact subjects and producers| Verify[Verify source and rebuild]
        Rules -->|version and sums| Fetch[Verify module]
        Select -->|source archive and module files| SDL[(SDL candidate)]
        Verify -->|admitted digests| Output[(Release handoff)]
    end
    subgraph Build[Isolated SDL build]
        SDL -->|source bytes| Compile[Build libraries and MCP]
        Compile -->|binary, SBOM and evidence| Verify
    end
    SDL -->|independent source comparison| Verify
    subgraph Pair[Separate integration job]
        Fetch -->|verified runtime tests and packages| Test[Compile and run tests]
        SDL -->|main module and fixtures| Test
        Test -->|registered plan| Stub[Execute with doubles]
        Stub -->|snapshot and records| Validate[Validate results]
        Validate -->|pair identities and verdict| Report[(CI results)]
    end
```

The integration job has no release authority.
The release workflow has no dependency on that job or its downloads.
The required change checks include the separate integration result.
The protected release workflow uses the complete SDL checks for its selected revision.
A missing runtime module fails integration only.

## One source selection

The reviewed `implementations/tooling/release/sdl-source.json` describes the source archive and the SDL build from that archive.
It names the approved roots, module files, exceptions and transfer evidence.
It also records the owners of mixed inputs and checks.
The protected policy digest covers this selection and the reviewed SDL module files.
A candidate cannot approve its own exceptions.

The selection uses exact Git tree records at the requested commit.
Each path has one owner under the most specific complete path prefix.
The architecture layers, consumer owners and command publishers identify the Go packages.
The extraction records identify mixed files, fixtures and other assets.

An unknown path, duplicate rule, conflict or missing destination stops admission.
The independent inventory includes hidden directories, helper programs, nested modules, tests and files with build constraints.
A name that contains `runtime` is insufficient to identify an owner.

| Input | Disposition |
| --- | --- |
| Product module | Keep SDL, processor, trial, portable conformance, backend interfaces, inert stubs, authoring and MCP. Keep `contract/runtime` and the embedded corpus and resources. |
| Module metadata | Use the reviewed `sdl.mod` and `sdl.sum` under `release/sdl/` in place of the combined files for staging. The active files must match at cutover. |
| Contracts, specifications, license and notices | Keep the existing release roots and exact bytes. Keep all schema IDs, versions, bindings and fixture authority. |
| Tooling and `testdata/consumer` | Keep their separate module pins and independent consumer checks outside the release. Classify staged module metadata separately from active modules. |
| Runtime packages, internal runtime helpers, console worker and combined command | Exclude from SDL products. Runtime owns execution, assembly, HTTP, stores and operational archives. |
| Parity and nine Python reference generators | Exclude from SDL products. Keep the complete coupled harness and immutable corpus in the migration checks. |

The commitment tests use the exact `materialization-live-vectors.json` bytes in admission test data.
The participant tests use the exact `delivery-records.json` bytes in contract test data.
MCP keeps the recorded registry cases in its test data.
The analysis tests use exact exploit-path and satisfiability recordings in their test data.
Each copy has a source revision, path and digest.
The original fixture authority stays unchanged.

`tools/parity_full_admission.py --check` compares the structural results with the original recordings.
This migration check is the only owner of that comparison.

The migration composition retains the shared parity declarations together outside the released module after removal.
It retains the experiment producer, format oracle and corpus comparisons until retirement.

The [release builder](issue-1802-go-release-design.md) selects the source once.
The staging check builds the extracted source in a clean directory without Python, runtime source, runtime services or runtime dependencies.
The verifier independently derives the expected entries from protected policy and the Git tree.
It compares every archive name, mode and content digest before an independent rebuild.
It verifies the exact requirements, sums, resolved graph, package imports, linked modules, notices, SBOM and binary digest.

A direct or indirect runtime dependency fails admission.
This includes runtime database and Temporal dependencies.
The standard library runtime remains valid.

A filtered archive cannot remove files from a tag.
Before release, the candidate commit must also satisfy the split.
The verifier compares the Go module files under the Go zip rules.
It examines the repository source at that commit separately.

Release admission validates the proposed module tag before the publisher creates it.
An absent tag is valid.
An existing tag must resolve to the exact candidate commit.
A Git failure stops admission.

The build and admission jobs use separate protected and candidate checkouts.
Each checkout has full history, because the verifier reads the original fixture blobs from the protected checkout.
The admission job uses the same mandatory sandbox as the build job.

GitHub supplies automatic repository archives.
These archives have no authority as verified release subjects.
No combined tree qualifies for an SDL release.

Release Please retains version and changelog control.
The existing module tag prefix and canonical v0 and v1 release rules apply.
Only Linux amd64 qualifies for the MCP release.

## Pinned integration

The runtime pin is `github.com/OpenRAE/runtime/implementations/go` at `v0.0.0-20261221142032-1aee4a442f94`.
It identifies commit `1aee4a442f94bc8db707bec835aed1789d673452`.
It is a development version.
The runtime module and its `go.mod` need separate verified Go sums before use.
The extraction record gives the older SDL sum only.

The native integration lane uses the extracted SDL candidate as the main module.
A private alternate module file makes this candidate the test consumer.
This permits direct use of the runtime tests without a wrapper package or a replacement.
The reviewed integration inputs stay outside the product.

The alternate file retains the SDL module path and requirements.
It adds the exact runtime requirement and the reviewed test dependencies.
The matching alternate sum file covers that graph.
Go uses the same `-modfile` for resolution, inspection and test compilation.
No workspace, sibling checkout or committed replacement participates.

The job uses `go mod download -json` for the pinned module.
The job verifies both sums and the exact module origin against the pin before execution.
The job uses the existing module acquisition route and verifies the module cache.
It refuses changes to either input file.

The output of `go list -m -json all` must identify exactly one main module.
Its path and real directory must match the admitted SDL source.
The runtime path, version and sums must match the pin.
No selected module can have a replacement.

The output of `go list -deps -test -json` must bind every SDL package to that main module and its files.
The job compares those files with the admitted tree.
The runtime requirement on SDL revision `67d84de8d173` cannot select an older copy.
The result records the candidate commit, tree, archive digest, module graph and runtime pin.

The job compiles the selected runtime package tests with `go test -c`.
Each test binary runs in a private directory with the original package depth.
The directory contains the verified package test data and the expected relative path to `.tools/fixtures`.
The fixture tree uses the SDL inputs at revision `67d84de8d17366c0b25d124ef85662d6ccd7f2bf`.
The job verifies the paths and tree identities from the pinned `tools/fixtures.sh` without executing the downloaded script.
No test writes to the module cache.

The job requires a passing result for each named case.
An empty selection or a skipped case fails the job.

`TestBackendTargetChecksRuntimeMutation` uses `CheckTarget`, the stub manifest, an in-memory store and a test identity.
SDL compiles the source and plans the operation.
Runtime registers the planner result and verifies the scope, target, episode and phase digests.
Only the registered handle permits effects.
The runner checks provisioning, the changed snapshot and the encoded report.

`TestBackendTargetRejectsNoMutation` detects a false success.
`TestRuntimeRecordsMatchIndependentAssembly` compares records with independent expectations.
The private ledger stays private.

Existing validators reject unsupported contract versions, semantic revisions, malformed inputs and missing context.
Portable checks and decoded JSON cannot authorize execution.
The pair result applies only to the exact inputs.
A different pin needs its own sums, ownership comparison and results.
There is no inferred v0 range, negotiation or matching release requirement.

## Transfer evidence and checks

The [original inventory](issue-1891-runtime-extraction-inventory.json) stays immutable.
The [completed extraction record](https://github.com/OpenRAE/runtime/blob/1aee4a442f94bc8db707bec835aed1789d673452/docs/extraction.json) identifies SDL revision `67d84de8d17366c0b25d124ef85662d6ccd7f2bf`.
Its SHA-256 is `b8ad668e330a015972d3e071209ed150faaaf1b7c23dca04b6242a4237156ff0`.
It covers 752 transferred files and 1,322 named tests.

The local comparison uses the frozen SDL tree and the recorded transfer groups.
The selection binds the transfer set by digest and names only the exceptions.
No check downloads the remote record.
The module sums bind the exact runtime content for integration.

The record gives earlier object identities for five files at the runtime commit.
Review repairs changed these files before the extraction merged:

- `internal/parity/http_description.go`
- `internal/parity/store_operations_test.go`
- `runtime/control/assigned_trial_test.go`
- `runtime/control/crossing.go`
- `runtime/provider/inject_order.go`

The Git tree at the pinned commit is the authority for these files.
The runtime repository must correct its record before #1897.

SDL revision `94bda4061fb7e426c8e5786a5eea2106626ce449` has 1,323 named tests in that set.
These four differences under `implementations/go/runtime/` remain open.

| Path | SDL change absent from the runtime pin |
| --- | --- |
| `control/inject_delivery_runtime_test.go` | Planner fixture |
| `experiment/experiment_terms.go` | Manifest contract identity |
| `experiment/record_validation.go` | Binding to the admitted backend manifest |
| `experiment/record_authority_boundaries_test.go` | `TestRecordEvidenceUsesOnlyTheAdmittedBackendManifest` |

The comparison permits only the recorded before and after blobs at those paths.
It rejects any other addition, deletion, edit, missing test or stale exception.
The combined checks still exercise the additional test.
The runtime pin cannot prove that behavior.
A reconciled runtime pin and passing results are necessary before #1897.

| Owner | Required checks and evidence after the split |
| --- | --- |
| SDL | Governance, requirements, architecture, schema publication, contract tracing, admission, language, Z3, processor, portable conformance, authoring, MCP and documentation |
| Runtime | Live conformance, command composition, HTTP security, OpenAPI, Temporal replay and lint exception, PostgreSQL isolation, delivery, process loss, decision batches and supervision |
| SDL formal authority | Models, `researchobserve`, regeneration, comparison and proof admission |
| Runtime execution authority | Current crossing observer, execution witness and crossing coverage |
| SDL migration authority | Frozen vectors, 53 runtime or command keys and separate disposition of three unmatched HTTP keys |
| Each source owner | Explicit package builds, race, regression, fuzz, mutation, security, CodeQL, Sonar, licenses, provenance and release checks for its own source |

The required result compares the expected jobs, producers and trace links with their actual owners.
Each item needs exactly one owner and a successful result in its applicable graph.
Missing, skipped, cancelled or unavailable producers fail the check.

Each module retains complete package and statement coverage accounting and the 90% floor.
Development builds retain Linux amd64, macOS arm64 and Windows amd64 with CGO disabled.
Runtime services belong only to runtime checks after the split.
The combined graph retains all prerequisites until activation.

SDL retains the normative roots and Ground Control links.
DSL-101 and SEM-218 retain native revision refusal coverage through `TestNumericRevisionCutover`.
The nine operational guides retain their public addresses or links to the matching runtime version.

Current observations bind each executable to its own repository, revision, digest and build closure.
The crossing check also binds the SDL model and candidate identity.
The existing descriptor, timeout, empty environment, Go 1.27.5 and Linux amd64 checks apply.

Historical replay cannot replace current execution.
Published captures, retention records and original identities stay unchanged.
Go observations stay outside the Python evidence index until activation.

## Protection and verification

| Boundary and threat | Control | Evidence of refusal |
| --- | --- | --- |
| Candidate declaration can change ownership | Closed fields, unique keys, exact identities, independent inventory and protected policy digest | Unknown field, hidden module, test import or missing producer |
| Archive can overwrite another file | Rooted regular files, held identity, bounded archive reader and exact membership | Link, traversal, collision, changed blob or excessive expansion |
| Workflow can substitute a producer | Exact repository, issuer, workflow revision, source, tag, run, attempt and attestation subjects | Old repository, foreign run, extra asset or changed policy |
| Child process can expose credentials | Fixed arguments, minimal environment, bounded output, cancellation and process group cleanup | Injected flag, credential marker or surviving child |
| Interrupted release can leave partial output | Exclusive output reservation, final digest check and atomic handoff | No handoff on cancellation. A clean retry cannot overwrite another run. |
| Candidate executable can access the host | Existing isolated contract image and mandatory bubblewrap smoke sandbox | No direct execution if isolation fails |
| Dependency can select stale code | Reviewed sums, clean graph, main module and package directory checks | Wrong version, modified cache or older SDL package |
| Caller can claim execution rights | Bounded ingress, contextual admission, actor, scope, target, planner and snapshot checks | Forged plan, wrong owner, stale claim or invalid record |
| Evidence can hide lost execution | Separate pinned build closures and exact producer sets | Replay, mismatched revision or absent crossing result |

The CI job uses pinned actions, read-only source access and no persistent checkout credentials.
Only the release verifier receives its scoped token.
The integration tests use no live credentials or external backend.

The existing process adapters set `GOENV=off`, `GOWORK=off`, `GOTOOLCHAIN=local` and read-only module resolution for builds.
The existing limits, error categories, sanitized diagnostics and exit codes apply.

The split preserves HTTP authentication, MCP protocol output, record limits, lease rules and retry authority.
P3 remains outside the supported profiles.

## External references

- [Go 1.27](https://go.dev/doc/go1.27) and [Go modules](https://go.dev/ref/mod) define module selection, checksums and zip contents.
- [Module release workflow](https://go.dev/doc/modules/release-workflow) and [publication](https://go.dev/doc/modules/publishing) describe version and tag selection.
- [GitHub release documentation](https://docs.github.com/en/repositories/releasing-projects-on-github/about-releases) describes automatic source archives.
- [GitHub Actions security](https://docs.github.com/en/actions/reference/security/secure-use) and [artifact attestations](https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/use-artifact-attestations) describe workflow and producer controls.
