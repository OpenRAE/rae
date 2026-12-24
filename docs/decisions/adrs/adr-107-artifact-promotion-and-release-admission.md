# ADR-107: Artifact Promotion and Release Admission

## Status

accepted

Accepted with ADR-106 by the maintainer through merged PR #1229 for issue
#1168.

## Date

2026-09-05

## Current scope — issue #1313 amendment

This amendment takes effect with the #1313 delivery merge and supersedes every
conflicting requirement in the original decision below and its linked design
set. The earlier acceptance remains historical, not authority to restore
cancelled work.

OpenRAE supports connected local development and GitHub-hosted CI under the
single maintainer recorded in [MAINTAINERS.md](../../../MAINTAINERS.md).
Tooling, Security, Release, Platform and domain labels describe responsibilities
of that maintainer; they do not establish independent human review or require
a deputy. Build/test and publishing **machine permissions** remain separated.

There is no required enterprise artifact repository, promotion or revocation
service, disconnected-development bundle, independent-copy backup, service-load
qualification, retention/GC service or disaster-recovery drill program.
#1224, #1225 and #1228 are cancelled as not planned. The local denied-digest
policy remains reviewed Git data, not a freshness/status service.

Retain reviewed input hashes, maintained acquisition clients, frozen Python
project/tool/build dependencies, installed wheel/sdist smokes, private verified
installations, proof isolation, vocabulary identity and concurrent CI.
Native workflows and updater configuration own their execution settings;
focused checks replace parallel workflow models and inventory-site accounting.
Component qualification runs for every pull request into `dev` that changes
more than release bookkeeping, and for explicit maintenance, without aggregate
qualification-hash renewal.

Keep exact release SHA, real-container requirements, standard provenance/SBOM,
tested output digests and separate publishers. #1227 owns ordinary same-byte
handoff and partial-publication recovery; #684 owns actual publication
acceptance; #1277 owns supported dev-container entry-point verification.
#1313 is not a blanket prerequisite for any of them. The #2176 amendment
removes the PyPI publisher. The GitHub Release is the only destination, because
the Go port replaces the Python implementation. The
[current migration table](../package-artifacts/migration.md) is the active
scope/dependency record.

## Go release preparation — issue #1802 amendment

The Python release remains active until #1804.
The [Go release design](../issue-1802-go-release-design.md) defines its prepared replacement.
This amendment applies to that native path.

`OpenRAE/rae` publishes the product Go module and `raes-mcp`.
The initial executable target is Linux amd64, with CGO disabled.
Each release has two tested archives.
One holds module source.
The other holds the executable, licenses and notices.
The existing embedded owner supplies the contract corpus.

Other development platforms are not release-qualified by this decision.

The module keeps `github.com/OpenRAE/rae/implementations/go` as its import path.
Its stable release tags use `implementations/go/v0.MINOR.PATCH` or `implementations/go/v1.MINOR.PATCH`.
The cutover selects the first independent Go version.
The current Python version does not determine it.
The runtime repository owns its independent module, composed `raes` executable and release schedule through #1895.
The first launch remains coordinated.

The native states are resolved, source-verified, built, artifact-admitted, publication-authorized, module-tag-published and GitHub-published.
Module-tag-published replaces the Python destination state; it verifies the exact subdirectory tag and source commit.
The native draft does not force tag creation before admission.
Only the separate publisher creates that tag after admission, using the exact verified source SHA.
It does not claim that a Go proxy has cached the module.
A dry run stops at artifact admission and receives no publication credential.

Verify the exact source SHA.
Keep build, attestation, admission and publication permissions separate.
Admission uses protected verifier code and policy, outside the candidate tree.

Every subject and required evidence file, including the index, has authenticated provenance.
Each archive binds the exact executable used by its smoke test.
Each runtime SBOM describes the modules observed in the executable.
Check their versions and sums against reviewed module metadata.

Build inputs remain a separate inventory.

The publisher rehashes the complete admitted set, including evidence, after transport.
It executes no candidate code.
Missing, extra, changed or unauthenticated bytes block publication.
Failed, skipped, absent, cancelled and unavailable producers cannot grant admission.
Keep same-byte readback and partial-publication recovery; never overwrite assets or rebuild during recovery.
No new registry, service, repository destination or credential is authorized by this amendment.

The active Python wheel and sdist smoke checks run in a sandbox.
They retain their conformance and version checks.
The protected workflow supplies the sandbox helper.
Candidate processes cannot modify release archives or admission evidence.
All processes in the sandbox end when the smoke check ends.

## Historical decision

The sections below preserve the accepted 2026-09-05 design for audit history.
Their enterprise, disconnected and service-operations prescriptions are not
current acceptance criteria where superseded above.

## Classification

Classification: FM3

Required artifacts: explicit intake and release state models, immutable identity and authorization invariants, failure/recovery rules, acceptance tests and dependency graph in the linked design set.

Waivers: the present change is a design. Executable state-transition,
authorization, crash and publication tests must land with the implementation
issues. No distributed transaction, exactly-once publication, or availability
proof is asserted.

## Context

