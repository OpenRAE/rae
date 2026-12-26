# Reference case inventory

The [machine-readable inventory](../../../implementations/tooling/release/reference-cases.json) names every test function in the #1226, #1227 and #1414 release modules and `test_release_workflows.py` at `d4b83ba85831e16b27f96501b24957c993b648fe`.
It also names each case added to those modules after that revision.
It groups the cases by applicable contract and lists the native checks for that group.
A group maps an invariant family; it does not claim that a Go archive has Python wheel semantics.

| Reference family | Native control |
| --- | --- |
| Artifact admission | Fixed subject and sidecar sets; byte digests; contained executable; source, workflow, run and policy joins |
| Attestation verifier | Fixed maintained-client arguments; bounded strict JSON; trusted producer; authenticated candidate and invocation |
| Publication handoff | Complete admission before atomic output; new sink; safe names, sizes and digests |
| Evidence documents | Deterministic CycloneDX 1.6; compiled module versions and sums; dependency edges; separate build inventory |
| Runtime closure | Executable build information reconciled with module locks; no candidate imports; source metadata checked before Go runs |
| Workflows and recovery | Protected tooling; exact-SHA canonical verifier; explicit producer success; separate signing and publication; original-byte retries |
| Repository naming (#1414) | Checkout-free publisher uses repository-qualified GitHub API endpoints |

Python extras, markers, CPython target selection, site-packages, uv, Hatch, and wheel projection have no Go equivalent.
#1804 removed their release gates with the Python distribution.
The release no longer publishes to PyPI (#2177).
Go release support is explicitly Linux amd64 with CGO disabled and the reviewed toolchain.
The runtime repository's release configuration belongs to #1895.

Native regressions cover changes to archives during smoke testing and changes to the parsed index.
They also cover held-parent output cleanup, upstream license texts and child-process cleanup after successful exit.
Publisher tests execute the prepared shell against a private fake GitHub client.
They cover fresh publication, annotated tags, matching public retries, partial uploads, conflicting files and failed listings.
They also cover moved tags, changed release identities, changed local evidence and uncertain upload responses.
They make no GitHub writes.

## Observed local product build

An unsigned local source snapshot exercised the actual SDL product module.
The snapshot tree was `03461861cd686c7077ca52de57aef8ee122790e9`.
Its local commit object was `8659fb1a228ce052f52adc04aa969250186825c7`.
The build used the test tag `implementations/go/v0.0.0`; it created no tag or release.

The builder produced a 63,587,772-byte source archive and a 22,103,705-byte executable archive.
Two independent source extractions produced the same 48,296,743-byte executable, SHA-256 `63a128d7cf65b578b776275302d420b166f4d1cad067f5d47327a8cc435d8af7`.
The executable extracted from the archive passed MCP initialization, tool-list and tool-call checks inside the operating-system sandbox.
The binary SBOM included the 19 linked module dependencies, and the archive included their license and notice texts.

A second archive operation on the same Git objects produced the same source archive.
Its SHA-256 was `53f1b77c03dbacb41d7bec898867b928da59906253ac64d7f6c99f28957ed2b5`.
A regression also checks the explicit UTC-epoch member timestamp.

The existing external consumer fixture also passed its shared-primitives, contract-validation and associated-artifact cases against the archived candidate.
A private file-based Go module proxy supplied that candidate without a local module replacement.
No candidate module was uploaded or published.

This observation covers local construction and extracted-byte behavior.
It does not establish a GitHub signature, hosted runner qualification or production admission.
The protected manual workflow supplies those observations after merge; its dry run has no publication authority.

The approved Python smoke repair was also checked with real local distributions.
The existing constrained build produced the Python `12.0.0` wheel and sdist-derived wheel.
The reviewed 96-wheel smoke closure installed both in separate environments without network resolution.
Each installed distribution passed all 38 provisioning conformance cases inside the namespace sandbox.
Both retained version checks matched `12.0.0`.
