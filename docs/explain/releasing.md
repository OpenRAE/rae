<a id="releasing-raes-via-raes"></a>

# Releasing OpenRAE

Use this guide to understand release authorization, artifact checks, and recovery.
The maintainer approves promotion from `dev` to `main` and the Release Please PR.
Do not execute a release or deployment to test documentation.
For generated release entries, read [CHANGELOG.md](../../CHANGELOG.md).
For license boundaries, read [LICENSE](../../LICENSE) and [component notices](../../THIRD_PARTY_NOTICES.md).

`openrae-sdl` is published to **PyPI**, and releases are automated with
[release-please](https://github.com/googleapis/release-please) (#684). You never
hand-edit the version or `CHANGELOG.md`: release-please derives both from the
Conventional Commit history on `main`.

`openrae-sdl` ships the published contract corpus as package data.
Thus an installed wheel supports `raes conformance backend` and SDL semantic validation. Every release binds the code and the corpus in one versioned artifact
(#537). PyPI publication additionally requires the repository's canonical
verification graph to pass for the exact commit named by the release (GOV-928).

<a id="how-a-release-happens"></a>

## Release sequence

1. Feature PRs **squash-merge** (into `dev`, then promoted to `main`) with a
   Conventional Commit **PR title** — the squashed commit is what release-please
   reads. The required `title-guard` check enforces the shape.
2. A releasable Conventional Commit on `main` starts `.github/workflows/release-please.yml`.
   It maintains a release PR titled `chore(main): release X.Y.Z`.
   That PR bumps the version and regenerates `CHANGELOG.md` from commits since the last release. Documentation and
   maintenance-only pushes do not create a release PR.
3. **Merge that release PR.** Release Please tags `vX.Y.Z`, creates a **draft**
   GitHub Release, and returns the commit SHA that it tagged. Forced tag creation
   keeps draft releases discoverable by Release Please. The release workflow
   requires that tag and SHA to match and that the commit belong to `main`.
4. The workflow invokes `.github/workflows/canonical-verification.yml` for that
   exact SHA. CI uses this same verification graph for the exact commit.
   It runs the nox test, coverage, policy, contract, and proof lanes in concurrent jobs.
   The coverage floor remains 90%. The
   release caller leaves the SonarCloud quality gate disabled. It does not poll
   branch status or accept a check from another commit.
5. A read-only job checks out the verified SHA.
   It builds the corpus-bundled wheel and sdist.
   It checks the corpus in both archives.
   It installs each exact artifact in a separate fresh environment.
   It runs `raes conformance backend --profile provisioning-only` outside the checkout.
6. An admission job downloads those distributions and their evidence.
   It runs full evidence admission.
   It checks that the admitted wheel and sdist filenames match the resolved tag version. This is the last job permitted to run repository code.
   On success it exports four validated scalars as job outputs.
   These are the wheel and sdist basenames and their SHA-256 digests. A refused release exports nothing.
7. Only those tested distributions cross into the `pypi` environment. Each publisher downloads the artifact.
   It requires exactly the two admitted filenames.
   It rehashes the bytes against the admitted digests immediately before the destination operation. Neither publisher checks out or executes repository source.
   Publication credentials never coexist with candidate code in the same job.
   The publishers make identity checks over the API.
8. Each destination is then reconciled independently — this is deliberately
   not a transaction:
   - **PyPI.** The workflow queries the release's JSON API before uploading.
     PyPI reports a SHA-256 for every stored file.
     An "already exists" answer is not proof of byte identity. If every expected file is present with matching bytes, no upload is needed.
     A missing file leaves that upload pending.
     A same-name file with different bytes fails the run. An unreachable or unexpected API response fails
     rather than being read as "not published".
   - **GitHub.** The job revalidates the Release object id, draft state, exact tag ref, and fully dereferenced commit SHA.
     It reconciles each distribution and retained evidence asset separately.
     GitHub publishes no server-side asset digest, so presence comes from the
     Release's asset listing and identity from a byte comparison. Exactly three
     outcomes are allowed: matching existing bytes (already published),
     confirmed absence (upload, then read the stored bytes back and compare),
     or failure. A failed asset listing or download never establishes absence.
     A transient API error cannot cause an overwrite.
     Nothing is ever overwritten. The Release identity is re-read after
     attachment before the numeric Release id is made public.

   Keeping these jobs separate means a failed attachment or finalization is
   retried without attempting a second PyPI upload. A public-finalization response can be lost after GitHub applies it.
   Before accepting that public Release, the retry downloads and byte-compares both attached distributions.
   It also rechecks the id, tag, and commit SHA.

GitHub exposes draft Releases only to push-capable identities. Consequently,
the release-resolution job and the pre-PyPI revalidation job each need
job-scoped `contents: write` even though their release operations are reads.
The workflow default, canonical verifier, real-container gate, and build job
remain `contents: read`; the GitHub finalization job already needs write access
for attachment and publication. Checkouts in either write-scoped job must not
persist the elevated credential, and the permission correction must not
introduce a PAT or long-lived publication secret.

The maintainer authorizes a release by merging its Release Please PR; artifact
building and publication are automated afterward. Feature PRs never touch
`CHANGELOG.md` (release-please owns it), so there are no fragment collisions.

## Version rubric (PR-title type → bump)

| Type | Releases? | Bump |
|---|---|---|
| `feat` | yes | minor |
| `fix`, `perf` | yes | patch |
| Any type with `!` / `BREAKING CHANGE:` footer | yes | minor below 1.0.0; major from 1.0.0 |
| Nonbreaking `docs`, `style`, `chore`, `refactor`, `test`, `ci`, `build` | no | — |

The Python Release Please strategy normally includes `docs` in visible release
notes. `release-please-config.json` explicitly hides that section alongside
maintenance types, so a documentation-only change does not produce release
notes and therefore does not propose a release. A later `feat:`, `fix:`, or
`perf:` can still produce a release and include those changes in its history.
Use `feat:`/`fix:` for consumer-visible changes so release-please cuts a release.

Breaking changes in hidden maintenance sections still produce a release
and a breaking-change entry. For example, `refactor!:` is release-bearing even
though an ordinary `refactor:` is hidden.

Release PR maintenance uses the exact Git ancestry difference from the manifest
version's tag to the main head. This includes older-dated feature commits merged
after that release, which the upstream chronological API walk can omit (#1841).
The adapter retains upstream PR metadata and refuses incomplete API history;
it never builds notes from a partial range. The workflow tests this behavior
against the pinned engine before maintaining release PRs. If main advances
during a queued run, rerun the workflow for the current main head.

Issue #2109 reset the version to 0.13.0. Tag `v0.13.0` marks the same commit as `v13.0.0`.
That tag is the release range start for the next release. It is not a published 0.13.0 artifact.
Python version order puts 0.13.0 below 13.0.0, so an installer does not upgrade from 13.0.0 to the 0.y.z line.

This corrects future release calculation. It does not rewrite already published
10.4.0/10.5.0 artifacts or historical notes. A corrective release must use a new
version through the normal reviewed release PR; published tags and distribution
bytes must not be replaced.

## Configuration

- `release-please-config.json` — package at repo root (so `CHANGELOG.md` stays at
  the root), `release-type: python`, `package-name: raes`, and explicit
  changelog-section visibility. `bump-minor-pre-major: true` makes a breaking
  change a minor release below 1.0.0. The actual version literal lives in a dedicated
  OpenRAE package file and is bumped via `extra-files`
  (`implementations/python/packages/raes/_version.py`).
- `.release-please-manifest.json` — the version source of truth: `{".": "X.Y.Z"}`.
- `implementations/python/packages/raes/_version.py` — build version source
  (release-please rewrites it). `raes.__version__` derives from the installed
  `openrae-sdl` distribution metadata.
  The `raes` and `raes-mcp` console scripts are the only current commands.
- `.github/workflows/canonical-verification.yml` — reusable exact-commit
  verification graph called by both ordinary CI and the release workflow. Its
  input is a full commit SHA, not a branch or tag; the proof-bearing nox job
  checks out and binds itself to that value.
- `release-please-config.json` creates releases as drafts and forces the tag to
  exist immediately. Only the gated GitHub publication job removes draft state.

## Release evidence: SBOM, build inventory, and provenance

Every release produces evidence bound to the exact bytes it publishes (#1226):

- **Runtime SBOMs** in CycloneDX 1.6, one for the wheel and one for the sdist.
  Each names the distribution's runtime dependency closure with its dependency
  edges, and binds the SHA-256 of the artifact it describes.
- **A build/tool/native input inventory**, recorded separately from runtime
  dependencies. It carries the interpreter, closure profile, build backend, reviewed tool inputs, pinned actions, and lock and policy hashes.
  It also records the repository, source commit, producer workflow, run id, and run attempt.
- **A release evidence index** binding the published subject set and every
  evidence document by size and digest.

The runtime SBOM is **not** a dump of the smoke environment. That environment installs the full projected requirements and then the candidate with `--no-deps`.
It also holds the published `dev` and `docs` extras.
Reading it back would incorrectly classify Sphinx and pytest as runtime dependencies of `openrae-sdl`. The closure
is instead reconciled from three independent sources: the built wheel's own
`Requires-Dist` metadata, the reviewed lock, and the observed installation. Any
disagreement fails the release rather than silently dropping a dependency edge.

The wheel, the original sdist, and the wheel rebuilt from that sdist are three
distinct subjects. The sdist SBOM binds the original `.tar.gz`; the rebuilt
wheel is recorded as a derived test subject and never stands in for either
published artifact.

### How it is signed and admitted

Signing runs in its own `attest-release` job through
`actions/attest-build-provenance`. That job checks out nothing and holds no PyPI environment or `contents: write`.
It measures the received bytes before signing them.
An attestation credential cannot authorize publication.

A separate `admit-release` job then verifies each subject with
`gh attestation verify`, pinned to the issuer, repository, and signer workflow
recorded in `implementations/tooling/admission-policy.json`. Those approved
identities come from reviewed policy, never from the bundle being verified. Both
publishers depend on that job, so absent or rejected evidence blocks the handoff
instead of being an optional report. A cryptographically valid signature over
the wrong repository, workflow, run, attempt, or subject is a rejection.

### Where it is retained

The evidence is attached to the GitHub Release beside the wheel and sdist, and
read back and digest-compared after upload. It remains a Release asset after the seven-day Actions artifact retry window.
Public publication requires no enterprise retention service or separate copy.

### Verifying a release as a consumer

```console
$ gh attestation verify openrae_sdl-1.2.3-py3-none-any.whl \
    --repo OpenRAE/sdl \
    --signer-workflow OpenRAE/sdl/.github/workflows/release-please.yml
```

Download the SBOM and build inventory from the same Release to inspect the
recorded dependency closure and build inputs.

## Release bookkeeping does not re-run checks

The release PR, the `main` → `dev` back-merge PR opened by the `sync-dev` job,
and the pushes that merging them produces change only the files Release Please
manages: `CHANGELOG.md`, `.release-please-manifest.json`, and
`implementations/python/packages/raes/_version.py`. Every check already ran on
the `dev` → `main` promotion, so the check workflows list exactly those files
under `paths-ignore` and do not trigger on these events (#1266). The Docs
deployment on the `main` push is not filtered, because the published docs
render the release version. `test_release_workflows.py` keeps the ignored set
identical across workflows and equal to the Release Please configuration.

Because the check workflows do not trigger, the required status checks never
report on either bot PR. **Admin-merge** both. Adding any other change to
either PR brings the full check suite back.

The `dev` merge queue (ADR-122) does not block the back-merge admin merge.
The `dev` ruleset lets repository administrators bypass the queue.

Research evidence captures bind a digest of the reference-package sources
(source profile `python-reference-source/v2`). That digest replaces the marked
Release Please version literal with a placeholder, so the release commit's
version bump cannot invalidate the evidence. Any other change to `_version.py`
still changes the digest, and a version file without exactly one marked literal
fails closed.

Skipping checks cannot bypass publication verification. After the release PR lands, the workflow keeps the GitHub Release private as a draft.
It runs the canonical graph against the exact tagged commit. PyPI upload,
GitHub artifact attachment, and public Release finalization depend directly on
that successful graph. On automatic pushes, release resolution also requires the Release Please job to finish successfully.
Output from a skipped, cancelled, or failed job is never sufficient.

## External tag-protection control

Configure a GitHub tag ruleset for `v*` that prevents tag deletion and updates
outside the explicitly approved release authority. The workflow revalidates mutable GitHub state at both publication boundaries.
It cannot make a tag immutable after PyPI accepts an artifact.
Repository code must not grant itself permission to rewrite live organization rulesets. This
ruleset remains a maintainer-owned external control and a release-readiness
requirement.

## Recovering a partial publication

Publication is two independently reconciled destinations, so a run that
published to PyPI and then failed on GitHub is a normal, recoverable state. The
governing rule is that recovery republishes **the original tested bytes** and
never rebuilds a new artifact under an existing version.

**Start here: re-run the failed jobs on the original run.** In the Actions UI,
open the release run and use **re-run failed jobs**. This reuses that run's own
distribution and evidence artifacts, so `build-release` does not run again and
the bytes are the ones that were admitted. The publishers reconcile each
destination and complete only what is outstanding:

| Observed state | What the re-run does |
| --- | --- |
| PyPI published, GitHub not attached | Skips the PyPI upload (digests already match) and attaches/finalizes GitHub. |
| PyPI partially uploaded | Uploads only the missing file; the present one is verified byte-identical first. |
| GitHub asset or evidence already attached | Leaves it in place after a byte comparison. |
| Outcome uncertain (lost API response) | Queries each destination and compares bytes before doing anything. |
| Destination query itself fails | Stops. An unavailable answer is never read as "not published". |
| Same version, different bytes at a destination | Fails visibly. See below. |

Actions artifacts are retained for **seven days**. Within that window the
re-run is sufficient when the original workflow can complete publication.

**If the failure is a workflow defect.** Re-running the original run uses its
original workflow definition; it does not pick up a fix merged afterward. For
example, the missing repository argument on the GitHub asset upload (#1414)
will fail again on that run even after the fix is merged.
If the version is
already on PyPI, do not dispatch a fresh run to rebuild it. Stop and cut a new
patch release through the normal reviewed process so the corrected workflow
publishes a new version. If PyPI publication has not happened, use the existing
tag dispatch procedure below after the fix reaches `main`.

**If the artifacts have aged out.** The distribution artifact is the only
source of publishable bytes; no publisher can rebuild. When the download fails,
that failure *is* the diagnosis: stop. Do not dispatch a fresh run to recreate the version.

A rebuild cannot guarantee the published bytes.
This design forbids silent replacement of a published version. Cut a new patch release through the normal reviewed process instead.

The release evidence itself outlives the artifact window, because it is
attached to the durable GitHub Release.

**A same-version digest mismatch is an incident, not a retry.** If PyPI or the
Release already stores a file under an expected name with different bytes, the
run fails and says so. Do not overwrite it, move the tag, or rebuild. Establish
where the divergent bytes came from, then publish a new version.

### Dispatching the workflow for an existing tag

`workflow_dispatch` accepts an existing stable-SemVer tag (`vX.Y.Z`) that
resolves to a commit reachable from `main` and has a policy base. The workflow resolves the tag once to a full SHA.
It runs canonical verification, the required real-container lane, build, and corpus checks.
It also runs exact wheel and sdist installation smokes, conformance, evidence admission, and OIDC publication.

Use this for a draft from an older run that failed **before** PyPI publication.
It preserves the bound tag, commit, and numeric Release identity.

It applies current publication gates instead of the old workflow definition. Never use manual dispatch for a version already on PyPI.
It rebuilds instead of reusing the original admitted artifacts, even if the resulting bytes match. While original artifacts remain available and that workflow can complete publication, re-run its failed jobs.
Otherwise stop and cut a new patch release.
Manual dispatch is not a verification bypass and never builds from the current
branch head.

## Verify PyPI trusted publishing and release controls

Before merging a Release Please PR, the maintainer checks the existing PyPI
project's *Publishing* settings for this exact Trusted Publisher tuple:

- PyPI project: `openrae-sdl`
- Owner/repository: `OpenRAE/sdl`
- Workflow: `release-please.yml`
- Environment: `pypi`

The GitHub `pypi` environment must allow deployments only from `main`. Its
publisher job alone receives that environment and `id-token: write`; it also
has job-scoped `contents: write` solely so its post-approval identity check can
see the still-draft GitHub Release. Resolution, canonical verification,
distribution installation, GitHub attachment, and CLI execution cannot mint
the PyPI publishing credential. The workflow uses short-lived OIDC rather than
a stored PyPI API token. A successful historical publish attestation can prove which identity published that file.
It does not prove that private publisher settings or account tokens remain unchanged today.

Check the protected `main` and `dev` merge policies and the `v*` tag rule before
authorizing a release. This is a single-maintainer decision; do not require a
fictional second approver or deputy. Preserve the separation of machine
permissions between verification, signing, PyPI publication, and GitHub
finalization.

## Pinning from a downstream backend

```
openrae-sdl==<X.Y.Z>
```
