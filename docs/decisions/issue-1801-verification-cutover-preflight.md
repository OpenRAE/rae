# Verification cutover architecture preflight

Issue [#1801](https://github.com/OpenRAE/rae/issues/1801) is the delivery contract.
This review uses commit `d0a0fd403108ec94942763abe0da9693ab0923b1`.
It records implementation boundaries, not an implementation plan or acceptance evidence.
ADR-127 and the [existing graph design](issue-2081-go-verification-graph-design.md) already supply the architecture.
No new ADR, product schema, service, or graph engine is needed.

## Repository surfaces in scope

All workflow paths below are under `.github/workflows/`.
Keep their distinct trust boundaries when preparing native callers.

| Surface | Boundary to preserve |
| --- | --- |
| `ci.yml`, `canonical-verification.yml` | Required status wrappers, exact source revision, complete lane evidence, and aggregate failure. |
| `codeql.yml`, `secret-scan.yml` | Read-only builds, separate scan publishing, and narrowly scoped scanner credentials. |
| `pr-title-lint.yml`, `pr-body-policy.yml` | Trusted-base policy code and untrusted event text. Native PR-body GitHub lookups use the existing read-only client. |
| `release-classification.yml`, `release-please.yml` | Existing release tools, exact-SHA verification, and separate publication permissions. |
| `ground-control-phase-e.yml`, `post-merge-closing-issue-audit.yml` | Merged delivery finalization is distinct from a read-only closing-issue audit. |
| `maintainer-gate.yml`, `merge-queue-removed.yml` | Human approval and label maintenance. Neither is product verification or permission to run PR code. |
| `bootstrap-qualification.yml`, `docs.yml` | Host/tool qualification and native documentation checks. Site publication remains disabled until cutover. |
| `python-free-threaded-preview.yml`, `scorecard.yml` | Scheduled preview and security posture checks. Preserve their current role; do not silently promote or remove them. |

Other inputs include `.gitleaks.toml`, `sonar-project.properties`, shared lint configuration, and the architecture model.
Host callers include `.devcontainer/`, `bootstrap/container.go`, and installed Git hooks.
Agent edit hooks under `.claude/hooks/` are separate from Git commit hooks.
Their current Python policy callers remain active; do not replace them through an unrelated hook installer.

## Decision and activation boundary

Extend `implementations/tooling/go/internal/verification` through its existing `Run` entry.
Keep `cmd/goverify` as the thin command adapter.
Reuse ordered stage results, cancellation, bounded process capture, safe reasons, and native policy findings.
Keep fixed lane names and fixed command argument construction.
Do not introduce a command registry loaded from candidate YAML or JSON.

Prepare native lanes, a native hook, candidate workflows, and candidate Ground Control commands.
The Python tools, installed hook, canonical workflows, and configured commands remain enforced until #1804.
A native candidate cannot replace a required status or report under the same name before activation.
Use the existing graph's native jobs where possible; avoid copying the canonical workflow into another independent graph.
Record any required check replacement for maintainer approval at #1804.
Issue #1801 does not itself grant that approval.

The issue lists workflows and findings from an older revision.
The reviewed checkout has 16 workflow files and a substantially expanded canonical workflow.
Use current callers and `implementations/tooling/branch-merge-policy.json` as the repository inventory.
Live branch protection and external application checks also need reconciliation before cutover.
An approved Go replacement for CPython compatibility cannot be inferred from a successful Go build.
Actions CodeQL, Go CodeQL, and the external GitGuardian check are distinct obligations.

## Owners and canonical incumbents

| Concern | Owner and required reuse |
| --- | --- |
| Lane dispatch and results | `internal/verification/run.go`, `local.go`, `ci.go`, `policy.go`, `process.go`, `changes.go`, and `shards.go`. Extend these owners; do not make a second runner. |
| Policy and findings | `governance.Check`, `governance.CheckResearch`, their request/report types, and `governance.Finding`. Keep rule IDs, messages, paths, ordering, unevaluated status, and exit semantics. |
| Module discovery and architecture | `arch.Load`, `CheckDesign`, `LoadCode`, `CheckCode`, and `implementations/architecture.json`. Module identity is directory plus module path. |
| Artifact selection and installation | `governance.Bind`/`BindHost`, `acquire`, `archive`, `install`, `devtool.Ensure`, and `bootstrap`. Reuse locks, profiles, admission policy, selector bindings, and their schemas. |
| External tool commands | `cmd/devartifact`, `cmd/prooftool`, `cmd/crossingcheck`, `cmd/researchcheck`, `cmd/researchcapture`, and `cmd/regressiontest`. Build fixed binaries from the tooling module. Never import a `cmd` package. |
| Documentation | `docs/Makefile`, `docs/site/build.sh`, native governance checks, `.vale.ini`, RAES styles, and the pinned DocTools/STE tools. Preserve changed-prose selection separately from public-site building. |
| CI evidence and release | `.github/workflows/canonical-verification.yml`, its `gate`, `ci.yml`, release callers, coverage reducers, and `tools/go_regression_sandbox.sh`. Keep exact-SHA and trusted-base checks. |
| Errors and time | `base/fault`, `base/clock`, existing command exit conventions, and graph status/reason fields. No new exception hierarchy or logging framework. |

The graph runs the tools.
The tools own their policy checks.
Use exported package APIs when dependency direction permits.
For existing command-only surfaces, execute a fixed, built binary and retain its native report separately.
Do not copy private proof, documentation, scanner, or research logic into the runner.
Do not turn report text into a new finding schema with fabricated rule IDs.

`.ground-control.yaml`, `.gc/plan-rules.md`, `AGENTS.md`, and the root `Makefile` also constrain dispatch.
Candidate test and completion commands must select targeted feedback; lint must select static checks.
Candidate format and pre-commit commands must select hygiene, without silently starting policy or tests.
The candidate policy command must retain the complete policy boundary.
Keep requirement context resolution and the requirement-free route; #1801 has no declared requirement UID.
Do not invent a UID or turn an invalid issue scope into a requirement-free skip.

Record inactive Ground Control commands in comments or guidance until activation.
Do not add unsupported configuration keys or change the configured Python commands early.
The same boundary applies to agent instructions that name the active commands.

## Remaining lane obligations

`noxfile.py` is the session inventory; `tools/nox_support/` supplies the behavior.
The following groups identify obligations beyond the existing #2081 lanes.
They do not authorize a one-for-one copy of the Python session structure.

| Reference surface | Native boundary and required behavior |
| --- | --- |
| `hygiene` and installed commit hook | One file-scoped hygiene implementation, shared by hook and graph. Preserve all eight checks described below. |
| `policy`, `contracts`, static verification | Reconcile every `_run_policy`, `_run_working_tree_policies`, and `_run_contracts` stage. Current `policySteps` is not that complete list. Research checks already belong to `CheckResearch`; generated-contract checks belong to their existing owners. Preserve Conftest self-verification and branch-policy checks. |
| Participant opacity and crossing checks | Reuse the #1798 `prooftool` and `crossingcheck` boundaries. Preserve admitted tool inputs, solver success, witness checks, and proof/observation distinctions. |
| Installation and proof-input qualification | Reuse `install` qualification tests and `prooftool` admission. Keep declared platform limits and explicit unavailable results. |
| Documentation sessions | Preserve source validation, changed repository prose, quickstart execution, build, routes, redirects, and local/external link checks. A successful Hugo build alone does not cover these. |
| OSV | Reuse `devtool.ScanOSV` and `ClassifyOSV`, through the existing command where appropriate. Findings and scanner failures both block. Require every expected report. |
| Tests, integration, fuzz, mutation | Retain #2081 dispatch rules, complete-module coverage, fixtures, race conditions, numeric thresholds, and promotion-only mutation policy. Infrastructure prerequisites cannot become successful skips. |
| Shards, coverage reduction, completion, pre-push | Reuse existing selectors and reducers. Native Go identities do not reinterpret pytest node IDs or Python coverage databases. Completion and local pre-push remain targeted. |
| Python compatibility and migration parity | Keep incumbent checks until their separately approved cutover disposition. Keep temporary Python/Go comparison under one owner in `rae`; remove it through #1872. |

Before claiming parity, reconcile each reference stage with a native producer and consumer.
Match machine-readable findings at the checker boundary.
Do not compare the runner's timing fields.
Go test names cannot stand in for pytest test names.

Use negative cases to prove each stage runs.
Prove that each failure blocks the gate.
Each reference check needs a native owner or an approved disposition.

## Hook semantics and filesystem boundary

The installed `.pre-commit-config.yaml` calls `hygiene`, not the legacy `hook-pre-commit` session.
That legacy session also runs policy, lint, contracts, and tests.
Do not accidentally add those checks to the installed hook.
No commit or push hook may start full tests, mutation tests, or fuzzing.

Preserve whitespace, final newline, YAML syntax, JSON syntax, large-file, conflict-marker, private-key, and Gitleaks checks.
The reference whitespace and newline tools can modify files and then fail the commit.
Specify and test that behavior; do not silently substitute `git diff --check` as complete hygiene.
Keep the text and suffix selection rules.
Keep exact large-file exceptions.
The private-key exclusion does not exempt files from Gitleaks.

The reference text sample is 8,192 bytes; the default large-file limit is 500 KB.
`tools/nox_support/config.py` owns the current exceptions and `research/` exclusion.
Do not extend an exclusion to new fixture directories without explicit approval.

Generic YAML hygiene uses `check-yaml --unsafe` for syntax, with no object construction.
It is a different contract from the closed workflow parser and policy schema admission.
Preserve permitted tags and aliases where the syntax check accepts them; never evaluate constructors.

JSON syntax, schema validation, and policy duplicate-key rejection are separate checks.
Reuse existing parsers where their contracts match; do not make a stricter policy parser the universal hygiene parser.
Bound resource use and fail clearly on exceeded limits, without silently omitting files.
Missing scanners and unreadable selected inputs must not produce a clean secret-check verdict.

Use `.gitleaks.toml`, the admitted Gitleaks binary, redaction, and the existing narrow fixture exceptions.
Do not replace Gitleaks with custom credential expressions or print matching source lines.
Preserve relative scan paths so path-specific allowlists retain their meaning.
The current temporary scan tree follows selected source symlinks.
The native design must refuse checkout escapes and special files before scanning, copying, or modifying anything.
Private scan material needs restrictive temporary storage and cleanup on failure or cancellation.

Preserve explicit-path, staged-path, comparison-base, and all-files selection as distinct modes.
The nox `--staged` helper selects staged names but reads working-tree bytes.
The installed pre-commit wrapper first hides unstaged changes and restores them after checks.
Removing that wrapper without replacing this protection can hide a staged secret behind clean unstaged text.

The native commit hook must check actual index bytes in a private scan snapshot.
Use the index selected for that commit, including a legitimate alternate index.
Keep repository-relative paths and admitted scan configuration in that snapshot.
Any fixer may update a working-tree file only if it still matches the checked blob.
Otherwise, fail with a safe instruction to fix and stage the file.
Never re-stage files or overwrite unstaged edits.

Partial staging, renames, deletions, untracked files, empty selections, and unreadable files need explicit verdicts.
Keep NUL-delimited Git records and fixed argument arrays through every adapter.
Never split filenames on whitespace or interpolate them into shell source.

`bootstrap/container.go:installHooks`, development-container setup, and bootstrap qualification tests also see the hook.
Prepare their native activation together; replacing a YAML entry alone leaves Python as an installation dependency.
Respect an existing user hook and `core.hooksPath`; do not overwrite unrelated hooks.
Git supplies repository environment variables to hooks, including legitimate index state.

The graph currently rejects repository overrides in `gitScopeOverride`.
The hook adapter must establish the intended repository explicitly and handle these variables deliberately before dispatch.
Do not disable that guard globally or silently discard an alternate index.

## Security and shape checks across the whole path

| Layer | Required design treatment |
| --- | --- |
| CLI ingress and local execution | Reuse `parseOptions`, exact test selection, path validation, source limits, and `-trusted-checkout`. A CI environment marker permits dispatch; it does not authenticate or sandbox candidate code. |
| Git and filesystem | Resolve comparison commits before use. Reject inherited repository redirection outside the explicit hook boundary. Use rooted, bounded regular-file readers and refuse traversal, symlink escapes, FIFOs, and malformed records. |
| Workflow YAML and reusable calls | Reuse `implementations/tooling/action_policy_yaml.py` and native governance workflow parsing. Preserve duplicate-key/alias rejection, immutable action/image pins, `persist-credentials: false`, and declared input/secret contracts. |
| Credentials and authorization | Preserve the exact Sonar condition and secret binding, build-free CodeQL publisher, pinned GitGuardian container, and Phase E download/finalizer separation. These boundaries depend on workflow path, job identity, step shape, and conditions. |
| Environment bindings | `verification.commandEnvironment` is an allowlist, not `os.Environ`. Add only documented tool inputs. Keep network-scanner credentials outside test processes. Do not copy all workflow environment values into a lane. |
| OS exposure | Use fixed executable/argv construction and quoted shell bindings. Credentials belong only in the existing scoped step environment, never argv, command substitutions, URLs, Actions outputs, or logs. |
| Tool acquisition and host | Keep `artifacts.lock.json`, `profiles/development-profiles.json`, `admission-policy.json`, `selector-bindings.json`, and their closed schemas coherent. Use admitted hashes, private installation validation, and explicit local-input behavior. |
| Go execution | Keep `GOENV=off`, `GOWORK=off`, `GOTOOLCHAIN=local`, and read-only module flags. A newer `go.mod` must not trigger an automatic toolchain download. Preserve dependency verification and tidy-diff checks. |
| Error envelopes and observations | Preserve `fault` classification, native findings, graph stage status, exit code, and safe reason. Bound process output; omit raw child output and input contents from reports. Separate progress output from machine JSON. |
| Persistence and evidence | Reuse private scratch directories, verified tool caches, existing report paths, and same-run artifacts. Missing, stale, malformed, or incomplete evidence fails. No new database or persistent registry is needed. |

Moving a trusted job into a new candidate workflow can invalidate its policy exception.
Do not broaden secret-policy exceptions to make a renamed workflow pass.
Retain the incumbent credential-bearing jobs and feed them admitted artifacts through their existing boundaries.
Event JSON, titles, branch names, module paths, and artifact paths remain untrusted data.
Keep read-only PR builds separate from privileged publication and merge finalization.
Do not use `pull_request_target` to execute candidate code.

The first Python-free bootstrap step remains a #1804 design boundary recorded by #2080.
A Go command cannot install the Go toolchain needed to compile itself.
Prepare consumers of the admitted bootstrap binary/toolchain; do not solve this with `go run ...@latest` or an unverified download.
Current native verification process-group handling is Linux-specific.
Host support must follow admitted profiles and be tested; shell-hook availability does not prove portable Go process handling.

## Completeness, extension, and evidence

Extend the graph through its named lanes, explicit base revision, and checked module list.
Each added module must reach every gate.
These include builds, lint, architecture, tests, coverage, mutation, fuzz, regression, Sonar, and vulnerability scans.
Keep exact module identities.
Keep artifact names distinct through each producer and consumer.
Equal matrix counts or a wildcard upload do not prove completeness.

Keep each module's 90% coverage floor and the independent architecture verdict.
A failed or cancelled producer must block the gate.
An unexpected skip must also block it.

Prepare independent SDL/runtime ownership configurations under the [split decision](issue-1891-runtime-repository-boundary.md).
Use explicit model, root, and fixture inputs where owners need different values.
Do not fix the module list at two entries in a new workflow or reducer.
Do not add module-specific gate exemptions or a general plugin/configuration framework.
#1895 adapts runtime ownership; #1896 prepares SDL-only activation.
Normal verification must not need a sibling checkout, local `replace`, or `go.work`.

Use the existing Go graph tests and the defect tests as evidence.
Relevant Python cases include `test_nox_support_test_lanes.py`, `test_nox_shard_wiring.py`, and `test_issue_1473_nul_path_listings.py`.
Also retain `test_issue_1858_go_inventory.py`, `test_release_workflows.py`, and `test_tooling_artifact_policy.py` obligations.
`test_repo_policy_tools.py` includes hygiene selection, empty-input, scanner, and reporter cases.
Secret cases include issues #1350, #1779, #1825, and #1848; reusable secret contracts have their own tests.

Compare rejected states, safe findings, and nonzero outcomes.
Passing runs alone cannot prove parity.
Exercise malformed inputs, unavailable dependencies, partial coverage, missing reports, cancellation, and altered trust conditions.
Full test, regression, mutation, and fuzz suites remain CI-only.

ADR-126 requires a checked model before implementation adds packages, imports, external entries, or exported API changes.
Keep changes in the existing owners where possible.
Declare necessary new imports and interfaces in `implementations/architecture.json` and pass `archcheck -design` before code changes.
This preflight does not certify a future model or claim that check has passed.

## Non-goals and delivery boundaries

No product controller, DTO, authentication scheme, runtime store, published contract, or domain validation change belongs here.
Do not create a second schema parser, exception hierarchy, policy engine, secret scanner, or permanent parity subsystem.
Do not change gate thresholds, approve required-check replacements, change branch protection, or activate the hard cutover.
Do not move source to the proposed runtime repository or introduce a new service or artifact destination.
Do not modify Python tooling, remove its gates, edit release versions, or hand-edit the changelog.
Research capture publication, documentation usage migration, and first Python-free bootstrap retain their separate owners.
