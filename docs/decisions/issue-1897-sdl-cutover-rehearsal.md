# SDL cutover rehearsal

Issue [#1897](https://github.com/OpenRAE/sdl/issues/1897) rehearses the SDL cutover.
This record gives the values that the rehearsal observed on 2026-12-23.
It does not publish a release or activate a check.
The [SDL activation runbook](../migration/go-cutover.md#sdl-activation-runbook) gives the steps for #1804.

## Candidate

| Item | Value |
| --- | --- |
| Rehearsed commit | `2f3be8f2ba0282b1088f2e55fbfab89088688672` |
| Git tree | `4c3b91f4124453bbd902e59aaf078081bf99242f` |
| Extraction baseline | `67d84de8d17366c0b25d124ef85662d6ccd7f2bf` |
| Module path | `github.com/OpenRAE/rae/implementations/go` |
| Module version | None. #1804 selects the first version. |
| Toolchain | Go 1.27.5 on Linux amd64 |

The rehearsed commit comes before the commit that adds this record.
Later documentation changes do not change the staged source.
CI checks the pull-request commit.

## Artifact identities

`releaseevidence stage-sdl` admitted the source and wrote these files.

| Artifact | SHA-256 |
| --- | --- |
| `sdl-source.tar.gz`, 19,100,499 bytes, 9,554 files | `e59c60f9d43491724282a68c256059485b67c58ec8bdedc0dc7b1ce64275789b` |
| `sdl-stage.json` | `589cb74cda72d7955556e04d87e81206504c7ce45695cab9205a5caaa920bf1d` |
| `raes-mcp` | `0934fbd41967e6c6dbb5b7bf662dc8026bfa69c17b4789407d8e186e4e829c5d` |
| `sdl/sdl.mod` | `00bddcdc66b89540898adb0b719f36e06c8679fc07f6da3b511de245e4e6b743` |
| `sdl/sdl.sum` | `7513e4888f0e8811bfc52932cc11a5d9bac00e6edf17a6fa789f737930515e69` |
| `sdl-source.json` | `ee602bc93ee5f1f8aaa473a6bd84758242c5d3a71b93189a3d4609c4f6fc286f` |
| `sdl-checks.json` | `4a5ee3a5bef2f444db6a776f94f841fc81ad1271f9caa713b52a0b5581e62735` |

The `raes-mcp` build used `CGO_ENABLED=0`, `-trimpath`, and `-buildvcs=false`.
The staged source and the combined checkout gave the same bytes.
Some checks below ran on earlier commits of this pull request.
Their staged archives have the same digest as the archive in the table.

## Contract bundle identities

| Bundle | Identity |
| --- | --- |
| `contracts/` | Git tree `2b565777e0821ec578a6ab99d189688f0ba59ad4` |
| `contracts/schemas/` | Git tree `9139e422d0e139b3db66056d38a4e27182d806b2` |
| `contracts/profiles/` | Git tree `3adafc3ba29b7eecc3981c2066d8b4f111903e47` |
| `contracts/fixtures/` | Git tree `c99dfe0b0fc6f79049dbe1cfe8c28e79c6f4b6e9` |
| `specs/` | Git tree `e4d1704b7011c3ff2c80de1e1d81fabbc499d399` |
| Embedded contract corpus | Git tree `7f7070612d44de331f0d02b96d0c531a4cdf794d` |
| `contracts/schema-publication-manifest.json` | SHA-256 `83638b498b02168d7783843179e1a6058b42fc9c304a5fa2ba95407d626bcddd` |

The staged `contracts/`, `specs/`, and embedded corpus have the same bytes as the checkout.
`contractgen -check` and `tools/check_generated_schemas.py` found no difference.

## Results

| Check | Result |
| --- | --- |
| `make go-sdl-staging` | Source, dependencies, build, and vet passed |
| Module graph of the staged source | No runtime, PostgreSQL, Temporal, or SQLite module |
| `candidate.sh` on the staged source | The installation, one compilation, one plan, the external consumer, and the tests of all packages passed |
| `raes-mcp` from both builds, 7,214 recorded MCP requests | No difference in responses, error flags, tool list, or exit status |
| Consumer fixture at its recorded version | Passed |
| Consumer fixture against the staged module | Passed |
| Go library example against the staged module | Exit statuses 0, 1, and 2 as documented |
| Quickstart validation command | Printed `validate: success` |
| Documentation build | Passed |
| `build-sdl` on this combined tree | Refused with `sdl-source-inventory-mismatch`, as designed |

The recorded requests include accepted and refused calls to `sdl_compile` and `sdl_plan`.
The frozen Python implementation supplied the expected results for those requests.

The consumer fixture records module version `v0.0.0-20261106082434-344eb3dbed56`.
A temporary copy used a local `replace` to select the staged module.
That copy is not release evidence.

### Tests in the staged module

`implementations/tooling/release/sdl/candidate.sh` makes a checkout that has the staged module in place of the combined module.
That checkout contains no runtime source, runtime service, or migration harness.
Every package test passed there.
Four cases did not run, because CI supplies their solver or independent oracle.
The `sdl-candidate` job runs the same script on a new runner with an empty module cache.

## Golden corpus comparison

The first comparison is Python with the combined Go build.
`parity-inputs` and `parity-corpus` do it in CI for the complete corpus.

The second comparison is the combined Go build with the staged SDL source.
The compiled packages are the same. The 59 SDL packages and their dependencies are 130 packages with equal build identities.
Thus, a corpus result for the combined build applies to the same compiled SDL packages in the staged module.
The sorted package, version, and build identity list has SHA-256 `0a7afe4e16831093111660ff8c5fb0532caa3fb047bf687b6ff87210fdf41131`.
The two lists have no difference.

| Corpus family | Cases | Selection |
| --- | --- | --- |
| Schema validation | 16,033 | SDL |
| MCP tools | 7,214 | SDL. The rehearsal also replayed each case on both servers. |
| MCP registry | 1 | SDL |
| Canonical encoding | 782 | SDL |
| Primitives | 452 | SDL |
| Shared values | 279 | SDL |
| Random streams | 19 | SDL |
| Language, processor, and conformance commands | 2,784 | SDL packages. The combined `raes` command runs them. |
| Runtime store commands | 22 | Excluded. The runtime owns them. |
| Root command and command registry | 11 | Excluded. The runtime composes the `raes` command. |
| HTTP requests, registry, and traces | 725 | Excluded. The runtime owns the HTTP API. |

The SDL selection has 27,564 of the 28,322 cases.
#1872 removes the comparison.

## Findings

| Finding | Repair or required step |
| --- | --- |
| The prepared release workflow lacked the checkouts and the sandbox that `build-sdl` and `verify-sdl` need. | The prepared workflow now has them. |
| The runbook replaced the dry-run workflow before it used that workflow. | The runbook now runs the dry run before it installs the publisher. |
| CI did not install or test the SDL candidate. | The `sdl-candidate` job is a required check. |
| GitHub refused the attestation in [two](https://github.com/OpenRAE/sdl/actions/runs/50370470228) [dry runs](https://github.com/OpenRAE/sdl/actions/runs/50407167557). The provenance put the repository, path, and branch in one field. | Both release workflows now write the three fields separately. |
| A conformance test used all of its commit budget in the [latest dry run](https://github.com/OpenRAE/sdl/actions/runs/51119966981). | The test fixture now sets explicit budgets. Product budgets did not change. |
| Tests in `processor` read three fixtures below `implementations/python/`. | The runbook moves the fixtures before it removes Python. |
| `TestFormalAdaptersPinTheirReferenceSources` in `cmd/researchobserve` reads Python source files. | The runbook makes the research recordings current before it removes Python. |

## Evidence that is not available

| Evidence | Reason | Effect |
| --- | --- | --- |
| Release admission of the SDL artifacts | Admission refuses a tree that contains runtime source | #1804 must admit the activated tree |
| Accepted attestation with the corrected provenance | The dry run starts only from a protected branch | The next `go-cutover` dry run must pass |
| Installation with an empty module cache | The local checks used the shared module cache | `sdl-candidate` must pass for the pull request |
| Published module and archive installation | No SDL release exists | #1804 must verify it after publication |
| Complete Python-to-Go comparison | The complete corpus runs only in CI | `parity-inputs` and `parity-corpus` must pass for the pull request |

An absent, skipped, or cancelled check is not a pass.

## Consumer references

The [public API mapping](issue-1825-public-go-api.md#consumer-and-dependency-mapping) gives the operations that each consumer uses.
The old references come from the consumer repositories on 2026-12-23.

| Consumer | Old reference | New reference |
| --- | --- | --- |
| Environment packs, `main` at `3e0b31aaa4733a17908b5c297a0cc766435f424f` | Python `raes` 0.15.0 in `uv.lock` | Go module at the first SDL version |
| LilRAE, `main` at `e6a33fddbd4aafc220f2c5b5546fe840334f1aa5` | Python `raes` 11.0.0 in `uv.lock` | Go module at the first SDL version |
| LilRAE, `dev` at `3e19d898d942db9f5be4063a1d8cec21dd0689ba` | Python `raes` 12.0.0 in `uv.lock` | Go module at the first SDL version |
| Coldlight | Not available. The repository was not readable. | Go module at the first SDL version |
| Reference runtime, `dev` at `bdb0e10c0590532b0a3c27ba0c671d9b71d425ef` | Go module `v0.0.0-20261219173708-94bda4061fb7` | Go module at the first SDL version |

Each consumer changes its reference in its own repository.
An SDL release does not wait for those changes.

## Source changes

The [change inventory](issue-1897-sdl-change-inventory.json) lists every repository path that changed from the baseline to the rehearsed commit.
It records 407 paths: 105 additions, 270 changes, 24 deletions, and 8 renames.
Each entry gives the Git modes, the blob identities, and the class.
The `staged` field shows that the SDL source archive contains the path.

Generated files and fixtures are separate classes.
The archive takes `go.mod` and `go.sum` from `sdl.mod` and `sdl.sum`.
This record and the inventory are later additions.

## Recovery operations

The rehearsal did the source staging, the refusal of an unready tree, and a new build in a new directory.
It did not do a publication, a publisher rerun, or a rollback.
The runbook and the [release reference](../explain/reference/go-release.md) define those operations.
