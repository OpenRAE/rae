# Native verification command reference

The Go graph is a candidate for the #1804 cutover.
The active Python graph and installed hook remain enforced.
The [design](../decisions/issue-1801-verification-entrypoints-design.md) maps current gates to native owners.

## Prerequisites

Use the Go version in `implementations/tooling/go/go.mod`.
Keep `GOTOOLCHAIN=local`, `GOENV=off`, and `GOWORK=off`.
Use the repository's admitted development tools and existing host setup.
Do not install an unverified bootstrap or change the artifact lock to bypass admission.

Build the command from the repository root:

```sh
export GOENV=off GOWORK=off GOTOOLCHAIN=local
go -C implementations/tooling/go build -mod=readonly -o /tmp/goverify ./cmd/goverify
```

The examples below use that binary.
Replace `/tmp/goverify` with its actual local path.
The command writes one JSON report to standard output.
Each stage records status, exit code, duration, and native findings when available.
Raw child output is excluded from that report.
A failed or unavailable check returns a nonzero exit code.

## Local commands

```sh
/tmp/goverify verify-changed -repo-root "$PWD"
/tmp/goverify verify-fast-feedback -repo-root "$PWD" -trusted-checkout
/tmp/goverify hygiene -repo-root "$PWD" AGENTS.md Makefile
/tmp/goverify hygiene -repo-root "$PWD" -staged
/tmp/goverify docs-prose -repo-root "$PWD" docs/develop/native-verification.md
```

`-trusted-checkout` permits exact tests selected from changed Go test files.
Go can execute package initialization and `TestMain` before a selected test.
Use that option only for a trusted checkout.
Missing or uncertain selection starts no full test suite.
`hook-pre-push` and `verify-completion` use the same targeted route.

Hygiene accepts explicit paths, `-staged`, `-base-rev`, or `-all-files`.
These are separate selection modes.
The staged route reads one immutable index tree.
Other routes read selected working-tree files.
Files under `research/` retain the existing exclusion.
Private-key fixture exclusions do not exempt files from Gitleaks.

The added-file size check retains the base branch's metadata exemptions.
These cover `implementations/architecture-api/`, `implementations/architecture.json`, and `implementations/go/runtime/httpapi/openapi.json`.
License evidence JSON has a limit of 2 MiB.
Other hygiene and secret checks still apply.

Supplier texts under `implementations/tooling/licenses/notices/` keep their exact bytes, because the license inventory binds their digests.
For these texts, hygiene omits the space and final newline checks. It also accepts a heading line of seven equal signs.
Other hygiene and secret checks still apply.

Native hygiene is read-only.
It fails on formatting defects instead of applying the retained tools' automatic edits.
Correct the reported file and stage it again.
The command never overwrites unstaged changes or stages files itself.
Links, special files, unreadable inputs, and exceeded limits fail.

The per-file limit is 16 MiB, the total limit is 512 MiB, and the file-count limit is 100,000.
JSON also has a 512-level nesting limit and the reference's 4,300-digit integer limit.
The nesting limit is stricter than the retained decoder limit.

`docs-prose` uses the existing protected-record authorities and the locked Vale and STE tools.
Protected paths remain visible for manual source review.
New maintained passages in protected records still need the style guide's explicit stdin checks.

For `docs-prose`, `-staged` selects index filenames and checks their working-tree prose, as the retained lane does.
The checkout contains no maintained reStructuredText source.
A selected `.rst` file requires the retained Docutils adapter and fails the native lane.
The public site's retained Python examples stay under their existing owner until the guide migration.

The `go-hygiene`, `go-policy`, `go-lint`, and `go-contracts` Make targets call the matching lanes.
`make go-verify-changed` runs targeted feedback.
Set `GO_LOCAL_TRUST=-trusted-checkout` to permit selected tests.
`GO_VERIFY_ARGS` passes explicit command options from the local operator.
Do not populate it from an event, filename list, or other untrusted text.

