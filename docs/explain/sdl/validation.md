# SDL semantic validation

The semantic validator (`raes.validator.SemanticValidator`) runs the named set
of semantic passes. It runs them after the Pydantic structural validation. It
collects all errors. It does not stop at the first error. Thus authors see all
problems at the same time.

The [coding standards](../reference/coding-standards.md) of the repository
make this layer mainly an `FM1` and `FM2` surface. This layer enforces static
semantic invariants. Examples are the resolution of cross-references,
ambiguity, uniqueness, reachability, and graph constraints that fail closed.
These invariants must stay aligned with the contracts of the runtime compiler
and the planner. They must not become an interpretation of the SDL that only
the validator has.

## Validation passes

### OCR-ancestry SDL passes

The algorithms of these checks come from OCR v0.21.2 `Scenario::formalize()`,
with translation. The revision is `fe83e8281fc4b954967fbaa5a0d099007ddcb06c`.
OpenRAE validators govern the current behavior. OpenRAE does not claim that it
is compatible with the OCR implementation.

| Pass | What It Checks |
|------|----------------|
| `verify_nodes` | Features, conditions and injects referenced by nodes exist in their respective sections. Role names on feature/condition/inject assignments must match declared node `roles`. Node names ≤ 35 characters. |
| `verify_infrastructure` | Every infrastructure entry has a matching node. Links reference existing switch/network entries. Dependencies reference existing infrastructure entries. Switch nodes cannot have count > 1, and nodes with conditions cannot scale above 1. Complex property IPs must be valid IPs within the linked switch's CIDR. ACL `from_net` and `to_net` references are each checked and must resolve to switch/network entries. |
| `verify_features` | Dependency references exist. **Dependency cycle detection** via topological sort. |
| `verify_conditions` | (Structural: command+interval XOR source — enforced by Pydantic) |
| `verify_entities` | Event references on entities (including nested) exist. |
| `verify_injects` | Paired `from_entity` and `to_entities`, when supplied, reference existing (possibly nested) entities. |
| `verify_events` | Precondition assertion and inject references resolve. |
| `verify_scripts` | Event references exist. Event times within script start/end bounds. |
| `verify_stories` | Script references exist. |
| `verify_roles` | Entity references in node roles resolve to flattened entity names. |

[ADR-073](../../decisions/adrs/adr-073-scoring-reward-language-scope.md)
removed the old passes of the scoring pipeline. These passes were
`verify_metrics`, `verify_evaluations`, `verify_tlos`, `verify_goals`, and the
internal `_verify_assessment_pipeline` check. The ADR removed them with the
`metrics`, `evaluations`, `tlos`, and `goals` sections. The validation error
"references undefined metric/evaluation/TLO/goal" does not exist now.

`conditions` declare executable probes. Objective success refers to invariant
and postcondition assertions over propositions. Event preconditions use
precondition assertions. A declared probe does not make its result true.

### Extension passes

Structural ingress rejects the historical classification fields with
`sdl.classification-migration-required`. External authored assertions use the
separate admission of concept bindings. They do not use native validation
passes for vulnerabilities or behavior. See the
[migration guide](../../migration/external-classifications.md).

