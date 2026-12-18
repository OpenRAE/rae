# Participant-discoverable asset inventory methodology

This is the OpenRAE method for the inventory capture of assets that
participants can find. Its first validation used the TechVault
`shuffle-backend` asset during APTL issue #353. Later APTL asset captures were
downstream proof work. The companion assurance report
`docs/raes/inventory/methodology-assurance-report.md` records the basis of the
method. This basis comes from DevOps, the supply chain, reproducible research,
and verification and validation. The method has one inclusion rule:

> If a participant or agent could discover a fact from inside the range,
> capture it and attempt to specify it in OpenRAE.

The capture has no filters. It does not filter for relevance. It does not
filter facts that are accidental and keep facts that are deliberate. It does
not send facts to backend evidence early only because they came from Docker or
a different realization layer. OpenRAE is the authority for the method and the
specification.

A downstream runtime such as APTL can give the reference reality
for a proof pass. But it does not own the inclusion rule. The rule about what
participants can find sets the evidence boundary for inventory capture. It is
not the semantic frame for extensions to the SDL. Backend and provenance
evidence explain how the configuration was realized and how the claim was
captured. They do not make the set of facts that OpenRAE must try to specify
smaller.

## Scope and claim boundary

The method captures the configuration facts of an asset in a steady state. It
captures only facts in the boundary of what participants can find. These are
network facts, services, versions, packages, files, data, connections,
processes, mounts, credentials, configuration, and trust surfaces. They also
include each other fact that a participant or agent in the range could find.
The method also captures provenance and assurance files. Thus an auditor can
examine the discovery claim.

The method does not claim that a rebuild gives identical bytes. It does not
claim independent replication of scenario outcomes. It does not claim coverage
of dynamic behavior. The best description of the first TechVault validation
pass is an asset configuration inventory and a reproducible evidence bundle.

In the terms of digital twins, it is a digital model or a digital shadow. It is
not a live digital twin. The inventory is not always kept in sync with the
running system. It does not give a closed feedback loop.

Thus the practical standard for reproducibility is as follows:

- A different maintainer can find each captured fact that participants can
  find. The maintainer can also find its discovery vantage and the evidence for
  it.
- Each captured fact has an OpenRAE specification mapping or an OpenRAE issue
  for the expressivity gap.
- You can run the capture again with tools that are not commercial, on a local
  lab.
- The record clearly states limits, scanner output that changes with time, tags that can change, and skipped steps. It also states items held back because they belong to the operator or are outside the scenario.

This follows the framing of computational reproducibility in Peng (2011),
Goodman, Fanelli, and Ioannidis (2016), and Boettiger (2015). Keep the code,
environment, parameters, and files that you need to assess a computational
claim. Do not claim more than this. The result is not an independent
scientific replication.

## Requirement alignment

This method supports the OpenRAE requirements for apparatus, provenance,
disclosure of the realized form, replay, and realization honesty. It does not
replace these requirements. It does not define the final SDL syntax. Its role
is to make the trail of evidence and gaps explicit. Then the surfaces of these
requirements can use it:

- `EXP-704` apparatus context: Record the discovery vantages, the tool agents,
  the backend identity, the runtime identities, and the capture limits.
- `EXP-712` reproducibility and replay: Keep the commands that you can run
  again, the immutable file identifiers, the versions of scanners and tools,
  the checksums, and the known nonclaims.
- `EXP-720` canonical run provenance: Keep entities, activities, agents, and
  evidence files separate. Then later run records can cite the inventory.
- `EXP-722` disclosure of the realized form: Capture the realized runtime
  state, also when it is different from the authored intent or the backend
  defaults.
- `ASR-519` realization honesty: Require explicit mappings, caveats, and gap
  issues. Do not accept quiet approximation or claims that are only evidence.
- `DSL-115` and later DSL gap work: Send missing SDL expressivity to OpenRAE
  issue records. Include the evidence and the surfaces that you checked.

The downstream issue skeleton for this method is in
`docs/raes/inventory/asset-inventory-issue-template.md`. You can use it again
for each asset.

## Evidence model

Five layers describe each asset:

