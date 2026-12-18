# SCN-010 expressivity gap analysis — final Architect-review report
## OpenRAE SDL runtime surface coverage for the 16 remaining APTL containers

> **Correction (2026-07-29, #956):** This report stays as the historical
> SCN-010 architecture review. But the ADR-049 amendment replaces its framing
> of platform applications. `platform_kind` does not select a required profile
> now.

Applications declare zero or more capabilities. These capabilities can
> be composed, and they do not depend on a provider. Product identity,
> configured content, bindings, distribution policy, execution, and evidence
> stay separate concerns. These parts of the report are not current SDL > design: the corpus requirements with the shape of MISP and the completeness > claims for each product. The claim that one guarded product > discriminator prevents shallow encoding is also not current design.

## 1. Executive summary

The 16 remaining SCN-010 containers are in seven functional groups:

- A search and index cluster tier: `wazuh.indexer`, `thehive-es`, and
  `shuffle-opensearch`.
- An analytics dashboard: `wazuh.dashboard`.
- Sidecars for log shipping and intel sync: `wazuh-sidecar-db`,
  `wazuh-sidecar-suricata`, and `misp-suricata-sync`. The standalone Suricata
  that they govern is also in this group.
- A threat-intelligence platform: `misp`.
- A Redis and MariaDB tier for data storage and sync: `misp-redis` and
  `misp-db`.
- An IR and case-management platform over a wide-column store: `thehive` and
  `thehive-cassandra`.
- A SOAR tier: `shuffle-frontend`, `shuffle-orborus`, and `shuffle-backend`.
- An analyzer and responder engine: `cortex`.

The analysis holds each container to the **wazuh.manager parity bar**.
wazuh.manager is a SIEM. It got a full domain-typed
`security_monitoring_managers` family. It was not put into the generic
`filesystem`, `listeners`, or `software` surfaces.

This bar shows one failure mode that repeats. Each of these containers has *defining logical state* that
OpenRAE can encode today only in a shallow form. Examples:

- A Redis cache as a relational `RuntimeDatabaseService`.
- A search cluster as a relational engine.
- A MISP as content counts.
- A SOAR as a data volume.
- An embedded RBAC store as OS `/etc` identity.

The cohesive response is **extension first, at the lowest structural cost that
still meets parity**. The recurring *shapes* go into these surfaces:

- Two spines, each guarded by a discriminator.
- Three shared primitives that are orthogonal to each other.
- One forwarder family.

A `require_profile_for_<discriminator>` after-validator **guards each spine**.
Thus the abstraction cannot silently encode a defining fact in a shallow form.
Typed relationship subtypes express the access detail between nodes. One
executable lint of cross-family invariants makes "#439 one small invariant
set" testable. It is not only an aim.

Final proposed surfaces:

- **`runtime.datastore_services`** (new family). One datastore spine with the
  `data_model` discriminator: `search_index | wide_column | key_value |
  relational`. The adversarial verdict made it **OPEN**.
  `require_profile_for_data_model` guards it. It covers OpenSearch and ES,
  Cassandra, and Redis.
- **`runtime.platform_applications`** (new family). One platform spine with
  the `platform_kind` discriminator: `analytics_dashboard | threat_intel |
  case_management | analyzer_engine | soar`.
  `require_profile_for_platform_kind` guards it. It covers the dashboard,
  MISP, TheHive, Cortex, and Shuffle.
- **`runtime.app_authorizations`** (shared primitive). RBAC inside the
  application, typed **once**. This is the gap with the most occurrences, at
  more than 8 sites. It has the `resource_vocabulary` discriminator. The tier
  comes from the owning reference.
- **`runtime.scheduled_jobs`** (shared primitive). Cadence and run state
  **only**. The verdict removed inputs, outputs, and trigger targets. This
  prevents double encoding with the forwarder.
- **`runtime.forwarding_agents`** (new family). The shipping state on the
  agent side: source, transform, ship target, and buffer. It has the
  `agent_kind` discriminator, which the verdict made OPEN. It covers log
  forwarders and the intel-sync co-process.
- **`runtime.orchestration_authorities`** (shared primitive). The control
  authority that spawns containers. It refers to the current
  `RuntimeControlInterface` shell.
- **Relationship subtypes** `RelationshipForwardingEdge`,
  `RelationshipServiceIntegration`, and `RelationshipProxyUpstream`, plus a
  `RuntimeApplicationRoute.upstream_target` field extension.
- **Named confirmation-folds** with no new structure: Suricata, the relational
  `misp-db`, OS-local identity, and the transport tier. These prove that the
  parity gate cuts in both directions.

---

## 2. Method & depth bar

### 2.1 The parity contract

SCN-010 requires **full observable parity**. Participants, adversaries,
defenders, agents, and evaluators can observe facts from inside the realized
range at steady state. Each such fact must have one of two results.

It is encoded in `techvault.sdl.yaml` with OpenRAE. Or a specific OpenRAE
expressivity issue blocks it. These completion claims are forbidden:
"captured in evidence", "representative subset", "load-bearing fields only",
"APTL cannot consume it yet", and "out of scope". Thus **each observable fact
that OpenRAE cannot *type* today is an expressivity gap.**

### 2.2 Why wazuh.manager sets the depth standard

The reference example is `aptl/docs/raes/inventory/wazuh.manager/`, with a
README and a mapping ledger. wazuh.manager is a SIEM. It was *not* put into
the generic `filesystem_inventory`, `service_listeners`, or
`runtime_software` surfaces. It got a full typed family,
`security_monitoring_managers`. This family captures its defining logical
state:

- The topology of the manager, the agents, and the components.
- Content corpora (`content_sets`).
- `detection_definitions`. There are 6,121 of them. They are a *bounded parsed
  manifest*, not an import of raw rule bodies.
- Settings with provenance.

Thus the depth bar is this. **The *defining* logical state of a container must
be domain-typed to the same standard. A generic surface must not absorb it.**
Some encodings are the exact shallow encoding that the parity gate forbids.
Examples are a Redis cache as a relational `RuntimeDatabaseService`, a MISP as
`service_listeners` and content counts, and a SOAR as a `/shuffle-database`
filesystem volume.

### 2.3 Derivation and adversarial filtering

The analysis derived the gaps for each container in three steps:

1. List the defining logical state (the `defining_state` corpus).
2. Test each fact against the *closest* current runtime surface, field by
   field.
3. Record a gap only where the **shape** of the current surface cannot carry
   the fact. "No instance authored yet" is not a gap.

Then each candidate went through an adversarial challenge rubric of six
questions that can be shown false:

- Is it a real gap?
- Can you express it today? Cite the exact field that would carry it.
- Is it a local optimization?
- Is the grounding in primary literature sufficient?
- Does it meet the parity depth?
- Which revisions or rejections must follow?

This report includes the verdicts:

- Where the rubric gave `confirm`, the surface stays.
- Where it gave `revise`, the report applies the required revisions. Examples:
  `data_model` and `agent_kind` became OPEN. `scheduled_jobs` was reduced to
  cadence only. The `event` schedule member was removed. `owner_kind` was
  merged into a derived tier.
- Where you could express a candidate today, §4.6 records it as a **rejected
  candidate**. This makes the analysis more credible.

**Review model and its limits.** The "adversarial challenge" above is an
adversarial self-review that the architect guided. It is not an external
review panel. One author, the architect, applied the fixed rubric of six
questions to each candidate gap. The author recorded a `confirm`, `revise`, or
`reject` verdict. For a `revise` verdict, the author applied the stated
revision in the text.

§4.6 lists the `reject` verdicts as rejected candidates.
There were no independent external reviewers. "Rubric" and "verdict" name the
questions that the author applied and their results. They do not name the
judgement of a separate body. Thus this report is an architect self-review,
held to the standard of a peer review. It has not had an independent peer
review.

The analysis checked all important code claims in this report again against
the live tree:

- `DatabaseObjectType` is closed to `database | schema | table`
  (`runtime_database_vocab.py:89–94`). This is even narrower than the "view"
  claim in the gap text.
- `DatabaseEngine.REDIS` and `DatabaseProtocol.REDIS` exist as enum members.
  But `DatabaseEngine.MARIADB → DatabaseProtocol.MYSQL` is the only relational
  mapping. There is no pair for CQL or OpenSearch
  (`runtime_database_vocab.py:122–126`).
- `RuntimeControlInterface` (`runtime_mounts.py:170`) has **no id field**.
  `RuntimeConfiguration.local_control_interfaces` holds it with no name
  (`runtime_configuration.py:357`).
- `RuntimeApplicationRoute` (`runtime_application.py:263`) has no upstream or
  origin field.
- `RuntimeIdentityRelationshipKind` is only `member_of | trusts |
  federates_with` (`runtime_directory_identity.py:98–104`).
  `RuntimeIdentityPolicyKind` is a closed enum.
- `SshServerConfig` (`runtime_ssh_server.py:303`) breaks the `Runtime*`
  class-name rule. `runtime_configuration.py:358–359` has the twin of the
  `process` scalar and the `processes` list. `runtime_mail_service.py:111–128`
  uses validators that are free functions at module level. This is the
  `#442` outlier.
- The registry shape is `RuntimeServiceFamily(collection_name, id_field,
  child_refs)` (`_runtime_service_families.py:33–40`).

---

## 3. The remaining containers and their defining logical state

| Container | Defining logical state (beyond transport) | Closest existing surface — adequate? | Resolving surface |
|---|---|---|---|
| `wazuh.indexer` | cluster identity/node-roles/master election; indices w/ shard·replica geometry; templates+aliases; field mappings; ISM lifecycle; ingest pipelines; engine plugins; transport-TLS+snapshot repos; **security-plugin RBAC** | `database_services` — **No** (relational shape, no shard/RF/role-mapping); `security_monitoring_managers` — No (storage tier ≠ manager) | `datastore_services` (search_index) + `app_authorization` (storage tier) |
| `thehive-es` | same OpenSearch shape; `xpack.security.enabled=false` (observable absence); ILM policies | as above | `datastore_services` (search_index) |
| `shuffle-opensearch` | single-node OpenSearch; `SKIPSSL_VERIFY=true`; admin RBAC | as above | `datastore_services` (search_index) + `app_authorization` |
| `wazuh.dashboard` | `.kibana` saved-object content graph w/ typed references; in-app RBAC (45 roles/6 users); tenants; default route + registered apps + **upstream API/data-source bindings** | `applications` — **No** (inbound routes only); `identity_authorities` — No (no wire protocol); `directory_identity` — No | `platform_applications` (analytics_dashboard) + `app_authorization` (presentation) + `RelationshipProxyUpstream`/`upstream_bindings` |
| `wazuh-sidecar-db` | tail `/logs/pg_log/...` as syslog → ship `wazuh.manager:1514`/enroll `:1515`; client_buffer (queue 5000/eps 500/aes) | `filesystem`+`processes`+`service_units` — **No** (attest existence only) | `forwarding_agents` (log_forwarder) + `RelationshipForwardingEdge` |
| `wazuh-sidecar-suricata` | tail `/logs/eve.json` as json → same manager binding | as above | `forwarding_agents` (log_forwarder) + `RelationshipForwardingEdge` |
| `misp-suricata-sync` | pull MISP (tag `aptl:enforce`) → IOC→rule transform (SID_BASE 99000000) → write `misp-iocs.rules` → reload Suricata socket; 300s cadence | `network_detection.RuleSource.generated_by` — **No** (consumed, not producer); `service_units.TIMER` — No (systemd-scoped lifecycle only) | `forwarding_agents` (content_sync) + `scheduled_jobs` (cadence) + `RelationshipForwardingEdge` |
| `suricata` (standalone) | engine/parsers/rule_sources/output_streams/control_channels/network_sets/capture posture | `network_detection_engines` + `network_sensors` — **Yes** | **Confirmation-fold** (no new surface) |
| `misp` | feeds; taxonomies/galaxies/warninglists/noticelists/object-templates; sharing-groups + distribution lattice; orgs/users/roles/api-keys; Resque queues + scheduled jobs + ZMQ pub | `security_monitoring.content_sets` — **No** (one opaque THREAT_INTEL kind); `identity_authorities` — partial (RBAC only) | `platform_applications` (threat_intel) + `app_authorization` + `scheduled_jobs` |
| `misp-redis` | 16 numbered logical DBs; keyspace datatype census; RDB/AOF persistence; eviction policy; ACL users; pub/sub + queues/streams | `database_services` (engine=redis) — **No** (relational body: Database→Schema→Table) | `datastore_services` (key_value) + `app_authorization` (redis_acl) |
| `misp-db` | mariadb 10.11; misp DB + 103 tables; host-scoped roles/grants; provenance settings | `database_services` — **Yes** (genuine relational engine) | **Confirmation-fold** (relational fold to datastore deferred) |
| `thehive` | orgs+sharing; profiles/permission catalog; users/api-keys; custom fields + case/alert/observable templates; analyzer/responder + webhook wiring; storage-backend edges | `applications` — No; `identity_authorities` — No; none for templates | `platform_applications` (case_management) + `app_authorization` + `RelationshipServiceIntegration` |
| `thehive-cassandra` | cluster/ring (DC/rack/partitioner/native-protocol/tokens); keyspaces w/ replication strategy+RF; column-families; `system_auth` RBAC (superuser) | `database_services` — **No** (no engine/protocol member, no RF/ring/keyspace) | `datastore_services` (wide_column) + `app_authorization` (cql_resource) |
| `shuffle-frontend` | nginx `proxy_pass → shuffle-backend:5001`; SPA serve; body limit; SOAR mgmt API surface | `applications.RuntimeApplicationRoute` — **No** (no upstream field) | `platform_applications` (soar) + `RelationshipProxyUpstream` + `RuntimeApplicationRoute.upstream_target` |
| `shuffle-orborus` | docker.sock rw spawn authority; `SHUFFLE_WORKER_IMAGE`; API 1.44; org/env scope; lifecycle; 550 realized children | `RuntimeControlInterface` — **No** (socket shell, not authority); `applications` — No | `orchestration_authorities` + `platform_applications` (soar) |
| `cortex` | analyzer/responder engine identity; orgs/users/api-keys; analyzer/responder catalog; job-execution model + rate-limits; docker.sock spawn authority; TheHive→Cortex edge | `security_monitoring` — No (wrong kind); `software`/`identity` — No | `platform_applications` (analyzer_engine) + `app_authorization` + `orchestration_authorities` + `RelationshipServiceIntegration` |

`shuffle-backend` and the in-process `wazuh-agent` targets (ADR-020) occur
again in `orchestration_authorities`, `forwarding_agents`, and the
relationship subtypes. `aptl-web-api` (`docker-compose.yml:1248`) is a fourth
holder of docker.sock. The verdict requires that the coverage of
`orchestration_authorities` include it.

---

## 4. Gap inventory

Each confirmed or revised gap below states these items:

- What you cannot type.
- Why the closest current surface is not sufficient, with exact fields.
- The justification for parity depth.
- Anchors in primary literature.

The report includes the revisions that the verdicts require.

### 4.1 Datastore tier (OSC-01…09, MISP-DSS-01, GAP-WIDECOLUMN-DATASTORE)

**What cannot be typed.** These facts have no type today:

- Cluster identity, the membership of node roles, and master election
  (`_cat/nodes` `dimr`, `node.role 'cdfhilmrstw' master '*'`).
- Indices with shard and replica geometry, health, and time-rolling patterns
  (`pri=3 rep=0`, `wazuh-alerts-4.x-2026.05.30`).
- Composable templates and write-index aliases (`composed_of`,
  `.kibana → .kibana_1`).
- Field mappings (`index.mapping.total_fields.limit=10000`).
- ISM and ILM lifecycle phases.
- Ordered ingest pipelines.
- Plugins inside the engine (18 at 2.19.1.0).
- Scoped settings, transport mTLS inside the cluster, and snapshot
  repositories. `_snapshot {}` is an absence that you can observe.
- Cassandra keyspaces with `SimpleStrategy/NetworkTopologyStrategy`, the
  replication factor, the map of factors for each DC, and the ownership of
  the ring, the partitioner, and the tokens.
- The 16 numbered logical DBs of Redis, the census of keyspace datatypes, the
  RDB save points `3600 1 300 100 60 10000`, AOF off,
  `maxmemory-policy=noeviction`, pub/sub channels, and streams.

**Why existing surfaces are insufficient.** `runtime.database_services` is
relational at its core:

- `DatabaseObjectType` is **closed to `database | schema | table`**
  (`runtime_database_vocab.py:89–94`).
- The mandatory nesting `Database → DatabaseSchema → DatabaseTable` has no
  equivalent for a keyspace, which has no schema layer. It also has none for
  an index that is sharded, replicated, and time-rolling, or for a numbered
  Redis logical DB.
- `DatabaseGrant` targets only those three object types. It never targets
  `index_pattern`, `key_pattern`, `keyspace`, or `command_category`.
- There is no field for `replication_factor`, shard and replica geometry,
  node roles, persistence and eviction, ring topology, or role mappings.
- `DatabaseEngine.REDIS` exists as a member. But it resolves to a relational
  body.

`security_monitoring_managers` is the wrong domain. The indexer is the storage
tier *behind* Wazuh. It is not the manager.

**Parity-depth justification.** Indices and shards are the primary objects of
a search cluster. They have the same function as databases and tables in the
relational family.

The replication strategy and the factor *are* the essence
of the engineering of a wide-column store. Each non-relational store that goes
into the relational family silently loses a defining fact. This can be the
availability fact (RF), the topology of node roles, or the posture of
persistence and eviction. That is the exact shallow encoding that the parity
gate forbids.

**Primary-literature anchors.**

- Codd, *A Relational Model of Data*, CACM 13(6) 1970, and ISO/IEC 9075 SQL.
  These set the relational boundary exactly. Thus they *prove* that
  non-relational shapes are outside it.
- Zobel & Moffat, *Inverted Files for Text Search Engines*, ACM CSUR 38(2)
  2006, and Ongaro & Ousterhout (Raft), USENIX ATC 2014. These give the
  shard model of an inverted index and the topology with an elected
  coordinator.
- Lakshman & Malik, *Cassandra*, ACM SIGOPS OSR 44(2) 2010, and DeCandia et al., *Dynamo*, SOSP 2007. Also Chang et al., *Bigtable*, OSDI 2006, and Gilbert & Lynch 2002 (CAP). These give the RF and consistency of wide-column stores.
- The Redis references for RESP3, ACL, persistence, and eviction, and OASIS
  AMQP 1.0 (ISO/IEC 19464:2014). These give the primitives of key-value
  stores and brokers.
- NIST SP 800-92, SP 800-53 AU-11/CP-9, and SP 800-209. These give retention,
  snapshots, and storage hardening.
- RFC 8446 and RFC 5280. These give mTLS inside the cluster.

### 4.2 Platform-application tier (ADASH-1…4, TIP-001…004, GAP-IR-CASEMGMT-PLATFORM, CORTEX-001…004, SOAR-WORKFLOW-PLATFORM)

**What cannot be typed.** These facts have no type today:

- The `.kibana` saved-object graph of the dashboard. It has typed kinds:
  index-pattern, visualization, dashboard, search, and config. It has stable
  IDs. It has **typed references between objects**, such as visualization to
  index-pattern.
- The MISP TI corpora as *structured* vocabularies:
  - Feeds with provider, url, `source_format`, `input_source`, and
    distribution.
  - 165 taxonomies with namespace and exclusive trees.
  - 112 galaxies with `GalaxyCluster` knowledge graphs and typed
    `uses/similar/subtechnique-of` relations.
  - 122 warninglists with `match_type=string|substring|hostname|cidr|regex`.
  - The attribute schemas of object templates.
- The distribution lattice of 5 levels, and sharing groups.
- Organizations and tenants.
- SOAR workflows, the app catalog, triggers, and environments.
- The Cortex catalog of analyzers and responders. This includes the datatype
  scope, the runner (docker or process), and the kind. It also includes the
  job-execution model and the rate limits.
- Outbound bindings to upstream data sources. An example is the API host
  `1513629884013 → https://wazuh.manager:55000` in `wazuh.yml`.

**Why existing surfaces are insufficient.**

- `runtime.applications` types only the inbound HTTP routes that the
  application *serves*. It does not type the content graph, the tenants, or
  the upstream bindings. Also, the saved objects of the dashboard are in the
  `.kibana` OpenSearch index. They are not on the node filesystem.
- `identity_authorities` models a *directory authority with a wire protocol*:
  LDAP, AD, SAML, OIDC, or SCIM. Its `RuntimeIdentityRelationshipKind` is
  closed to `member_of | trusts | federates_with`
  (`runtime_directory_identity.py:98–104`). It cannot express a content graph
  of feeds, taxonomies, galaxies, or saved objects.
- `security_monitoring_managers.content_sets` is one opaque kind for
  `THREAT_INTEL` or a rule corpus. It has only `kind/format/file_count/loaded`.
  It cannot carry a taxonomy namespace tree, a galaxy-cluster graph with typed edges, or the match type of a warninglist. It also cannot carry a graph of saved-object references or a catalog of analyzer datatypes and runners.

To put a TI, SOAR, case, or dashboard platform there is a category error. A
platform for dissemination or automation is not a SIEM. The cohesion mandate
warns against this error.

**Parity-depth justification.** wazuh.manager got typed `content_sets` and
`detection_definitions` for its *defining* corpus, not filesystem dumps. These
corpora are equivalent defining corpora:

- The saved-object graph of the dashboard.
- The four MISP TI vocabularies.
- The SOAR workflow graph.
- The Cortex catalog of analyzers and responders.

They need the same depth of typed graph. The encoding is a **bounded parsed
manifest**. It parses the object graph, the typed references, the marking
references, and the evidence references. It never imports raw bodies. This is
the same as the precedent of the detection definitions.

The `require_profile_for_platform_kind` guard (§5.2) makes the failure mode of
an empty MISP impossible. The misp ledger documents that failure mode. In it,
orgs were forced into `identity_authorities`, and the TI corpora were "not
exercised". With the guard, `threat_intel` MUST have each of these items:

- At least 1 taxonomy with a namespace.
- At least 1 galaxy_cluster with typed relations.
- At least 1 warninglist with a match_type.
- At least 1 feed with a provider and a source_format.
- At least 1 sharing_group.

A generic, empty list of objects fails validation.

**Primary-literature anchors.**

- W3C RDF 1.1 and Angles & Gutierrez, *Survey of Graph Database Models*, ACM
  CSUR 2008. These give the typed graph of references between objects.
- OASIS STIX 2.1 and TAXII 2.1, the MISP core data model (taxonomies,
  galaxies, warninglists, feeds, and sharing groups), FIRST TLP 2.0, MITRE
  ATT&CK, NIST SP 800-150, and ISO/IEC 27010. These give the TI corpora and
  the releasability lattice.
- NIST SP 800-61r2/r3. This gives case management and the course of action of
  analyzers and responders.
- OASIS CACAO v2.0 and OpenC2. These give the vocabulary of SOAR workflows and
  actions. This surface uses them again for the *graph structure* of
  workflows. It adds the node-scoped *runtime inventory*, which CACAO does not
  give.
- NIST SP 800-92 and ISO/IEC/IEEE 42010. These give the tier of presentation
  over storage, and typed component bindings.
- RFC 9110 and RFC 7239. These give the difference between inbound routes and
  outbound upstreams.
- RFC 6749. This gives bearer principals with API keys.

### 4.3 Application-internal RBAC (OSC-07, ADASH-2/3, CORTEX-002, + RBAC facets of TIP/MISP/Cassandra/Redis/TheHive)

**What cannot be typed.** These facts have no type today:

- Principals inside the application, in the user DB of the plugin or the
  application:
  - OpenSearch `internal_users` admin, kibanaserver, and logstash, with bcrypt
    hashes, `backend_roles`, and reserved and hidden flags.
  - Cassandra `system_auth.roles` with superuser.
  - The Redis ACL `user default on ~* &* +@all`.
  - MISP orgs, users, roles, and API keys.
  - Cortex and TheHive org users, API-key principals, and profiles.
- Roles with **permission sets for index patterns, CQL resources, key
  patterns, and application resources**.
- Role mappings keyed on backend roles, users, hosts, and DNs.
- Dashboard tenants.
- The posture of authentication: enabled or disabled.

**Why existing surfaces are insufficient.**

- `runtime.identity` is the OS `/etc` passwd, group, and sudo data. These
  principals are not OS users.
- In `runtime.identity_authorities`, `RuntimeIdentityRelationship` has only
  `member_of/trusts/federates_with`. `RuntimeIdentityPolicyKind` is closed.
  **There is no `permission_grant` scoped to a resource (role → action →
  resource_pattern).** Also, the surface needs a wire protocol, and these
  embedded stores do not have one.
- `DatabaseGrant.object_type` is the closed enum `database | schema | table`.
  It cannot express the scopes `index_pattern`, `cql_resource`, `redis_acl`,
  or `app_resource`.

None of these surfaces fits.

**Parity-depth justification.** This is the gap with **the most occurrences in
the full inventory, at more than 8 sites**. It is a full RBAC authorization
subsystem. It is the logical state of each store and platform that is most
important for security.

A type for each application would give about 8
different one-off RBAC models. That is the textbook `#439` fork. The gap is
**orthogonal to** the datastore shape and to the platform shape. Thus the
analysis extracts it once as a primitive that other surfaces refer to.

**Primary-literature anchors.**

- Ferraiolo & Kuhn RBAC (NIST 1992).
- Sandhu et al. RBAC96 (IEEE Computer 29(2) 1996).
- ANSI INCITS 359-2004. This gives users → roles → permissions, the role
  hierarchy, and SoD. **The `permission_grant` scoped to a resource is the
  defining difference.** `identity_authorities` omits it on purpose.
- NIST SP 800-162 ABAC and SP 800-178. These give resource scoping and role
  mapping by attributes.
- Saltzer & Schroeder, Proc. IEEE 63(9) 1975. This gives the protection split
  between subject and object.
- Bell & LaPadula MTR-2997 1976, Sandhu, *Lattice-Based Access Control*, IEEE
  Computer 26(11) 1993, and NIST SP 800-145. These give tenant isolation.
- RFC 5280. This gives the certificate principals admin_dn and nodes_dn.
- RFC 6749/7617. These give API-key principals and password principals.

### 4.4 Forwarder / intel-sync agents (GAP-SIDECAR-FORWARDER, GAP-INTEL-SYNC-PIPELINE)

**What cannot be typed.** These facts have no type today:

- The tuple on the agent side: source, transform, ship target, and buffer.
  This includes:
  - The tailed path and the `parse_format`: `/logs/eve.json` as json, and
    `/logs/pg_log/...` as syslog.
  - The ship target: `wazuh.manager:1514` for events and `:1515` for
    enrollment.
  - The `client_buffer`: queue 5000, eps 500, crypto aes, and
    time-reconnect 60.
- The intel-sync pipeline:
  - A MISP pull with the tag selector `aptl:enforce`.
  - A transform from IOC to rule with `SID_BASE=99000000`.
  - The output `misp-iocs.rules`.
  - A reload through the Suricata socket.

**Why existing surfaces are insufficient.**

- `RuntimeSecurityMonitoringManager.agents`
  (`runtime_security_monitoring.py:504–505`) is a *roster* of enrolled agents
  on the manager side: agent_id, name, status, address, node_ref, and
  group_refs. It has **no** tuple of source, transform, ship target, and
  buffer.
- `RuntimeNetworkDetectionRuleSource.generated_by`
  (`runtime_network_detection.py:215`) records the *consumed* source. It does
  not record the *producer* co-process.
- `filesystem`, `processes`, and `service_units` can only show that a file or
  a process exists. To import `ossec.conf` or `filebeat.yml` verbatim breaks
  the doctrine against the import of vendor configuration.

**Parity-depth justification.** wazuh.manager got a full family for the
*manager* half of the relationship between agent and manager. The forwarder is
the *agent* half, which has an equal place in the structure. It is also the
steady-state role that the lab copies most. The intel-sync co-process has the
**same** shape of source → transform → target, in the direction from intel to
content.

Thus it goes here as `agent_kind=content_sync`. It does not become a
third family. The analysis of patterns across groups asked if one general
forwarder includes both. It does.

**Primary-literature anchors.**

- RFC 5424 (Syslog), RFC 5425 (Syslog over TLS), RFC 6587 (Syslog over TCP),
  and RFC 3164 (BSD syslog parse). These give the tuple of source, format, and
  transport.
- NIST SP 800-92. This gives the tier of source, collector, and aggregator.
- NIST SP 800-137 (ISCM). This gives the forwarding posture as monitored
  state.
- STIX 2.1 and TAXII 2.1, NIST SP 800-150, Bianco (Pyramid of Pain), and MITRE
  ATT&CK. These give the intel pull source and the transform to detection.
- The Elastic Beats and Filebeat harvester, and the OpenTelemetry Logs chain
  of receiver, processor, and exporter. These are implementation lineage,
  *not* schema authority.

### 4.5 Orchestration authority, scheduled jobs, and typed edges

**Orchestration authority (SOAR-ORCH-AUTHORITY, CORTEX-005).**
`RuntimeControlInterface` (`runtime_mounts.py:170`) types the docker.sock as a
read-write unix socket that is present. This is the **shell**. But it has no
field for what the holder can *do*. An example is to spawn image X into scope
Y under policy Z. You cannot type the spawn contract. The spawn contract has
these items:

- `SHUFFLE_WORKER_IMAGE` and API 1.44.
- The org and env scope.
- The lifecycle.
- 550 realized children.
- A privilege that is equal to host root.

Also, `RuntimeControlInterface` has **no id field** that a reference can point
to. This blocks references. The reconciliation epic must fix it. Anchors: the OCI Runtime and Image Specs; the Kubernetes controller pattern; and NIST SP 800-190 (the trust boundary of the orchestrator). Also CIS Docker Benchmark 5.x; MITRE ATT&CK T1610/T1611; and Docker Engine API v1.44 (lineage).

**Scheduled jobs (MISP-DSS-02, TIP-004).** `service_units.ServiceUnitKind.TIMER`
has only the systemd lifecycle: load, active, enabled, exit_code, and
main_pid. Its structure is scoped to systemd. Thus you cannot encode an
ENTRYPOINT loop in a bare container. The adversarial verdict **reduced this
primitive to cadence and run state only**:

- `inputs/outputs/trigger_targets` are removed. They belong to the
  `forwarding_agent` that refers to the job. This prevents double encoding.
- The `event` schedule member is removed. Work that an event triggers is a
  trigger relationship. It is not a recurrence.
- The Resque `queue_role` facet is removed, because it has the shape of
  vendor configuration. MISP worker pools are modeled as `processes` and as
  `scheduled_jobs` for each worker.

Anchors: POSIX.1-2017 crontab; RFC 5545 (iCalendar RRULE); systemd.timer and
Kubernetes CronJob (lineage); and NIST SP 800-92/800-137 (the observability of
run state).

**Typed edges (GAP-FORWARDER-MANAGER-EDGE, CORTEX-006, PROXY-UPSTREAM-EDGE,
ADASH-4).** A generic `Relationship.properties: dict[str,str]` can state a
link. But it cannot validate the structure of these items: the classification
of the enrollment identity, enum sentinels, and the resolution of
cross-references. For the same reason, `RelationshipDatabaseAccess` and
`RelationshipMailAccess` got subtypes.

The resolution of their cross-references is in `validator.py:_verify_relationship_database_access`,
not in the class. Three subtypes carry the domain access detail.
`target_listener_role` **uses again** the current
`RuntimeSecurityMonitoringListenerRole` enum
(`runtime_security_monitoring.py:100–105`). It does not make a parallel
vocabulary. Anchors: the OASIS STIX 2.1 SRO; RFC 5424/5425/6587/3164; NIST SP 800-92 §4; and RFC 6749. Also RFC 9110 and RFC 7239; NIST SP 800-44; and the Kubernetes Ingress and Gateway API.

### 4.6 Rejected candidate-gaps (expressible today — confirmation-folds)

These records make the analysis more credible. They prove that the parity
lens also cuts **against too much construction**:

- **Suricata standalone IDS.** You *can express it today* with
  `network_detection_engines` and `network_sensors`. The first gives
  `RuntimeNetworkDetectionRuleSource.generated_by` and the `THREAT_INTEL`
  kind (`runtime_network_detection.py:89,215`), the `eve_json` output stream,
  the `rule_reload` control channel, and network sets. The second gives the
  capture posture. Its defining state *is* the state of a detection engine,
  typed field for field. **It is not a gap.**
- **`misp-db`.** You *can express it today* with `database_services`.
  `DatabaseEngine.MARIADB → DatabaseProtocol.MYSQL` applies
  (`runtime_database_vocab.py:28,123`). The tree of Database, Schema, Table,
  Role, Grant, and Settings fits a real relational engine. This is the exact
  opposite of the mismatch of Redis as relational. **It is not a gap.** The
  fold from relational to datastore is deferred as named coherence debt.
- **OS-local `/etc` users, groups, and sudo.** You *can express them today*
  with `runtime.identity` (`RuntimeLocalIdentityInventory`,
  `runtime_identity.py:193`). The RBAC *inside* MISP and TheHive is **not**
  this. It goes to `app_authorization`.
- **The transport tier** of each container: TLS listeners, HTTP routes, and
  env and TLS material. You *can express it today* with `service_listeners`,
  `applications`, and `runtime_configuration`. The gap is all that is *above*
  transport.

These records ship as a first-class artifact of "deliberate confirmation-folds
and non-gaps". The verdict puts it in a new subsection of `limitations.md`.
Each record has a justification field for field. Thus a reviewer cannot claim
too little coverage or too much construction.

Importantly, the MISP fold is
**conditional**. It covers only the OS identity and transport slices of MISP.
`platform_applications` and `app_authorization` cover the defining state of
MISP. Thus the fold is valid *only if* those sibling surfaces land.

---

## 5. Cohesive architecture

**Governing decision rule (applied to all cases):**

- The same **shape** of defining fact → one family with an open discriminator
  and a required profile for each class.
- A different shape → a peer family.
- A recurring fact that is orthogonal to each owning family → a shared
  primitive that others refer to. Other surfaces do not type it again.
- Access detail between nodes → a relationship subtype.
- A current family whose shape already agrees → a named fold. The fold is
  proven, not assumed.

### 5.1 `runtime.datastore_services` (RuntimeDatastoreService) — new family

**Structure sketch.** `RuntimeDatastoreService{ datastore_service_id
(require_symbol); service (same-node listener ref); engine (OPEN); data_model
(OPEN — reclassified per verdict:
search_index|wide_column|key_value|relational|unknown|other); protocol;
version; name }`. It has typed plural children. Each child has a `<noun>_id`:

- `cluster`: health, discovery_mode, partitioner, and
  native_protocol_version.
- `nodes[]`: roles and is_coordinator. Also engine_version, build_hash,
  build_type, heap_init_bytes, heap_max_bytes, and memory_locked. Also
  `plugins[]` {plugin_id/name/version} and `endpoints[]`
  {endpoint_id/role/protocol/address/port}. DSL-141 and ADR-058 added the
  engine provenance of nodes.
- `partitions[]`: kind index|keyspace|logical_db|column_family. Also
  shard_count, replica_count, replication_strategy, replication_factor,
  per_dc_factor_map, durable_writes, and datatype_census.
- `templates[]`, `aliases[]`, and `mappings[]` (a bounded manifest).
- `lifecycle_policies[]` and `ingest_pipelines[]`.
- `persistence`: rdb_save_points, aof, eviction, and maxmemory.
- `pubsub_channels[]` and `queues_streams[]`.
- `transport_security`.
- `backup_targets[]`. You can type an absence.
- `settings[]`: scope cluster|node|partition|engine, with provenance and
  classification.
- `authorization_ref → app_authorizations`. The RBAC is delegated and **not
  typed again**. A semantic validator enforces this. It asserts that there
  are no embedded user, role, or grant fields, and that the reference
  resolves.

**Guard.** The `require_profile_for_data_model` after-validator is **revised
for the open tail**:

- `search_index` REQUIRES `partitions[].kind=index` with shard and replica
  geometry.
- `key_value` REQUIRES `persistence`. It REJECTS the relational tree.
- `wide_column` REQUIRES `partitions[].kind=keyspace` with
  replication_strategy and the factor.
- `relational` REQUIRES the relational object tree. It REJECTS shards and RF.
- **`unknown` and `other` enforce no profile.** Thus the REJECT branch cannot
  crash.

`document` is removed. No observed container realizes it. A speculative, dead
vocabulary breaks the discipline of forbidden completion claims.

**Registry attachment.**
`RuntimeServiceFamily(collection_name="datastore_services",
id_field="datastore_service_id", child_refs=(...for every typed child
collection...))` in `_runtime_service_families.py`. It attaches
`Node.runtime.datastore_services`.

**Lineage (four-part).**

- *Direct SDL lineage:* Open Cyber Range SDL, CyRIS, KYPO, VSDL, and CRACK
  model deployable services. But they show no portable inventory of
  non-relational datastores. OpenRAE extends the ADR-029 `database_services`
  posture. That posture is node-scoped observed state, V&V of present versus
  absent, provenance settings with redacted secrets, and evidence references.
  OpenRAE extends it from a body that is only relational to a spine with the
  `data_model` discriminator. The verdict also requires that the epic
  **adds the missing `database_services` section to lineage.md**, which it
  claims as its anchor.
- *Primary standards:* Codd CACM 13(6) and ISO 9075; Zobel-Moffat and Raft; and Dynamo, Bigtable, Cassandra, and CAP. Also Redis RESP3, ACL, persistence, and eviction, and AMQP 1.0; NIST SP 800-92/53/209; and RFC 8446/5280.
- *Implementation precedents (lineage, not authority):* the OpenSearch and ES
  specifications for clusters, shards, and ISM; Cassandra CQL; the Redis
  docs; and Gormley & Tong.
- *Evidence-downstream:* `_cat/_cluster`, `cqlsh DESCRIBE`, and
  `CONFIG GET/INFO` as evidence_refs. Stable `<noun>_id` values are the
  OpenRAE identity. Native names are observed data.

**Anti-local-optimization rationale.** Search, wide-column, and key-value
stores share the skeleton of cluster → node → partition → settings. Only
`data_model` makes them different. One guarded spine is better than three
forked families.

The spine keeps the registry cohesive with four entries. It
does not fork the logic for clusters, settings, or redaction again. It pays
the cost of faithfulness with `require_profile_for_data_model`. Three forked
families would fork three conventions for IDs, settings, and redaction
again (`#439`).

### 5.2 `runtime.platform_applications` (RuntimePlatformApplication) — new family

**Structure sketch.** `RuntimePlatformApplication{ platform_application_id
(require_symbol); service; platform_kind (OPEN); product; version }`. It has
these shared children:

- `organizations[]` and `tenants[]`.
- `content_objects[]`. Its kind is OPEN: index_pattern, visualization,
  dashboard, feed, taxonomy, galaxy_cluster, warninglist, object_template,
  sharing_group, case_template, custom_field, analyzer, responder, workflow,
  or app. **It has only bounded typed attributes, `references[]`,
  `marking_refs[]`, and `evidence_refs[]`. Its structure allows no raw
  bodies.**
- `markings[]`. The scheme is tlp, pap, or distribution_level. It is
  **CLOSED** and comes from the shared vocabulary.
- `upstream_bindings[]`. The role is data_source, backend_api, sync_peer,
  index_backend, or cql_backend.
- `connectors[]`: analyzer_engine, responder, webhook, or notification, with
  enabled and credential_classification.
- `execution_policy` and `settings[]`.
- `authorization_ref → app_authorization`.

`runtime.applications` keeps the inbound HTTP routes. This family is the
internal domain, content, and tenancy state of the application, *above*
transport.

**Guard.** The verdict makes `require_profile_for_platform_kind` **concretely
enforceable**:

- `threat_intel` REQUIRES at least 1 taxonomy (namespace), at least 1 galaxy_cluster (typed relations), and at least 1 warninglist (match_type). It also REQUIRES at least 1 feed (provider and source_format) and at least 1 sharing_group.
- `soar` REQUIRES workflow content_objects.
- `analyzer_engine` REQUIRES the catalog of analyzers and responders, and an
  execution_policy.
- `case_management` REQUIRES case_template or custom_field.
- `analytics_dashboard` REQUIRES concrete saved-object content_objects:
  index_pattern, visualization, dashboard, or search, with `references[]` into
  `.kibana`. It **ALSO** requires `upstream_bindings` with the role
  index_backend or data_source.

The ADR must show a worked `wazuh.dashboard` example. The example must prove
that this captures content and tenancy state that `runtime.applications`
cannot capture. If not, `analytics_dashboard` goes out, and only the four
kinds with content ship.

**Lineage (four-part).**

- *Direct SDL lineage:* It copies the FORM of the
  `security_monitoring_managers` family. That form is a node-scoped typed
  inventory of a managed product, with components, identity records, content
  corpora, and bounded provenance settings. This family makes it general as a
  `platform_kind` spine.
- *Primary standards:* RDF 1.1 and Angles & Gutierrez. STIX 2.1 and TAXII 2.1, the MISP data model, TLP 2.0, ATT&CK, SP 800-150, and ISO 27010. SP 800-61r2/r3; CACAO v2.0 and OpenC2; SP 800-92 and ISO/IEC/IEEE 42010; and RFC 9110/7239/6749. **The boundary with CACAO is clear. CACAO is the graph
  structure of a playbook at authoring time. This surface is the node-scoped
  runtime inventory. It does not encode CACAO action or step graphs again as
  content.**
- *Implementation precedents:* OpenSearch Security and Kibana saved objects,
  MISP, TheHive and Cortex, and Shuffle.
- *Evidence-downstream:* `/_plugins/_security`, `/feeds`, `/taxonomies`,
  `/galaxies`, `/api/status`, and `.kibana` objects as evidence_refs. bcrypt
  hashes and API keys are redacted.

**Anti-local-optimization rationale.** Five product families would fork the
convention five times. ONE spine with `platform_kind` and the guard of the
required profile for each kind types the application cluster with the most
occurrences once. It also makes shallow encoding fail validation.

### 5.3 `runtime.app_authorizations` (RuntimeAppAuthorization) — shared primitive

**Structure sketch (revised per verdict).** `RuntimeAppAuthorization{
app_authorization_id (require_symbol); resource_vocabulary (OPEN, single
spine discriminator — `owner_kind` DROPPED, tier derived from the owning
reference); auth_enabled }`. It has these children:

- `principals[]`. The kind is OPEN, with unknown and other: user,
  service_account, api_key, or backend_role. It has reserved and hidden. Its
  `credential_classification` is redacted or operator_secret. **Raw bcrypt
  hashes, API keys, and passwords are omitted.**
- `roles[]`.
- `permission_grants[]`. `resource_kind` is the **one source of truth that an
  author can set**. `resource_vocabulary` is the *derived or declared* set
  that the guard validates against. This removes the duplicate taxonomy of
  two levels, which could otherwise drift.
- `role_mappings[]` and `tenants[]`.

Guard: `require_grants_for_resource_vocabulary`. Each declared member has at
least 1 matching grant. This primitive does **not** model a directory with a
wire protocol. That stays in `identity_authorities`.

**Lineage delta (mandated).** `identity_authorities` already cites
Ferraiolo/Kuhn, Sandhu RBAC96, and NIST ABAC (lineage.md:78–86) for the
separation of subjects, policies, and relationships. The new section must
state the boundary explicitly:

- `identity_authorities` is the directory subjects of a wire protocol, and
  their membership and trust edges. It has no grant scoped to a resource.
- `app_authorizations` is a store inside the application, with no wire
  protocol. **Its defining addition is the `permission_grant` scoped to a
  resource** (role → actions → resource_pattern). The anchors are the
  permission assignment of RBAC96 and ANSI INCITS 359, and the resource
  scoping of SP 800-162.

The tier comes from the spine that refers to it. Storage RBAC applies to
OpenSearch, Cassandra, and Redis. Presentation RBAC applies to the dashboard,
Cortex, Shuffle, and TheHive.

**Anti-local-optimization rationale.** It types the gap of more than 8 sites
exactly once, with one discriminator. This is more cohesive than principals
embedded in each spine. MISP orgs, users, roles, and API keys are **reconciled
here**. They are not split into `identity_authorities`.

### 5.4 `runtime.scheduled_jobs` (RuntimeScheduledJob) — shared primitive

**Structure sketch (hollowed per verdict).** `RuntimeScheduledJob{
scheduled_job_id (require_symbol); name; schedule{ kind
(interval|cron|calendar — `event` dropped), spec, enabled }; command_ref;
enabled; run_state{ last_run; next_run; last_result (OPEN:
success|failure|pending|unknown|other) } }`.
**`inputs`, `outputs`, `trigger_targets`, and `queue_role` are removed.** The
source, the transform, and the output belong to the `forwarding_agent` that
refers to the job.

Queue-pool concerns are modeled as `processes`. The report
frames it as a **shared primitive**. A shared primitive has a lower depth bar
than a domain family. The bar of the wazuh family applies to
`new_runtime_family`, not to `shared_primitive`.

**Lineage.** POSIX.1-2017 crontab and RFC 5545 RRULE give recurrence that does
not depend on a product. systemd.timer and Kubernetes CronJob are lineage, not
authority. SP 800-92/137 gives the observability of run state.
`validation.md` must document the boundary between the three surfaces
`scheduled_jobs`, `service_units`, and `forwarding_agents`. The gap IDs
MISP-DSS-02 and TIP-004 must be registered in the mapping ledgers of misp and
misp-suricata-sync before the family ships. This includes the creation of
the misp-suricata-sync inventory directory.

### 5.5 `runtime.forwarding_agents` (RuntimeForwardingAgent) — new family

**Structure sketch.** `RuntimeForwardingAgent{ forwarding_agent_id
(require_symbol); implementation (OPEN); agent_kind (OPEN — reclassified per
verdict: log_forwarder|content_sync|unknown|other); version }`. It has these
children:

- `sources[]`: kind tailed_path, api_pull, or queue; location; parse_format
  (OPEN); and selector.
- `transforms[]`: kind passthrough, parse, or ioc_to_rule; and
  sid_namespace.
- `ship_targets[]`: target_node_ref, target_service_ref, ingestion_port,
  enrollment_port, and protocol. The
  enrollment_identity_classification is redacted.
- `buffer_policy`.
- `reload_channels[]`. **These refer to the current `network_detection`
  `control_channel`. They do not make a parallel socket model. They are
  registered as `RelationshipForwardingEdge`.**
- `settings[]`.

A `scheduled_jobs` entry gives the cadence. Guard:
`require_profile_for_agent_kind`:

- log_forwarder REQUIRES buffer_policy and ship-target ports. It REJECTS
  sid_namespace.
- content_sync REQUIRES an api_pull source, an ioc_to_rule transform, and a
  reload_channel. It REJECTS buffer_policy and enrollment_port.

**Anti-local-optimization rationale.** This is the role that the lab copies
most. Log shipping and intel sync differ only by `agent_kind` and
`transform.kind`. One family for both prevents the second fork. It stays a
node-scoped *family*, because the agent is a node whose purpose is shipping.
It uses `scheduled_jobs` for the cadence and `RelationshipForwardingEdge` for
the trust edge between nodes.

### 5.6 `runtime.orchestration_authorities` (RuntimeOrchestrationAuthority) — shared primitive

**Structure sketch.** `RuntimeOrchestrationAuthority{
orchestration_authority_id (require_symbol); control_interface_ref →
RuntimeControlInterface (the docker.sock shell, referenced not duplicated);
engine (OPEN); engine_api_version; scope{ organization_ref; environment_name
}; spawn_templates[]{ template_id; image_ref; purpose }; lifecycle_policy{
timeout; cleanup; execution_timeout }; realized_children[]{ workload_id;
image_ref; count; evidence_ref }; privilege_class (OPEN) }`.

Guard: `require_profile_for_privilege_class`. A host_root_equivalent
authority MUST have a control_interface_ref that resolves to a read_write
docker.sock.

**Prerequisite (hard):** The reconciliation epic must add a `require_symbol`
ID to `RuntimeControlInterface`. It has none today
(`runtime_mounts.py:170`). Thus the reference has no stable target. Add
`aptl-web-api` (`docker-compose.yml:1248`) to the coverage. Anchors: OCI
Runtime and Image; the Kubernetes controller pattern; NIST SP 800-190; CIS
Docker Benchmark 5.x; ATT&CK T1610/T1611; and the Docker Engine API.

### 5.7 Relationship subtypes + route field extension

**Structure.** These subtypes and the field extension:

- `RelationshipForwardingEdge{ forwarder_ref; target_listener_role (REUSES
  `RuntimeSecurityMonitoringListenerRole`); enrollment_identity_ref
  (redacted); protocol; crypto_method; parse_format }`.
- `RelationshipServiceIntegration{ consumer_ref; engine_ref;
  integration_kind; auth_principal_ref (API-key principal in target
  `app_authorization`); enabled; direction }`.
- `RelationshipProxyUpstream{ route_ref; upstream_node_ref;
  upstream_service_ref; client_tls_terminated; origin_plaintext; body_limit
  }`.
- `RuntimeApplicationRoute.upstream_target{ target_node_ref; target_service;
  scheme; tls_terminated_here }`.

**Validation (mandated, contradicting the naive in-class claim).** The
resolution of cross-references is at the scenario level. Ship three
`validator.py:_verify_relationship_<forwarding|service_integration|proxy_upstream>`
methods.

They copy `_verify_relationship_database_access`. The entry point
of relationship verification at `validator.py:511` calls them. Validators in
the class only normalize enums. Add **executable agreement guards**:

- (a) The `forwarder_ref` and the target of a forwarding edge must agree with
  the ship target of the referenced `forwarding_agents`.
- (b) A route can have `upstream_target`, and a `RelationshipProxyUpstream`
  can refer to that `route_ref`. Then their shared fields must agree: the
  target node and service, and the TLS-termination boolean. This makes the
  claim "same fact, two scopes, not duplicated" *executable*, as `#439`
  requires.

`target_listener_role`, `integration_kind`, and `parse_format` are OPEN (with
unknown and other). `protocol`, `scheme`, and `direction` are CLOSED. RFC
5424/5425/6587/9110 fix them.

### 5.8 Named confirmation-folds

These folds add no new structure:

- Suricata (`network_detection_engines` and `network_sensors`).
- `misp-db` (the relational `database_services`).
  `RuntimeDatabaseService.validate_service` still enforces the relational
  profile. Thus misp-db cannot pass validation with too little data.
- OS-local identity (`runtime.identity`).
- The transport tier.

They ship as a first-class subsection of "deliberate confirmation-folds and
non-gaps" in `limitations.md`. Thus the gate provably cuts in both directions.

---

## 6. Convention reconciliation (#442 / #443 / #444)

**Enum-parse helper (#442) — factual correction first.** This is verified.
**Each `runtime_*.py` already uses `runtime_values.parse_runtime_enum_or_var`.**

It changes to lowercase and changes `-` to `_`. Only core modules that are not
runtime modules import `_base.parse_enum_or_var`, which only changes to
lowercase. Thus the enum-helper work of `#442` is *not* a runtime migration.
It is two items:

- (a) Each NEW surface uses `parse_runtime_enum_or_var`.
- (b) A lint asserts that no `runtime_*.py` goes back.

The old claim "migrate runtime_configuration/runtime_mounts" is removed.

**Validation wiring (#442).** Each NEW model wires validation in the class. It
uses `@field_validator(mode=before)` and `@model_validator(mode=after)`, which
one `validate_<noun>` method calls. An example is
`RuntimeDatabaseService.validate_service`. There are **no free functions**.

Reconcile the verified outlier. The helpers for duplicate local references in
`runtime_mail_service.py:111–128` move into
`RuntimeMailService.validate_service` as private methods. ADR-057 replaces the
old `_name_indicates_secret` omission path. New families ship
`validate_<noun>`. It calls the private `_reject_duplicate_*` helpers and the
`require_profile_for_<class>` guard.

**Required-profile guard (new invariant).** Each discriminated spine ships
`require_profile_for_<discriminator>`, tied to a discriminator enum. Thus
instances with too little data FAIL validation. This makes the claim "the
abstraction cannot silently encode a defining fact in a shallow form"
*executable*.

**Primary id naming (#443).** Each observed instance has `<noun>_id`, where
the noun is the singular noun of the top model:

- `datastore_service_id`, `platform_application_id`, and
  `app_authorization_id`.
- `scheduled_job_id`, `forwarding_agent_id`, and
  `orchestration_authority_id`.

Each child has `<child_noun>_id`. All use `require_symbol`. Reconcile the
verified fork of 3 styles (`database_service_id`, bare `service_id`, and
`manager_id`) to `<noun>_id`. The bare file and mail `service_id` get a
forward alias. A **separate** migration epic keeps `database_service_id`
behind a compatibility property. The registry `id_field` is the one source of
truth.

**Class naming (#443).** Each public model is `Runtime<Noun>` or
`Runtime<Noun><Child>`. Reconcile the verified violation: `SshServerConfig`
(`runtime_ssh_server.py:303`) → `RuntimeSshServer`. A runtime inventory class
has no `*Config` suffix.

**Module filename / container plurality / enum sentinels (#443).** These rules
apply:

- Each family is in `runtime_<family>.py`. Closed enums and maps go in
  `runtime_<family>_vocab.py` when the file has more than 600 lines, as
  ADR-015 requires.
- Each container field is plural. Reconcile the verified twin in
  `runtime_configuration.py:358–359` (the `process` scalar and the
  `processes` list). Remove the scalar and keep `processes`.
- The enum-sentinel rule: **an OPEN taxonomy has both `unknown` and `other`.
  A CLOSED protocol or structural vocabulary has neither.** The verdicts made
  these OPEN: `data_model`, `agent_kind`, `last_result`, `platform_kind`,
  `content_object.kind`, and `resource_kind`. These are CLOSED:
  `markings.scheme`, `schedule.kind`, `replication_strategy`, and fixed wire
  protocols.

**Explicit redaction (unified, ADR-057).** The shared
`runtime_values.enforce_observed_value_redaction()` helper enforces explicit
`redacted` and `operator_secret` classifications. It does this across the
runtime surfaces for observed values.

Name heuristics such as `name_indicates_secret()` only give advice. They must not make SDL scenario
values impossible to realize. Future families use the helper for explicit
classification again. They do not add again a secret-name omission for each
family.

**Registration (#440/#441) + executable cross-family invariant lint (#439).**
Each new family registers through `RuntimeServiceFamily(key, module,
collection_name (plural), id_field (<noun>_id), child_refs)`. Thus the
generation of qualified references and nested aliases works with no change.

The global uniqueness of `runtime_service_family_export_names()` must hold.
Node-scoped lists list their inner collections as `RuntimeReferenceChild`.
**One executable lint** examines each registered family. It asserts the full
invariant set:

- `Runtime*` names.
- `<noun>_id` with `require_symbol`.
- Plural containers of typed children.
- The open and closed enum-sentinel rule.
- `@model_validator(after)` wiring in the class, with no free functions.
- Only `parse_runtime_enum_or_var`.
- Registration in the registry, with child_refs.
- The shared secret-redaction helper.
- `require_profile_for_<discriminator>` on each spine.

**Doc set + single ADR template (#444).** Each new surface ships updates to
`docs/explain/sdl/{sections,validation,lineage,precedents,limitations}.md`. It
also ships one ADR on the one canonical adr-044 template. The lineage.md
section uses the established four-part style. Reconcile these items:

- Add `limitations.md` coverage for each shipped family that is not there
  now. This includes the **missing `database_services` lineage section**,
  which the datastore epic claims as its anchor.
- Move the two different ADR templates to the adr-044 form.
- Document the boundary between `scheduled_jobs`, `service_units`, and
  `forwarding_agents` in `validation.md`.

---

## 7. Cross-SDL coherence statement

After this work, **one small invariant set** can describe the full runtime
surface, old and new. An executable lint over each registered family enforces
it:

1. **Identity.** Each observed instance has `<noun>_id`, validated by
   `require_symbol`. It is concrete, with no `${var}`. Native engine and
   product IDs are observed *data*. They are never reference keys.
2. **Class & module.** Each public model is `Runtime<Noun>`. Each family is in
   `runtime_<family>.py`, with a `_vocab` sibling under the cap of 600 lines.
3. **Containers plural.** Each list of typed children is a plural field.
4. **Enum sentinels.** An open taxonomy has `unknown` and `other`. A closed
   vocabulary that a standard fixes has neither.
5. **Validation one way.** A `validate_<noun>` method with
   `@model_validator(after)` in the class calls the private
   `_reject_duplicate_*` helpers. There are no free functions.
   `parse_runtime_enum_or_var` is the only enum helper.
6. **Required-profile guard.** Each discriminated spine fails validation on an
   instance with too little data.
7. **Secrets.** There is one shared redaction helper. Settings, principals,
   and inputs with secret names omit raw values. They are classified
   `redacted` or `operator_secret`.
8. **Registry.** Each family registers through `_runtime_service_families.py`
   with `collection_name`, `id_field`, and `child_refs`. The uniqueness of
   export names holds.
9. **Decomposition.** The same fact shape → one guarded family. A different
   shape → a peer family. An orthogonal recurring fact → a shared primitive
   that others refer to. Detail between nodes → a relationship subtype. A
   current shape that agrees → a named fold.

This design can survive expert review, because the cohesion is **structural
and executable, not only an aim**:

- About 10 candidate one-off families become 2 guarded spines, 3 primitives,
  1 forwarder family, and 3 relationship subtypes.
- The gap with the most occurrences gets one type. This is the RBAC inside
  applications, at more than 8 sites.
- The `require_profile_for_<discriminator>` guards make too much abstraction
  *fail*. Redis as relational, MISP as counts, and SOAR as a list of objects
  cannot pass.
- The named folds prove that the gate is not applied too much.
- The `#442` narrative is corrected to the codebase as you can verify it.

The lint makes that claim of cohesion testable. It is not only stated.

---

## 8. Recommended issue + ADR slate

These are filed as OpenRAE expressivity issues, in the order of their
dependencies. Each ships its ADR (the adr-044 template) and the full
`docs/explain/sdl/{sections,validation,lineage,precedents,limitations}.md`
set.

| # | Issue (one per surface) | Motivating SCN-010 containers | Depends on | ADR + doc surfaces |
|---|---|---|---|---|
| **0a** | **Reconciliation prep**: add `require_symbol` id to `RuntimeControlInterface`; extract shared secret-redaction helper into `runtime_values`; ship the executable cross-family invariant lint scaffold | (cross-cutting) | — | ADR: shared-redaction + control-interface-id; updates `validation.md` |
| **0b** | **Shared TLP/PAP/distribution marking enum** (one closed enum in `runtime_values`, all consumers migrated in the *same* change) | misp, + security_monitoring/network_detection consumers | 0a | ADR: marking vocabulary; `sections`/`lineage` |
| **1** | **`runtime.app_authorizations`** shared RBAC primitive | wazuh.indexer, wazuh.dashboard, shuffle-opensearch, thehive-es, cortex, thehive, misp, misp-redis, thehive-cassandra, shuffle-frontend | 0a | ADR: app-internal RBAC; full set + `app_authorizations` vs `identity_authorities` vs `database_services` GRANT boundary in `validation.md` |
| **2** | **`runtime.datastore_services`** (+ back-fill `database_services` lineage section) | wazuh.indexer, thehive-es, shuffle-opensearch, misp-redis, thehive-cassandra | 1, 0a | ADR: datastore spine; full set incl. back-filled relational section |
| **3** | **`runtime.platform_applications`** | wazuh.dashboard, misp, thehive, cortex, shuffle-frontend | 1, 0b | ADR: platform spine; full set + CACAO/OpenC2 boundary in `lineage.md` |
| **4** | **`runtime.scheduled_jobs`** (cadence + run-state only; register MISP-DSS-02/TIP-004 in ledgers + create misp-suricata-sync inventory dir) | misp-suricata-sync, misp, wazuh.indexer, thehive-es | — | ADR: scheduled-job primitive; triple-boundary in `validation.md` |
| **5** | **`runtime.forwarding_agents`** | wazuh-sidecar-db, wazuh-sidecar-suricata, misp-suricata-sync, (in-process agents, manager filebeat) | 4 (composes), 1 (enrollment principals) | ADR: forwarder family; full set + agent/job/service-unit boundary |
| **6** | **`runtime.orchestration_authorities`** (add aptl-web-api) | shuffle-orborus, shuffle-backend, cortex | 0a (control-interface id) | ADR: orchestration authority; full set |
| **7** | **Relationship subtypes + `RuntimeApplicationRoute.upstream_target`** + three `validator.py:_verify_relationship_*` methods + agreement guards | wazuh-sidecars, cortex, thehive, shuffle-frontend, wazuh.dashboard | 1, 3, 5 | ADR: typed edges; extends `lineage.md:388–391` Relationship semantics |
| **8** | **Confirmation-folds + non-gaps doctrine** (`limitations.md` subsection; relational→datastore fold as named debt) | suricata, misp-db, misp/thehive (OS users), all (transport) | 2, 3 | No new ADR; `limitations.md`/`precedents.md` |
| **R** | **Convention-reconciliation epic(s)** (`#442`/`#443`/`#444`): mail validator refactor; `SshServerConfig`→`RuntimeSshServer`; id-field renames; `process`-twin removal; ADR-template migration; limitations back-fill | (existing forked families) | parallel | Touches >5 files outside new-family scope → **sequenced as its own PRs with a user consult before rename migrations** (review-standards.md) |

---

## 9. Residual risks & open questions

1. **Datastore-spine breadth.** One spine covers search, wide-column, and
   key-value stores. Thus it has optional child fields for specific engines.
   The `require_profile_for_data_model` guard and the open `engine` and
   `data_model` enums keep instances in shape. But reviewers must keep the
   table of required profiles for each data_model current. Document and graph stores can need a peer family in a future epic. This applies if their surface of optional fields becomes too large. (`document` is removed now, because no
   observed container realizes it.)
2. **Platform-spine breadth.** It depends on an OPEN `content_object.kind`.
   The `require_profile_for_platform_kind` guard forces the defining profile of
   each kind. But a domain can need structure that the open kind cannot
   express. Then it must add a typed sub-collection. The registry `child_refs`
   supports this without a new top-level family. The cap of 600 lines in
   ADR-015 can force sibling files for each kind. `analytics_dashboard` is the
   thinnest kind. It must survive its defense with a worked example, or it
   goes out.
3. **`app_authorization` `other` dumping-ground.** An unusual ABAC store can
   fit no declared member of `resource_vocabulary`.
   `require_grants_for_resource_vocabulary` forces matching grants. Each new
   member must ship grant validation. But the open `other` stays a seam to
   watch.
4. **Migration blast radius (>5 files).** These changes together go above the threshold of 5 files outside the scope. They are the relational fold, the id-field renames, and the `SshServerConfig` rename. They also include the removal of the process twin, the extraction of the secret token, and the mail refactor. They are
   sequenced as their own `#442`/`#443`/`#444` PRs. A **user consult comes
   before rename migrations**, because they can break current scenario
   references and fixtures.
5. **TLP/PAP marking fork.** The shared marking enum touches 5 families. It
   MUST land with each consumer migrated in the *same* change. If not, it
   becomes a new fork.
6. **Double-encoding boundaries.** Two boundaries need care: `scheduled_jobs`
   versus `service_units` versus `forwarding_agents`, and the route
   `upstream_target` versus `RelationshipProxyUpstream`. `validation.md` must
   document them, *and* the executable agreement guards must hold them. If
   not, the same fact is encoded two times.
7. **`control_interface_ref` integrity.** The link from orchestration to the
   control interface crosses the `runtime_mounts` boundary. The registry does
   not resolve this boundary natively. The `RuntimeControlInterface` ID (issue
   0a) is a hard prerequisite. A semantic validator must assert that the
   reference resolves.
8. **CACAO reuse-vs-new.** The lineage section must state the boundary
   clearly. The workflow content object is runtime inventory. CACAO is
   scenario authoring. If the boundary is not clear, a reviewer sees
   duplication.
9. **SDL bloat.** `techvault.sdl.yaml` already has 514k lines. Very large
   corpora of saved objects, detection definitions, or taxonomies MUST stay
   bounded manifests. A bounded manifest has counts, a bounded typed sample,
   and evidence_refs, as the established precedent requires.

**Open questions for the user.**

- (a) Confirm the gate of the rename-migration consult before the renames of
  id fields and classes.
- (b) Confirm if `analytics_dashboard` ships as a platform_kind, with the
  mandated defense by a worked wazuh.dashboard example. The alternative is to
  fold it out and keep the four kinds with content.
- (c) Confirm the timeline of the deferred fold from relational to
  `datastore_services`. While `database_services` and `datastore_services`
  both exist, this is named coherence debt.

Key source paths (all absolute):
- `implementations/python/packages/raes/runtime_database_vocab.py` (closed `DatabaseObjectType`, REDIS/MARIADB enums)
- `implementations/python/packages/raes/runtime_mounts.py` (`RuntimeControlInterface`, no id)
- `implementations/python/packages/raes/runtime_application.py` (`RuntimeApplicationRoute`, no upstream)
- `implementations/python/packages/raes/runtime_directory_identity.py` (relationship kinds, policy kind)
- `implementations/python/packages/raes/runtime_security_monitoring.py` (listener roles, agent roster)
- `implementations/python/packages/raes/_runtime_service_families.py` (registry shape)
- `implementations/python/packages/raes/runtime_ssh_server.py:303`, `runtime_configuration.py:358-359`, `runtime_mail_service.py:111-128` (reconciliation targets)