Issues #1110 and #1125 are closed with required-container and exact-SHA release
checks in the repository. Issue #684 remains open and its original proposal
predates the release-please implementation and current `raes` identity. Those
completed controls are prerequisites, not work to recreate or weaken.

An exact source SHA does not alone identify built bytes. An expiring workflow
artifact is useful for transport but insufficient as long-term release
evidence. A digest calculated by the same compromised mirror that supplies
the bytes cannot establish their approved identity.

## Decision

### Separate intake, build and publication authority

Upstream intake follows `candidate -> quarantined -> verified -> promoted`.
A failed verification never reaches promoted storage. Security revocation
changes admission status without rewriting immutable bytes or historical
evidence. Consumers require both a matching reviewed digest and an admissible
status under their profile's freshness policy.

Release work follows `resolved -> source-verified -> built -> artifact-admitted
-> publication-authorized -> PyPI-published -> GitHub-published`. Build and
verification jobs have no publication credential. The workflow graph records
failures explicitly and cannot convert a skip, absence, cancellation or
infrastructure error into admission.

### Bind the complete release identity

The admission record binds repository identity, exact source SHA, workflow
definition identity, run id and attempt, release id and tag, policy/lock hashes,
required test-image digests, test results, and every output filename, size and
digest. Wheel, sdist, SBOM and provenance refer to the same output subjects.
Installed wheel and sdist smokes run outside the checkout against the exact
admitted bytes. Both publishers rehash downloaded artifacts and reject missing,
extra, replaced or mismatched content.

The existing post-approval release/tag/SHA revalidation remains mandatory.
It is supplemented by verification of the admission record's trusted producer
and attestation subject. An artifact name, successful job name, mutable tag,
PR-produced checksum file or cache hit is never sufficient.

### Keep admission authority outside candidate code

Privileged publication uses a protected workflow definition and fixed policy
from the trusted branch. Manual dispatch must not allow an arbitrary workflow
ref, candidate script or candidate admission policy to run with publication
permissions. Candidate release code is executed only in isolated read-only
build/test jobs. The publisher validates the candidate's attested results with
the protected policy; changing that policy requires a separate reviewed
protected-branch change.

### Separate destinations and preserve bytes

Retain PyPI Trusted Publishing with a scoped GitHub environment and a separate
GitHub finalization job. The repository owns the expected publisher identity;
PyPI and GitHub enforce their credential and storage boundaries. Attestations
identify the producer and artifact, not a general guarantee that the code is
safe. The [PyPI security model](https://docs.pypi.org/trusted-publishers/security-model/)
explains the trust placed in the authorized publishing workflow.

Promotion copies original bytes, rechecks destination digests and records the
result. It never rebuilds a verified artifact under the same release identity.
Distribution storage and Actions caches do not replace repository review,
accepted trust roots or authenticated build attestations.

### Recovery and external controls

If PyPI succeeds and GitHub fails, recover GitHub publication using the same
admitted bytes. An ambiguous publication result requires a destination query
and byte/identity comparison before retry. A same-version digest mismatch is
an incident; it is never resolved with overwrite, `--clobber`, a moved tag or
a silent rebuild. If expiring workflow artifacts are gone, restore the
retained admission bundle. Without it, stop and follow a reviewed new-release
process.

Tag rulesets, environment approval, publisher registration, storage ACLs and
signing identities are external controls with an operational owner and an
audit record. GitHub issue dependencies order implementation work; they do not
themselves prevent a workflow from publishing. The workflow admission jobs and
external controls enforce publication at runtime.

## Alternatives Considered

- Source-SHA checks alone omit output identity and producer trust.
- Trusting Actions artifact names or mirror-computed checksums transfers
  authority to a transport channel without a reviewed decision.
- Rebuilding during promotion or recovery can produce different bytes from
  the same source and breaks the tested-artifact guarantee.
- One privileged build-and-publish job exposes credentials to candidate code.

## Consequences

Publication gains a durable, auditable boundary but requires retention of the
admission bundle and operational handling of partial external success. No
atomic transaction across PyPI and GitHub is claimed. Immutable distribution,
quarantine, revocation and recovery are specified in the
[architecture](../package-artifacts/architecture.md) and
[operations and acceptance plan](../package-artifacts/operations.md).

## Amendments

| Date | Commit/PR | Summary |
|------|-----------|---------|
| 2026-09-06 | #1229 | Recorded the maintainer acceptance already established by merged PR #1229 and added the ADR to the accepted-content pin manifest. |
| 2026-09-17 | #1313 | Narrowed the operating scope to connected single-maintainer OSS development and ordinary release recovery; preserved the original accepted design as history. |
| 2026-12-01 | #1731 | Component qualification runs for every pull request into `dev` except release bookkeeping, because a positive path filter cannot list every shared input. |
| 2026-12-18 | #1802 | Defined the prepared Go artifacts, initial Linux amd64 target, independent module tags and native publication states; preserved authority separation and exact-byte admission. |
| 2026-12-19 | #2176 | The release workflow attaches the distributions to the GitHub Release only and does not publish to PyPI, because the Go port replaces the Python implementation. |
