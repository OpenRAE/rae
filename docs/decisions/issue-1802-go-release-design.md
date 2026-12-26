# Go release artifacts and admission

This design prepares the Go release path for issue #1802.
The Python release remains active until #1804.
The [preflight](issue-1802-release-tooling-preflight.md) and [ADR-107](adrs/adr-107-artifact-promotion-and-release-admission.md) govern its boundaries.

## Artifact identities

The SDL publisher owns `github.com/OpenRAE/rae/implementations/go` and `raes-mcp`.
Its module tags have the form `implementations/go/v0.MINOR.PATCH` or `implementations/go/v1.MINOR.PATCH`.
The import path stays unchanged.
The coordinated launch selects the first version at #1804.
The Python `v12` tag and manifest do not seed that version.

The initial binary target is Linux amd64 with CGO disabled.
Other development profiles do not establish release support.
Each release has these subjects:

| Role | Filename | Contents and qualification |
| --- | --- | --- |
| Module source | `rae-VERSION-source.tar.gz` | Exact Git files for the product module, contracts, specifications and notices; a second extraction builds the same executable |
| Authoring executable | `raes-mcp-VERSION-linux-amd64.tar.gz` | `raes-mcp`, license and notices; extracted bytes complete a real MCP initialization and tool-list exchange |

The source archive retains the current product module, including its embedded corpus.
It excludes Python and development tooling.
Issue #1896 narrows that module after the runtime extraction.
The archive is an admitted source subject, separate from GitHub's automatic source downloads.

The runtime repository owns its module and composed `raes` executable.
Issue #1895 supplies its repository, exact SDL dependency, workflow identity and release settings.
No SDL workflow publishes runtime artifacts or transfers files to that repository.

## Owners and interfaces

The tooling module owns `internal/release.Run(context.Context, []string, io.Writer, io.Writer) int`.
The `cmd/releaseevidence` command supplies cancellation and streams.
Its operations build artifacts, generate evidence, verify admission and emit the publication handoff.
The command never publishes.
Private files separate source packaging, SBOMs, admission and the maintained verifier adapter.

`base/ingress` owns strict JSON parsing and the integer limit.
`base/fault` owns refusal categories.
`archive.Tree` owns untrusted archive admission.
`governance.ToolingPolicyDigest` supplies the existing reviewed tooling identity.
The native release profile describes output roles and producers; it does not duplicate the development-artifact lock.

Release descriptor reads need streaming hashes, held descriptors and a 4 MiB document limit.
The governance selected-file reader is private and returns complete file bytes.
The release owner uses `os.Root` and no-follow regular descriptors for this different interface.
The verifier adapter needs a scoped read token and a 1 MiB output limit.
The graph's private process adapter omits that token and uses a different output limit.
The release adapter uses `os/exec` directly, with fixed arguments, cancellation, bounded streams and process-group cleanup.

Candidate smoke execution uses the existing distribution-provided `/usr/bin/bwrap`.
Its user, mount, process, network and IPC namespaces isolate candidate code from the artifact owner.
The sandbox exposes only the executable as a read-only file, private temporary storage, a minimal device tree and its own process view.
It drops capabilities and prevents nested user namespaces.
The process namespace controls descendants through completion.
A missing or unavailable sandbox causes refusal; no direct-execution route exists.

The active Python wheel and sdist smoke checks use the same namespace controls.
Their shared shell helper comes from a sparse checkout of the protected workflow revision, outside the candidate checkout.
The workflow captures the interpreter prefix before candidate installation.
Their sandbox mounts only the installed environment, its interpreter prefix and system libraries as read-only inputs.
A parent-owned stdout file retains the conformance report; the version check receives that file read-only.
The closure installation and existing conformance assertions retain their current behavior.

The SDL version owner accepts a linker-set build version.
Its default remains the Release Please version until cutover.
The smoke test checks the selected Go version through the `raes_reference_manifests` tool.

The executable archive retains the Go standard-library license and the license and notice files of its linked modules.
The builder reads these files from the verified toolchain and module cache before it executes the candidate.
It preserves their bytes and refuses missing license files, links, special files and exceeded limits.
This operation collects the upstream texts; it does not infer a different license or rewrite their terms.
The archive, executable, source SHA, module version and workflow revision remain separate identities.

