# SDL sections reference

Cloud projects and accounts use resource scopes within `runtime.identity_authorities`.
The same owner describes workload identity use and resource-policy attachment.
`runtime.platform_applications` can describe service-owned secrets, versions and consumer selections.
These optional descriptions do not imply deployment, effective access or secret disclosure.
See [cloud resource access](../../../specs/sdl/cloud-resource-access.md)
and the [cross-project example](../../../examples/scenarios/cloud-resources/cloud-secret-cross-project.sdl.yaml).

A scenario is a YAML document with a required top-level `name`, optional
top-level metadata and composition fields, and the authoring sections catalogued
below. Aside from `name`, every top-level field is optional. The normative,
machine-checked enumeration is `specs/sdl/sections.md`.

Top-level composition fields are:

- `version` — scenario or module version
- `module` — optional publishable module descriptor (`id`, `version`, `parameters`, `exports`, `description`)
- `imports` — optional module imports using backward-compatible `path:` or canonical `source:`

Canonical `imports.source` classes are:

- `local:...` for repo-local files
- `oci:...` for remote OCI-packaged modules
- `locked:...` for lockfile-resolved concrete imports

## Section overview

### OCR-derived core

The OCR scoring pipeline sections (`metrics`, `evaluations`, `tlos`, `goals`)
were removed from the SDL by [ADR-073](../../decisions/adrs/adr-073-scoring-reward-language-scope.md). Graded scoring, reward, and evaluation outputs now live in the experiment/evaluator plane (ADR-055/064/069). Declarative `conditions` remain.

| Section | Type | Purpose |
|---------|------|---------|
| `nodes` | `dict[str, Node]` | Compute nodes and network switches — the compute/network topology |
| `infrastructure` | `dict[str, InfraNode]` | Deployment topology: counts, links, dependencies, IP/CIDR, ACLs |
| `features` | `dict[str, Feature]` | Software (Service/Configuration/Artifact) deployed to compute nodes |
| `conditions` | `dict[str, Condition]` | Declarative health/readiness checks (command+interval or library source) |
| `entities` | `dict[str, Entity]` | Teams, organizations, people (recursive, with exercise roles) |
| `injects` | `dict[str, Inject]` | Actions between entities during exercises |
| `events` | `dict[str, Event]` | Triggered actions combining precondition assertions and injects |
| `scripts` | `dict[str, Script]` | Timed event sequences with human-readable durations |
| `stories` | `dict[str, Story]` | Top-level exercise orchestration grouping scripts |

### OpenRAE extensions

| Section | Type | Purpose | Adapted From |
|---------|------|---------|--------------|
| `content` | `dict[str, Content]` | Data placed into systems (files, datasets, emails) | CyRIS `copy_content` |
| `accounts` | `dict[str, Account]` | Curated scenario/provisioning accounts on nodes, not full runtime identity inventory | CyRIS `add_account` |
| `identity_domains` | `dict[str, IdentityDomain]` | Authored domain identity and authority for controller/join realization | OpenRAE ADR-082 |
| `relationships` | `dict[str, Relationship]` | Typed edges between elements (auth, trust, federation) | STIX Relationship SRO |
| `forwarding_agents` | `list[RuntimeForwardingAgent]` | Scenario-level forwarding and shipping agents with element-carried identity | OpenRAE ADR-050 |
| `agents` | `dict[str, Agent]` | Autonomous participants (actions, knowledge, scope) | CybORG Agents, extended by OpenRAE |
| `action_contracts` | `dict[str, ParticipantActionContract]` | Preconditions, effects, failures, interactions, and fidelity claims for participant actions | OpenRAE participant model |
| `observation_boundaries` | `dict[str, ParticipantObservationBoundary]` | Participant-visible, hidden, discovered, and evidence-bearing information projections | OpenRAE participant model |
| `outcome_interpretation_rules` | `dict[str, OutcomeInterpretationRule]` | Rules connecting action observations and evidence to scenario-local outcomes | OpenRAE participant model |
| `behavior_specifications` | `dict[str, ParticipantBehaviorSpecification]` | Versioned aggregates over participant action, observation, outcome, authority, and mode surfaces | OpenRAE ACT-606 |
| `evidence_requirements` | `dict[str, EvidenceRequirement]` | Portable authored capture obligations, distinct from captured evidence | OpenRAE DSL-124, ADR-066 |
| `objectives` | `dict[str, Objective]` | Scenario-local ownership, assignment, action constraints, targets, windows, and success assertions; not EXP task records | CACAO action/target/agent |
| `workflows` | `dict[str, Workflow]` | Branching and parallel control graphs over declared objectives | CACAO workflow graph patterns; semantics tightened using Step Functions / Argo / SCXML style control-flow rules |
| `variables` | `dict[str, Variable]` | Parameterization (types, defaults, substitution) | CACAO playbook_variables |
| `variation_points` | `dict[str, VariationPoint]` | Named bounded scenario-family domains and typed targets | OpenRAE ADR-084 |

---

## Nodes

Nodes are the compute and network elements of the scenario.

Operating-system identity is split into three independent fields: `os` is the
family, `os_distribution` is the governed distribution or product line, and
`os_version` is only the release token. A version requires a distribution, and
a distribution requires a family. Backends admit distribution/version pairs as
coupled compatibility rows; they must not infer support by cross-pairing values
from different rows. Runtime proof for these fields is guest-observed evidence bound to the executing operation and selected realization envelope. It is not an image tag, boot success, or a copied plan/snapshot value.

