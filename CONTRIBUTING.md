# Contribute to OpenRAE

Use this guide to prepare a checkout, check a change, and submit a pull request.
Start with [setup](#set-up-the-repository), then run a
[targeted check](#run-the-checks).
Report vulnerabilities through [SECURITY.md](SECURITY.md).

The `go-cutover` checkout prepares the Go implementation.
Issue #1804 activates its prepared verification, hooks, releases, and documentation.
The active Python release gates remain enforced until that cutover.
These instructions do not qualify a Go release or a live backend.

## Choose the right route

- For a small docs fix, typo fix, or narrow test improvement, a pull request
  is enough. Use `No issue: <brief reason>` in its Related Issues section.
- For SDL language changes, contract changes, processor behavior changes, or
  backend conformance changes, open an issue first.
  Use a standalone `Refs #N` line when its Requirements section declares UIDs.
  Use `Closes #N` otherwise. Those changes can affect authored scenario
  meaning and generated artifacts.
- Keep unrelated work in separate pull requests.
- Use `go-cutover` for Go port issues. Other changes target `dev`;
  `main` is the stable release line.

Requirement-backed issues stay open at merge. The delivery workflow verifies
the merged requirement status and traceability, records its final report, and
then closes the issue. The body guard checks scope from the linked issue, not
from a self-declaration in the PR.

Pull request bodies use the section structure that the Ground Control delivery
workflow renders, so a rendered body passes the body guard unmodified. The
[pull request template](.github/PULL_REQUEST_TEMPLATE.md) lists the sections:
Summary, Requirement UIDs, Related Issues, ADR Impact, Changes, Test Plan,
Ground Control Checks, Traceability, and Checklist.
Documentation is an optional section. Each required section appears exactly once and has
content. The guard also enforces the following rules:

- The Summary describes the change in non-placeholder prose.
- Related Issues declares exactly one tracking route: standalone `Refs #N` or
  `Closes #N` lines, or one substantive `No issue:` declaration.
- The Test Plan records the commands run and their outcomes, or a reason a
  check was not run. Checklist items alone are not evidence.
- No other part of the body uses a GitHub closing reference: a closing keyword
  such as `fixes` or `closes`, directly followed by a reference to an issue in
  this repository. GitHub reads that as a closing route, so reword the mention,
  for example as "the issue 1219 migration". Other issue mentions are accepted.

The executable body rules are in `tools/check_pr_body.py` and the
[PR template](.github/PULL_REQUEST_TEMPLATE.md).
The base revision supplies the validator.
A reviewed migration can admit a pinned replacement bundle.
Do not change validator pins to bypass a failed check.

## Set up the repository

Use Go 1.27.5, Git, Make, Bash, jq, trusted CA roots, and SHA-256 tooling.
The product and tooling module files record the admitted Go version.
Use your approved host image or the repository's [tooling profile](implementations/tooling/README.md).
GitHub operations also require the GitHub CLI.
Do not pipe a remote installer into a shell or weaken artifact admission.

Prepare a checkout and verify locked module resolution:

```shell
git clone --branch go-cutover https://github.com/OpenRAE/sdl.git
cd sdl
export GOENV=off GOWORK=off GOTOOLCHAIN=local
go version
go -C implementations/go mod download
go -C implementations/go mod verify
go -C implementations/tooling/go mod download
go -C implementations/tooling/go mod verify
go -C implementations/go build -mod=readonly ./...
go -C implementations/tooling/go build -mod=readonly ./...
```

Each command must exit `0` before you use that checkout for verification.
The module locks select dependencies; do not run `go get` to bypass a missing input.
Source compilation is separate from tests and native backend qualification.
The current Linux checkout is the documented preparation path.
[Issue #2155](https://github.com/OpenRAE/sdl/issues/2155) tracks the outstanding macOS and Windows module build failure.

Issue #1894 imports the completed runtime into its repository at a recorded commit.
The staged source copy stays here until #1804 removes it.
`OpenRAE/sdl` then owns SDL, processor, contracts, public libraries, and `raes-mcp`.
`OpenRAE/runtime` owns execution, HTTP, stores, workers, and the composed `raes` command.
Follow the [consumer import map](docs/decisions/issue-1825-public-go-api.md).

The [developer documentation index](docs/README.md) links to architecture,
research, migration, release, and workflow records that are not part of the
hosted reader guide.

## Make a change

1. Fork the repository and create a branch from the issue's base (`go-cutover` for this port).
2. Make the smallest coherent change that solves the issue.
3. Add or update tests when behavior changes.
4. Update examples, schemas, contracts, or documentation when the public
   surface changes.
5. For public docs changes, follow
   [`docs/explain/reference/documentation-style-guide.md`](docs/explain/reference/documentation-style-guide.md).
6. Use a [Conventional Commit](https://www.conventionalcommits.org/) PR title,
   such as `feat:` or `fix:`. Release Please reads that title.
7. Run the relevant checks locally.
8. Open a pull request against the issue's base with a concrete description of what
   changed and why.

## Run the checks

Commit hooks run file-scoped hygiene and secrets checks: whitespace, final
newlines, YAML/JSON syntax, file size, conflict markers, private keys, and
Gitleaks. No pre-push check is configured. Full tests, policy, contracts,
lint, proof, and documentation validation remain required in CI/CD.

Full verification and proof replay run in CI/CD.
CI acquires proof inputs through the
[canonical verification workflow](.github/workflows/canonical-verification.yml).
Do not disable isolation to make a proof check pass.

Use the prepared native change selector while iterating:

```shell
make go-verify-changed GO_LOCAL_TRUST=-trusted-checkout
```

It checks selected changed paths and runs directly changed tests from this trusted checkout.
Unknown changes never authorize a full local suite.
For source-only edits, select the exact relevant Go package and test names.
For prose, give the existing writing stage explicit changed files:

```shell
go -C implementations/go test ./sdl -run '^TestPublicScenarioRefusesLimitsAndForeignPhase$' -count=1
go -C implementations/tooling/go run ./cmd/goverify docs-prose -repo-root "$PWD" CONTRIBUTING.md
```

The first command illustrates exact test selection; use a test that exists for your change.
The [native command reference](docs/develop/native-verification.md) gives selectors and required evidence inputs.
Full test, integration, fuzz, mutation, proof, and completion lanes run in CI/CD.
The active Python graph still owns the merge gate until #1804 activates the native graph.
Do not replace the installed commit hook early.

Run targeted checks for the changes you make. CI/CD runs the full gate before
merge, including language, contract, generated-artifact, and shared-runtime checks.

## Let Release Please write the changelog

`CHANGELOG.md` is generated by
[release-please](https://github.com/googleapis/release-please) from the
Conventional Commit history on `main`; do not hand-edit it or add changelog
fragments. The Conventional Commit PR title is the entry release-please reads.
See [`docs/explain/releasing.md`](docs/explain/releasing.md).

## Report security issues privately

Do not open public issues for suspected security vulnerabilities. See
[SECURITY.md](SECURITY.md).

## Follow the community rules

Participation in this project is covered by [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).

## Find release and legal records

Read the [release procedure](docs/explain/releasing.md) before proposing a release.
[CHANGELOG.md](CHANGELOG.md) records generated release entries.
[LICENSE](LICENSE) gives the repository license.
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) gives component notices and license boundaries.
These records do not replace the private security-reporting route.

Consumer artifacts use the [reviewed license policy](docs/public/licensing.md).
Keep repository tools in the `dev` and `docs` dependency groups.
Run the artifact policy check after changes to software inputs or packaged files.