The `policy`, `contracts`, and `verify` lanes require the existing research observer.
Supply its absolute `-observer-path` and independently bound `-observer-sha256`.
The observer is the product module's `cmd/researchobserve` command.
Build it from the revision under verification.

Formal replay also requires an admitted solver through `-solver-path` and `-solver-sha256`.
Take the solver identity from the reviewed installation, not candidate evidence.
The native CI job provisions both inputs and passes their identities explicitly.

## Hosted verification lanes

| Lane | Behavior |
| --- | --- |
| `verify`, `verify-static-lane` | Complete modeled-module static checks, hygiene, contracts, governance, and research checks. |
| `tests`, `verify-tests`, `verify-tests-lane`, `verify-shard` | Complete modeled-module test, contract, consumer, race, and coverage checks. Canonical CI continues to own group partitioning. |
| `integration`, `verify-integration-lane` | Existing Temporal replay, delivery, process-loss, and PostgreSQL cases with required live fixtures. |
| `fuzz`, `mutation` | Existing bounded native lanes. Mutation remains restricted to admitted promotion events. |
| `contracts` | Generated contracts, publication, JSON, vocabulary, and research checks. |
| `policy` | Governance, branch merge policy, Conftest self-verification, semantic coverage, claims, and example-library checks. |
| `lint` | Complete modeled-module golangci-lint and repository analyzer checks. |
| `docs`, `docs-local`, `docs-links` | Existing native site build and link checks. |
| `osv_scan` | Every modeled Go module's lock, with `-output-dir` for retained scanner reports. |
| `local-installation-qualification`, `proof-input-qualification` | Existing named qualification tests, with `-output-dir` for evidence. |
| `participant-opacity-proof` | Built `prooftool proof check`; use `-output-dir` and pass bound inputs after `--`. |
| `participant-crossing-machine-check` | Built `researchcapture crossing`; use `-output-dir` and pass source and tool identities after `--`. |
| `verify-coverage-reduce` | Existing native package, statement, execution-data, and coverage-floor checks. |
| `shard-plan`, `verify-shards` | Existing bounded JSON partition protocol on standard input. |
| `latency` | Existing read-only latency summary on standard input. |

Full test, integration, qualification, proof, fuzz, mutation, and static verification lanes require the existing hosted-runner context.
Run only targeted tests locally.
The environment markers permit dispatch; they do not authenticate or sandbox repository code.

Coverage reduction takes these explicit inputs:

```sh
/tmp/goverify verify-coverage-reduce -repo-root "$PWD" \
  -module implementations/tooling/go -group-count 2 \
  -evidence-dir "$RUNNER_TEMP" -source-sha "$VERIFIED_SOURCE_SHA"
```

The artifact directory retains the canonical `go-shards` and execution-coverage layout.
The group count comes from the producer configuration.
The source SHA is the verified candidate identity.
Missing or unexpected groups, packages, statements, counters, or required execution data fail.
Each module retains its 90% statement-coverage floor.

Proof, crossing, qualification, and vulnerability lanes retain evidence under the requested output directory.
Each invocation creates a new private report directory.
The stage's `artifacts` field names its report.
A previous invocation's report cannot satisfy the current check.

Proof-input qualification requires an empty `not_run_cases` object and a passed real-proof preflight.
Its `passed_cases` list must include `T11-egress-denied-admission`.
The lane rejects incomplete reports even when the qualification test passes.

The canonical workflow runs `native-graph` as an additional required job.
It installs Go from the reviewed bootstrap revision, then checks out the exact candidate.
The native static graph executes after that checkout.
Its stage report stays in the existing GitHub Actions artifact store for one day.
The aggregate gate refuses failed, cancelled, or skipped native verification.
This job also runs the locked Gitleaks regression with an explicit scanner binary.

## Hook and cutover boundary