| Pass | What It Checks |
|------|----------------|
| `verify_content` | Content targets reference existing compute nodes. |
| `verify_accounts` | Account nodes reference existing compute nodes. |
| `verify_relationships` | Source and target resolve to any named element in any section. These include variables, relationships, content item names, named service bindings, and runtime service listener refs. They also include runtime identity-authority refs, runtime DNS refs, and runtime network-sensor refs. Runtime network detection-engine refs, runtime security-monitoring manager refs, and named ACL rules are also included. Ambiguous bare refs are rejected with qualified alternatives. |
| `verify_relationship_forwarding_edges` | A relationship `forwarding_edge` resolves `forwarder_ref` to a unique node-hosted or scenario-level runtime forwarding agent; the edge `target_listener_role`/`protocol` must agree with at least one of that agent's ship targets. |
| `verify_relationship_service_integrations` | A relationship `service_integration` resolves `consumer_ref`/`engine_ref` to platform applications and `auth_principal_ref` to a principal in the engine application's referenced authorization store when `authorization_ref` is set. |
| `verify_relationship_proxy_upstreams` | A relationship `proxy_upstream` resolves `route_ref` to an application route and the upstream node/service refs. Route-level `upstream_target` refs resolve the same way. When both scopes carry shared target node, target service, and TLS-termination facts, they must agree. |
| `verify_runtime_service_listeners` | Runtime service listeners resolve optional same-node service refs, process refs, and host-published port correlations. Supplied concrete service/listener port or protocol values must match; missing and open values defer agreement. |
| `verify_runtime_identity_authorities` | Runtime identity-authority services resolve to same-node service bindings. Local relationship and policy refs resolve within the owning authority across authority, service, subject, policy, and relationship stable ids. |
| `verify_runtime_dns_services` | Runtime DNS services resolve to same-node service bindings. Configuration, log, and zone-file refs resolve to observed runtime filesystem entries when the node has file inventory. |
| `verify_runtime_network_sensors` | Runtime network sensors name monitored networks that resolve to switch-backed infrastructure entries. When runtime endpoint inventory exists on the node, they also resolve to same-node network endpoint attachments. Configuration, log, and evidence refs resolve to observed runtime filesystem entries when the node has file inventory. |
| `verify_runtime_network_detection_engines` | Runtime network detection engines resolve optional same-node sensor refs, network-set refs, control-channel service refs, and filesystem-backed configuration/log/evidence/rule/output/control paths. |
| `verify_runtime_security_monitoring_managers` | Runtime security-monitoring managers and listeners resolve to same-node service bindings. Manager/group/content/detection/setting file refs resolve to observed runtime filesystem entries when the node has file inventory. Agent group member refs, agent group refs, setting component refs, detection content-set refs, and detection correlation refs resolve inside the owning manager. Detection source artifact refs and target refs resolve through the generic named-ref index. |
| `verify_runtime_app_authorizations` | Runtime application-internal RBAC stores resolve `permission_grants` and `role_mappings` `role_ref` values to roles declared within the same authorization (authorization-local role-permission and user-role assignment integrity). |
| `verify_runtime_datastore_services` | Runtime datastore services resolve a supplied owning transport `service` to a same-node service binding, and a non-empty, non-variable `authorization_ref` to an `app_authorization` declared on the same node. Partial descriptions are valid; supplied partition contradictions, identities and manifest references remain checked. |
| `verify_runtime_platform_applications` | Runtime platform applications resolve their owning transport `service` to a same-node service binding. They resolve a non-empty, non-variable `authorization_ref` to a same-node `app_authorization`. They resolve legacy content-object `references` to sibling `content_object_id` values, and `marking_refs` to sibling `marking_id` values. Provider-neutral capabilities are independently declared, carry stable application-local ids, and may be targeted by qualified refs. Neither the deprecated `platform_kind` nor legacy content presence implies a capability or configuration completeness. |
| `verify_runtime_forwarding_agents` | Runtime forwarding agents resolve each `ship_target`'s `target_node_ref`, when concrete, to a defined node, and a concrete `target_service_ref` to a service on the referenced node (or, for node-hosted agents only, on the owning node). Scenario-level forwarding agents require `target_node_ref` when `target_service_ref` is concrete, and `forwarding_agent_id` values are unique across node-hosted and scenario-level registries. Kind does not require an IOC/reload or buffering recipe; partial and composed pipelines remain valid. |
| `verify_runtime_orchestration_authorities` | Runtime orchestration authorities resolve a non-empty, non-variable `control_interface_ref` to a `RuntimeControlInterface` declared in the same node's `runtime.local_control_interfaces` (by `control_interface_id`). Omitted interface knowledge is valid. A privilege class or Docker-socket filename does not establish effective authority; selected operations require independent support, prerequisites and authorization. |
| `verify_runtime_mail_services` | Runtime mail services and listeners resolve optional same-node `Node.services` refs. Listener component refs, mailbox domain/store refs, alias target refs, routing source/target refs, and setting component refs resolve inside the owning mail service. Mailbox account refs resolve to top-level accounts, and local-user refs resolve to `runtime.local_identity` when present. Setting source paths resolve to observed runtime filesystem entries when the node has file inventory. |
| `verify_relationship_mail_access` | A relationship with `mail_access` must target a runtime mail service. Concrete `listener_ref`, `mailbox_ref`, and `domain_ref` values resolve within that target service, while protocol, auth-mechanism, and TLS-mode fields are structurally normalized by the `RelationshipMailAccess` model. |
| `verify_agents` | Entity references resolve. Starting accounts and initial-knowledge accounts exist in accounts section. Allowed subnets and initial-knowledge subnets must resolve to switch-backed infrastructure entries. Initial-knowledge hosts must resolve to compute nodes. Initial-knowledge services exist in `nodes.*.services[].name`. Interactive-access targets resolve to compute nodes. Optional accounts resolve to the same compute node and participant starting accounts. Concrete target/channel pairs are unique per participant. |
| `verify_participant_behavior` | Agent action refs resolve to declared action contracts, and observation-boundary refs resolve to declared boundaries. Interaction targets resolve to eligible action targets, and shared-state refs resolve to resources or relationships. Effect target refs that name a declaration name an eligible action target. Boundary view rules/transitions resolve to declared observable, hidden, or evidence refs. |
| `verify_objectives` | Independent `owner` (entity) and `assigned_participant` (agent) references resolve, with at least one required. Actions always resolve to global action contracts and, when assigned, must also be available to that participant. Targets resolve to eligible objective subjects (participants, organizations, resources, relationships, propositions, and assertions), including qualified service/ACL refs and section-qualified top-level refs. Ambiguous bare refs are rejected with qualified alternatives, and a ref that names only ineligible declarations is rejected with the refused purpose. Success criteria resolve to declared invariant/postcondition assertions. Optional windows share normalized analysis over stories/scripts/events/workflows/workflow-steps and fail closed on dangling or out-of-window refs. Objective dependencies must resolve and stay acyclic. |
| `verify_workflows` | Workflow `start` and every referenced step must exist. `objective`/`retry` steps must reference declared objectives. Predicate refs must resolve to declared precondition `assertions`/`objectives` (the scoring surfaces were removed per [ADR-073](../../decisions/adrs/adr-073-scoring-reward-language-scope.md)). Step-state refs must resolve to prior executable steps whose state is guaranteed to be known before the predicate runs. Workflow graphs must be acyclic and fully reachable from `start`. Parallel joins must be explicit barriers, and every explicit branch path must converge on the declared join. Branch-local state remains scoped until the join. Post-join predicates may inspect only branch steps guaranteed on every path within their branch before the join. |
| `verify_participant_outcomes` | Outcome interpretation source and target refs resolve for action contracts, objectives, and workflows. The SEM-215 `reward_signal` / `evaluation_result` interpretation layers remain a governed interpretation relation. They no longer bind to any SDL `evaluations` section ([ADR-073](../../decisions/adrs/adr-073-scoring-reward-language-scope.md)). Runtime conformance grounds emitted interpretation records in action results, event evidence, and participant episode history. |
| `verify_variables` | Checks that full-value `${var}` placeholders and embedded `${var}` tokens reference declared variables. Structural validation of variable declaration names, typed defaults, and `allowed_values` still happens in the model/schema layer. |

