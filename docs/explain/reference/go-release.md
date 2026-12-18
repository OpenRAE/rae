# Native artifact tooling

The Go release command prepares the SDL module and its `raes-mcp` executable.
The Python release remains active until issue #1804.
[ADR-107](../../decisions/adrs/adr-107-artifact-promotion-and-release-admission.md) defines admission and publication authority.
The [design](../../decisions/issue-1802-go-release-design.md) defines the artifact and evidence contracts.
The [case inventory](go-release-case-inventory.md) records reference coverage and Python-specific exclusions.

## Commands and inputs

Build the tooling command from the protected workflow revision:

```sh
go -C implementations/tooling/go build -trimpath -o /tmp/releaseevidence ./cmd/releaseevidence
```

`releaseevidence build` accepts these flags:

| Flag | Meaning |
| --- | --- |
| `--repo-root` | Trusted tooling, release profile and policy checkout |
| `--candidate-root` | Git repository containing the candidate object; defaults to `--repo-root` |
| `--source-sha` | Exact 40-character candidate commit SHA |
| `--release-tag` | `implementations/go/v0.MINOR.PATCH` or `implementations/go/v1.MINOR.PATCH` |
| `--release-id` | Numeric GitHub Release ID; absent for a dry run |
| `--distribution-dir` | New output directory whose parent exists |
| `--evidence-dir` | New evidence directory whose parent exists |

The command reads only the named GitHub context fields: repository, workflow ref, workflow SHA, run ID and attempt.
The candidate SHA comes from `--source-sha`.
The workflow resolves it independently and requires it to belong to the protected workflow history.
The builder archives Git objects at that SHA; uncommitted candidate files do not supply source bytes.

The sole release target is Linux amd64, with CGO disabled and the reviewed Go toolchain.
The hosted workflow uses `ubuntu-24.04`.
Other development profiles do not establish release support.
The executable uses the tag's version through its linker setting.
Its MCP handshake must report that version.

The build produces two archives, two CycloneDX 1.6 SBOMs, `build-inventory.json` and `release-evidence-index.json`.
The binary archive includes the executable, project license and upstream license and notice texts.
The source archive includes the current product module, its embedded corpus, contracts, specifications and project notices.
A separate extraction must reproduce the executable byte for byte.
The executable extracted from the binary archive must pass real MCP initialization, tool-list and tool-call checks.

The smoke runs in a Bubblewrap sandbox with private filesystem and process namespaces.
Only the executable is mounted from the host, read-only.
Missing or unavailable isolation causes refusal; there is no direct-execution fallback.

`releaseevidence verify` accepts the same source, tag, Release ID and output-directory selectors.
It uses `/usr/bin/gh attestation verify` from the hosted runner.
It requires authenticated provenance for all six files, including the index.
The expected candidate SHA, workflow revision and current run remain separate values.
The certificate identifies the protected workflow revision; the signed SLSA predicate binds the candidate and run.

`--emit-subjects PATH` applies only to verification.
The path must be new, and its parent must exist without symbolic links.
Complete admission creates one atomic `assets=JSON` line with all six names, sizes and digests.
A refusal creates no handoff and returns status 1.
Usage errors return 2; unexpected defects return 70 without internal diagnostics.
An existing handoff is never replaced.

Evidence documents are limited to 4 MiB each, verifier output to 1 MiB and artifacts to 512 MiB each.
JSON has a nesting limit of 512 and the shared limit of 4,300 integer digits.
The verifier has a 120-second deadline; each Go subprocess has a ten-minute deadline, and the MCP smoke has 30 seconds.
Links, special files, undeclared output files, missing subjects and ambiguous verifier results cause refusal.

## Protected dry run

`.github/workflows/go-release.yml` provides a dry run on `main` or `go-cutover`.
Changes to the native workflow or release tooling trigger it after merge to `go-cutover`.
This protected push route makes the first observation possible before the workflow reaches the default branch.
The manual route uses `workflow_dispatch`, subject to GitHub's [default-branch availability rule](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#workflow_dispatch).
An empty source input selects the protected workflow commit.
The tag input labels the evidence; it creates no Git tag or GitHub Release.

The workflow calls canonical verification for the exact candidate.
It builds in a read-only job, signs in a separate attester and admits with protected tooling and policy.
The candidate never executes with signing or publication authority.
The dry run has no publication job.
Its Actions artifacts expire after seven days.

The existing locked Python bootstrap installs Go for this preparation workflow.
The build job installs the existing distribution-provided Bubblewrap capability and verifies that its namespaces work.
Issue #1804 replaces that first-start dependency when it activates the Go path.
Local fixtures test verifier behavior; they do not prove a real signature or grant admission authority.
The protected hosted dry run supplies that observation after the workflow is available on its protected branch.

## Prepared production files

`implementations/tooling/release/` contains the production workflow and Release Please settings for #1804.
They are preparation files, not active workflows.
Activation installs the reusable Go build and publisher workflows and replaces the root release workflow and settings together.
The parent invokes the existing Release Please adapter with `--native`.

The initial manifest is empty.
The coordinated launch must select its first independent Go version and configure the reviewed `bootstrap-sha` before the adapter can create its first release PR.
The Python `v12` history does not allocate that version.
Subdirectory tags publish `github.com/OpenRAE/rae/implementations/go`; major versions above 1 require a separate module-path decision.

Release Please creates a draft bound to its exact source SHA and numeric Release ID.
`force-tag-creation` stays false: a Go module tag makes source available to module consumers.
The publisher creates that tag only after admission and successful asset readback.
It accepts an existing tag only when its fully dereferenced commit matches the admitted source.
A failed reference listing never establishes absence.

Only the checkout-free publisher has `contents: write`.
It downloads the admitted original bytes, rehashes all six files, checks the bound Release ID and reconciles every destination asset.
It never builds or executes downloaded artifacts.
Different retained bytes, changed tags, changed release identities and uncertain API responses stop publication.
It never overwrites an asset.

For recovery, rerun the failed publisher job in the original workflow run while its artifacts remain available.
Matching retained bytes discharge work already done; partial matching releases upload only missing files.
Do not rebuild to repair publication or substitute a new run's evidence for the original handoff.
After artifact expiry, stop and resolve the release identity and retention condition before another release attempt.

The runtime repository owns its composed `raes` executable and module.
Issue #1895 supplies that publisher and its exact SDL dependency.
This SDL workflow publishes no runtime artifact and transfers no files to that repository.

The active Python wheel and sdist conformance and version checks also use OS isolation.
A sparse protected checkout supplies their shared shell helper.
The workflow captures the admitted interpreter prefix before installing a candidate.
The sandbox mounts that prefix and the installed environment read-only.
Report output returns through the parent's stdout file; the next check reads that report read-only.
