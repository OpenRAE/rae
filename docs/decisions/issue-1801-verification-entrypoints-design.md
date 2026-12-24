# Native verification entry points

This design extends [the graph design](issue-2081-go-verification-graph-design.md).
The tooling module owns `internal/verification.Run` and the `goverify` command.
It reuses the governance, research, installation, and development-tool owners.
The Python graph remains active until #1804.

## Components and interfaces

The command selects fixed lanes.
Each stage returns its name, status, exit code, duration, and native findings.
Unknown lanes, malformed options, unavailable inputs, and failed tools fail closed.
Full test, integration, qualification, fuzz, and mutation lanes require the existing hosted CI context.
Local feedback retains exact test selection and its explicit trust assertion.

| Existing session | Native route |
| --- | --- |
| `hygiene` | Read selected regular files. Check whitespace, final newline, YAML, JSON, added-file size, conflicts, private keys, and locked Gitleaks. |
| `hook-pre-commit` | Run hygiene against an immutable Git index tree. Run no tests or policy sweep. |
| `hook-pre-push`, `verify-completion` | Use the existing changed-file lane. |
| `policy` | Use native governance and research checks. Verify the retained Rego policies with locked Conftest. |
| `lint` | Use complete modeled-module lint in CI; local feedback checks affected packages. |
| `contracts` | Check generated bindings, published schemas, JSON artifacts, vocabularies, and research instruments. |
| `participant-opacity-proof` | Invoke the existing `prooftool` proof checker with explicit bound build inputs. |
| `participant-crossing-machine-check` | Invoke the existing `researchcapture crossing` command with explicit source, tool, observer, archive, and output identities. |
| `local-installation-qualification`, `proof-input-qualification` | Run the existing named native installation qualification tests in CI. |
| `tests`, `verify-tests-lane` | Use complete native module coverage and existing contract, consumer, and race checks. |
| `integration`, `verify-integration-lane` | Run the existing native integration checks in CI. |
| `fuzz` | Use the existing native CI lane. |
| `docs`, `docs-local`, `docs-links` | Use the existing native site build and link checks. |
| `docs-prose` | Check explicit maintained Markdown through locked Vale and STE. Preserve protected records. |
| `osv_scan` | Scan both modeled Go module locks with the existing locked scanner. Fail on findings and scanner errors. |
| `verify-static-lane`, `verify` | Use complete native static verification plus hygiene, contracts, and policy stages. |
| `verify-shard`, `verify-coverage-reduce` | Keep native package-group production and coverage reduction in canonical CI. Validate shard manifests with the existing graph routes. |
| `python-compatibility` | Retain the Python producer through #1804. #1802 prepares native distribution qualification. |

Python-specific hooks, pytest identifiers, coverage protocols, and package builds remain under the temporary Python owner.
Native lanes do not pretend to execute these protocols.
The CI comparison remains in this repository until #1872.

## Hygiene and index boundary

The native hook receives no filenames from a shell expansion.
It uses a prebuilt verifier provisioned from a reviewed revision.
An unstaged checker-source edit cannot change the active checker.
It resolves the index to a Git tree and selects changed paths from that tree.
Checks and Gitleaks read the same selected blob bytes.
An unstaged clean file cannot hide a staged secret or syntax defect.

Git paths use NUL-delimited records.
Paths cannot escape the checkout or name Git internals or secret stores.
Links and special files cannot make the checker read external data.
Input, file-count, and aggregate limits bound processing and temporary storage.

The checker does not print file contents, parser excerpts, or scanner output.
It reports formatting defects without changing files or staging bytes.
Findings identify only the check and repository path.
The private-key marker list and exact size exceptions retain their reference meaning.
Conflict detection also runs outside a merge, which is stricter than the reference.
File syntax checks do not interpret YAML tags or execute constructors.

Gitleaks receives private copies and redaction options.
The prepared native hook uses a provisioned binary and configuration from the verifier's reviewed revision, outside the candidate checkout.
Environment paths or local Git settings without includes identify these files.
For this native hook, candidate authority files remain scan inputs.
They cannot select code or active scanner rules.
The active Python hook retains its established installation route until native activation.

Retained hygiene uses the same no-follow file boundary and bounded private copies.
Its formatters write corrections through held descriptors and preserve the Git index.

Direct worktree scans retain the admitted installer and candidate configuration.
Its executable comes from `devtool.Ensure` and the existing artifact lock.
The installation and acquisition controls of ADR-106 remain unchanged.

## Verification and activation

Existing workflow producers and required check names remain in force.
Native additions use pinned actions, read-only checkout credentials, and exact source revisions.
The base revision continues to own the pull request body validator.
The Go bootstrap retains the reviewed archive identity and installation rules.

The native static job also provisions the locked solver before the candidate checkout.
It builds `cmd/researchobserve` from the exact candidate and binds its digest.
The graph forwards both executable paths and independent digests to `governance.CheckResearch`.
No action uploads source to another service or publishes Go documentation.
SonarCloud, CodeQL, GitGuardian, and artifact retention use their existing destinations.

