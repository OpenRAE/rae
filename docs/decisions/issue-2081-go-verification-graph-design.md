# Go verification graph design

The tooling module owns the graph.
The command `goverify` calls `internal/verification.Run`.
Its input selects a lane and optional comparison base.
It returns ordered stage names, exit status, duration, and findings.
The graph preserves native policy findings and optional unevaluated status.

| Lane | Stages |
| --- | --- |
| `verify-changed`, `verify-fast-feedback` | Read Git changes. Check the diff, changed Go source format, directly changed packages, and local governance. Run exact test names from current changed test files. |
| `policy` | Evaluate native repository, requirement, schema, and vocabulary policy. Keep PR event and built website inputs at their existing callers. |
| `verify` | In CI, run per-module build, tidy diff, dependency verification, pinned golangci-lint, and `raesvet` stages. Run architecture, generated contract, and consumer static checks. |
| `verify-tests` | Run checkout-free contract tests, the pinned consumer tests, race tests, and statement coverage in a separate CI job. The canonical gate also requires regression replay. |
| `fuzz`, `mutation` | In CI, use Go fuzz targets and the locked mutation tool with their existing bounds and configuration. |
| `latency` | Read a GitHub run cohort from standard input. Return the existing summary fields, with the same default and explicit job selectors. |
| `shard-plan`, `verify-shards` | Assign Go package identities by the existing SHA-256 partition rule. Validate the existing manifest shape, identities, version, base revision, bounds, and complete union. |

The architecture model owns the module list.
The external consumer check uses the pinned module.

Full verification, test, fuzz, and mutation lanes require GitHub Actions runner context.
The process must have `CI=true`, `GITHUB_ACTIONS=true`,
`RUNNER_ENVIRONMENT=github-hosted`, and positive run and attempt IDs.
These are the environment values that GitHub supplies to the workflow.
A local invocation with only `CI=true` fails before the graph opens the repository.

The runner context is a dispatch condition. It is not an authentication boundary.
The local lane cannot dispatch those full stages even when CI sets that value.
An unavailable diff permits no test selection.
Empty or unsupported inputs give a reason for CI verification.

Native package tests run from the owning module with the workspace disabled.
The caller supplies the admitted toolchain and test prerequisites.
The product checks require the solver, both oracle files, and the PostgreSQL fixture.
The graph stops product test stages if these inputs are missing.
The current CI package groups and coverage reducer stay authoritative through #1804.

The CI workflow accepts `mutation-base` only on manual dispatch.
Supply the full commit ID of an earlier commit in the history of the candidate.
The workflow rejects other comparison bases before it starts the verification jobs.
It runs the existing changed-line mutation diagnostic with the locked tool and thresholds.
Normal PR and push events keep mutation diagnostics disabled.
Issue #1898 owns the scheduled full-module sweep.

Mutation workers test private module copies.
The test setup receives the source checkout in `RAES_TEST_SOURCE_ROOT`.
It reads repository fixtures from that checkout and executes the compiled mutant.

Both mutation launch paths set `GOFLAGS=-mod=readonly -p=1 -timeout=30m`.
Baseline coverage runs all module packages, one package at a time.
Each package has a 30-minute test timeout.
This bounds resource use during baseline coverage under `GOGC=10`.
Gremlins supplies explicit mutant timeouts, which override the default in `GOFLAGS`.
The two-worker limit, changed-line selection, and numeric mutation thresholds stay unchanged.

Manual CI diagnostics carry the exact mutation ancestor in the dedicated `mutation-base` input.
The admission job verifies that ancestor. Only mutation selection uses it.
Regression replay and other comparisons retain their ordinary base revision.

The runtime race group has a 55-minute package timeout and an 80-minute job budget.
The native product-module race lane uses the same package timeout.
Its tooling-module timeout stays at 20 minutes.
Other CI race groups keep their 40-minute package timeout and 60-minute job budget.
Coverage budgets and every test remain unchanged.

