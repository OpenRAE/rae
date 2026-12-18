# Go release tooling architecture preflight

This note sets design limits for issue #1802. It does not plan the work or activate a release.
Sources were inspected at `8cf8d43153d163931df00c6cc78ef3fa139d678c` on 2026-12-18.
The issue's runtime-split amendment and the current ADR-107 amendment govern this work.

## Release boundary

Preserve [ADR-107](adrs/adr-107-artifact-promotion-and-release-admission.md), including its #1313 scope reduction.
Do not restore the old enterprise services or offline-operation rules.
Keep the Python tools, release config, admission gates and preview workflow active until #1804.
Prepare an isolated native dry run. Keep the current release path active.

A dry run builds, tests, attests and admits the outputs. It has no publication credential.

PR dry runs cannot obtain signing authority or satisfy production admission.
Test real signing in the existing trusted GitHub workflow.

The proposed initial binary target is `linux/amd64`, the sole configuration in `implementations/architecture.json`.
Bootstrap qualification on Linux arm64 and macOS arm64 is not release qualification.
Record the accepted artifacts and platforms through the normal ADR-107 amendment process. Do this before code depends on the decision.
Do not edit accepted ADR text without its amendment record and pin update.

| Publisher | Artifact boundary |
| --- | --- |
| `rae` | The existing product module `github.com/OpenRAE/rae/implementations/go`, including its embedded contract corpus; a versioned `raes-mcp` binary archive for each accepted target |
| Runtime repository, through #1895 | Its released runtime module, composed `raes` binary and existing runtime artifacts, against an exact released SDL module version |
| Neither publisher | A replacement Python wheel, sdist or CPython closure; an SDL-owned installation of `raes`; a new registry or service |

Binary archives contain the executable and applicable licenses/notices.
Admission binds the final archive bytes. It also binds the contained executable that the smoke test used.
The module is platform-independent source, not a binary target.
Keep the corpus with its existing generator and embedded owner. Do not create another contract bundle authority.

If a source archive becomes a release subject, admit and test its bytes too.
GitHub-generated source downloads are not tested or admitted by default.

The current Python release number is `12.0.0`. It is not valid for a Go module by default.
The product module has no `/v12` suffix and lives in a repository subdirectory.
Resolve semantic import versioning and subdirectory tag naming before choosing the launch module tag.
Do not silently reuse the root Python tag or change public import paths as a packaging convenience.

Keep executable version, module version, release tag and source SHA distinct. Check each join between them.

After #1804, SDL and runtime versions and schedules are independent. The first launch remains coordinated.

## Authority and state

Keep `resolved -> source-verified -> built -> artifact-admitted -> publication-authorized`.
The ADR amendment must replace the Python destination states. Name the accepted Go publication states in their place.
Do not simulate a successful PyPI publication after PyPI leaves the graph.

Record failure, skipped, absent, cancelled and infrastructure-error outcomes explicitly; none grants admission.
Every `always()` job must require success from every required producer.
The matrix result must reject missing, duplicate or failed targets. It must reject incomplete evidence too.
The release stops if any target fails. A partial set cannot pass.

```mermaid
flowchart LR
    Policy[Protected workflow and reviewed policy] --> Resolve[Resolve exact release identity]
    Resolve --> Verify[Canonical exact-SHA verification]
    Verify --> Build[Isolated build and installed-byte smoke]
    Build --> Sign[Separate provenance attestation]
    Sign --> Admit[Trusted verifier and policy admission]
    Policy --> Admit
    Admit --> Handoff[Validated subject manifest]
    Handoff --> Publish[Credentialed publisher: rehash and reconcile]
    Publish --> Destination[Existing approved release destination]
```

Build and verification jobs receive read-only permissions and no publication credential.
The attester has only read, attestation-write and signing OIDC permissions. It runs no candidate executable.
Admission must use trusted verifier code and policy from the protected workflow revision. Keep both outside the candidate tree.
Candidate scripts, candidate binaries and candidate policy cannot authorize their own release.

Credentialed publishers check out no candidate source and execute no candidate tools.

Manual dispatch cannot select arbitrary privileged workflow code or a new destination.
After any approval, recheck repository, release ID, tag, source SHA and destination state. Repeat this check immediately before publication.

## Cross-cutting boundaries and reuse

