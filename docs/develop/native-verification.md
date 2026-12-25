# Native verification command reference

The Go tooling module owns the verification graph of this repository ([ADR-127](../decisions/adrs/adr-127-go-native-verification-graph.md)).
The [design](../decisions/issue-1801-verification-entrypoints-design.md) maps each gate to its owner.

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

An added file has a size limit of 500 KiB.
The metadata in `implementations/architecture-api/` and `implementations/architecture.json` has no such limit.
License evidence JSON has a limit of 2 MiB.
Other hygiene and secret checks still apply.

Supplier texts under `implementations/tooling/licenses/notices/` keep their exact bytes, because the license inventory binds their digests.
For these texts, hygiene omits the space and final newline checks. It also accepts a heading line of seven equal signs.
Other hygiene and secret checks still apply.

Native hygiene is read-only.
It fails on formatting defects and does not correct them.
Correct the reported file and stage it again.
The command never overwrites unstaged changes or stages files itself.
Links, special files, unreadable inputs, and exceeded limits fail.

The per-file limit is 16 MiB, the total limit is 512 MiB, and the file-count limit is 100,000.
JSON also has a 512-level nesting limit and a 4,300-digit integer limit.

`docs-prose` uses the existing protected-record authorities and the locked Vale and STE tools.
Protected paths remain visible for manual source review.
New maintained passages in protected records still need the style guide's explicit stdin checks.

For `docs-prose`, `-staged` selects index filenames and checks their working-tree prose.
The checkout contains no maintained reStructuredText source, and the lane refuses a selected `.rst` file.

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
| `parity-corpus` | Comparison of the Go SDL with the recorded results of the removed Python implementation. |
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

Full test, qualification, proof, fuzz, mutation, and static verification lanes require the existing hosted-runner context.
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

The canonical workflow runs `native-graph` as a required job.
It installs Go from the reviewed bootstrap revision, then checks out the exact candidate.
The native static graph executes after that checkout.
Its stage report stays in the existing GitHub Actions artifact store for one day.
The aggregate gate refuses failed, cancelled, or skipped native verification.
This job also runs the locked Gitleaks regression with an explicit scanner binary.

## Hook setup

`implementations/tooling/hooks/pre-commit` is the commit hook.
It snapshots the index selected by Git, including an alternate index.
It then clears repository overrides and invokes the explicitly rooted graph.
The hook needs a verifier built from a reviewed revision on `PATH`.
It does not compile mutable working-tree source.

Provision Gitleaks and its configuration from that same reviewed revision, outside the candidate checkout.
Set absolute `RAES_HOOK_GITLEAKS_BINARY` and `RAES_HOOK_GITLEAKS_CONFIG` paths.
Alternatively, record those paths in local Git settings `raes.hookGitleaksBinary` and `raes.hookGitleaksConfig`.
The hook ignores Git includes and refuses missing inputs, candidate paths, and symbolic links.
It never acquires tools or loads active scanner policy from candidate authorities.
Candidate configuration and lock changes remain scan inputs.

The [development container](../explain/development-container.md) builds the verifier and installs the hook.
Its setup keeps another commit hook and a custom `core.hooksPath` unchanged.
Direct worktree hygiene and CI use the admitted installer.

The hook performs only hygiene and secret checks.
It does not run tests, policy, or lint.

## Required checks

Merge-queue policy permits an absent job condition or the exact `always()` expression for required producers.
The policy check rejects conditions that could skip a merge group.

The Go CodeQL job analyzes both Go modules and fails when its result has a finding.
The CodeQL publisher analyzes the workflows and the JavaScript release adapter.
The distribution job installs `raes-mcp` and an external consumer from the committed module.
It starts with an empty module cache and does an SDL compilation and a plan.
The supply-chain job scans the lock of each Go module.

`implementations/tooling/branch-merge-policy.json` records the required checks.
An administrator changes the matching repository rules.

## SDL and runtime ownership

Each repository uses its own checkout root and complete architecture module model.
The graph discovers modules from that model.
Each modeled module reaches build, dependency, lint, test, coverage, and vulnerability checks.

`make go-verify-sdl` runs static verification, tests, fuzzing, vulnerability scanning, and documentation checks.
Supply `GO_VERIFY_ARGS` with an explicit `-output-dir` for scanner evidence.
Canonical CI also has separate proof, qualification, regression, and admitted mutation producers.

No normal invocation needs a sibling checkout, `go.work`, or local `replace` directive.
The migration comparison stays in this repository until #1872 removes it.

`implementations/tooling/release/sdl-checks.json` gives one owner to each check, Go test group, and evidence producer.
`TestSDLGateOwnership` and `TestSDLTestGroupOwnership` compare this record with the workflows and the architecture model.

`make go-sdl-staging` builds the committed SDL source that the release archive contains.
`implementations/tooling/release/sdl-source.json` selects that source.
Commit the changes before you run this target, because it reads the `HEAD` commit.

No SDL build, test, check, or release step downloads or needs a runtime.
Each runtime owns the tests of its use of the public SDL packages.
