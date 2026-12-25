# Consumer licensing

OpenRAE retains the MIT grant for repository-owned software.
The root `LICENSE` does not replace third-party terms.
Use the packaged `THIRD_PARTY_NOTICES.md` to identify those terms.

## Consumer artifacts

A release has two consumer artifacts:

- the Go module `github.com/OpenRAE/rae/implementations/go`, which you use as a library;
- the `raes-mcp` executable archive for Linux amd64.

The module file selects each dependency at an exact version, and `go.sum` binds its digest.
The executable uses the stdio transport and contains only the modules that it links.
Repository tools are in a separate module and are not part of these artifacts.

You can use these artifacts in proprietary software on premises, in air-gapped systems, and in SaaS applications.
Retain the required notices when you distribute software.
Apply the terms of each component to that component.

## Reviewed software policy

The software policy pins the Blue Oak Council License List at version 16.
The repository stores the snapshot, its digest, and the reviewed SPDX identifiers.
See [the license policy](https://github.com/OpenRAE/sdl/blob/dev/implementations/tooling/license-policy.json) and
[the snapshot](https://github.com/OpenRAE/sdl/blob/dev/implementations/tooling/licenses/blueoak-v16.json).
A later dependency resolution needs a new check.
Evidence applies only to its recorded platform, configuration, and bytes.

The source archive contains `LICENSE` and `THIRD_PARTY_NOTICES.md`.
The executable archive contains the project license and the upstream license and notice texts.
License expressions with `OR` require an explicit reviewed choice.
Expressions with `AND` retain every required obligation.
The inventory records the choice and the required notices with their SHA-256 digests.

The policy has no exception. A component under a prohibited license family stops the release.

## Non-code material

The embedded `contracts/` corpus contains separately licensed vocabularies and provenance records.
These include ATT&CK, ATLAS, NIST, W3C, and 22 FIPA communicative-act identifiers.
The root MIT grant does not replace their terms.
The module retains their attribution and notices.
It excludes the FIPA specification PDF.

The FIPA record retains this notice verbatim:

> Copyright © 1996-2002 Foundation for Intelligent Physical Agents. The specification notice grants no permission to use third-party intellectual property.

SVG and documentation assets can also have separate terms.
See [third-party notices](https://github.com/OpenRAE/sdl/blob/dev/THIRD_PARTY_NOTICES.md) before you reuse those assets.

## Repository tools

The tooling module, CI tools and build tools stay outside the consumer artifacts.
This includes `sonar-scanner-cli`, which uses `LGPL-3.0-only`.
Its tool license does not become a consumer software grant.

The policy check compares the shipped modules with the reviewed inventory in both directions.
It rejects an additional module and a missing module.
The build inventory records tools and native inputs separately from the shipped modules.

## Inspect release evidence

Obtain the release archives and evidence files from the same workflow run.
The release has two archives, two CycloneDX SBOMs, a build inventory, and an evidence index.
The index binds each file to a digest and to the resolved release commit.

Use `releaseevidence verify-sdl` with the resolved release SHA and tag.
The verifier checks attestations through `gh attestation verify`.
Admission emits the asset names, sizes, and digests only after all checks pass.
See the [release reference](https://github.com/OpenRAE/sdl/blob/go-cutover/docs/explain/reference/go-release.md) for the commands and limits.
