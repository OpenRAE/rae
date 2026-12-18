# OpenRAE inventory methodology assurance report

This report examines if the OpenRAE asset-inventory method is defensible. It
uses four points of view: DevOps and security practice, supply-chain evidence
practice, the needs of reproducible research, and verification and
validation. APTL #353 used the method first.

But OpenRAE owns the method and
its semantic gates. This report is not a final TechVault asset specification.
Its purpose is to keep the method stable. Downstream asset captures and later
gap issues in OpenRAE and downstream do the full encoding work.

## Current position

The method is a defensible workflow from capture to specification, if you use
it with explicit ledger gates. The current reference implementation is the APTL
`aptl raes-inventory` CLI:

- `mapping-ledger.yaml` is the record of accountability for each captured
  fact.
- `aptl raes-inventory validate <asset-dir>` validates the ledger schema. It
  also validates the evidence references and the rules for mapping
  dispositions.
- `aptl raes-inventory gaps <asset-dir>` writes the list of gaps. Later issues
  must use or fix each gap in the list.
- `aptl raes-inventory schema` writes the current JSON Schema. The Pydantic
  ledger model generates it.

The method is not yet sufficient to claim final equivalence. Such a claim would
compare a future OpenRAE encoding with a realized downstream deployment. For
this claim, the planned correspondence checks in the ledger must become real
checks. This can occur only after the encoding exists.

## Practice alignment

| Concern | Methodology position | Basis |
| --- | --- | --- |
| Configuration management | Captures realized runtime configuration, evidence paths, mutable-tag limits, redactions, and disposition of each fact. | NIST SP 800-128 treats security-focused configuration management as an explicit lifecycle concern for establishing and monitoring configuration state. |
| Container security | Captures immutable image digest, runtime configuration, mounts, socket exposure, package inventory, and vulnerability scan state. | NIST SP 800-190 identifies container images, registries, orchestrators, runtime isolation, and host interactions as security-relevant surfaces. |
| SBOM practice | Captures CycloneDX SBOM and package inventory; accepts SPDX/CycloneDX as standards-backed formats. | NTIA/CISA SBOM guidance defines minimum SBOM transparency expectations; CycloneDX and SPDX are standard SBOM formats. |
| Provenance and attestations | Captures registry-visible Docker/OCI attestation manifests when available; requires first-party custom builds to prefer build-time SBOM/provenance attestations. | Docker Build attestations, SLSA provenance, and in-toto provide established supply-chain attestation patterns. |
| Evidence provenance | Separates captured facts, evidence paths, tool output, and provenance metadata. | W3C PROV distinguishes entities, activities, and agents for auditable provenance. |
| Reproducible research | Preserves enough artifact, tool, environment, and parameter evidence to rerun and challenge the claim. | Peng, Goodman et al., and ACM artifact-review guidance frame reproducibility as artifact-backed evaluation, not narrative alone. |
| Cyber-range scenario rigor | Treats scenario assets, services, topology, and evidence as explicit artifacts rather than backend lore. | Cyber-range literature emphasizes scenario definition, infrastructure, tooling, monitoring, and evaluation as separable concerns. |
| V&V / correspondence | Adds planned correspondence checks tying future OpenRAE surfaces to realized evidence. | NASA model/simulation assurance guidance and IEEE-style V&V practice emphasize evidence that the model satisfies requirements and corresponds to intended use. |

## Improvements made in this pass

The first APTL validation proof captured useful evidence. But it did not make
some risks in the method clear enough. The OpenRAE method now closes the
problems that you can see:

- Pydantic models now govern the ledger schema. A CLI writes the schema.
- The ledger now has an explicit provenance block. The block has the
  attestation status, the predicate types, the evidence paths, the
  verification status, and the limits.
- The shuffle-backend proof now captures Docker Buildx image-index evidence. It
  also captures the amd64 attestation manifest. The manifest shows an in-toto
  layer with the SLSA provenance predicate type.