Pydantic structural validation also enforces rules local to the node model.
It does this before these semantic passes run. Switch nodes reject fields
that are only for compute nodes, including `runtime`. A switch can state such
a field only with its empty value: `null`, an empty string, or an empty
collection. Realization authority treats that value as an omitted field.

These path rules apply:

- Runtime mount paths, dependency-manifest paths, and software-component
  manifest paths must be absolute paths or variable references.
- These paths must also be absolute runtime paths or variable references:
  software-component `installed_paths`, filesystem inventory paths, masked
  paths and read-only paths of containers, and host and container paths of
  devices.
- Paths and bind sources of runtime local-control interfaces must be absolute
  paths, Windows named pipe endpoints, or variable references. A Windows named
  pipe endpoint requires `kind: named_pipe`.

Runtime software components must have stable, concrete `component_id` values.
Each value must be unique in the runtime block of the node. In the runtime
filesystem inventory, the UID, GID, and size fields are not negative. The mode
is stored as octal permission bits. Content digests must have the digest
algorithm and the value.

Some runtime values are classified as `redacted` or `operator_secret`. These
include mount sources and options, and the bind sources of local-control
interfaces. Such values must omit the raw value. The Python models and the
generated JSON Schemas both reject a raw value that is not empty for these
labels. This applies to each spelling that the value-normalization rules
accept, including enum spellings that differ in case or that use hyphens or
underscores. The structural field keys themselves use exact `snake_case` under
`sdl-yaml/v1`.

The runtime surfaces for observed values share the raw-value helper of
ADR-056 and ADR-057. Redacted and operator-secret classifications omit raw
values. ADR-057 replaces the earlier rule that omitted values because of their
names. A name with the shape of a credential does not reject a value by
itself. It does not require redaction.

The reason is that SDL runtime values are facts of the scenario realization.
[ADR-057](../../decisions/adrs/adr-057-runtime-secret-name-classifier-boundaries.md)
records the decision about what can be realized. These items can all be
recorded when they are facts of the synthetic scenario:

- Generated credentials, hashes, and key material.
- Weak fixture values.
- Public-key fingerprints.
- Working-directory variables such as `PWD`.
- Scalar metadata such as `secret_key_length`.

Authors still classify a value as `redacted` or `operator_secret` when they
deliberately keep it out of the authoritative SDL.

The optional `runtime.local_identity` inventory has its own model rules:

- A local user `username` and a local group `name` must not be empty.
- The user `uid` and `primary_gid`, and the group `gid`, are not negative.
- The user `home` and `shell`, when set, must be absolute paths or variable
  references.
- Local users are unique by `username`.
- Local groups are unique by `name` and by `gid`.
- Sudo rules are unique by principal and command scope.
- A sudo rule with `command_redacted: true` must omit its `commands` list.
  This keeps a command scope that is held back apart from a scope that is
  really empty.

The optional `runtime.identity_authorities` inventory also has model rules and
semantic rules:

- Authorities, services, subjects, policies, relationships, attributes, and
  settings use stable IDs or names that are not empty.
- Stable IDs must be unique across the reference namespace of the authority.
  It is not sufficient that they are unique in each child collection.
- The model rejects duplicate names of attributes and settings.
- The model normalizes the classifications of kinds, protocols, provenance,
  and values. These classifications have limits.
- The model requires explicit redaction classifications on attributes and
  settings.
- Authority services can refer only to services that the same node declares.
- References local to an authority resolve against all its stable IDs:
  `identity_authority_id`, `service_id`, `subject_id`, `policy_id`, and
  `relationship_id`.
- Provider names and external object identifiers are data. They are not
  reference keys.

The optional `runtime.dns_services` inventory has model rules and semantic
rules:

- DNS services, zones, and RRsets use stable IDs.
- Observed DNS names stay data. They are not changed to one case.
- DNS service IDs are unique in the runtime block of a node.
- Zone IDs are unique in a DNS service.
- RRset IDs, and the bindings of owner, class, and type, are unique in a zone.
- An RRset must have at least one record.
- TTL and type-code fields are integers with limits, or variables.
- `record_type: other` requires `type_code`.
- Typed RDATA must agree with the type of its RRset.
- Typed addresses of A and AAAA records are validated as IPv4 and IPv6.
- DNS settings can have scenario values, unless they are explicitly
  classified as redacted or operator-secret. Examples are TSIG, RNDC,
  password, token, and private-key settings.
- DNS services can refer only to services that the same node declares.
- File references under the DNS service and its zones are checked against
  `runtime.filesystem_inventory`, when that inventory is not empty.

The optional `runtime.network_sensors` inventory has model rules and semantic
rules:

- Network sensors use stable `network_sensor_id` values. Each value is unique
  in the runtime block of the node.
- Implementations, sensor kinds, monitoring postures, and capture modes are
  normalized from enums with limits. Full-value variables are allowed where
  the model permits them.
