# Consumer licensing

OpenRAE retains the MIT grant for repository-owned software.
The root `LICENSE` does not replace third-party terms.
Use the packaged `THIRD_PARTY_NOTICES.md` to identify those terms.

## Consumer configurations

Install `openrae-sdl` for the base configuration.
Install `openrae-sdl[distributed]` to add `pg8000` and `temporalio`.
The base configuration does not include these optional packages.
Neither configuration includes `mcp`, `httpx`, `httpcore`, or `certifi`.
The MCP server uses the packaged stdio transport.

These configurations support proprietary use on premises, in air-gapped systems, and in SaaS applications.
Retain the required notices when you distribute software.
Apply the terms of each component to that component.

## Reviewed software policy

The software policy pins the Blue Oak Council License List at version 16.
The repository stores the snapshot, its digest, and the reviewed SPDX identifiers.
See [the license policy](https://github.com/OpenRAE/sdl/blob/dev/implementations/tooling/license-policy.json) and
[the snapshot](https://github.com/OpenRAE/sdl/blob/dev/implementations/tooling/licenses/blueoak-v16.json).
A later dependency resolution needs a new check.
Evidence applies only to its recorded platform, configuration, and bytes.

Each wheel and source distribution contains `LICENSE` and `THIRD_PARTY_NOTICES.md`.
License expressions with `OR` require an explicit reviewed choice.
Expressions with `AND` retain every required obligation.
The inventory records the choice and the required notices with their SHA-256 digests.

## Narrow distributed exceptions

The user-authorized exception covers unmodified `option-ext@0.2.0` under `MPL-2.0`.
It is inside `temporalio==1.38.0` in the optional `distributed` configuration only.
It is absent from base `openrae-sdl`.
This exception does not approve other MPL components or modified copies.

The [policy record](https://github.com/OpenRAE/sdl/blob/dev/implementations/tooling/license-policy.json) pins the upstream SHA-256 digest and source URL.
The [upstream source](https://github.com/soc/option-ext) identifies the component.
The pinned SHA-256 digest is `04744f49eae99ab78e0d5c0b603ab218f515ea8cfe5a456d7629ad883a3b6e7d`.
The [retained notice](https://github.com/OpenRAE/sdl/blob/dev/implementations/tooling/licenses/notices/option-ext/NOTICE) gives the source location and applicable terms.

The user also authorized unmodified `webpki-root-certs@1.0.12` certificate data under `CDLA-Permissive-2.0`.
It is inside `temporalio==1.38.0` in `distributed` only; it is absent from `base`.
The pinned SHA-256 is `293198dcebfb821155b5092ab94b5a82ff180eddd7241df3bd6e66a4ffd1a585`.
The [certificate-data notice](https://github.com/OpenRAE/sdl/blob/dev/implementations/tooling/licenses/notices/webpki-root-certs/NOTICE) retains attribution and the full license text.
Both distributions ship that text in `THIRD_PARTY_NOTICES.md`.
This authorization covers only the pinned certificate data, without changes.

The check rejects changes to the version, parent, configuration, upstream digest, or unmodified status.
It also checks the supplier build manifest, SBOM records, and required notice digests.
A missing or changed record causes failure.
These checks verify the reviewed supplier records; they do not reproduce the supplier's native build.
They compare the recorded archive digest; they do not independently hash the upstream archive.

## Non-code material

The packaged `contracts/` corpus contains separately licensed vocabularies and provenance records.
These include ATT&CK, ATLAS, NIST, W3C, and 22 FIPA communicative-act identifiers.
The root MIT grant does not replace their terms.
The package retains their attribution and notices.
It excludes the FIPA specification PDF.

The FIPA record retains this notice verbatim:

> Copyright © 1996-2002 Foundation for Intelligent Physical Agents. The specification notice grants no permission to use third-party intellectual property.

SVG and documentation assets can also have separate terms.
See [third-party notices](https://github.com/OpenRAE/sdl/blob/dev/THIRD_PARTY_NOTICES.md) before you reuse those assets.

## Repository tools

The `dev` and `docs` dependency groups serve repository work.
CI and build tools also remain outside the consumer runtime configuration.
This includes `sonar-scanner-cli`, which uses `LGPL-3.0-only`.
Its tool license does not become a consumer software grant.

The release check compares installed packages with the exact selected runtime closure in both directions.
It rejects extra installed packages as well as missing packages.
The source check compares packaged executable files with the reviewed inventory.
The build inventory records tools and native inputs separately from runtime components.

## Inspect Release evidence

Obtain the release distributions, evidence files, and derived test wheel from the same workflow run.
Keep the derived wheel in a separate directory.
Only the direct wheel and source distribution are published subjects.
The derived wheel records its parent source archive filename and digest.

The index binds each subject and report to a digest and resolved release commit.
Four license reports cover wheel/base, wheel/distributed, sdist/base, and sdist/distributed.
Each report includes policy, snapshot, and inventory digests, decisions, exceptions, and required notices.
Admission independently evaluates the reviewed policy before it accepts a report.
A candidate's `pass` value alone cannot authorize publication.

Use the release workflow's `tools.release_evidence verify` command with the resolved release SHA and tag.
Supply the reviewed producer workflow and the separate test subject directory.
The verifier checks attestations through `gh attestation verify`.
Admission emits four publication values only after the checks pass.

For an isolated offline installation, first obtain the exact reviewed wheelhouse for your platform.
Run `tools.python_closure smoke` with `--offline`, `--wheelhouse`, and `--configuration base` or `--configuration distributed`.
Use a new environment outside the checkout for each wheel and configuration.
The command checks the installed closure without importing candidate code during evidence inspection.
See [release operations](https://github.com/OpenRAE/sdl/blob/dev/docs/decisions/package-artifacts/operations.md) for the release procedure.
