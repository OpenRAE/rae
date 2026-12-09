# Go verification graph preflight

Issue #2081 is the delivery contract. This preflight uses revision `377f9a5c3f`.
The Go graph belongs to the development tooling module. It runs the available native checks while the Python graph continues to enforce ADR-014.

Go CodeQL needs a separate analysis job because the publishing job permits only build-free scans.
The branch also moves two existing Go checks into a required regression job.
Issue #1801 owns the migration of the canonical workflow to the native graph.

## Review against the branch implementation

Revision `a3778d6128` already contains the native command, a design record, and proposed ADR-125.
The design record reports that the ADR-124 design check passed before source edits.
Treat the following as admission conditions for the design and for its later use in CI.

| Boundary | Admission condition |
| --- | --- |
| Module and lane completeness | Use the architecture model and the complete-module checks from #1858. The existing inventory check covers the original Go jobs, SonarCloud, and OSV. Derive the `go-regression` matrix and CodeQL build roots from the model at the admitted source revision. The final architecture verdict still applies. |
| Workflow authority | The canonical workflow still runs its own stages. A `goverify` result cannot stand in for the required `gate-outcome`, exact-source release check, or SonarCloud result. The native aggregate and standalone lanes must state their coverage. Preserve Gitleaks and OSV with their current callers until their native bindings carry equivalent checks and evidence. |
| Comparison scope | The retained nox path distinguishes staged, committed base-to-HEAD, and working-tree selection. The Go comparison currently reads the working tree against a base and adds untracked files. Preserve the relevant snapshot semantics at each caller. At hook migration, staged paths and file content must come from the same index snapshot. |
| Requirement context | Canonical CI passes `RAES_REQUIREMENT_BRANCH` separately from the exact checkout SHA. Native governance uses that environment variable before Git branch discovery. Keep passing it when CI calls `goverify`. An explicit requirement UID keeps its current precedence. This issue has no requirement UID. |
| Candidate execution and evidence | Keep the base verifier and sandbox launcher under reviewed workflow authority. A workflow SHA identifies source, and the admission policy establishes trust. Both contract launchers require pass events for the exact named tests. Regression replay must fail on the base, and the existing module tests must pass on the candidate. Any tool, sandbox, or fixture failure fails the check. |
| Configuration and OS inputs | Admit a canonical repository root before opening the model. Apply the repository's secret-path, link, and regular-file rules to model and API snapshot reads as well as changed files. Bound Git records and the accumulated result without dropping valid large diffs. The design has a valid fixture over 16 MiB. Use fixed executables and a per-stage environment. Restrict fixture paths, tool paths, caches, Git configuration, and network destinations to the inputs the owning stage admits. |
| Evidence and diagnostics | Keep native findings and their order. Send stable operational categories and stage reasons to the caller. Keep raw child output and values rejected by flag parsers out of routine diagnostics. Apply the same rule to the retained regression command's workflow-facing diagnostics. A partition of an input list proves ownership of that list. Required evidence also needs an independent inventory, verified source and attempt, and execution outcomes. |

Keep the extension at the boundary between the checked inventory and the lane.
A module should join the required consumers through that inventory or a completeness check on the workflow matrix.
Add a native lane by binding its existing check and its typed prerequisites.
Keep tool admission, policy rules, and report formats with their current owners.

Hosted evidence still has to show both Go modules reach CodeQL extraction and produce SARIF for the exact run attempt.
It also has to show that the required regression job and its checkout-free contract checks work with the runner's Bubblewrap policy.
The read-only CodeQL artifact proves analysis. Publishing a Go Code Scanning result has a different permission boundary.

## Ownership and scope