```yaml
nodes:
  corp-switch:
    type: Switch
    description: Corporate LAN

  web-server:
    type: compute
    os: linux                           # windows, linux, macos, freebsd, other
    architecture: x86_64                 # target-node CPU architecture: x86_64, aarch64
    os_distribution: ubuntu
    os_version: "22.04"
    source: ubuntu-22.04                # provider-neutral image reference
    resources:
      ram: 4 GiB                        # human-readable: GiB, MiB, GB, MB
      cpu: 2
    features:                           # dict form: {feature: role} or list form: [feature]
      nginx: web-admin
    conditions:
      web-health: web-admin
    roles:
      web-admin: www-data               # shorthand: role: username
      operator:                         # longhand
        username: ops
        entities: [blue-team.alice]     # binds to entity
    services:                           # authored node-local transport bindings
      - port: 80
        protocol: tcp
        name: http
      - port: 443
        name: https
      - port: 389
        name: ldap
    runtime:                            # observed runtime configuration facts
      mounts:
        - target: /shuffle-database
          source: aptl_shuffle_data
          source_sensitivity: plain
          source_kind: volume
          filesystem_type: ext4
          read_only: false
          options: [rw, nosuid]
          options_sensitivity: plain
          propagation: rprivate
          stability: volume_backed
          backend_generated: true
      filesystem_inventory:
        - path: /app/app.py
          entry_type: file
          owner_user: root
          owner_group: root
          uid: 0
          gid: 0
          mode: "0644"                 # quote to preserve leading zeroes
          size: 4096
          content_digest: 4f8c2d
          digest_algorithm: sha256
          source_path: src/webapp/app.py
          provenance: python-package
          stability: stable
          sensitivity: plain
        - path: /var/log/gunicorn/access.log
          entry_type: file
          mode: "0600"
          stability: log
          sensitivity: operator_secret
      local_control_interfaces:
        - path: /run/docker.sock
          kind: unix_socket
          protocol: docker
          bind_source_sensitivity: operator_secret
          access: read_write
      processes:
        - name: shufflebackend
          command: ./shufflebackend
          user: root
          working_directory: /app
        - name: supervisord
          pid: 1
          command: supervisord -n
          role: supervisor
        - name: gunicorn
          parent_pid: 1
          command: [gunicorn, app:app]
          role: worker
      environment:
        - name: TECHVAULT_ADMIN_PASSWORD
          value_classification: redacted
          provenance: operator
        - name: SCENARIO_FIXTURE_TOKEN
          value: fixture-token
          value_classification: secret_fixture
          provenance: compose
      linux_capabilities:
        required: [CAP_NET_ADMIN]
        effective: CAP_NET_ADMIN
      operational_policy:
        restart: unless_stopped
        resource_limits:
          memory: 512 MiB
          cpu: 0.5
          pids: 128
          process_limits:
            - resource: open_file_descriptors
              soft: 4096
              hard: 8192
              subject:
                name: gunicorn
                role: worker
              scope: subtree
            - resource: locked_memory_bytes
              soft: 0
              hard: unlimited
              subject:
                name: shufflebackend
              scope: process
      container:
        entrypoint: [/entrypoint.sh]
        command: [gunicorn, app:app]
        log_driver: json-file
        log_options:
          max-size: 10m
          max-file: "3"
        namespaces:
          cgroup: private
          ipc: private
          pid: private
          userns: host
          uts: private
        privileged: false
        read_only_rootfs: false
        publish_all_ports: false
        autoremove: false
        shm_size: 64 MiB
        masked_paths: [/proc/acpi, /proc/kcore]
        read_only_paths: [/proc/sys]
        cgroup_parent: /docker
        runtime_name: runc
        devices:
          - host_path: /dev/null
            container_path: /dev/null
            permissions: rwm
        device_cgroup_rules: [c 1:3 rwm]
        seccomp_profile: unconfined
        security_opt: [seccomp:unconfined, no-new-privileges]
        extra_hosts:
          - hostname: wazuh-manager
            address: 172.20.0.10
        dns: [8.8.8.8]
        dns_options: [ndots:0]
        dns_search: [techvault.local]
        group_add: [adm, "101"]
      packages:
        - manager: apk
          name: musl
          version: 1.2.4-r2
      software_components:
        - component_id: shuffle-backend-app
          name: shuffle-backend
          version: 1.2.3
          component_type: application
          provenance: package-manager
          ecosystem: go
          purl: "pkg:golang/github.com/frikky/shuffle@1.2.3"
          cpe: "cpe:2.3:a:shuffle:shuffle:1.2.3:*:*:*:*:*:*:*"
          package_manager: apk
          package_name: shuffle-backend
          package_version: 1.2.3-r0
          manifest_path: /app/go.mod
          installed_paths: [/app/shufflebackend, /app/go.mod]
          hashes:
            - algorithm: sha256
              value: abc123
      dependency_manifests:
        - ecosystem: go
          path: /app/go.mod
          format: go-module
      local_identity:                   # observed /etc/passwd, /etc/group, sudo facts
        users:
          - username: www-data
            uid: 33
            primary_gid: 33
            primary_group: www-data
            home: /var/www
            shell: /usr/sbin/nologin
            no_login: true
            provenance: image
            stability: stable
        groups:
          - name: www-data
            gid: 33
            members: [www-data]
            provenance: image
        sudo_rules:
          - principal: wazuh
            principal_kind: user
            run_as_users: [root]
            commands: ["/usr/bin/systemctl restart wazuh-agent"]
            nopasswd: true
      network:                          # deliberately required runtime network state
        hostname: techvault-webapp
        domainname: techvault.local
        endpoints:
          - network: aptl-dmz           # references a switch-backed infrastructure entry
            ip_address: 172.20.0.20
            ip_prefix_length: 24
            gateway: 172.20.0.1
            mac_address: 02:42:ac:14:00:14
            aliases: [aptl-webapp, webapp]
            dns_names: [aptl-webapp, webapp]
            backend:
              driver: bridge
              ipam_driver: default
              driver_options: {com.docker.network.bridge.name: br-aptl-dmz}
        published_ports:
          - container_port: 8080
            protocol: tcp
            host_ip: 0.0.0.0
            host_port: 8080
      service_listeners:                 # observed in-node bind endpoints
        - listener_id: gunicorn-http-ipv4
          service: http                  # owning same-node Node.services[].name
          address: 0.0.0.0
          port: 80
          protocol: tcp
          address_family: ipv4
          scope: wildcard
          process_ref: gunicorn
          process_name: gunicorn
          published_port_refs:
            - container_port: 80
              protocol: tcp
              host_ip: 0.0.0.0
              host_port: 80
          readiness:
            probe: GET /
            criteria: HTTP 200
          provenance: osquery
        - listener_id: supervisord-loopback
          address: 127.0.0.1
          port: 9001
          protocol: tcp
          address_family: ipv4
          scope: loopback_only
          process_ref: supervisord
      applications:                     # observed HTTP route/API/UI surface
        - application_id: techvault-webapp
          service: techvault-http       # owning same-node Node.services[].name
          protocol: http
          framework: flask
          base_path: /
          routes:
            - route_id: login
              path: /login
              methods: [GET, POST]
              auth_required: false
              session_required: false
              auth_scheme: form_login
              parameters:
                - name: username
                  location: form
                  required: true
                - name: password
                  location: form
                  required: true
              responses:
                - status_code: 200
                  content_type: text/html
              templates: [/app/templates/login.html]
              static_assets: [/app/static/style.css]
              redirects:
                - target: /dashboard
                  status_code: 302
                  condition: valid credentials
            - route_id: upload
              path: /files/upload
              methods: [POST]
              auth_required: true
              session_required: true
              parameters:
                - name: document
                  location: uploaded_file
                  required: true
            - route_id: diagnostics
              path: /debug/info
              methods: [GET]
              exposed_fields:
                - name: build_token
                  sensitivity: secret_fixture
                  value: fixture-token-1234
              disclosures:
                - trigger: any request
                  status_code: 200
                  disclosure: internal package versions and host paths
                  sensitivity: plain
      database_services:                # observed database logical state
        - database_service_id: techvault-postgres
          service: techvault-pg         # owning same-node Node.services[].name
          engine: postgresql
          protocol: postgresql
          version: "16.13"
          listeners:
            - address: "*"
              port: 5432
          databases:
            - database_id: techvault-db
              name: techvault
              origin: scenario
              schemas:
                - schema_id: public-schema
                  name: public
                  tables:
                    - {table_id: users-tbl, name: users}
                    - {table_id: audit-tbl, name: audit_log}
            - database_id: template0-db
              name: template0
              origin: built_in           # engine built-in, not scenario-authored
          roles:
            - {role_id: app-role, name: techvault, role_type: application, can_login: true}
          grants:
            - grantee_role_ref: app-role
              object_type: table
              object_ref: users-tbl
              privileges: [SELECT, INSERT, UPDATE]
          settings:
            - {name: listen_addresses, value: "*", provenance: configuration_file}
            - name: password_encryption     # explicit redaction omits value
              value_classification: redacted
              provenance: operator_override
      dns_services:                     # observed DNS authoritative/resolver state
        - dns_service_id: techvault-bind
          service: dns                  # owning same-node Node.services[].name
          implementation: bind
          roles: [authoritative, recursive_resolver]
          configuration_file_refs: [/etc/bind/named.conf]
          resolver_policy:
            recursion_enabled: true
            allow_recursion: [10.0.0.0/24]
            dnssec_validation: auto
            forwarders:
              - {address: 8.8.8.8, port: 53, transport: udp}
          zones:
            - zone_id: techvault-local
              name: techvault.local.
              purpose: forward
              zone_file_refs: [/etc/bind/db.techvault.local]
              rrsets:
                - rrset_id: root-soa
                  owner: techvault.local.
                  record_type: soa
                  ttl: 3600
                  records:
                    - soa:
                        mname: ns1.techvault.local.
                        rname: hostmaster.techvault.local.
                        serial: 2026052801
                        refresh: 3600
                        retry: 600
                        expire: 604800
                        minimum: 300
                - rrset_id: web-a
                  owner: web.techvault.local.
                  record_type: a
                  ttl: 300
                  records:
                    - {address: 10.0.0.20}
          settings:
            - name: tsig_secret          # explicit redaction omits value
              value_classification: redacted
              provenance: operator_override
      network_detection_engines:        # observed IDS/NDR engine state
        - network_detection_engine_id: suricata-engine
          implementation: suricata
          engine_kind: ids
          version: "7.0.15"
          sensor_ref: suricata-sensor    # same-node runtime.network_sensors id
          app_layer_protocols: [http, tls, dns, ssh, smtp, ftp, smb]
          configuration_file_refs: [/etc/suricata/suricata.yaml]
          rule_sources:
            - source_id: local-rules
              kind: local
              format: suricata_rule
              rule_count: 46
              file_refs: [/etc/suricata/rules/local.rules]
          network_sets:
            - set_id: home-net
              kind: home_net
              name: HOME_NET
              network_refs: [dmz-net, internal-net]
          output_streams:
            - stream_id: eve-json
              format: eve_json
              path: /var/log/suricata/eve.json
              event_types: [alert, http, dns, tls, ssh, flow, netflow, stats]
          control_channels:
            - channel_id: command-socket
              kind: unix_socket
              path: /var/run/suricata-command.socket
              capabilities: [rule_reload]
      security_monitoring_managers:     # observed SIEM/security-monitoring manager state
        - security_monitoring_manager_id: techvault-wazuh
          service: wazuh-api            # owning same-node Node.services[].name
          implementation: wazuh
          manager_kind: siem
          version: "4.12.0"
          configuration_file_refs: [/var/ossec/etc/ossec.conf]
          log_file_refs: [/var/ossec/logs/ossec.log]
          listeners:
            - listener_id: manager-api
              service: wazuh-api
              role: api
              auth_required: true
              tls_enabled: true
            - listener_id: agent-events
              service: wazuh-agent-events
              role: agent_event_ingestion
          components:
            - component_id: analysisd
              kind: analysis_engine
              name: wazuh-analysisd
              status: running
          agents:
            - agent_id: "001"
              name: aptl-web-agent
              status: available
              group_refs: [default]
          agent_groups:
            - group_id: default
              member_refs: ["001"]
              configuration_file_refs: [/var/ossec/etc/shared/default/agent.conf]
          content_sets:
            - content_id: wazuh-ruleset
              kind: rule_corpus
              format: wazuh_rule_xml
              file_count: 173
              file_refs: [/var/ossec/ruleset/rules]
              loaded: true
          detection_definitions:
            - definition_id: rule-301010
              engine: wazuh
              definition_kind: correlation_rule
              native_id: "301010"
              content_set_ref: wazuh-ruleset
              source_file_ref: /var/ossec/etc/rules/ad_rules.xml
              source_start_line: 12
              source_end_line: 35
              digest_algorithm: sha256
              canonical_digest: 1111111111111111111111111111111111111111111111111111111111111111
              loaded: true
              parser_accepted: true
              level: 10
              severity: high
              field_predicates:
                - field: win.system.eventID
                  operator: equals
                  value: "4769"
              if_sid_refs: [rule-300000]
              frequency: 5
              timeframe_seconds: 60
              groups: [windows, kerberos]
              mitre_attack_ids: [T1558.003]
          settings:
            - setting_id: json-output
              name: jsonout_output
              value: "yes"
              provenance: configuration_file
              source_path: /var/ossec/etc/ossec.conf
            - setting_id: api-token       # explicit redaction omits value
              name: api_token
              value_classification: redacted
              provenance: operator_override
      datastore_services:               # observed non-relational datastore state
        - datastore_service_id: opensearch-store
          service: opensearch           # owning same-node Node.services[].name
          engine: opensearch
          data_model: search_index      # OPEN discriminator selects the profile
          version: "2.13"
          cluster:
            cluster_id: os-cluster
            uuid: native-cluster-uuid
            health: green
            discovery_mode: zen
            node_count: 3
            shard_total: 6
            shard_primaries: 3
            doc_count: 1053842
            store_size_bytes: 1391460626
          nodes:
            - node_id: os-node-1
              roles: [data, cluster_manager]
              engine_version: "2.13"      # product-neutral node engine provenance
              build_type: rpm
              build_hash: dae2bfc9389617
              heap_init_bytes: "1 GiB"    # human sizes normalize to bytes
              heap_max_bytes: "1 GiB"
              memory_locked: true         # observed mlockall posture
              endpoints:
                - endpoint_id: http       # participant-facing listener
                  role: client
                  protocol: https
                  address: 172.20.0.12
                  port: 9200
                - endpoint_id: transport  # inter-node listener
                  role: peer
                  protocol: transport
                  address: 172.20.0.12
                  port: 9300
              plugins:                    # per-plugin version retained
                - plugin_id: opensearch-security
                  name: opensearch-security
                  version: 2.13.0.0
          partitions:                   # search_index requires shard/replica geometry
            - partition_id: alerts-index
              uuid: native-index-uuid
              kind: index
              doc_count: 68993
              doc_count_deleted: 0
              store_size_bytes: 96888422
              creation_timestamp: "2026-05-28T00:00:05.253Z"
              open_closed_status: open
              shard_count: 3
              replica_count: 1
          mappings:                     # bounded schema manifest, not raw _mapping JSON
            - mapping_id: alerts-mapping
              partition_ref: alerts-index
              leaf_field_count: 670
              field_type_census: {keyword: 220, date: 9, ip: 12}
              dynamic_policy: "true"
              dynamic_template_count: 5
              schema_digest: sha256:alerts-mapping
          templates:                    # bounded template manifest, not raw _template JSON
            - template_id: wazuh-template
              index_patterns: [wazuh-alerts-4.x-*]
              settings_summary: {index.number_of_shards: "3"}
              mapping_ref: alerts-mapping
          transport_security:
            transport_security_id: os-transport
            mode: tls
            node_verification: true
          authorization_ref: opensearch-rbac   # same-node runtime.app_authorizations id
          settings:
            - setting_id: keystore-pw   # explicit redaction omits value
              name: bootstrap.password
              classification: redacted
      platform_applications:            # declared participant-visible application state
        - platform_application_id: misp-tip
          service: misp                 # owning same-node Node.services[].name
          product: MISP
          version: "2.4"
          capabilities:                 # functional roles, not completeness claims
            - capability_id: intelligence-management
              kind: threat_intelligence_management
            - capability_id: intelligence-exchange
              kind: intelligence_exchange
          organizations:
            - organization_id: home-org
              name: TechVault CTI
          markings:
            - marking_id: tlp-amber
              scheme: tlp
              level: amber
          authorization_ref: misp-rbac  # same-node runtime.app_authorizations id
      forwarding_agents:                # observed log-shipping / intel-sync state
        - forwarding_agent_id: wazuh-sidecar-suricata
          implementation: wazuh_agent
          agent_kind: log_forwarder     # OPEN discriminator selects the profile
          version: "4.7.0"
          sources:
            - source_id: eve
              kind: tailed_path
              location: /logs/eve.json
              parse_format: json
          transforms:
            - transform_id: passthrough
              kind: passthrough
          ship_targets:                 # log_forwarder requires an ingestion endpoint
            - target_id: manager
              target_node_ref: wazuh.manager   # cross-node target resolves to a node
              ingestion_port: 1514
              enrollment_port: 1515
              protocol: syslog
              enrollment_identity_classification: redacted  # identity never recorded
          buffer_policy:                # log_forwarder requires a buffer_policy
            buffer_policy_id: client-buffer
            queue_capacity: 5000
            eps: 500
            crypto: aes
          settings:
            - setting_id: authd-pass    # explicit redaction omits value
              name: authd.pass
              classification: redacted
      orchestration_authorities:        # observed container-spawn authority state
        - orchestration_authority_id: shuffle-orborus
          control_interface_ref: docker-sock   # same-node local_control_interfaces id
          engine: docker
          privilege_class: host_root_equivalent  # OPEN discriminator selects the profile
          scope:
            organization_ref: org-aptl
            environment_name: shuffle
          spawn_templates:
            - template_id: worker
              image_ref: ghcr.io/shuffle/shuffle-worker:1.4.0
              purpose: workflow
          lifecycle_policy:
            timeout: 300s
            cleanup: on_exit
          realized_children:
            - workload_id: worker-pool
              image_ref: shuffle-worker:1.4.0
              count: 12
      identity_authorities:             # observed directory/domain/IdP/IAM state
        - identity_authority_id: techvault-domain
          kind: domain
          namespace: techvault.local
          domain_name: TECHVAULT
          realm: TECHVAULT.LOCAL
          base_dn: DC=techvault,DC=local
    services:
            - service_id: ldap-endpoint
              service: ldap             # owning same-node Node.services[].name
              protocol: ldap
              address: dc.techvault.local
              port: 389
          subjects:
            - subject_id: alice
              kind: user
              name: alice
              principal_name: alice@TECHVAULT.LOCAL
              distinguished_name: CN=Alice,CN=Users,DC=techvault,DC=local
              enabled: true
            - subject_id: domain-admins
              kind: group
              name: Domain Admins
            - subject_id: app-svc
              kind: service_principal
              name: webapp
              service_principal_names: [HTTP/web.techvault.local]
          relationships:
            - relationship_id: alice-admin
              relationship_type: member_of
              source_ref: alice
              target_ref: domain-admins
          policies:
            - policy_id: default-domain-policy
              policy_kind: password
              applies_to_refs: [techvault-domain, ldap-endpoint, alice-admin]
              settings:
                - name: min_length
                  values: "14"
    asset_value:                        # CIA triad (from CybORG)
      confidentiality: high
      integrity: medium
      availability: critical
```

**Switch** nodes are only connectivity objects. They can define `type` and an
optional `description`. The model rejects these fields on a switch: `source`,
`resources`, `os`, `architecture`, `os_version`, `features`, `conditions`,
`injects`, `roles`, `services`, `asset_value`, and `runtime`.

**Compute** is a portable resource kind. It is not a synonym for a virtual
machine. If there is no other declaration, a backend can realize a compute
node with any admitted substrate. Authors constrain that choice at the
scenario root:

```yaml
realization:
  constraints:
    - field_pointer: /nodes/web
      concern: compute-substrate
      posture: constrained
      domain:
        kind: enum
        values: [operating-system-container, virtual-machine]
```

Use `posture: exact` with an exact domain to require one mechanism. The
portable mechanisms are `virtual-machine`, `operating-system-container`, and
`physical-device`. Governed extension terms stay available for modes such as
reference emulation.

Planning keeps this constraint separate from the node
kind. Runtime evidence records the mechanism that the backend really
selected. The historical `type: vm` is accepted only by explicit migration.
The migration changes it to `type: compute` plus an exact `virtual-machine`
constraint.

For **compute** nodes, `resources` stay optional at the SDL layer. This keeps
abstract specifications possible. But a compute node without `resources`
emits a non-fatal advisory. The reason is that many deployment backends need
explicit sizes or well-defined defaults.

**Target-node architecture:** `architecture` is the CPU architecture that the
target node or guest requires. These rules apply:

- The canonical values are `x86_64` and `aarch64`.
- Aliases normalize to them, with no attention to case: `amd64`, `x64`,
  `x86-64`, and `arm64`.
- A custom architecture uses the governed `x-<owner>:<term>` extension form.
- It is different from the artifact architecture of a runtime package, and
  from the architecture of a backend host.
- If it is absent, the scenario has no requirement for the target-node
  architecture. Absence never implies the architecture of the host, the
  runner, or the image.
- When a node declares `architecture`, each runtime package on that node that
  has an architecture constraint must resolve to the same canonical value.
- A node without `architecture` cannot have a package with an architecture
  constraint.

**Feature list shorthand:** `features: [nginx, php]` expands to
`{nginx: "", php: ""}`. No role binding is necessary.

When `features`, `conditions`, or `injects` use the `{name: role}` form, the
node must declare the role in its `roles` map.

Concrete service bindings on a compute node must be unique by `protocol` and
`port`. You can use `53/tcp` and `53/udp` on the same node. But you cannot
declare `443/tcp` two times on the same node. A service binding can also have
a `name`. Then that `name` must be unique in the node. You can target it
directly as `nodes.<node>.services.<service_name>`.

A `services` entry identifies an authored transport binding local to the
node. It does not do these things:

- Authorize a source to reach the port.
- Prove that a listener is live.
- Publish a host port.
- Classify an `internal` or `external` audience.

`infrastructure.*.acls` declares traffic authorization separately.
`runtime.service_listeners` records the observed bind state.
`runtime.network.published_ports` records host publication. Service entries
are closed-world objects. Thus the model rejects a field that it does not
model, such as `role`. It does not interpret that field as policy or silently
drop it.

`runtime` is authored declarative contract state for compute nodes. This
applies to VM and container realizations. Each field in it has one of these
functions:

- It requires exact state.
- It constrains the acceptable state.
- It marks an explicitly open realization point.

A value does not become an SDL
requirement merely because Docker, a scanner, or a participant-visible probe
reported it. Captured facts stay in a source evidence bundle and in
`ExperimentEvidenceRecordModel`. An author must deliberately promote a fact to
the smallest SDL field that is semantically correct.

Only then can it affect compilation. Model defaults are also not proof of an author declaration.
`model_fields_set` and SEM-218 track explicitness. The output of
`model_dump()` does not show it.

Some historical names of runtime types and fields describe the observation
that caused the surface. But the semantics of their carriers are
declarative. A value in authored `Node.runtime` is contract state. The runtime
fields have these meanings:

- Mounts describe required filesystem attachments. This includes the
  filesystem type, the propagation, the stability, and whether a backend can
  generate the source. It also includes the sensitivity classifications for
  the source and option strings. A mount source or option classified as
  `redacted` or `operator_secret` must omit the raw value. This sensitivity
  vocabulary is an OpenRAE runtime contract. It is not a taxonomy from Docker,
  Compose, or the cited precedents for scenario languages.
- `filesystem_inventory` records filesystem entries that the runtime
  observes. Each entry has an absolute path, an entry type, ownership, a UID
  and GID, a mode, a size, and pairs of digest algorithm and value. It also
  has a source-package path, provenance, stability, and a sensitivity
  classification.
- `local_control_interfaces` describe control APIs local to a path, such as
  Unix sockets. Host-side bind sources use `bind_source_sensitivity`. They
  must omit `bind_source` when it is classified as `redacted` or
  `operator_secret`.
- `processes` records the supervised or important processes. This includes
  the primary execution identity.
- `environment` records the observed runtime environment variables, with
  provenance and a value classification. Redacted and operator-secret values
  omit raw data. `secret_fixture` is the explicit disclosure of an exercise
  fixture.
- `linux_capabilities` records the capability policy of the container or of
  Linux.
- `operational_policy` records the restart policy and the required resource
  policy.

The `memory`, `memory_swap`, `cpu`, and `pids` fields of `operational_policy`
govern the capacity of the node or container. Its `process_limits` collection
separately governs portable soft and hard process limits:

- `open_file_descriptors` counts descriptors. `locked_memory_bytes` counts
  bytes.
- Each value is an integer that is not negative, `unlimited`, or a
  whole-field variable.
- Each record selects a declared `runtime.processes` identity. It states if
  the limit applies only to that process or to its subtree.
- All populated selector fields must match the same declared process.
- A redacted command must be omitted. Another stable selector must go with
  it, such as the name, the role, the user, or the working directory. You
  cannot author command content and then discard it from the identity.
- Native names such as `nofile` and `memlock`, Docker `ulimits`, systemd
  directives, and raw `/proc` data are backend dialect or evidence. They are
  not SDL.
- An authored empty collection requires exact absence. Omission makes no
  closed requirement, unless a `realization` designation explicitly opens or
  constrains the concern.

`container` records the observed configuration of the host and the
container, and facts about namespaces and security. It includes these
fields:

- `seccomp_profile`: the portable seccomp posture. This is `default`,
  `unconfined`, a named profile, or a profile path.
- `security_opt`: the bounded list of native engine security options of the
  backend, such as `seccomp:unconfined` or `no-new-privileges`.

A seccomp posture is a security control that is different from `privileged`.
Thus the model records it separately (see
[ADR-028](../../decisions/adrs/adr-028-container-seccomp-security-options-surface.md)).

`packages` records rows of the package manager. A package without
`repository` comes from the ordinary configured sources of the target. The
optional `repository` child declares the required final repository state. It
uses a closed, versioned profile. Profile `apt` version `1` is the initial
portable form:

```yaml
packages:
  - manager: apt
    name: wazuh-agent
    version: 4.12.0-1
    repository:
      repository_profile: apt
      profile_version: "1"
      uri: https://packages.wazuh.com/4.x/apt/
      suite: stable
      components: [main]
      signing_key:
        uri: https://packages.wazuh.com/key/GPG-KEY-WAZUH
        format: openpgp-ascii-armored
        digest: sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
```

Repository and signing-key URIs are HTTPS locations without credentials. The
key digest pins the exact public OpenPGP bytes. `format` states if those bytes
are `openpgp-ascii-armored` or `openpgp-binary`. A backend must not infer the
format from the content.

`suite` and the `components` collection are
structured APT values. They are not fragments of a `deb` line. The
`components` collection must not be empty and must not have duplicates. The
package manager must be exactly `apt`, to agree with the profile.

Backend implementations own these items: the dedicated keyring and
source-list paths, safe fetching, digest verification, rendering, locking,
installation, and independent readback. The SDL cannot supply a `signed-by`
path, an options map, a command, credentials, or private key material.
`source` stays an opaque provenance label. `purl` stays metadata for package
identity.

Neither is parsed as a repository or an executable value. New
acquisition semantics use optional pinned domain profiles. They do not extend
the legacy APT options surface.

`software_components` records the identity of software local to the node, at
the level of components. Each component has these items:

- A stable OpenRAE ID and a component type.
- A version.
- Identifiers such as purl, CPE, and hashes.
- The lineage of its package or manifest.
- Runtime paths, when they are necessary.

`dependency_manifests` records the required manifest files. Software
components are required final state. They are not invocation surfaces,
process snapshots, an inventory of HTTP routes, or the capture method of a
scanner. See
[ADR-056](../../decisions/adrs/adr-056-runtime-observed-values-and-credential-posture.md)
for the inventory of observed values and credential posture across surfaces.
Also see
[ADR-034](../../decisions/adrs/adr-034-runtime-software-component-inventory.md).

For progressive authoring, use `software_components` in an open scope around
it. Add only the choices that are important:

```yaml
name: software-outcome
realization: {default: open}
nodes:
  host:
    type: compute
    os: linux
    os_distribution: x-kali:kali
    runtime:
      software_components:
        - {component_id: scanner, name: scanner}
        - {component_id: editor, name: editor, presence: optional, version: "2.0"}
```

The distribution uses the governed extension form. It is not a new entry in
the core catalog. A component can add an exact `version`, a
`version_constraint` with its own name, or an exact `package` refinement.
`package_version` is not the application version of the component.

`package_ref` names a legacy package row explicitly. Equal names do not imply
a relation. Optional acquisition `refinements` carry pinned public profile
definitions and bounded values through the current plan host. The target must
support their semantics independently before execution.

`model` is an optional field on a software component.
Use a name that includes a revision when the experiment needs that exact revision.
The model can be set with a variable and a parameter variation point:

```yaml
name: model-comparison
realization: {default: open}
variables:
  model_choice:
    type: string
    required: true
    allowed_values: [vendor/model-a@revision-1, vendor/model-b@revision-2]
nodes:
  host:
    type: compute
    os: linux
    runtime:
      software_components:
        - component_id: controller
          name: controller
          model: '${model_choice}'
variation_points:
  model-choice:
    kind: parameter
    target: {kind: variable, variable: model_choice}
    domain: {kind: enum, values: [vendor/model-a@revision-1, vendor/model-b@revision-2]}
```

Each trial SDL keeps its chosen model. The trial admits only that choice.
The backend cannot replace it with another choice from the source family.
Omit `model` to let the backend choose it in an open software scope.
Literal names fix an exact model. Variables follow the existing rules for constrained values.

`runtime.repository_state` separately records the shared identities of
repositories and trust. Component `repository_refs` and repository
`trust_ref` resolve there. Use `presence: forbidden` for explicit final
absence. An internal cache, a private route, or a prebuilt image needs no
authored repository, digest, or acquisition telemetry.

Requested descriptions of software and the OS use observation demand. They do not promote backend
selections to evidence. They do not authorize retention or export. See the
normative [software requirement contract](../../../specs/sdl/software-requirements.md)
for the identities of version relations, compatibility, support, and security
boundaries.

Container health results are evidence. They are not `runtime` fields. Put the
authored healthcheck definition in `conditions`, and bind it through
`Node.conditions`. Record the status, the failing streak, the timestamps, the
exit codes, and the output separately.

The valid portable fixture [`runtime-health-observation.json`](../../../contracts/fixtures/experiment-core/experiment-evidence-record-v1/valid/runtime-health-observation.json)
shows that carrier. The identity, version, and database of the scanner also belong in evidence. The scan time, the raw findings, and the state of the advisory snapshot belong there too. Derived severity counts belong in
`ExperimentDerivedMeasureModel`. They do not automatically become native
weakness facts. Authored classifications use separate external concept
bindings.

`runtime.service_manager_units` records portable unit identity and selected
state of the service manager. Each entry has a stable OpenRAE `unit_id`, which
is the key for comparison. It can have a governed `manager_kind` and an exact
native `unit_name`. The model keeps native names with no normalization and no
invented suffix.

Thus OpenRC names or private names such as `nginx` stay
valid. An omitted manager or name keeps partial knowledge and the delegation
of an inherited open scope. An explicit `unknown` is a state of knowledge. It
is not delegation.

An explicitly selected `systemd` manager enables the current lifecycle
profile. The profile has these fields:

- A native name with a suffix.
- `unit_type`: `service`, `socket`, `target`, `timer`, `path`, `mount`,
  `automount`, `swap`, `device`, `slice`, `scope`, or `other`.
- `load_state`: loaded, not_found, masked, error, merged, stub, bad_setting,
  or unknown.
- `active_state`: active, reloading, inactive, failed, activating,
  deactivating, or unknown.
- `sub_state`: bounded free-form text, such as `running`, `exited`, or
  `dead`.
- `enabled_state`: enabled, enabled_runtime, disabled, static, alias, masked,
  generated, indirect, transient, or unknown.
- `result`, which classifies the last run: success, exit_code, signal,
  timeout, watchdog, oom_kill, core_dump, start_limit_hit, resources,
  protocol, other, or unknown.
- An optional `exit_code`. It is valid only when `result` is `exit_code`.
- A short `status_text` for evidence such as `226/NAMESPACE`.

The four state fields are the state that participants can observe. Optional
fields capture these facts:

- The `main_pid`, when a live process exists.
- The `unit_file_path`. It is checked against
  `runtime.filesystem_inventory` when that inventory is not empty.
- An `exec_start` that you can redact. Its `command_kind` is `absolute_path`
  or `redacted`. `command_redacted` forces an empty `command`.
- A `service` reference to `Node.services[].name` on the same node, as a bare
  name or as `nodes.<node>.services.<name>`. It ties a unit to the transport
  service that it starts.

A private manager identity does not authorize the use of the systemd state
fields. Richer state that is not systemd state needs an exact admitted domain
profile. The historical default for an omitted manager stays readable. But it
does not become authored systemd intent.

This surface is observed WHAT-IS state. It is different from these surfaces:

- `Node.services`, which has transport bindings.
- `conditions`, which has authored intent for monitoring and readiness.
- `runtime.processes`, which has live processes. A unit that is failed,
  disabled, static, or active and exited can have no live process.
- `runtime.container.init_process`, which has the PID-1 and init
  configuration of the container.
- `runtime.operational_policy.restart`, which has the restart policy of the
  orchestrator.
- `runtime.ssh_servers`, which has sshd policy. The lifecycle of
  `sshd.service` is the unit. The sshd directives are the SSH surface.
- The inventories of packages, software, and the filesystem.

Raw `systemctl` and `journalctl` output, unit-file text, and the payloads of
backend inspectors are not portable schema. `ExecStart` values with secrets
must be classified `redacted` and must omit the raw command (see
[ADR-035](../../decisions/adrs/adr-035-service-manager-unit-state-runtime-surface.md)).

`runtime.local_identity` records the observed local identity database. These
are the node-scoped facts of `/etc/passwd`, `/etc/group`, and sudo and
sudoers. It has these collections:

- `users` have `username`, `uid`, `primary_gid`, `primary_group`, `gecos`,
  `home`, `shell`, `supplemental_groups`, `provenance`, and `stability`. They
  also have three different status facts: `disabled`, `locked`, and
  `no_login`. A no-login shell is not the same fact as a locked password or a
  disabled account.
- `groups` have `name`, `gid`, and `members`.
- `sudo_rules` model privilege grants. They have a structured `principal`
  and `principal_kind`, `run_as_users` and `run_as_groups`, `host_scope`, and
  a portable `commands` scope. They also have `nopasswd` and a
  `command_redacted` flag. An optional `raw_entry` can have the original
  sudoers line, but only as descriptive evidence.

This is observed inventory. It is different from the top-level `accounts`
provisioning surface. Service accounts recorded here are not implicitly
compiled into account placements (see
[ADR-024](../../decisions/adrs/adr-024-local-identity-inventory-surface.md)).

`runtime.network` records container network state that the author
deliberately requires. It is different from the topology declaration in
`infrastructure`. When an author writes them, `hostname`, `domainname`, aliases and DNS names, and addresses are contract facts. The prefix, the gateway, the MAC, the backend configuration, and published bindings are also contract facts. The SDL
schema does not accept Docker network IDs, endpoint IDs, generated DNS names, and incidental
inspect output.

Keep them in evidence and in the inventory mapping ledger.
The valid portable fixture
[`docker-network-endpoint-observation.json`](../../../contracts/fixtures/experiment-core/experiment-evidence-record-v1/valid/docker-network-endpoint-observation.json)
shows the evidence side. `published_ports` keeps the container port, the host
IP, the host port, and the protocol separate. It keeps them separate from the
authored `services` declaration and from the image default
`source.build.config.exposed_ports`
(see [ADR-025](../../decisions/adrs/adr-025-container-network-realization-surface.md)).

`runtime.network_sensors` records the observed posture of passive or inline
NSM and IDS sensors on the node. Each entry has these items:

- A stable `network_sensor_id`.
- Bounded fields for the implementation, the kind, the posture, and the
  capture mode.
- Capture interfaces, such as `any`.
- `monitored_network_refs`. These name the declared networks, backed by
  switches, whose traffic the sensor observes.

The monitoring scope is different from the network attachment.
`runtime.network.endpoints` can show that a node has more than one network.
`runtime.network_sensors` states that the node observes those networks.
Configuration, log, and evidence references are checked against
`runtime.filesystem_inventory` when that inventory is not empty. Fully
qualified references such as
`nodes.suricata.runtime.network_sensors.suricata` take part in relationships,
generic reference validation, and the rewriting of module imports (see
[ADR-042](../../decisions/adrs/adr-042-network-sensor-runtime-monitoring.md)).

`runtime.service_listeners` records known listener facts in the node. A
stable listener ID is necessary. You can supply these facts independently:

- The transport protocol.
- The port or the Unix socket path.
- The bind address or interface, the address family, and the listener scope.
- An optional service reference on the same node.
- An optional reference to the owning process, or its name.
- Readiness evidence, provenance, and evidence references.
- Typed correlations to `runtime.network.published_ports`.

Missing endpoint facts stay missing. A backend operation that requires an
admitted endpoint must complete them or reject them. The surface is different
from these items:

- `Node.services`, which is the authored service identity.
- `runtime.network.published_ports`, which is host publication.
- Runtime inventories for specific protocols, such as HTTP applications, DNS,
  mail, and database services.

A wildcard address such as `0.0.0.0` or `::` is a wildcard in the namespace of
the node. A partial or wildcard description gives no access. Host exposure
stays a published-port fact. Fully qualified references such as
`nodes.web.runtime.service_listeners.gunicorn-http-ipv4` take part in
relationships, generic reference validation, and the rewriting of module
imports (see
[ADR-043](../../decisions/adrs/adr-043-runtime-service-listener-surface.md)).

`runtime.network_detection_engines` records the observed state of IDS and NDR
detection engines on the node. This state has the engine identity, parser families, inventories of rule sources, and variables for network zones and address sets. It also has output streams, reload and control channels, and evidence references. It is different from these items:

- The posture of passive sensors (`runtime.network_sensors`).
- The inventory of SIEM managers (`runtime.security_monitoring_managers`).
- The identity of software components.
- Raw filesystem evidence, HTTP applications, and transport services.

Each engine has a stable `network_detection_engine_id`. Child collections use
stable IDs for rule sources, network sets, output streams, and control
channels. File and path references are checked against
`runtime.filesystem_inventory` when that inventory is not empty. Network-set
references resolve to infrastructure entries that switches back. Fully
qualified references such as
`nodes.suricata.runtime.network_detection_engines.suricata-engine.output_streams.eve-json`
take part in relationships, generic reference validation, and the rewriting
of module imports (see
[ADR-044](../../decisions/adrs/adr-044-network-detection-engine-runtime-inventory.md)).

`runtime.applications` records the HTTP application surface of routes, APIs,
and UIs that participants can observe. This is what an adversary, defender,
agent, scanner, or evaluator can observe of the web application itself. It is
different from the transport-level `services` binding and from the host
exposure in `runtime.network`. Each entry is a `RuntimeApplicationSurface`
with these items:

- A stable `application_id`.
- An optional `service` that refers to the owning `Node.services[].name` on
  the same node, as a bare name or in the qualified form
  `nodes.<node>.services.<name>`.
- A `protocol` and `framework` classification.
- An optional `base_path`.

Each `routes` entry has these items:

- A stable `route_id`. The route `path` is data. It is never a mapping key.
  It can have path variables, and more than one method can share it.