## Evidence and admission

Native evidence uses `raes-go-release-evidence/v1` and `raes-go-build-inventory/v1`.
It retains the existing index filename and CycloneDX 1.6 convention.
Each subject has an SBOM, and the complete release has one build inventory.
The index binds subjects, contained smoke-tested executables, sidecars, source and workflow identities, run, attempt, profile and policy hashes.
The required sets come from trusted code and profile data.
An index cannot remove a required target or sidecar.

SBOM runtime modules come from `debug/buildinfo`, without importing candidate code.
Each module version and sum must match the packaged `go.mod` and `go.sum`.
Replacements, unknown modules, missing sums and version mismatches fail.
Build inputs remain separate: Go toolchain, flags, target, CGO mode, module locks, workflow actions, policy and selected runner.
The toolchain inventory uses the existing artifact selector without acquiring another toolchain.
A selected runner label is not an observed host inventory.

Admission reads verifier code and policy from the protected workflow revision, outside the candidate checkout.
It compares repository, source SHA, workflow ref, workflow SHA, run ID, attempt and tag with trusted expected values.
Every subject, sidecar and the index require a maintained `gh attestation verify` result.
The verifier pins the certificate's source and signer digests to the protected workflow revision.

The trusted attester supplies a standard SLSA v1 predicate with the candidate SHA and run invocation.
Admission checks those authenticated predicate fields against the independently resolved candidate and current run.
The certificate's source digest cannot stand in for the candidate SHA when the revisions differ.
The producer must match the reviewed issuer, repository and workflow.

No evidence field grants producer approval.

The handoff contains the exact names, sizes and digests of artifacts and evidence.
It appears only after complete admission and uses atomic publication into a new path.
A failed attempt leaves no reusable handoff.
The credentialed publisher rehashes the complete handoff after transport.
It executes no downloaded code and checks out no candidate source.

## States and authority

```mermaid
stateDiagram-v2
    resolved --> source_verified: exact source and base
    source_verified --> built: complete build and extracted-byte smokes
    built --> artifact_admitted: authenticated complete evidence
    artifact_admitted --> publication_authorized: protected publication route
    publication_authorized --> module_tag_published: exact subdirectory tag
    module_tag_published --> github_published: same-byte assets and readback
```

Every required producer must succeed.
Failure, absence, skip, cancellation and infrastructure errors block progress.
A dry run ends at artifact admission and has no publication credential.
PR tests use verifier fixtures and cannot grant signing authority.
The trusted hosted workflow supplies real provenance attestations.

Build and verification have read-only permissions.
The canonical Go gate also has a read-only cache token.
Its trusted-history admission remains required before candidate code executes.
The separate verified proof-archive cache owner retains its existing cache operation.

The separate attester has only read, attestation-write and signing OIDC permissions.
Admission has read permissions and uses the protected verifier.
Only the separate production publisher has `contents: write`.

The Python release stays active with its current artifacts and admission checks.
The native preparation workflow also runs on protected `go-cutover` pushes that change its release tooling.
This supplies the initial hosted dry run before manual dispatch is available on the default branch.

Publication revalidates the numeric Release ID, tag, fully dereferenced SHA and draft state.
Matching existing bytes discharge a retry; different bytes or an uncertain response stop it.
Assets are never overwritten, and recovery never rebuilds.
The final readback checks every subject and retained evidence file.

## Security and data flows

```mermaid
flowchart LR
    subgraph Trusted[Protected workflow revision]
        Policy[(Reviewed release profile and tooling authorities)]
        Verifier[Bounded native verifier]
    end
    Git[(Exact candidate Git objects)] -->|source archive| Build[Read-only isolated builder]
    Modules[Existing Go module sources] -->|locked modules and sums| Build
    Build -->|archives and observed smoke results| Store[(Existing Actions artifacts)]
    Store -->|exact subjects and sidecars| Sign[Separate GitHub provenance action]
    Sign -->|authenticated attestations| GitHub[Existing GitHub attestation service]
    Store -->|untrusted bytes| Verifier
    GitHub -->|maintained client verification results| Verifier
    Policy -->|required sets and expected identities| Verifier
    Verifier -->|validated names, sizes and digests| Publish[Separate credentialed publisher]
    Store -->|independently downloaded bytes| Publish
    Publish -->|reconciled assets and readback| Release[(Existing GitHub Release)]
```