| Layer | Canonical incumbent and required treatment |
| --- | --- |
| Workflow authentication and authorization | Start from `.github/workflows/release-please.yml` and `canonical-verification.yml`. Keep the checks in `tools/tooling_artifact_policy_actions.py` and native `governance/tooling_workflows.go`. Preserve exact-SHA verification, trusted-ref admission, action pins, explicit permissions, named secrets, and `persist-credentials: false`. |
| Policy/configuration shapes | Use `implementations/tooling/{artifacts.lock.json,admission-policy.json,selector-bindings.json}` and `implementations/tooling/profiles/development-profiles.json`. Keep their existing schemas. Reuse `governance.Check`, `Bind`, `BindHost` and `ToolingPolicyDigest`. The candidate index supplies no policy. It cannot choose producers, targets, sidecars or policy hashes. |
| Workflow YAML and bindings | Reuse `governance/tooling_workflow_yaml.go` and its tooling constructor. Refuse aliases and duplicate keys. Keep scalar semantics and the YAML `on` key. Match each reusable workflow input/secret to its declaration. Bind step/job `env` values as scalars. Do not hide objects in `env`. |
| Go build inputs | Use the #1773/#2080 admitted bootstrap through `bootstrap.InstallGo`. Reuse `devtool.Ensure`. Keep reviewed `go.mod`/`go.sum` and selector bindings. Set `GOTOOLCHAIN=local`, `GOENV=off` and `GOWORK=off`. Use read-only modules and verified sums. Do not use runner-selected Go, `actions/setup-go`, versioned tool downloads, local `replace`, or sibling checkouts. |
| JSON and record shape | Reuse `base/ingress` for bounded strict JSON. Then check typed shapes and meaning. Keep the 4 MiB evidence and 1 MiB verifier-output ceilings. Keep integer limits. Refuse duplicate roles, paths and filenames. Check types, digests and versions. Refuse booleans as sizes and non-finite numbers. Map parse failures to stable release refusal codes. |
| File/archive boundary | Reuse the confined repository and selected-file readers in `governance`. Use the #2080 `archive`, `install` and `acquire` owners where their contracts apply. Open only regular files without following links. Bound each read and keep paths within the release root. Hash the descriptor actually consumed. Use private staging and atomic handoff. Reject residue from an earlier failed run. |
| Attestation verification | Use `tools/release_evidence_verifier.py` as the reference. Keep maintained `gh attestation verify`. Restrict the repository and signer. Close stdin and bound time and output. Require exactly one clean verified result. Match its issuer, repository and workflow to policy. Do not implement signature or certificate verification. |
| Host process and secret exposure | Follow `internal/verification/process.go` for fixed argv, minimal environment, timeout/cancellation and process-group cleanup. Its environment omits `GH_TOKEN`. The verifier adapter must bind only the required scoped read token. Never put tokens in argv, URLs, build flags, evidence, Actions outputs or logs. Bound output while the child runs. Do not buffer it without a limit. |
| Errors and observability | Reuse `base/fault`, the tooling command boundary and ADR-116. Keep stable release/verifier codes. Separate expected refusals from defects. Keep status 70 for unexpected defects. Add no parallel exception hierarchy. Print no raw parser/process errors. Follow the value-free `logrecord` convention if logs are needed. Tooling cannot import another module's internal logging package. |
| Persistence and publication | Reuse `release_evidence_publication.py` and the current workflow. Keep its same-byte handoff and destination checks. Store files, digests and admission evidence. Add no database or service. Refuse missing, extra or replaced files. Refuse conflicting assets and uncertain destination responses. Recover with the original admitted bytes. Never overwrite, move a tag, rebuild or use `--clobber`. |
| Contracts and authority | Release evidence is tooling data. It grants no runtime or SDL trust. Keep operational formats with their existing tooling owner. Any necessary published contract change needs `contracts/schemas/`, publication entries and generator parity. Do not add a second schema tree or duplicate DTOs. |

The existing readers and process helpers include private functions.
Reuse them within their owner. Expose a small owner operation through the architecture model only when needed.
Do not copy them into a new release utility package or import an unrelated runtime subsystem to reach them.
The release command remains a thin tooling adapter; repository checks remain with `governance`.

## Evidence and compatibility

Use the existing CycloneDX 1.6 output convention and maintained provenance action.
Bind each SBOM to exactly the archive/binary or source subject it describes.
Read the modules from the executable's build information. Check them against reviewed module metadata and sums.
Do not label every dependency in the tooling module as a shipped runtime dependency.

