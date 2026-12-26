# ADR-124: Consumer software licenses

## Status

accepted

## Date

2026-12-21

## Classification

Classification: FM2
Required artifacts: Decision invariants, typed inventory contracts, unit tests, graph property tests, differential installation checks
Waivers: none

## Context

[Issue #2180](https://github.com/OpenRAE/rae/issues/2180) requires permissive grants for software that consumers receive or need.
Python metadata can omit embedded libraries.
Repository tools can have different terms from their outputs.
The MCP SDK and HTTP client bring certifi into the runtime.

## Decision

The [license design](../issue-2180-consumer-software-licenses-design.md) defines these invariants.

1. Each consumer software component requires a grant on the Blue Oak Council License List, version 16.
   A fixed list gives the same result for the same inputs.
   Each grant needs proof from the exact file.
   The release must meet all terms of that grant.
   The authorized software exception is unmodified `option-ext` 0.2.0 under MPL-2.0 inside `temporalio==1.38.0`.
   This exception applies only to `distributed`; its presence in `base` fails acceptance.
   Authorization: `issue-2180-user-authorized-mpl-2.0-option-ext`.
2. The standard library and Pydantic provide the MCP stdio interface.
   The remote authority uses the standard HTTP and TLS libraries.
   This removes both paths to certifi.
3. Only distributed remains a published extra.
   PEP 735 groups keep dev and docs tools in the clone.
   A tool needs proof that its code stays out of the product.
4. Non-code material retains its own terms.
   The user also authorizes only pinned, unmodified `webpki-root-certs` 1.0.12 certificate data under `CDLA-Permissive-2.0` inside `temporalio==1.38.0`.
   It is permitted only in `distributed`; its presence in `base` fails acceptance.
   Authorization: `issue-2180-user-authorized-cdla-permissive-2.0-webpki-root-certs`.
   The FIPA names let tools share a vocabulary.
   The PDF stays out of the package.
5. Admission independently checks the reviewed revision, artifact bytes, component graph, grants and notices.
   Only the release wheel and source archive can ship.
   The wheel built from that archive serves as a test input.

## Alternatives considered

- A package allowlist misses native components and changes within a package version.
- Removing certifi from an installation leaves unsatisfied dependency declarations.
- Applying the consumer list to every analysis tool excludes isolated checks such as Sonar.
- Removing the FIPA identifiers changes the packaged vocabulary.

## Consequences

Users can trace the terms for each file.
Maintainers must keep the MCP server and HTTP client compatible with their peers.
Each new build needs proof of its contents.
Missing proof stops the release.
The decision leaves historical releases and existing copyright notices intact.

The closed `authorized_exceptions` contract pins the component identity, parent, version, expression and permitted configuration.
The evaluator compares the upstream crate SHA-256 with the supplier SBOM and inventory provenance.

The required digest is `04744f49eae99ab78e0d5c0b603ab218f515ea8cfe5a456d7629ad883a3b6e7d`.
A missing or changed digest, changed parent version, or absent modification evidence stops acceptance.
The inventory must record `unmodified: true`.
The component evidence and shipped `THIRD_PARTY_NOTICES.md` must retain the full MPL-2.0 text, copyright and source URLs.
Both the wheel and source distribution carry these notices.
This authorization does not permit other MPL, LGPL, GPL or AGPL components or provide a general waiver.

The certificate-data exception pins SHA-256 `293198dcebfb821155b5092ab94b5a82ff180eddd7241df3bd6e66a4ffd1a585`.
It requires the same parent, configuration, supplier evidence and unmodified checks.
The inventory classifies this component as non-code data and retains its attribution.
The [notice](../../../implementations/tooling/licenses/notices/webpki-root-certs/NOTICE) and shipped notices retain the full CDLA-Permissive-2.0 text.
Digest, version or license changes stop acceptance.
The checks compare recorded supplier digests; they do not independently hash upstream archives or reproduce supplier builds.

`tools.license_runtime` owns reviewed runtime graphs and their comparison.
`tools.consumer_verification` owns offline probes and their result records.
Release generation and admission share these helpers.
Runtime packages do not import repository tools.

## Amendments

| Date | Ref | Summary |
| --- | --- | --- |
| 2026-12-23 | #1804 | On go-cutover, ADR-124 named the Go architecture model, now ADR-126. The dev sync brought this accepted ADR; its decision is unchanged. |
| 2026-12-25 | #1804 | The Go cutover removed the Python distribution with its temporalio dependency. Its two authorized exceptions left the license policy. The grant rules now apply to the Go module and the raes-mcp archive. |