| Layer | Meaning | Typical evidence |
| --- | --- | --- |
| Discovery vantage | Where an in-range participant or agent could learn the fact. | Kali/red-agent shell, compromised app shell, blue console, service API, filesystem, network scan. |
| Captured configuration fact | The discovered fact itself, with no intent/relevance filtering. | IPs, DNS names, routes, ports, banners, versions, files, packages, env names/values visible in-range, processes, mounts, data, credentials. |
| OpenRAE specification mapping | The SDL element or OpenRAE contract that represents the fact. | `nodes`, `infrastructure`, `services`, `features`, `content`, `accounts`, `relationships`, `agents`, `objectives`, variables, or a cited OpenRAE issue. |
| Provenance | Where the realized artifact came from and which immutable identifiers were observed. | Image digest, image history, Dockerfile or upstream absence, source lockfiles, scanner/tool versions. |
| Assurance products | Derived artifacts used for audit, comparison, and gap filing. | CycloneDX or SPDX SBOM, vulnerability JSON, package list, filesystem hashes, evidence checksums. |

This follows the W3C PROV separation of entities, activities, and agents. A
document should not only say "shuffle-backend exists." It should identify the
authored source, the capture activity, the tool agent, and the evidence files
that result.

## Capture and specification recipe

Skip a step only when it does not make sense for the class of the asset.
Record the skip in the note for the asset. For example, an upstream image can
have no Dockerfile in the repository. Then record the image digest and the
image history. Do not act as if a local build recipe exists.

1. Define the discovery vantage points in the range.

   Find the positions of participants and agents that can find facts. Examples are the red-agent host, the blue console, a compromised container shell, and an exposed service API. Other examples are a web UI, a database session, a directory service, and a SIEM/SOAR console. Include each other position in the range that the
   scenario makes possible. Docker commands on the host are supporting
   evidence. They are not the main inclusion criterion.

2. Capture each fact that participants can find.

   From the related vantage points, capture these facts:

   - Network topology, IPs, DNS, routes, and ARP/neighbors.
   - Open ports, banners, TLS certificates, and HTTP headers.
   - Service versions, application pages, API metadata, and auth behavior.
   - Files, directories, package versions, and OS details.
   - Processes, listeners, mounts, and environment variables.
   - Secrets that participants can read, and data stores.
   - Workflows, logs, relationships, credentials, trust surfaces, and
     connections.

   Capture first. Do not filter for intent, portability, elegance, or
   accident.

3. Classify the asset for provenance and for a second run.

   Record these items:

   - The service name and the container name.
   - The source class.
   - The owning profile or family target.
   - The upstream or custom status.
   - The expected network identity.
   - The data volumes.
   - The secrets policy.
   - The steady-state boundary.

   Classify the source as
   `custom-build`, `upstream-image`, or `runtime-composed`.

4. Capture the source provenance.

   Keep these items:

   - The Compose service slice.
   - The related downstream runtime configuration references.
   - The Dockerfile or source package paths, when present.
   - The image ID and the repo digest.
   - The rootfs layers, the image history, and the build labels.
   - The language lockfiles.

   Tags that can change, such as `latest`, are never sufficient. Record them
   with the observed digest. For container images, also look for attestations
   that the registry shows. Record the result in the provenance block of the
   ledger. For first-party custom builds, use BuildKit/Docker build
   attestations if possible. These attestations give the SBOM and the
   provenance at build time. Keep the in-toto/SLSA predicate type, the builder
   identity, and the verification result when available.

5. Capture the realized runtime state.

   Keep these items:

   - The output of container inspect, network inspect, and volume inspect.
   - The process list, the listeners, and the mounts.
   - The OS release, the users and groups, and the working directory.
   - The command and entrypoint, and the exposed ports.
   - The restart policy, the resource limits, and the bind mounts.
   - The scenario-target secrets.

   Some target values have the shape of credentials, and participants can find
   them. Examples are credentials, password hashes, private keys, bearer
   tokens, generated service secrets, and configuration secrets. These are
   capture facts. Do not redact them from source inventory bundles. For
   example, the bcrypt hashes in the Wazuh/OpenSearch Security
   `internal_users.yml` are target configuration facts. If you replace them
   with `<REDACTED-...>`, the inventory becomes corrupt. Later OpenRAE and
   APTL mapping then cannot see the realized system.

   Secrets of the operator, and secrets outside the scenario, stay outside the
   capture boundary. These items are not scenario facts:

   - SSH keys of the host.
   - Cloud or CI tokens.
   - Credentials of maintainers.
   - Secrets of the local control plane.
   - Secrets of workstations.
   - Transcripts of earlier runs that are not related.
   - Material from a nearby environment that the capture got by accident.

   Exclude them. As an alternative, record the scope that you held back and the
   reason as a first-class entry in `capture-limits.txt`. Sanitized bundles for
   publication or export are separate derived views. They must not replace the
   authoritative source inventory bundle.