The [Go flag rules](https://pkg.go.dev/cmd/go@go1.27.5#hdr-Environment_variables)
define that precedence.

The separate Phase E job runs the released `grndctl finalize-merged-pr` command.
Its workflow binds a release tag, immutable tag commit, archive digest, and lockfile digest.
The download step alone receives the private release read token, before checkout.
The installation step checks both digests before extraction and disables npm lifecycle scripts.
The finalization step receives the separate GitHub job token.
The CLI validates handoff, waivers, merged revision, final-report provenance, and closure.

Release rotation preserves these boundaries and uses the existing workflow policy checks.

```mermaid
flowchart LR
    Release[Approved private release] -->|archive and pinned lockfile| Download[Token-scoped download]
    Download -->|untrusted bytes| Digest[Digest verification]
    Digest -->|verified package| Install[Script-disabled installation]
    Install -->|released CLI| Finalizer[Ground Control finalizer]
    Checkout[(Merged checkout)] -->|immutable requirement state| Finalizer
    GitHub[(GitHub delivery records)] <-->|handoff, waiver, report, closure| Finalizer
```

The runner temporary directory separates installation from the source checkout.
Digest checks detect changed release bytes before execution.
Scoped tokens limit credential exposure across the download and finalization boundaries.
Release integrity still depends on the reviewed pin and the approved release publisher.
Targeted workflow tests check pin consistency, credential placement, and installation order.
Released-runner replay checks the finalizer against the existing delivery records.

The authorized manual path handles historical human waivers while the Actions-token defect remains in Ground Control #2141.

These changes use the existing private `ciRun.mutateModule` owner and public `verification.Run` entry.
They add no packages, imports, exported identifiers, schemas, or formal artifacts.
The architecture model and ADR-124 therefore need no structural change.

## Data flow and security

```mermaid
flowchart LR
    Caller[Local operator or CI] -->|lane and options| Selection
    subgraph Checkout[Local checkout and Git boundary]
      Git[(Git revisions and worktree)] -->|bounded change records| Selection
      Model[(Go architecture model)] -->|module identities| Selection
      Selection -->|fixed stage and validated arguments| Tools[Go tools and governance]
    end
    Tools -->|verdict and native findings| Report[JSON report]
    Cohort[GitHub job cohort on stdin] -->|bounded JSON| Latency[Latency calculation]
    Latency -->|summary fields| Report
    Source[Checkout event SHA] -->|both Go modules| Scan[Read-only GitHub Actions CodeQL build and scan]
    Scan -->|SARIF only| Artifact[(Same-run GitHub Actions artifact)]
```

| Threat | Control and verification |
| --- | --- |
| A filename becomes an option or recursive package pattern | Resolve the revision to a commit first. Read NUL-delimited paths. Validate paths and form explicit arguments. Test malformed records and recursive patterns. |
| A path escapes the checkout or identifies a special file | Open files under a rooted handle. Admit regular files for parsing. Refuse paths outside the modeled module. Test links and special files. |
| A missing test selector starts a full suite | Admit an exact nonempty test expression. Require CI mode for full suites. Test unavailable comparison and empty selectors. |
| An error reports success or discloses process data | Report exit status separately from a safe reason. Keep native policy findings. Omit raw process output from reports. |
| A PR build obtains publishing authority | Use a separate read-only CodeQL job with locked Go, pinned actions, checkout credentials disabled, and scanning uploads disabled. Store SARIF in the same workflow run. |
| Incomplete test evidence passes coverage | Use successful runs for complete modeled modules and check each module's coverage floor. Retain the incumbent CI group partition and reducer. |

The checkout, host environment, and provisioned tools are trusted for execution.
The workflow gives the build no repository write scope or repository secrets.
No credentials or raw child output enter the report.
The CI marker gates dispatch. It does not sandbox Go test code.

Local named tests require the explicit `-trusted-checkout` option.
The default local lane runs static checks and reports that it skipped test execution.
The option is an assertion by the caller about the source under test.
Go can run package initialization and TestMain before the selected test.

The runner passes a fixed list of tool and fixture environment variables to subprocesses.
Each spawned command has a separate process group.
Cancellation stops the group, including child writers holding a Git output pipe.

Standalone fuzz and mutation lanes check the module inventory before dispatch.
The architecture checker supplies the module inventory rules and scope.
Local selection rejects names shared by an internal and an external test before launch.
CI race and coverage stages disable the Go test result cache.
Race stages run only before a merge into main: on pull requests to main, main and tag pushes, release verification, and manual runs.
Other pull requests, the dev merge queue, and dev and go-cutover pushes run the coverage stages only.

The graph refuses inherited Git repository overrides before it opens the checkout.
Local Go checks resolve each selected package's module.
Its directory and module path must match the architecture model.
A moved or recreated file is selected from its current working-tree path.

CI resolves the comparison base once.
Repository, requirement, and ADR governance use that base at execution time.
The requirement stage calls the native context resolver.
It skips when there is no requirement context, as nox does.
An invalid scope makes the stage fail with its native finding.

The local lane uses the file-local repository policy check set.
The full repository policy check set belongs to the policy and CI lanes.
`TestRequirementFreePolicyUsesNativeContext` checks a change that passes file-local repository policy.
When that checkout has an invalid issue scope, requirement governance must fail.
It reports `requirement-scope-invalid`, and the lane exits with code 1.

The Go tool uses its package graph and test driver.
The retained Python graph owns pytest plugins, node IDs, markers, and Python coverage data.
The current workflow keeps the complete group partition and reducer.
The latency report does not affect a gate.

## Acceptance evidence

### Local proof

`TestVerifyChangedRunsOnlySelectedTests` invokes the production `verification.Run` CLI adapter.
It supplies `verify-changed -trusted-checkout -repo-root <fixture>`.
It lets the command resolve the configured upstream.
The actual `goverify verify-changed` command delegates those arguments directly to `Run`.

The fixture restricts the command's PATH to Git, Go, and gofmt.
It verifies that Python, nox, uv, and pre-commit cannot be found in that PATH.
The same changed-file test must still execute the requested Go test and return its stage evidence.

The fixture tracks `refs/remotes/origin/go-cutover` at its first commit and sets that ref as upstream.
A second commit adds `sample/selected_test.go`, with `TestSelected`.

The working tree is clean. A comparison with HEAD alone sees no change.
The configured upstream remains on the first commit.
The baseline already has `sample/other_test.go`, with `TestOther`.
`TestOther` fails if the runner selects it.

The report begins with change selection, whitespace, Go format, and scoped vet.
It then gives file-local repository policy, requirement governance, and selected tests.
The fixture seeds the accepted repository policy before it adds the test.
The first five stages pass, and requirement governance reports a requirement-free skip.
The exact test passes and the whole lane returns exit code 0.
The separate requirement-scope test checks the failing aggregate verdict.

The report carries each stage status, duration, and findings where the policy returns them.
`TestSelected` writes an isolated fixture marker.
The proof asserts that the marker exists, the selected-tests stage has status `passed`,
and its observed test list has exactly one entry, `TestSelected`.
An execution of `TestOther` would fail this assertion and the lane.
The graph also checks that Go's JSON test stream recorded a run event for each requested test.

Without an observed match, the graph reports the missing selection.

A start event alone cannot prove completion.
A named test must reach a terminal event.
For local results, skipped tests appear in a separate list.
The checkout-free CI stage requires a pass from each named contract test.
The tooling test lane replays that stage against the actual product binaries.

Three negative fixtures each change a file in the selected diff.
A tracked text line ends with whitespace. The whitespace stage fails.

A valid Go function uses noncanonical spacing. The format stage fails.
A changed Go function passes a string to a numeric format verb. The scoped vet stage fails.

Another package with no diff contains the same vet defect.
Its defect cannot fail the scoped vet stage in the positive fixture.
The tests identify each expected failing stage independently of the policy exit.

A second case puts an invalid UTF-8 byte in a changed Git filename.
For that case, the proof asserts the two postconditions separately.
The selected-tests stage reports `skipped` with a reason that says CI verification is required.

The report has no executed tests and the fixture marker is absent.
Missing upstream, malformed records, and unsupported paths each select zero tests.

With no upstream revision, the graph compares all tracked files with Git's empty tree for whitespace.
`TestVerifyChangedChecksTrackedWhitespaceWithoutUpstream` checks that clean tracked files pass.
An existing tracked trailing-whitespace defect makes the whitespace stage and the lane fail.
Both cases skip targeted test selection.
The retained Python lane also rejects that hygiene defect.

A source-only change has no exact test names and also selects no tests.

`TestVerifyChangedSelectsTestsPerPackage` changes the left and right Go packages.
It expects only `example.com/sample/left.TestLeft` and `example.com/sample/right.TestRight`.
Each untouched file defines the test name selected in the other package.
Those tests fail if they execute.
The proof checks the observed package-and-test list and the stage verdict.

`TestVerifyChangedChecksUntrackedWhitespace` covers an untracked text file.
Git compares that file with the empty input using its no-index whitespace check.
The stage passes for clean text and fails for trailing whitespace.
Only regular untracked files enter this check.
An explicit invalid `-base-rev` fails lookup without interpreting the ref as a Git option.

The comparison uses the upstream tip, as the retained nox lane does.
It resolves `@{upstream}^{commit}` or the explicit `-base-rev` before invoking Git diff.
It compares the resolved commit with the working tree, including staged and unstaged changes.
The runner also collects non-ignored untracked paths.

For diverged branches, it still uses the upstream tip.
`TestVerifyChangedUsesUpstreamTip` uses two commits from one parent.
The local commit adds `sample/selected_test.go`.
The upstream commit adds `sample/upstream_only_test.go`.
The report must include the first path as added and the second as deleted.

A merge-base comparison cannot produce that deletion.
It does not switch to the merge base or inspect the index alone.
A `TestParseChanges` fixture checks both sides of a rename and each working-tree input.

| Stage in the Python changed lane | Replacement or retained stage |
| --- | --- |
| Hygiene on changed paths, tracked fallback when the base is unavailable | The native lane checks Git whitespace and Go formatting. The retained Python lane still checks generic hygiene, conflicts, syntax, file-size rules and secrets through #1804. Native feedback checks tracked whitespace when the base is unavailable. It skips file-specific Go test and vet selection. |
| File-local repository policy and requirement governance | Native stages call `governance.Check` with the selected paths, resolved base and explicit requirement identity. Preserve findings, unevaluated status and exit verdict. The existing nox lane keeps its other policy checks through #1804. |
| Changed Python lint | Native Go vet checks directly affected packages. Python Ruff and Python-specific structural constraints stay with the retained lane. |
| Directly changed pytest modules | Native Go tests use exact names from changed test files. The Go JSON stream and fixture marker prove execution. The retained lane continues to check changed pytest modules. |

### Existing checks and evidence

| Existing check | Native stage and expected evidence |
| --- | --- |
| Changed feedback and changed lint | Git whitespace check and format and vet checks in changed Go packages. A malformed record, unsafe path, or missing test selection cannot start a broad command. |
| Repository and requirement policy | Each native check returns the original rule ID, message, path, status, and exit verdict. The existing Go parity job compares these against the Python checkers. |
| Contract and schema checks | Native bindings pass `contractgen -check`. The current consumer and checkout-free admission tests must pass before CI accepts the module. |
| Full test and coverage checks | Each model module builds and verifies dependency metadata. Race and coverage tests pass. Each native statement profile has at least 90% coverage. Missing, invalid, and low-coverage reports fail. |
| Architecture and regression | `archcheck` passes with the current model. The required regression job runs `regressiontest` on the resolved comparison base. It fails if a new regression test passes on that base. |
| Full fuzz and mutation checks | Outside CI, the graph refuses full lanes. In CI, fuzz targets run with the incumbent time limit. Mutation diagnostics use the reviewed config and diff. |
| Verification groups | The current CI job keeps its established Go package inventory and exact coverage reduction. Python node names and pytest plugin hooks do not enter the native runner. |
| Latency report | The CLI reads the existing `[{run, jobs}]` data from stdin and emits the same summary keys with null metrics and identical median and p95 interpolation. |

The #1801 workflow and hook port prepares their Go replacements.
Both graphs can run during that migration.

The Python graph and its required checks stay in force through #1804.
PR title and body guards retain their current event source and trust model.
Python test IDs, plugins, and marker expressions have no Go consumer.
The native engine uses whole Go package coverage.
CI keeps the existing distributed Go coverage evidence format.

| Reference defect or limit | Native test evidence |
| --- | --- |
| Git rejects an invalid or option-like revision and malformed UTF-8 output | Reject unsafe revisions and truncated, malformed, non-UTF-8 or path-traversing diff fields. Verify NUL handling for rename pairs and untracked paths. |
| Stage launch fails or has no authoritative selector | Return a distinct error or skip status. Keep raw child output out of report JSON. |
| Coverage report cannot decode or does not show enough work | Reject malformed or empty Go coverage. Apply the statement floor to each complete module. |
| Shard IDs overlap or omit a canonical item | The retained Go group reducer proves exact package coverage before applying the floor. Retained Python shard defect tests keep covering the Python protocol. |
| Cohort JSON is malformed, deeply nested, invalid UTF-8, or contains a non-object job | Reject the input with an error and no JSON summary. A UTC offset mismatch within a run also fails. |
| Timestamps use ISO calendar dates or week dates, omit seconds, or use numeric UTC offsets | Convert each form before measuring latency. Compare times with offsets on the same UTC timeline. |
| Timing includes stale job timestamps or a previous attempt | Ignore negative times and keep queue time empty on reruns. Preserve the earliest required or fast feedback failure. |

For native governance parity, use the same checkout and explicit file selection for
`tools/check_repo_policy.py --check-set file-local --json` and the graph's file-local stage.
Use a clean fixture and the same fixture with a changed file that triggers a rule.
Compare that stage's exit code and its findings array with the Python command's result.

Compare each finding's rule, message, path, optional status, and order.
Other graph stages can fail independently of this comparison.
The parity test runs only in the verification test environment. The command itself needs no Python.

### Execution boundary for candidate code

The workflow port in #1801 owns the boundary for required checks that run pull request code.
Issue #2081 implements this boundary for the Go regression gate.
The canonical workflow runs Go regression replay and checkout-free contracts in a separate required job.
It gets the replay module paths from the architecture model at the candidate revision.
The job builds `regressiontest` from the exact comparison base before it runs a candidate test.

The verifier prepares the replay from the base and candidate revisions.
The hosted launcher runs the replay in Docker with the repository's pinned Ubuntu image.
The local launcher can use Bubblewrap on a host that permits its namespaces.
The launcher binds the replay and its dependencies read-only and gives each run a disposable writable directory.
The workflow uses a read-only token and gives the test no host home, network, or verifier directory.

The checkout-free contract launcher mounts only the test executable and operating system runtime.
The host requires a Go pass event for each expected contract test.
The contract runner sets a time limit and removes its container if the caller cancels the check.

Run the native `verify` and `verify-tests` lanes in different jobs when the workflow calls them.
Only the test job runs candidate test binaries.
It runs checkout-free contract tests with only the test executable and operating system runtime mounted.
The host runs the Go test output parser and records the result.

A separate GitHub Actions job gives other jobs a fresh filesystem.
The trusted job still treats files and output from a candidate job as untrusted input.
It records the candidate and verifier revisions from a trusted source.
The required check fails when the boundary cannot start or the expected evidence is missing.
An organization ruleset or required review of workflow changes must protect the workflow definition.
Branch protection that checks a job name alone cannot pin the workflow revision.

Test this boundary on the hosted runner with a harmless fixture.
The fixture must be able to write to its own directory.
The verifier must show that the fixture cannot write to protected files or change a later verdict.
The gate still rejects a regression test that passes on the base revision.
It accepts a fixture that fails on the base revision and passes on the candidate revision.

### Session and defect inventory

| Python reference | Native check or retained authority |
| --- | --- |
| `hygiene`, `hook-pre-commit` | Native changed feedback checks Git whitespace and Go format. Final newline, YAML/JSON, file-size exceptions, conflict markers, both secret scanners, file-scoped hooks and installed-hook smoke stay in the Python hook through #1804. |
| `policy`, `hook-pre-push` | The graph calls existing native tooling, repository, requirement, authority, assurance, ADR, schema, identity, deprecation, traceability and vocabulary checks. Check selection and report/exit parity use the native governance parity tests. Unported merge-queue, Conftest self-check, and semantic-proof policy stay in nox. |
| `lint`, `verify-static-lane` | Go format, vet, pinned golangci-lint and the existing `raesvet` analyzers cover Go. Python lint and its structural ratchets keep their current owner. |
| `contracts` | Native contract bindings and schema policy apply. Python-only schema generator synchronization, formal replay and Python verifier calls stay in the existing lane. |
| `participant-opacity-proof`, `participant-crossing-machine-check`, `proof-input-qualification` | Existing proof workflows still gate their own artifacts. This issue changes no proof authority or qualification suite. |
| `local-installation-qualification` | The installed Python hook and wheel harness stay in nox. Its cleanup, sealed-directory and link regressions exercise that harness. |
| `tests`, `verify-tests-lane`, `fuzz`, `integration`, `verify-integration-lane` | Go uses package tests, race, Go fuzz, test-timeout, and coverage checks. Existing integration fixtures and frozen Python oracle inputs remain CI prerequisites. Python pytest markers, xdist flags and cover files stay in the retained lanes. |
| `verify-shard`, `verify-coverage-reduce` | The existing complete Go package inventory and coverage reducer prove each CI group before using its results. The Go `shard-plan` and `verify-shards` commands preserve the SHA-256 algorithm, manifest fields, identity checks and bounds 1–64. In Go, a node ID names a Go package. The pytest controller and xdist worker hooks stay Python-specific. |
| `verify-fast-feedback`, `verify-changed` | Native tests cover actual upstream selection, NUL-delimited paths, rename pairs, deletes, untracked paths, and no broad fallback on errors. Python historical planning flags for docs and formal replay have no native caller. |
| `verify`, `verify-completion` | The native graph combines complete module checks and collects explicit stage failures. This issue keeps current `verify-completion` and Ground Control callers on nox. |
| `python-compatibility` | The CPython gate stays until #1804. |
| `docs`, `docs-local`, `docs-prose`, `docs-links` | Integration commit `7d84639e2d` moved the build and link checks to `docs/Makefile` and `docs/site/build.sh`. The nox entry points still run their prose, executable quickstart, native build, and external link checks. Issue #2081 keeps those callers and checks. |
| `osv-scan` | Supply-chain jobs continue to scan current locks and verify report presence. Existing native scanner APIs are available to #1801 wiring. |
| `parallel_verification.py` | The Go runner keeps independent verdicts and a deterministic report. `TestStageOutcomes` checks declaration order, multiple independent failures, missing executables, explicit operating-system exit codes, empty results, and elapsed time. The graph takes no user worker count, nox path, environment overlay, or raw output option. The reference's nonpositive worker limit and nox overlay and interpreter tests therefore have no native input. |
| `ci_latency_report.py` | Test reference input and output fields, selectors, null metrics, invalid or huge JSON, malformed job arrays, mixed offsets, negative elapsed time, retries, and interpolation. |
| Recorded #1678 defects | Malformed Git and latency inputs, bad datetime awareness, and undecodable coverage take the native error paths. The same malformed manifest inputs exercise the native shard decoder and the retained Python reader. |
| Recorded #1473 and #1858 defects | Test NUL, whitespace, rename and invalid UTF-8 cases. Continue the existing whole-module, pinned consumer, and exact group-inventory CI tests. |

### Planned targeted tests

| Applicable invariant and limit | Planned Go test |
| --- | --- |
| Committed change against an actual upstream ref, exact tests execute, untouched tests stay out, whitespace, format, vet, report order, and policy verdict | `TestVerifyChangedRunsOnlySelectedTests` |
| Missing upstream, leading dash, invalid object, truncated diff, invalid UTF-8, recursive Go pattern, secret paths, and no destructive or unknown fallback | `TestUnsafeChangeSelection` |
| NUL records preserve tabs, spaces, newlines, rename and copy sources, deleted and untracked paths | `TestParseChanges` |
| Empty tests, source-only edit, link and special-file refusal, over-limit source, exact regexp and a zero-match result | `TestChangedTestSelection` |
| Missing tool, cancellation, report exit status, and bounded stdout without raw command or stderr disclosure | `TestStageOutcomes` |
| No full tests, mutation or fuzz outside CI | `TestFullLanesRequireCI` |
| Complete coverage profiles and a per-module 90% floor, with absent, malformed, empty, nonfinite and low profiles refused | `TestCoverageFloor` |
| Latency median, p95, required and fast-feedback selector, missing attempt, retry, malformed attempt, stale or missing times, null, empty and large valid cohorts | `TestLatencyReferenceCohort` |
| Cohort shape, malformed jobs, malformed JSON, invalid UTF-8, mixed offset within one run, depth and integer length | `TestLatencyRefusesInvalidInput` |
| Independent offset modes across runs | `TestLatencyAllowsDifferentOffsetModesAcrossRuns` |

### Reference cases and gate owners

The source files in this table are under `implementations/python/tests`.
The native cases are under `implementations/tooling/go/internal/verification` unless the table gives another location.
The row for each reference case names its native evidence or its retained owner.

| Reference tests | Cases | Native evidence or retained owner |
| --- | --- | --- |
| `test_verification_plan.py` | Safe prose, evidence and formal paths, executable and unknown paths, documentation tooling, destructive changes, mixed risks, and prefix boundaries | `plan_for_changes` has no production caller. Native selection never chooses a full lane. `TestFullLanesRequireCI`, `TestUnsafeChangeSelection`, and `TestChangedPathsDoNotEscapeTestScope` check that boundary. Existing docs and contract jobs still run their full scope in CI. |
| `test_verification_plan.py`, `test_nox_shard_wiring.py` | Direct test selection, current names for lint and tests, no changed test, unavailable classification, and unexpected classification failure | `TestVerifyChangedRunsOnlySelectedTests`, `TestVerifyChangedSelectsTestsPerPackage`, `TestChangedTestSelection`, and `TestUnsafeChangeSelection`. `TestChangeSelectionRejectsPartialStream` checks that an incomplete response starts no test. |
| `test_verification_plan.py`, `test_issue_1473_nul_path_listings.py` | Renames, deletes, untracked names, spaces, embedded line breaks, invalid base, Git error output, and invalid UTF-8 | `TestParseChanges`, `TestVerifyChangedKeepsRecreatedUntrackedTest`, `TestUnsafeChangeSelection`, and `TestChangeSelectionRejectsPartialStream`. The nox staged, repository-wide, and merge listings remain with their current callers. |
| `test_verification_plan.py`, `test_nox_support_test_lanes.py`, `test_repo_policy_tools.py` | pytest serial and parallel options, xdist worker coverage, worker cap, distribution, markers, and collection with no matches | The retained Python commands keep these fixtures. `TestCIGraphUsesCompleteModuleLanes` and `TestCIFuzzAndMutationLanes` cover complete Go tests, inputs, and fuzz dispatch. `TestChangedTestSelection` requires a terminal outcome for each selected Go test. |
| `test_repo_policy_tools.py` | Independent lane failures, declared result order, complete coverage report, and targeted completion | `TestStageOutcomes` checks rejection, operational error, cancellation, skip, and independent success. `TestCoverageFloor` checks the native floor. `TestFullLanesRequireCI` checks dispatch. Nox keeps its concurrency, worker, subprocess, and Python coverage orchestration. |
| `test_repo_policy_tools.py` | Policy routing, requirement context, working-tree argument splitting, and finding output | `TestCIPolicyUsesResolvedBase`, `TestRequirementFreePolicyUsesNativeContext`, and `TestFileLocalPolicyStageReference`. The governance package runs `TestRepoPolicyReference`, `TestRepoPolicyComponentsReference`, `TestRepositoryPolicyJSONReference`, and the authority-specific parity fixtures. |
| `test_nox_shard_wiring.py`, `test_repo_policy_tools.py` | Installed hook and container smoke, file-scoped hygiene, secret scanners, large-file exceptions, empty and non-text paths | Existing Python hygiene and hook tests enforce the report and scanner contract. `TestVerifyChangedChecksUntrackedWhitespace`, `TestVerifyChangedChecksTrackedWhitespaceWithoutUpstream`, and `TestUntrackedWhitespaceDoesNotPassOnOutputLimit` cover Go whitespace with the native selector. |
| `test_nox_support_test_lanes.py`, `test_nox_shard_wiring.py` | Qualification harness, private roots, owner-write cleanup, wrapper delegation, and required reduction environment | The retained qualification and nox wrappers keep these tests. The native CLI takes JSON from stdin for shard evidence and has no pytest coverage environment. |
| `test_ci_latency_report.py` | Queue and execution split, first failed required or fast-feedback check, stale or absent timestamps, and first attempt default | `TestLatencyReferenceCohort` checks the elapsed values and selection. `TestLatencyAttemptEvidence` checks the first attempt, absent start, invalid or negative input, and default required checks through the CLI. |
| `test_ci_latency_report.py` | Rerun delay, absent rerun start, invalid attempt values, p95 interpolation, empty and nonempty summaries, and explicit check selectors | `TestLatencyAttemptEvidence`, `TestLatencyReferenceCohort`, and `TestLatencyCommandOutputsReferenceShape`. Each timed rerun uses its own start. |
| `test_ci_latency_report.py`, `test_issue_1678_sweep_t.py` | Cohort and job shape, unreadable JSON, undecodable UTF-8, depth and integer limits, mixed offset types, and independent offset types across runs | `TestLatencyRefusesInvalidInput` checks refusal with empty stdout. `TestLatencyAllowsDifferentOffsetModesAcrossRuns`, `TestLatencyAcceptsISOForms`, and `TestLatencyIgnoresInvalidTimestamps` check timezone and timestamp behavior. |
| `test_pytest_shard.py` | Stable partition, input order, complete union, changed count, parametrized IDs, count and index bounds, and empty IDs | `TestShardAssignmentMatchesReferenceAcrossCounts`, `TestShardManifestParity`, and `TestShardManifestRefusals`. The tests compare the same SHA-256 remainder and retained identities. |
| `test_pytest_shard.py`, `test_issue_1678_sweep_t.py` | Required fields and JSON validation. Missing, duplicate, overlapping or misowned shards, incomplete union, and changes to source, count or algorithm | `TestShardManifestRefusals` checks native stdin and manifest validation. `TestReferenceJSONFieldMatchingIsCaseSensitive` checks exact field names. |
| `test_pytest_shard.py` | Atomic manifest writing, independent collection, controller behavior and xdist workers | `TestShardPlanWritesOnlyCompleteEvidence` checks that a failed command emits no partial manifest. `TestShardPlanPreservesEachRunScope` checks independent runs. Python retains atomic file writes and its worker hooks. |
| `test_nox_support_test_lanes.py`, `test_issue_1678_sweep_t.py` | Reduction requires a complete inventory, missing or undecodable reports, tool failure, and low coverage | `TestCoverageFloor`, `TestCIGraphFailsWhenModeledModuleIsAbsent`, and `TestStandaloneCILanesRequireCompleteModuleInventory`. The existing reducer tests execute both artifact layouts and reject incomplete data. |
| `test_issue_1858_go_inventory.py`, `test_release_workflows.py` | Every declared module reaches required jobs, missing consumers, unsafe paths, malformed workflows, weakened matrices, independent architecture check, and scan evidence | The existing tests still enforce each named caller. `TestCIGraphUsesCompleteModuleLanes`, `TestStandaloneCIRefusesModuleFileOutsideCheckout`, and `TestGoCodeQLSourceBoundary` add checks for the new native entry points. |

The Python JSON decoder refuses integer literals longer than 4,300 digits.
The GitHub export reader keeps that limit.
It keeps the Python decoder's 1,000-level recursion bound.
The reader processes one run at a time and retains numeric samples for the exact percentiles.
There is no document byte limit, as in the Python reader.

The compatibility test includes a valid cohort larger than 16 MiB.
The native and Python commands must both return the same summary for it.

Git paths are decoded from a NUL-delimited stream.
There is no response byte limit, as in the retained Git selector.
`TestParseChangesBeyondCapturedOutputLimit` verifies that a complete stream above 16 MiB retains every record.
The runner accepts results only after Git returns success and the last record ends correctly.

`TestChangeSelectionRejectsPartialStream` includes a complete record followed by an invalid suffix.
The selected-tests stage skips. The fixture marker remains absent.
The lane returns exit code 1.

Changed source inspection admits at most 4 MiB per test file.
`TestOversizedChangedTestFailsSelection` uses a valid Go file above that size.
The selected-tests stage reports `error` and says CI verification is required.
It selects zero tests, and the lane exits with code 1.
The reference has no Go source limit because it does not read Go test files.

The native partition commands keep the Python sharding limit of 1 through 64.
`TestShardManifestParity` checks the same algorithm with fixed identities and stable output.
`TestShardManifestRefusals` covers both count boundaries, invalid index and missing fields.
It covers non-array IDs, empty identity, invalid UTF-8, nested and oversized integers, and malformed JSON.
It rejects empty and duplicate canonical inventories.

It also rejects changed versions and sources, repeated or missing indices, overlap and wrong ownership.
It rejects incomplete or unexpected unions.

The runner consumes manifests as bounded decoded values and emits the same JSON field names.
The native whole-module lane does not require sharding.
`TestCIGraphFailsWhenModeledModuleIsAbsent` gives the present modules coverage above 90 percent.
The graph must fail when another modeled module has no checkout and no coverage result.

The caller owns artifact storage. The Go tool uses complete JSON manifests on stdout.
The existing CI jobs keep their own artifact upload and workflow binding.

The #1678 defect test `test_shard_manifest_the_decoder_cannot_read_is_a_manifest_failure`
applies to the shared manifest protocol.
`TestShardManifestRefusals` covers its invalid UTF-8, oversized integer, and excessive nesting cases.
The other malformed-input tests for the manifest reader also apply to the native protocol.
The pytest collection hook and xdist worker cases exercise Python runner integration.
There is no pytest controller or xdist worker in the Go graph.

A transition can first replace the decoder and use the original Python
manifest with the same canonical pytest IDs and source.
`goverify verify-shards` must produce the same pass or fail verdict in that case.
`TestShardManifestParity` checks this against a retained Python fixture.
`TestShardPartitionMatchesReferenceWithDifferentSuiteAnnotation` checks that the descriptive field does not change the verdict.

The suite expression remains a required string in the manifest.
The verifier uses the independent member inventory to establish the selected suite.
It rejects a Python partition when the expected inventory lists Go packages.
For rollback, use the saved Python manifest with its matching canonical pytest inventory.
Keep Go artifacts separate by suite name and source revision.

### Stage result compatibility

The Python parallel runner returns in-process lane results.
Their fields are `name`, `returncode`, `output`, and `duration_s`.
It has no JSON finding protocol. Nox consumes the raw output to render terminal text.
The Go report preserves each stage's name, return code, and elapsed seconds.
The graph reports typed findings from policy instead of copying raw command output.

`TestStageOutcomes` runs two independent failures against one fixture directory.
It requires both results in declaration order, with exit codes 126 and 4.
A later successful stage cannot change the failing aggregate verdict.
`TestFileLocalPolicyStageReference` compares original policy findings on the same checkout.

### Compatibility and cutover

The supported latency input is the GitHub Actions run and jobs export.
The native CLI accepts the same repeated `--required-check` option.
Its summary is compatible with consumers of the output from `tools/ci_latency_report.py`.
The common JSON decoder and formatter preserve Python's job-name conversion.
`TestLatencyMatchesReferenceJobNames` exercises the required-check selector with non-string job names.

The CLI stage envelope is new. Policy findings inside it keep the existing Go governance shape.

At cutover, a script can keep the same existing cohort file and run
`goverify latency --required-check verify < cohort.json`.
It can keep reading `final_required_completion_seconds.p95` from stdout.

Before #1804, the script can roll back to
`python tools/ci_latency_report.py --required-check verify < cohort.json`.
No report consumer should pass the new `verify-changed` envelope to that latency parser.
For a local feedback rollback, callers use the nox exit status and its text output.
For native feedback, callers use the command exit status and the new `stages` array.

The workflow policy grants publishing authority only to the existing build-free job.
The Python and native policy reject write scopes for a separate PR build job.
The reviewed write-scope test in `test_release_workflows.py` checks the same rule.

The Go job runs independently of the advanced publisher's switch because it saves an artifact.
If default setup resumes, Go still uses manual analysis in the read-only job.

The CodeQL job installs Go using a fixed bootstrap revision, before it checks out candidate source.
The pinned checkout supplies both the lock and the installer.
The job verifies the exact event SHA and the clean checkout before extraction.
It verifies the tree again after compilation.

The CodeQL job verifies the Go extraction before it uploads a report.
It lists entries in the Go database source archive.
The job requires a Go source entry from each module directory.
A successful Go SARIF analysis and the two observed source roots together prove the scan reached both modules.

The artifact name includes the checkout SHA, workflow run ID, and run attempt.
Only the SARIF artifact from the successful analysis job in that same attempt qualifies.
An earlier attempt, skipped analysis, cancellation, or failed job cannot satisfy that evidence.
The existing scan contexts retain their names and publication route.

### Design check

On 2026-12-08, `archcheck -design` passed against base revision `377f9a5c3f`
and the model with the two intended tooling packages, before the first source edit.
The checked model SHA-256 is `6b30a55c3efb4c3b9ea59c9ad709271ed1d9f16d1e326d3f630695db19bbcc81`.

To reconstruct that model, start with `implementations/architecture.json` at `377f9a5c3f`.
Copy the `cmd/goverify` and `internal/verification` package records from `a3778d6128`.
Insert both records before `cmd/policycheck`, in that order.
Keep the four imports recorded in the verification package.
Replace its `api_files` entry with this inline entry.

```json
"api": {
  "linux-amd64": [
    "func Run(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer, stderr io.Writer) int",
    "package verification"
  ]
}
```

Keep the JSON indentation and check the recorded digest before running the design check.
Use `archcheck` from the base revision.
Regenerate the architecture view and use the API commitments for this model in the design copy.

The implementation retains the same entry point.
The full typed API snapshot includes reachable standard library types.
The reviewed model SHA-256 is `0927874839027a8b4c772c5298ab013f90c8386b705a2e0fecb6e68ced965005`.

### Hosted acceptance evidence

After publication, verify the required CI jobs, Go CodeQL artifact, and SonarCloud on the exact candidate.
Dispatch the mutation diagnostic on that commit with the verified integration ancestor as `mutation-base`.
Verify that each module with changed production Go source passes the locked mutation thresholds.
Use these results before pre-merge readiness.

## References

- [ADR-124](adrs/adr-124-go-architecture-model.md) defines the model and design check.
- [Issue #2081 preflight](issue-2081-go-verification-graph-preflight.md) lists the current checks and their owners.
- [Go command](https://pkg.go.dev/cmd/go) defines package and test selection.
- [Go process execution](https://pkg.go.dev/os/exec) defines argument and path handling.
- [CodeQL compiled-language reference](https://docs.github.com/en/code-security/reference/code-scanning/codeql/build-options-for-compiled-languages) defines the Go build modes.

<!-- go-api implementations/tooling/go/cmd/goverify dd92019f9ac35814436893305a3163d7a7ce002936e9c6037a734e820cc1c2fa -->

<!-- go-api implementations/tooling/go/internal/verification ee4427598819a045d7c30a2e06664f313974bae9bd9e2f3e23962ef18134bd28 -->
