<a id="releasing-raes-via-raes"></a>

# Releasing OpenRAE

Use this guide to understand release authorization, artifact checks, and recovery.
The maintainer approves promotion from `dev` to `main` and the Release Please PR.
Do not execute a release or deployment to test documentation.
For generated release entries, read [CHANGELOG.md](../../CHANGELOG.md).
For license boundaries, read [LICENSE](../../LICENSE) and [component notices](../../THIRD_PARTY_NOTICES.md).

A release publishes the Go module `github.com/OpenRAE/rae/implementations/go` and the `raes-mcp` executable for Linux amd64.
[OpenRAE/runtime](https://github.com/OpenRAE/runtime) publishes the `raes` executable.
The [release reference](reference/go-release.md) gives the commands, inputs, files, and limits.

The active `.github/workflows/go-release.yml` is a dry run. It builds, signs, and admits the files, and it does not publish.
The publisher and its Release Please settings are prepared in `implementations/tooling/release/`.
The [activation runbook](../migration/go-cutover.md#install-the-publisher) installs them after the dry run passes.
The sequence below describes the installed publisher.

<a id="how-a-release-happens"></a>

## Release sequence

1. Each feature PR has a Conventional Commit title. The required `title-guard` check enforces the form.
2. A releasable commit on `main` starts the release workflow. Release Please maintains one release PR.
   That PR changes the version and generates `CHANGELOG.md` from the commits since the last release.
3. The maintainer merges the release PR. Release Please creates a draft GitHub Release for the exact commit.
   It does not create a tag, because a Go module tag makes the source available to consumers.
4. The workflow runs the canonical verification graph for that exact commit.
5. A read-only job builds the archives, the bills of materials, the build inventory, and the evidence index.
6. A separate job signs the received files. It checks out no source.
7. An admission job verifies each file, its signature, and its identity with protected tooling and policy.
8. The publisher receives the admitted names, sizes, and digests. It runs no repository code.
   It uploads each file, reads the stored bytes back, creates the tag, and then makes the Release public.

The maintainer authorizes a release by merging its Release Please PR.
Artifact building and publication are automatic after that.
Publication credentials never coexist with candidate code in the same job.
Nothing is ever overwritten.

## Version rubric (PR-title type → bump)

| Type | Releases? | Bump |
|---|---|---|
| `feat` | yes | minor |
| `fix`, `perf` | yes | patch |
| Any type with `!` / `BREAKING CHANGE:` footer | yes | minor below 1.0.0; major from 1.0.0 |
| Nonbreaking `docs`, `style`, `chore`, `refactor`, `test`, `ci`, `build` | no | — |

Use `feat:` or `fix:` for changes that a consumer can see, so that Release Please proposes a release.
A breaking change in a hidden maintenance section still produces a release and a breaking-change entry.

Release PR maintenance uses the exact Git ancestry difference from the last release tag to the main head.
This includes older feature commits that a later merge brings in (#1841).
The adapter refuses an incomplete API history and never builds notes from a partial range.
If `main` advances during a queued run, rerun the workflow for the current head.

Issue #2109 reset the version to 0.13.0. Tag `v0.13.0` marks the same commit as `v13.0.0`.
That tag is a release range start. It is not a published 0.13.0 artifact.
The `openrae-sdl` Python distributions stay at their published versions. No later release contains a Python distribution.

## Configuration

- `implementations/tooling/release/release-please-config.json` gives the Go release type, the tag form, and the changelog sections.
- `implementations/tooling/release/manifest.json` becomes the version source of truth at the first Go release.
- `implementations/go/internal/base/release/release.go` holds the version literal that Release Please rewrites.
- `implementations/tooling/release/profile.json` fixes the target, the entry points, and the source selection.
- `.github/workflows/canonical-verification.yml` is the verification graph for both CI and the release workflow.
  Its input is a full commit SHA, not a branch or a tag.

## Release evidence

Every release has evidence for the exact bytes that it publishes:

- one CycloneDX 1.6 bill of materials for each archive;
- a build inventory with the toolchain, the tool inputs, the pinned actions, and the policy hashes;
- an evidence index that binds each file by size and digest.

The approved signer identities come from the reviewed admission policy, never from the files under verification.
A valid signature over the wrong repository, workflow, run, attempt, or file is a refusal.
The evidence stays on the GitHub Release after the seven-day retention of the workflow artifacts.

To verify a file as a consumer, use its name and the release workflow:

```console
$ gh attestation verify raes-mcp-<version>-linux-amd64.tar.gz \
    --repo OpenRAE/sdl \
    --signer-workflow OpenRAE/sdl/.github/workflows/go-release.yml
```

## Release bookkeeping does not re-run checks

The release PR and the back-merge PR from `main` to `dev` change only the files that Release Please manages.
These are `CHANGELOG.md`, `.release-please-manifest.json`, and `implementations/go/internal/base/release/release.go`.
The check workflows list exactly these files under `paths-ignore`.
Every check already ran on the `dev` to `main` promotion (#1266).

The required checks therefore never report on these two PRs. An administrator merges both.
Any other change in either PR starts the full check suite again.
The `dev` merge queue (ADR-122) does not block the back-merge, because its ruleset lets administrators bypass the queue.

Publication verification always runs. The Release stays a draft until the canonical graph passes for the exact commit.
Output from a skipped, cancelled, or failed job is never sufficient.

## Recover a partial publication

Recovery publishes the original admitted bytes. It never rebuilds a file under an existing version.
Open the original run and use **re-run failed jobs** while its artifacts are available.
The publisher compares each file and completes only the outstanding work:

| Observed state | Result of the re-run |
| --- | --- |
| File not attached | Uploads it and reads the stored bytes back. |
| File already attached | Keeps it after a byte comparison. |
| Uncertain outcome | Reads the Release and compares bytes before it does anything. |
| Release query fails | Stops. An unavailable answer is never read as "not published". |
| Same version, different bytes | Stops. This is an incident, not a retry. |

A re-run uses the original workflow definition. It does not get a fix that merged later.
If the workflow has a defect, or the artifacts expired, stop and publish a new patch version through the normal process.
If the Release holds different bytes, find their origin first. Do not overwrite the file, move the tag, or rebuild.

## Verify branch and tag controls

Check the protected `main` and `dev` merge policies before you authorize a release.
Configure a GitHub tag ruleset for `implementations/go/v*` that prevents tag deletion and changes.
The workflow checks the mutable GitHub state before publication. It cannot make a tag immutable.
Repository code must not change the live rulesets. The maintainer owns this external control.

This is a decision of one maintainer. Do not require a fictional second approver or deputy.
Keep the separate machine permissions for verification, signing, and publication.

## Pin a release from a downstream backend

Require an exact module version:

```console
go get github.com/OpenRAE/rae/implementations/go@v<X.Y.Z>
```

See [Consumer licensing](../public/licensing.md) for policy and notice requirements.