`implementations/tooling/hooks/pre-commit` is the prepared native hook.
It snapshots the index selected by Git, including an alternate index.
It then clears repository overrides and invokes the explicitly rooted graph.
Activation must provision a verifier built from a reviewed revision on `PATH`.
The hook does not compile mutable working-tree source.

Provision Gitleaks and its configuration from that same reviewed revision, outside the candidate checkout.
Set absolute `RAES_HOOK_GITLEAKS_BINARY` and `RAES_HOOK_GITLEAKS_CONFIG` paths.
Alternatively, record those paths in local Git settings `raes.hookGitleaksBinary` and `raes.hookGitleaksConfig`.
The hook ignores Git includes and refuses missing inputs, candidate paths, and symbolic links.
It never acquires tools or loads active scanner policy from candidate authorities.
Candidate configuration and lock changes remain scan inputs.

The retained Python commit hook keeps its established scanner installation route.
The external provisioning requirement applies only to the prepared native hook.
Direct worktree hygiene and CI retain the existing admitted installer route.

Retained Python hygiene rejects links, linked parents, and special files before checks.
Its existing tools receive bounded private copies.
Formatting fixes return through held regular-file descriptors without changing the Git index.

The prepared native hook performs only hygiene and secret checks.
It does not run tests, policy, or lint.
This issue does not install it or replace `.pre-commit-config.yaml`.

Merge-queue policy permits an absent job condition or the exact `always()` expression for required producers.
Both validators reject conditions that could skip a merge group.

The commented commands in `.ground-control.yaml` are prepared activation values.
Issue #1804 changes the active commands, installed hook, and required-check settings together.
The bootstrap owner must preserve user hooks and `core.hooksPath` during activation.
The first Python-free toolchain bootstrap retains its separate approved design boundary.

Actions CodeQL, Python CodeQL, GitGuardian, CPython compatibility, and supply-chain producers remain in force.
Go CodeQL, native coverage, and the native vulnerability lane provide their existing Go evidence.
Issue #1802 prepares native distribution and release qualification.
No native distribution check is approved as a CPython replacement by this issue.
Issue #1804 owns that decision.

## SDL and runtime ownership

Each repository uses its own checkout root and complete architecture module model.
The graph discovers modules from that model.
Each modeled module reaches build, dependency, lint, test, coverage, and vulnerability checks.

`make go-verify-sdl` prepares static verification, tests, fuzzing, vulnerability scanning, and documentation checks.
`make go-verify-runtime` prepares the common checks and live integration checks.
Supply `GO_VERIFY_ARGS` with an explicit `-output-dir` for scanner evidence.
Both targets check the complete model in the current checkout.
Canonical CI also retains its separate proof, qualification, regression, and admitted mutation producers.

No normal invocation needs a sibling checkout, `go.work`, or local `replace` directive.
Issues #1895 and #1896 adapt the runtime and SDL configurations at the split.
Migration comparison remains under one temporary owner in this repository until #1872.

`implementations/tooling/release/sdl-checks.json` gives one owner to each check, Go test group, and evidence producer.
`TestSDLGateOwnership` and `TestSDLTestGroupOwnership` compare this record with the workflows and the architecture model.

`make go-sdl-staging` builds the committed SDL source without runtime source, runtime modules, services, or Python.
`implementations/tooling/release/sdl-source.json` selects that source for the staging build and for the release archive.
Commit the changes before you run this target, because it reads the `HEAD` commit.

The `sdl-candidate` job in the canonical workflow admits the same source on a new runner.
It replaces the combined module with that source and starts with an empty module cache.
It installs `raes-mcp`, does an SDL compilation and a plan, builds an external consumer, and runs every test of the module.
The job uses no runtime source, service, observer, or result. #1804 removes the job when it activates the source.

No SDL build, test, check, or release step downloads or needs a runtime.
Each runtime owns the tests of its use of the public SDL packages.