- `capture_interfaces` and `monitored_network_refs` reject duplicates.
- Each monitored network reference must resolve to a declared infrastructure
  entry that a switch backs.
- When the same node records `runtime.network.endpoints`, the monitored
  network must also be one of the observed endpoint attachments of that node.
- Configuration, log, and evidence references are absolute paths. They are
  checked against `runtime.filesystem_inventory`, when that inventory is not
  empty.

The optional `runtime.service_listeners` inventory has model rules and
semantic rules. Listener IDs are stable, concrete symbols. They are unique in
the runtime block of a node. A listener is a partial description.

Only `service_listener_id` is always required. An omitted address, interface, port,
protocol, or socket path stays omitted. The legacy protocol default of the
authored model is still `tcp`. But source rendering omits it when the author
did not give it. Instantiation provenance does not make that default into an
exact claim.

These rules apply to the endpoint facts:

- A known network transport must not set `socket_path`.
- A known Unix transport must not set a port, an address, or a bind
  interface.
- A transport that is not determined can have either kind of endpoint fact,
  but not both.
- Concrete address-family and scope fields must not contradict the supplied
  facts. Wildcard addresses use `scope: wildcard`. Loopback addresses cannot
  be `network_facing`. IP addresses that are not loopback cannot be
  `loopback_only`. Unix socket listeners use `local_socket` or `unknown`.

An optional `service` reference on the same node must resolve to
`Node.services[].name`. Supplied concrete listener port and protocol values
must each agree with the service. A missing value, a variable, `unknown`, and
`other` defer only their own comparison.

Optional `process_ref` values resolve
to `runtime.process` or `runtime.processes` by process name or PID. Each
optional `published_port_refs` entry still resolves to
`runtime.network.published_ports`. It resolves by host IP, host port,
container port, and protocol. Each supplied concrete listener field must agree
with the reference.

Partial model admission is not endpoint admission. Some backend operations
claim a usable listener. Some assessments of a complete report also do. These
must reject a selection that does not have the endpoint facts that the
operation needs. A record of a partial listener does not make any of these
items:

- A `Node.services` entry.
- A host publication.
- An ACL authorization.
- An observation or an evidence requirement.
- A retention obligation or an export permission.

The optional `runtime.mail_services` inventory has model rules and semantic
rules:

- Mail-service IDs are stable, concrete symbols. They are unique in the
  runtime block of a node.
- The IDs of components, listeners, domains, mailbox stores, mailboxes,
  aliases, routing rules, queues, and settings are unique in their
  collections. They are also unique across the reference namespace of the
  service.
- These values are normalized from enums with limits: mail protocols, listener roles, AUTH mechanisms, and TLS modes. Also the kinds of domains, mailboxes, stores, and queues, the mailbox status, the setting provenance, and the value classifications. Full-value variables are allowed.
- Settings with secrets must omit raw values. They must use redacted or
  operator-secret classifications.
- The `service` references of services and listeners resolve to transport
  bindings on the same node.
- References to components, domains, mailbox stores, mailboxes, aliases,
  routing, and settings resolve inside the owning mail service.
- Mailbox `account_ref` values resolve to top-level accounts.
- Mailbox `local_user_ref` values resolve to `runtime.local_identity` when
  local users are declared.
- Setting source paths are checked against `runtime.filesystem_inventory`,
  when that inventory is not empty.
- A top-level relationship with `mail_access` targets a runtime mail service.
  It resolves concrete listener, mailbox, and domain references inside that
  target service.

The optional `runtime.network_detection_engines` inventory has model rules and
semantic rules:

- Engine IDs are stable, concrete symbols. They are unique in the runtime
  block of one node.
- The IDs of rule sources, network sets, output streams, and control channels
  are unique inside the owning engine.
- Optional `sensor_ref` values resolve to `runtime.network_sensors` IDs on the
  same node.
- Network-set references resolve to infrastructure entries that a switch
  backs.
- The paths of configuration, logs, evidence, rule sources, output streams,
  and control channels are absolute. They are checked against
  `runtime.filesystem_inventory`, when that inventory is not empty.
- Control-channel `service` references resolve to `Node.services` bindings on
  the same node.

The optional `runtime.security_monitoring_managers` inventory has model rules
and semantic rules:

- Managers, listeners, components, agents, agent groups, content sets,
  detection definitions, and settings use stable IDs.
- Manager IDs are unique in the runtime block of a node. Each stable ID local
  to a manager is unique across the manager and its child collections.
- These values are normalized from enums with limits: implementations, manager kinds, listener roles, component kinds and status values, and agent status values. Also content kinds and formats, detection engines and kinds, operators of field predicates, setting provenance, and value classifications. Full-value variables are allowed where the model permits
  them.
- Settings can have scenario values, unless they are explicitly classified as
  redacted or operator-secret. Examples are passwords, API tokens,
  credentials, shared keys, keytabs, and private keys.
- Managers and listeners can refer only to services that the same node
  declares.
- These references are checked against `runtime.filesystem_inventory`, when
  that inventory is not empty: manager configuration, log, and evidence
  references, agent-group configuration references, content-set file
  references, source and evidence references of detection definitions, and
  setting source paths.
- Group `member_refs` must resolve to agents of the manager.
- Agent `group_refs` must resolve to groups of the manager.
- Setting `component_ref` values must resolve to components of the manager.
- Detection `content_set_ref` values must resolve to content sets of the
  manager.
- Detection `if_sid_refs`, `if_matched_sid_refs`, and
  `parent_definition_refs` must resolve to detection definitions of the
  manager.
