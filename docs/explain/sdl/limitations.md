# SDL limitations

## Known expressiveness gaps

This page lists the known current gaps. Repository tests, examples, and stress
tests found them. The stress tests used 19 scenarios from 8 platforms. The list
is evidence from the current corpus. It does not prove completeness.

### Deployment authoring boundaries (by design)

The SDL keeps authored deployment intent apart from observed runtime facts.
[ADR-033](../../decisions/adrs/adr-033-scenario-delivery-boundary-for-runtime-node-state.md)
defines this boundary. Backends own the deployment mechanics. Examples are
Docker Compose profiles, host port publication, image builds, and engine
realization.

The node `runtime` surface can record observed runtime facts for analysis and
parity. The table shows the facts that it can record.

| Runtime surface | Observed facts | Decision record |
| --- | --- | --- |
| Container process and host settings | Mounts, Linux capabilities, namespace modes, entrypoints, image commands, extra hosts, DNS options, security flags, resource limits, health status and logs, and filesystem inventory | - |
| Local identity database | `/etc/passwd` users, `/etc/group` groups, and sudo/sudoers grants | - |
| Software component identity | Component identity below package-manager row granularity | [ADR-034](../../decisions/adrs/adr-034-runtime-software-component-inventory.md) |
| Container network realization | Per-network aliases and DNS names, hostname/domain identity, and endpoint MAC/IP/prefix/gateway. Backend network and endpoint identifiers with stability classification, host-published port bindings, and observable backend driver/IPAM detail | [ADR-025](../../decisions/adrs/adr-025-container-network-realization-surface.md) |
| Application HTTP route/API/UI surface | Route paths and methods, owning service, auth/session requirements, typed request inputs, responses, and template/static associations. Route-specific vulnerability placement, exposed fixture secrets or diagnostic disclosures, and redirect/error behavior | [ADR-026](../../decisions/adrs/adr-026-application-http-surface-inventory.md) |
| Database logical state | Databases, schemas, tables, database-local roles, grants, listeners, settings, and database-access bindings | [ADR-029](../../decisions/adrs/adr-029-database-logical-state-runtime-surface.md) |
| DNS service logical state | Authoritative zones, RRsets, typed common RDATA, resolver policy, forwarders, DNSSEC posture, dynamic-update posture, logging posture, settings, and evidence refs | [ADR-039](../../decisions/adrs/adr-039-dns-service-runtime-inventory.md) |
| Network-sensor monitoring posture | Passive or inline NSM/IDS sensor identity, capture mode/interfaces, monitored network refs, and evidence refs | [ADR-042](../../decisions/adrs/adr-042-network-sensor-runtime-monitoring.md) |
| Network detection-engine runtime inventory | App-layer parsers, rule sources, network zoning/address-set variables, output streams, control channels, and evidence refs | [ADR-044](../../decisions/adrs/adr-044-network-detection-engine-runtime-inventory.md) |
| Application-internal RBAC stores | Principals with credential classification, roles, resource-scoped permission grants, role mappings, and tenants | [ADR-046](../../decisions/adrs/adr-046-app-authorization-runtime-inventory.md) |
| Recurring scheduled-job cadence and run-state | Closed interval/cron/calendar recurrence, plus observed last/next run and last result. The surface records cadence only. | [ADR-047](../../decisions/adrs/adr-047-scheduled-job-runtime-inventory.md) |
| Non-relational datastore logical state | Search/wide-column/key-value clusters, structured index mapping/template manifests, partitions with shard/replica or replication geometry, key-value persistence posture, transport security, and settings. Per-node engine provenance adds version/build hash/build type, heap byte bounds, mlockall, a typed per-plugin-versioned plugin inventory, and a product-neutral client/peer endpoint inventory. The endpoint inventory is published topology, not OS-bind or host-publication proof. Partial descriptions, supplied-state integrity, and internal RBAC delegation through `authorization_ref` are supported. | [ADR-048](../../decisions/adrs/adr-048-datastore-service-runtime-inventory.md), [ADR-058](../../decisions/adrs/adr-058-datastore-node-engine-provenance-and-endpoints.md) |
| Security-platform application runtime inventory | Composable provider-neutral capabilities, product metadata, markings, upstream bindings, connectors, and settings. Legacy product categories and bounded content-object manifests stay accepted but deprecated. They do not imply completeness. | [ADR-049](../../decisions/adrs/adr-049-platform-application-runtime-inventory.md) |
| Forwarding / intel-sync agent runtime inventory | Sources, transforms, ship targets, buffer policy, reload channels, and settings for log forwarders and intel-sync co-processes. Optional composed pipelines and ship-target node/service refs resolve at scenario scope. | [ADR-050](../../decisions/adrs/adr-050-forwarding-agent-runtime-inventory.md) |
| Container-spawn orchestration-authority runtime inventory | Engine, scope, spawn templates, lifecycle policy, realized children, and a privilege class. The privilege class can reference a same-node control-interface shell. Selected operations need independent support, prerequisites, and authorization. | [ADR-051](../../decisions/adrs/adr-051-orchestration-authority-runtime-inventory.md) |
| SIEM/security-monitoring manager runtime inventory | Manager identity, listeners, components, enrolled agents, agent groups, detection-content sets, parsed detection definitions, and settings | [ADR-040](../../decisions/adrs/adr-040-security-monitoring-manager-runtime-inventory.md), [ADR-045](../../decisions/adrs/adr-045-security-monitoring-detection-definition-semantics.md) |
| Mail-service logical state | Listeners, domains, mailbox stores, mailboxes, aliases, routing rules, queues, and settings | [ADR-038](../../decisions/adrs/adr-038-runtime-mail-service-logical-state.md) |
| File-sharing and resource-access state | Shares, principals, access rules, and access observations | [ADR-037](../../decisions/adrs/adr-037-runtime-file-service-and-filesystem-presence-semantics.md) |
| Generic observed service listeners | Bind endpoint, transport, address family, scope, owner, and readiness evidence | [ADR-043](../../decisions/adrs/adr-043-runtime-service-listener-surface.md) |
| Directory/domain/realm/IdP/IAM/federation identity-authority state | Authority namespaces, services, subjects, policies, and typed relationships | [ADR-032](../../decisions/adrs/adr-032-directory-domain-identity-runtime-surface.md) |

