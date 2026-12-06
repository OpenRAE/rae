# Migration and native issue dependencies

## Current scope — #1313

#1229 accepted the original #1168 design. The #1313 amendments to
[ADR-106](../adrs/adr-106-developer-package-and-artifact-management.md) and
[ADR-107](../adrs/adr-107-artifact-promotion-and-release-admission.md) narrow that
design. It now covers connected local development, CI on GitHub-hosted runners,
and the byte identity and recovery of an ordinary release. Older service and
offline rules in other files of this design set do not bring back cancelled
work.

We checked the state below against the native GitHub dependency API on
2026-09-17. The table lists the direct blockers of active work. Closed issues
keep their old links as history. Those links are not open delivery duties.

| Issue | Current outcome or scope | State | Direct blockers |
|---|---|---|---|
| #1224 | Enterprise intake, distribution and promotion service | Cancelled, not planned | None active |
| #1225 | Full offline development bundles | Cancelled, not planned | None active |
| #1228 | Enterprise retention, revocation, recovery and load tests | Cancelled, not planned | None active |
| #1227 | Publish tested bytes and recover a partial publication | Open | #1110, #1125, #1218, #1226 (all done) |
| #684 | Accept a real public PyPI and GitHub publication | Open | #1110, #1125 (done), #1227 |
| #1277 | Check and document a small set of supported container entry points | Open | None |
| #1313 | Simplify the merged tooling and keep the useful guarantees | This change | Does not block #1227, #684 or #1277 |
| #935 | Concurrent CI with full coverage | Done | Old links: #1168, #1219, #839 |

The active release chain is #1227 → #684. No open issue depends on the
cancelled #1224, #1225 or #1228. #1313 has no native blocking links. The closed
links #1224 → #1225 → #1228 stay only as audit history.

## Kept work and cleanup

| Landed work | Keep | Simplify in #1313 |
|---|---|---|
| #1216, #1218 | Reviewed artifact hashes. Frozen project, tool and build resolution. Installed wheel and sdist smokes. | Selection no longer checks unrelated workflows, containers or qualification records. Remove site counts, duplicate version tables and unused tool exports. |
| #1217, #1268 | Exact bootstrap bytes and true platform support. Patched dependencies. | Connected bootstrap. The TLS fixture group is optional. Qualification runs on each pull request into `dev`, unless it changes only release bookkeeping, and on manual dispatch. No new policy hash. |
| #1137 | Maintained curl and reviewed checksums | No custom HTTP stack comes back. |
| #1219, #1220 | Safe extraction, private ownership, locks, atomic publication, crash recovery, full proof-tree integrity and the sandbox | Remove the shared-seed and filesystem-type qualification code. |
| #1221 | Raw acquisition and the meaning of the current vocabulary identity | No change to semantic authority. |
| #1222 | Exact VM owner and name, verified guest and bootstrap bytes, signed-in SSH, host security and real backend tests | Signed native repositories and a hash-pinned online Python install. No full local wheelhouse or snapshot is needed. |
| #1223, #1110 | A required real-container lane pinned by digest, with unique names and teardown | A direct native pull. No export and import in the same job, and no mirror or pre-seeded copy. |
| #839 | Action source pins, credential isolation and the real publish permissions | The native workflows and updater settings own execution. No second model of expressions, use sites or Dependabot. |
| #1238 | An optional container that does not run as root, with a tested setup lifecycle | The native Dockerfile owns the packages. Future arm64 qualification needs no fixed snapshot. |
| #1226, #1125 | Useful SBOM and provenance, a trusted producer, and exact source and output identity | The release input list follows the native release workflow calls. No enterprise storage gate. |

The separate TLS fixture alone does not bring back Intel Mac support. The
runtime still needs patched dependencies and a supported binary closure. We
promise no vulnerable downgrade and no untested platform. #1277 still owns the
acceptance of client entry points. It is not an enterprise qualification
program.

## Ownership, cutover and verification

[MAINTAINERS.md](../../../MAINTAINERS.md) names one accountable maintainer.
Duty labels do not name separate people. There is no required deputy. Read-only
candidate jobs and privileged publishers stay on separate machine trust
boundaries.

Each removal keeps the useful behavior tests of the consumer that owns it.
Check these:

- isolation of the selected inputs, and refusals
- native workflow pins and permissions
- which changes start a trigger and which do not
- maintained downloads
- concurrency, crashes and corruption in the private installer
- frozen builds and installed smokes
- proof isolation
- the affected real-container behavior

Keep the canonical parallel graph of #935 and its coverage handoff. We claim no
speed or availability gain without a measurement.

This cleanup does not allow AWS operations, a real publication, or merges into
protected branches or of PRs. A required input that is not available is still a
failure. Recovery of a partial release must keep the original bytes. It must not
rebuild or overwrite a published version. #1227 and #684 keep their own delivery
evidence.

The original inventory, the alternatives and the accepted ADR bodies stay as
history. Make native dependency changes agree with this document. Use
`GET /repos/OpenRAE/rae/issues/{number}/dependencies/blocked_by` and
`blocking` as the authority, not a graph written in prose.
