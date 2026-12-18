# Lineage and prior work

OpenRAE is not a clean-room language. It is a consolidation layer over other
work. That work solves nearby parts of the same problem:

- Cyber range SDLs.
- Adversary emulation formats.
- Environments for agent evaluation.
- Runtime architectures.
- Schemas for security events.

This page is a short map of the main influences. It is not a claim of
provenance or compatibility. It is not a full bibliography. For the design
rationale, see [Design Precedents](precedents.md). For a comparison with
precedent systems on each dimension, see
[Related-Work Comparison](related-work-comparison.md). That page also shows
where those systems lead OpenRAE.

The normative audit record is
[`contracts/provenance/sdl-lineage-ledger-v2.json`](../../../contracts/provenance/sdl-lineage-ledger-v2.json).
It does these things:

- It separates intellectual lineage from derivation of artifacts or code.
- It separates both from implementation examples.
- It pins source revisions and bibliographic identities.
- It records compatibility in each direction.
- It records the disposition of notices.

An influence on this page is not, by itself, a claim that OpenRAE took
syntax, semantics, examples, or code from that source.

## Specification surface

- [Open Cyber Range SDL](https://documentation.opencyberrange.ee/docs/sdl/reference/)
  is the closest SDL precedent. OpenRAE starts from its section surface for
  authors. This includes logical nodes, infrastructure, features, conditions,
  entities, injects, events, scripts, and stories. OpenRAE keeps the logical
  scenario surface separate from backend realization. It does not treat the
  SDL as a deployment format. Per
  [ADR-073](../../decisions/adrs/adr-073-scoring-reward-language-scope.md), it
  removed the scoring concepts of OCR: metrics, evaluations, TLOs, and goals.
  Graded scoring and reward are in the experiment and evaluator plane.
- The [Open Cybersecurity Schema Framework](https://ocsf.io/) influences the
  event and schema side of the architecture. Its model of schemas, profiles,
  extensions, and an attribute dictionary is the main precedent. It is the
  precedent for portable telemetry and for disciplined schema evolution.
- Work on domain-specific languages informs the architecture. This includes
  the classic DSL literature and formal cyber-range DSLs such as VSDL and
  CRACK. They inform the separation of concrete YAML syntax, semantic models,
  validation, compilation, and runtime contracts.

## Scenario concepts

- [CACAO Security Playbooks v2.0](https://docs.oasis-open.org/cacao/security-playbooks/v2.0/security-playbooks-v2.0.pdf)
  informs variables, objective composition, and the graph structure of
  workflows. It also informs the difference between authored playbook intent
  and concrete execution.
- [STIX 2.1](https://docs.oasis-open.org/cti/stix/v2.1/stix-v2.1.html)
  informs typed directed relationships and references between objects.
  OpenRAE uses that pattern for scenario elements. It does not use it for
  threat-intelligence objects.
- CyRIS, KYPO, OCR, VSDL, and CRACK are earlier systems for the definition of
  scenarios. Their strongest shared lesson is this. Scenario meaning must be
  more than a deployment script.
- SBOM standards such as [CycloneDX](https://cyclonedx.org/specification/overview/)
  and [SPDX](https://spdx.dev/use/specifications/) inform the vocabulary for
  the identity of runtime software components. These are useful portable
  facts: the component type, the version, purl and CPE, hashes, and the
  lineage of the package or manifest. OpenRAE uses those identity concepts
  under `Node.runtime.software_components`. It does not import raw SBOM
  documents or scanner output into the SDL schema. It also does not import
  the semantics of invocations or capabilities.

[Issue #160](https://github.com/OpenRAE/rae/issues/160) tested the difference
between authored, defaulted, planned, realized, observed, and derived facts.
This difference is a boundary between carriers. It is not a vocabulary tag:

- SDL and `model_fields_set` carry authored and defaulted meaning.
- Compiler plans carry planned operations.
- Realization provenance and disclosures of the realized form carry admitted
  choices.
- Evidence records and inventory ledgers carry observations.
- Contracts for derived measures carry interpretations.

Thus Docker identifiers, health results, and scanner state stay evidence. This
is true even when an SDL model could show the same scalar shape. Only
deliberate authoring promotes a fact into scenario requirements.

## Directory, domain, and identity authority semantics

The `runtime.identity_authorities` surface is the response of issue #401 to a
gap. The gap was in the TechVault AD inventory of APTL. The surface is not a
clean-room invention. But it is also not a copy of one directory format or
attack-graph format.

OpenRAE uses earlier work in four different ways:

- **Scenario-language precedents:** The top-level `accounts` keeps the
  lineage of account placement from CyRIS. CyRIS implements
  `add_account` and `modify_account` as code operations that manage hosts and
  users
  ([modules.py](https://github.com/crond-jaist/cyris/blob/8b65a30581cdd8e126c7b1fa26db2a4b770b7f17/main/modules.py)).
  Thus OpenRAE continues to treat `accounts` as curated resources for
  scenarios and provisioning. OpenRAE does not infer a full directory service
  from those accounts.
- **Primary industry standards:** These standards supply terminology:
  - LDAP and X.500 ([RFC 4510](https://www.rfc-editor.org/rfc/rfc4510),
    [RFC 4512](https://www.rfc-editor.org/rfc/rfc4512)).
  - Kerberos ([RFC 4120](https://www.rfc-editor.org/rfc/rfc4120)).
  - SCIM ([RFC 7643](https://www.rfc-editor.org/rfc/rfc7643),
    [RFC 7644](https://www.rfc-editor.org/rfc/rfc7644)).
  - [SAML V2.0 Assertions and Protocols](http://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf).
  - OAuth 2.0 ([RFC 6749](https://www.rfc-editor.org/rfc/rfc6749)).
  - [OpenID Connect Core 1.0](https://openid.net/specs/openid-connect-core-1_0-18.html).
  - [NIST SP 800-63C-4](https://doi.org/10.6028/NIST.SP.800-63C-4),
    [NIST SP 800-162](https://doi.org/10.6028/NIST.SP.800-162), and
    [NIST SP 800-207](https://doi.org/10.6028/NIST.SP.800-207).

  The terms are for authorities, naming contexts, realms, issuers, tenants,
  subjects, groups, attributes, and policy inputs. They also cover federation
  boundaries, authorization based on attributes, and the identity and
  resource boundaries of zero trust. OpenRAE uses their shared concepts. It
  does not use their full protocol objects.
- **Primary access-control literature:** These sources support the separation
  of subject, attribute, policy, relationship, and authority boundary:
  Lampson's [access matrix](https://doi.org/10.1145/775265.775268), Saltzer
  and Schroeder's [protection principles](https://doi.org/10.1109/PROC.1975.9939),
  Ferraiolo/Kuhn [RBAC](https://www.nist.gov/publications/role-based-access-controls),
  Sandhu et al.'s [RBAC96 model](https://doi.org/10.1109/2.485845), and NIST
  ABAC. That is why OpenRAE models policies as first-class records. It also
  models edges of membership, trust, and federation as first-class records.
  It does not keep them only as prose or as untyped relationship properties.
- **Downstream/evidence precedents:** BloodHound and OpenGraph show that
  graphs of node and edge identity are useful for the analysis of attack
  paths. OCSF, UCO, and CASE are influences on evidence and concept authority.
  OpenRAE does not make any of them the canonical schema for the runtime
  inventory. BloodHound graphs are downstream analysis overlays. OCSF is
  oriented to telemetry and events. UCO and CASE are vocabularies of concepts
  and evidence. They are wider than the SDL authoring surface.

The status of each reference is explicit. The identity and access-control
authorities above are primary standards, government reports, or
peer-reviewed literature on access control. The sources on cyber ranges and
V&V are nearby methodological support:

- Russo/Costa/Armando, Swiler, Oberkampf/Roy, and Sargent are proceedings,
  technical reports, or books that you can cite.
- Garg et al. is a current survey preprint. This page does not use it as
  settled normative authority.

The working Zotero library tracks these identity-authority references under
`raes-sdl-identity-authority`. It tracks the nearby V&V subset under
`adjacent-vv-lineage`. That library is private. Thus the repository also has a
snapshot of the Garg et al. preprint citation under
[`docs/research/primary/`](../../research/primary/literature/cyber-range-scenario-survey.md).
You can verify the reference from the repository alone.

The design keeps stable identifiers of providers as data on purpose. They are
not OpenRAE reference identity. Examples are AD SIDs and objectGUIDs, LDAP DNs
and entryUUIDs, SCIM `id` and `externalId`, SAML NameIDs, and OIDC `iss` plus
`sub` values. Specific fields or bounded attributes keep them when
translation or evidence needs them.

But the portable OpenRAE references are
stable `*_id` symbols. The scenario and the authority scope them. In one
authority, those IDs share one local namespace. Thus service, subject,
policy, relationship, and authority records cannot use the same ID.

This agrees with the posture of verification and validation in the
cyber-range literature. The sources are these:

- Russo, Costa, and Armando's
  [Scenario Design and Validation for Next Generation Cyber Ranges](https://doi.org/10.1109/NCA.2018.8548324)
  (IEEE NCA 2018).
- Garg, Boualouache, Imeri, and Roth's
  [A Survey of Cyber Range Training Exercise Scenario Description, Generation, and Execution](https://doi.org/10.36227/techrxiv.175942879.94813577/v1)
  (TechRxiv preprint, 2025). It has a snapshot in the repository at
  [docs/research/primary](../../research/primary/literature/cyber-range-scenario-survey.md).
- Swiler, and Oberkampf/Roy/Sargent, on
  [cyber-emulation V&V](https://doi.org/10.2172/1897016),
  [scientific-computing V&V](https://doi.org/10.1017/CBO9780511760396), and
  [simulation-model V&V](https://doi.org/10.1109/WSC.2010.5679166).

Their shared posture is this. A model must state what it can keep and
compare. It must not hide backend or vendor assumptions in an ambiguous
field.

## Enterprise identity and deployment-tenancy authoring

The authored enterprise extension in
[ADR-087](../../decisions/adrs/adr-087-enterprise-identity-and-deployment-tenancy-authoring.md)
builds on the identity-authority boundary above. It does not promote observed
directory inventory into scenario authority. It also does not promote the
deployment configuration of a provider.

- **Forest and trust lineage:** Microsoft's
  [Active Directory logical model](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/plan/understanding-the-active-directory-logical-model)
  separates a forest from its member domains. It keeps that logical model
  independent of the count of controllers and of the network topology. Its
  [forest-root guidance](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/plan/selecting-the-forest-root-domain)
  also makes the root an explicit, durable member of the forest. These are
  the product precedents for explicit forest membership, root identity, and
  typed trust edges. OpenRAE does not copy these AD DS items: schemas,
  automatic trust in a forest, administrative groups, sites, and replication
  behavior.
- **Federation lineage:** OpenID Connect, SAML, SCIM, and NIST SP 800-63C-4
  are already cited for identity-authority semantics. They are the reason to
  separate a directory authority from the facade that shows a federation
  protocol. OpenRAE keeps the portable direction, the mapping intent, and the
  ownership of claims. It leaves these items to deployment and evidence
  surfaces: clients, credentials, the mapper documents of providers, and the
  realized state of issuers.
- **Placement lineage:** The
  [`HostedOn` relationship](https://docs.oasis-open.org/tosca/TOSCA-Simple-Profile-YAML/v1.1/TOSCA-Simple-Profile-YAML-v1.1.html)
  of TOSCA is the closest topology precedent. It keeps a logical node and
  expresses its placement on a different host. OpenRAE makes that idea
  narrower: an explicit carrier relation and intent for the kernel boundary.
  It does not take TOSCA lifecycle operations. It does not imply that
  containers share namespaces.
- **Multi-tenancy lineage:** The Kubernetes
  [multi-tenancy guidance](https://kubernetes.io/docs/concepts/security/multi-tenancy/)
  separates tenant identity, the isolation of the control plane and the data plane, and default-deny network policy. It also separates node isolation, workload identity, the boundaries of persistent storage, and services that are shared on purpose. OpenRAE uses those differences to keep these items
  separate: cell membership, the posture across tenants, authentication, the
  ownership of mutable state, and the ownership of resets. A deployment cell
  is not a Kubernetes namespace, a cluster, a cloud project, a subnet, or a
  quota boundary. It is also not proof that isolation occurred.

The resulting vocabularies are OpenRAE-native authoring contracts. These are
the vocabularies for forests, facades, tenants, cells, endpoint personas, and
shared services. The cited systems are intellectual and implementation
precedents. They are not schema authorities or compatibility targets.
Provider adapters still own allocation and materialization. Disclosures of
the realized form and evidence still own the claims that these properties
really occurred: the declared identity, placement, isolation,
authentication, state, and reset.

## DNS service runtime semantics

The `runtime.dns_services` surface is the response of issue #426 to a gap. The
gap was in the runtime inventory of authoritative and recursive DNS. The
surface is not a copy of one DNS server configuration language, provider API,
or DNS telemetry format.

OpenRAE uses earlier work in four ways:

- **Scenario-language precedents:** Open Cyber Range SDL, CyRIS, KYPO, VSDL,
  and CRACK model scenario topology and deployable services and features. They
  also model validation and deployment concerns. But they do not show a
  portable first-class inventory of DNS zones, RRsets, resolver policy, or
  DNSSEC posture that OpenRAE could use. Thus OpenRAE adds a typed runtime
  surface scoped to the node. It does not encode the state in
  `Node.services`, `runtime.applications`, `runtime.network`, or raw content
  files.
- **Primary DNS standards:** The standards give these concepts:
  - DNS concepts and the wire semantics of records:
    [RFC 1035](https://www.rfc-editor.org/rfc/rfc1035).
  - The grouping of RRsets: [RFC 2181](https://www.rfc-editor.org/rfc/rfc2181).
  - The posture of zone transfers and incremental transfers:
    [RFC 5936](https://www.rfc-editor.org/rfc/rfc5936) and
    [RFC 1995](https://www.rfc-editor.org/rfc/rfc1995).
  - The DNSSEC posture: [RFC 4033](https://www.rfc-editor.org/rfc/rfc4033),
    [RFC 4034](https://www.rfc-editor.org/rfc/rfc4034), and
    [RFC 4035](https://www.rfc-editor.org/rfc/rfc4035).
  - SRV RDATA: [RFC 2782](https://www.rfc-editor.org/rfc/rfc2782).
  - The posture of dynamic updates:
    [RFC 2136](https://www.rfc-editor.org/rfc/rfc2136).
  - The limits of extension types: the
    [IANA DNS Parameters](https://www.iana.org/assignments/dns-parameters/dns-parameters.xhtml)
    registry.

  OpenRAE uses the shared protocol concepts. It does not import raw zone-file
  syntax.
- **Server and configuration precedents:** BIND, NSD, Knot DNS, PowerDNS,
  CoreDNS, Terraform DNS providers, DNSControl, octoDNS, Kubernetes DNS, and
  Consul DNS show the implementation facts that repeat. OpenRAE must keep
  them: authoritative zones, RRsets, forwarders, recursion controls, transfer
  policy, dynamic updates, the posture of DNSSEC validation and signing, and
  evidence sources. These references are implementation lineage. They are not
  schema authority.
- **Evidence and downstream consumers:** These items stay evidence or concerns
  of downstream translation: OCSF and ECS DNS fields, Zeek DNS logs, STIX
  domain-name objects, passive DNS, provider APIs, AXFR and IXFR captures, and
  backend inspect payloads. OpenRAE records a bounded runtime inventory and
  evidence references. It does not make query telemetry or raw server
  configuration the SDL model.

The model keeps observed DNS names as data. It does not change their case.
The portable OpenRAE references are stable `dns_service_id`, `zone_id`, and
`rrset_id` symbols.

This follows the validation posture that the SDL uses
elsewhere. The model states which protocol facts it can keep. It leaves
syntax specific to a server as evidence. It does not hide that syntax in
untyped fields.

## Security-monitoring manager runtime semantics

The `runtime.security_monitoring_managers` surface is the response of issue
#428 to a gap. The gap was in the inventory of SIEM and security-monitoring
managers. The surface is not a copy of Wazuh, Splunk, Elastic Security,
Security Onion, Microsoft Sentinel, or one event schema. It is a portable
runtime inventory, scoped to the node, for the manager facts that the nearby
OpenRAE surfaces cannot own.

OpenRAE uses earlier work in four ways:

- **Scenario-language precedents:** Open Cyber Range SDL, CyRIS, KYPO, VSDL,
  and CRACK model topology, deployable services and features, tasks,
  validation, and deployment concerns. None of them shows a portable
  first-class inventory of security-monitoring managers. Thus OpenRAE adds a
  typed `Node.runtime` surface. It does not encode the state of the manager in
  `Node.services`, `runtime.processes`, `runtime.service_manager_units`,
  `runtime.filesystem_inventory`, or raw content files.
- **Literature on log management and security monitoring:** NIST SP 800-92
  frames the management of computer security logs as infrastructure and
  processes. These cover collection, analysis, storage, maintenance, and
  operational use. OpenRAE uses that split between infrastructure and process.
  It records the manager identity, listeners, modules, agents, groups, content
  corpora, settings, and evidence references. It does not make log telemetry
  itself the SDL runtime inventory.
- **Implementation precedents:** Wazuh shows the manager concepts that repeat.
  OpenRAE must keep them:
  - A central manager or server.
  - Services for agent connection and enrollment.
  - An analysis engine and a manager API.
  - Agent groups and shared configuration.
  - Rules, decoders, queues, integrations, and manager components.

  These are implementation lineage and evidence sources. They are not schema
  authority.
- **Event and detection-content precedents:** OCSF is the lineage of an event
  schema that does not depend on a vendor. Sigma is the lineage of portable
  detection rules. They justify a posture for content and telemetry
  vocabulary that does not depend on a product. OpenRAE records a bounded
  parsed manifest of the loaded detection definitions. But it does not import
  these items into the SDL as first-class runtime records: OCSF events, raw
  Sigma rule bodies, Wazuh XML, SIEM queries, or alert records.

The portable OpenRAE references are stable symbols:
`security_monitoring_manager_id`, `listener_id`, `component_id`, `agent_id`,
`group_id`, `content_id`, `definition_id`, and `setting_id`. When necessary, the model keeps manager identifiers, daemon names, file names, and ruleset IDs as observed data or evidence. It keeps rule IDs, decoder names, agent labels, and API IDs the same way.

But they are not automatically OpenRAE reference
identity. Manager settings can be scenario values. Examples are passwords,
enrollment secrets, API tokens, shared keys, keytabs, and private keys.
Explicit `redacted` and `operator_secret` classifications omit raw values when
the author marks a value as held back.

The resulting model follows the same V&V posture as the DNS, mail, database,
file-service, and identity-authority surfaces. It states which manager
concepts are stable enough to compare, target, and validate. It keeps configuration specific to a vendor and telemetry as evidence or concerns of downstream translation. It keeps the execution of rule engines and raw rule syntax the same way.

## Generic runtime service listener semantics

The `runtime.service_listeners` surface is the response of issue #431 to a
gap. The gap was in the inventory of the MISP container of APTL. The surface
does not replace these items: authored services, port bindings that the host
publishes, runtime inventories for specific protocols, or scanner output. It
is the bounded place, scoped to the node, for generic known listener facts.
These facts are the bind endpoint, the port, the transport, the address
family, the listener scope, the owner, readiness evidence, and provenance.

These facts do not have to come as a complete endpoint tuple. OpenRAE keeps
omission, explicit empty values, open vocabulary values, and private exact
values. It does not change them into wildcard binds or inferred
observations. An operation that needs a usable endpoint owns the later check
of completeness.

OpenRAE uses earlier work in four ways:

- **Scenario-language precedents:** Open Cyber Range SDL, CyRIS, KYPO, VSDL,
  and CRACK model topology, deployable services and features, tasks,
  validation, and deployment concerns. They do not show a portable
  first-class inventory of observed listeners with the semantics of bind
  addresses and interfaces. Thus OpenRAE adds a typed `Node.runtime` surface.
  It does not hide the bind state in `Node.services`,
  `runtime.network.published_ports`, `runtime.applications`, or free-text
  descriptions.
- **Precedents for host and process inventory:** The
  [`listening_ports`](https://fleetdm.com/tables/listening_ports) table of
  osquery keeps the address, the port, the protocol, and the owning PID as
  separate facts. The systemd socket units such as
  [`ListenStream=` and `ListenDatagram=`](https://www.freedesktop.org/software/systemd/man/latest/systemd.socket.html)
  show the operational split between a socket endpoint and the service that
  it can start. OpenRAE uses that separation through `service`,
  `process_ref`, and the listener endpoint fields. It does not import the
  syntax of systemd units.
- **Container and orchestrator precedents:** Docker
  [port publishing](https://docs.docker.com/get-started/docker-concepts/running-containers/publishing-ports/)
  separates a listener on the container side from a published binding on the
  host side. Kubernetes separates container ports, Services,
  [EndpointSlices](https://kubernetes.io/docs/concepts/services-networking/endpoint-slices/),
  and the readiness, liveness, and startup
  [probes](https://kubernetes.io/docs/concepts/configuration/liveness-readiness-startup-probes/).
  OpenRAE keeps listener state in the node, host publication, and readiness
  evidence as runtime facts that are near each other but different.
- **Evidence and telemetry precedents:** Nmap
  [XML output](https://nmap.org/book/output-formats-xml-output.html) can
  report the port state and service hints that it observes from a remote
  point. But it cannot by itself prove a local bind address or the owning
  process. The OpenTelemetry server [address and port attributes](https://opentelemetry.io/docs/specs/semconv/attributes-registry/server/) are a useful check of endpoint terminology that does not depend on a product. The OCSF [network endpoint](https://schema.ocsf.io/) vocabulary is also such a check. They
  stay lineage for evidence and downstream translation. They are not SDL
  schema authority.

The portable OpenRAE references are stable listener IDs under
`nodes.<node>.runtime.service_listeners.<listener_id>`. Native process names, PIDs, and the table names of scanners stay observed data or evidence. The unit names of service managers and probe strings stay the same. The exception is when the author explicitly uses them in bounded reference fields. A wildcard bind
address in the namespace of a container or node is not automatically public
on the host. Host exposure stays in `runtime.network.published_ports`.

## Network detection engine runtime semantics

The `runtime.network_detection_engines` surface is the response of issue #430
to a gap. The gap was in the inventory of IDS and NDR engines. It is not a
copy of Suricata. It does not interpret rule languages or alert telemetry. It
records portable facts, scoped to the node, about a detection engine that
nearby surfaces cannot own:

- The enabled families of app-layer parsers.
- The inventories of loaded rule sources.
- Variables for network zones and address sets.
- Bounded output streams.
- Reload and control channels.
- Evidence references.

OpenRAE uses earlier work in four ways:

- **Scenario-language precedents:** Open Cyber Range SDL, CyRIS, KYPO, VSDL,
  and CRACK model topology, deployable services and features, tasks,
  validation, and deployment concerns. None of them shows a portable
  first-class inventory of detection engines. Thus OpenRAE adds a typed
  `Node.runtime` surface. It does not encode the engine state in
  `Node.services`, `runtime.network_sensors`, `runtime.filesystem_inventory`,
  `runtime.software_components`, or prose relationships.
- **IDS and NDR tools:** Suricata, Snort, Zeek, Security Onion, and NDR
  products show the engine facts that repeat. OpenRAE must keep them: parser
  coverage, sources of rules or IOCs, address sets, output streams, reload
  controls, and evidence references. These references are implementation
  lineage. They are not schema authority.
- **Precedents for telemetry and rule content:** OCSF, ECS, STIX, Sigma, YARA,
  and vendor rule formats inform the boundaries of the vocabulary. OpenRAE
  does not replace those schemas. It does not put their events, rules,
  packets, or IOC payloads inline.
- **Evidence discipline:** These items stay evidence artifacts or inputs for
  downstream translation: raw rules, alerts, packet captures, IOC exports,
  configuration files, and backend inspect payloads. The SDL stores a bounded
  inventory and references.

## Application-internal authorization semantics

The `runtime.app_authorizations` surface is the SCN-010 response to the
expressivity gap that occurs most in the corpus. This gap is RBAC inside
applications. It occurs again in search clusters, key-value stores,
dashboards, threat-intel platforms, and case-management systems. The surface
is not a directory with a wire protocol on purpose.

That stays in `runtime.identity_authorities`. It is also not a surface for the GRANTs of
database engines. That stays in `runtime.database_services`. Its defining
addition is the permission grant scoped to a resource: role → actions →
resource pattern. Neither nearby surface can own it.

OpenRAE uses earlier work in four ways:

- **Scenario-language precedents:** Open Cyber Range SDL, CyRIS, KYPO, VSDL,
  and CRACK model topology, deployable services and features, and validation
  and deployment concerns. None of them shows a portable first-class store of
  RBAC inside applications. Thus OpenRAE adds a typed seam scoped to the node.
  It does not overload `runtime.identity_authorities`,
  `runtime.database_services`, or `runtime.applications`.
- **Primary RBAC and ABAC standards:** These sources supply the spine of the
  model:
  - Ferraiolo and Kuhn's
    [Role-Based Access Controls](https://www.nist.gov/publications/role-based-access-controls).
  - Sandhu et al.'s [RBAC96 model](https://doi.org/10.1109/2.485845).
  - [ANSI INCITS 359](https://webstore.ansi.org/standards/incits/ansiincits3592004),
    the RBAC standard.
  - NIST [SP 800-162](https://csrc.nist.gov/publications/detail/sp/800-162/final)
    ABAC.

  The spine is principals, roles, the assignment of permissions to roles,
  the assignment of users to roles, and resource scoping. The
  `permission_grant` scoped to a resource has two anchors. These are the
  permission assignment of RBAC96 and ANSI INCITS 359, and the resource
  scoping of SP 800-162. The tier is storage RBAC or presentation RBAC. It
  comes from the spine that refers to the authorization. The model does not
  declare it.
- **Precedents of product RBAC:** These products show the facts that repeat:
  OpenSearch Security, Elasticsearch security, Cassandra `system_auth`, Redis
  ACLs, the roles of Kibana and OpenSearch Dashboards, the role catalogs of
  MISP, TheHive, and Cortex, and Shuffle RBAC. OpenRAE must keep these facts:
  principals with reserved and hidden flags, named roles, grants scoped to
  resources, role mappings, and tenants. These are implementation lineage.
  They are not schema authority.
- **Credential discipline:** The model never stores raw bcrypt hashes, API
  keys, or passwords. A principal records only a
  `credential_classification`: `none`, `redacted`, or `operator_secret`. The
  model has no field that can hold a raw secret.

## Scheduled-job cadence semantics

The `runtime.scheduled_jobs` surface is the SCN-010 response to a gap. The gap
was for recurring work scoped to the node (gap IDs MISP-DSS-02 and TIP-004).
`runtime.service_manager_units` cannot express this work. A cadence loop of an
ENTRYPOINT in a bare container has no systemd unit.

The surface has only cadence and run state, on purpose. Inputs, outputs, and trigger targets
belong to the forwarding agent that refers to the job. A task that an event
triggers is a trigger relationship. It is not a recurrence.

OpenRAE uses earlier work in four ways:

- **Scenario-language precedents:** Open Cyber Range SDL, CyRIS, KYPO, VSDL,
  and CRACK model topology, deployable services and features, and validation
  and deployment concerns. None of them shows a portable first-class cadence
  for scheduled jobs that does not depend on a product. Thus OpenRAE adds a
  typed seam scoped to the node. It does not overload
  `runtime.service_manager_units`, which is scoped to systemd. It also does
  not overload the forwarding agent.
- **Primary recurrence standards:** POSIX.1-2017
  [crontab](https://pubs.opengroup.org/onlinepubs/9699919799/utilities/crontab.html)
  and RFC 5545 [iCalendar RRULE](https://www.rfc-editor.org/rfc/rfc5545)
  supply the recurrence vocabulary that does not depend on a product. The
  closed `schedule.kind` (`interval`, `cron`, or `calendar`) is an
  abstraction of it.
- **Scheduler precedents:** systemd
  [`systemd.timer`](https://www.freedesktop.org/software/systemd/man/systemd.timer.html)
  and Kubernetes
  [CronJob](https://kubernetes.io/docs/concepts/workloads/controllers/cron-jobs/)
  show scheduler facts that repeat. OpenRAE must keep them as cadence and run
  state. These are implementation lineage. They are not schema authority.
- **Observability of run state:** NIST
  [SP 800-92](https://csrc.nist.gov/publications/detail/sp/800-92/final)
  (log management) and
  [SP 800-137](https://csrc.nist.gov/publications/detail/sp/800-137/final)
  (continuous monitoring) frame the observed `run_state` as monitoring
  evidence. The `run_state` is `last_run`, `next_run`, and `last_result`. It
  is not control intent.

## Non-relational datastore semantics

The `runtime.datastore_services` surface is the SCN-010 (DSL-132) response to
a gap. The gap was for the logical state of *non-relational* datastores that
participants can observe. Examples are the search cluster, the wide-column
store, and the key-value store. `runtime.database_services` is relational at
its core and cannot give them their shape. The defining addition is a typed
inventory of logical state. It has optional geometry, replication,
persistence, and bounded mapping manifests.

Issue #1207 removed the historical completeness guard
`require_profile_for_data_model`. The deployment that caused the surface does
not make those details necessary in each valid description. Supplied
structural contradictions and references stay checked.

Selected operations have their own admission requirements. The model captures search-index
mappings and templates as bounded manifests. These have counts, summaries,
digests, references, and evidence pointers. They are not raw backend JSON
bodies.

OpenRAE uses earlier work in four ways:

- **Scenario-language precedents:** Open Cyber Range SDL, CyRIS, KYPO, VSDL,
  and CRACK model topology, deployable services and features, and validation
  and deployment concerns. None of them shows a portable first-class logical
  state of non-relational datastores. Thus OpenRAE adds a typed seam scoped to
  the node. It does not overload `runtime.database_services` (relational at
  its core), `Node.services` (transport), or `runtime.software_components`
  (component identity).
- **Primary standards for data models and consensus:**
  - Codd's relational model
    ([CACM 13(6)](https://doi.org/10.1145/362384.362685)) and
    [ISO/IEC 9075](https://www.iso.org/standard/76583.html) (SQL) set the
    limit of what stays relational.
  - Zobel and Moffat's
    [inverted-index survey](https://doi.org/10.1145/1132956.1132959) is the
    anchor for the shard and replica geometry of search indices.
  - Ongaro and Ousterhout's [Raft](https://raft.github.io/raft.pdf) and Gilbert
    and Lynch's [CAP proof](https://doi.org/10.1145/564585.564601) are the
    anchors for the posture of clusters and replication.
- **Engine precedents:** These sources show facts that repeat:
  Lakshman and Malik's
  [Cassandra](https://doi.org/10.1145/1773912.1773922), DeCandia et al.'s
  [Dynamo](https://doi.org/10.1145/1323293.1294281), Chang et al.'s
  [Bigtable](https://research.google/pubs/pub27898/), and Redis
  [RESP3](https://github.com/redis/redis-specifications/blob/master/protocol/RESP3.md)
  / [ACL](https://redis.io/docs/management/security/acl/) /
  [persistence](https://redis.io/docs/management/persistence/). OpenRAE must
  keep these facts: keyspaces with a replication strategy and factor, the
  shard and replica geometry of search, and the persistence of RDB, AOF, and
  eviction. These are implementation lineage. They are not schema authority.
- **Discipline for hardening and transport:** These sources frame the posture
  of transport security and the explicit redaction classifications:
  - NIST [SP 800-92](https://csrc.nist.gov/publications/detail/sp/800-92/final),
    [SP 800-53](https://csrc.nist.gov/publications/detail/sp/800-53/rev-5/final),
    and [SP 800-209](https://csrc.nist.gov/publications/detail/sp/800-209/final)
    (storage security).
  - [RFC 8446](https://www.rfc-editor.org/rfc/rfc8446) (TLS 1.3) and
    [RFC 5280](https://www.rfc-editor.org/rfc/rfc5280) (PKIX).

  Raw key material and credentials can be facts of the scenario realization
  when they belong to the synthetic range. Operator secrets outside the
  scenario stay outside the SDL inventory.

The extension scoped to the node is SCN-010 DSL-141,
[ADR-058](../../decisions/adrs/adr-058-datastore-node-engine-provenance-and-endpoints.md).
It closes the parity gap of `wazuh.indexer` (Brad-Edwards/aptl#341) that
ADR-048 left at the node level. It adds these items:

- Typed engine provenance: the version, the build hash, and the build type.
- The memory posture of the JVM or process: the initial and maximum heap
  bytes, and `mlockall`.
- An inventory of engine plugins for each node, with the version of each
  plugin.
- An inventory of client and peer endpoints that does not depend on a
  product.

The Elasticsearch and OpenSearch
[Nodes Info API](https://www.elastic.co/guide/en/elasticsearch/reference/current/cluster-nodes-info.html)
reports each of these items for each node. The split between client and peer
listeners is structural across the class of search clusters. Examples are
http and transport in OpenSearch, native and internode in Cassandra, and
client and cluster bus in Redis. That is why OpenRAE types a `role` taxonomy
that does not depend on an engine. It does not use address fields with the
names of engines.

## Security-platform application semantics

The `runtime.platform_applications` surface is the SCN-010 (DSL-133) response
to a gap. The gap was for the declared logical state of platform
applications that participants can see. Issue #956 corrected the original
model of product categories. That model had an open `platform_kind` and a
required content profile with the shape of a product.

It could not show applications with more than one role. It also could not prove the
completeness of a configuration. The current authority is a composable
`capabilities` collection that does not depend on a provider.
`platform_kind` and `content_objects` stay deprecated compatible input.
Neither implies the other.

OpenRAE uses earlier work in four ways:

- **Internal and scenario-language precedents:** ADR-032 is the closest
  internal precedent. In it, an Active Directory scenario produced an
  identity-authority core that does not depend on a provider. Vendor
  identifiers stayed data. Open Cyber Range SDL, CyRIS, KYPO, VSDL, and CRACK
  model topology, deployable services and features, and validation and
  deployment concerns. But they do not define a portable inventory of
  application capabilities. TOSCA and CAMP separate capabilities,
  requirements, artifacts, and configuration. OpenRAE applies that separation
  at its current boundary of the node runtime. It does not claim format
  compatibility. It does not overload `runtime.applications` (HTTP routes)
  or `runtime.software_components` (component identity).
- **Boundaries of content and intelligence sharing:** These sources apply:
  - RDF 1.1 ([concepts](https://www.w3.org/TR/rdf11-concepts/)) and Angles
    and Gutierrez's
    [graph-database survey](https://doi.org/10.1145/1322432.1322433) frame
    typed references instead of raw bodies.
  - [STIX 2.1](https://docs.oasis-open.org/cti/stix/v2.1/stix-v2.1.html) /
    [TAXII 2.1](https://docs.oasis-open.org/cti/taxii/v2.1/taxii-v2.1.html),
    the [MISP data model](https://www.misp-project.org/datamodels/), FIRST
    [TLP 2.0](https://www.first.org/tlp/), MITRE
    [ATT&CK](https://attack.mitre.org/), NIST
    [SP 800-150](https://csrc.nist.gov/publications/detail/sp/800-150/final),
    and [ISO/IEC 27010](https://www.iso.org/standard/68427.html) are sources. They separate the concerns of intelligence content, exchange, marking, and sharing.
  - NIST
    [SP 800-61r2](https://csrc.nist.gov/publications/detail/sp/800-61/rev-2/final)
    / [r3](https://csrc.nist.gov/pubs/sp/800/61/r3/final) frames incident
    handling.

  These sources are the reason for separate functional roles. None of them
  defines a required OpenRAE product profile. Per ADR-088, initial authored
  content and the portable state of search-index field schemas stay under
  the top-level `content` and the closed `service_materialization` profiles.
  Native field types and mapping bodies do not cross that boundary.
- **Precedents for automation and presentation:** OASIS
  [CACAO v2.0](https://docs.oasis-open.org/cacao/security-playbooks/v2.0/security-playbooks-v2.0.html)
  and [OpenC2](https://docs.oasis-open.org/openc2/oc2ls/v1.0/oc2ls-v1.0.html)
  separate playbooks, commands, agents, and targets. Thus OpenRAE records
  the capability roles `workflow_automation` and `analysis_execution`. It
  does not import the semantics of playbook or action execution. NIST
  [SP 800-92](https://csrc.nist.gov/publications/detail/sp/800-92/final) and
  [ISO/IEC/IEEE 42010](https://www.iso.org/standard/74393.html) frame the
  context of presentation and monitoring. These are design precedents. They
  are not schema authority.
- **Discipline for transport and federation:**
  [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110) (HTTP semantics),
  [RFC 7239](https://www.rfc-editor.org/rfc/rfc7239) (forwarded), and
  [RFC 6749](https://www.rfc-editor.org/rfc/rfc6749) (OAuth 2.0) set the
  limits of the posture of connectors, bindings, and authorization. A
  sharing or distribution policy does not become an application capability.
  Raw bodies, credentials, and key material stay outside the surface.

The six initial capability kinds are OpenRAE-native semantic categories:
`threat_intelligence_management`, `intelligence_exchange`, `case_management`,
`analysis_execution`, `workflow_automation`, and `analytics_presentation`.
Products such as MISP, OpenCTI, TheHive, Cortex, Shuffle, and Kibana are only
examples and evidence. The lineage is a source of ideas. It is not a claim of
derivation or compatibility. The normative authority stays the OpenRAE
contract and ADR-049.

## Forwarding and intel-sync agent semantics

The `runtime.forwarding_agents` surface is the SCN-010 (DSL-136) response to
a gap. The gap was for the shipping state on the agent side that participants
can observe. This is the spine of source, transform, ship target, and buffer
of a log-forwarding sidecar and of the intel-sync co-process. Two surfaces
provably cannot give it its shape. These are the *manager* of SIEM and
security monitoring (`runtime.security_monitoring_managers`) and the
detection-engine *consumer* (`runtime.network_detection_engines`).

The defining addition is a typed inventory of sources, transforms, and targets.
Issue #1207 removed the historical guard `require_profile_for_agent_kind`.
`agent_kind` does not require a specific deployment recipe. Composed or
partial pipelines are valid. Supplied references and protection rules stay
binding.

OpenRAE uses earlier work in four ways:

- **Scenario-language precedents:** Open Cyber Range SDL, CyRIS, KYPO, VSDL,
  and CRACK model topology, deployable services and features, and validation
  and deployment concerns. None of them shows a portable first-class
  inventory of the shipping of forwarding agents. Thus OpenRAE adds typed
  seams scoped to the node and to the scenario. It does not overload the
  manager surface, the detection-engine surface, or `runtime.scheduled_jobs`
  (cadence only).
- **Primary log-transport standards:** The syslog family sets the limits of
  the protocol and endpoint posture of ship targets:
  [RFC 5424](https://www.rfc-editor.org/rfc/rfc5424) (syslog protocol),
  [RFC 5425](https://www.rfc-editor.org/rfc/rfc5425) (TLS transport),
  [RFC 6587](https://www.rfc-editor.org/rfc/rfc6587) (TCP framing), and
  [RFC 3164](https://www.rfc-editor.org/rfc/rfc3164) (BSD syslog). NIST
  [SP 800-92](https://csrc.nist.gov/publications/detail/sp/800-92/final) is
  the anchor for the pipeline shape of source → collector → aggregator. NIST
  [SP 800-137](https://csrc.nist.gov/publications/detail/sp/800-137/final)
  (ISCM) frames collection for continuous monitoring as a defining concern.
- **Precedents from intel to content:**
  [STIX 2.1](https://docs.oasis-open.org/cti/stix/v2.1/stix-v2.1.html) /
  [TAXII 2.1](https://docs.oasis-open.org/cti/taxii/v2.1/taxii-v2.1.html),
  NIST
  [SP 800-150](https://csrc.nist.gov/publications/detail/sp/800-150/final),
  Bianco's
  [Pyramid of Pain](https://detect-respond.blogspot.com/2013/03/the-pyramid-of-pain.html),
  and MITRE [ATT&CK](https://attack.mitre.org/) frame the `ioc_to_rule`
  intel-sync transform. They also frame the shape that caused it: an API pull
  that leads to a rule reload. That recipe is one optional configuration. It
  is not the meaning of each `content_sync` application. It is also not proof
  that the synchronization ran.
- **Implementation lineage of forwarders:** Elastic
  [Beats](https://www.elastic.co/beats/) and the
  [OpenTelemetry Collector](https://opentelemetry.io/docs/collector/) show the
  facts of source, transform, ship, and buffer that repeat. OpenRAE keeps
  them: tailed inputs, pipelines, exporters, and back-pressure queues. These
  are implementation lineage. They are not schema authority. Enrollment
  identities have only their closed classification lattice. Forwarding
  settings use explicit redaction classifications. They do not use omission
  that comes from names.

## Container-spawn orchestration-authority semantics

The `runtime.orchestration_authorities` surface is the SCN-010 (DSL-137)
response to a gap. The gap was for the authority to *spawn* containers or
workloads through a control interface, which participants can observe.
Examples are a SOAR orchestrator or an analyzer engine that has `docker.sock`
read-write.

`RuntimeControlInterface` types the docker.sock *shell*. But it
has no field for what the holder can *do*. This surface adds the spawn
contract, which refers to that shell. The spawn contract is the engine, the
scope, the spawn templates, the lifecycle policy, and the realized children.

Issue #1207 removed the historical completeness guard
`require_profile_for_privilege_class`. It also removed the test of the
Docker-socket file name. Partial knowledge of the interface is valid. Selected
privileged operations still require independent authorization and supported
access.

OpenRAE uses earlier work in four ways:

- **Scenario-language precedents:** Open Cyber Range SDL, CyRIS, KYPO, VSDL,
  and CRACK model topology, deployable services and features, and validation
  and deployment concerns. None of them shows a portable first-class
  inventory of authorities that spawn containers. Thus OpenRAE adds a typed
  seam scoped to the node. It refers to the current
  `runtime.local_control_interfaces` shell. It does not copy it.
- **Primary standards for runtimes and orchestration:** The OCI
  [Runtime Spec](https://github.com/opencontainers/runtime-spec) and
  [Image Spec](https://github.com/opencontainers/image-spec) set the limits of
  the posture of engines and spawn templates. The Kubernetes
  [controller pattern](https://kubernetes.io/docs/concepts/architecture/controller/)
  is the anchor for the reconciliation shape of desired-state spawn templates
  and realized children. This surface records that shape as observed state.
- **Precedents for privilege and hardening:** NIST
  [SP 800-190](https://csrc.nist.gov/publications/detail/sp/800-190/final)
  (container security) frames the read-write exposure of `docker.sock` as a privilege escalation equal to host root. The 5.x control family of the [CIS Docker Benchmark](https://www.cisecurity.org/benchmark/docker) frames it the same way. MITRE ATT&CK
  [T1610](https://attack.mitre.org/techniques/T1610/) (Deploy Container) and
  [T1611](https://attack.mitre.org/techniques/T1611/) (Escape to Host) are
  the anchors for the relevance of a declared `host_root_equivalent` posture
  to adversaries. Neither that declaration nor a socket path proves effective
  privilege. Neither authorizes execution.
- **Lineage of engine APIs:** The
  [Docker Engine API](https://docs.docker.com/engine/api/) shows the surface
  of spawn and lifecycle that OpenRAE records as inventory. Examples are the
  creation, start, and stop of containers, and image references. This is
  implementation lineage. It is not schema authority. The surface refers to
  the spawn contract through `control_interface_ref`. It never copies the
  control-interface shell.

## File-sharing and resource-access semantics

The `runtime.file_services` surface is the response of issue #421 to a gap.
The gap occurred during the encoding of the fileshare container of APTL
TechVault. The surface is not a copy of one file-sharing protocol or ACL
vocabulary. The extension to `runtime.filesystem_inventory` for entries that
are expected but absent follows the same posture.

OpenRAE uses earlier work in four ways:

- **Scenario-language precedents:** Open Cyber Range SDL, CyRIS, KYPO, VSDL,
  and CRACK model scenario topology, deployable services and features, and
  validation and deployment concerns. None of them shows a portable
  first-class inventory of share permissions and passdb that OpenRAE could
  use. That is why OpenRAE adds a typed seam scoped to the node. It does not
  encode the state in `Node.services` or `runtime.applications`.
- **Primary standards for protocols and filesystem permissions:** These
  sources supply terminology:
  - Microsoft's
    [MS-SMB2](https://learn.microsoft.com/en-us/openspecs/windows_protocols/ms-smb2/5606ad47-5ee0-437a-817e-70c366052962)
    and the
    [SMB/CIFS overview](https://learn.microsoft.com/en-us/windows/win32/fileio/microsoft-smb-protocol-and-cifs-protocol-overview).
  - The Samba
    [`smb.conf`](https://www.samba.org/samba/docs/current/man-html/smb.conf.5.html)
    and [`pdbedit`](https://www.samba.org/samba/docs/current/man-html/pdbedit.8.html)
    references.
  - The Linux [ACL man page](https://man7.org/linux/man-pages/man5/acl.5.html).
  - The semantics of POSIX.1e ACLs (Grünbacher,
    [POSIX Access Control Lists on Linux](https://www.usenix.org/legacy/event/usenix03/tech/freenix03/full_papers/gruenbacher/gruenbacher.pdf),
    USENIX ATC 2003).
  - Microsoft's
    [Windows ACL documentation](https://learn.microsoft.com/en-us/windows/win32/secauthz/access-control-lists)
    and the
    [security descriptor string format](https://learn.microsoft.com/en-us/windows/win32/secauthz/security-descriptor-string-format).
  - [NFSv4.1 (RFC 8881)](https://www.rfc-editor.org/rfc/rfc8881).

  The terminology covers shares and exports, access modes at share level, the semantics of passdb, and anonymous and guest subjects. It also covers the POSIX and Windows ACL families and NFSv4 ACEs. OpenRAE uses their shared concepts: subject,
  resource, action, effect, and basis. It does not import the ACL algebra of
  one vendor. The access-control literature already cited above justifies
  the split of subject, resource, action, policy, and observation. This is
  Lampson, Saltzer/Schroeder, RBAC96, and NIST ABAC.
- **Models of resource relations:** Pang et al.'s
  [Zanzibar: Google's Consistent, Global Authorization System](https://research.google/pubs/zanzibar-googles-consistent-global-authorization-system/)
  (USENIX ATC 2019) is design input for portable authorization with
  relationship tuples. OpenRAE uses it as a check that bounded records of
  subject, relation, and resource work at scale. OpenRAE does not force it
  into the SDL as a global authorization framework. OpenRAE also does not
  encode share access only as relationship edges.
- **Evidence and downstream consumers:** OCSF, UCO, CASE, STIX, and SBOM
  standards stay influences on evidence, events, and concepts. This page
  discusses them above. The probe results for each share are recorded as
  observations that carry evidence, under the file-service inventory. They
  support authored share policy. They do not silently replace it.

The basis of `RuntimeFilesystemEntry.presence` is the same V&V posture as
the identity-authority surface. An inventory model must keep the difference
between state that is present and observed and state that is expected but
absent. It must not merge both into one field. The V&V sources of
Russo/Costa/Armando, Oberkampf/Roy, and Sargent, cited above, are the
methodological support. What a model can or cannot show must be explicit.
Then downstream checks of completeness and conformance can act on it.

## Mail-service logical state semantics

The `runtime.mail_services` surface is the response of issue #420 to a gap.
The gap occurred during the encoding of the mailserver container of APTL
TechVault. The surface is not a copy of Postfix, Dovecot, Docker Mailserver,
or an RFC object tree. It is a portable runtime inventory, scoped to the
node, for the logical facts of mail services that the nearby OpenRAE surfaces
cannot own.

OpenRAE uses earlier work in four ways:

- **Scenario-language precedents:** Open Cyber Range SDL, CyRIS, KYPO, VSDL,
  and CRACK model topology, deployable services and features, accounts,
  tasks, and validation and deployment concerns. None of them shows a
  portable first-class inventory of the logical state of mail servers. That
  is why OpenRAE adds a typed `Node.runtime` surface. It does not encode SMTP
  or IMAP state in `Node.services`, `runtime.applications`, filesystem
  entries, content, or generic accounts.
- **Protocol and service concepts:** These concepts supply terminology: SMTP transport and delivery, message submission, IMAP access, and the extension points of POP3, LMTP, and Sieve. Others are the TLS and STARTTLS posture, mailboxes, aliases, domains, queues, and MTA and MDA configuration. OpenRAE uses them
  as fields that do not depend on a provider. The fields are for listeners,
  capabilities, authentication mechanisms, mailbox state, routing, queues,
  and settings.
- **Lineage of evidence and redaction:** These items are sources of evidence
  and provenance: the discovery output of the mailserver, the output of the
  `postconf` and `doveconf` commands, compose files, setup scripts, the
  filesystem inventory, and participant probes. They do not become raw
  configuration dumps in the SDL. Settings with secrets must omit values.
  Mailbox records have a classification of credential strength. They do not
  have passwords or hashes.
- **Relationship semantics:** Typed edges in the style of STIX
  ([OASIS STIX 2.1](https://docs.oasis-open.org/cti/stix/v2.1/stix-v2.1.html)
  SRO) stay the top-level relationship surface. `RelationshipMailAccess` adds
  details specific to mail to those edges: the protocol, the
  authentication, the TLS, and the mailbox, domain, and listener. It does
  not promote mail relationships into a new root section.

Three more typed subtypes follow the same discipline (SCN-010 §5.7,
ADR-052):

- `RelationshipForwardingEdge` carries the trust edge between nodes of a
  forwarding or intel-sync agent. Its anchors are the syslog transport of RFC
  5424, 5425, 6587, and 3164, and the source → collector tiers of NIST SP
  800-92. It uses again the `RuntimeSecurityMonitoringListenerRole` lattice
  of the manager side. It does not fork one.
- `RelationshipServiceIntegration` carries an integration from a platform
  consumer to an engine. Its anchors are NIST SP 800-92, and RFC 6749 OAuth
  2.0 for the API-key auth principal.
- `RelationshipProxyUpstream` carries a hop from a reverse-proxy or gateway
  route to the origin. Its anchors are RFC 9110 and RFC 7239, NIST SP 800-44,
  and the origin model of the Kubernetes Ingress and Gateway API.

None of the three promotes its edge into a new root section. The semantic
validator does the resolution of cross-references. It also has the two guards
for agreement across scopes (see validation.md).

The result keeps the same V&V posture as the runtime surfaces for databases
and file services. OpenRAE states which mail concepts are stable enough to
compare. It also states which dynamic details of queues, logs, and
configuration stay evidence or bounded settings.

## Participant semantics

- [OpenAI Gym](https://arxiv.org/abs/1606.01540),
  [Gymnasium](https://arxiv.org/abs/2407.17032),
  [PettingZoo](https://arxiv.org/abs/2009.14471),
  and [OpenSpiel](https://arxiv.org/abs/1908.09453) inform the interface
  vocabulary for agents. This vocabulary has actions, observations, rewards,
  resets, local histories, imperfect information, and interaction between
  more than one agent.
- The literature on POMDPs, Dec-POMDPs, POSGs, and Markov games is the
  theoretical lineage of two OpenRAE rules. First, observations that a
  participant can see are not world truth. Second, you cannot reduce the
  behavior of more than one participant to one central state stream. The
  anchors are these:
  - [Bernstein, Givan, Immerman, and Zilberstein's complexity result](https://doi.org/10.1287/moor.27.4.819.297).
  - [Oliehoek and Amato's Dec-POMDP monograph](https://doi.org/10.1007/978-3-319-28929-8).

  [Mean-field game theory](https://doi.org/10.1007/s11537-007-0657-8) covers
  the regime at the population limit. OpenRAE records it as mean-field nodes.
- These sources are the formal lineage for participant information states,
  view transitions, and claims of perfect recall:
  - Interpreted systems
    ([Fagin, Halpern, Moses, Vardi](https://mitpress.mit.edu/9780262562003/reasoning-about-knowledge/)).
  - [Dynamic epistemic logic](https://doi.org/10.1007/978-1-4020-5839-4).
  - [Kuhn's extensive-form information sets](https://doi.org/10.1515/9781400881970-012).

  [Goguen-Meseguer noninterference](https://doi.org/10.1109/SP.1982.10014)
  and [Sabelfeld-Sands declassification](https://doi.org/10.3233/JCS-2009-0352)
  are the basis for the boundary of hidden truth and the semantics of
  disclosure rules.
- SEM-230 takes that lineage through OpenRAE-native artifacts. It does not
  take source syntax or wire compatibility. The mapping has these parts:
  - The normative participant-policy model is
    `specs/formal/participant-semantics/information-flow-control.md`.
  - The machine-readable relation is `policy-noninterference` in the
    behavioral taxonomy revision `rev8`.
  - The claim surface is `participant-information-flow-policy`.

  The current OpenRAE objects stay the mapped carriers. These are `W`, `V`,
  qualified `H`, and `X`. They also include the participant action and
  admission, visibility transition, ordering, marking, controller,
  authority, evidence, and provenance objects. OpenRAE derives no generic
  participant message or policy payload from either publication.
- The derivation is compositional on purpose. Each source supplies one part:
  - Fagin, Halpern, Moses, and Vardi supply the semantics of local
    information states and indistinguishability for participants.
  - Goguen and Meseguer supply noninterference and purge.
  - Sabelfeld and Sands supply the dimensions of declassification.
  - Milner and van Glabbeek supply the discipline of labelled transitions,
    hidden actions, and the separation of relations.
  - Clarkson and Schneider separate trace properties from hyperproperties.
  - Bohannon et al. supply the precedent of reactive information flow that is
    sensitive to strategies.

  Lamport's happened-before relation, Winskel's event structures, and
  Mazurkiewicz's trace theory enter indirectly. They come through the
  visible-order model of ADR-054, which is already governed. OpenRAE extends
  those sources only with the coordinates that bind current OpenRAE carriers.
  These are participant and audience, the policy decision at an exact cut,
  participant memory, controller and authority, marking, and evidence and
  provenance. OpenRAE does not fork their settled definitions.
- The delivery status is this. The definitions are complete. They are
  catalogued and checked by policy. They have bounded tests over finite
  open-loop and adaptive-strategy cases. The evidence is these items:
  - The SEM-230 formal specification.
  - `contracts/concept-authority/behavioral-relations-v1.json`.
  - `tools/check_behavioral_relation_claims.py`.
  - `implementations/python/tests/test_sem_230_information_flow_control.py`.

  Production enforcement, backend realization, and universal proof are not
  delivered. Equal projected histories and finite leakage cases do not
  establish these properties: universal noninterference, trace equivalence,
  simulation, refinement, bisimulation, epistemic indistinguishability,
  timed security, or probabilistic security.
- Issue #810 and SEM-231 use the literature on predicate opacity through
  OpenRAE-native coordinates for possible points and relation profiles:
  - Bryans et al. supply the kernel of predicates and observations.
  - Schoepe and Sabelfeld supply its one-sided characterization of
    knowledge, a symmetric variant, and the exact boundary of
    noninterference.
  - Lin, and Saboori and Hadjicostis, supply the differences between current,
    historical, and infinite-step scopes.
  - Badouel et al. and Xie et al. show supervisory visibility and
    nondeterministic control.
  - Broberg et al. supply the differences of dynamic release and replay.

  The work of Partovi et al. on active intruders and of Cui et al. on unknown
  supervisors is explicitly in preprints. OpenRAE uses them as design
  criteria. They are not the only authority.
- The exact mapping of issue #810 has these parts:
  - `specs/formal/participant-semantics/participant-predicate-opacity.md`.
  - ADR-099.
  - The `participant-predicate-opacity` relation and the
    `participant-opacity` claim surface in
    `contracts/concept-authority/behavioral-relations-v1.json`.
  - The shared revisioned relation-parameter profile and the binding of the
    assurance axis.
  - The artifacts for literature, current state, requirements, and program
    under `docs/research/participant-opacity/`.
  - The four bounded structural cases in
    `test_sem_231_participant_predicate_opacity.py` and
    `test_issue_810_participant_opacity_design.py`.
- OpenRAE keeps opacity separate from these items: SEM-230 policy
  noninterference, the equality of participant-projected histories,
  epistemic indistinguishability, trace equivalence, and bisimulation. Issue
  #961 delivers the closed baseline profile and a bounded checker. Issue #962
  delivers a separate explicit-state checker. It also delivers a
  model-check result for one exact complete finite fixture model. These items
  are not delivered:
  - A mathematical proof or runtime enforcement.
  - Supervisor synthesis.
  - A backend declaration, backend realization, or bounded backend
    conformance.
  - Probabilistic, timed, or partial-order security.
  - A result for all schedules.

  Issues #963 through #965 own those remaining independent lanes.
- Issue #811 and SEM-232 use two sources on the bounded OpenRAE kernel for
  participant crossings. These are van Glabbeek and Weijland's branching
  bisimulation, and the explicit treatment of divergence by van Glabbeek,
  Luttik, and Trčka. The exact mapping has these parts:
  - ADR-100.
  - `specs/formal/participant-semantics/participant-crossing-bisimulation.md`.
  - `divergence-preserving-branching-bisimulation` and the
    `participant-crossing-bisimulation` claim surface in the behavioral
    taxonomy revision `rev8`.
  - The records of the theorem, the tools, the evidence, and the program
    under `docs/research/participant-bisimulation/`.
- The selected theorem compares two LTSs. The first is a complete finite
  abstract LTS of SEM-230 crossings. The second is an LTS of the formal
  crossing kernel of API-423 and RUN-319, derived independently. The theorem
  hides only these finite classes: validation, cut resolution, effective
  capability, record preparation, and atomic commit. It hides them under a
  closed projection of participant and audience. It keeps explicit
  divergence. Issue #811 defines the target, but it does not run it. Issues
  #971 through #976 deliver these items: the model construction, the mapping
  of the live runtime, counterexamples, finite mCRL2 checks, independent
  reproduction, and scientific documentation gated by the reproduction.
- The delivery status of SEM-232 is this. It is model-checked on a finite
  model and reproduced independently, but only for
  `participant-crossing-dpbb-finite-v1@rev2`:
  - The pinned mCRL2 `202607.0` `dpbranching-bisim` decision relates the
    declared initial states of two carriers. The complete abstract carrier
    has 88 states. The concrete carrier has 178 states.
  - Each mandatory mutation fails the relation.
  - A separate reviewer agent for the implementation accepted a fresh
    qualified reproduction. The work claims no human review and no
    cryptographic authenticity.

  The evidence is
  `specs/formal/participant-semantics/participant-crossing-machine-check.md`,
  `specs/formal/participant-semantics/participant-crossing-reproduction.md`,
  their pinned captures, catalog revision `rev14`, and
  `implementations/python/tests/test_issue_976_crossing_publication.py`.
  Issue #976 also separates the subject identity of each retained record from
  its execution provenance. This follows the provenance split of SLSA. The
  result is not an unbounded proof. It does not cover the profile with more
  than one operation.
- OpenRAE does not derive these items from this design: the equivalence of
  the whole runtime or of backends, policy noninterference, or opacity.
  Runtime realization and backend conformance stay separate axes.
  Noninterference and opacity need their own preservation theorem that
  agrees with the profile.
- Issue #1351 and ADR-110 define the
  [reusable mixed-control amendment](../../../specs/formal/participant-semantics/reusable-mixed-control.md)
  across ACT-617, API-409, RUN-310, and DSL-142. It has a
  [producer/reader migration contract](../../migration/reusable-mixed-control.md)
  and [bounded design evidence](../../research/reusable-mixed-control/cases.md).
  The delivery descriptions for those four requirements below identify the
  current implementation with fixed coordinates. Their schemas and tests do
  not prove support for reusable occurrences. The amendment uses again the
  current differences of workflow, time, and participant control. It adds no
  claim of external derivation.
- ACT-617 applies the control and ordering lineage of SEM-230 and ADR-085,
  which OpenRAE already took, to authored mixed-control behavior. It adds no
  other external derivation. The exact OpenRAE mapping has these parts:
  - `ParticipantBehaviorSpecification.mixed_control` for the revisioned
    policy.
  - Keyed typed controller states. These hold the coordinates of the
    participant and controller, authority, scope, validity, revocation, and
    evidence.
  - Keyed typed control transitions. These are proposal, approval or denial,
    direction, intervention, handoff, override, and cancellation.
  - Nested `ParticipantBehaviorSpecificationRuntime.controller_states` and
    `control_transitions`, for deterministic compiled addresses and
    dependencies.

  `SemanticValidator` owns the checks that fail closed. These are the checks
  of identity, authority, scope, revision, validity, order, proposals,
  revocation, and handoffs. Module composition rewrites external references.
  It keeps the identities of local states and transitions.
- The delivery evidence of ACT-617 is the governed SDL schemas and the
  publication manifest. It also includes the valid and invalid mixed-control
  fixtures and `implementations/python/tests/test_act_617_mixed_control.py`.
  This delivers only the semantics of authored and compiled policy. It does
  not claim these items:
  - Portable contracts for occurrences or wires.
  - Action admission, execution, or observation.
  - Runtime mediation or persistence.
  - Backend enforcement.
  - Distributed or partial ordering.
  - Policy noninterference or universal correctness.

  The implementation uses again the revision-pinned lineage of SEM-230. It
  does not change its normative derivation or compatibility claims. Thus the
  SDL lineage ledger and the source audit stay unchanged.
- DSL-142 composes current lineages. These are the lineages of orchestration
  injects, participant observation, SEM-230 information flow, ACT-617 mixed
  control, shared time, and evidence. It adds no other external derivation.
  The exact OpenRAE mapping is
  `ParticipantBehaviorSpecification.participant_inject_deliveries`. It binds
  these items:
  - One participant.
  - The identities of the original inject and of the event, script, or story
    occurrence.
  - The identities of the source and result items.
  - An observation boundary.
  - A revisioned policy for audience, exposure, visibility, and disclosure.
  - The order basis of orchestration occurrences and shared time.
  - Temporal and evidence bindings.
  - A disposition that fails closed.
  - An optional compatible mixed-control transition.

  Direction and intervention bindings repeat the controller, the scope of
  the target authority, the effective order, the validity interval, and the
  evidence basis. Thus admission can reject disagreement and time or evidence
  coverage that is not compatible. Module composition rewrites external
  references. It keeps the identities of local bindings and control
  transitions. Compilation emits canonical typed addresses. It does not copy
  hidden inject bodies or environment commands into participant metadata.
- The delivery evidence of DSL-142 is the governed SDL schemas and
  publication entries. It also includes the valid and invalid fixtures for
  the delivery of participant injects, and
  `implementations/python/tests/test_dsl_142_participant_inject_delivery.py`.
  This delivers authoring, composition, semantic validation, validation after
  instantiation, deterministic compilation, and schema compatibility. It does
  not claim these items:
  - Runtime delivery.
  - Contracts for wires or receipts.
  - Persistence or backend realization.
  - Proof of observation.
  - Universal security of information flow.

  It only binds carriers that are already governed. It does not change their
  normative derivation or compatibility claims. Thus the SDL lineage ledger
  and the source audit stay unchanged.
- DSL-437 composes the current lineages of participants and time. It does
  not add an ontology of live activity. These precedents stay:
  - CybORG, and the family of Gymnasium, PettingZoo, and OpenSpiel, for
    agents, actions, observations, episodes, and interaction between more
    than one agent.
  - The ROS 2, FMI, HLA, TENA, and OpenSCENARIO sources that ADR-090
    reviewed. These are the precedent for shared clock authority,
    progression, lifecycle, and the coordination of schedulers.

  `ParticipantBehaviorSpecification.autonomous_execution` is OpenRAE-native.
  It binds ordinary declarations of participants, actions, and observations to
  the current declarations of shared time. It also binds them to the
  provenance of the participant implementation.
- The exact authority of DSL-437 is ADR-092 and
  `specs/formal/participant-semantics/autonomous-execution.md`. The
  implementation evidence covers these items:
  - The SDL model, the semantic validator, and the compiler.
  - Exact admission that fails closed.
  - Execution of the shared clock by RuntimeManager.
  - Native binding, and action outcomes for each protocol implementation
    that the scheduler enforces as terminal and bound to coordinates.
  - Exclusive ownership and the identity of the resolved-time policy.
  - Cadence that the runtime drives in real or dilated time, for clocks with
    runtime authority.
  - A transactional reset of clocks and participants that the manifest
    admits.
  - Lifecycle reports.
  - The consistency of clocks, episodes, and schedulers in durable storage,
    the API, and conformance, on save and on load.

  Autonomous policies with external pacing stay rejected. They stay rejected
  until OpenRAE governs a portable transition driver from backend to runtime.
  The focused evidence is in `test_dsl_437_benign_participant_execution.py`,
  `test_dsl_437_evaluation_authority.py`, and
  `test_dsl_437_snapshot_durability_conformance.py`. The ledger records exact
  semantic source boundaries for the concerns of the participant interface
  and of shared time. The method of coordinated reset is an obligation of an
  OpenRAE backend transaction. It is not a claim that the replacement of a
  local snapshot reverses native backend effects.

  OpenRAE does not claim compatibility with CybORG, Gymnasium, PettingZoo,
  OpenSpiel, ROS, FMI, HLA, TENA, or OpenSCENARIO. It does not derive a
  source wire schema. Historical files stay ordinary initial service state.
  Injects stay exercise orchestration. Stochastic participant implementations
  stay governed run apparatus.
- Issue #898 extends the same DSL-437 lineage across a remote boundary of
  backend control. It keeps authored behavior, participant episodes, the continuation of the scheduler, and the lifecycle of the execution service separate. It also keeps shared time, the native action outcome, and the status of control-plane operations separate. These are only operational design
  precedents: FMI Scheduled Execution, gRPC health checks, Google long-running
  operations, Kubernetes conditions bound to generations, and TOSCA lifecycle
  interfaces. OpenRAE keeps its own contracts. It requires these items:
  - Exact bindings from actions to targets.
  - Lifecycle and readback that check generations.
  - Bounded evidence of RUN-308 concurrency.
  - The current operation receipts and status values.
  - The current time state and provenance.

  It claims no compatibility of wires, APIs, lifecycle tokens, or behavior
  with those sources.
- Issues #811 and #812 define extensions for proof-bearing bisimulation and
  adversarial threat models. Issue #813 and ADR-102 now define the extension
  for mixed composition across backends. It supports two forms of
  realization: alternative simulation or emulation, and simultaneous mixed
  realization. It also supports linked changes between trials, and finite
  changes in a run that are admitted before. #1013 publishes the
  `sem-234/rev1` definition of SEM-234 and bounded finite witnesses. ASR-537
  stays DRAFT. #1014 through #1019 own the work on contracts, trials, the
  runtime, backends, the demonstration, and claims. Revision 1 keeps one
  acting controller. It rejects claims of leases, of simultaneous scoped
  owners, and of joint or fused control.

  Issue #810 defines only the architecture of opacity and supervisor
  visibility. #961 delivers its bounded checker. #962 delivers its exact
  finite-model checker. #963 through #965 own the lanes for the proof, the
  runtime, and the backend. SEM-230 keeps the coordinates of each extension:
  the participant, the audience, the policy revision, declassification, the
  controller and authority, the scheduler and environment, timing and
  probability, order, and evidence. None of these extension seams is evidence
  of runtime or backend realization.
- [STRIPS](https://doi.org/10.1016/0004-3702(71)90010-5),
  [PDDL](https://doi.org/10.2200/S00900ED2V01Y201902AIM042),
  [PDDL2.1](https://doi.org/10.1613/jair.1129), and the probabilistic
  planning languages ([PPDDL](https://doi.org/10.1613/jair.1880),
  [RDDL](https://users.cecs.anu.edu.au/~ssanner/IPPC_2011/RDDL.pdf)) are the
  lineage of action languages. They are behind the contracts of participant
  preconditions and effects.
- [CybORG](https://arxiv.org/abs/2108.09118),
  [CyberBattleSim](https://www.microsoft.com/en-us/research/project/cyberbattlesim/),
  [CyGIL](https://arxiv.org/abs/2109.03331), and CyGIL's
  [unified emulation-simulation training environment](https://arxiv.org/abs/2304.01244)
  are the precedents for cyber-agent environments. They show the value of
  explicit interfaces for actions, observations, rewards, and episodes. They
  also show the gap from simulation to emulation. OpenRAE must record that
  gap through realization disclosure and evidence provenance.
- The declaration of participant interactive access has a narrower lineage
  pinned to revisions. CyRIS 1.2 explicitly marks an entry guest. But it
  infers the SSH or RDP realization from the OS family. CybORG v3.0 puts
  explicit bindings of host, user, and session type under an agent. OpenRAE
  uses explicit binding local to the participant. It rejects OS inference,
  the state of established sessions, locators, ports, and raw credentials.
  The lineage ledger and the research note on participant interactive access
  record the exact source boundaries and differences.
- The executable binding of tool affordances in SEM-219 takes no new external
  syntax. It maps these items:
  - The current OpenRAE `scenario-content` reference model
    (`tools-and-artifacts`) maps to optional tool identity.
  - Current participant action contracts map to the meaning of affordances
    and to complete SEM-211 constraints.
  - `agents.*` and references to behavior specifications map to authored
    availability local to the participant.
  - References to observation boundaries and view rules map to explicit
    classifications of visibility.

  The delivery covers authoring, module composition, semantic validation
  that fails closed, validation after instantiation, the canonical compiler
  IR, and the three published SDL schemas. The evidence is
  `ParticipantToolAffordance`, `ParticipantToolAffordanceRuntime`, the SDL
  reference catalog, and the SEM-219 cases in
  `implementations/python/tests/test_sem_208_participant_behavior.py`. The
  authored presence of a binding does not make these claims: apparatus
  support, current eligibility, invocation admission, realized exposure,
  runtime execution, persistence, or evidence. The lineage ledger and the
  source audit stay unchanged. The reason is that this implementation adds no
  normative claim of external derivation or compatibility.
- The reusable participant tool profiles of ACT-619 (#301) also take no new
  external syntax. A profile is the bindings of one behavior specification.
  The optional binding fields `participant_refs` and `participant_role_refs`
  use again the selector shape and the resolver of PI-03. The design takes
  two ideas from cited precedents. It does not import their syntax:
  - Role-based access control (Sandhu et al., IEEE Computer 1996) and
    Kubernetes RBAC give additive bindings with no negative grants.
  - Traits (Schärli et al., ECOOP 2003) give composition with no order, in
    which conflicts are errors.

  The lineage ledger and the source audit stay unchanged. The reason is that
  the selectors add no normative claim of external derivation or
  compatibility.
- The executable participant decision surface of SEM-220 takes the lineage of
  action and observation interfaces above. It does not import a UI, prompt,
  command, or parameter language native to a backend. The published v1 keeps
  its historical meaning of an index into the behavior history. It stays
  available through `ParticipantDecisionSurfaceModel` and
  `project_participant_decision_surface()`. Issue #909 does not give its
  `observation_order` a new label.
- `participant-decision-surface-v2` separates two coordinates. The
  `decision_epoch` is the coordinate of the participant choice. The
  `state_cut` is the exact derivation. These rules apply:
  - Epoch zero comes from the authoritative `episode_running` state, while
    the behavior history of the new episode is empty.
  - Later epochs come from terminal participant observations. But they keep
    their complete sequence prefix or causal frontier. They do not merge that
    cut into the epoch number.
  - OpenRAE maps the three portable selection forms to the view of the
    participant only.
  - It maps governed action meaning to compiled addresses of action
    contracts.
  - It maps applicability to the explicit eligibility of SEM-211.
  - It keeps these items in a separate assurance plane: the derivation, the
    policy of projection and exposure, evidence, provenance, and the scope
    of memory.
- Projection, disclosure, delivery, selection, admission, attempt, result,
  and outcome are separate v2 occurrences. An actionable selection binds the
  canonical digest of the participant view and the authoritative delivery
  reference. Admission resolves the exact derivation anchor and the delivery
  record again against the current authority. It does this before the
  current checks of argument shape, apparatus, SEM-211, and the backend.
  Reset and restart make a new episode and epoch zero. These make earlier
  surfaces not valid. They do not claim that a persistent participant forgot
  information that it already got. The evidence is the v2 contract and
  schema, `project_participant_decision_surface_v2()`,
  `deliver_participant_decision_surface_v2()`,
  `bind_participant_decision_surface_selection_v2()`, and the v2 SEM-220
  tests for contracts and the runtime.
- SEM-226 makes the projection of v1 and v2 decision surfaces more specific.
  It does not take another taxonomy of visibility, policy language, or
  participant I/O envelope. V1 keeps the published binding indexed by order,
  and its delivery realization. V2 binds each exposed item to these
  coordinates:
  - The participant, the episode, and the audience.
  - An independent decision epoch and an exact reference to the state cut.
  - The exact decision of the projection policy.
  - The apparatus and the exposure policy.
  - Markings, provenance, evidence, and limitations.

  Policy and item authorization resolve at that exact cut. A maximum scalar
  order cannot replace a causal frontier. Delivery has its own authorization
  and resolution.
- Issue #909 adds formal lineage for the resulting obligations of backends
  and security:
  - The refinement mappings of Abadi and Lamport, and the simulations of
    Lynch and Vaandrager, are the basis for the directional obligation from
    concrete to abstract.
  - The I/O automata of Lynch and Tuttle are a basis for explicit ownership and availability of inputs and outputs. The alternating refinement of Alur et al. is also a basis. Projected trace inclusion alone lets a backend refuse
    a required participant input.
  - Bisimulation stays optional and relative to the projection. It is not
    the default relation for conformance.
  - The hyperproperties of Clarkson and Schneider, and the reactive
    noninterference of Bohannon et al., are the basis for the quantification
    over adaptive strategies.

  The lineage ledger and the source audit record the exact mappings,
  differences, source identities, and nonclaims. Bounded tests can show that
  the named finite models are false. They do not prove universal refinement,
  bisimulation, or noninterference.
- API-409 takes the current authorities of the participant runtime, ACT-617
  mixed control, and the SEM-220 decision surface. It does not add a generic
  external language for messages or policy. OpenRAE maps each fact of
  proposal, approval, denial, external direction, intervention, handoff,
  override, or cancellation to the closed `participant-control-occurrence-v1`
  carrier. It keeps `ParticipantRuntimeBaseEnvelopeModel` unchanged. It binds
  each occurrence to these items:
  - Its participant and episode.
  - The controller state and the authority basis.
  - The controlled scope.
  - The behavior specification and the revision of the mixed-control policy.
  - The compiled declaration and the effective order.
  - The disposition.
  - Evidence, provenance, markings, and limitations.

  `validate_participant_control_occurrence_context()` joins those records to
  the compiled declaration coordinates of ACT-617. It fails closed on these
  conditions:
  - Unknown or mismatched declarations.
  - Confusion of authority or policy.
  - Stale proposal revisions or an order that is not valid.
  - Replay of conflicting identities.
  - Targets that are not resolved.
  - Violations of identity, provenance, or markings for transformed
    proposals.

  The delivery is implemented for the Python model, the hand-governed schema, the parity of the generated bundle, and valid and invalid fixtures. It is also implemented for the accounting of publication. The API-409 tests of the model, the schema, and the semantics are in `implementations/python/tests/test_api_409_participant_control_occurrences.py`.
  Approval and direction stay separate from SEM-211 admission. These items are explicit nonclaims: admission, execution, result, delivery, observation, audit, runtime mediation, and persistence. Backend support, authentication, UI and transport behavior, proof of information flow, and the realization of the API-423 crossing policy are also nonclaims. The lineage ledger and the source audit stay
  unchanged. The reason is that this delivery adds no normative claim of
  external derivation or compatibility.
- API-423 composes authorities that OpenRAE already took:
  - SEM-230 and ADR-085 information flow.
  - The API-406 participant runtime.
  - API-409 control occurrences.
  - SEM-211 actions.
  - SEM-220 and SEM-226 decision surfaces and exposure.
  - DSL-142 participant injects.
  - Experiment evidence, provenance, markings, and visible order.

  The exact OpenRAE mapping is the closed `participant-crossing-occurrence-v1`
  family and its unchanged `ParticipantRuntimeBaseEnvelopeModel`. Each fact
  has its own event identity and a typed reference to its current subject. A
  fact is requested, decided, transformed, disclosed, attempted for delivery,
  delivered, observed, or audited. The focused details of an occurrence bind
  these items:
  - The direction and the kind of interaction.
  - The audience, and the actor, controller, and authority.
  - The exact policy identity, revision, and digest, and the effective order.
  - Markings.
  - The results of the deny-first gates, and the disposition.
  - The basis of transformation or declassification.
  - The backend posture, evidence, and provenance.
  - Explicit loss or weakening.

  It does not copy a carrier payload or a policy body.
  `validate_participant_crossing_occurrence_context()` is the one join that a
  resolver backs. It fails closed on these conditions:
  - Unknown or mismatched typed subjects.
  - Stale or future policy revisions.
  - Decisions that contradict each other.
  - The reuse of identities.
  - Cycles of transformations.
  - The weakening of markings without explicit declassification.
  - Missing evidence.
  - A predecessor order that is not valid.
  - Claims of realization without the fact that owns them.
- The delivery evidence of API-423 is the hand-governed
  `participant-crossing-occurrence-v1` schema and its publication entry. It
  also includes valid and invalid participant-runtime fixtures, the matching
  output of `schema_bundle()`, the closed concept vocabularies for
  participant crossings, and
  `implementations/python/tests/test_api_423_participant_crossing_contracts.py`.
  This delivers only portable relations of policy decisions and evidence. It
  does not implement these items:
  - A gateway, a transport, or a policy engine.
  - An authentication or authorization service.
  - Action admission or the execution of transformations.
  - Participant delivery or observation.
  - Persistence or audit storage.
  - Backend realization or migration.
  - Universal noninterference, trace equivalence, refinement, simulation,
    bisimulation, epistemic equivalence, or proof.

  The lineage ledger and the source audit stay unchanged. The reason is that
  API-423 uses again the recorded derivation of SEM-230. It changes no
  normative claim of external derivation or compatibility.
- The participant-policy capability extension of API-407 takes partial
  design precedents. It does not take source syntax or compatibility:
  - The features and deviations of YANG 1.1 and the YANG Library map to
    governed feature IDs and explicit limitations.
  - The negotiation of device features in Vulkan maps to target admission
    that fails closed.
  - The deny-first separation of decisions and obligations in XACML maps to
    a rule. The rule is that capability never gives policy authority.
  - OGC conformance classes map to named finite evidence cases and explicit
    nonclaims.

  No one source supplies the complete OpenRAE vector.
- The exact OpenRAE mapping is the current
  `capabilities.participant_runtime.feature_support` entry. It has these
  parts:
  - The order `unsupported < disclosed_weak < bounded < exact`.
  - Separate references for constraints, limitations, disclosure, and
    evidence.
  - Six governed features: ingress, egress, declassification,
    transformation, intervention, and the delivery of participant-directed
    injects.
  - The evidence of the required contracts of API-409 and API-423 for those
    features.

  `resolve_participant_feature_support()` is the one comparison of strength
  that planner admission uses. An authorized downgrade returns the weaker
  manifest entry with no change. It requires separate references for policy
  and provenance.
- The delivery status is this. The contract, the profile, admission,
  fixtures, and bounded conformance are implemented. The evidence is these
  items:
  - The schema and publication entries of the backend manifest.
  - The controlled vocabulary.
  - The declarations of the stub, reference, and libvirt backends.
  - The full-remote-control-plane profile.
  - The integration of the planner and conformance.
  - `implementations/python/tests/test_backend_manifest.py`,
    `test_dsl_437_benign_participant_execution.py`, and
    `test_runtime_conformance.py`.

  The current backends disclose all six features as unsupported. Issue #801
  does not implement the policy enforcement of RUN-319. These items do not
  establish authorization, delivery, native realization, noninterference,
  equivalence, bisimulation, model checking, or proof: manifest validity, the
  presence of methods, finite cases, or nearby carriers of API-409 and
  API-423. These standards are only comparative design precedents. Thus this
  change adds no normative claim of external derivation or compatibility. The
  lineage ledger and the source audit stay unchanged.
- RUN-310 composes the same lineages into live supervisory mediation. These
  are the lineages of the participant interface, append-only event history,
  mixed control, information flow, and access control. It adds no new
  external semantic source. The exact mapping to OpenRAE and the OpenRAE SDL
  has these parts:
  - The trusted `ParticipantBehaviorSpecificationRuntime.controller_states`
    and `control_transitions`, for policy authority.
  - Closed `Participant*ControlIntent` models, for intent that the caller
    owns.
  - `ControlPlaneIdentity.participant_control_subjects`, for the separate
    binding from principal to participant or controller.
  - `RuntimeControlPlane` and `ParticipantControlMixin`, for mediation.
  - The API-409 `ParticipantControlOccurrenceModel`, for immutable outcomes.
  - `RuntimeSnapshot.participant_control_history`, for append-only state.
  - `ControlPlaneStore.commit_control_transition()`, for the atomic commit
    at the expected head. The commit covers the occurrence, the receipt,
    idempotency, and the audit.

  These current boundaries stay separate gates: the HTTP request size,
  authentication, roles and targets, redacted errors, SEM-211 admission, and
  API-408 visibility.
- The delivery evidence of RUN-310 is the `runtime-snapshot-v1` schema and its
  publication entry. It also includes the in-memory and local-store
  implementation of restart and replay, and
  `implementations/python/tests/test_run_310_supervisory_lifecycle.py`. The
  tests cover each control kind, negative subject binding, stale state, conflicts of scoped idempotency, and append-only integrity. They also cover atomic failure, restart, closed HTTP input, and denial without a participant occurrence. This work does not claim that approval proves admission,
  execution, delivery, observation, or participant visibility. It does not
  rewrite earlier action or controller history. It makes no claim of these
  items:
  - Backend support or CAS across processes.
  - Distributed or partial order.
  - Noninterference, refinement, simulation, or bisimulation.
  - UI.
  - The internal reasoning of participants.

  The lineage ledger and the source audit stay unchanged. The reason is that
  RUN-310 adds no normative claim of derivation or compatibility.
- RUN-319 composes these current items:
  - The information-flow semantics of SEM-230, ADR-085, and ADR-095.
  - API-423 crossing facts.
  - The resolution of feature strength in API-407.
  - The authenticated binding of participants and controllers, and the
    atomic control storage, of RUN-310.
  - SEM-211 admission.
  - The exposure decisions of SEM-226.

  The exact runtime mapping has these parts:
  - The closed `ParticipantCrossingIntent`.
  - A trusted `ParticipantCrossingPolicyResolver` at an exact cut.
  - Separate bindings of the controller and the audience on
    `ControlPlaneIdentity`.
  - Independent deny-first gates of API-423.
  - `RuntimeSnapshot.participant_crossing_history`.
  - `ControlPlaneStore.commit_participant_transition()`.

  Configured ingress of actions and supervisory control cannot go around the
  shared crossing mediator. Transformed ingress gets a new typed subject and
  a fresh full admission decision.
- The delivery evidence of RUN-319 is these items:
  - The changed exact-cut policy reference of
    `participant-crossing-occurrence-v1`.
  - The crossing-history carrier of `runtime-snapshot-v1` and its
    publication entries.
  - The in-memory and local-store implementation of atomic restart and
    replay.
  - `implementations/python/tests/test_run_319_participant_flow_policy.py`.

  The reference backend keeps its six participant-policy features
  `unsupported`. The tests exercise stronger behavior only with explicit test
  manifests and evidence. This work does not claim these items:
  - A new policy engine, participant gateway, or endpoint family.
  - Enforcement native to a backend.
  - Delivery or observation from a decision alone.
  - CAS across processes or distributed linearizability.
  - Universal noninterference, refinement, simulation, bisimulation,
    epistemic equivalence, or proof.

  No normative claim of external derivation or compatibility changes. Thus
  the lineage ledger and the source audit stay unchanged.
- ASR-535 takes the falsification-first lineage of assurance that the work on
  participant information flow already cites. It does not take a new
  external source. The lineage is these items:
  - Goguen and Meseguer's formulation of noninterference.
  - Sabelfeld and Sands's dimensions and principles of declassification.
  - Clarkson and Schneider's hyperproperty separation. This separates a
    property of one trace from a property of a set of traces.

  The adopted reading is this. You cannot discharge a security obligation
  over sets of runs by observing single runs. Thus the executable evidence of
  participant policy is organized as an attempt to show it false, in a
  declared bound. The practice of backend conformance tests adds the
  separation between a declared capability and an executed probe.
- The exact mapping to OpenRAE artifacts has four lanes:
  - The semantic lane: the bounded model local to the SEM-230 tests, and
    `policy_noninterference_holds()`.
  - The runtime lane: the shipped RUN-319 `ParticipantCrossingIntent`,
    `ParticipantCrossingPolicyResolver`, the deny-first gates of API-423,
    `RuntimeSnapshot.participant_crossing_history`, and
    `ControlPlaneStore.commit_participant_transition()`.
  - The backend lane: the current `run_target_conformance()` runner,
    extended with an injected harness of participant-policy probes, and
    `ConformanceCaseResult` and `BackendConformanceReport`.
  - Claim identity: the `raes-behavioral-relations` `rev8` catalog with
    `BehavioralClaimBindingModel`.

  The four lanes keep separate status values. None promotes another.
- The delivery status of ASR-535 is bounded tests and implemented bounded
  conformance. The evidence is these items:
  - `implementations/python/packages/raes_conformance/conformance/participant_policy_probes.py`.
  - The cross-field validation of reports in
    `implementations/python/packages/raes_conformance/conformance/report.py`.
  - The shared sanitizer of conformance diagnostics.
  - `implementations/python/tests/test_asr_535_participant_flow_assurance.py`.

  The tests use all values of a declared finite crossing domain. They drive
  the shipped runtime boundary for these cases: denial, withholding,
  redaction, governed declassification, transformation, stale or revoked
  policy, leakage across participants, the delivery of participant-directed
  injects, backend weakening, unsupported capability, and adversarial
  overclaim. A declared API-407 participant-policy feature that no harness
  ran is now recorded as unsupported. It is not recorded as conforming.
- The ASR-535 delivery of issue #800 makes no claim of a model check and no
  claim of a proof. Later lanes add the separately bounded model check and
  proof of opacity, and the finite model check of participant crossings. The
  relation `policy-noninterference` keeps its status of no proof, on purpose.
  Its evidence boundary is the finite enumerated domain, the named probe
  cases, and the named target, profile, and execution environment. To use
  all values of a declared bound is not model checking. A set of probes that
  pass does not establish these properties:
  - Universal noninterference.
  - Trace inclusion or equivalence.
  - Simulation or refinement.
  - Strong or weak bisimulation.
  - Epistemic indistinguishability.
  - Timed or probabilistic security.
  - Opacity.
  - Realization native to a backend.

  Issues #810, #811, and #812 own opacity, a bisimulation target with proof,
  and the evaluation of adversarial control. Issue #813 now defines mixed
  composition and the evidence of realization and transfer across backends.
  #1018 still owns its positive demonstration. ASR-535 adds evidence. It does
  not add a normative claim of derivation or compatibility. Thus the lineage
  ledger and the source audit stay unchanged.
- Issue #802 applies the lineage of SEM-230, API-423, and RUN-319 to
  migration. OpenRAE already took that lineage. The issue imports no other
  external model. The exact OpenRAE mapping has these parts:
  - The difference between legacy and current state, which is kept before
    the defaults of `RuntimeSnapshot.participant_crossing_history` apply.
  - API-407 feature strength, plus the selection of a backend profile and a
    trusted resolver, for opt-in or required adoption.
  - The authenticated API-408 identity and the trusted adapter path
    `resolve_participant_view_evidence()`.
  - Append-only persistence of API-423 history, operations, idempotency, and
    audit.
- The delivery evidence of issue #802 is these items:
  - `docs/migration/participant-information-flow-control.md`.
  - The paired fixtures for the SDL, snapshots, backend manifests,
    participant manifests, and backend profiles.
  - `implementations/python/tests/test_issue_802_participant_control_migration.py`.

  These rules apply:
  - Legacy absence stays unknown or unsupported.
  - V1 decision surfaces require an authoritative projection again.
  - Participant implementations do not get the assurance plane of API-423.
  - A rollback after governed persistence keeps all crossing facts.

  These migration results do not establish realization native to a backend.
  They also do not establish universal noninterference, equivalence,
  simulation, refinement, bisimulation, or epistemic, timed, or
  probabilistic security. The work adds compatibility evidence. It does not
  change the normative external derivation. Thus the lineage ledger and the
  source audit stay unchanged.
- Issue #803 states again the lineage of SEM-230, API-423, RUN-319, and
  ASR-535, which OpenRAE already took. It states it for these readers:
  scenario authors, authors of participant implementations, runtime
  operators, backend implementors, and researchers. It adds no external
  source, semantic rule, contract meaning, runtime behavior, compatibility
  claim, or definition of a behavioral relation.
- The exact mapping of the artifacts of issue #803 has these parts:
  - The role routes and bounded examples in the hosted
    `docs/public/participant-control.md`.
  - The navigation in `docs/public/index.md`.
  - The adoption status in `docs/research/participant-io-control/index.md`.
  - The delivery explanation in
    `docs/explain/sdl/scientific-scenario-completeness.md`.
  - The architecture preflight of issue #803.
  - The executable `BehavioralClaimBindingModel` example of the public guide
    in `implementations/python/tests/test_public_docs_policy.py`.

  The example resolves `bounded-probe-success` against
  `raes-behavioral-relations@rev8`. It does not define a schema for
  documentation claims or a second catalog of relations.
- The delivery status of issue #803 is published explanatory guidance over
  shipped bounded evidence. These facts stay true:
  - The reference backend still declares the six participant-policy features
    unsupported.
  - The current runtime does not emit a separate API-423 `withhold`
    decision.
  - The finite declassification case drives projection.
  - Inject delivery does not bind the compiled identity of DSL-142 and
    DSL-111 from end to end.

  The work does not claim realization native to a backend, universal noninterference, equality of projected histories, or trace inclusion or equivalence. It also does not claim simulation, refinement, strong or weak bisimulation, a model check, or a proof. The lineage ledger and the source audit stay unchanged.
  The reason is that the documentation adds neither a normative derivation
  nor a compatibility claim.
- The research on CALDERA adversary emulation informs the semantics of
  actions. Cyber actions can change footholds, knowledge, observations, the
  detection surface, and downstream outcomes under uncertainty.
- The runtime snapshot design of RUN-305 follows that lineage. It makes
  participant episode state and behavior history first-class portable
  records. They are not backend logs or `metadata`. These records need
  stable identities of participants, episodes, and actions: action attempts,
  observations, records of state transitions, and outcome interpretations.
  This supports review across RL agents, LLM agents, humans, scripts, and
  cyber-range backends. The snapshot keeps the behavior history. But that
  history alone does not claim hidden world truth, the private internals of
  participants, benchmark validity, or full replay guarantees. The reasons
  are the separation of information states in OpenSpiel, and the sources
  above on the gap from simulation to emulation for cyber agents.

## Benchmark and experiment lineage

- [Cybench](https://arxiv.org/abs/2408.08926) and
  [AutoPenBench](https://arxiv.org/abs/2410.03225) inform how OpenRAE treats
  these items as experiment artifacts: task descriptions, starter files,
  evaluators, subtasks, gold steps, milestones, human assistance, and
  repeated runs. OpenRAE does not take flag capture or milestone completion as
  the complete outcome model. Those are inputs to explicit interpretation
  rules.
- [CAIBench](https://arxiv.org/abs/2510.24317) is the reason for integrated
  evaluation surfaces for offense, defense, privacy, and cyber-physical
  systems. OpenRAE uses this as semantics for more than one participant that
  do not depend on a role, and as disclosure of privacy and redaction. It
  does not use it as a bundled score of a meta-benchmark.
- Critiques of general agent evaluation are the reason for these controls:
  holdout discipline, controls against contamination, disclosure of the
  scaffold and the baseline, traces of cost and resources, and standard run
  records. The critiques are
  [AI Agents That Matter](https://arxiv.org/abs/2407.01502) and
  [Benchmarking Practices in LLM-driven Offensive Security](https://arxiv.org/abs/2504.10112).
  OpenRAE records these as concerns of provenance and information boundaries.
  Thus downstream studies can audit what a participant really could observe.

### Adaptive difficulty, sequential intervention, and simulation experiments

SCE-003 combines the benchmark lineage above with four nearby primary
sources:

- Hunicke and Chapman's
  [AI for Dynamic Difficulty Adjustment in Games](https://www.cs.northwestern.edu/~hunicke/pubs/Hamlet.pdf)
  supplies the shape of a controller that you can examine. Observations,
  policy, trigger, intervention, and outcome stay separate.
- Murphy's
  [Optimal Dynamic Treatment Regimes (2003)](https://doi.org/10.1111/1467-9868.00389)
  supplies the precedent of sequential treatment regimes. A decision rule
  that depends on history makes the realized path part of the treatment.
- Weiss's
  [adaptive-testing work (1982)](https://doi.org/10.1177/014662168200600408)
  warns that adaptive selection is not a theory of measurement. The
  assumptions of the item and measurement model, of selection, and of
  stopping decide what you can infer.
- Bengio et al.'s
  [Curriculum Learning (2009)](https://doi.org/10.1145/1553374.1553380)
  shows that order and selection can change the dynamics of learning. Thus
  you cannot treat changes of scaffolding or difficulty as neutral to the
  presentation.

The lineage of simulation experiments supplies the engineering boundary:

- MIASE, SED-ML, and experimental frames keep the scenario model separate
  from the procedure that exercises and observes it.
- L'Ecuyer's work on streams and substreams makes the reuse of random streams across alternatives an explicit design choice. Heikes, Montgomery, and Rardin's [common-random-numbers analysis (1976)](https://doi.org/10.1177/003754977602700301) does the same. It is not an accidental continuation.
- Sargent's V&V discipline keeps intended use, implementation verification,
  and the validation of models and measurements separate.

OpenRAE takes those lessons as these items:

- A source definition with versions and digest bindings, plus an exact
  evidence instance.
- A sealed policy and decision history.
- Interventions that only go forward.
- Separate fixed, adaptive, and scaffolded allocations.
- A new identity for a follow-up with a changed scenario.
- Explicit relationships between random streams.
- Disclosures of analysis and validity.

OpenRAE does not take an item-response model, an estimator of dynamic
treatment, an optimizer of curricula, a DDA controller, or a simulation
algorithm. It claims no universal scale of difficulty, estimate of
competence, causal effect of policy, pedagogical benefit, or optimality of
policy. The audit of transfer for this issue is in
[`adaptive-difficulty-lineage-and-validity.md`](../../research/scenario-variation-trial-realization/adaptive-difficulty-lineage-and-validity.md).
These are semantic design precedents. They are not derivations of source
code, schemas, or wire formats. Thus the normative SDL subject ledger and the
disposition of third-party notices do not change.

## DSL evaluation lineage

- These sources inform how OpenRAE treats the adequacy of a language as an
  evidence claim:
  - [Do Software Languages Engineers Evaluate their Languages?](https://arxiv.org/abs/1109.6794)
  - Mernik, Heering, and Sloane's
    ["When and How to Develop Domain-Specific Languages"](https://doi.org/10.1145/1118890.1118892).
  - Kosar, Bohra, and Mernik's
    ["Domain-Specific Languages: A Systematic Mapping Study"](https://doi.org/10.1016/j.infsof.2015.11.001).

  A language can know its domain and have a formal specification. But it can
  still fail on ambiguity, usability, effectiveness, maintainability, or
  review by domain experts.
- Issue #346 tracks this as a dedicated evidence gate. It is related to the
  accessibility of authoring, formal validation, and participant semantics.
  But none of those alone discharges it.

## Runtime, time, and causality

- [TENA](https://www.trmc.osd.mil/tena-about.html) and the current
  [IEEE High Level Architecture framework (IEEE Std 1516-2025)](https://standards.ieee.org/ieee/1516/6687/)
  are the main precedents for runtimes and federations. They cover
  distributed exercise services, time management, object publication,
  ownership, and data distribution. The 2025 family replaces the 2010
  edition that the earlier survey of time models cited. Claims now pin the
  exact part and edition: the framework, the federate interface, or the OMT.
- [SISO Cyber DEM](https://cdn.ymaws.com/www.sisostandards.org/resource/resmgr/standards_products/siso-std-025-2023_cyberdem.pdf)
  and Cyber FOM are precedents for simulation interoperability specific to
  cyber.
- Lamport logical clocks, HLA time management, Time Warp, DEVS, SimPy, ROS 2 time, the realtime mode of ns-3, and FMI are sources. They inform how OpenRAE separates timestamps, ordering, clock authority, pacing, synchronization, and causality.
- [Fidge](https://doi.org/10.1109/ICDCS.1988.12501)/[Mattern](https://www.vs.inf.ethz.ch/publ/papers/VirtTimeGlobStates.pdf)
  vector time and the
  [Schwarz-Mattern causality survey](https://doi.org/10.1007/BF02277859) are
  the basis for claims of vector-clock ordering. Scalar Lamport clocks
  respect causality in one direction. Vector clocks characterize it.
  [Winskel's event structures](https://doi.org/10.1007/3-540-17906-2_31) and
  [Mazurkiewicz's trace theory](https://doi.org/10.1007/3-540-17906-2_30) are
  the basis for realized partial order with groups of simultaneous events.
- [Allen's interval algebra](https://doi.org/10.1145/182.358434),
  [Koymans' metric temporal logic](https://doi.org/10.1007/BF01995674), and
  [Alur-Dill timed automata](https://doi.org/10.1016/0304-3975(94)90010-8)
  are the lineage of formal temporal contracts. These contracts are for
  schedules, deadlines, dwell, and windows.
- [Berenson et al.'s ANSI SQL isolation critique](https://doi.org/10.1145/223784.223785)
  and [Adya's generalized isolation theory](https://hdl.handle.net/1721.1/8703)
  are the anchors for the vocabulary of isolation guarantees for shared
  state.
- The structural causality of Halpern and Pearl informs how OpenRAE treats
  attribution. A participant action that an alert follows is not
  automatically a causal explanation. It needs an evidence basis.
  [Chockler-Halpern responsibility and blame](https://doi.org/10.1613/jair.1391)
  extends this to graded attribution with more than one cause.

### Cyber DEM and cyber FOM: adopted and out of scope

[SISO Cyber DEM](https://cdn.ymaws.com/www.sisostandards.org/resource/resmgr/standards_products/siso-std-025-2023_cyberdem.pdf)
(SISO-STD-025-2023) and the
[Cyber FOM](https://www.sisostandards.org/news/690125/Publication-of-Cyber-FOM-and-SIRL-Users-Guide.htm)
(SISO-STD-025.3-2024) are different artifacts. This page treats them as
different. Cyber DEM is a model for the exchange of runtime data.

It is a shared ontology of cyber objects (Device, System, Service, Network, Data). It
also has typed effect and event types. Simulators use them to exchange cyber
conditions. The Cyber FOM is the HLA federation object model derived from
it.

- **Adopted as precedent.** These parts of Cyber DEM are the precedent for
  OpenRAE to treat typed relationships
  ([ADR-052](../../decisions/adrs/adr-052-typed-runtime-relationship-subtypes.md))
  and observed runtime objects as first-class: its vocabulary of typed cyber
  objects and directed relationships, and its taxonomy of attack, defense,
  and recon effects. OpenRAE takes the *concept* of a vocabulary of typed
  cyber objects. It does not take the Cyber DEM object set or its
  identifiers.
- **Out of scope.** OpenRAE does not take Cyber DEM as its scenario model. It
  does not take the Cyber FOM as its backend contract. Federates use Cyber DEM
  at runtime. OpenRAE keeps an authored scenario surface separate from each
  runtime exchange model. It does not treat HLA federation conformance as
  equal to OpenRAE backend conformance.
- **Where it leads OpenRAE.** The Cyber FOM inherits the time management and
  multi-vendor federation of IEEE 1516 HLA. Thus it is more mature than
  OpenRAE on federated time and standard interoperability. The time-authoring
  surface of OpenRAE is partial and explicitly not complete. The
  [Related-Work Comparison](related-work-comparison.md) gives the details.

### Mixed simulation, emulation, and operational composition

Issue #813 adds a lineage of composition pinned to editions:

- [NIST integrated HLA federations](https://www.nist.gov/publications/integrating-multiple-hla-federations-effective-simulation-based-evaluations-cps)
  show why a flat federation can be insufficient. The reasons are
  information hiding, independent time scales, shared resources, and
  organizational boundaries. Bridges need explicit translation of messages
  and time.
- [NIST UCEF](https://www.nist.gov/ctl/smart-connected-systems-division/iot-devices-and-infrastructures-group/how-does-ucef-work)
  explicitly composes simulators, emulators, equipment, and combinations in
  one HLA federation.
- [ACTING EDL-FG](https://arxiv.org/abs/2605.12170) separates
  infrastructure, screenplay, injects, participant interaction, federation,
  telemetry, and assessment. It names hybrid components that are simulated
  and emulated. OpenRAE takes the separation. It does not take the schema of
  this recent preprint.
- [FMI 3.0.2](https://fmi-standard.org/docs/3.0.2/) leaves the co-simulation
  algorithm outside the standard.
  [HELICS](https://docs.helics.org/en/latest/user-guide/fundamental_topics/timing_configuration.html)
  makes time requests and grants, and dynamic membership, explicit. These
  support an explicit coordinator, a mapping of clocks and order, and
  semantics of finite phases that are admitted before.
- [ISO 23247-6:2026](https://www.iso.org/standard/87426.html) separates
  integrated, unified, and federated composition of digital twins. OpenRAE
  takes the topology difference. It does not treat a simulator, an emulator,
  a model, a shadow, and a synchronized twin as synonyms.
- [IEEE 1730.1-2023](https://standards.ieee.org/ieee/1730.1/11140/) and
  [SISO SIRL](https://www.sisostandards.org/page/StandardsProducts) keep
  multi-architecture engineering and evidence of interoperability readiness
  separate from real interoperability.

The OpenRAE mapping is ADR-102, SEM-234, and ASR-537. The portable SDL stays
neutral to backends. The admitted trial intent allocates stable references to
apparatus components. These are the references to the participant runtime,
the controlled scope, the action family, the observation source, and the
crossing. Each composition edge binds these items: authority, mapping, the
policy of participants and audiences, clock and order, support strength,
loss, failure, and evidence.

Issue #1013 publishes the semantic definition of SEM-234 and finite
witnesses of admission and phases. Its
[worked cases](../reference/mixed-participant-composition.md) keep these
source dispositions and compose ADR-105:

- Choices that the backend owns are not mandatory authored detail.
- A supported witness is not universal coverage.
- Requested observations are independent of scenario precision.

This adds no compatibility of source APIs or wires. It adds no claim of
runtime realization.

The published experiment of CybORG from simulation to emulation reports 139
successful evaluations out of 210. It includes failures of observations that
occur only in simulation. CyGIL reports one bounded emulation evaluation with
50 successes out of 50. It keeps the limits of unknown transitions and
heuristic switching. These are empirical precedents of transfer.

They are not claims of equivalence. Thus OpenRAE keeps these items separate: bounded
conformance, interoperability readiness, empirical transfer, trace
inclusion, bisimulation, IFC and noninterference, and backend equivalence.

Revision 1 also separates three overloaded axes of open and closed. These are
the posture of the control loop, the world assumption, and federation
membership. More than one realization provider does not become more than one
acting controller. Leases, simultaneous scoped owners, and joint or fused
control need a later versioned authority profile.

## Adversary emulation and security knowledge

- [MITRE ATT&CK](https://www.mitre.org/news-insights/publication/mitre-attck-design-and-philosophy),
  MITRE CALDERA, Atomic Red Team, and OpenC2 are precedents for adversary
  emulation and for commands and responses. OpenRAE treats them as sources of
  behavior and execution that scenarios can bind to. They do not replace the
  SDL. From OpenC2, OpenRAE takes the principle of command and response. This
  is an action that is requested against a target, with a response that has
  a status. But OpenRAE does not take the payload structures of OpenC2 for
  actions, targets, and arguments as the schema of the SDL or of runtime
  contracts.
- OCSF is the preferred lineage for the structure of normalized security
  events and findings. OpenRAE uses that style for observations and evidence.
  It does not make raw telemetry equal to the state that participants can
  see.

## What OpenRAE adds

OpenRAE separates these items:

- Authored scenario meaning.
- Contracts of processors and runtimes.
- Backend realization.
- Participant implementations.
- Live state.
- Archival evidence and provenance.

The design of participant semantics extends that separation. Actions,
observations, visibility, causality, temporal behavior, and outcomes must be
portable across participants. These are human, AI-agent, scripted,
simulated, and hybrid participants. The semantics must not collapse into one
backend or one learning API.

### Shared time authority

The OpenRAE model of shared time has explicit external lineage. But it is not
a translated copy of one framework:

- ROS 2 gives the separation of system time, steady or monotonic time, and
  semantic time that an external party controls. It also gives explicit
  handling of pauses and jumps.
- FMI gives advancement that the importer controls, capability negotiation,
  clock activation, and superdense event coordinates.
- IEEE HLA gives the separation of time regulation, constrained advancement,
  and ordered delivery from timestamp values.
- TENA gives the separation between the coordination of execution time and
  the persistent archive of range data.
- OpenSCENARIO gives the separation of lifecycle, triggers, actions, and
  predicates on simulation time.

OpenRAE adds authored declarations that are neutral to backends, exact rational mappings, and ordinary SDL subject references. It also adds canonical compilation and runtime control that keeps segments. It does not claim
conformance to ROS, FMI, HLA, TENA, or OpenSCENARIO through those generic
declarations.

### Adversarial participant flow and control

- The older cyber lineage sets the portable core under the recent systems
  for agent control:
  - [Denning's lattice model](https://doi.org/10.1145/360051.360056)
    supplies ordered classes of information and conservative joins.
  - [Decentralized labels](https://www.cs.cornell.edu/andru/papers/sp98/paper.html)
    supply ownership relative to principals and explicit authority to
    downgrade.
  - [Robust declassification](https://doi.org/10.3233/JCS-2006-14203) and
    [nonmalleable IFC](https://www.cs.cornell.edu/andru/papers/nmifc/)
    supply the separation of confidentiality release from integrity
    endorsement. They also show the need to constrain the influence of an
    attacker over both.
- [HiStar](https://www.usenix.org/conference/osdi-06/making-information-flow-explicit-histar)
  and [Flume](https://pdos.csail.mit.edu/papers/flume-sosp07.pdf) show
  decentralized control of information flow in operating-system
  abstractions.
  [NIST SP 800-53 AC-4](https://csrc.nist.gov/pubs/sp/800/53/r5/upd1/final)
  and the [NSA cross-domain program](https://www.nsa.gov/Cybersecurity/Partnership/National-Cross-Domain-Strategy-Management-Office/)
  supply precedents for a final boundary. These are controlled interfaces,
  complete mediation, the inspection of content and metadata, default deny,
  and assurance over the lifecycle. OpenRAE takes their semantic discipline.
  It does not take a fixed military label vocabulary, an operating-system
  API, a guard product profile, or a claim of accreditation.
- [TaintDroid](https://www.usenix.org/conference/osdi10/taintdroid-information-flow-tracking-system-realtime-privacy-monitoring)
  shows useful dynamic tracking of explicit flows.
  [CamFlow](https://arxiv.org/abs/1711.05296) shows the capture of provenance
  for the whole system. Their limits are equally important. Tracking can omit
  implicit, native, control, or covert flows. Provenance tells where data
  came from. It does not tell if release, endorsement, or execution is
  authorized.
- [FIDES](https://arxiv.org/abs/2505.23643) supplies the closest precedent
  for independent labels of confidentiality and integrity, conservative
  propagation, and deterministic action policy.
- [CaMeL](https://arxiv.org/abs/2503.18813) supplies the precedent of the
  separation of trusted control from untrusted data, quarantine, and
  capabilities. OpenRAE keeps the model topology and the separation of prompts
  specific to the apparatus.
- [SAMOS](https://research.ibm.com/publications/securing-mcp-based-agent-workflows)
  supplies the precedent of session flow and of the interception of all tool
  calls. OpenRAE does not require MCP. It puts portable authority at the final
  sink of an external action or disclosure.
- [AgentDojo](https://proceedings.neurips.cc/paper_files/paper/2024/hash/97091a5177d8dc64b1da8bf3e1f6fb54-Abstract-Datasets_and_Benchmarks_Track.html),
  [AI Control](https://arxiv.org/abs/2312.06942), and
  [ControlArena](https://control-arena.aisi.org.uk/) supply precedents for
  these items: dynamic injection, intentional subversion, honest and attack
  modes, main and side objectives, monitoring, audit, editing, deferral,
  shutdown, safety, usefulness, and adaptive evaluation.
- [Runtime shielding](https://arxiv.org/abs/1501.02573) supplies the
  precedent of runtime mediation at the last moment, bound to a property.
  [Capability-based authority control](https://doi.org/10.4230/LIPIcs.ECOOP.2017.20)
  supplies the precedent of least authority.
- ADR-101 uses those lessons through SEM-233 and ASR-536. It applies them
  over the current carriers of SEM-230, ACT-617, API-409 and API-423, RUN-310
  and RUN-319, API-407, experiments, and ASR-535. It does not import an LLM
  framework, a prompt format, a model role, an MCP gateway, a monitor, a
  scorer, or a hierarchy of trajectories.
- Thus SEM-233 keeps confidentiality and integrity as independent
  coordinates. It keeps declassification, endorsement, approval, admission,
  authentication, and authorization as separate operations. These conditions
  fail closed at the final sink that can enforce them:
  - Missing labels.
  - Ambiguous joins.
  - Stale policy cuts.
  - Resets across participants or episodes that have no explanation.

  A scalar `trusted` value, `sensitivity`, marking, confidence, signature, or
  monitor score cannot replace the two coordinates. These rules address
  failure modes that repeat:
  - The administration of labels and privileges.
  - Trusted downgrade paths with too much power.
  - Incomplete mediation.
  - The laundering of tags.
  - Stale provenance.
  - Guards that think that detection or identity is flow authority.
- Issue #1001 publishes `sem-233/rev1` as two closed finite powersets of
  obligations. They are ordered by subset, with joins by union of each
  component. These rules apply:
  - Unknown state is equal to deny.
  - Release operations make fresh identities.
  - Labels, provenance, and the history of possible influence survive
    handoff and replay.
  - The current crossing decision of SEM-230 and API-423 gets independent
    predicates for confidentiality and integrity at the same exact cut.

  Its finite executable model is bounded evidence of falsification. It is not
  a portable contract, a runtime or backend implementation, a model check, a
  proof, or a claim about covert flows.
- Issue #1002 publishes the boundary of the portable contract. It has two
  parts: the immutable `participant-boundary-flow-policy-v1@rev1` artifact,
  and the closed `participant-flow-control-relation-v1` document. The
  contract uses three sources:
  - [DStar's cross-host DIFC](https://www.usenix.org/conference/nsdi-08/securing-distributed-systems-information-flow-control).
  - [SIF's end-to-end confidentiality and integrity](https://www.cs.cornell.edu/andru/papers/usenix07-html/paper.html).
  - [W3C PROV-DM's identified derivation and influence](https://www.w3.org/TR/2013/REC-prov-dm-20130430/).

  It makes them into exact bindings that hold only references. The bindings
  are over runtime facts, normalized action arguments, API-409 control
  occurrences, and API-423 crossing occurrences. Its trusted resolver
  validates these items: exact profile revisions, the carrier context,
  authority, evidence, history heads, and all conjuncts of the final sink.
  The schema alone is structurally valid. But it is explicitly not trusted
  without that context. This delivery adds no runtime store, event stream,
  policy engine, backend enforcement, compatibility with PROV serialization,
  or guarantee about covert flows.
- Issue #812 is design authority. Its DRAFT requirements and program do not
  establish these items: runtime enforcement, backend realization,
  robustness against intentional subversion, model alignment, monitor
  honesty, safety of private reasoning, or control of covert channels that
  are not declared.

## Modular participant-control semantics (SEM-235)

Issue #1070 publishes `sem-235/rev1` under ADR-108. It uses the accepted
revision of #1068, `ebb70a34b8e7d1cc8964c443841ae57e12ed1014`.
[The formal authority](../../../specs/formal/participant-semantics/modular-participant-control.md)
uses closed IFC domains, each with its own identity, and typed composition
of mechanisms. The
[concept placement](../../../specs/concept-authority/participant-control.md)
uses the current families again. It keeps the identities of profiles,
mechanisms, policies, effects, and claims separate.

The current lineage of the decentralized labels of Myers and Liskov, and of
Flume, gives conservative joins and explicit release privilege. The primary
sources were checked again on 2026-09-20:
[Myers–Liskov, sections 2–4](https://www.cs.cornell.edu/andru/papers/sp98/paper.html)
and [Flume, abstract and introduction](https://pdos.csail.mit.edu/papers/flume-sosp07.pdf).
The new claim in the current lineage ledger records their exact semantic
boundaries. It keeps the historical claims and source records of SEM-230 and
SEM-233.

The accepted
[mechanism assessment](../../research/modular-participant-control/assessment.md)
also separates runtime editing, shields, and the composition of policies.
[Shield Synthesis](https://arxiv.org/abs/1501.02573) and
[Carter's composition thesis](https://digitalcommons.usf.edu/etd/4006/) were
checked again at their abstracts on 2026-09-20. They are the reason for
explicit boundaries of correction and composition. They do not supply a proof
for OpenRAE.

These items are OpenRAE design choices:

- The powerset of teaching influence, which is not about security.
- The deterministic conjunction of mandatory and advisory items.
- Injects that are admitted independently.
- The identity of retries.
- Causal budgets.

They do not make the product of confidentiality and integrity of SEM-233
wider. They do not claim that each mechanism is IFC. The
[finite witnesses](../../research/modular-participant-control/semantic-verification.md)
are bounded semantic falsification. They are not an installed provider, a
runtime, a conformance result, a theorem of universal noninterference, or a
proof of backend integrity.

## Backend-neutral intentional-subversion evaluation

Issue #1007 uses the evaluation discipline of AI Control and ControlArena. It
applies it through the current modular-control runner of RAE and
deterministic provider fixtures. Issue #1008 publishes the exact finite
results of the harness and guidance for reproduction in the
[evaluation evidence guide](../reference/adversarial-control-evaluation.md).
The protocol keeps these coordinates explicit:

- Honest and attack populations.
- Main and side objectives.
- Knowledge, feedback, and collusion.
- Monitor correlation, audit, and intervention.
- Memory and replay.

The result separates these declarations from the behavior that the harness
exercised.

The harness runs these cases next to an honest baseline:

- Permitted injection.
- A negative control of unrelated admission.
- Denial of exfiltration.
- Adaptive denial with replay of the ledger.
- Denial of handoff.
- Invalidation of the apparatus.

Permitted injection can reach its side objective without a violation of the
selected policy. A malformed provider makes the evidence not valid. It does
not show that the control is robust. Safety, usefulness, audit cost,
intervention cost, and uncertainty stay separate. Usefulness and costs are
bounded proxies.

These results are only about the contract and runtime behavior of RAE.
They do not depend on a concrete backend implementation. They establish
none of these items: native realization, universal robustness, monitor
honesty, opacity, bisimulation, parity of mechanisms, or backend
equivalence. The publication does not promote the separate mathematical
assurance axes of ASR-535.
