# SDL design precedents

## Design-intent correction in progress

The runtime inventory precedents below describe current surfaces. They do not
require each author to specify or capture all of their contents.
[#1201](https://github.com/OpenRAE/rae/issues/1201) deliberately corrects a tendency. This
tendency made backend recipes and captured specimens into required SDL detail
or core catalogs. These rules apply:

- Open scopes give the descendants that are not specified to the backend.
- Explicit constraints stay binding.
- Abstract models can already be complete.
- The need for observation and reports does not depend on scenario detail.

Guards for required profiles in the old tables are candidates for remediation.
They are not authoring guidance for all cases. See [clarified design intent](../../research/language-extensibility/design-intent.md)
and [scope inventory](../../research/language-extensibility/scope-inventory.md).
This note does not change the current syntax or validation.

## Sources and interpretation

OpenRAE combines language families that external sources influenced with
native OpenRAE language families. This document gives a summary of design
influences and comparisons. The provenance record that a machine can read, with
pinned revisions, is
[`contracts/provenance/sdl-lineage-ledger-v2.json`](../../../contracts/provenance/sdl-lineage-ledger-v2.json).
Only the ledger classifies these items: provenance, derivation of files and
code, compatibility, and notice obligations. A source on this page can explain
a design concern. This does not mean that OpenRAE took syntax, semantics, or
code from it.

The SDL does not take each concern from the same place. In practice:

- The **section layout and the YAML surface for authors** start from Open
  Cyber Range SDL.
- **Exercise intent, variables, and the shape of the workflow graph** come
  mainly from CACAO.
- The **style of references between objects** comes from STIX.
- Mature workflow and state-machine systems make the **control-flow
  semantics** stricter. Examples are AWS Step Functions, Argo Workflows, and
  W3C SCXML.
- **Portable runtime and result contracts** follow the boundary style of
  systems such as Kubernetes, Temporal, and OpenC2. This style does not depend
  on one language.

The tables below give a summary of the design reasons. They show the plane on
which a source informed a comparison or an adaptation. They are not a second
provenance registry.

Each source table adds an **Influence plane** column. The values are as
follows:

- *syntax*: The design compared or adapted the shape that authors see.
- *semantics*: The source informed the meaning or behavior.
- *both*: The design did both kinds of work.

These labels do not claim copying, conformance, or compatibility. The ledger is
the authority for the claim plane, the classification, the exact source
boundary, and the differences. The "Deliberate omissions" table has no
influence-plane column.

## Core structure (from Open Cyber Range SDL)

The syntax and the translated model of the base sections come from
[OCR SDL v0.21.2](https://github.com/Open-Cyber-Range/SDL-parser/tree/fe83e8281fc4b954967fbaa5a0d099007ddcb06c),
pinned to revision `fe83e8281fc4b954967fbaa5a0d099007ddcb06c`.
The ledger names the exact boundaries of the Rust and OpenRAE files. It
records only partial syntax compatibility. OpenRAE does not claim that its
parser, schema, validation, or runtime can replace those of OCR directly.

ADR-073 removed the OCR scoring pipeline from authored SDL. This pipeline had
metrics, evaluations, TLOs, and goals. It is now in the experiment and
evaluator plane. CR14 and the Norwegian Cyber Range developed OCR SDL.


| SDL Element | OCR Source | Influence plane | Changes |
| -------------------------- | ------------------------- | --- | --------------------------------------------------- |
| Scenario | `Scenario` struct | Syntax | Added SDL extension fields |
| Node (VM/Switch) | `Node`, `VM`, `Switch` | Syntax | Added `os`, `os_version`, `services`, `asset_value` |
| Resources | `Resources` | Syntax | Human-readable RAM parsing via Python |
| Role | `Role` | Syntax | OCR-adapted syntax and translated model structure; partial syntax compatibility at the pinned revision |
| InfraNode | `InfraNode` | Syntax | Added `acls`, `internal` flag |
| Feature | `Feature` | Syntax | OCR-adapted syntax and translated model structure; partial syntax compatibility at the pinned revision |
| Condition | `Condition` | Both | Added `timeout`, `retries`, `start_period` |
| Vulnerability | `Vulnerability` | Syntax | OCR-adapted syntax and translated model structure; partial syntax compatibility at the pinned revision |
| Metric/Evaluation/TLO/Goal | OCR scoring pipeline | Not adopted | Removed from the SDL per ADR-073; graded scoring/reward lives in the experiment/evaluator plane (ADR-055/064/069) |
| Entity | `Entity` + OCR entity surface | Both | OCR-adapted syntax and translated model structure, including fact-map ancestry; current semantics are OpenRAE-governed |
| Inject/Event/Script/Story | OCR orchestration | Both | OCR-adapted syntax and translated model structure; current orchestration semantics are OpenRAE-governed |
| Source | `Source` (name + version) | Syntax | Made provider-neutral |


## Extensions by source

### From CybORG CAGE challenge


| SDL Element | CybORG Source | Influence plane | What We Adapted |
| ----------------------- | ------------------------------------------- | --- | --------------------------------------------- |
| `Agent` | `Agents:` section (Scenario YAML) | Both | Actions, starting sessions, reward calculator |
| `InitialKnowledge` | `INT:` (Initial Network Topology) | Semantics | Known hosts and subnets at start |
| `Agent.allowed_subnets` | `AllowedSubnets:` | Both | Network scope constraints |
| `AssetValue` | `ConfidentialityValue`, `AvailabilityValue` | Semantics | Extended to CIA triad |
| `ACLRule` | `Subnets.NACLs` | Both | Simplified from nested dict to flat rule list |
| `Objective.agent/actions` | Agent identity + action space | Semantics | Objective actor binding and optional action subset validation |
| `Agent.interactive_access` | `Agents.*.starting_sessions[]` in CybORG v3.0 | Semantics | Adapted participant-local explicit host/channel association; OpenRAE uses stable authored ids and references, not established simulator sessions, usernames, or copied syntax |


### From newer participant and benchmark ecosystems

These sources inform the newer ecosystem surfaces for participants,
benchmarks, and exposure. In many cases, they are precedents for concerns that
the requirements know about. The current SDL syntax can still lack the full
shape of these concerns.

| Concern | Primary Sources | Influence plane | What We Adapted |
| ------- | --------------- | --- | --------------- |
| Participant decision surfaces and role-scoped observations | OpenRange episode/runtime model | Semantics | Participant-visible decision context is treated as a first-class concern distinct from hidden truth assets and internal apparatus state |
| Control-context assets (instructions, directives, policies) | OpenRange prompt modes, agent-oriented benchmark/task systems | Semantics | Execution-guiding context is modeled as a participant concern without binding the ecosystem to one prompting or policy framework |
| Trajectories, replay assets, and demonstration corpora | OpenRange training data, Open Thoughts Agent, Open Trajectory Gym | Semantics | Stepwise participant interaction records are first-class experiment artifacts rather than incidental logs |
| Benchmark protocols, judges, verifiers, and rewards | OpenBench, Open Trajectory Gym, agent benchmark systems | Semantics | Tasks, protocols, and evaluation components are treated as distinct experiment objects rather than hidden harness details |
| Hidden truth assets and adjudication surfaces | OpenRange private references, benchmark hidden tests/gold standards | Semantics | Public task statements are kept distinct from hidden benchmark assets and adjudication material |
| Swappable participant implementations | Agent benchmark stacks, provider/model-selectable eval systems | Semantics | Concrete agent/policy/script/human-control implementations are treated as apparatus surfaces distinct from SDL roles, processors, and backends |


### Participant semantics theory

Issue #71 adds a formal design for participant semantics in
`specs/formal/participant-semantics/` and ADR-022. These precedents inform that
design. They do not become the OpenRAE runtime API or authoring syntax.

| Concern | Primary Sources | Influence plane | What We Adapted |
| ------- | --------------- | --- | --------------- |
| Single-agent episode interface | [OpenAI Gym](https://arxiv.org/abs/1606.01540), [Gymnasium](https://arxiv.org/abs/2407.17032) | Semantics | Actions, observations, rewards, reset, termination, and truncation are explicit semantic concepts rather than incidental adapter methods |
| Multi-agent environment ordering | [PettingZoo](https://arxiv.org/abs/2009.14471), [OpenSpiel](https://arxiv.org/abs/1908.09453), Markov-game literature | Semantics | Per-participant histories and information structure are first-class; joint behavior is not collapsed into one global action stream |
| Partial observability and local history | POMDP, Dec-POMDP, POSG, and imperfect-information game literature | Semantics | Participant-visible state is a projection with history, uncertainty, latency, and disclosure basis, not world truth |
| Cyber-specific action/observation discipline | [CybORG](https://arxiv.org/abs/2108.09118), [CyberBattleSim](https://www.microsoft.com/en-us/research/project/cyberbattlesim/), [CyGIL](https://arxiv.org/abs/2304.01244) | Semantics | Action/effect/observation semantics must disclose simulation, emulation, and realization assumptions instead of assuming transfer across fidelity modes |
| Adversary behavior under uncertainty | [CALDERA planning and acting](https://www.mitre.org/sites/default/files/2021-11/prs-18-0944-1-automated-adversary-emulation-planning-acting.pdf), [MITRE ATT&CK design](https://www.mitre.org/news-insights/publication/mitre-attck-design-and-philosophy) | Semantics | Cyber actions may change foothold, knowledge, detection surface, and downstream outcomes; technique labels do not replace action contracts |
| Causality and temporal ordering | [Lamport ordering](https://systems.cs.columbia.edu/ds2-class/papers/lamport-time.pdf), [Halpern-Pearl structural causality](https://arxiv.org/abs/cs/0011012), HLA time management | Semantics | Attribution edges require explicit ordering and evidence support; timestamp adjacency is not a causal claim |
| Directional backend refinement | [Abadi-Lamport refinement mappings](https://doi.org/10.1016/0304-3975(91)90224-P), [Lynch-Vaandrager simulations](https://doi.org/10.1006/inco.1995.1134) | Semantics | A concrete backend must preserve the abstract participant semantics in the declared direction; finite conformance runs are not a universal simulation proof |
| Participant input/output availability | [Lynch-Tuttle I/O automata](https://groups.csail.mit.edu/tds/papers/Lynch/CWI89.html), [Alur et al. alternating refinement](https://doi.org/10.1007/BFb0055622) | Semantics | Participant/environment inputs and participant-facing outputs retain declared ownership and availability obligations; trace inclusion alone is insufficient |
| Reactive information flow | [Clarkson-Schneider hyperproperties](https://doi.org/10.3233/JCS-2009-0393), [Bohannon et al. reactive noninterference](https://doi.org/10.1145/1653662.1653673) | Semantics | Information-flow claims quantify over adaptive participant strategies, exact-cut policies, and explicit memory scope rather than comparing only fixed open-loop traces |
| Checkable scenario semantics | [VSDL](https://arxiv.org/abs/2001.06681), [CRACK](https://iris.imtlucca.it/handle/20.500.11771/15672), [CyRIS](https://www.jaist.ac.jp/~razvan/publications/cyris_facilitating_training.pdf) | Semantics | Participant semantics inherit the requirement for executable contracts and conformance tests, while staying separate from topology/deployment generation |
| Agent benchmark task structure | [Cybench](https://arxiv.org/abs/2408.08926), [AutoPenBench](https://arxiv.org/abs/2410.03225) | Semantics | Task descriptions, starter files, evaluators, subtasks, gold steps, and milestones are treated as participant-view and outcome-interpretation inputs rather than hidden harness details |
| Integrated adversarial evaluation | [CAIBench](https://arxiv.org/abs/2510.24317) | Semantics | Offensive, defensive, privacy, and cyber-physical capabilities require role-neutral multi-participant semantics and outcome layers richer than final score |
| Benchmark validity and overfitting controls | [AI Agents That Matter](https://arxiv.org/abs/2407.01502), [Benchmarking Practices in LLM-driven Offensive Security](https://arxiv.org/abs/2504.10112) | Semantics | Run/study provenance, holdout discipline, scaffold disclosure, hidden assets, baselines, and cost/resource traces are experimental-instrumentation concerns |
| DSL language adequacy and evaluation | [Do Software Languages Engineers Evaluate their Languages?](https://arxiv.org/abs/1109.6794), [When and How to Develop Domain-Specific Languages](https://doi.org/10.1145/1118890.1118892), [Domain-Specific Languages: A Systematic Mapping Study](https://doi.org/10.1016/j.infsof.2015.11.001) | Semantics | Issue #346 treats expressiveness, usability, effectiveness, maintainability, ambiguity, and domain-expert reviewability as evidence-gated language claims |

In the `SEM-209` implementation slice, OpenRAE shows joint-action declarations
that do not depend on one framework. It also shows the provenance of the
realized order. The sources inform it as follows:

- PettingZoo and OpenSpiel inform the local histories of participants and the
  joint behavior.
- Lamport informs the order of events. It does not claim more causality than
  is known.
- Cyber-agent systems are the reason for explicit references to targets and
  shared state. Framework and tool APIs do not become the SDL authority.


### From CyRIS


| SDL Element | CyRIS Source | Influence plane | What We Adapted |
| ----------- | ----------------------------------------- | --- | ------------------------------------------------- |
| `Content` | `copy_content`, `emulate_traffic_capture` | Semantics | Generalized to file/dataset/directory types |
| `Account` | `add_account`, `modify_account` | Semantics | Preserved host account-placement lineage; OpenRAE-specific account metadata such as groups, password strength, SPN, and auth method are extensions, not CyRIS-derived directory semantics |
| `Agent.interactive_access` | `guest_settings[].entry_point` and tunnel selection in CyRIS 1.2 | Semantics | Adapted explicit entry-host eligibility but rejected OS-to-channel inference, tunnel/port mechanics, and generated credentials |


### From identity, directory, and access-control sources

The `runtime.identity_authorities` surface is a neutral runtime inventory
surface. It takes concepts from standards and literature. But it does not use
the schema of one provider as the SDL schema.

| SDL Element | Source Class | Influence plane | What We Adapted |
| ----------- | ------------ | --- | --------------- |
| `RuntimeIdentityAuthority` | LDAP/X.500 naming contexts, Kerberos realms, SAML/OIDC issuers, SCIM/IAM tenants, NIST SP 800-63C-4 federation guidance | Semantics | An authority boundary with stable OpenRAE id plus observed namespace facts such as domain, realm, issuer, tenant, and base DN. All authority-local stable ids share one namespace |
| `RuntimeIdentityService` | LDAP/Kerberos/SAML/OIDC/SCIM/IAM protocol endpoints and same-node `Node.services` transport bindings | Semantics | Protocol/API endpoint inventory without treating the endpoint as the directory contents |
| `RuntimeIdentitySubject` | LDAP entries, SCIM Users/Groups, AD users/groups/computers/service principals, SAML/OIDC subjects/clients, IAM roles/applications | Semantics | Identity-bearing subjects with stable OpenRAE ids, observed names/principals, provider identifiers as data, and bounded attributes |
| `RuntimeIdentityPolicy` | NIST SP 800-162 ABAC, RBAC, group policy, Kerberos/domain policy, conditional-access/MFA policy concepts | Semantics | Portable policy records with `applies_to_refs` rather than provider-specific policy-object cloning |
| `RuntimeIdentityRelationship` | Access matrix/RBAC relationship concepts, directory membership, trust/federation/delegation/sync/ownership relations, BloodHound/OpenGraph node-edge analysis | Semantics | Typed local authority edges with stable ids, usable by top-level relationship/objective refs and later attack-graph translation |
| Attribute and setting value classification | OCSF/UCO sensitivity/evidence posture, repository runtime sensitivity vocabulary | Semantics | Secret-bearing identity values are redacted/classified rather than copied into SDL fixtures or diagnostics |

This surface uses industry standards for the terms of protocols and objects.
It uses academic and security literature to keep subjects, policies, and
authorities separate. These items are downstream or evidence sources:
BloodHound/OpenGraph, OCSF, UCO, CASE, LDAP dumps, Graph API payloads, and
backend inspect output. They do not set the canonical authored SDL shape.

The `runtime.app_authorizations` surface is the matching surface for RBAC
inside applications. It models the authorization store inside search
clusters, key-value stores, dashboards, and platforms. It is separate from the
wire-protocol directory above. It is also separate from the GRANTs of database
engines.

| SDL Element | Source Class | Influence plane | What We Adapted |
| ----------- | ------------ | --- | --------------- |
| `RuntimeAppAuthorization` | Ferraiolo/Kuhn RBAC, Sandhu et al. RBAC96, ANSI INCITS 359 | Semantics | An application-internal authorization store with a stable OpenRAE id and an open `resource_vocabulary` spine discriminator; tier placement is derived from the referencing spine, not declared |
| `RuntimeAppAuthorizationPrincipal` | OpenSearch/Elasticsearch security users, Cassandra `system_auth`, Redis ACL users, dashboard/platform accounts | Semantics | Users, service accounts, API keys, and backend roles with reserved/hidden flags and a `credential_classification` only — no raw bcrypt hash, API key, or password |
| `RuntimeAppAuthorizationGrant` | RBAC96 / ANSI INCITS 359 permission-assignment, NIST SP 800-162 ABAC resource-scoping | Semantics | The defining resource-scoped grant: role reference → actions → resource patterns with an allow/deny effect and a `resource_kind` that is the single author-settable resource vocabulary |
| `RuntimeAppAuthorizationRoleMapping` | OpenSearch backend-role mappings, directory-to-local role bindings | Semantics | Bindings of backend roles, users, or hosts onto a local role |
| `RuntimeAppAuthorizationTenant` | OpenSearch/Kibana tenants, platform namespace scopes | Semantics | Namespace/tenancy scopes within the authorization store |

This surface uses the RBAC and ABAC standards for the spine of roles,
permissions, and subjects. It uses the RBAC implementations of products for the
facts that occur again. It does not use the security configuration of one
product as the canonical authored SDL shape.


### From STIX 2.1


| SDL Element | STIX Source | Influence plane | What We Adapted |
| -------------------------- | --------------------------------------- | --- | ------------------------------------------ |
| `Relationship` | Relationship SRO (typed directed edges) | Both | Simplified to 7 relationship types |
| Cross-reference validation | STIX object referencing model | Semantics | Source/target resolve to any named element |
| `RelationshipForwardingEdge` / `RelationshipServiceIntegration` / `RelationshipProxyUpstream` | Relationship SRO typed-detail pattern | Both | Domain access detail on an edge (syslog enrollment per RFC 5424/5425, API auth per RFC 6749, reverse-proxy upstream per RFC 9110/7239) without re-typing referenced families |


### From CACAO v2.0


| SDL Element | CACAO Source | Influence plane | What We Adapted |
| --------------------- | ---------------------------------- | --- | ---------------------------------------------------------------------- |
| `Variable` | `playbook_variables` | Syntax | Types, defaults, allowed_values |
| `${var}` substitution | CACAO variable substitution syntax | Both (syntax borrowed; resolution semantics deferred to instantiation) | Deferred to instantiation time |
| `Objective` | agent/target/workflow context | Semantics | Declarative actor-target-window-success binding without runtime probes |
| `Workflow` | workflow-step graph patterns | Syntax (graph shape; execution semantics from the workflow-systems table) | Branching/parallel objective composition with SDL-only step types |


### Control-flow semantics from mature workflow systems

These sources do not define the YAML keys directly. But they strongly inform
how the runtime interprets workflow behavior after parsing.

| Concern | Primary Sources | Influence plane | What We Adapted |
| ------- | --------------- | --- | --------------- |
| Conditional branching over declared predicates | AWS Step Functions `Choice`, CACAO conditional steps | Semantics | Explicit decision nodes with typed predicate dependencies instead of backend-local branching rules |
| Parallel branch execution and convergence | AWS Step Functions `Parallel`, W3C SCXML `parallel`, Argo DAG fan-out/fan-in patterns | Semantics | Parallel branches are explicit, joins are explicit barriers, and foreign entry into a join is rejected |
| Retry and terminal outcome meaning | AWS Step Functions `Retry`/`Catch`, Argo retry strategy | Semantics | Retry behavior is part of workflow semantics rather than a hidden adapter loop |
| Observable step state | Step Functions execution-visible state, SCXML completion semantics | Semantics | Only selected step kinds expose portable lifecycle/outcome state for predicates and backend results |
| Workflow semantics as a first-class assurance surface | SCXML state-machine model, Kepler FM guidance for workflows/state machines | Semantics | Workflow changes are treated as `FM3` state-machine work, not only parser changes |


### Runtime boundary and contract precedents

These sources inform the runtime and result contract. They do not inform the
SDL YAML surface.

| Concern | Primary Sources | Influence plane | What We Adapted |
| ------- | --------------- | --- | --------------- |
| Language-neutral backend boundary | Kubernetes API objects, Temporal payload/history model, OpenC2 abstract model + JSON serialization | Semantics | Backends exchange plain-data, versioned workflow result envelopes rather than Python object identity |
| Explicit compiled contract between definition and execution | Kubernetes versioned object schemas, Temporal workflow definition vs event-history separation | Semantics | Compiler emits a dedicated `result_contract` instead of forcing the manager to infer semantics from incidental planner payloads |
| Internal typed adapters behind a plain-data boundary | Temporal SDK data conversion, Kubernetes typed models over portable representations | Semantics | Python typed workflow result models are internal normalization helpers, not the backend protocol |
| Distinct apparatus declaration surfaces | OpenRange episode/runtime split, OpenBench model/provider configuration, benchmark registries | Semantics | Processor, backend, and participant-implementation declaration surfaces remain distinct so the same scenario can be run under different apparatus honestly |


### From time, simulation, and co-simulation systems

These sources inform the new requirements for the time model. They do not
claim that OpenRAE takes all of the world view of one simulator. They are
precedents for architecture concerns that occur again and again. These concerns
occur when scenarios must run honestly across simulation, emulation, and live
infrastructure.

The [time-model research note](../../research/time-model/prior-art-and-design-criteria.md)
reviews the ROS 2, FMI, HLA, TENA, and OpenSCENARIO sources behind ADR-090.
[Academic Lineage](lineage.md#runtime-time-and-causality) lists more time and
co-simulation sources.

| Concern | Primary Sources | Influence plane | What We Adapted |
| ------- | --------------- | --- | --------------- |
| Distinct time domains and clock authority | [ROS 2 Clock and Time](https://design.ros2.org/articles/clock_and_time.html), [FMI 3.0.2](https://fmi-standard.org/docs/3.0.2/) | Semantics | Authored temporal intent and realized clocks cannot be treated as the same thing; multiple clocks and explicit clock authority are first-class concerns |
| Event-driven, logical, and virtual time progression | [SimPy Time and Scheduling](https://simpy.readthedocs.io/en/4.0.2/topical_guides/time_and_scheduling.html), [Misra's distributed discrete-event simulation survey](https://doi.org/10.1145/6462.6485), [Zeigler, Muzy, and Kofman's DEVS introduction](https://doi.org/10.1016/b978-0-12-813370-5.00012-2) | Semantics | Time advancement policy is part of system meaning, not only a backend optimization |
| Real-time pacing and synchronization | [ns-3 realtime execution](https://www.nsnam.org/docs/manual/html/realtime.html), [Lee, Thuente, and Sichitiu's adaptive time dilation for integrated simulation and emulation](https://doi.org/10.1145/2601381.2601384) | Semantics | Synchronization policy, pacing, and dilation are apparatus properties that affect experiment validity and comparability |
| Simultaneous mixed realization | [NIST UCEF](https://www.nist.gov/ctl/smart-connected-systems-division/iot-devices-and-infrastructures-group/how-does-ucef-work), [ACTING EDL-FG](https://arxiv.org/abs/2605.12170), [HELICS dynamic federations](https://docs.helics.org/en/latest/user-guide/advanced_topics/dynamic_federations.html) | Semantics | A trial may admit simulated, emulated/operational, and hardware components together, but every allocation, topology edge, authority, clock mapping, loss, and failure remains explicit |
| Component composition topology | [NIST integrated HLA federations](https://www.nist.gov/publications/integrating-multiple-hla-federations-effective-simulation-based-evaluations-cps), [ISO 23247-6:2026](https://www.iso.org/standard/87426.html) | Semantics | Integrated, unified, and bridged/federated composition are distinct topology profiles; topology does not imply policy or compatibility |
| Ordering and causality beyond raw timestamps | Time Warp, DEVS, distributed-simulation time-management literature | Semantics | Event order, causality guarantees, and temporal windows/deadlines must be modeled separately from the existence of timestamps |
| Reset, replay, and episode-local temporal semantics | OpenRange episode model, benchmark/task systems, simulation literature | Semantics | Episode boundaries, reset semantics, and replayability are temporal concerns, not only lifecycle bookkeeping |
| Inter-trial and phase-bounded realization changes | [CyGIL](https://arxiv.org/abs/2304.01244), [HELICS dynamic federations](https://docs.helics.org/en/latest/user-guide/advanced_topics/dynamic_federations.html) | Semantics | Cross-trial changes use new linked plan/run identities; within-run membership changes are finite and admitted before execution |
| Interface parity versus transfer evidence | [CybORG](https://arxiv.org/abs/2108.09118), [CyGIL](https://arxiv.org/abs/2304.01244) | Evidence | A common action/observation seam does not establish equivalence; retain simulation-only observations, unrealizable actions, unknown transitions, and bounded transfer results |
| Realized-time disclosure and provenance | OpenRange run/training-data records, co-simulation timing literature | Semantics | Runs need explicit disclosure of the realized time model when results are compared across backends or replayed |


### From OCSF


| SDL Element | OCSF Source | Influence plane | What We Adapted |
| --------------- | ------------------- | --- | -------------------------------- |
| `OSFamily` enum | `Device.os.type_id` | Both | Vocabulary for OS classification |
| `ServicePort` | `NetworkEndpoint` | Both | Simplified port/protocol/name; named bindings become first-class refs |


### From Docker / deployment patterns


| SDL Element | Source | Influence plane | What We Adapted |
| ---------------------------------------- | ------------------------------- | --- | ---------------------------- |
| `SimpleProperties.internal` | Docker Compose `internal: true` | Both | Network egress blocking flag |
| `Condition.timeout/retries/start_period` | Docker health check fields | Both | Direct mapping |


## Deliberate omissions

These concerns were examined against the boundary between scenario and
delivery. The current rule is semantic. It does not depend on syntax. Some
state is on a realized range node, and participants can call it, observe it,
depend on it, or change it.

This state is scenario and runtime state. This is
true also when Docker, Compose, a harness, or a different backend shows the
evidence. The delivery layer is the machinery that makes or controls the range.
It is the orchestrator, the host kernel, the container runtime, and the backend adapter. It is also the control plane, the build executor, and the local machinery of the host. See
[ADR-033](../../decisions/adrs/adr-033-scenario-delivery-boundary-for-runtime-node-state.md).

This table is checked against the current OpenRAE runtime and source models.
It is also checked against the downstream [Brad-Edwards/aptl#339](https://github.com/Brad-Edwards/aptl/issues/339)
class of Kali inventory evidence. These items are evidence to classify. They
are not schema authority:

- Compose service slices.
- Docker inspect output.
- Runtime observations of mounts, networks, and capabilities.
- Image provenance.

The APTL inventory is downstream evidence that shows why the table exists. It
does not claim that all APTL files already satisfy the OpenRAE redaction
contract. The table is the current OpenRAE disposition. It is not a complete
taxonomy of concerns for containers, orchestrators, or host security.


| Concept                                 | Current Disposition                | Where It Belongs                       |
| --------------------------------------- | ---------------------------------- | -------------------------------------- |
| Port mappings (host:container)          | Host publication is runtime/host exposure when observed; the backend decision to publish remains delivery machinery | Container-side listeners remain `Node.services`; observed host bindings belong in `Node.runtime.network.published_ports`; see ADR-025 and ADR-033 |
| Generic process listener bind state (address/interface, protocol, port, scope, owner, readiness evidence) | Observed in-node runtime state, distinct from authored service identity and host publication | `Node.runtime.service_listeners` when observed; same-node service refs remain in `Node.services`, host bindings remain in `runtime.network.published_ports`; see ADR-043 |
| Volume mounts                           | Guest-visible filesystem attachments are runtime node state; host source paths and orchestration choices remain delivery/evidence concerns | `Node.runtime.mounts` and `runtime.filesystem_inventory` when observed; authored file placement remains `Content`; mount `source` and `options` carry sensitivity classification, and `redacted` / `operator_secret` values omit raw host-local details |
| Linux capabilities (NET_RAW, SYS_ADMIN) | Participant-relevant capability posture is runtime node security state, not a raw Compose security field | `Node.runtime.linux_capabilities`, including scoped `process_overrides`; see ADR-030 |
| Docker Compose profiles                 | Backend packaging/selection groups are delivery mechanics unless promoted to an OpenRAE scenario/profile composition surface | Backend implementation layer today; realized node set is represented by SDL `nodes`, not raw Compose profile labels |
| Dockerfile/build execution              | Build executor mechanics are delivery/packaging; observable image/source provenance is an artifact-boundary fact | Backend implementation layer for execution mechanics; `Source.build` provenance when observed; see ADR-023 |
| Observable container image build provenance | Artifact provenance, not deployment authoring | SDL source-artifact surface; see ADR-023 |
| Runtime-effective container entrypoints | Backend/runtime state              | `Node.runtime.container` when observed |
| Runtime software component identity below package-manager rows | Runtime-observed state, not deployment authoring, process execution, or HTTP/API inventory | `Node.runtime.software_components` when observed; see ADR-034 |
| Local identity database (`/etc/passwd`, `/etc/group`, sudoers) | Runtime-observed state, not deployment authoring | `Node.runtime.local_identity` when observed; see ADR-024 |
| Container network realization (aliases, DNS names, endpoint metadata, host-published bindings) | Runtime-observed state, not topology authoring | `Node.runtime.network` when observed; see ADR-025 |
| Network-sensor monitoring posture (NSM/IDS packet observation of declared networks) | Runtime-observed node state, not connectivity, node roles, or manager inventory | `Node.runtime.network_sensors` when observed; monitored networks resolve to declared switch-backed infrastructure; see ADR-042 |
| IDS/NDR detection-engine runtime inventory (enabled parsers, rule sources, zoning/address-set variables, outputs, reload controls) | Detection-engine runtime state, not passive sensor posture, SIEM manager inventory, software component identity, raw config, or alert telemetry | `Node.runtime.network_detection_engines` when observed; engine and child refs may be targeted through qualified runtime refs; see ADR-044 |
| Application HTTP route/API/UI surface (routes, methods, request inputs, responses, route-specific weakness placement) | Participant-observable application state, not transport-service or vulnerability authoring | `Node.runtime.applications` when observed; see ADR-026 |
| Mail service logical state (SMTP/submission/IMAP listeners, capabilities, mailboxes, aliases, routing, queues, settings) | Participant-observable mail-service state, not HTTP routes, filesystem evidence, or generic account authoring | `Node.runtime.mail_services` when observed; same-node transport refs remain in `Node.services`; see ADR-038 |
| DNS authoritative/recursive service logical state (zones, RRsets, resolver policy, DNSSEC posture, dynamic-update posture, settings, evidence refs) | Protocol runtime inventory, not transport bindings, container resolver options, raw zone files, or HTTP application state | `Node.runtime.dns_services` when observed; service/zone/RRset refs may be targeted through qualified runtime refs; see ADR-039 |
| SIEM/security-monitoring manager runtime inventory (manager modules, listeners, enrolled agents/groups, detection content sets, parsed detection definitions, bounded settings, API/control-plane posture) | Log-management/security-monitoring runtime inventory and loaded-definition manifests, not transport bindings, process/unit state, raw config, raw events, alert telemetry, or rule-engine execution | `Node.runtime.security_monitoring_managers` when observed; manager, content-set, and detection-definition refs may be targeted through qualified runtime refs; see ADR-040 and ADR-045 |
| Application-internal RBAC store (principals, roles, resource-scoped permission grants, role mappings, tenants) | Application-internal authorization runtime state, not a wire-protocol directory or database engine GRANT surface | `Node.runtime.app_authorizations` when observed; the resource-scoped `permission_grant` is the defining addition; raw credentials are never stored; see ADR-046 |
| Recurring scheduled-job cadence and run-state | Product-neutral cadence runtime state, not systemd unit lifecycle or forwarder input/output authoring | `Node.runtime.scheduled_jobs` when observed; cadence + run-state only; systemd lifecycle remains `runtime.service_manager_units`; see ADR-047 |
| Non-relational datastore logical state (search clusters, structured index mapping/template manifests, wide-column stores, key-value stores, partitions, replication geometry, persistence posture, transport security, settings). Also per-node engine provenance (version/build hash/build type) and JVM/process memory posture (heap byte bounds, mlockall). Also a typed per-node engine-plugin inventory with per-plugin version, and a product-neutral client/peer node-endpoint inventory | Participant-observable non-relational datastore runtime state. Not the relational engine/GRANT surface, transport bindings, raw backend mapping/template bodies, or software component identity. Node endpoints are engine-published topology, not OS-bind or host-publication proof | `Node.runtime.datastore_services` when observed. The open `data_model` discriminator drives a required-profile guard. Mappings/templates are bounded manifests with refs, counts, summaries, digests, and evidence refs. Service and child refs (including nested node plugins/endpoints) may be targeted through qualified runtime refs. Node plugin/endpoint ids join the service-wide stable-id namespace. Internal RBAC is delegated via `authorization_ref`. Explicit redaction classifications omit raw setting values. See ADR-048 (amended by ADR-058) and ADR-057 |
| Platform-application runtime inventory with composable functional capabilities | Declared application identity and provider-neutral roles, not a product taxonomy, configuration-completeness claim, HTTP route surface, raw content body, distribution policy, or playbook execution semantics | `Node.runtime.platform_applications`; one application may declare several stable, targetable capabilities. TOSCA/CAMP separation of capability, requirement, artifact, and configuration and ADR-032's provider-neutral identity design are precedents only. `platform_kind` and `content_objects` remain deprecated compatible input; initial content remains under top-level `content`/service materialization; internal RBAC remains delegated via `authorization_ref`; see ADR-049 and ADR-088 |
| Forwarding / intel-sync agent runtime inventory (sources, transforms, ship targets, buffer policy, reload channels, settings for log forwarders and intel-sync co-processes) | Participant-observable agent-side shipping state, not SIEM manager inventory, detection-engine consumer state, scheduled-job cadence, systemd lifecycle, or a fake scenario node for an infrastructure-only sidecar | `Node.runtime.forwarding_agents` when the agent is node-hosted. Top-level `forwarding_agents` when the forwarder is off-node infrastructure realization. The open `agent_kind` discriminator drives a required-profile guard. Ship-target node/service refs resolve at scenario scope. Enrollment identities use a closed classification lattice and settings use explicit redaction classifications. The inter-node trust edge is a relationship forwarding edge. See ADR-050 and ADR-057 |
| Container-spawn orchestration-authority runtime inventory (engine, scope, spawn templates, lifecycle policy, realized children, privilege class referencing a control-interface shell) | Participant-observable container-spawn authority state, not the control-interface shell itself, software component identity, or workflow execution semantics | `Node.runtime.orchestration_authorities` when observed; the open `privilege_class` discriminator drives a required-profile guard; `control_interface_ref` resolves to a same-node `RuntimeControlInterface` (host-root-equivalent requires a read-write docker socket); the control-interface shell is referenced, never duplicated; see ADR-051 |
| Vendor-specific AD DS/LDAP/SCIM/IAM/SAML/OIDC schema clone | Provider coupling and false portability | Neutral `Node.runtime.identity_authorities` inventory when observed; provider identifiers remain data; see ADR-032 |
| Service-manager unit identity and selected systemd state | Portable stable identity plus optional exact native names. Systemd lifecycle remains distinct from installed software, transport services, live processes, container init, restart policy, and authored conditions | `Node.runtime.service_manager_units` uses `unit_id` as the comparison key. Native names are preserved without fabricated suffixes. Only explicit systemd selection activates the flat lifecycle-state contract. Raw manager output remains evidence. See ADR-035 |
| Framework-specific participant APIs | Framework coupling | Integration adapters outside the core SDL/runtime |
| Terraform module composition            | Import, version, namespace, parameter, locking, and packaging patterns | Implemented as deterministic SDL module/import expansion with OCI packaging, lockfiles, and trust policy |
| Full CACAO workflow surface             | Current SDL covers decisions, switch/case routing, reusable workflow calls, retries, explicit joins, cancel/timeout lifecycle contracts, and explicit compensation targets/order | Not implemented: richer exception control and compensation-of-compensation semantics |
| Full Step Functions / SCXML execution model | Current SDL adopts only the parts needed for objective-centric branching, retry, and explicit joins | Not implemented: richer workflow/event semantics beyond the current SDL scope |
| VSDL SMT verification                   | Too heavyweight for broad default use today | Outside the current default verification scope |