- Normalized HTTP `methods`.
- The observable `auth_required`, `session_required`, and `auth_scheme`.
- Typed `parameters`, located by `path`, `query`, `header`, `cookie`,
  `form`, `json_body`, or `uploaded_file`.
- `responses` with a status code and a content type.
- `templates` and `static_assets` associations. These resolve to the
  observed file inventory of the node.
- `redirects`.
- `disclosures`, for the observable behavior of errors and disclosures.
- `exposed_fields`, for fixture secrets that the route shows or diagnostic
  fields that it shows on purpose.

The shared runtime sensitivity vocabulary classifies the `exposed_fields`.
`redacted` and `operator_secret` fields omit their raw value. `secret_fixture`
fields can have deliberate values of exercise fixtures (see
[ADR-026](../../decisions/adrs/adr-026-application-http-surface-inventory.md)
and
[ADR-057](../../decisions/adrs/adr-057-runtime-secret-name-classifier-boundaries.md)).

`runtime.database_services` records the logical state of databases that
participants can observe. This is what an adversary, defender, agent, scanner,
or evaluator can observe of a database itself. It is different from the
transport-level `services` binding, the host exposure in `runtime.network`,
and the HTTP surface in `runtime.applications`. Each entry is a
`RuntimeDatabaseService` with these items:

- A stable `database_service_id`.
- An optional `service` that refers to the owning `Node.services[].name` on
  the same node.
- Separate `engine`, `protocol`, and `version` facts. A PostgreSQL service is
  never modelled as `protocol: other`.
- `listeners`. These record where the database process listens: the wildcard
  `*`, an IP, a hostname, or a Unix socket path. They are not host
  publication, which stays in `runtime.network.published_ports`.
- `databases`, which have typed `schemas` and `tables`.
- `roles`. These are authorization principals local to the database. They are
  not OS accounts or top-level `accounts`.
- `grants`. These are typed privilege facts, structured by the grantee role,
  the target object, and the privileges.
- `settings`.

Each database, schema, table, and role has a stable `*_id` symbol. It is
separate from its observed `name`. Each also has an `origin` classification.
Thus engine built-ins (`template0`, `postgres`) are not mistaken for objects
that the scenario author wrote.

`settings` have a `provenance`: introspection, a configuration file, an image
default, an operator override, or a runtime default. They also have a value
classification that uses the shared runtime sensitivity vocabulary.
`redacted` and `operator_secret` settings omit their raw value. Thus
PostgreSQL secret areas never enter the model. Examples are
`primary_conninfo`, password attributes, and TLS key material.

An access edge from an application to a database uses the top-level
`relationships` graph. The relationship endpoints resolve to the runtime
application and to the database service or the logical database. A typed
`database_access` block keeps the access `role_ref` and `auth_method`
structurally validated (see
[ADR-029](../../decisions/adrs/adr-029-database-logical-state-runtime-surface.md)).

Three more typed relationship subtypes attach access detail for a specific
domain to a top-level edge. They do not type again the families that they
refer to:

- `forwarding_edge`: the target listener role of a forwarding agent, the
  redacted enrollment identity, the protocol, and the parse format.
- `service_integration`: the kind and direction of an integration from a
  platform to an engine, and its API auth principal.
- `proxy_upstream`: the upstream node and service of a reverse-proxy route,
  and its TLS-termination posture. This must agree with the
  `upstream_target` of the route.

See
[ADR-052](../../decisions/adrs/adr-052-typed-runtime-relationship-subtypes.md).

`runtime.dns_services` records the observed logical and protocol state of DNS
on the node. This state has authoritative zones, RRsets, typed common RDATA, resolver policy, and forwarders. It also has the posture of DNSSEC validation, the posture of dynamic updates, the logging posture, bounded settings, and evidence references. It is different from these items:

- `Node.services`, which has transport listeners such as UDP and TCP 53.
- The resolver client options in `runtime.container`.
- The endpoint aliases and generated DNS names in `runtime.network`.
- HTTP applications, filesystem evidence, and generic relationships.

Each service has a stable `dns_service_id` and an optional `service`
reference on the same node. Zones use stable `zone_id` values and observed DNS
names. `rrsets` group records by owner, class, type, and TTL.

Typed payloads exist for SOA, MX, SRV, TXT, A, and AAAA, with target and rdata fields. An
`other` plus `type_code` path covers other IANA RR types.
`configuration_file_refs`, `log_file_refs`, and `zone_file_refs` are checked
against `runtime.filesystem_inventory` when that inventory is not empty. Fully
qualified references such as
`nodes.dns.runtime.dns_services.bind.zones.corp.rrsets.web-a` take part in
relationships, generic reference validation, and the rewriting of module
imports (see
[ADR-039](../../decisions/adrs/adr-039-dns-service-runtime-inventory.md)).

`runtime.security_monitoring_managers` records the observed state of SIEM and
security-monitoring managers on the node. This state has these items:

- The manager identity and the ownership of transport on the same node.
- Listeners, manager modules, and components.
- Enrolled agents and agent groups.
- Content sets for detection or monitoring.
- Parsed detection definitions.
- Bounded settings and evidence references.

It is different from `Node.services` transport bindings, `runtime.processes` process snapshots, and `runtime.service_manager_units` lifecycle state. It is also different from filesystem evidence, raw logs, alert telemetry, and raw payloads of vendor rules and configuration.

Each manager has a stable `security_monitoring_manager_id`. Child collections
use stable IDs for listeners, components, agents, groups, content sets,
detection definitions, and settings. `content_sets` is the inventory of
corpora and files. `detection_definitions` is the typed manifest of the
loaded, parsed definitions from that corpus. Detection definitions keep these
items:

- The portable engine and kind, and the native ID.
- The source file and span, and the canonical digest.
- The loaded state and the state of acceptance by the parser.
- The level or severity, the predicates, and the decoder constraints.
- Correlation references, tags, and MITRE and compliance mappings.
- Optional target references.

These references resolve inside the manager:

- Agent group member references resolve to agents of the manager.
- Agent `group_refs` resolve to groups of the manager.
- Setting `component_ref` values resolve to components of the manager.
- Detection `content_set_ref` values resolve to content sets of the manager.
- Detection correlation references resolve to definitions of the manager.

File references and setting source paths are checked against
`runtime.filesystem_inventory` when that inventory is not empty. Fully
qualified references such as
`nodes.siem.runtime.security_monitoring_managers.wazuh.agents.001` take part
in relationships, generic reference validation, and the rewriting of module
imports (see
[ADR-040](../../decisions/adrs/adr-040-security-monitoring-manager-runtime-inventory.md)
and
[ADR-045](../../decisions/adrs/adr-045-security-monitoring-detection-definition-semantics.md)).

`runtime.mail_services` records the logical state of mail servers that
participants can observe. It is different from these items: transport-level
`services`, host publication in `runtime.network`, HTTP application routes,
filesystem evidence, and top-level scenario accounts. Each entry is a
`RuntimeMailService` with these items:

- A stable `mail_service_id`.
- An optional reference to `Node.services[].name` on the same node.
- Data for the engine, the version, and the name.
- Typed child records for components, listeners, domains, mailbox stores,
  mailboxes, aliases, routing rules, queues, and settings.

`listeners` bind mail protocols to transport services on the same node. The
protocols are SMTP and ESMTP, submission, IMAP and IMAPS, POP3, LMTP, Sieve,
and others. Listeners have advertised capabilities, banners, AUTH mechanisms,
and the TLS and STARTTLS posture. `mailboxes` are runtime records local to the
service.

They have an address, domain and store references, a role and
status, authentication mechanisms, and a classification of the credential
strength. Mailbox records cannot show raw passwords and hashes. `settings`
have provenance and source paths. Explicit `redacted` and `operator_secret`
classifications omit raw values. Names with the shape of credentials stay
scenario content under ADR-057.

Edges for mail clients, DNS, logging and SIEM, relays, and similar items stay
in top-level `relationships`. An edge can need semantics specific to mail. Then a typed `mail_access` block records the mail protocol, the authentication, the TLS, and the mailbox, domain, and listener references (see [ADR-038](../../decisions/adrs/adr-038-runtime-mail-service-logical-state.md)).

`runtime.identity_authorities` records the observed state of directories,
domains, realms, identity providers, cloud IAM, authorization systems, and
federation. It is not a surface for provisioning commands. It is not a copy of
the schema of Active Directory, LDAP, SCIM, SAML, OIDC, or IAM. Each authority
has these items:

- A stable `identity_authority_id`.
- Optional namespace facts such as `domain_name`, `realm`, `issuer`,
  `tenant_id`, and `base_dn`.
- Protocol and API services. These can refer to transport bindings in
  `Node.services[].name` on the same node.
- Subjects that have identity.
- Policies.
- Typed relationships for membership, trust, federation, delegation,
  ownership, synchronization, and association.

Stable OpenRAE IDs are the portable reference surface. These are
`identity_authority_id`, `service_id`, `subject_id`, `policy_id`, and
`relationship_id`. They must be unique across the local namespace of the
owning authority.

Stable object identifiers of the provider stay observed
data. Use the specific field when one exists: `distinguished_name`,
`principal_name`, `service_principal_names`, `issuer`, `tenant_id`, or
`base_dn`. If not, use a bounded `attributes` entry. Examples are AD
`objectGUID` and SID, LDAP `entryUUID`, SCIM `id` and `externalId`, SAML
NameID, and the OIDC pair of `iss` and `sub`.

The values of attributes and policy settings use the runtime sensitivity
vocabulary. Explicit `redacted` and `operator_secret` classifications omit raw
values. Under ADR-057, names with the shape of credentials do not force
omission. Local authority references resolve against all stable IDs in the
owning authority. Fully qualified references such as
`nodes.ad.runtime.identity_authorities.corp-domain.subjects.alice` take part
in top-level relationships, objectives, the rewriting of module imports, and
generic reference validation (see
[ADR-032](../../decisions/adrs/adr-032-directory-domain-identity-runtime-surface.md)).

`runtime.app_authorizations` records observed stores of role-based access
control inside applications. This is the RBAC inside a search cluster, a
key-value store, a dashboard, a threat-intel platform, or a case-management
application. It is different from the directory state of wire protocols in
`runtime.identity_authorities`. It is also different from the GRANTs of
database engines in `runtime.database_services`. Each entry is a
`RuntimeAppAuthorization` with these items:

- A stable `app_authorization_id`.
- An open `resource_vocabulary` spine discriminator: `index_pattern`,
  `cql_resource`, `redis_acl`, `app_resource`, `unknown`, or `other`. It
  names the resource space that the store governs.
- An `auth_enabled` flag.

The tier comes from the spine that refers to the authorization. The model
never declares it. Storage RBAC applies to OpenSearch, Cassandra, and Redis.
Presentation RBAC applies to dashboards, Cortex, Shuffle, and TheHive. The
children have these meanings:

- `principals` are users, service accounts, API keys, or backend roles, with
  `reserved` and `hidden` flags. A principal never stores a raw bcrypt hash,
  API key, or password. Only a `credential_classification` records its
  credential posture: `none`, `redacted`, or `operator_secret`. A principal
  name with the shape of a secret does not by itself force a redaction
  classification.
- `roles` are named local roles.
- `permission_grants` are the defining addition over a directory. Each grant
  is scoped to a resource: role reference → `actions` → `resource_patterns`.
  It has an `allow` or `deny` effect and a `resource_kind`.
- `role_mappings` bind backend roles, users, or hosts to a local role.
- `tenants` model namespace scopes.

The `resource_kind` of the grant is the one source of truth for the resource
vocabulary that an author can set. The `resource_vocabulary` of the
authorization is the declared set that the grants are validated against. An
authorization can declare a concrete `resource_vocabulary` that is not
`unknown`. Then it must have at least one permission grant with a matching
`resource_kind`. The `role_ref` values of `permission_grants` and
`role_mappings` resolve to roles that the same authorization declares. Fully
qualified references such as
`nodes.indexer.runtime.app_authorizations.opensearch-security.roles.admin`
take part in relationships, generic reference validation, and the rewriting
of module imports (see
[ADR-046](../../decisions/adrs/adr-046-app-authorization-runtime-inventory.md)).

`runtime.scheduled_jobs` records observed recurring scheduled jobs on the
node. It is only a primitive for cadence and run state. It is different from
`runtime.service_manager_units`, which has the systemd lifecycle, including
the `timer` unit kind. It is also different from the inputs and outputs of
forwarding and sync, which belong to the forwarding agent that refers to the
job. Each entry is a `RuntimeScheduledJob` with these items:

- A stable `scheduled_job_id`.
- An `enabled` flag.
- An optional `command_ref`.
- An optional `schedule`. It has a closed structural `kind` (`interval`,
  `cron`, or `calendar`) and an opaque `spec` string. The recurrence
  vocabulary is fixed by POSIX crontab, RFC 5545 RRULE, and fixed intervals.
  Thus it has no `unknown` and no `other`.
- An optional `run_state`. It records the observed `last_run` and `next_run`
  timestamps and an open `last_result` outcome: `success`, `failure`,
  `pending`, `unknown`, or `other`.

Inputs, outputs, and trigger targets are absent on purpose. This surface
encodes the cadence loop of an ENTRYPOINT in a bare container. What the loop
ships is the concern of the forwarding agent that refers to it. An event
trigger is a relationship, not a recurrence. Fully qualified references such
as `nodes.sync.runtime.scheduled_jobs.misp-pull` take part in relationships,
generic reference validation, and the rewriting of module imports (see
[ADR-047](../../decisions/adrs/adr-047-scheduled-job-runtime-inventory.md)).

`runtime.datastore_services` records the logical state of the
*non-relational* datastores of a node that participants can observe. Examples
are the OpenSearch or Elasticsearch search cluster, the Cassandra wide-column
store, and the Redis key-value store. `runtime.database_services` is
relational at its core and cannot give them their shape. Each entry is a
`RuntimeDatastoreService` with these items:

- A stable `datastore_service_id`.
- An optional `service` that refers to the owning `Node.services[].name` on
  the same node.
- An open `engine` fact.
- An open `data_model` spine discriminator: `search_index`, `wide_column`,
  `key_value`, `relational`, `unknown`, or `other`.

The discriminator drives a required-profile guard. Thus an instance with too
little data fails validation:

- A `search_index` requires at least one `partition` with `kind: index` and
  shard and replica geometry. A search cluster can also record a native UUID,
  aggregate counts of nodes, shards, and documents, and the store size
  normalized to bytes. Each index partition can record a native UUID, the counts of live and deleted documents, and the store size normalized to bytes. It can also record the creation timestamp and an open or closed status.
- A `wide_column` store requires at least one `keyspace` partition with a
  `replication_strategy` and a `replication_factor`.
- A `key_value` store requires a `persistence` profile. It rejects
  partitions of the relational object tree (`keyspace` and
  `column_family`).

`cluster`, `persistence`, and `transport_security` are single nested
postures. `nodes`, `partitions`, `templates`, `mappings`, and `settings` are
child collections with IDs. `templates` and `mappings` are bounded manifests.
They are not raw engine payloads:

- Templates have index patterns, selected settings, optional mapping
  references, digests, and evidence references.