- Detection `source_artifact_ref` and `target_refs` resolve through the
  generic index of named references.

The optional `runtime.app_authorizations` inventory has model rules and
semantic rules:

- Application authorizations, principals, roles, permission grants, role
  mappings, and tenants use stable, concrete IDs.
- The `app_authorization_id` is unique in the runtime block of a node.
- Each stable ID local to an authorization is unique across the
  authorization and its collections of principals, roles, permission grants,
  role mappings, and tenants.
- Resource vocabularies, principal kinds, grant effects, and credential
  classifications are normalized from enums with limits. Full-value variables
  are allowed where the model permits them.
- A principal never has a raw credential value. Its posture is the
  `credential_classification`. The name of a principal does not force a
  redaction classification.
- An authorization can declare a concrete `resource_vocabulary` that is not
  `unknown`. Then it must have at least one permission grant whose
  `resource_kind` agrees with that vocabulary. A declared vocabulary that is
  not used is rejected. A `${var}` placeholder and the open `unknown` sentinel
  are exempt.
- Permission-grant and role-mapping `role_ref` values resolve to roles that
  the same authorization declares.

This is RBAC inside the application. It is separate from
`runtime.identity_authorities`, which has wire-protocol directory subjects and
trust edges. It is also separate from the engine GRANTs of
`runtime.database_services`.

The optional `runtime.scheduled_jobs` inventory has model rules and semantic
rules:

- Scheduled-job IDs are stable, concrete symbols. They are unique in the
  runtime block of a node.
- `schedule.kind` is a closed structural vocabulary of recurrence:
  `interval`, `cron`, and `calendar`. It has no `unknown` or `other`
  sentinel.
- `run_state.last_result` is an open vocabulary of outcomes.
- Boolean `enabled` flags accept booleans or full-value variables.
- This surface models only the recurrence cadence and the observed run state.
  It does not have job inputs, outputs, or trigger targets.

The boundary between `scheduled_jobs`, `service_units`, and
`forwarding_agents` is deliberate:

- `runtime.service_manager_units` has the systemd unit lifecycle, including
  the `timer` unit kind.
- A `scheduled_jobs` entry has the cadence and run state of a recurring job.
  This does not depend on a product. An example is an ENTRYPOINT loop in a
  bare container, which a systemd unit cannot express.
- What a recurring forwarder ships belongs to the forwarding agent that refers
  to it. This is its inputs, transforms, and ship targets. The job never
  encodes them again.

A task that an event triggers is a trigger relationship. It is not a
recurrence. Thus it is not a scheduled job.

The optional `runtime.datastore_services` inventory has model rules and
semantic rules:

- Datastore-service IDs are stable, concrete symbols. They are unique in the
  runtime block of a node.
- The IDs local to the service are unique across the service. These are the
  IDs of clusters, persistence, transport security, nodes, partitions,
  templates, mappings, settings, node plugins, and node endpoints.
- These values are normalized from enums with limits: engines, data models,
  partition kinds, node roles, node-endpoint roles, persistence eviction
  policies, replication strategies, transport-security modes, and the scope,
  provenance, and classification of settings. Full-value variables are
  allowed.
- Native cluster and index UUIDs are observed datastore facts. They are not
  SDL reference identities. References continue to target the stable OpenRAE
  IDs.
- Count and byte fields on clusters and partitions accept only integers that
  are not negative, or full-value variables. This keeps the document count
  and the normalized byte size of the store apart from `datatype_census`.
- Node engine provenance is observed inventory. The limits of heap bytes
  normalize human sizes to bytes. A concrete `heap_init_bytes` must not be
  more than a concrete `heap_max_bytes`.
- Node-endpoint ports must be in the range 1-65535. The address and the port
  stay separate.
- Explicit redacted and operator-secret setting classifications omit raw
  values. Names alone do not force omission.
- A `search_index`, `wide_column`, or `key_value` description can omit the
  geometry, mappings, replication, or persistence. These are optional known
  facts. They are not a completeness threshold for the family.
- A supplied `key_value` declaration still rejects keyspace and column-family
  partitions that are not compatible.
- Mapping `partition_ref` values resolve to sibling datastore partitions.
- Template `mapping_ref` values resolve to sibling mapping manifests.
- Raw response bodies of mappings and templates are not model data. Manifests
  with limits have counts, summaries, digests, and evidence references.
- The owning transport `service` resolves to a binding on the same node.
- An `authorization_ref` that is not empty and is not a variable resolves to
  an `app_authorization` on the same node. This is the internal RBAC store
  that the service delegates to.

The optional `runtime.platform_applications` inventory has model rules and
semantic rules:

- Platform-application IDs are stable, concrete symbols. They are unique in
  the runtime block of a node.
- The IDs of capabilities, organizations, tenants, content objects, markings,
  upstream bindings, connectors, and settings share the namespace of stable
  IDs local to the application.
- Capability kinds are an open vocabulary that does not depend on a provider.
  One application can declare more than one.
- A capability claims only a functional role. It does not imply configured
  content, policy, a successful run, or completeness.
- The legacy `platform_kind` and `content_objects` fields stay accepted. But
  they are deprecated, and they do not drive validation.
- Content objects stay parsed manifests with limits. They have a typed kind,
  attributes with limits, typed references, marking references, and evidence
  references. They never have raw bodies.
- Explicit redacted and operator-secret setting classifications omit raw
  values. Connector names do not force redaction classifications.
