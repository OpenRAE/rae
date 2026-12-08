# Go development-artifact admission preflight

Issue #2080 ports the development-artifact controls in [ADR-106](adrs/adr-106-developer-package-and-artifact-management.md).
The current amendments govern connected development and GitHub-hosted CI.
Use the existing Go tooling module. Keep the Python commands and gates active during qualification.

## Ownership and data flow

Reviewed repository files authorize exact inputs. The repository check reads tracked paths and reports policy violations without acquisition.

Selection admits one artifact, version, normalized platform and profile, or one exact host profile and its payloads.
It validates the owning documents and selected dependency closure before any cache access, transfer, installation or execution.
A selected operation can succeed independently of a failure elsewhere in the repository check.
Keep the policy root bound to the reviewed checkout. A caller's archive path or destination cannot choose the policy root.

Installation consumes the admitted selection and either explicit local input or bytes from a maintained client.
It verifies the raw object, admits the archive or executable layout, and verifies the installed identity before use.
Workflow steps consume verified paths and bounded result records. An observed version, locator, cache path or success marker grants no authority.

## Security boundaries

- **Policy and schema.** Use `artifacts.lock.json`, `admission-policy.json`, `selector-bindings.json`, `profiles/development-profiles.json` and the four schemas in `implementations/tooling/`.
  Preserve bounded, duplicate-free UTF-8 reads, offline schema resolution, closed objects and separate semantic joins.
  Check normalized identity uniqueness, class evidence, locator and profile joins, dependency cycles, denied digests, snapshot bytes and selector drift.
  Keep both Python projects' `pyproject.toml` and `uv.lock` and check generated constraints and smoke manifests against those authorities.
- **Artifact identities.** Keep downloaded bytes, installed files, installed trees, bootstrap identities and OCI descriptors distinct.
  Generic tools need raw and installed manifests. Bootstrap binds implementation, version, ABI and target.
  OCI distinguishes index, platform manifest, config, layers and ordered diff IDs when the policy requires a graph.
  Index-only inputs have their own rules. Native capabilities are observations.
- **Discovery and workflow policy.** Keep the Git index path set and reference working-tree read semantics. Parse candidates as data.
  Keep the closed Actions YAML rules from `implementations/tooling/action_policy_yaml.py`.
  Reject aliases, duplicate effective keys and malformed scalars. Preserve the reference handling of YAML 1.1 `on` and the distinct discovery parser profile.
  Native workflows own pins, triggers, job permissions and reusable input and secret declarations.
  Preserve the existing exceptions at their exact job and event boundaries. Reject `secrets: inherit`.
- **Credentials and network.** Qualification uses read-only contents access, pinned actions and `persist-credentials: false`.
  Bind validated profile IDs through quoted environment variables. Keep credentials and untrusted shell text out of argv.
  Keep curl's fixed executable, closed stdin, minimal environment, HTTPS-only transfers and redirects, native retries, and time and size controls.
  Reject URL user info, secret query keys and interpolation before invoking curl. Explicit local input failure is terminal.
- **Paths, archives and subprocesses.** Use no-follow opens with descriptor identity checks where the reference requires them.
  Bound archive paths, counts, expansion and trailers. Validate all members, including unselected ones, under each carrier's rules.
  A Debian decoder reads from a verified descriptor and exposes only the filesystem tar.
  Preserve `prlimit`, private regular output files, bounded output and process-group reaping.
  Keep proof and model-check sandbox rules with their callers.
- **Private persistence and execution.** Preserve ownership and permission checks, locks, private staging, durable publication and crash recovery.
  Keep the different binary and complete-tree policies for links, quarantine and repair.
  Handle interrupted APFS sealing under the lock and preserve the Linux durability guarantees. Verify content on warm reuse.
  Preserve the bootstrap archive's allowed root and verified destination layout. Keep the Go toolchain's new `GOROOT` separate from any existing installation.
  Keep the non-root development user, named cache volume, checked lifecycle command and restricted container runtime.
- **Findings and diagnostics.** Reuse `governance.Finding`, `Report` and `base/fault`.
  Match rule IDs, messages, nullable paths, sorting, deduplication, result shapes and exit status.
  Preserve silent checker success and the CLI distinction between usage errors, refusals and unexpected defects.
  The tooling evaluator has no general policy-exception filter.
  Write bounded diagnostics to stderr and keep stdout for reference data. Omit raw parser and process errors, candidate URLs, environments and credentials.

## Reuse and extension

- Start from `implementations/tooling/go/governance/artifact_*.go`.
  The vocabulary path already owns tooling schema validation, locator checks, platform normalization, source-snapshot selection and qualified curl acquisition.
  Share the existing rules with the new consumers. The current source-snapshot selector and in-memory generic transfer have narrower contracts than host, OCI and installed-tree operations.