- Mappings have partition references, a census of field counts and types, the dynamic policy, and the count of dynamic templates. They also have the posture of date detection, schema digests, and evidence references.

A concrete `search_index` service must have at least one structured mapping
manifest. `aliases`, `lifecycle_policies`, `ingest_pipelines`,
`pubsub_channels`, `queues_streams`, and `backup_targets` stay simple lists of
reference names.

Each `node` also has these items:

- Engine provenance and runtime posture that do not depend on a product:
  `engine_version`, `build_hash`, `build_type`, the initial and maximum byte
  limits `heap_init_bytes` and `heap_max_bytes`, and `memory_locked`.
- A typed `plugins` inventory for each node:
  `RuntimeDatastoreEnginePlugin{plugin_id, name, version}`. This keeps the
  version of each plugin, which the old `engine_plugins` list at service
  level lost.
- A typed `endpoints` inventory:
  `RuntimeDatastoreNodeEndpoint{endpoint_id, role, protocol, address, port}`.
  Its open taxonomy of `client` and `peer` roles tells the listener for
  participants apart from the listener between nodes. It does not name the
  protocol of an engine. It replaces the one ambiguous node `address`.

The IDs of node plugins and endpoints share the namespace of stable IDs of
the full datastore service. You can target them as nested references (see
[ADR-058](../../decisions/adrs/adr-058-datastore-node-engine-provenance-and-endpoints.md),
which amends ADR-048).

`settings` use the shared runtime sensitivity vocabulary. Explicit
`redacted` and `operator_secret` classifications omit raw values. Setting
names with the shape of credentials stay scenario content, unless the author
marks the value as held back. `datatype_census` stays a census of key-value
datatypes.

It is not a count of search-index documents. The surface delegates
RBAC inside the application to `runtime.app_authorizations` through the string
`authorization_ref`. This resolves to an `app_authorization_id` on the same
node. Thus the surface has no embedded principal, role, or grant. Fully
qualified references such as
`nodes.indexer.runtime.datastore_services.opensearch-store.partitions.alerts-index`
and
`nodes.indexer.runtime.datastore_services.opensearch-store.mappings.alerts-mapping`
take part in relationships, generic reference validation, and the rewriting
of module imports (see
[ADR-048](../../decisions/adrs/adr-048-datastore-service-runtime-inventory.md)).

`runtime.platform_applications` records the declared logical state of the
platform application of a node that participants can see. Each entry has
these items:

- A stable `platform_application_id`.
- An optional `service` reference on the same node.
- Product metadata.
- `capabilities` that can be composed and that do not depend on a provider.

The capability kinds are `threat_intelligence_management`,
`intelligence_exchange`, `case_management`, `analysis_execution`,
`workflow_automation`, `analytics_presentation`, `unknown`, and `other`. One
application can declare more than one capability. A capability describes
only a functional role. It does not imply a product, a configuration profile,
loaded content, policy, a transport binding, execution, or completeness.

`platform_kind` and `content_objects` stay accepted as deprecated compatible
input. `platform_kind` is only a classification. `content_objects` stays a
bounded manifest. It has a typed `kind`, bounded `attributes`, typed
`references`, `marking_refs`, and `evidence_refs`. It never has a raw object
body.

Neither field implies a capability. In an application, all stable IDs
of children share one namespace. Legacy content-object `references` resolve to
sibling `content_object_id` values. `marking_refs` resolve to sibling
`marking_id` values. The string `authorization_ref` resolves to an
`app_authorization_id` on the same node. Fully qualified references such as
`nodes.tip.runtime.platform_applications.opencti.capabilities.exchange` take
part in relationships, generic reference validation, and the rewriting of
module imports (see
[ADR-049](../../decisions/adrs/adr-049-platform-application-runtime-inventory.md)).

`runtime.forwarding_agents` records the observed state of forwarding and
intel-sync agents on the node. This is the shipping spine on the agent side:
source, transform, ship target, and buffer. Two surfaces cannot give it its
shape. These are the *manager* half of SIEM and security monitoring
(`runtime.security_monitoring_managers`) and the detection-engine *consumer*
(`runtime.network_detection_engines`). Each entry is a
`RuntimeForwardingAgent` with these items:

- A stable `forwarding_agent_id`.
- An open `agent_kind` spine discriminator: `log_forwarder`,
  `content_sync`, `unknown`, or `other`.
- `sources`: tailed paths, API pulls, queues, or listening sockets as
  inputs.
- `transforms`: `passthrough`, `parse`, or `ioc_to_rule`.
- `ship_targets`: downstream endpoints for event ingestion, enrollment, or
  both.
- An optional `buffer_policy`: the posture of the queue and of back
  pressure.
- `reload_channels`: downstream sockets for rule reloads.
- Bounded `settings`.

The discriminator drives a required-profile guard:

- `log_forwarder` requires a `buffer_policy` and at least one `ship_target`
  with an ingestion endpoint. It rejects all `ioc_to_rule` transforms.
- `content_sync` requires at least one `api_pull` source, one `ioc_to_rule`
  transform, and one `reload_channel`. It rejects a `buffer_policy` and all
  enrollment endpoints of ship targets.

A concrete `target_node_ref` of a ship target resolves to a defined node. A
`target_service_ref` resolves to a service on the referenced node. If there
is no node reference, it resolves to a service on the owning node. The
enrollment identities of ship targets use the closed lattice `none`,
`redacted`, and `operator_secret`. They have no field for a raw value.

Forwarding settings use explicit redaction classifications to omit raw
values. They do not use omission that comes from names. A
`runtime.scheduled_jobs` entry gives the cadence. A relationship forwarding
edge gives the trust edge between nodes. This surface types neither of them
again. Fully qualified references such as
`nodes.sensor.runtime.forwarding_agents.wazuh-sidecar.ship_targets.manager`
take part in relationships, generic reference validation, and the rewriting
of module imports (see
[ADR-050](../../decisions/adrs/adr-050-forwarding-agent-runtime-inventory.md)).

Top-level `forwarding_agents` uses the same `RuntimeForwardingAgent` model
for infrastructure forwarders off the nodes. These forwarders are not
inventoried scenario nodes. A relationship `forwarding_edge.forwarder_ref`
can resolve to either registry. `forwarding_agent_id` values are unique
across both. An agent at scenario level has no owning node. Thus a concrete
`target_service_ref` on its ship target must also name a concrete
`target_node_ref`.

`runtime.orchestration_authorities` records the observed state of authorities
on the node that spawn containers. This is the authority to *spawn*
containers or workloads through a control interface. Examples are a SOAR
orchestrator or an analyzer engine that has `docker.sock` read-write.

`RuntimeControlInterface` (`runtime.local_control_interfaces`) types the
docker.sock *shell*, which is a read-write Unix socket that is present. But it
has no field for what the holder can *do*. This family has the spawn
contract. Each entry is a `RuntimeOrchestrationAuthority` with these items:

- A stable `orchestration_authority_id`.
- An open `engine` taxonomy: `docker`, `containerd`, `podman`, `kubernetes`,
  or `cri_o`.
- An optional `scope`.
- Typed `spawn_templates`, each with an image and a purpose.
- An optional `lifecycle_policy`.
- Typed `realized_children`, which are the observed spawned workloads.
- An open `privilege_class` discriminator: `host_root_equivalent`,
  `namespaced`, `unknown`, or `other`.

The `control_interface_ref` is the `control_interface_id` of a
`RuntimeControlInterface` on the same node. The surface refers to it and
never copies it. It resolves at scenario scope. The discriminator drives a
required-profile guard.

A `host_root_equivalent` authority requires a
concrete `control_interface_ref`, in the model. At scenario scope, that
interface must resolve to a read-write docker socket. This is a read-write
`unix_socket` whose path ends in `docker.sock`. Fully qualified references
such as
`nodes.soar.runtime.orchestration_authorities.shuffle-orborus.spawn_templates.worker`
take part in relationships, generic reference validation, and the rewriting
of module imports (see
[ADR-051](../../decisions/adrs/adr-051-orchestration-authority-runtime-inventory.md)).

`source` identifies the artifact of the node by a `name` and a `version` that
do not depend on a provider. The artifact can be a custom-built container
image. Then the optional `source.build` block records its observable build and
provenance facts. It does not make a container engine the normative
deployment model. `build` captures these items:

- The `base_image` and the `base_image_digest`.
- The `dockerfile_path` and structured `instructions`. Each instruction has a
  typed `instruction` kind and tokenized `arguments`. The model does not
  store the raw recipe text on purpose. The reason is that `${...}` in shell
  or Dockerfile syntax would collide with SDL variable substitution.
- The `layers` chain. Each layer has a `digest`, `created_by`, a `size`, and
  an `empty` flag.
- `build_args` with a `value_classification`. Secret build arguments are
  redacted, not recorded. The exception is `secret_fixture` exercise values
  that are explicitly disclosed.
- `copied_sources`. These map a `source_path` in the build context to a
  `destination_path` in the image.
- `config`. This records the *defaults* of the image: the entrypoint, the
  command, the working directory, the exposed ports, the `labels` with native
  keys, and `default_environment`.
- `source_inputs`. These map the inputs of a source package to runtime
  destinations, with optional checksums.
- `attestation`. This records the attestation `status` (availability)
  separately from `verification` (the result). Thus "no attestation that the
  registry shows" is a separate fact that can be shown false. It is not an
  inferred failure of verification.

The image default `config` facts stay separate from the effective runtime
facts under `runtime.container`. The same value can occur in both with
different meanings. See
[ADR-023](../../decisions/adrs/adr-023-container-image-build-provenance-surface.md).

---

## Infrastructure

Maps node names to deployment parameters.

```yaml
infrastructure:
  corp-switch:
    count: 1
    properties:
      cidr: 10.0.0.0/24
      gateway: 10.0.0.1
      internal: true                    # blocks internet egress
    acls:                               # network access controls (from CybORG NACLs)
      - name: allow-dmz-https
        direction: in
        from_net: dmz-switch
        protocol: tcp
        ports: [443]
        action: allow
      - name: deny-dmz-default
        direction: in
        from_net: dmz-switch
        action: deny

  web-server:
    count: 1                            # shorthand: web-server: 1
    links: [corp-switch]
    dependencies: [db-server]
    properties:                         # per-link IP assignments
      - corp-switch: 10.0.0.10
```

**Shorthand:** `web-server: 3` expands to `{count: 3}`.

`links` are switch/network connectivity references, not arbitrary infrastructure edges. If a node has attached `conditions`, its `count` must stay at `1` so the condition-to-node binding remains unambiguous. Per-link IP assignments must be valid IP addresses within the linked switch's CIDR.

ACL rule `name` is optional, but when present it must be unique within that infrastructure entry and can be targeted directly as `infrastructure.<infra>.acls.<acl_name>`.

---

## Features

Software deployed onto compute nodes. Three types: Service, Configuration, Artifact.

```yaml
features:
  nginx:
    type: Service
    source: nginx-1.24
  php-config:
    type: Configuration
    source: php-8.2-config
    dependencies: [nginx]               # deployed after nginx; cycles rejected
  log-agent:
    type: Artifact
    source: filebeat-8
    destination: /opt/filebeat
    environment: ["ELASTICSEARCH_HOST=10.0.0.5"]
```

Feature dependencies are hard same-node prerequisites at runtime. A node can bind a feature whose declared dependency is not also bound on that same node. Then runtime compilation emits a diagnostic and the plan is invalid. Compilation does not silently ignore the missing prerequisite.

---

## Conditions, propositions, and assertions

`conditions` describe executable probe implementations. They do not define
portable truth by themselves. A condition may bind to a proposition that says
what the probe observes.

```yaml
conditions:
  web-alive:
    proposition: web-alive
    command: "curl -sf http://localhost/ || exit 1"
    interval: 15
    timeout: 5
    retries: 3
    start_period: 30
  scanner:
    source: vuln-scanner-pkg            # alternative: library-based check
```

Must have either `command` + `interval` or `source`, not both.

`propositions` are backend-neutral statements about finite subjects and typed,
semantically grounded properties. Observed-state propositions name the authored
evidence requirements needed to decide them. `assertions` apply a role and
polarity to a proposition without redefining it.

```yaml
propositions:
  web-alive:
    description: The governed web service responds successfully.
    subjects: [nodes.web.services.https]
    basis: observed_state
    predicate:
      kind: boolean
      property: service-alive
      semantic_ref: urn:raes:observable:service-alive
      operator: equals
      expected: true
    evidence_requirements: [web-health-evidence]

assertions:
  web-alive-at-completion:
    proposition: web-alive
    role: postcondition
    polarity: positive
  web-alive-before-action:
    proposition: web-alive
    role: precondition
    polarity: positive
```

Portable truth outcomes are `true`, `false`, `unknown`, and `unsupported`.
`unsupported` reports an admitted capability limit; it is not a logical truth
value. Structural validity, evidence provenance, digest identity, and
behavioral equivalence remain separate claims.

---

## External classifications

Weakness and behavior classifications use standalone
[external concept bindings](../../../specs/concept-authority/external-concept-bindings.md),
not native SDL fields. See the
[migration guide](../../migration/external-classifications.md) for historical sources.
Route assertions use the exact route subject, never an implied node-level claim.

---

## Scoring: removed from the SDL

The OCR-inherited SDL scoring pipeline
(`conditions → metrics → evaluations → TLOs → goals`) and the CybORG
`agents.reward_calculator` label were removed from the authoring language by
[ADR-073](../../decisions/adrs/adr-073-scoring-reward-language-scope.md). The
`metrics`, `evaluations`, `tlos` (Training Learning Objectives), and `goals`
sections are no longer SDL surfaces.