- The owning transport `service`, and an `authorization_ref` that is not
  empty and is not a variable, resolve on the same node.
- Legacy content-object `references` resolve to sibling content objects.
- `marking_refs` resolve to sibling markings.

The optional `runtime.forwarding_agents` inventory and the top-level
`forwarding_agents` registry have model rules and semantic rules:

- Forwarding-agent IDs are stable, concrete symbols. They are unique across
  the registries on nodes and at scenario level.
- The IDs of sources, transforms, ship targets, buffer policies, reload
  channels, and settings are unique across the agent.
- These values are normalized from enums with limits: agent implementations,
  kinds, source kinds, parse formats, transform kinds, protocols, buffer
  crypto, reload-channel kinds, enrollment classifications, and the
  provenance and classification of settings. Full-value variables are
  allowed.
- The enrollment identity of a ship target is never recorded. Only the closed
  `none`/`redacted`/`operator_secret` lattice is recorded.
- Explicit redacted and operator-secret setting classifications omit raw
  values.
- A concrete `log_forwarder` or `content_sync` kind does not require a
  specific set of sources, transforms, buffers, enrollment endpoints, or
  reload channels.
- Partial descriptions and composed pipelines stay valid. Selected operations
  enforce their real prerequisites at admission.
- At scenario scope, a ship-target `target_node_ref` resolves to a defined
  node. A `target_service_ref` resolves to a service on the referenced node.
  For agents on a node only, it can also resolve to a service on the owning
  node.
- Agents at scenario level have no owning node. Thus a concrete service
  reference needs a concrete target node with it.

The boundary between `scheduled_jobs`, `service_units`, and
`forwarding_agents` is the same as above:

- The cadence of a recurring forwarder belongs to a `runtime.scheduled_jobs`
  entry.
- Its systemd lifecycle belongs to `runtime.service_manager_units`.
- What it ships belongs only to the forwarding agent. This is its sources,
  transforms, and ship targets.
- The trust edge between nodes is a relationship forwarding edge. It is not a
  ship target with a different type.

The optional `runtime.orchestration_authorities` inventory has model rules and
semantic rules:

- Orchestration-authority IDs are stable, concrete symbols. They are unique in
  the runtime block of a node.
- The IDs of spawn templates and realized children are unique across the
  authority.
- Engine identities use the governed extension vocabulary.
- Privilege classes keep their defined finite meanings and knowledge
  sentinels. Engine identities and privilege classes both allow full-value
  variables.
- The `count` of a realized child accepts an integer that is not negative, a
  `${var}`, or nothing.
- An authority can describe a `host_root_equivalent` posture while its
  concrete interface stays unknown. That description gives no privilege.
- At scenario scope, a `control_interface_ref` that is not empty and is not a
  variable resolves to a `RuntimeControlInterface`. The same node must declare
  it in `runtime.local_control_interfaces`, by `control_interface_id`.
- A read-write mount does not prove effective access. A path that ends in
  `docker.sock` also does not prove it.
- Selected privileged operations each require supported, authorized access.
  They also require each item of evidence that they really need.
- The surface refers to the `RuntimeControlInterface` shell. It never copies
  it. This surface has the spawn contract, for which the control interface
  model has no field. The spawn contract is the engine, the scope, the spawn
  templates, the lifecycle policy, and the realized children.

The optional `source.build` block for container image provenance has its own
model rules:

- Build-argument names and the names of image-default environment variables
  must not be empty. They must not have `=`.
- Values classified as redacted must omit the raw value.
- The destination paths of copied sources and source inputs, and the working
  directories of the image configuration, must be absolute paths or variable
  references.
- Source-input checksums must have the checksum and its algorithm.
- Build-argument names and source-input identifiers must be unique in a build
  block.
- The names of image-default environment variables must be unique in an image
  configuration.
- An attestation with `status: absent` cannot also report
  `verification: verified`. This keeps "no attestation that the registry
  shows" apart from a failed verification.

A field can have a `${var}` placeholder that is not resolved. Passes that check
references treat it as deferred. They do not treat it as a broken concrete
reference. The validator still does not substitute values. The instantiation
phase that the repository owns does the substitution, the type checks, and a
second concrete validation. It does this before the runtime compilation.

The SDL validator is deliberately structural and semantic. The SDL-native
runtime compiler and the runtime conformance helpers do more binding checks.
These checks fail closed. They include these checks:

- The enforcement of feature dependencies local to a node.
- The resolution of references to bound resources.
- The grounding of SEM-215 outcome records.

A participant outcome interpretation that the runtime emits must keep the
declared source and target bindings. It must ground these items:

- Sources of participant-action outcomes, in the action result of the event.
- Evidence references, in the evidence of the event.
- Sources of participant-episode status, in the terminal history of the
  participant episode, for the same participant and episode.

This also means that the validator enforces only what the current SDL syntax
can express. Node `runtime` is declarative contract state. The closed model
rejects these items:

- Health results that are only observations.
- Network and endpoint identifiers that the backend generates, and generated
  DNS identity.
- The provenance of scanner captures.
- Package findings that a scanner derives.

These facts use experiment evidence records, inventory ledgers, and derived
measures. Packages, software components, dependency manifests, addresses,
aliases, MACs, and backend details stay in the SDL only when an author
deliberately requires them.

The `source.build` block covers the observed build provenance of a container
image. This includes the base image and digest, the layer chain, the
structured instructions of the build recipe, and the build arguments. It also
includes the copied sources, the image-default configuration, the mapping of
source inputs, and the attestation status.