Record toolchain identity, build flags, target and CGO mode. Record native inputs, module locks, workflow actions and policy hashes as separate fields.
If CGO is enabled, admit and test its compiler, libraries and runtime dependencies. Do not assume a Go binary is static.

Test extracted release bytes outside the checkout. Supply no Python, uv, source-path or undeclared host dependency.
Reuse the external consumer fixture in `implementations/go/testdata/consumer` to check module use outside this repository.
Check that the released module contains its embedded corpus and required notices without reading the repository root.
Keep ARCH-015's public-import and SDL-to-runtime dependency boundaries in the release build.

Check `raes-mcp` through a real protocol handshake. Startup alone does not prove a working release.
Report versions through the existing SDL release owner and runtime `runtime/release.Version`. Use the latter's existing linker seam.

The index itself and every required sidecar need attestations, as do all published subjects.
Require complete target/role coverage and exact subject relationships. A set of valid digests does not prove these joins.
Get repository, source SHA, workflow ref/SHA, run ID/attempt and release ID/tag from trusted context. Bind these to policy and output identity.

The Python `verify_admission` records workflow fields but does not compare both. Do not repeat that gap.

Cryptographic producer verification and release/run association are separate obligations.
A valid signature from an approved workflow must not admit another run's evidence.
The publisher must rehash admitted evidence as well as distributions after transport.
Manual dispatch must bind the resolved release SHA, not assume that `GITHUB_SHA` identifies the candidate.

Provenance must distinguish the protected signing workflow revision from the source revision whose bytes were built.
The current verifier invokes runner-provided `gh`; record its trusted executable source and version rather than claiming the artifact lock admits it.
Do not resolve verifier tools through a candidate-controlled `PATH`.
Keep Git/module configuration overrides and caches from substituting candidate or unreviewed content into the trusted verifier.

Preserve machine findings for inputs that the reference handles. Keep failure order and stdout/stderr behavior.
Native roles and module SBOMs have different meaning from wheel/sdist documents. Do not reuse the old format as if its meaning were unchanged.
Version the native format where meaning changes. Reject unsupported formats.

Keep reference parity fixtures in tests only. Justify Python-only exclusions through #1804. Do not weaken retained checks.

The extension seam is a closed, reviewed release profile: component identity, target, archive role, required evidence and destination.
Use one trusted profile to drive the expected set and bind its identity/hash in evidence.
Use the existing profile and selector authorities where their schemas fit. Do not create a parallel artifact inventory.
Candidate metadata cannot shrink that set or select executable commands, policy code or publication endpoints.

A second qualified target should extend profile data and CI qualification, without rewriting admission and publisher logic.
The profile holds data. It cannot run code or grant access.

Runtime adapts its own repository/workflow provenance through #1895; never copy the SDL producer identity or credentials.
No cross-repository transfer or destination creation is authorized by this note.

## Verification obligations and limits

The reference is all `tools/release_evidence*.py` modules and their callers, not admission alone.
Retain the lessons in these tests:

- `test_issue_1226_{release_admission,attestation_verifier,release_evidence_cli,evidence_documents,runtime_closure,target_markers}.py`;
- `test_issue_1227_release_publication.py`, `test_issue_1414_release_upload_repository.py`, and `test_release_workflows.py`;
- Python closure and tooling-policy tests for controls that survive removal of Python packaging.

Cover replay, forged producer, malformed/oversized input, path races, missing target and absent signature cases.
Also cover output-write failure, stale handoff files, cancellation, transport failure and partial publication recovery.
Test workflow behavior and policy acceptance, not only YAML text or command construction.
Use the existing frozen-reference comparison pattern on the same repository state.
Run only explicit targeted cases locally; full, integration, fuzz, mutation and completion suites belong to CI.

Before Go implementation, declare owners, packages, imports, external entries and exact exported APIs in `implementations/architecture.json`.
Pass `archcheck -design` on that changed model; this note does not substitute for that gate.
Reconcile `release-please-config.json`, its manifest, `run.cjs`, version owners, canonical verification, Make targets and release workflow tests.
The current `run.cjs` assumes one root package and `v<version>` tags. Changing only the Release Please release type is insufficient.
Keep module coverage aligned with `tools/check_go_module_inventory.py` and the canonical native verification graph.

Keep #1804 activation separate from #1802 preparation and #1895 runtime wiring.
Do not add a generic workflow engine, package manager, exception framework, custom cryptography, release service or duplicate validation pipeline.
Do not change runtime authentication, persistence, published SDL semantics, historical evidence, release history or Python gates.
