# Development workflow

Select a targeted check for a Go change, then use its diagnostic to repair the cause.
Start with [contributor setup](../CONTRIBUTING.md#set-up-the-repository).
Use the [coding rules](explain/reference/coding-standards.md), [Go architecture](develop/go-architecture.md), and [release guide](explain/releasing.md).

## Prepare the checkout

Use Go 1.27.5 and the locked modules in `implementations/go` and `implementations/tooling/go`.
Follow contributor setup to verify and compile both modules.
Use Linux x86_64 for the documented preparation path.
Issue #2155 tracks the current macOS and Windows build failure.

Issue #1894 imports the completed runtime into its repository.
The staged source copy stays here until #1804 removes it after pair qualification.
The [consumer API decision](decisions/issue-1825-public-go-api.md) identifies public packages and their future owners.
Issue #1804 activates the prepared Go gates, hooks, releases, and documentation together.
The active Python gate remains in force before then.
A local Go check does not replace that gate or qualify a deployed backend.

## Run verification

Run only targeted tests locally.
Full test, integration, fuzz, mutation, proof, and completion lanes run in CI/CD.
From the repository root, select changed files through the prepared command:

```shell
make go-verify-changed GO_LOCAL_TRUST=-trusted-checkout
```

This selects file-scoped checks and directly changed tests from the trusted checkout.
Unknown changes never authorize a full suite.
When source changes need more coverage, select exact relevant packages and tests:

```shell
go -C implementations/go test ./sdl -run '^TestPublicScenarioRefusesLimitsAndForeignPhase$' -count=1
```

Exit `0` establishes only that selection's result.
The [native verification reference](develop/native-verification.md) lists stages, selectors, host qualification, observer inputs, and solver evidence.
Use the configured release gate for a release.
Do not substitute a local result for required hosted evidence.

For prose, pass explicit changed paths to the existing writing stage:

```shell
go -C implementations/tooling/go run ./cmd/goverify docs-prose -repo-root "$PWD" CONTRIBUTING.md
```

Replace `CONTRIBUTING.md` with the maintained files you changed.
Follow the [writing guide](explain/reference/documentation-style-guide.md) for accuracy, purpose, STE review, and rendered review.
Build the public site through the retained native owner:

```shell
make -C docs docs-local
```

This checks public sources, builds Go API pages, and checks routes and local links.
It writes `docs/_build/html`.
External link and full repository checks run in CI.

## Debug a failed check

1. Record the commit with `git rev-parse HEAD` and the selected files or cases.
2. Read the failed stage and diagnostic before changing code or policy.
3. Reproduce a test failure with its exact Go package and test name.
4. Reproduce a prose failure with `docs-prose` and the named file.
5. Correct the cause and repeat that targeted check.

Do not weaken a dependency lock, trust boundary, schema, or policy baseline to clear a failure.
For missing tools or digest failures, use the [tooling reference](../implementations/tooling/README.md).
For safe diagnostics, use [exceptions and logging](develop/exceptions-and-logging.md).
Remove credentials and private content before attaching output.
Report ordinary problems through [SUPPORT.md](../SUPPORT.md) and vulnerabilities through [SECURITY.md](../SECURITY.md).

## Respect package boundaries

`implementations/architecture.json` declares package ownership, imports, public APIs, and consumer ownership after extraction.
`docs/develop/go-architecture.md` is its generated component view.
Keep SDL and processor packages independent of runtime packages.
Use public owner interfaces across package boundaries; never import another owner's private implementation.
Extend the owner API instead of copying its behavior into an adapter.

Before and after implementation, build and run the existing checker:

```shell
go -C implementations/tooling/go build -mod=readonly -o ../../../.cache/archcheck ./cmd/archcheck
.cache/archcheck -design
.cache/archcheck
```

The design check compares declarations, design commitments, and ownership before source exists.
The source check also compares imports, signatures, and typed API closure.
Review a changed snapshot and its source together.
Never accept an API change only to clear a checker error.
Keep the existing structural ratchets and their recorded debt; debt can only decrease.
The Python structural checks remain part of the active pre-cutover gate.

## Continuous integration graph

`.github/workflows/ci.yml` calls `.github/workflows/canonical-verification.yml`.
The active graph retains Python shards, integration, proof, coverage, policy, documentation, and compatibility checks until cutover.
Its Go matrix checks both modules, with architecture and parity jobs feeding the aggregate gate.
SonarCloud supplies an independent quality gate.
Inspect the workflow at the exact PR head for its complete required checks.
Job keys alone do not establish emitted check names.

The frozen parity corpus records source identities and input bytes.
Unrelated test edits reuse that snapshot.
Changed inputs, results, or required coverage still fail comparison.
A missing or invalid snapshot does not start collection automatically.
When new protocol cases need golden evidence, explicitly request capture on the published branch:

```shell
gh workflow run ci.yml --repo OpenRAE/rae --ref <branch> -f refresh-parity-inputs=true
```

Replace `<branch>` with the reviewed branch.
Collection runs only in isolated CI.
Review its artifact before promotion; never hand-edit expected results to make parity pass.
Read the [corpus design](decisions/issue-1778-parity-corpus-design.md) for its evidence boundary.

## Submit a change

Go port pull requests target `go-cutover`.
Inspect the branch's effective rules and required checks before merge.
`implementations/tooling/branch-merge-policy.json` records branch settings and their check producers.
Do not bypass missing checks or enable automatic merging.
Ground Control records plans, review findings, and readiness outside the public documentation source.
Its Phase E workflow records completion and closes the issue after a verified merge.

Release Please owns `CHANGELOG.md`, package versions, releases, and the release pull request.
Use a Conventional Commit PR title because the squash title becomes its input.
Do not edit versions or the changelog by hand.
The [Go migration](migration/go-cutover.md) gives extraction and joint-launch order.