Wider ecosystem concerns are separate validation domains. Examples are the manifests of participant implementations and the contracts for the exposure policy of decision surfaces. Other examples are augmentation disclosure and the full contract surfaces for evidence capture. Do not add them to the validator before the
authored surface or the external contracts exist.

## Enum normalization convention

Core enum aliases use the current normalizer. It ignores case and changes
hyphens to underscores. Whole-field `${var}` references still go through
instantiation validation. `runtime_values.parse_runtime_enum_or_var` keeps
that behavior.

It uses the shared controlled-vocabulary catalog only for a
declared external identity scope. Valid private `x-<owner>:<term>` tokens stay
exact. Malformed or unqualified names fail. The diagnostic does not include
the rejected value.

`GovernedVocabulary` applies the same parser to field adapters. It publishes
the matching JSON Schema grammar. It admits extensions only for scopes that
the catalog explicitly owns.

Finite operators, grant effects, profile
discriminators, and sensitivity classes keep their current closed semantics.
Their schemas admit core aliases and variables. They do not admit any string
or private operation. Thus a private sensitivity token cannot go around the
validation of protected values.

Some native provider identifiers have a contract that permits case or
punctuation. These identifiers use their native string fields. This token
grammar is not an encoder for native IDs, which would lose data. The
acceptance of an identity does not establish support for an operation. Richer
meaning uses the current typed admission of domain profiles. There is no
registry of executable tokens.

## Runtime enum sentinel convention

The current pair `unknown`/`other` stays a legacy rule for the serialization
and drift of runtime enums. It does **not** decide if a vocabulary accepts
extensions. The explicit scope policy of the catalog decides that.

Some finite state and profile enums keep both sentinels to describe knowledge. They still
reject new operations. The current
`test_runtime_enums_open_or_closed_not_single_sentinel` guard keeps the legacy
spelling of the pair. The issue-1206 schema and consumer suites verify the
real boundaries of extensions and operations.

An authored `unknown` is knowledge. An `other` without an identity that you
can recover is also knowledge. The legacy authoring-specificity label `open`
does not give permission for realization. Recursive compilation emits the
current knowledge node, which cannot establish conformance. An inherited open
realization scope gives **omitted** fields to the backend instead.

It keeps exact descendants binding. DNS `other` with an integer `type_code` stays an
exact numeric identity. This is true also through projection and comparison.
No conversion can invent an identity for a legacy sentinel. No conversion can
merge a known private identity into one.

See the [runtime inventory](../../../specs/sdl/runtime-inventory.md) and the
[dispositions](../../research/language-extensibility/scope-inventory.md).
An omitted implementation choice does not need a required product or profile
declaration. A complete abstract model also does not need one. Identity and
provenance fields do not make a need for observation, retention, or export.

## Runtime semantic review checklist

The [issue 959 audit](../../research/language-extensibility/product-semantics-audit.md)
records the failure that started this checklist. Backend recipes and captured
specimens became detail that authors had to write. A private extension catalog
can cause the same error again. Use this checklist for a new or changed
vocabulary, discriminator, profile, or validation guard:

1. Name the semantic owner. Tell the difference between domain identity,
   configured state, capability, binding, policy, native data, realization,
   evidence, and delivery. Before you add an owner, explain why a current
   owner cannot carry the fact.
2. State why a finite set is closed. A defined grammar operation, grant
   effect, protection decision, or exact schema version is different from a
   product catalog. Use the native grammar of the owner for wire tokens and
   identifiers. Do not force each external name into the token syntax of the
   governed vocabulary.
3. Show a different implementation or private case and a partial
   description. Check the whole record, including defaults and validators. Do
   not check only if its identity field accepts an extension token.
4. Check an inherited open parent with exact children that bind. Optional
   detail stays optional until its selected contract needs it. Keep the
   differences between omitted, empty, absent, and unknown. Do not use waivers
   for each field. Do not require a replacement catalog for choices that the
   backend owns.
5. Check a complete abstract model with no invented prerequisites for the OS,
   packages, filesystem, or deployment. A backend can resolve a concrete value
   that it needs, in its allowed scope. This does not make the value a
   required author input.
6. Keep the capability to show or capture a fact apart from requested reports,
   collection, retention, and export. Exact scenario detail does not by itself
   ask for experimental telemetry. Keep the evidence duties that are really
   selected.
7. Keep the supplied integrity and security constraints and the admission of
   selected operations. A product identity or a socket name is not authorization, support, or conformance. A record with the shape of a profile or a document that is valid for the schema is also not.
8. Record the effect on schema and version, compatibility, migration,
   comparison, and round trips. Use the current identity and profile
   mechanisms again. Keep product data with limits honestly. A bag of
   attributes is not new semantics.

#956 separated platform capabilities from optional content. #1207 removed the
required-profile guards for datastores, forwarding, and orchestration. Do not
put them back from old examples. The current family-invariant lint checks
guard the wiring only when the model documentation explicitly declares that
contract.

They do not decide if the contract is portable. The test of audit
field coverage also finds only missing review coverage. It does not find
semantic errors. #1211 owns the integrated acceptance of this prevention rule
across the lifecycle, with positive and negative cases.

## Static semantic invariants

The validator is the main point that enforces static SDL semantics. But it is
not the only source of truth. The same rules must stay consistent with the
compiled runtime models and the downstream runtime contracts.

These are the usual categories of invariants in this layer:

- The existence of cross-references, and the removal of ambiguity.
- Uniqueness rules for names and bindings.
- Dependency and workflow graphs with no cycles.
- Resolution that fails closed for ambiguous or missing references.
- Constraints on reachability and convergence.
- Visibility rules for what is "guaranteed to be known before evaluation."

In the terms of the coding standards:

- `FM1` covers static semantic rules, such as ambiguity, uniqueness, and
  reference resolution that fails closed.
- `FM2` covers graph and constraint rules, such as reachability, visibility,
  and consistency between the validator and the compiled and runtime forms.

Workflows are the clearest current example. YAML describes their syntax. But
their important semantics are here and in the runtime architecture. These
semantics tell which steps are reachable, which joins are legal, and which
earlier step states are known before a predicate runs.

Objective windows are the clearest current `FM2` example. Their authoring
surface is still simple YAML. But one shared analysis pass gives their
meaning.

This pass resolves normalized references. It checks the consistency
of stories, scripts, and events, and of workflows and steps. It derives the
refresh semantics. It gives input to the validator errors and to the compiled
runtime forms.

The same pattern applies in concept to participant and observability
concerns. The syntax for authors, the shared semantics, the runtime contracts,
and the provenance must stay aligned. But they do not all go into the current
validator surface.

## Advisories

{download}`specs/sdl/diagnostics.md <../../../specs/sdl/diagnostics.md>` §5
states the normative boundary between a fatal **error** and a non-fatal
**advisory**. It also states the criterion that puts a condition in one
channel or the other. This page is a non-normative explanation.

It cites that criterion and does not state it again. An **error** affects the SDL meaning,
which is the structural and semantic invariants. An **advisory** is a
heuristic about deployability or quality. It does not change the SDL meaning.

A successful parse can still carry non-fatal advisories on
`Scenario.advisories`. These are not validation errors. They do not stop the
parse.

The current advisories cover this case:

- Compute nodes without `resources` are allowed. But they emit an advisory,
  because some deployment backends cannot make them without explicit default
  sizes.

## Error reporting

This section explains the fatal error semantics that fail closed, and the
behavior that collects all errors. It is the companion to the normative
diagnostic boundary in
{download}`specs/sdl/diagnostics.md <../../../specs/sdl/diagnostics.md>`.

All passes run to the end. The validator collects the errors in a list. It
raises them as one `SDLValidationError`:

```python
try:
    scenario = parse_sdl(yaml_string)
except SDLValidationError as e:
    print(f"{len(e.errors)} errors found:")
    for error in e.errors:
        print(f"  - {error}")
```

## Cross-reference resolution

The index has generic references in two forms:

- Bare names such as `webapp`, when they are unique in the namespace of
  generic references.
- Qualified names such as `nodes.webapp`, `features.postgres`,
  `infrastructure.dmz-net`, or `content.mailbox.items.invoice.eml`.

The index also has these references:

- The dot-paths of nested entities.
- Named service bindings (`nodes.<node>.services.<service_name>`).
- Named ACL rules (`infrastructure.<infra>.acls.<acl_name>`).
- Runtime-family references. The SDL registry of runtime families generates
  them.

The registered runtime references include these:

- `nodes.<node>.runtime.service_listeners.<listener_id>`
- `nodes.<node>.runtime.applications.<application_id>`
- `nodes.<node>.runtime.database_services.<database_service_id>` plus
  `.databases.<database_id>`
- `nodes.<node>.runtime.dns_services.<dns_service_id>` plus `.zones.<zone_id>`
  and `.zones.<zone_id>.rrsets.<rrset_id>`
- `nodes.<node>.runtime.identity_authorities.<identity_authority_id>` plus nested
  service, subject, policy, and relationship refs
- `nodes.<node>.runtime.file_services.<file_service_id>` plus nested share,
  principal, access-rule, and access-observation refs
- `nodes.<node>.runtime.mail_services.<mail_service_id>` plus nested component,
  listener, domain, mailbox-store, mailbox, alias, routing-rule, queue, and
  setting refs
- `nodes.<node>.runtime.network_sensors.<network_sensor_id>`
- `nodes.<node>.runtime.network_detection_engines.<network_detection_engine_id>` plus nested
  rule-source, network-set, output-stream, and control-channel refs
- `nodes.<node>.runtime.security_monitoring_managers.<security_monitoring_manager_id>` plus nested
  listener, component, agent, agent-group, content-set, detection-definition,
  and setting refs
- `nodes.<node>.runtime.ssh_servers.<ssh_server_id>` plus
  `.match_rules.<match_id>`
- `nodes.<node>.runtime.app_authorizations.<app_authorization_id>` plus nested
  principal, role, permission-grant, role-mapping, and tenant refs
- `nodes.<node>.runtime.scheduled_jobs.<scheduled_job_id>`
- `nodes.<node>.runtime.datastore_services.<datastore_service_id>` plus nested
  node, partition, and setting refs
- `nodes.<node>.runtime.platform_applications.<platform_application_id>` plus
  nested capability, organization, tenant, content-object, marking,
  upstream-binding, connector, and setting refs

Thus a relationship can refer to each of these items:

- A node, feature, condition, vulnerability, or infrastructure entry.
- An entity, including a nested entity.
- An inject, event, script, or story.
- A content entry or a content item.
- An account, agent, objective, workflow, relationship, or variable.
- A named service binding.
- A registered runtime-family object, or a registered child object of a
  runtime family.
- A named ACL rule.

A bare reference can map to more than one element. Then validation fails. It
asks the author to use one of the qualified alternatives.