6. Capture the package and dependency inventory.

   Use an SBOM that follows a standard. CycloneDX JSON is the default for this
   spike, because Trivy can write it directly. SPDX is acceptable when a
   downstream consumer needs SPDX profiles. Also capture the output of the OS
   package manager. Also capture the language manifests or lockfiles that you
   can see inside the container. Each SBOM minification or normalization must
   be deterministic. Put it as a script in the bundle, and record it in
   `capture-limits.txt`. Syft CycloneDX output can be too large for the
   repository. To make it smaller, a package and component SBOM can turn off
   file catalogers. It can also remove the `syft:location:*` component
   properties. Do this only when two conditions are true. First, the package
   and component identity fields stay complete. Second, separate filesystem
   evidence is captured, or the record explicitly declines it. The exact
   command and jq transform are part of the reproducibility record. They are
   not a cleanup step only for the analyst.

7. Capture the patch and vulnerability state.

   Run an open vulnerability scanner, such as Trivy or Grype, against the
   immutable image digest. Store the full results in a format that a machine
   can read. Also store a count by severity, the scanner version, and the
   scanner image digest, if any. Vulnerability data is evidence that changes
   with time. It is not a permanent truth about the asset.

8. Capture the filesystem integrity for the important paths.

   Hash the application and configuration paths that are important to the
   scenario behavior. Exclude virtual filesystems and paths that change
   frequently. Examples are `/proc`, `/sys`, `/dev`, `/run`, caches, logs, and
   temporary directories. For larger assets, replace informal `sha256sum`
   output with a stable manifest tool. Examples are `mtree`, AIDE, and
   Tripwire.

9. Capture the relationships and trust surfaces.

   Record the inbound consumers and the outbound dependencies. Record the trust
   boundaries and the authentication surfaces. Record the privileged binds, the
   exposed listeners, the data volumes, and the hidden backend requirements.
   In this step, you can see Docker socket binds, service DNS names, static
   IPs, and healthcheck dependencies.

10. Try the largest OpenRAE mapping, but do not quietly make evidence into
    specification.

   For each fact that participants can find, find the most specific OpenRAE
   carrier. First, keep the exact observation in the source evidence bundle and
   in `mapping-ledger.yaml`. Then decide what it is.

   It can be authored or default contract state. It can be a planned or realized choice. It can be an
   observation or a derived interpretation. Schema compatibility alone does not
   authorize you to copy a captured value into the SDL.

   Try to show the deliberate scenario requirements in OpenRAE SDL. Use the
   most specific current SDL surface. These are nodes, infrastructure,
   services, features, content, accounts, relationships, agents, objectives,
   workflows, and variables. A contract surface is also possible, if one
   exists.

   Ask two separate questions at this stage. The first question is
   "Where can OpenRAE keep this fact exactly?" The second question is "Does
   the scenario author intend to require it?" By default, these items stay
   evidence:

   - Generated Docker network and endpoint IDs.
   - Generated DNS identities.
   - Health results.
   - The version, database, time, and findings of a scanner.

   A deliberate promotion into the SDL makes the value normal contract state.
   This state is exact, constrained, or open. Record the result in
   `mapping-ledger.yaml`. Do not use only prose. Each captured fact must have
   one of these dispositions:

   - `encoded`: The current OpenRAE can show the fact directly.
   - `encoded_with_caveat`: The current OpenRAE can show the fact. But the
     later encoding issue must keep a stated limit.
   - `blocked_by_raes_gap`: OpenRAE does not have a surface with the correct
     meaning.
   - `blocked_by_aptl_gap`: OpenRAE can express the fact. But APTL cannot yet
     realize or use that SDL.
   - `needs_gap_triage`: Use this only as a temporary local state before you
     file or link the required issue.

   The ledger itself is a file that a schema governs. The current reference
   implementation is the APTL `aptl raes-inventory` CLI. `aptl raes-inventory
   schema` prints the current JSON Schema. The Pydantic model generates it.
   `aptl raes-inventory validate <asset-dir>` fails on problems with the
   schema, the evidence paths, and the accountability of the mappings.

