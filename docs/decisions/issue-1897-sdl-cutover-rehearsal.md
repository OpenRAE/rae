# SDL cutover rehearsal

Issue [#1897](https://github.com/OpenRAE/sdl/issues/1897) rehearses the SDL cutover.
This record gives the values that the rehearsal observed on 2026-12-23.
It does not publish a release or activate a check.
The [SDL activation runbook](../migration/go-cutover.md#sdl-activation-runbook) gives the steps for #1804.

## Candidate

| Item | Value |
| --- | --- |
| Rehearsed commit | `e27f7994661601e58cc2ab792aa1064d3f9e2012` |
| Git tree | `0ea03cb8e6f094c62a661ed0ed5a536df5b85c0c` |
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
| `sdl-stage.json` | `6513e130e31a9dbdb094fb3e25d8bc15e8c392e89026f9a64d9605d448f8caa2` |
| `raes-mcp` | `0934fbd41967e6c6dbb5b7bf662dc8026bfa69c17b4789407d8e186e4e829c5d` |
| `sdl/sdl.mod` | `00bddcdc66b89540898adb0b719f36e06c8679fc07f6da3b511de245e4e6b743` |
| `sdl/sdl.sum` | `7513e4888f0e8811bfc52932cc11a5d9bac00e6edf17a6fa789f737930515e69` |
| `sdl-source.json` | `ee602bc93ee5f1f8aaa473a6bd84758242c5d3a71b93189a3d4609c4f6fc286f` |
| `sdl-checks.json` | `79565ddb8657ca1b0ef74194e73d53bb0bb84faedcee140f8241c93925d09495` |

The `raes-mcp` build used `CGO_ENABLED=0`, `-trimpath`, and `-buildvcs=false`.
The staged source and the combined checkout gave the same bytes.
That build ran at `f628cf4614e4a03d76c4647b465ace304ecdcf91` and `1c480d36f7330822d0557fdfef9871a87e7c9b04`.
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

The rehearsal ran the tests of every package in the staged module.
Some tests read repository files outside the archive, such as `examples/` and `docs/`.
Those tests failed until the rehearsal supplied the files, and then they passed.
Four cases did not run, because CI supplies their solver or independent oracle.

Two groups of tests read files below `implementations/python/`. The findings give them.
The module excludes `internal/parity`, because the migration harness stays outside the SDL product.

## Findings

| Finding | Repair or required step |
| --- | --- |
| GitHub refused the attestation in [two](https://github.com/OpenRAE/sdl/actions/runs/50370470228) [dry runs](https://github.com/OpenRAE/sdl/actions/runs/50407167557). The provenance put the repository, path, and branch in one field. | Both release workflows now write the three fields separately. |
| A conformance test used all of its commit budget in the [latest dry run](https://github.com/OpenRAE/sdl/actions/runs/51119966981). | The test fixture now sets explicit budgets. Product budgets did not change. |
| Tests in `processor` read three fixtures below `implementations/python/`. | The runbook moves the fixtures before it removes Python. |
| `TestFormalAdaptersPinTheirReferenceSources` in `cmd/researchobserve` reads Python source files. | The runbook makes the research recordings current before it removes Python. |

## Evidence that is not available

| Evidence | Reason | Effect |
| --- | --- | --- |
| Release admission of the SDL artifacts | Admission refuses a tree that contains runtime source | #1804 must admit the activated tree |
| Accepted attestation with the corrected provenance | The dry run starts only from a protected branch | The next `go-cutover` dry run must pass |
| Installation with an empty module cache | The local checks used the shared module cache | CI must supply this evidence |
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
It records 404 paths: 102 additions, 270 changes, 24 deletions, and 8 renames.
Each entry gives the Git modes, the blob identities, and the class.
The `staged` field shows that the SDL source archive contains the path.

Generated files and fixtures are separate classes.
The archive takes `go.mod` and `go.sum` from `sdl.mod` and `sdl.sum`.
This record and the inventory are later additions.

## Recovery operations

The rehearsal did the source staging, the refusal of an unready tree, and a new build in a new directory.
It did not do a publication, a publisher rerun, or a rollback.
The runbook and the [release reference](../explain/reference/go-release.md) define those operations.