| Concern | Existing owner and boundary |
| --- | --- |
| Graph and stage results | ADR-014, `noxfile.py`, `tools/nox_support/graph.py`, `SessionReporter`, and `tools/parallel_verification.py` give the behavior reference. Use one code-owned registry of named lanes and ordered stages. Aggregate independent failures in declaration order. Use the same stage definitions for local and CI selection. |
| Module and package identity | `implementations/architecture.json` and `arch.Load`, `CheckDesign`, `LoadCode`, and `CheckCode` own module and architecture admission. Use their checked module set. Keep nested-module discovery and the fixture, dot-prefix, and underscore-prefix exclusions. `implementations/go/testdata/consumer` has a separate pinned consumer check. |
| Go gates | The `go`, `go-test`, `go-architecture`, and `governance-parity` jobs in `.github/workflows/canonical-verification.yml` specify the live behavior. Build, tidy-diff, verify sums, lint with `implementations/.golangci.yml`, and run `raesvet`. Use `archcheck`, `contractgen -check`, and `regressiontest` at their existing boundaries. Preserve the clean-install contract and pinned consumer checks. |
| Repository governance | Call `governance.Check` or `policycheck` with the existing request and modes. Preserve `governance.Report`, `Finding`, exit status, ordering, and optional unevaluated status. Leave Rego, published schemas, offline references, historical pins, and requirement decisions with their owners. Use the existing parity fixtures and live parity harness. |
| Tool admission and scanning | Reuse `devtool.Ensure`, `ScanOSV`, `ClassifyOSV`, `bootstrap`, and the admission and install packages from #2080. Use the reviewed artifact lock, selectors, host profiles, and tool module. Keep OSV report presence and distinguish a scanner error from vulnerability findings. Use the existing Gitleaks configuration and redaction. |
| CI evidence and merge authority | Keep the exact-source reusable workflow, aggregate gate, and release caller. `tools/check_go_module_inventory.py`, the workflow tests, `.github/workflows/ci.yml`, and `sonar-project.properties` enforce reach and consumption. Keep each module's coverage and scan reports distinct. |

A thin tooling command selects and runs a lane and renders results.
Keep the graph private to the tooling layer. The command is the entry for automation and local use.
A stage result carries the lane and stage identity, outcome, duration, and a bounded reason.
It can carry an unchanged native finding or a reference to a native report.

Keep started events, terminal results, and the final invocation status distinct.
Distinguish a policy rejection, a tool that could not run, a cancellation, an unavailable required input, and an intentional scope skip.
Required stages that did not succeed cannot yield a passing full gate.
Use local Go values for this run state and the existing native formats for reports.
A published schema, a new policy finding type, and a persistent run store add no authority here.

The extension seam is a checked module identity and package inventory, plus the lane's admitted execution scope and prerequisite inputs.
A new module should reach the same gates and report consumers without a new engine branch.
A later native check should need one stage binding to its existing command or API.
Keep build options, package groups, and worker budgets at the execution boundary.
Leave GitHub event routing, provisioned fixtures, and artifact transport with the workflow.
Avoid a plugin system, a workflow parser in the runner, or a second module list.

## Local selection and CI evidence

- Share one status-aware change selection across applicable stages. Preserve NUL-delimited paths, rename and copy pairs, deletes, untracked files, and staged and upstream modes. Use both sides for impact and current files for lint or test selection. Keep the staged index boundary distinct from unstaged file content.
- `tools/verification_plan.py` contains a historical `FULL_PLAN`. The live fast-feedback path in `tools/nox_support/graph.py` uses no local full-suite fallback. Treat broad, empty, or unknown classification as a need for CI, with an explicit reason. Keep safe static checks and accept explicit targeted tests. An inferred package or empty selector must never start a full suite.
- Directly changed Go tests need a validated package and exact test selection. Keep input errors visible, including a selection which unexpectedly matches no tests. Source-only edits and changes to fixtures or build tags can require CI. Keep integration, complete test, mutation, and fuzz suites out of every local entry path.
- The Go package groups divide the native suite. Preserve `go list` inventory equality, one execution group per package in each mode, independent race and coverage runs, and the 90% statement floor per module. Keep the repository's configured mutation thresholds, explicit CI diagnostic input, and comparison-base regression replay. Preserve the current module-relative mutation paths and bounded fuzz runs.
- Use Go coverage data and `go tool covdata`. Before merging, prove the exact expected package set and group set against complete producer evidence. Bind reports to source, run attempt, module, group, and mode. Fail on missing, stale, overlapping, or unexpected data. Advisory runs, race-only output, and success based only on artifact count cannot satisfy the coverage gate.
- `pytest_shard.py` and its plugin supply proof and failure cases. Keep deterministic ownership, complete disjoint membership, bounds, version and source checks, and atomic manifest publication where needed. Keep pytest node IDs, marker expressions, the Python coverage format, and pytest hooks in the retained graph. A Go package group, a test name, and a worker are different units. Any compatible manifest reader must retain the reference's actual format and partition arithmetic.
- Keep `ci_latency_report.py` semantics in an offline reporting path. Read the bounded GitHub run-and-jobs cohort from stdin. Preserve `verify` and `sonar` defaults, the explicit job-name selector, attempt handling, elapsed-time rules, null values, and median and p95 interpolation. Use the existing GitHub export as input. Keep telemetry independent of gate verdicts and credentials.

