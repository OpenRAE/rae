# Issue 2109 version reset preflight

[Issue #2109](https://github.com/OpenRAE/rae/issues/2109) requests version `0.13.0` and breaking releases without a major bump.
This note records design boundaries before implementation.
It does not change release configuration, package versions, or publication state.
The inspected source revision is `abd0b6d219`.
The issue has no Requirements section; use the requirement-free workflow route.

## Decision and scope

Keep the existing single-package Release Please path.
Use the root package's `bump-minor-pre-major: true` setting in `release-please-config.json`.
Keep ordinary features as minor releases and fixes as patch releases.
Do not enable `bump-patch-for-minor-pre-major` or replace the versioning strategy.

The intended classification from `0.13.0` is:

| Change | Next version |
| --- | --- |
| Breaking title, including a hidden maintenance type such as `refactor!:` | `0.14.0` |
| Any type with a `BREAKING CHANGE:` footer | `0.14.0` |
| Nonbreaking `feat:` | `0.14.0` |
| Nonbreaking `fix:` or `perf:` | `0.13.1` |
| Only hidden, nonbreaking maintenance types | No release candidate |

Breaking-change notes and Conventional Commit markers remain mandatory inputs.
Do not hide a breaking change to obtain a smaller version bump.
The [pinned engine's default strategy](https://github.com/googleapis/release-please/blob/v17.6.0/src/versioning-strategies/default.ts) supports this pre-1.0 rule.
That option affects only versions below `1.0.0`.
This design keeps normal automatic releases on `0.y.z`; promotion to `1.0.0` needs a separate explicit decision.
It does not establish a permanent post-1.0 policy.

The reset is a one-time exception to the routine version ownership rule in `.gc/plan-rules.md`.
Issue #2109 explicitly authorizes resetting the manifest and the dedicated build version to `0.13.0` together.
Release Please owns subsequent updates and `CHANGELOG.md`.
Do not make manual version edits part of the normal workflow.

The maintained rubric in `docs/explain/releasing.md` and `.gc/plan-rules.md` must describe the selected configuration accurately.
The existing [ecosystem policy](../../specs/evolution/versioning-deprecation-and-migration.md) already permits pre-1.0 minor breaking releases.
No new ADR, version registry, or policy framework is needed.

## Release boundary and existing tag

On 2026-12-12, local Git and the GitHub API both exposed annotated tag `v0.13.0`.
Its tag object is `f8197626f90bade31b497f38de323b1d6ed12df7`.
It resolves to `71729f39bcdc008c2de4c5175db968e3339f7f2c`, also named by `v13.0.0`.
GitHub reported a valid tag signature.
This is an existing reset boundary, not a tag to create or move during implementation.
Recheck its identity before relying on it in release maintenance.

`implementations/tooling/release-please/run.cjs::useReleaseRange` resolves the manifest version's tag and verifies its ancestry.
The alias preserves the previous release boundary without replaying older commits.
The pinned [manifest reader](https://github.com/googleapis/release-please/blob/v17.6.0/src/manifest.ts) selects the manifest's exact version.
It can use a matching tag when no matching Release object is found.
Do not replace that behavior with highest-version sorting or a custom tag alias table.

The alias commit still contains build version `13.0.0`.
It is not a publishable `0.13.0` distribution source.
The API returned 404 for its Release object; that alone does not establish public artifact absence or private Release state.
Do not dispatch publication for this alias or relabel historical distributions.
A later release uses a fresh version and a commit whose build metadata matches its tag.
The issue requires the repository reset and classification behavior, not publication of a new `0.13.0` artifact.

Preserve all published tags, distribution bytes, release notes, and historical research revisions.
Do not rewrite `13.0.0` evidence as `0.13.0` evidence.
Under [Python version ordering](https://packaging.python.org/en/latest/specifications/version-specifiers/#final-releases), `0.13.0` is lower than `13.0.0`.
The reset does not provide an automatic upgrade path from the previous release series.
Any consumer adoption guidance must state this and distinguish source installation from an existing published artifact.
Do not add an epoch, rename the distribution, yank old releases, or alter package-index state to conceal that ordering.

Any open release PR must be reviewed against the reset configuration before merge.
Do not merge an old major-release candidate based on checks from before the reset.
Do not retain a `release-as` override that pins each later release to `0.13.0`.
An explicit `Release-As:` override can bypass normal bump selection; promotion to `1.0.0` remains a deliberate release decision.

## Canonical owners and extensibility

| Concern | Existing owner and required boundary |
| --- | --- |
| Release configuration | `release-please-config.json`, root package `.` with `release-type: python`, and `.release-please-manifest.json`. Keep the single root package and existing changelog visibility. |
| Build and displayed version | `implementations/python/packages/raes/_version.py`, its `x-release-please-version` marker, and Hatch's dynamic version in `implementations/python/pyproject.toml`. Preserve exactly one marked literal. |
| Runtime consumers | `raes.__version__`, `raes_cli.entrypoint`, `raes_runtime.control_plane_api`, and `docs/public/conf.py` derive from installed metadata. Preserve `0.0.0+unknown` when unavailable. Do not add a `0.13.0` fallback. |
| Commit selection | `run.cjs::useReleaseRange` and `maintainReleasePr` own complete ancestry selection, upstream PR metadata, manifest agreement, and main-head checks before writes. Keep refusal for missing tags, non-ancestor tags, incomplete history, and search-depth exhaustion. |
| Classification | Pinned Release Please `17.6.0`, `run.test.cjs`, and `.github/workflows/release-classification.yml`. Use the engine's parser, strategy, notes, and candidate generation. Do not duplicate them in Python or shell. |
| Packaging and tool supply | Existing Hatch hooks, Python closure helpers, artifact locks, and the locked Node tooling. Keep package name `raes`, bundled contracts, action pins, and `npm ci --ignore-scripts`. No dependency upgrade is needed. |
| Governance | `tools/check_pr_title.py`, `.github/workflows/pr-title-lint.yml`, `.gc/plan-rules.md`, and `docs/explain/releasing.md`. Preserve release-bearing breaking markers and normal promotion authority. |
| Evidence and publication | `.github/workflows/release-please.yml`, `tools/release_evidence*.py`, and `implementations/tooling/admission-policy.json`. Keep exact source, tag, artifact, producer, and byte identities. |

The configuration flag is the extension seam for the next deliberate release-policy change.
It belongs on the existing package configuration, not in the ancestry adapter or runtime package.
The release test fixture should accept its base version as a parameter.
It must support both pre-1.0 cases and the existing post-1.0 regression cases without rewriting fixture internals.

Simulate the older high-version release and the lower alias together, including tag-only fallback.
The fixture must represent annotated tags as commit identities consistently with the upstream API adapter.
Do not hard-code `0.13.0` as the base for every future test.

## Cross-cutting security and validation

| Layer in scope | How the design satisfies it |
| --- | --- |
| Configuration parsing | Use supported Release Please JSON booleans in the existing package entry. Both action and adapter consume that configuration. Exercise the pinned engine, not only a JSON shape assertion. |
| Workflow shape and trust | Preserve `implementations/tooling/action_policy_yaml.py` and `tools/tooling_artifact_policy_actions.py` checks for safe YAML, unique keys, scoped permissions, immutable pins, and declared reusable inputs. No workflow shape change is required. |
| Environment and credentials | Keep `GH_TOKEN` in the existing trusted release step. Classification stays read-only. Keep `persist-credentials: false`, job-scoped permissions, and separate signing and publication jobs. No new environment binding, secret, PAT, or credential scope is needed. |
| Host and process boundary | `run.cjs` uses `execFileSync` with separate Git arguments. Its stable-version and exact-SHA checks remain intact. Do not interpolate version data into shell code or place tokens in process arguments, Git URLs, or logs. |
| Release identity | Preserve the workflow's strict stable tag grammar, annotated-tag dereference, exact SHA equality, main ancestry, Release id, and draft-state checks. `0.13.0` satisfies the numeric grammar without relaxing it. The alias's artifact mismatch must still fail. |
| Artifact and evidence admission | Reuse `tools/release_evidence_admission.py` and `tools/release_evidence_publication.py`. Trusted tag version must match admitted wheel/sdist names; producer policy and subject digests remain authoritative. Preserve newline-safe scalar outputs and immediate publisher rehashing. |
| Publication authorization and persistence | Keep canonical verification at the tagged SHA, required container verification, separate credentialed publishers, and per-destination byte reconciliation. Git history, release records, and artifact digests remain the persistence model. No database or release-state store is needed. |
| Errors and observability | Retain adapter failure diagnostics, workflow job status, and `AdmissionError` with stable codes. Preserve bounded refusal messages and existing operational logging in Python tooling. Add no exception hierarchy, log pipeline, or runtime error envelope. Never log credentials, environment dumps, or raw authentication responses. |
| Source and historical evidence | `tools/research_evidence.py::release_managed_source_bytes` normalizes exactly one marked version literal. Preserve that shape and historical pins. The reset does not justify new evidence formats or rewriting captures. |

Keep the existing tool selector bindings in `implementations/tooling/selector-bindings.json` tied to the artifact lock.
The package reset does not change Python, Node, or tool versions.
The dynamic root package has no release version in `implementations/python/uv.lock`.
Do not relock dependencies or replace unrelated version strings to reset the package.
Keep the shared list of release-managed files used by workflow path filters and `test_release_workflows.py`.
The configuration change must still trigger normal checks.

Application HTTP authorization, SDL environment-value binding, contract DTO validation, and runtime repository interfaces do not gain new inputs here.
Keep those layers unchanged; the package version does not become an authorization input or a contract discriminator.
Contract `v1`/`v2` lineages, schema stability, scenario/module versions, apparatus identity, and package release numbers remain separate concepts.
The reset does not relax schema publication, deprecation, removal, or compatibility obligations.

## Verification obligations and limits

Reuse `run.test.cjs` for behavior through the pinned `Manifest` engine and the existing ancestry adapter.
Cover breaking titles, footer-only breaks, PR overrides, hidden maintenance changes, mixed commits, ordinary features, and fixes.
Retain breaking notes, older-dated commit inclusion, partial-history refusal, and main-advance fencing.
Show that the lower alias wins over a higher historical version when the manifest selects it.
Check both the tag-only boundary and a later normal release with a matching Release object.

Mutation evidence should show that removing the configuration flag causes the pre-1.0 breaking-release assertion to fail.
Keep the existing post-1.0 expectations; the new flag does not change them.

Reuse focused cases in `test_release_workflows.py`, `test_version_classification.py`, and `test_issue_1227_release_publication.py` for shared boundary regressions.
An installed distribution can retain stale metadata after editing the version source.
Rebuild or reinstall through existing tooling before claiming installed CLI, API, or docs output proves the reset.
Build, installed-artifact, full verification, integration, and fuzz suites remain CI/CD responsibilities.
Run only explicit relevant unit cases and changed-path policy/prose checks locally.
No release, upload, tag mutation, or live backend action is a design acceptance test.

This preflight does not implement the reset or its regression tests.
It does not authorize publication, merge, changes to external controls, or consumer package-index migration.

## Preflight evidence

Five existing regression cases passed at the inspected revision.
They cover workflow/engine wiring, refusal of wrong-version wheel and sdist names, and the CLI/API missing-distribution fallback.
They do not prove the unimplemented reset.
The changed-file policy check passed before and after the note was added.

The normal `docs-prose` session stopped during frozen environment setup because dependency downloads could not resolve DNS.
The existing verified local Vale and STE tools then checked this exact path; both passed.
The whitespace check passed.
Release Please behavior tests did not run locally because its Node dependencies were absent.
The engine decision above also cites the inspected upstream `17.6.0` source.