Typed relationship subtypes on the top-level edge carry the access detail
between elements. The subtypes are database, mail, forwarding,
service-integration, and reverse-proxy-upstream access
([ADR-052](../../decisions/adrs/adr-052-typed-runtime-relationship-subtypes.md)). Untyped
relationship properties do not carry this detail.

Some items are deliberately not gaps. Each one maps to a surface that exists,
and the record calls this a confirmation fold:

- A standalone Suricata IDS node uses the `network_detection_engines` and
  `network_sensors` surfaces.
- A relational database uses `database_services`.
- OS-local users, groups, and sudo use `runtime.local_identity`.
- Transport and TLS exposure use `service_listeners`, `applications`, and
  `runtime.network`.

The
[SCN-010 expressivity gap analysis](../../raes/inventory/scn010-expressivity-gap-analysis.md)
records each fold field for field. This shows that the observable-parity gate
stops over-building as well as under-coverage.

Container image build provenance is a separate source-artifact surface. Issue
#364 and [ADR-023](../../decisions/adrs/adr-023-container-image-build-provenance-surface.md)
track it. A record of either surface in SDL does not make Docker, Compose, or a
specific container engine the normative deployment model.

### Specification-layer gaps

The table lists the current SDL expressiveness gaps.

| Gap | Description | Candidate Precedent |
|-----|-------------|-------------------|
| **Hosted registry operations / ecosystem distribution** | OCI-backed module resolution, lockfiles, trust policy, and publishable image-layout packaging exist. But this repository does not operate a shared registry service, signer distribution, or ecosystem-wide discovery policy | Terraform registry, OCI artifact delivery |
| **Manual compensation APIs / advanced rollback patterns** | SDL workflows support explicit automatic compensation targets, reverse-completion rollback ordering, and cancel/timeout/failure compensation observation. They do not support manual rollback triggers, nested compensation-of-compensation, or richer exception-style recovery surfaces | CACAO v2.0 workflow types, saga compensation patterns |
| **Temporal operators** | STIX-style FOLLOWEDBY/WITHIN for time-ordered event assertions | STIX Patterning Language |
| **Full time and clock model** | The SDL currently exposes timelines, timeouts, and budget-like controls. It does not provide a full authoring surface for time domains, clock authority, pacing/dilation policy, or synchronization mode. It also does not provide explicit ordering/deadline semantics across different realizations | Time-and-simulation primary references under `research/`, ROS 2 Clock and Time, FMI, ns-3 realtime, DEVS/time-management literature |
| **Full solver-backed verification** | Global proof-style verification that attack paths are reachable and defenses are consistent is not implemented. The repository uses lightweight semantic modeling, invariants, typed contracts, and selective property/state-machine methods | VSDL SMT solver, CRACK Datalog |
| **Full participant behavior surface** | The current `agents` section under-expresses richer role-neutral behavior concerns such as tool/affordance declarations, control-context assets, decision-surface exposure policies, episode structure, and benchmark-oriented participant assets | CybORG, OpenRange, Open Trajectory Gym |
| **Materialized evidence capture and provenance** | SDL has implemented `evidence_requirements` syntax, a published schema, fixtures, and fail-closed validation for portable capture intent. It does not itself materialize captures, prove collection, calculate integrity, or retain artifacts. It does not supply complete run-level provenance and loss reporting. Those are processor/backend and experiment-evidence responsibilities | OpenRange, OCSF-informed telemetry models |
| **Multi-tenancy** | Multiple independent exercises sharing infrastructure | Locked Shields team-per-subnet model |