## Security and failure boundaries

| Layer | Guardrail |
| --- | --- |
| Repository reads and Git | Reuse the containment and secret-path rules in `governance/repository.go`. Its line-oriented policy query and the line-ending normalization in `requirement_diff.go` are unsuitable for graph path selection. Preserve exact names and reject non-UTF-8 input as the reference does. Share a small internal primitive only where both callers need identical behavior. Validate explicit revisions before Git and resolve to an object ID. Reject malformed or incomplete records and unsafe paths. Use a rooted file handle, checked symlinks, bounded reads, and regular files. Keep `.secrets`, out-of-tree paths, and special files outside the read set. |
| Configuration and artifact shapes | Keep model parsing with `arch` and policy parsing with `governance`. Preserve the closed workflow parser in `implementations/tooling/action_policy_yaml.py` and its native counterpart. Reject malformed scalar values, aliases, and duplicate keys where the workflow policy does. Keep published schemas and policy data with their existing validators. Validate report and environment inputs once, with closed selectors, typed counts, bounds, and exact source identities. Use digest-checked locks and offline schema references. |
| Authentication and secrets | The graph adds no service, API authentication flow, or issue authority. Keep GitHub and requirement lookups in their current read-only owners. Reuse `requirement-context` and the existing branch and UID precedence. A requirement-free invocation has no invented UID. Respect explicit empty inputs where the owner distinguishes them from omission. PR events cannot elect fixtures or grant authority. Sonar, GitGuardian, and release credentials stay in their existing workflow boundaries. |
| Process execution | Use fixed executables and argument arrays. End option parsing for untrusted paths or refs where supported. Use `exec.CommandContext` and bounded output and wait times. On supported hosts, ensure cancellation stops or contains descendants as well as the direct child. Resolve admitted tools before entering candidate directories. Reject relative PATH executables. Construct a per-stage environment with only required keys, including `GOTOOLCHAIN=local`, `GOFLAGS=-mod=readonly`, and `GOWORK=off`. Prevent ambient Git, Go, and hook settings from changing the target, enabling skipped runs, or redirecting output. Keep tokens out of argv, global environment forwarding, and shell interpolation. Run untrusted tests in isolated CI jobs. Process controls alone provide no sandbox for candidate code. |
| Evidence and temporary state | Keep private scratch paths, bounded artifacts, atomic publication where needed, and cleanup after cancellation. Reuse the verified tool installer's cache rules. Keep untrusted job artifacts separate from admitted tools, published release evidence, and reusable executable state. Treat runner output files as line-based bindings. Reject newlines in scalar exports and keep path lists out of shell expressions. |
| Error envelopes and logging | Use `base/fault`, the ADR-116 categories, and the `policycheck` error boundary. Preserve each replaced tool's output contract. Distinguish invalid input, operational failure, and evidence-integrity failure. Report safe stage, status, and timing fields with `log/slog` and the admitted clock. Keep JSON findings on their own stream. Do not copy raw child output, parser exceptions, file contents, event bodies, command lines, or environment maps into a diagnostic. Report unexpected failures with a stable generic error. |

```mermaid
flowchart LR
    Input[Lane and bounded inputs] --> Select[Validated selection]
    Repo[Checked repository and module inventory] --> Select
    Select --> Stage[Native checks and admitted tools]
    Stage --> Result[Ordered stage results and native reports]
    Result --> Local[Targeted local feedback]
    Result --> CI[Workflow evidence and required gate]
```

## Go security scan boundary

The issue's default-setup finding is historical. `.github/workflows/codeql.yml` now uses advanced setup.
The publishing job `analyze` has an exact three-step, build-free shape.
Both `tools/tooling_artifact_policy_actions.py` and Go `governance/tooling_workflows.go` authorize that shape.
`test_release_workflows.py` also pins the language matrix and reviewed write scopes.

