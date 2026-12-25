# Go cutover migration

## Before you start

Source: the `raes` Python distribution, OpenRAE 11.0.2 or a later Python release.
Target: the first Go release of OpenRAE.

Milestone 74 replaced the Python implementation of OpenRAE with a Go
implementation in one cutover. The cutover removed the `openrae-sdl` Python
distribution with its `raes` packages. The same cutover moved the runtime to the `OpenRAE/runtime`
repository. The `python-distribution-go-cutover` record in
`specs/evolution/deprecation-records.yaml` is the deprecation and removal record.

## Preparation and launch order

1. Complete the Go port in `OpenRAE/sdl`, including guide migration #1803 and release tools #1802.
2. Extract the completed runtime under #1894.
3. Prepare runtime CI and releases under #1895 and the SDL-only repository under #1896.
4. Prepare and check the exact SDL candidate under #1897.
5. Activate the SDL release under #1804 with the [runbook](#sdl-activation-runbook).
6. Remove the temporary parity harness later under #1872.

The SDL release needs no runtime release.
The reference runtime publishes its own module and commands on its own schedule.

Select an exact published version. Before the first Go release, use a checkout.
Do not use `@latest` in its place.

Start with [Go setup](../../CONTRIBUTING.md#set-up-the-repository), the [quickstart](../public/quickstart.md), and [Go libraries](../public/guides/go.md).
Use the [CLI guide](../public/guides/cli.md), [MCP guide](../public/guides/mcp.md), or [HTTP guide](../public/guides/control-plane.md) for another integration route.

## SDL activation runbook

Issue #1804 does these steps in two changes.
The first change activates the source. The second change installs the publisher.
The [rehearsal record](../decisions/issue-1897-sdl-cutover-rehearsal.md) gives the checked source, digests, results, and unavailable evidence.
The [change inventory](../decisions/issue-1897-sdl-change-inventory.json) lists the SDL changes since the extraction.
The [release reference](../explain/reference/go-release.md) stays the authority for admission, publication, and recovery.

### Identify the inputs

1. Record the candidate commit and its Git tree.
2. Compare the candidate with the rehearsed commit. If they differ, do the staging, comparison, and installation checks again.
3. Record the SHA-256 values of `sdl.mod`, `sdl.sum`, `sdl-source.json`, and `sdl-stage.json`.
4. Confirm that the Python deprecation notice was in a release.
5. Confirm that no Python Temporal history is in progress.
6. Record the current default-branch commit and the last Python release as the previous verified references.

### Activate the source

Do these steps in one change on `go-cutover`. Keep the active dry-run workflow.

1. Make sure that `parity-corpus`, `go-test`, and `sdl-candidate` passed for the candidate. This is the last comparison before removal.
2. Move the tool-profile fixtures that the `processor` tests read out of `implementations/python/tests/fixtures/tool-profiles/`. These are `two-role-toolkit`, `imports-profile-twice`, and `profile-module`. Update `processor/testdata/tool-support-reference.json`.
3. Make the research recordings of `cmd/researchobserve` current. Its source pins must not name Python files.
4. Remove the Python distribution and the staged runtime source.
5. Replace `implementations/go/go.mod` and `go.sum` with `sdl.mod` and `sdl.sum` from `implementations/tooling/release/sdl/`.
6. Move the migration harness outside `implementations/go`, because release admission refuses it in the module. Keep its checks until #1872.
7. Give each check in `implementations/tooling/release/sdl-checks.json` to its recorded owner. Remove each runtime input in the table below from the SDL checks.
8. Replace the release commands `build` and `verify` with `build-sdl` and `verify-sdl` in both `go-release.yml` files.
9. Add `--candidate-root "${GITHUB_WORKSPACE}/candidate"` to `verify-sdl`.

| SDL check | Runtime input to remove |
| --- | --- |
| `ci.yml`, `verify` | `runtime-supervision` and its result |
| `go-proof-build` | The `crossingobserve` build, its closure, and its digest |
| `go-model-check` | The runtime observer and runtime closure arguments, and the runtime coverage artifact |
| `go-test` | The `runtime` group, `./runtime/conformance/...`, and `./cmd/raes/...` |
| `go` | The crossing coverage download, and one product shard |
| `coverage-reduce` and `gate` | `integration` and its result |
| `sdl-candidate` | The complete job, because the activated checks replace it |

The [SDL build design](../decisions/issue-1896-sdl-only-builds.md) gives the reasons.

### Change the required checks

An administrator changes the required checks of each branch when the activation change reaches that branch.
The branches are `go-cutover`, then `dev`, then `main`. A branch that still contains Python keeps its present checks.

1. Replace `Analyze (python)` with `Analyze (go)`.
2. Replace `CPython 3.14 compatibility` with `Go distribution compatibility`.
3. Compare the required checks of `dev` and `main` with `implementations/tooling/branch-merge-policy.json`.

Keep all other required checks.

### Run the protected dry run

1. Make sure that every required check passed for the exact activation commit. An absent, skipped, or cancelled check is not a pass.
2. Run the active `Go release dry run` workflow on `go-cutover`. The activation change starts it, because it changes `implementations/tooling/release/`.
3. To run it again, start the workflow manually on `go-cutover`. Give the activation commit as `source-sha`, and give the proposed tag as `tag`.
4. Make sure that `build`, `attest`, and `admit` passed. `build-sdl` and `verify-sdl` refuse a tree that still contains runtime source.

The dry run has no publication job and no permission to write contents.

### Install the publisher

Do these steps in a second change, after the dry run passes.

1. Replace `.github/workflows/go-release.yml` with the prepared file. Install the other prepared workflows and the Release Please settings from `implementations/tooling/release/`.
2. Set the first Go version and the reviewed `bootstrap-sha`.
3. Make sure that every required check passed for this commit.

The prepared workflow builds and admits the release again on `main` before it publishes.

### Verify before publication

Compare the admitted subjects with this list.

| Subject | Identity |
| --- | --- |
| Go module | `github.com/OpenRAE/rae/implementations/go` at the selected version |
| Git tag | `implementations/go/v<version>`, at the admitted commit |
| Source archive | `rae-<version>-source.tar.gz` |
| Executable archive | `raes-mcp-<version>-linux-amd64.tar.gz` |
| Bills of materials | One `.cdx.json` file for each archive |
| Build inventory | `build-inventory.json` |
| Evidence index | `release-evidence-index.json` |

### Publish and verify

1. Approve the release through the protected publisher. It creates the tag only after admission and asset readback.
2. Compare each published digest with the admitted digest.
3. Resolve the module at its exact version in a clean module cache.
4. Install `raes-mcp` from the published archive. Do an SDL compilation and a plan through the protocol.
5. Build the public documentation, and follow the published installation instructions.
6. Publish the new references for the known consumers.

### Stop

Stop when a check fails or its result is absent.
Stop when a source, module, contract, or artifact digest differs from its recorded value.
Stop when an installation is incomplete or a comparison has a difference without an approved record.
Do not weaken a check to continue.

### Resume

Resume from the last verified step.
Confirm the source commit first, and repeat each check that the correction can affect.
Use a new output directory for a new build.
To repair publication, rerun the failed publisher job with the original admitted artifacts.
Do not rebuild those artifacts.

### Rollback

- **Before publication:** revert the activation change in a new commit. The previous branch commit and the Python release stay in service. Delete only the incomplete private output of the failed attempt.
- **After publication:** keep the tag and every published file. Direct consumers to their previous verified reference. Publish the correction under a new version.

Never move or rewrite a published tag.
A runtime failure does not change an SDL release.

## Versions

| Item | Version |
| --- | --- |
| First release that carries the notice | The first `raes` release after 11.0.2 that contains the record |
| Removal eligibility | One release carries the notice |
| First release without the Python distribution | The release that contains the cutover |

## Publishers after the cutover

| Repository | Publishes |
| --- | --- |
| `OpenRAE/runtime` | The `raes` executable and the control-plane HTTP API |
| `OpenRAE/sdl` | The `raes-mcp` server, the public Go modules, the OpenRAE SDL, and the published contracts |

Each artifact has one publisher.

## Surfaces that stay

The Go release keeps these surfaces and their machine-readable behavior:

- the OpenRAE SDL and the published contracts in `contracts/schemas/`;
- the `raes` command: its commands, flags, exit codes, and JSON output;
- the `raes-mcp` server: its tools and their payloads;
- the control-plane HTTP API: its routes, payloads, and status codes.

Diagnostic codes and their locations stay the same. Help text and other free
text can change.

## Python import API

The Python import API has no Python replacement. This includes each module of
the `raes` and `raes_*` packages, for example `raes.parse_sdl_file`. Code that
imports these packages must use the `raes` command, the `raes-mcp` server, or
the HTTP API. Go code can use the [public Go modules](../public/guides/go.md) that issue #1825 defines.

## Control-plane stores

The Go runtime in `OpenRAE/runtime` does not read the control-plane stores that the Python runtime
wrote. A run in a store of the Python runtime does not continue under the Go
runtime.