| Threat or failure | Control | Verification |
| --- | --- | --- |
| Candidate authorizes itself | Protected verifier and profile; candidate supplies bytes only | Foreign policy, source, workflow and run cases |
| Missing target or substituted subject | Exact roles, names, size, digest and archive-to-executable joins | Missing, duplicate, extra, swapped and tampered cases |
| Hostile JSON | Existing strict parser; 4 MiB evidence, 1 MiB verifier output, 512 nesting levels and 4,300 integer digits | Boundary and malformed-input cases |
| Linked paths or special files | Confined roots, no-follow regular descriptors, descriptor identity and bounded reads | Link, FIFO and changed-file cases |
| Archive traversal or expansion | Existing bounded archive owner; private extraction through `os.Root` | Malicious members, limits and gzip-footer cases |
| Leaked or misused credentials | Minimal child environment; closed stdin; no token in arguments, evidence or diagnostics | Environment and diagnostic tests |
| Verifier failure or hang | Fixed maintained client, 120-second deadline, bounded output and process-group cleanup | Nonzero, missing, oversized, cancellation and malformed results |
| Stale handoff after refusal | New-path atomic write after all checks | Occupied sink, write-failure and refusal cases |
| Partial publication | Exact-set handoff, destination readback and matching-byte retries | Executed publisher recovery cases |

## Compatibility and cutover

Shared refusal codes retain the Python meaning and failure ordering where their inputs overlap.
The test comparison runs both implementations on the same fixtures.
Native roles use a new format; they are not labelled as Python wheels or sdists.
Python metadata markers, extras, CPython, uv, Hatch and closure projections have no native release equivalent.
Their retained gates remain active; #1804 removes them.
The case inventory records each exclusion and its Go control where one exists.

Prepared Release Please settings use an empty bootstrap manifest and subdirectory tags.
Release Please creates a draft without forcing creation of the Go module tag.
Intake binds its exact source SHA and numeric Release ID before verification.
The publisher creates the module tag only after admission and asset readback.
It accepts an existing tag only when its fully dereferenced commit matches that same source SHA.
An authoritative matching-reference listing proves absence; a failed request never does.

They allocate no launch version and do not replace the active files.
The ancestry adapter must support the prepared config explicitly while preserving its root-package default.
The cutover switches config, manifest, workflow, version settings and Python removal together.

No published contract schema or runtime security behavior changes.
Existing runtime control lists, estate models and operational runbooks need no edit because this tooling adds no deployed service.
ADR-107, this design, the native release reference, architecture model and generated view describe the affected release boundary.

## Sources

Repository behavior was inspected at `8cf8d43153d163931df00c6cc78ef3fa139d678c`.
The source set is `tools/release_evidence*.py`, the #1226/#1227 tests, the #1414 regression and the active release workflow.
The implementation plan records targeted results and the case mapping.

- [Go modules](https://go.dev/ref/mod): semantic import versions, subdirectory tags and module sums.
- [Go build information](https://pkg.go.dev/debug/buildinfo): read executable dependencies without execution.
- [GitHub attestations](https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/use-artifact-attestations): provenance and scoped signing permissions.
- [Maintained verifier](https://cli.github.com/manual/gh_attestation_verify): source and signer digest checks, authenticated certificate identity.
- [CycloneDX 1.6](https://cyclonedx.org/docs/1.6/json/): runtime components, subject hashes and dependency records.
- [Release Please manifest](https://github.com/googleapis/release-please/blob/main/docs/manifest-releaser.md): empty first-run manifest and component tags.

## Typed API commitments

<!-- API commitments are recorded with the pre-code architecture check. -->

<!-- go-api implementations/tooling/go/internal/release 1dd78db87344eef6e79d713525911818516ed9e2fe4f9e233ef21293dbc3e111 -->

<!-- go-api implementations/tooling/go/cmd/releaseevidence dd92019f9ac35814436893305a3163d7a7ce002936e9c6037a734e820cc1c2fa -->