Adding Go to that matrix leaves it in an unsupported build mode.
Adding build steps or another write-capable job breaks the enforced boundary.

Use a separate read-only Go analysis job in the same workflow.
Use a pinned CodeQL action with `manual` build mode and fixed, traced builds of both modeled modules on the event SHA.
Use the admitted Go toolchain and a CodeQL bundle that supports its version.
Avoid a root autobuild that can miss a module or select the consumer fixture.
Use a fresh build cache for extraction so cached compilation cannot hide source from the scan.

Preserve the current language jobs, triggers, rollout switch, and required contexts.
Keep checkout credentials disabled and leave the Go job without repository secrets or `security-events: write`.
Use the pinned analyzer's `upload: never` and `upload-database: false` for this path.
Use the existing same-run GitHub Actions artifact path for bounded SARIF output.

Require hosted evidence that both source trees were extracted and analyzed.
The GitHub Actions scan and its SARIF artifact satisfy analysis without granting a Code Scanning publisher to a build job.
GitHub Code Scanning publication or a new required context needs a separately reviewed contract if required.

## Parity and cutover boundaries

The reference inventory includes `tools/nox_support/`, the four standalone graph and reporting tools, and the pytest plugin named in #2081.
Use their tests and the defect cases in `test_nox_shard_wiring.py`, `test_nox_support_test_lanes.py`, `test_issue_1473_nul_path_listings.py`, `test_issue_1858_go_inventory.py`, and `test_repo_policy_tools.py`.
Include `test_verification_plan.py`, `test_ci_latency_report.py`, `test_pytest_shard.py`, and the workflow and credential regressions.
Compare verdict, finding identifiers, messages, paths, optional statuses, ordering, and machine output on the same fixtures.

Map Python-only cases to equivalent native invariants where applicable. Explain every genuine non-applicability in the PR.
Keep frozen Python test oracles as independent comparison inputs where current CI requires them, outside native graph execution.
A missing prerequisite is a visible dependency of the applicable stage. It cannot count as passing evidence.

The #1801 follow-up owns remaining tool lanes and the installed hook, regular CI, and Ground Control switches.
Keep the Python tools and gates through #1804, including existing hygiene, proof, docs, compatibility, supply-chain, and integration checks.
A Go stage can use the native portions already available, such as Gitleaks and governance. Record missing native replacements as deferred gates with their current owner.

Avoid duplicating grants, policy decisions, validators, report schemas, or entire stage bodies in workflow shell.
Keep #1891's runtime split independent. Build with pinned published dependencies inside the current repository. A sibling checkout, `replace`, or `go.work` cannot be a normal dependency.
This tooling change adds no product API, runtime service, database, public contract, or release path.

Before writing engine code, declare the package ownership, exact imports, typed API, and entry in `implementations/architecture.json`.
Run the ADR-124 design check on that changed model. Record the result with the delivery design.
The preflight leaves the model and all executable surfaces untouched.
Record the native graph in the implementation's proposed successor ADR. Apply ADR-059's supersession and index changes at cutover.

## References

- [ADR-014, current verification graph](adrs/adr-014-nox-as-canonical-verification-graph.md)
- [ADR-123, Go engineering standards](adrs/adr-123-go-engineering-standards.md)
- [ADR-124, Go architecture model](adrs/adr-124-go-architecture-model.md)
- [Complete Go module verification](issue-1858-go-verification-inventory-preflight.md)
- [Native governance](issue-1799-go-governance-design.md) and [development artifact admission](issue-2080-development-artifact-admission-design.md)
- [Go `os/exec` path and process behavior](https://pkg.go.dev/os/exec)
- [CodeQL compiled-language build modes](https://docs.github.com/en/code-security/reference/code-scanning/codeql/build-options-for-compiled-languages)
- [Pinned CodeQL analyzer inputs](https://github.com/github/codeql-action/blob/33d7b85da1a04171e211befe2c739303b9a4c066/analyze/action.yml)
- [CodeQL 2.26.4 support for Go 1.27](https://codeql.github.com/docs/codeql-overview/codeql-changelog/codeql-cli-2.26.4/)