- Use `governance` and `cmd/policycheck` for repository policy and reporting.
  Keep installation side effects out of the checker. Thin commands can bind CLI inputs and outputs to tooling operations.
  Reuse `repository.go`, `selected_file.go`, inert Python syntax and existing JSON, YAML and TOML parsing where their behavior matches.
  The ordinary governance YAML constructor and exception filter have different rules from tooling policy.
  Use the existing bounded `base/logrecord` convention if structured logs are needed.
- Reuse native clients and Go's standard file, hashing and archive primitives within the existing policy.
  The SDL module resolver and materialization archive have separate authorities and archive contracts.
  The analysis solver's process handling has a separate execution contract. It cannot replace native decoder limits or process-group cleanup.
- The extension seam is a reviewed lock entry and profile join, plus a fixed carrier or operation selected by tooling code.
  Extend existing selectors and installer policies when a platform or artifact uses an admitted carrier.
  Keep the 256 MiB generic and 2 GiB large-object transfer ceilings distinct. Stream large objects.
  Keep package-defined execution rules out of policy data. A lock entry must never carry an executable command or arbitrary installer callback.
- Preserve existing identity encodings. Host-policy evidence and installed-tree and installation-policy digests depend on serialization details.
  A Go encoder's field sorting, escaping or whitespace can produce different bytes even when two decoded documents are equal.
  Keep the evidence hash used by the retained proof and release callers available from its current Python owner.

## Qualification and cutover boundaries

- Use `bootstrap-qualification.yml` to run the Go candidate after the incumbent installs the locked compiler.
  The candidate cannot bootstrap the compiler that builds it. Do not select a runner's preloaded Go or `actions/setup-go`.
  Keep the Go directives tied to the artifact lock through `selector-bindings.json`.
  Use each module's reviewed `go.mod` and `go.sum`, `GOTOOLCHAIN=local`, `GOFLAGS=-mod=readonly` and `GOWORK=off`.
  Keep the tooling module's `tool` declarations and reject version-suffixed `go run` or `go install` as acquisition routes.
  Check that missing or altered reviewed sums refuse verification and that the build leaves the lock files unchanged.
- Keep the Linux x86-64, Linux arm64 and macOS arm64 host qualification and the clean Linux x86-64 container lane.
  In the container, retain the native Dockerfile and `devcontainer.json` as configuration authority.
  Keep frozen uv sync, disabled Python downloads and relocated virtual-environment recovery.
  Give each implementation its own private test state. Exercise cold installation and warm verification for each.
  Validate paths used in Actions outputs and `PATH` against the verified root. Refuse values that can add lines to Actions output files.
  Keep result uploads bounded and tied to the tested commit.
- Keep the Gitleaks, OSV-Scanner and Vale wrappers on the shared installer. Keep tool-specific options and result meanings with their callers.
  OSV's clean, findings and scanner-error outcomes are distinct. Its JSON reports, Go module and Python lock targets, and separate networked CI job remain in force.
  The Temporal utility admits one exact local test executable under the existing hosted-job boundary. It adds no product runtime dependency.
- Use the frozen Python reference and the native governance parity tests as the comparison pattern.
  Compare the same repository state and capture machine results, failure order, exit codes and deliberate silence. A clean checkout alone cannot prove parity.
  Include parameterized input limits, malformed inputs and defect fixtures, including #1137, #973, #1217, #1219, #1220, #1221, #1238, #1313, #1362 and later workflow-policy cases.
  Test live client behavior and concurrent or interrupted publication in CI. Use explicit targeted tests locally.
- The incumbent source scan covers Python and selected script and configuration formats. It does not inspect Go acquisition call sites.
  Keep that parity surface and close the Go path through the declared tooling ownership, reviewed native process call sites and Go-specific negative evidence.
  Do not count Python scan parity as evidence that Go cannot bypass admission.
  Use `tools/check_go_module_inventory.py` and the canonical Go lint, architecture, regression, coverage and mutation gates.

## Design and scope limits

Before Go code changes, the implementation design must declare package owners, imports and typed interfaces in `implementations/architecture.json`.
Its owning design and generated view must match those declarations. Pass `archcheck -design` on that changed model before coding.
Apply the [Go engineering standards](adrs/adr-123-go-engineering-standards.md) and [architecture model rules](adrs/adr-124-go-architecture-model.md).
This preflight records constraints. It does not declare or approve the future Go API.

Keep release tooling and release workflows with #1802. Keep Python gate changes and removals with the stated cutover boundaries.
Read release workflows where the existing policy inspects them. Preserve their permission and credential checks.

Follow the [runtime ownership decision](issue-1891-runtime-repository-boundary.md) for executable ownership and provenance.
The split grants no new runtime dependency, service, credential, publisher or behavior change.
Keep this work in development tooling. Do not introduce a downloader, package manager, workflow inventory, cache service or published SDL schema.