- The ledger now has explicit records for correspondence checks. These checks
  are planned. They are not implemented yet. The first validation pass covered
  the method and the tools. It did not cover the final OpenRAE encoding.
- The docs state the limits of the scanners directly. They also state the
  limits of attestation verification and of correspondence.

## Remaining limits

These limits were acceptable for the first APTL #353 validation scope. Later
issues must not quietly carry them into final claims:

- The shuffle-backend capture came from a local lab that was already running.
  It did not come from a clean `aptl lab stop -v && aptl lab start` capture.
- The capture got the upstream attestations that the registry shows. But no
  one verified them with cryptography. No one checked the signature, the
  inclusion in the transparency log, or the builder identity.
- The Trivy SBOM and vulnerability outputs are scanner state. They depend on
  the tool, the database, the advisories, and the capture time. They are not
  permanent ground truth.
- The ledger proves accountability for the mapping. It does not prove that
  OpenRAE is semantically complete. OpenRAE #354 added the first typed runtime
  configuration surfaces. But later captures can still find more SDL gaps.
  Each gap needs its own issue.
- Correspondence checks are planned. Final encoding issues must implement them.
  The checks compare the content of OpenRAE and of the source package with new
  realized evidence.

## Required bar for later asset issues

Each later asset issue should meet this minimum:

1. Capture evidence from a clean lab in a steady state. If this is not
   possible, the issue must record why.
2. Use image references pinned by digest. Tags that can change are never
   sufficient.
3. Look for attestations that the registry shows on upstream images.
4. For custom builds, make or capture SBOM and provenance attestations at
   build time. Use Docker Buildx `--sbom` and `--provenance`, or equivalent
   in-toto/SLSA tools.
5. Validate the mapping ledger with `aptl raes-inventory validate`.
6. Run `aptl raes-inventory gaps`. File or link the gap issues. Do this before
   you put unsupported facts into OpenRAE fields with the wrong meaning.
7. Add or update correspondence checks. Then the future OpenRAE encoding can be
   verified against realized evidence.

## References

- NIST SP 800-128, *Guide for Security-Focused Configuration Management of
  Information Systems*. https://csrc.nist.gov/pubs/sp/800/128/upd1/final
- NIST SP 800-190, *Application Container Security Guide*.
  https://csrc.nist.gov/pubs/sp/800/190/final
- NTIA, *The Minimum Elements For a Software Bill of Materials*.
  https://www.ntia.gov/report/2021/minimum-elements-software-bill-materials-sbom
- CISA, *Software Bill of Materials*. https://www.cisa.gov/sbom
- CycloneDX specification overview. https://cyclonedx.org/specification/overview/
- SPDX specifications. https://spdx.dev/use/specifications/
- Docker Build attestations. https://docs.docker.com/build/metadata/attestations/
- SLSA specification v1.2. https://slsa.dev/spec/v1.2/
- in-toto project. https://in-toto.io/
- W3C PROV-DM. https://www.w3.org/TR/prov-dm/
- ACM Artifact Review and Badging. https://www.acm.org/publications/policies/artifact-review-and-badging-current
- Peng, "Reproducible Research in Computational Science", *Science*, 2011.
  https://doi.org/10.1126/science.1213847
- Goodman, Fanelli, and Ioannidis, "What does research reproducibility mean?",
  *Science Translational Medicine*, 2016.
  https://doi.org/10.1126/scitranslmed.aaf5027
- Boettiger, "An introduction to Docker for reproducible research",
  *ACM SIGOPS Operating Systems Review*, 2015.
  https://doi.org/10.1145/2723872.2723882
- Yamin, Katt, and Gkioulos, "Cyber ranges and security testbeds: Scenarios,
  functions, tools and architecture", *Computers & Security*, 2020.
  https://doi.org/10.1016/j.cose.2019.101636
- NASA-STD-7009, *Standard for Models and Simulations*.
  https://standards.nasa.gov/standard/nasa/nasa-std-7009