11. Handle OpenRAE gaps immediately.

   Some captured facts that participants can find are not fully expressible in
   OpenRAE. For each one, search the OpenRAE issue tracker for an issue that
   covers the missing expressivity. If an issue exists, record the evidence
   path. Then stop for discussion. If no issue exists, make a new OpenRAE issue
   with these items:

   - The discovered fact or class of facts.
   - The vantage point in the range that can find it.
   - The evidence path in the downstream bundle.
   - The OpenRAE surfaces that you checked.
   - Why these surfaces are not sufficient.
   - The proposed OpenRAE expressivity requirement.

   After you link or make the issue, stop and discuss. Then continue with more
   gaps.

12. Publish a reproducibility bundle.

    The directory for each asset should include these items:

    - A README.
    - `mapping-ledger.yaml`.
    - The raw evidence.
    - The capture commands or the script that made the evidence.
    - The evidence checksums.
    - Focused tests that parse the evidence.
    - Explicit notes on skipped or normalized steps.

    This supports artifact review in the ACM style. Make the files available
    and possible to evaluate. Then state exactly which result claims they
    validate.

13. Plan the correspondence checks.

    Method issues do not have to finish the OpenRAE encoding. But they must
    define how later issues will prove correspondence. This is the
    correspondence between the encoded OpenRAE surfaces and the realized
    downstream state. Record these checks in the `correspondence_checks`
    section of the ledger. A check names these items: the source surface, the
    captured evidence, the ledger fact IDs, the method, the status, and the
    limit. Later encoding issues should change planned checks into implemented
    checks. These checks compare the encoded SDL and source package with new
    runtime evidence. They use explicit tolerances. This is the verification
    and validation layer for the inventory method. The ledger verifies the
    evidence and the mappings now. Later checks validate that the encoded model
    agrees with the realized scenario asset.

## Tooling baseline

The baseline deliberately does not use commercial services or services of
cloud providers.

Required local tools:

- Docker and Docker Compose, to examine images, containers, networks, and
  volumes.
- `jq` and `yq`, to get structured data from JSON and YAML.
- `sha256sum` or equivalent coreutils, for evidence checksums.
- Trivy, for image scans, CycloneDX SBOM output, and vulnerability JSON.
- A downstream ledger validator. The current reference implementation is
  `aptl raes-inventory validate <asset-dir>`. It validates the mapping ledger
  and its evidence references.
- `aptl raes-inventory gaps <asset-dir>`, to list the OpenRAE and downstream
  implementation issues. Later encoding work must resolve or use them.
- `aptl raes-inventory schema`, to examine the reference ledger schema.
- Docker Buildx `imagetools inspect`, build-time `--sbom`, and
  `--provenance`, or equivalent in-toto/SLSA attestation tools, for
  provenance capture.

Useful optional tools:

- Syft, to make an SBOM, and Grype, for an independent vulnerability scan.
- CycloneDX CLI or SPDX tools, to validate or convert SBOMs.
- Scanner container images pinned by digest. Use them when the host does not
  have the binaries. Also use them when a capture needs a tool identity that
  you can run again, apart from the local package state.
- Cosign, notation, Rekor, or the signature tools of a registry. Use them when
  upstream images publish signatures or attestations that you can verify.
- `osquery`, for a richer live asset inventory when containers have enough
  host support.
- `mtree`, AIDE, or Tripwire, for stable filesystem manifests on larger
  assets.
- SCAP/OVAL tools, when the asset needs policy compliance checks and not only
  a package and vulnerability inventory.
- The citation MCP of Reactor and the Zotero translation-server. Use them to
  resolve primary literature by DOI during work on the method.