`conditions` remain first-class probe definitions, but backend-neutral truth is
expressed through `propositions` and role-constrained `assertions` (see
[Objectives](#objectives)). A scenario can genuinely need a graded score, cumulative reward, pass/fail evaluation, or a leaderboard value. That concern lives in the experiment/evaluator plane, never as authored SDL. The plane has experiment-core contracts
(`experiment-task-v1` metric definitions, `experiment-study-v1` analysis plans;
[ADR-055](../../decisions/adrs/adr-055-experiment-core-contract-boundary.md)),
the evidence/measure contracts (`experiment-evidence-record-v1`,
`experiment-derived-measure-v1`;
[ADR-064](../../decisions/adrs/adr-064-experiment-evidence-and-measure-contract-boundary.md)),
and the backend Evaluator ([ADR-069](../../decisions/adrs/adr-069-cage-2-replication-architecture.md)).

---

## Entities

Recursive team/organization hierarchy with exercise roles and OCR-style
fact maps.

```yaml
entities:
  blue-team:
    name: Blue Team
    role: Blue
    mission: Defend infrastructure
    facts:
      department: SOC
      primary-shift: nights
    entities:
      alice: {name: Alice}
      bob: {name: Bob}
  red-team:
    name: Red Team
    role: Red                           # White, Green, Red, Blue
```

Nested entities are referenced via dot-notation: `blue-team.alice`.

---

## Orchestration: injects, events, scripts, stories

Entity endpoints are optional but must be paired when present; they do not
declare participants or select physical execution targets. Ordinary injects
and events need no participant or script/story. The accepted
[external-trigger semantics](../../../specs/sdl/external-injects.md) bind fresh
occurrences to admitted realizations and outcome evidence. They preserve this
authoring syntax and distinguish world effects from optional participant
delivery; see the [worked cases](external-inject-cases.md).

```yaml
injects:
  phishing-email:
    source: phishing-pkg
    from_entity: red-team
    to_entities: [blue-team]

events:
  attack-wave:
    assertions: [scanner-ready]        # precondition assertion
    injects: [phishing-email]

scripts:
  main-timeline:
    start_time: 5 min                  # OCR units: y, mon, w, d, h, m/min, s/sec, ms, us, ns
    end_time: 2 hour
    speed: 1.0
    events:
      attack-wave: 30 min

stories:
  exercise:
    speed: 1
    scripts: [main-timeline]
```

Sub-second durations are rounded up to the nearest second, so `1 ms`,
`1 us`, and `1 ns` all parse as `1`.

---

## Content

Data placed into scenario systems. Adapted from CyRIS `copy_content`.

```yaml
content:
  phishing-emails:
    type: dataset
    target: exchange-server
    destination: /var/mail/
    format: eml
    sensitive: true
    items:
      - name: "Q3 Budget.eml"
        tags: [phishing, macro]
  flag-file:
    type: file
    target: victim
    path: /var/www/html/flag.txt
    text: "FLAG{found_it}"
  seed-data:
    type: dataset
    target: database
    source: customer-pii-seed          # large dataset via package reference
    format: sql
```

`target` is required for every content entry. Normally it references a compute node,
not a switch/network node. When ordinary node placement cannot establish
required service-owned state, `service_materialization` binds that content to a
named service on the same compute node:

```yaml
content:
  company-mail:
    type: dataset
    target: mail
    source: company-mail-corpus
    format: message-set-v1
    service_materialization:
      target_service_ref: nodes.mail.services.imap
      interface_profile: service-content
      profile_version: "1"
      requirements:
        operation: ensure-owned-items
        conflict_policy: reject-unowned-collision
        readback: canonical-content-digest
      readback_assertion_refs: [company-mail-visible]
      evidence_requirement_refs: [company-mail-readback]
      observation_boundary_refs: [participant-mail-view]
```

Search-index schema is a separate closed profile because field-schema
reconciliation has different desired state and readback from inserting owned
items:

```yaml
content:
  job-index-schema:
    type: dataset
    target: analysis
    service_materialization:
      target_service_ref: nodes.analysis.services.search
      interface_profile: service-search-index-schema
      profile_version: "1"
      requirements:
        operation: ensure-search-index-field-schema
        conflict_policy: reject-unowned-collision
        readback: canonical-portable-field-schema-digest
        field_semantics:
          key: exact-token
          status: exact-token
          relations: exact-token
      readback_assertion_refs: [job-index-schema-visible]
      evidence_requirement_refs: [job-index-schema-readback]
      observation_boundary_refs: [participant-search-view]
```

The portable semantic set also includes `full-text`, `integer`, `temporal`, and
`boolean`. Native mapping types, index names, endpoints, and queries remain in
backend-private configuration. A profile claim admits the operation; only fresh
native readback projected to the declared portable fields proves it.

The interface profile does not describe product APIs. It requires the backend to reconcile the ordinary content through the named service, reject unowned-item collisions, and preserve declared tenant/reset ownership. The backend must also return independent digest readback that can satisfy the observed-state postcondition and participant projection. Backend profile support is separate from ordinary
`file`/`dataset`/`directory` support. The normative contract is
`specs/sdl/initial-service-state.md`.

`file` content requires `path`; ordinary `dataset` content requires either
`source` or non-empty `items`; the schema-only profile permits neither;
`directory` content requires `destination`.

---

## Accounts

Curated scenario/provisioning account resources within scenario nodes. Adapted
from CyRIS `add_account`.

```yaml
accounts:
  phished-user:
    username: jane
    node: workstation-01
    groups: [Users]
    password_strength: medium           # weak, medium, strong, none
    mail: jane@example.test
  app-service:
    username: appsvc
    node: web-server
    password_strength: weak
    auth_method: password               # password, key, certificate
    credential_bindings:
      - credential_id: primary-login
        purpose: primary_authentication
        auth_method: password
        material:
          classification: secret_fixture
          value: deliberately-weak-fixture
      - credential_id: operator-bootstrap
        purpose: administrative_authentication
        auth_method: certificate
        material:
          classification: operator_secret
          reference_id: operator-secret.web-bootstrap
```

`username` and `node` are required. `node` must reference a compute node, not a switch/network node.
Directory users, groups, service principals, devices, IAM roles, IdP
applications, and federation subjects belong in
`nodes.<node>.runtime.identity_authorities` when they are observed
identity-authority inventory. A top-level account may intentionally mirror one of those subjects when the scenario needs a provisioned or participant starting credential. But that account is a second authored resource, not the directory model itself.

Credential bindings are nested under their owning account. Fixture literals
are deliberate authoritative scenario content; operator secrets are represented
only by safe logical references. Generic plans, snapshots, diagnostics, and
participant views are value-free unless an explicit governed participant view
authorizes disclosure of one exact fixture binding. See the normative
[account credential binding specification](../../../specs/sdl/account-credential-bindings.md).

---

## Identity domains

Authored identity-domain realization intent. This is separate from observed
`nodes.*.runtime.identity_authorities` inventory.

```yaml
identity_domains:
  corp:
    profile: active_directory
    dns_name: corp.example
    netbios_name: CORP
    authority_account_ref: domain-admin

accounts:
  domain-admin:
    username: Administrator
    node: dc
  web-service:
    username: svc-web
    node: workstation
    spn: HTTP/workstation.corp.example
    domain_ref: corp

relationships:
  dc-role:
    type: domain_controller_for
    source: dc
    target: corp
    domain_controller: {}
  workstation-join:
    type: joins_domain
    source: workstation
    target: corp
    domain_join:
      controller_refs: [dc]
```

Every domain has a compute node controller, and joins list explicit same-domain controller candidates. The authority account lives on a controller, and domain-bound accounts live on participating nodes. SPNs require `domain_ref`; the domain is
never inferred from the SPN or node operating system. See the
{download}`normative topology specification <../../../specs/sdl/authored-domain-topology.md>`.

---

## Relationships

Typed directed edges between any named scenario elements. Adapted from STIX Relationship SROs.

Participant relationships use `type: participant` with a typed `participant`
detail. The kinds are `coordination`, `delegation`, `cooperation`, `competition`
and `supervision`. Both endpoints name distinct agents. A sparse declaration
is complete at its declared abstraction:

```yaml
entities:
  researchers: {}
agents:
  lead: {entity: researchers}
  peer: {entity: researchers}
relationships:
  shared-work:
    type: participant
    source: agents.lead
    target: agents.peer
    participant: {kind: cooperation}
```

Optional action, objective, behavior, authority, scope and observation references
refine the declaration and are checked when supplied. Delegation and supervision
can also reference an existing mixed-control specification. A relationship
does not grant permissions, trigger a control handoff, disclose observations,
or request evidence collection. Reciprocal relationships require explicit
edges. See the {download}`participant relationship specification
<../../../specs/sdl/participant-relationships.md>` for refinement rules and the
boundary between declared intent and runtime occurrences.

```yaml
relationships:
  exchange-auth:
    type: authenticates_with
    source: exchange-service
    target: ad-ds
  domain-trust:
    type: trusts
    source: child-domain
    target: parent-domain
    properties:
      trust_type: parent-child
      trust_direction: bidirectional
  sso:
    type: federates_with
    source: adfs
    target: azure-ad
    properties: {protocol: SAML}
  app-to-db:
    type: connects_to
    source: webapp
    target: postgres
    properties: {protocol: tcp, port: "5432"}
```

Types: `authenticates_with`, `trusts`, `federates_with`, `connects_to`,
`depends_on`, `manages`, `replicates_to`, `domain_controller_for`, and
`joins_domain`.

Relationship endpoints resolve against the scenario's named elements. These
elements are:

- Top-level section keys, nested entity dot-paths, variables, other
  relationships, and content item `name` values.
- Named service bindings (`nodes.<node>.services.<service_name>`).
- Runtime service listener refs
  (`nodes.<node>.runtime.service_listeners.<listener_id>`).
- Runtime identity-authority refs
  (`nodes.<node>.runtime.identity_authorities.<identity_authority_id>` and nested
  `.services.<service_id>`, `.subjects.<subject_id>`, `.policies.<policy_id>`,
  or `.relationships.<relationship_id>` refs).
- Runtime DNS refs (`nodes.<node>.runtime.dns_services.<dns_service_id>` and
  nested `.zones.<zone_id>` or `.zones.<zone_id>.rrsets.<rrset_id>` refs).
- Named network sensor refs
  (`nodes.<node>.runtime.network_sensors.<network_sensor_id>`).
- Named network detection-engine refs
  (`nodes.<node>.runtime.network_detection_engines.<network_detection_engine_id>` and nested
  `.rule_sources.<source_id>`, `.network_sets.<set_id>`,
  `.output_streams.<stream_id>`, or `.control_channels.<channel_id>` refs).
- Named security-monitoring manager refs
  (`nodes.<node>.runtime.security_monitoring_managers.<security_monitoring_manager_id>` and nested
  `.listeners.<listener_id>`, `.components.<component_id>`,
  `.agents.<agent_id>`, `.agent_groups.<group_id>`,
  `.content_sets.<content_id>`, or `.settings.<setting_id>` refs).
- Named datastore service refs
  (`nodes.<node>.runtime.datastore_services.<datastore_service_id>` and nested
  `.nodes.<node_id>`, `.partitions.<partition_id>`, or `.settings.<setting_id>`
  refs).
- Named platform application refs
  (`nodes.<node>.runtime.platform_applications.<platform_application_id>` and
  nested `.capabilities.<capability_id>`, `.organizations.<organization_id>`,
  `.tenants.<tenant_id>`,
  `.content_objects.<content_object_id>`, `.markings.<marking_id>`,
  `.upstream_bindings.<binding_id>`, `.connectors.<connector_id>`, or
  `.settings.<setting_id>` refs).
- Named ACL rules (`infrastructure.<infra>.acls.<acl_name>`).

Bare refs like `webapp` are valid when they are unambiguous. Any top-level section key may also be referenced explicitly as `<section>.<name>`, for example `nodes.webapp`, `features.postgres`, `accounts.db-admin`, or `infrastructure.dmz-net`. Content items may be referenced as `content.<content_name>.items.<item_name>` when a bare item `name` would collide with some other named element.

---

## Agents

Role-neutral scenario participants. Adapted from CybORG CAGE Challenge. This section is also the SDL-authoring surface for declarative participant framing (ACT-601, ADR-020). It covers all five framing facets the language guarantees: identity, role, starting conditions, authority anchors, and operating scope.

```yaml
agents:
  red-agent:
    affiliations: [red-team]            # optional organization, not identity
    role: red                          # optional direct role override
    actions: [Scan, Exploit, Escalate]
    starting_accounts: [phished-user]   # references accounts section
    starting_assertions: [beacon-online-before-start]  # precondition assertion
    initial_knowledge:
      hosts: [user0]                    # known at scenario start
      subnets: [user-net]
      services: [ssh]                   # references nodes.*.services[].name
      accounts: [helpdesk-user]         # references accounts section
    authority_anchors:                  # declared bases for what the participant
      - red-team                        # may or is expected to do in scenario
      - red-controls-vm                 # meaning (entities, relationships, ...)
    allowed_subnets: [user-net, corp-net]
    operating_scope:                    # broader targetable scope beyond subnets
      - corp-net
      - user-net
    interactive_access:                 # explicit access-carrier availability
      primary-shell:                    # stable participant-local declaration id
        target_ref: user0               # compute-node ref; bare or nodes.user0
        channel: ssh                    # ssh, rdp, or a typed profile binding
        account_ref: phished-user       # optional; same compute node + starting account
```

The CybORG-inherited `agents.reward_calculator` label was removed from the SDL by
[ADR-073](../../decisions/adrs/adr-073-scoring-reward-language-scope.md): it was
an unbound free-text label that named a reward class running outside participant
perception. Reward now lives in the experiment/evaluator plane (ADR-055/064/069),
not as an authored SDL agent field.

The `agents` map key is participant identity. `affiliations` is optional and
references distinct flattened `entities` names; shared affiliation never merges
participants. One declaration may denote a composite autonomous subject without
listing components. Direct `role` wins; otherwise exactly one affiliation may
supply its entity role.

Zero or multiple affiliations supply no inherited role.
See [ADR-109](../../decisions/adrs/adr-109-participant-identity-and-objective-assignment.md)
and the [migration guide](../../migration/participant-identity.md).
`initial_knowledge.hosts` references compute node names, `subnets`
references switch-backed infrastructure names, `services` references service
names declared in `nodes.*.services`, and `accounts` references entries in the
`accounts` section. `allowed_subnets` follows the same switch-backed
infrastructure rule.

`starting_assertions` lists precondition assertions, giving the authoring
surface a declarative hook for participant-relevant starting state without
equating a probe command with truth. `authority_anchors`
references any declared scenario element (entities, relationships, content, nodes, …) that anchors what the participant is allowed or expected to do in scenario meaning. These are SDL-level anchors, not control-plane authentication or bearer-token identity. `operating_scope` references
targetable named scenario elements (subnets, hosts, services, content) that
define the boundary of where the participant may act or observe. It generalises `allowed_subnets`, which remains restricted to switch-backed infrastructure.

`interactive_access` is a keyed registry of authored access-carrier
availability. Each value is closed. `target_ref` resolves to a compute node.
`channel` is `ssh`, `rdp`, a typed domain-profile binding, or a whole-field variable
before instantiation. Any other string is a parse error.

An optional `account_ref` resolves to an account on that compute node that is already in the participant's
`starting_accounts`. A typed channel uses the owner of
[ADR-120](../../decisions/adrs/adr-120-owned-and-admitted-typed-descriptor-profiles.md):
`sdl-authoring-input-v1`, the JSON Pointer of the field, phase `authoring`, use
`constraint` and context `participant-interactive-access-channel`. Planning refuses
it unless the target admits its exact profile semantics. The same concrete target/channel pair may
appear only once per participant after bare/qualified reference normalization;
different participants may declare it independently. Stable registry keys are
portable local identifiers and mapping order has no priority or fallback
meaning.

Absence means no authored interactive access. The SDL never infers this field
from OS, role, image, services, listeners, ACLs, ports, accounts, or
credentials. A declaration is not a hostname, URL, port, credential, or caller authentication rule. It is also not an operating-scope grant, tool/action contract, runtime session, or evidence that a backend realized access.

Each of `starting_assertions`, `authority_anchors`, and `operating_scope`
accepts `${var}` placeholders that resolve through the declared `variables`
section. Symbol-defining keys (agent names) remain stable identifiers and
must not be variables.

This section captures the authoring-layer guarantees of ACT-601. Broader
participant concerns — behavior semantics, visibility, trajectories,
budgets, verifier/reward — remain owned by separate ecosystem requirements
(ACT-602, ACT-606, SEM-208, ...) and are not fully represented by the `agents`
section.

Broader participant concerns are treated as first-class ecosystem surfaces,
even where the current SDL syntax does not expose their full shape. Those
concerns include:

- participant-visible tool and affordance surfaces
- participant control-context artifacts such as directives and policies
- decision-surface exposure policies describing what is visible or hidden to a
  participant
- trajectory, episode, benchmark, verifier, and reward assets
- concrete participant implementations, which remain distinct from authored
  participant intent and from backend realization

That distinction is important: the SDL describes participant intent and
scenario meaning, while processors, backends, and participant implementations
remain separate apparatus surfaces.

---

## Forwarding agents

The top-level `forwarding_agents` list declares scenario-scoped logical
forwarders. Each element carries a stable `forwarding_agent_id`; relationship
subtypes may reference it from a `forwarding_edge`. This list is distinct from
`nodes.<node>.runtime.forwarding_agents`, which places the same logical family
on one node.

## Action contracts

`action_contracts` describe participant-visible actions as declared behavior:
their applicability, intended and side effects, failure classes, interactions,
and fidelity basis. They do not embed runner commands or claim that a backend
can realize the action.

```yaml
action_contracts:
  inspect-portal:
    semantic_version: 1.0.0
    lifecycle_state: active
    behavioral_granularity: atomic
    procedure_basis: bounded inspection of the declared portal
    realization_profile: backend-declared
```

## Observation boundaries

`observation_boundaries` define an information projection for a participant:
what begins observable or hidden, what may become discovered, and which evidence
supports the transition. They describe scenario meaning, not UI filtering or
control-plane authorization.

```yaml
observation_boundaries:
  red-view:
    projection_basis: participant-local view of the declared environment
    observable_refs: [content.task-brief]
    hidden_refs: [nodes.portal]
    evidence_refs: [content.terminal-output]
```

## Outcome interpretation rules

`outcome_interpretation_rules` state how participant action outcomes,
observations, objective results, and evidence claims are interpreted. They keep
the meaning of an observation separate from graded scoring or evaluator output.

```yaml
outcome_interpretation_rules:
  inspect-portal-outcome:
    semantic_version: 1.0.0
    participant_scope: participant_local
    observation_point_basis: inspect-portal terminal observation
    interpretation_basis: retained terminal evidence supports the local outcome
```

## Behavior specifications

First-class participant behavior specifications name, version, and validate an
aggregate over existing participant behavior surfaces. They do not replace
`agents`, action contracts, observation boundaries, outcome interpretation
rules, authority refs, backend feature claims, or runtime evidence.

```yaml
behavior_specifications:
  red-scan-behavior:
    semantic_version: 1.0.0
    lifecycle_state: active
    participant_refs: [red-agent]
    participant_role_refs: [red]
    action_contract_refs: [scan]
    observation_boundary_refs: [red-view]
    outcome_interpretation_rule_refs: [red-outcome]
    authority_scope_refs:
      - nodes.web-server.services.https
    behavior_mode: policy-directed
    realization_profile_ref: participant-implementation-manifest:red-agent
    backend_feature_support_refs: [behavior_history]
    evidence_contract_refs: [participant-behavior-history-event-stream-v1]
    tool_affordances:
      scanner:
        tool_ref: scanner-package
        action_contract_refs: [scan]
        observation_boundary_refs: [red-view]
    extension_policy: governed-extension
    extensions:
      x-acme:review-note:
        owner: acme
        note: behavior spec reviewed for the exercise package
```

Refs fail closed. Participants must resolve to declared `agents`, and roles must match roles of agent-bound entities. Action contracts and observation boundaries must resolve to their registries. Outcome rules must resolve to `outcome_interpretation_rules`. `authority_scope_refs` must resolve to eligible authority scopes: participants, organizations, resources, or relationships.

Behavior surfaces such as action contracts and observation boundaries are also eligible. Propositions, assertions, conditions, narrative entries, and variation points are never eligible. `behavior_mode` is validated against the
governed `participant-decision-surface-modes` vocabulary.
External behavior classifications use standalone concept binding documents.
ATT&CK, ATLAS and NIST CSF remain optional pinned source catalogs, not governed
SDL scopes. A binding is an authored interpretation, not evidence of execution,
realization or conformance.

`tool_affordances` is a closed, participant-local mapping. Its keys identify
authored affordance bindings; each value may name one governed scenario
`content` identity and must name non-empty action-contract and observation-
boundary sets.

Behavior specifications may be declared locally or exported by a reusable
module. References to the unit's declarations are rewritten into each import's
namespace. Other references resolve against the complete composed scenario;
missing or ambiguous targets fail validation. `participant_role_refs` selects
all matching participants across that scenario, including unexported ones.
Use explicit `participant_refs` when a reusable tool binding must select only
the unit's own participants. Namespacing does not silently narrow a role.

Authored refs must use exported names; `__private` is reserved for composition.
Behavior `semantic_version` labels must be nonblank. See the
[composition decision and migration guidance](../../decisions/issue-297-behavior-authoring.md).
Reusing or importing a behavior specification reuses its mixed-control
permissions. It creates, copies, or replays no control occurrence. Each
application of a permission is its own occurrence, and no declaration grants
live runtime authorization.

The binding reference `behavior_specifications.<spec>.tool_affordances.<id>`
must be explicitly classified by each referenced observation boundary.
Presence means authored availability only. Visibility, apparatus support, eligibility, admission, realization, effects, constraints, and evidence remain on their existing contracts. They do not follow from the binding.

An imported unit's `tool_ref` binds the unit's own content, bare or as
`content.<name>`. A bare name given to two declarations fails composition,
as it does in the unit alone. See the
[tool authoring decision](../../decisions/issue-298-tool-authoring.md).

A participant tool profile is the `tool_affordances` of one behavior
specification together with that specification's participant and role
selection. There is no separate profile section. The specification address
identifies the profile, and each binding keeps its own address. A binding may
add `participant_refs` and `participant_role_refs`. These selectors only
narrow the specification's selection:

```yaml
behavior_specifications:
  toolkit:
    semantic_version: "1.0.0"
    participant_role_refs: [blue, white]
    action_contract_refs: [scan-active, scan-passive]
    observation_boundary_refs: [blue-view, white-view]
    tool_affordances:
      scanner-blue: {tool_ref: nmap, participant_role_refs: [blue],
                     action_contract_refs: [scan-active], observation_boundary_refs: [blue-view]}
      scanner-white: {tool_ref: nmap, participant_role_refs: [white],
                      action_contract_refs: [scan-passive], observation_boundary_refs: [white-view]}
```

- A binding is scoped when either selector list is non-empty and unscoped when
  both are empty. An unscoped binding applies to every participant the
  specification selects. A scoped binding that resolves to no participant is
  offered to none.
- Binding selectors use the specification's participant and role resolution
  over the whole composed scenario. A binding role selector therefore reaches
  every participant with that role. If one of them is outside the
  specification's selection, the binding fails validation, even when that
  participant was added elsewhere in the scenario. Use binding role selectors
  under a role-selected specification and explicit `participant_refs`
  otherwise. Roles stay global across imports, so in a module imported more
  than once a role-scoped binding over module-local actions fails; use
  explicit `participant_refs` there.
- Every participant a binding selects must declare the binding's actions and
  observation boundaries. Explicit selector refs must use exported names.
- Bindings add up. A participant receives every binding that selects it, each
  under its own address, with no order, precedence, merge, or override. Two
  bindings with the same tool, actions, and boundaries are duplicates even
  when their selectors differ; write one binding with the combined selector.
- Roles receive different invocation constraints by binding different action
  contracts, and different visibility through different observation
  boundaries. A binding carries no constraint body. Every binding that selects
  a participant and names an action must share that action's disposition in
  the participant's projection.
- Nothing else makes a binding available: not `tool_ref`, installed content,
  manifest tool expectations, interactive access, visibility, an exposure
  policy, or an affiliation.
- A profile does not gate admission. A participant may invoke any action it
  declares and its specification admits, with or without a binding.
- A decision surface projected for one participant and one specification
  carries only that specification's bindings.
- `participant-decision-surface-v1` refuses a specification that contains a
  scoped binding; project it with `participant-decision-surface-v2`.
- `semantic_version` is an authored label. Nothing checks it against the
  module version or the profile content. Evidence identifies the profile by
  its address and pins its content through the instantiated-snapshot digest.
- One profile cannot span participants that need different `behavior_mode`,
  `autonomous_execution`, `mixed_control`, or `realization_profile_ref`
  values; declare one specification for each.

See the [tool-profile decision](../../decisions/issue-301-participant-tool-profiles.md)
and the [migration notes](../../migration/participant-tool-profiles.md).

Compiled behavior specifications use stable
`participant.behavior-specification.<name>` addresses and preserve dependency
links to the participant behavior, action contract, observation boundary, and
outcome-rule runtime addresses. Each nested affordance compiles independently
at `participant.behavior-specification.<name>.tool-affordance.<id>` with raw
refs and resolved content/action/observation addresses. A scoped binding also records its raw selector refs and resolved participant addresses. An unscoped binding records empty selector fields and reaches its specification's scope through the specification address.

`participant_inject_deliveries` is a closed, keyed mapping for explicit
participant-directed delivery. Each binding has exactly one `participant_ref`
and preserves the original orchestration `inject_ref` plus its
`occurrence.event_ref`, `occurrence.script_ref`, and `occurrence.story_ref`.
It also names the governed source/result item, the participant's observation boundary, and a revisioned delivery policy with audience, exposure, visibility, and disclosure bases. It names the fixed `orchestration-occurrence-and-shared-time` order basis, temporal constraints, evidence requirements, and the fail-closed `reject-no-delivery` disposition.

`external-direction` and `intervention` deliveries additionally bind a compatible local `mixed_control` transition plus an explicit controller and authority scope. They also bind an effective order, validity interval, and control-evidence basis. Ordinary `disclosure` deliveries must not carry those fields. Admission
requires these coordinates to agree with the selected transition and target
controller state. The effective order must also fall inside the delivery's
bounded temporal constraints, and its control evidence must be covered by the
named evidence requirements.

When the owning policy uses the reusable form described below, a directed
delivery instead carries one closed nested `control` block. The block names
`semantics`, the control `policy_revision`, one `permitted_transition_ref`, a
`controller_ref`, `authority_scope_refs`, and `evidence_refs`. It excludes the
flat `control_*` fields, and a disclosure must not carry it. The controller is
the permitted transition's source-state controller. The scope may narrow that
state's scope but never widen it.

The evidence must lie within the transition
and source-state evidence, and the named requirements must cover it. The block
pins the control policy; `delivery_policy.policy_revision` pins the delivery
policy. The two revisions are never compared. The block names a permission,
not an occurrence, and it compares no order with a tick. Each realized delivery
must join one exact accepted control occurrence of that permission
([MC-09](../../../specs/formal/participant-semantics/reusable-mixed-control.md#mc-09--participant-directed-injects)).

The result item must be explicitly observable or disclosed by the named
boundary. The same admitted view rule must supply the matching visibility and
disclosure bases; a hidden rule cannot supply the basis for another rule.
Every control scope and evidence reference must resolve individually before
the canonical scope and evidence comparisons. Semantic-only authority and
evidence anchors retain their authored references without gaining runtime
addresses. Required source and result items must each project to exactly one
runtime address; otherwise compilation reports a diagnostic and withholds the
delivery record.

The trusted occurrence-policy projection uses the compilation declaration index
to resolve each authority and scope reference individually. It retains canonical
semantic-only anchors alongside runtime addresses, including when both occur in
one field; authored aliases do not become distinct authority identities.
The temporal and evidence declarations must bind the delivery declaration
itself.

Environment-only injects remain orchestration input and do not create a
delivery implicitly. Compilation retains canonical participant, inject, occurrence, item, boundary, time, evidence, controller, authority, order, validity, and control-transition identities. It never copies the inject body or `environment` commands into participant metadata.
Runtime delivery, receipts, persistence, backend realization, and proof of
observation remain downstream contracts.

For `behavior_mode: mixed-control`, authors must also provide a closed
`mixed_control` declaration. It binds one controlled participant, explicit
controller states, fail-closed disposition rules, and ordered control facts.
Controller-state and transition mapping keys are portable local identifiers. Module composition rewrites external participant, authority, scope, and evidence refs, and local state/transition refs remain local.

```yaml
mixed_control:
  participant_ref: red-agent
  policy_revision: 1.0.0
  order_strategy: total-effective-order
  initial_state_ref: autonomous
  dispositions:
    duplicate: idempotent-if-equivalent
    stale: reject-no-state-change
    revoked: reject-no-state-change
    late: reject-no-state-change
    concurrent: order-then-revalidate
    conflict: reject-no-state-change
  controller_states:
    autonomous:
      controller_ref: self
      authority_basis_refs: [entities.red-team]
      scope_refs: [nodes.web]
      policy_revision: 1.0.0
      valid_from_order: 0
      valid_until_order: 10
      authority_status: active
      evidence_refs: [entities.red-team]
    pending:
      controller_ref: self
      authority_basis_refs: [entities.red-team]
      scope_refs: [nodes.web]
      policy_revision: 1.0.0
      valid_from_order: 10
      valid_until_order: 10
      authority_status: active
      evidence_refs: [entities.red-team]
  transitions:
    propose_supervision:
      transition_kind: proposal
      from_state_ref: autonomous
      to_state_ref: pending
      policy_revision: 1.0.0
      expected_state_revision: 0
      resulting_state_revision: 1
      effective_order: 10
      valid_from_order: 0
      valid_until_order: 10
      evidence_refs: [entities.red-team]
```

The full fixture at
`contracts/fixtures/sdl/mixed-control-v1/valid/mixed-control-participant.yaml`
shows proposal/approval flow across autonomous, pending, and supervised
states. Proposal, approval/denial, direction, intervention, handoff, override,
and cancellation remain distinct control facts. Admission, execution,
observation, wire contracts, and live histories belong to downstream runtime
surfaces.

### Reusable mixed-control policies and occurrences

The form above is the legacy fixed-coordinate form. A `mixed_control` without
`semantics` keeps that meaning. The reusable form is selected only by
`semantics: mixed-control-policy-occurrence/rev1` and a required `form`.
Missing fields and graph shape never select it.
[ADR-110](../../decisions/adrs/adr-110-reusable-mixed-control-policies-and-occurrences.md)
and [MC-01 to MC-09](../../../specs/formal/participant-semantics/reusable-mixed-control.md)
define the meaning.

```yaml
mixed_control:
  semantics: mixed-control-policy-occurrence/rev1
  form: reusable-policy
  participant_ref: red-agent
  policy_revision: 1.0.0
  order_strategy: total-effective-order
  initial_state_ref: autonomous
  dispositions:
    duplicate: idempotent-if-equivalent
    stale: reject-no-state-change
    revoked: reject-no-state-change
    late: reject-no-state-change
    concurrent: order-then-revalidate
    conflict: reject-no-state-change
  controller_states:
    autonomous:
      controller_ref: self
      authority_basis_refs: [entities.red-team]
      scope_refs: [nodes.web]
      policy_revision: 1.0.0
      valid_from_order: 0
      valid_until_order: 1000
      authority_status: active
      evidence_refs: [entities.red-team]
    supervised:
      controller_ref: supervisor-agent
      authority_basis_refs: [entities.blue-team]
      scope_refs: [nodes.web]
      policy_revision: 1.0.0
      valid_from_order: 0
      valid_until_order: 1000
      authority_status: active
      evidence_refs: [entities.blue-team]
  permitted_transitions:
    take:
      transition_kind: handoff
      from_state_ref: autonomous
      to_state_ref: supervised
      valid_from_order: 0
      valid_until_order: 1000
      evidence_refs: [entities.red-team]
      completion_evidence_refs: [entities.blue-team]
    return:
      transition_kind: handoff
      from_state_ref: supervised
      to_state_ref: autonomous
      valid_from_order: 0
      valid_until_order: 1000
      evidence_refs: [entities.blue-team]
      completion_evidence_refs: [entities.red-team]
```

A permitted transition is a reusable permission (MC-01). It names a kind,
source and destination states, an order window, and evidence. It has no fixed
state revision, effective order, or proposal identity. Each permission compiles
to one child, not one child per visit.

Only an `external-direction` edge lists
`target_kinds`; every other kind uses its fixed MC-05 target set. Only a
`handoff` edge requires `completion_evidence_refs`, and only a handoff may
change the resolved controller. Every state an edge enters must hold active
authority whose window meets the edge window. Order windows and step
revisions are exact integers from 0 to 1,000,000.

A `reusable-policy` permits any finite trace that its edges and the ordinary
gates admit. An edge never schedules itself, and a cycle authorizes no
automatic firing (MC-02). A `finite-script` adds an ordered list of
`script_steps`. Each step names one edge and may narrow its exact revision,
window, `target_kind`, or `target_step_ref`. A step never widens its edge. An
application must match the current step, only acceptance advances the cursor,
and an exhausted script admits nothing.

Each application of a permission is one API-409
`participant-control-occurrence-v2` occurrence
([schema](../../../contracts/schemas/participant-runtime/participant-control-occurrence-v2.json)).
It has a fresh event identity and its exact edge ref, plus exact prior and
resulting states. Every accepted kind advances the state revision by exactly
one, same-state kinds included (MC-03). Its `occurrence_revision` is a
participant-wide position, not a state revision. It carries the acting source
controller, authority basis, and scope (MC-04), and an `accepted` or
`rejected` disposition.

An accepted occurrence also carries its admitted
`effective_order` and its evaluated bounds, `valid_from_order` and
`valid_until_order`. The bounds are the inclusive intersection of the edge,
step, source-state, and destination-state order windows, and they contain the
order (MC-01, MC-06). These are control-order positions, not clock time. Only
`accepted` advances state. A rejected occurrence keeps the attempted and
observed values apart and asserts no validity bounds.

The rev1 form validates and compiles. Planning refuses it for every backend
with `participant.mixed-control-semantics-unsupported`. The reference runtime
refuses execution admission with `runtime.mixed-control-semantics-unsupported`,
and the control plane refuses rev1 specifications at construction. No runtime
executes the form. The
[finite-script conversion record](../../migration/mixed-control-finite-script-conversion.md)
explains when a legacy declaration converts and when conversion needs an
author decision.

---

## Evidence requirements

`evidence_requirements` are portable capture obligations authored with the
scenario. They state sources, scope, trigger or boundary, channel, artifact
role, media types, handling, integrity, retention, and loss-disclosure intent.
They are not evidence records and do not prove that capture occurred.

```yaml
evidence_requirements:
  portal-trace:
    description: Retain the declared portal observation for the study.
    source_refs: [nodes.portal]
    scope_refs: [nodes.portal]
    trigger_ref: conditions.portal-online
    channel: application_log
    artifact_role: participant_observation
    media_types: [application/json]
    sensitivity: plain
    redaction: none
    integrity: checksum
    retention: study_lifetime
    loss_disclosure: required
```

Realized capture, checksums, provenance, loss reports, and derived analysis live
in processor/backend and experiment evidence contracts. They remain separate
from the authored requirement.

---

## Objectives

Declarative experiment semantics that bind ownership, assignment, targets, timing, and success
criteria in the same SDL. Objective success composes invariant or postcondition
assertions over backend-neutral propositions
([ADR-079](../../decisions/adrs/adr-079-backend-neutral-proposition-and-truth-semantics.md)).

```yaml
objectives:
  red-initial-access:
    owner: red-team                    # organizational responsibility
    assigned_participant: red-agent    # explicit pursuit assignment
    actions: [Scan, Exploit]           # global contracts, also available to assignee
    targets:                           # participants, organizations, resources, relationships, propositions, or assertions
      - web-server
      - app-to-db
      - nodes.web-server.services.https
      - infrastructure.dmz-switch.acls.allow-dmz-https
    success:
      mode: all_of                     # all_of, any_of
      assertions: [beacon-online-achieved]
    window:
      stories: [exercise]
      scripts: [main-timeline]
      events: [attack-wave]
      workflows: [release-response]
      steps: [release-response.validate-release]

  blue-reporting:
    owner: blue-team                   # valid without a participant assignment
    success:
      assertions: [web-alive-at-completion]
    depends_on: [red-initial-access]
```

Every objective must declare `owner`, `assigned_participant`, or both. Ownership
references an entity; assignment references a participant key. Neither identifies
who actually acted or implies a beneficiary. Every `actions` entry must name a
declared action contract, including on unassigned objectives. When assigned,
the actions must also be available to that participant. Shared affiliation never
assigns an objective; unassigned organizational intent creates no runtime work.

`success` is required and must reference at least one declared invariant or
postcondition assertion. `targets` are optional, but when present each must
resolve to an eligible objective subject: a participant, organization,
resource, relationship, proposition, or assertion
([reference purposes and eligibility](../../../specs/sdl/references.md#7-reference-purposes-and-eligibility)).
Conditions, narrative entries, behavior surfaces such as action contracts,
variation points, and support declarations such as variables, objectives, and
workflows are refused.

Bare target refs work when unambiguous;
otherwise use a qualified ref such as `nodes.web-server`, `features.app-to-db`,
or `content.mailbox.items.invoice.eml`. A bare name that a refused declaration
shares, such as a node and a condition both named `web`, stays ambiguous.
`window` is optional; when supplied,
referenced stories/scripts/events/workflows must exist and remain internally
consistent. Workflow steps use qualified refs of the form `<workflow>.<step>`.

`depends_on` is an ordering relation, not only commentary. It defines a partial order over objectives: downstream objectives are not considered ready until their predecessors have been satisfied. Objective dependency cycles are rejected.

This section is intentionally declarative. It says who is trying to do what, against what, during which window, and how success is interpreted. It does **not** embed backend-specific probes such as Wazuh queries or command-output checks. These objectives are scenario-local declarations. Experiment-core task records live outside SDL and bind a scenario or scenario snapshot to an evaluation protocol, apparatus constraints, and study context.

---

## Workflows

Declarative control programs over SDL-defined objectives and portable workflow state. Workflows remain backend-agnostic: they express experiment control intent, retries, failure handling, and concurrency without embedding backend-native commands.

```yaml
workflows:
  release-response:
    start: validate-release
    steps:
      validate-release:
        type: objective
        objective: blue-validate-release
        on-success: branch-on-promotion
      branch-on-promotion:
        type: decision
        when:
          assertions: [rogue-release-promoted-before-branch]
        then: rollback-fanout
        else: finish
      rollback-fanout:
        type: parallel
        branches: [revoke-artifact, rollback-edge]
        join: rollback-joined
      revoke-artifact:
        type: objective
        objective: blue-revoke-artifact
        on-success: rollback-joined
      rollback-edge:
        type: objective
        objective: blue-preserve-service
        on-success: rollback-joined
      rollback-joined:
        type: join
        next: verify-rollback
      verify-rollback:
        type: decision
        when:
          steps:
            - step: revoke-artifact
              outcomes: [succeeded]
        then: finish
        else: revalidate-release
      revalidate-release:
        type: objective
        objective: blue-validate-release
        on-success: finish
      finish:
        type: end
```

Workflow step types are:

- `objective` — execute a declared objective; `on-success` is required and `on-failure` is optional. If `on-failure` is omitted, workflow execution fails terminally on objective failure.
- `decision` — branch on a declarative predicate using `then` / `else`
- `switch` — evaluate ordered `cases`, take the first matching case target, and fall back to `default` when no case predicate matches
- `retry` — re-run a declared objective until it succeeds or `max-attempts` is exhausted; `on-success` is required and `on-exhausted` is optional
- `call` — invoke another declared workflow as a reusable subflow; `workflow` and `on-success` are required, and `on-failure` is optional
- `parallel` — launch two or more branch entry steps concurrently and require all explicit branch paths to converge on a named `join` step; `on-failure` is optional
- `join` — an explicit barrier step, not a normal direct successor edge, that resumes linear control via `next` only after the owning `parallel` step has observed all branches converge
- `end` — terminal node

Compensation is step-attached and workflow-governed:

- compensable steps are `objective` and `call`
- those step kinds may declare `compensate-with: <workflow>`
- workflows may declare a `compensation:` policy with:
  - `mode: automatic | disabled`
  - `on: [failed, cancelled, timed_out]`
  - `failure_policy: fail_workflow | record_and_continue`
  - `order: reverse_completion` (the only supported ordering in v1)

Compensation targets are always declared workflows, never inline rollback step
graphs. Successful compensable steps register rollback intent, and automatic
compensation executes in reverse completion order when the primary workflow
terminates with a configured trigger.

Workflow predicates may observe:

- backend-neutral truth via precondition `assertions`, and objective status via `objectives` (the OCR scoring surfaces `metrics`/`evaluations`/`tlos`/`goals` were removed by [ADR-073](../../decisions/adrs/adr-073-scoring-reward-language-scope.md))
- prior step state via `steps`, where each entry names a prior executable step plus one or more expected outcomes (`succeeded`, `failed`, `exhausted`) and an optional `min-attempts`

Example predicate over prior step state:

```yaml
when:
  steps:
    - step: validate-release
      outcomes: [failed]
      min-attempts: 2
```

Workflow-visible step state is an immutable execution history. In v1, predicates may only inspect step outcomes and attempt counts; they may not inspect backend-specific failure classes. Step-state predicates must reference steps whose state is guaranteed to be known before the predicate executes.

After a `join`, downstream predicates may inspect executable branch steps from that fanout. They may do this only when those steps are guaranteed on every path within their own branch before the join. Branch-local step state does not leak across sibling branches before the join, and a `parallel.on-failure` bypass does not expose abandoned branch state.

Workflow graphs remain acyclic. Every referenced step must exist, and every step must be reachable from `start`. Joins must be referenced by exactly one `parallel` step. Every explicit branch path from a `parallel` step must converge on its declared join. Workflow call graphs must also remain acyclic. Workflow names may use canonical namespace-style dots, but workflow
step names may not because objective window refs use `<workflow>.<step>`
syntax and split on the final `.`.

Migration from the exploratory workflow syntax:

- replace `if` with `decision`
- replace `while` with `retry` when the repeated work is a single objective
- replace `next` on objective steps with required `on-success`
- replace `on-error` with `on-failure` (for `objective` / `parallel`) or `on-exhausted` (for `retry`)
- replace `parallel.next` with an explicit `join` step
- replace `step-outcomes: [step-name]` with `steps: [{step: step-name, outcomes: [...]}]`

---

## Variables

Scenario parameterization. Adapted from CACAO playbook_variables.

```yaml
variables:
  domain_name:
    type: string
    default: "corp.local"
    description: Active Directory domain name
  num_workstations:
    type: integer
    default: 5
  admin_strength:
    type: string
    default: weak
    allowed_values: [weak, medium, strong]
    required: false
```

Variables are referenced as `${var_name}` in other sections. They are **not resolved at parse time** — resolution happens at instantiation.

Full-value placeholders are currently supported in these fields:

- Ordinary string fields.
- Common scalar fields (counts, booleans, scores, timings, RAM/CPU, ports).
- Many reference values.
- Selected leaf enum-backed property fields. Examples are
  `accounts.*.password_strength`, `entities.*.role`, `nodes.*.os`,
  `nodes.*.asset_value.*`, and `nodes.*.runtime.identity_authorities.*.kind`.
- Identity-authority subject/policy/relationship kinds, identity-authority
  ports, and enabled flags.
- `nodes.*.runtime.dns_services.*.implementation`, DNS service roles, DNS zone
  kinds/purposes/classes, and DNS record classes/types/provenance.
- DNS resolver booleans and DNSSEC validation modes.
- Network detection-engine implementation/kind fields, and parser, rule,
  network-set, output, and control classifications.
- Network detection-engine output booleans, rule counts, and control
  capability fields.
- Security-monitoring manager implementation/kind fields, and
  security-monitoring listener/component/agent/content/setting classifications.
- Security-monitoring booleans and file counts.
- Runtime service listener protocol, address-family, scope, and provenance
  fields.
- `infrastructure.*.acls[*].action` and `objectives.*.success.mode`.

The semantic validator checks that `${var_name}`
refers to a declared variable, and the repo-owned instantiation phase
substitutes concrete values before compilation/runtime planning. User-defined
mapping keys and discriminant/schema-shaping enum fields such as section
`type` tags still need concrete values, and placeholder keys are rejected at
parse time.

Think of variables as parameterizing **properties of declared objects**, not the object graph itself. For example, a node's hostname, a content file's text, or a subnet CIDR may be variable-backed, while top-level identifiers like `nodes.web`, `features.nginx`, or `accounts.domain-admin` must remain literal.

`default` and every entry in `allowed_values` must match the declared `type`. If `allowed_values` is provided, `default` must be one of those values.

---

## Objectives, conditions, and runtime checks

The SDL carries:

- `conditions` — executable probes (health checks and library-sourced checks)
- `propositions` and `assertions` — backend-neutral truth claims and their roles
- declarative objectives that bind actors, targets, windows, and success criteria that refer to invariant or postcondition `assertions`
- workflow graphs that branch or parallelize declared objectives without embedding runtime probe logic

The SDL carries **no** graded scoring pipeline: the OCR-inherited
`metrics`/`evaluations`/`tlos`/`goals` sections and the `agents.reward_calculator`
label were removed by
[ADR-073](../../decisions/adrs/adr-073-scoring-reward-language-scope.md). Graded
scoring, reward, leaderboard values, and evaluation outputs live in the
experiment/evaluator plane (ADR-055/064/069).

Experiment-core task, run, apparatus-context, and study records are separate
contracts. They may reference SDL scenarios or scenario snapshots, but they are
not SDL sections.

Backend-specific auto-validation mechanics still live outside the SDL. The runtime may use Wazuh queries, command probes, file checks, or other adapters to determine whether an SDL-declared objective or assertion has been satisfied. But those probe details are not the language itself.

## Participant control context

`control_context_assets` names immutable ACT-620 descriptors.
Agents and reusable behavior specifications select them through `control_context` slots.
Each selection states a declaration reference, exact asset reference triple, and selected or withheld intent.
Declaration and selection grant no visibility, delivery, or permission.
See the [normative contract](../../../specs/sdl/participant-control-context.md),
[examples](../../../examples/scenarios/participant-control-context/README.md), and
[migration guidance](control-context-migration.md).