### Ecosystem-layer gaps (outside pure SDL syntax)

Some current requirement work is deliberately broader than SDL syntax. These
concerns are first-class ecosystem requirements. Published contracts and
implementations do not fully materialize them yet:

- Manifests for the participant implementation of agents, policies, scripts,
  and human-control proxies.
- Provenance and exposure disclosure for the participant implementation in run
  records.
- Complete contract surfaces for evidence capture, augmentation disclosure, and
  participant exposure.

These items do not show backend leakage into the SDL. They are ecosystem
surfaces next to the SDL. They must stay apart from authored scenario meaning.

### Variable resolution

The model stores variables (`${var_name}`) as literal strings. The parser does
**not** resolve them. The results are as follows:

- The validator can confirm that a full-value `${var}` reference has a matching
  variable definition.
- Some cross-reference rules need the final concrete value of a placeholder.
  The repo-owned instantiation phase runs these rules.
- You can set selected leaf enum-backed property fields with a variable.
  Discriminant enums, schema-shaping enums, and user-defined mapping keys stay
  concrete.
- The repo-owned instantiation phase type-checks the substituted runtime
  values. It does this before compilation and runtime planning.

This is a deliberate design choice, and it agrees with the CACAO model. But the
repo owns the substitution semantics. Backends do not interpret them.

## What has been validated

Tests ran the SDL against 19 scenarios from 8 platforms. This shows coverage of
the listed examples. It does not show general domain completeness. It also does
not show that the SDL is usable for all cyber-range designs.