## Tested TechVault validation pass

The first proof pass captured `aptl-shuffle-backend` under the APTL
`docs/raes/inventory/shuffle-backend/`. It used a local lab that was already
running. It did not destroy and reset the lab first. Thus the output is
evidence for the method. It is not final SCN-010 acceptance evidence.

The pass proved that the method can capture an upstream-image asset with these
items:

- Immutable image identity and rootfs layer evidence.
- The Compose service intent and the static network identity.
- The volume and bind-mount surfaces.
- A runtime baseline of processes and listeners.
- The OS package inventory and the Go module manifests in the image.
- A CycloneDX SBOM and Trivy vulnerability output.
- Evidence checksums and pytest validation. The checks cover the handling of
  the capture boundary, the digest identity, the SBOM structure, and the
  consistency of the severity counts.

This proof pass is not yet a full pass for the largest possible discovery. It
uses mostly Docker evidence from the host and a container runtime baseline.
The next pass must add discovery commands that participants and agents run in
the range. Then it must try the largest OpenRAE specification from the
discovered facts.

Known limits are first-class data of the method. They are not footnotes in the
prose. The shuffle-backend ledger records these limits:

- The capture got the in-toto/SLSA provenance that the registry shows. But no
  one verified it with cryptography.
- Scanner output changes with time.
- The correspondence checks are planned. This method issue did not implement
  them.

## Issue breakdown implication

APTL #330, #331, #332, and #353 were useful as a downstream queue for the
validation of each asset. But they should not set who owns the OpenRAE method.
They should not set the order of cloning, specification, and capture alone.
The method should go into OpenRAE first. Then one upstream-image asset and one
custom-build asset should test it. After that, many OpenRAE or downstream
implementation gap issues can be filed.

In practice:

- APTL #353 (`shuffle-backend`) is the first upstream-image proof case.
- APTL #331 (`db`) is a second upstream-image point for comparison.
- APTL #330 (`webapp`) and #332 (`ad`) are custom-build cases. They should
  decide if source package capture needs more structure.
- Encode a fact in OpenRAE SDL as soon as you capture it, if participants can
  find it. If OpenRAE cannot express the fact, make or link the OpenRAE gap
  issue. Then stop for discussion.

These captures can show that cloning, specification, and capture need a
different division. If so, discuss the correction before you file many
downstream gap issues.

## References

Primary literature:

- Yamin, Katt, and Gkioulos, "Cyber ranges and security testbeds:
  Scenarios, functions, tools and architecture", Computers & Security,
  2020. https://doi.org/10.1016/j.cose.2019.101636
- Peng, "Reproducible Research in Computational Science", Science, 2011.
  https://doi.org/10.1126/science.1213847
- Goodman, Fanelli, and Ioannidis, "What does research reproducibility
  mean?", Science Translational Medicine, 2016.
  https://doi.org/10.1126/scitranslmed.aaf5027
- Boettiger, "An introduction to Docker for reproducible research",
  ACM SIGOPS Operating Systems Review, 2015.
  https://doi.org/10.1145/2723872.2723882
- Grieves and Vickers, "Digital Twin: Mitigating Unpredictable,
  Undesirable Emergent Behavior in Complex Systems", 2017.
  https://doi.org/10.1007/978-3-319-38756-7_4
- Kritzinger et al., "Digital Twin in manufacturing: A categorical
  literature review and classification", IFAC-PapersOnLine, 2018.
  https://doi.org/10.1016/j.ifacol.2018.08.474

Open specifications and tool references:

- W3C PROV-DM: https://www.w3.org/TR/prov-dm/
- CycloneDX 1.6 JSON reference: https://cyclonedx.org/docs/1.6/json/
- SPDX specifications: https://spdx.dev/use/specifications/
- SLSA specification: https://slsa.dev/spec/latest/
- in-toto specification: https://github.com/in-toto/specification
- NIST SCAP releases and SP 800-126: https://csrc.nist.gov/projects/security-content-automation-protocol/scap-releases
- Trivy SBOM documentation: https://trivy.dev/docs/latest/guide/target/sbom/
- ACM artifact review and badging: https://www.acm.org/publications/policies/artifact-review-and-badging-current