| Required check | Prepared route |
| --- | --- |
| `verify` | Canonical native static, contract, policy, regression, coverage, proof, and integration jobs. |
| `fuzz` | Native bounded fuzz lane. |
| `sonar` | Existing native coverage producer and SonarCloud job. |
| `CodeQL`, `Analyze (actions)`, `Analyze (python)` | Keep existing producers. Native Go analysis already builds every modeled module. Python removal belongs to #1804. |
| `GitGuardian Security Checks` | Keep the existing provider and scan. Native hygiene also runs Gitleaks. |
| `supply-chain` | Existing required producer remains. Native module vulnerability scanning is additive; #1802 owns release and supply-chain replacement. |
| `CPython 3.14 compatibility` | Keep the required producer until #1804 approves the native distribution check from #1802. |
| `title-guard`, `body-guard` | Existing native governance commands; the body guard stays on the base revision. |

The Makefile exposes native commands beside the retained commands.
The Ground Control file records prepared commands without activating them.
The hook is delivered under `implementations/tooling/hooks/` and is not installed during this issue.
The activation owner provisions the reviewed verifier, scanner, and configuration before installing the hook.
Issue #1804 changes the active graph, hooks, and required check settings together.

## Repository ownership

The architecture model remains the complete module inventory in this checkout.
Every modeled module retains dependency, build, lint, test, and coverage checks.
The SDL and runtime configurations use their own checkout and model after the split.
They use no sibling checkout or implicit local module replacement.

The Makefile declares `go-verify-sdl` and `go-verify-runtime` as separate owner compositions.
Both preserve complete-module checks and vulnerability scanning.
SDL adds documentation checks; runtime adds live integration checks.
The canonical workflow retains the separate proof, qualification, regression, and admitted mutation producers.

SDL retains contract, language, governance, documentation, and formal authority checks.
Runtime retains operational, store, worker, live-conformance, and integration checks.
Issues #1895 and #1896 select these ownership sets at extraction and activation.
This issue creates no repository and transfers no source.

## Data flow and security

```mermaid
flowchart LR
    Caller[Operator or hosted CI] -->|fixed lane and explicit inputs| Graph[Native graph]
    Index[(Git index tree)] -->|selected immutable blobs| Hygiene[Hygiene checks]
    Files[(Selected checkout files)] -->|bounded regular bytes| Hygiene
    Lock[(Artifact lock)] -->|retained and worktree scans| Installer[Existing verified installer]
    Installer -->|verified executable| Scanner[Gitleaks in private directory]
    Reviewed[(Provisioned reviewed binary and rules)] -->|prepared native hook only| Scanner
    Hygiene -->|private copies| Scanner
    Model[(Checkout architecture model)] -->|complete module inventory| Graph
    Inputs[Research observer and solver] -->|explicit paths and digests| Graph
    Graph -->|fixed calls| Owners[Governance, research, proof, docs, and Go tools]
    Hygiene -->|path-only findings| Report[Structured stage report]
    Scanner -->|exit verdict| Report
    Owners -->|native verdict and findings| Report
```

| Threat and boundary | Control and verification |
| --- | --- |
| Partial staging hides a defect at the index boundary | Read one immutable index tree; test staged bad bytes against clean worktree bytes. |
| Repository path reads host secrets | Validate each path and component; refuse links and special files; test escapes and links. |
| Large or malformed inputs exhaust resources | Bound records, bytes, files, and child output; test each limit. |
| Tool acquisition substitutes an executable | Reuse exact locked installation; test admission errors and missing tools. |
| A scanner failure reports a pass | Propagate each nonzero result and startup failure; test both. |
| Incomplete qualification evidence reports a pass | Require the egress case and passed preflight, with no recorded skipped cases. |
| Diagnostics expose secret material | Keep raw child output and input bytes out of reports; test a synthetic marker. |
| A local invocation starts a full suite | Apply the existing hosted-runner gate before repository reads; test every new full lane. |
| Native preparation disables an incumbent gate | Retain active configuration and required producers; inspect workflow behavior and run targeted wiring checks. |

The caller trusts the checkout before executing its Go code.
These checks do not sandbox repository code or authenticate CI environment variables.
Artifact acquisition can use only destinations already admitted by repository policy.
No new schema, product API, normative rule, or research capture is required.
ADR-127 already assigns the graph owner and activation boundary.

## References

- [Git hooks](https://git-scm.com/docs/githooks) defines the commit and environment boundary.
- [GitHub Actions security](https://docs.github.com/en/actions/reference/security/secure-use) defines the workflow trust guidance.
- [Go rooted file access](https://pkg.go.dev/os#OpenRoot) defines rooted filesystem operations.
- [The documentation style guide](../explain/reference/documentation-style-guide.md) defines prose checks and protected material.