| # | Scenario | Source | Nodes | Services | Vulns |
|---|----------|--------|-------|----------|-------|
| 1 | OCR Full Exercise | OCR test suite | 3 | - | 1 |
| 2 | CybORG CAGE-1 | CAGE Challenge 1 | 7 | - | 2 |
| 3 | CybORG CAGE-2 (13-host) | CAGE Challenge 2 | 16 | - | 5 |
| 4 | CALDERA Ransack | CALDERA adversary | 0 | - | 0 |
| 5 | Atomic Red Team T1003 | Atomic tests | 0 | - | 0 |
| 6 | CyRIS DMZ | CyRIS | 7 | 3 | 2 |
| 7 | KYPO CTF | KYPO | 3 | - | 3 |
| 8 | HTB Machine | Hack The Box | 2 | 3 | 2 |
| 9 | Enterprise AD | Multi-domain lab | 10 | - | 6 |
| 10 | Cloud Hybrid | AWS VPC + on-prem | 9 | - | 3 |
| 11 | Exchange + data | SDL extended | 5 | 3 | 1 |
| 12 | CybORG with agents | CAGE-2 + agents | 9 | - | 1 |
| 13 | AD trust + federation | Multi-domain + vars | 6 | - | 2 |
| 14 | Incalmo Equifax | MHBench | 6 | 7 | 2 |
| 15 | NICE Challenge 17 | NICE/NIST | 6 | 9 | 3 |
| 16 | CCDC 2007 | Competition packet | 5 | 11 | 0 |
| 17 | HTB Offshore-style | ProLab | 6 | 11 | 6 |
| 18 | Metasploitable 2 | Classic lab | 2 | 23 | 11 |
| 19 | Locked Shields IT/OT | NATO exercise | 7 | 13 | 0 |

A 28-node enterprise lab topology is also written in SDL and validated. It has
4 networks, 17 health checks, and 17 vulnerabilities.

The directory/domain identity surface came after the older Enterprise AD and AD
trust/federation corpus entries. Targeted parser and model tests now cover it.
The AD/ADFS `runtime.identity_authorities` example in the hospital ransomware
scenario also covers it. This coverage validates the neutral reference and
redaction mechanics of OpenRAE. It does not claim that OpenRAE mirrors full AD
DS, LDAP, Kerberos, SCIM, SAML, OIDC, cloud IAM, or BloodHound schemas.

Targeted parser, model, validator, and module-composition tests cover the DNS
runtime surface. This coverage validates the neutral RRset, resolver-policy,
evidence-ref, and reference mechanics of OpenRAE. It does not claim that OpenRAE
mirrors full BIND, CoreDNS, PowerDNS, NSD, Knot, provider API, passive DNS, or
telemetry schemas.

Property-based fuzz tests (Hypothesis) sent more than 1,050 random inputs
through the parser. No input caused an unhandled crash.

## Research corpus and verification scope

The SDL lineage and precedent documents cite external work at two different
evidence levels. This difference is important:

- **Primary-source-verified**: standards, specifications, peer-reviewed papers,
  and technical reports. Each has a resolvable DOI or maintainer URL that a
  reader can check. These sources carry lineage and terminology weight.
- **Secondary or current-research**: preprints, surveys in progress, vendor
  pages, and project manuals. These can explain terms or show why a concern
  exists. They are **not** settled normative authority. The citation labels each
  one. For example, [lineage.md](lineage.md) cites the TechRxiv cyber-range
  scenario survey as a preprint.

The working citation corpus of the project is in a local `research/` tree that
git ignores. This tree is the non-normative `research_notes` root in
[`authority-boundary.yaml`](../../../specs/authority/authority-boundary.yaml).
It is not part of the published repository. Some references could otherwise be
checked only from that private corpus or a private Zotero library.

The repository keeps a snapshot of their citation metadata under
[`docs/research/primary/`](../../research/primary/index.md). Thus you can check
each cited claim from the repository alone. The experiment-core research log
uses the same rule. It uses published sources only and does not accept
preprints as primary evidence. See its "Source Rule" in
[`2026-05-26-search-log.md`](../../research/experiment-core/2026-05-26-search-log.md).
