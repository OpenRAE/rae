# Scenario/Delivery classification drift audit and remediation

Issue #400 audits OpenRAE design surfaces and repairs them. It looks for
residue of an earlier error in the classification of scenario and delivery.
The error put a fact outside the SDL scope because its words looked like
Docker, Compose, SSH, seccomp, init, network, or process configuration. The
correct question is different. Is the fact on a realized range node? Can a
participant, evaluator, scanner, or process in the range call it, observe it,
depend on it, or change it?

This is an audit and remediation record. It fixes the live drift that this
pass found. For the remaining narrow surfaces, it records why they are
retentions on principle. They are not cases of the old classification rule.
Some checked surfaces already apply the corrected boundary. For these, this
record does not change ADRs, schemas, contracts, or runtime models.

The file paths are those of the audited revision. The Go cutover removed the
Python files that it names.

## Boundary used

The audit applies the rule that
[ADR-033](../../decisions/adrs/adr-033-scenario-delivery-boundary-for-runtime-node-state.md)
accepted. Classify by the semantic place of a fact, not by backend syntax.
Runtime node state does not become a delivery concern only because Docker,
Compose, Podman, Kubernetes, a harness, or an inspector showed the evidence.
The delivery mechanics stay the orchestrator, the host kernel, the container runtime, and the backend adapter. They also stay the control plane, the build executor, and the local operator state of the host.

The external sources are the current OpenRAE lineage set. The audit does not
add a new taxonomy:

- [Open Cyber Range SDL](https://documentation.opencyberrange.ee/docs/sdl/reference/),
  for the scenario surface that authors see.
- [CyRIS](https://www.jaist.ac.jp/~razvan/publications/cyris_facilitating_training.pdf),
  [VSDL](https://arxiv.org/abs/2001.06681), and
  [CRACK](https://www.sciencedirect.com/science/article/pii/S0167404820301103),
  for the need to build and validate cyber-range scenarios that you can
  repeat.
- [OCSF](https://ocsf.io/), [CACAO v2.0](https://docs.oasis-open.org/cacao/security-playbooks/v2.0/security-playbooks-v2.0.html),
  and [STIX 2.1](https://docs.oasis-open.org/cti/stix/v2.1/stix-v2.1.html),
  for the rules of portable schemas, workflows, and typed references.
- [Docker Compose services](https://docs.docker.com/reference/compose-file/services/)
  and [Docker Compose volumes](https://docs.docker.com/reference/compose-file/volumes/),
  as primary references for the words of backend evidence. They are not SDL
  authority.

## Method

The audit read these items again: the issue body, ADR-021 to ADR-034, the SDL
explanation set, `specs/`, `contracts/`, and the implemented runtime and test
surfaces under `implementations/python/`. Searches looked for words of
exclusion. Examples are `delivery`, `deployment`, `backend-specific`,
`implementation layer`, `infrastructure detail`, `runtime state`, and
`participant`.

Each finding records these items:

- The surface and the citation.
- The suspect exclusion or scope language.
- If the finding involves range-node state that participants can use.
- The disposition and each remediation that this issue applied.

Status vocabulary:

- `fixed-drift`: The words could exclude runtime node state that participants
  can use, because it looks like a backend or tool. This issue corrected the
  words.
- `already-corrected`: The surface shows a drift pattern. ADR-033 or a
  specific runtime ADR already corrected it.
- `principled-retention`: A narrow scope has a valid reason. The reason is a
  semantic owner, a security or redaction boundary, or the difference between
  source and runtime. The reason is not the wrong classification rule.
- `no-drift-found`: The audit checked the surface. It did not find the
  pattern of the old rule.

## Audit coverage

| Surface | Evidence read | Result |
| --- | --- | --- |
| ADR-021 | `docs/decisions/adrs/adr-021-falsification-first-claim-evidence-gate.md` | no-drift-found |
| ADR-022 | `docs/decisions/adrs/adr-022-participant-behavior-and-interaction-semantics.md` | no-drift-found |
| ADR-023 | `docs/decisions/adrs/adr-023-container-image-build-provenance-surface.md` | principled-retention |
| ADR-024 | `docs/decisions/adrs/adr-024-local-identity-inventory-surface.md` | already-corrected |
| ADR-025 | `docs/decisions/adrs/adr-025-container-network-realization-surface.md` | already-corrected |
| ADR-026 | `docs/decisions/adrs/adr-026-application-http-surface-inventory.md` | principled-retention |
| ADR-027 | `docs/decisions/adrs/adr-027-container-init-reaper-runtime-surface.md` | already-corrected |
| ADR-028 | `docs/decisions/adrs/adr-028-container-seccomp-security-options-surface.md` | already-corrected |
| ADR-029 | `docs/decisions/adrs/adr-029-database-logical-state-runtime-surface.md` | already-corrected |
| ADR-030 | `docs/decisions/adrs/adr-030-process-scoped-linux-capability-policy.md` | already-corrected |
| ADR-031 | `docs/decisions/adrs/adr-031-ssh-server-configuration-surface.md` | already-corrected |
| ADR-032 | `docs/decisions/adrs/adr-032-directory-domain-identity-runtime-surface.md` | already-corrected |
| ADR-033 | `docs/decisions/adrs/adr-033-scenario-delivery-boundary-for-runtime-node-state.md` | boundary-source |
| ADR-034 | `docs/decisions/adrs/adr-034-runtime-software-component-inventory.md` | principled-retention |
| lineage.md | `docs/explain/sdl/lineage.md` | no-drift-found |
| sections.md | `docs/explain/sdl/sections.md` | fixed-drift |
| validation.md | `docs/explain/sdl/validation.md` | no-drift-found |
| limitations.md | `docs/explain/sdl/limitations.md` | no-drift-found |
| runtime-architecture.md | `docs/explain/sdl/runtime-architecture.md` | no-drift-found |
| precedents.md | `docs/explain/sdl/precedents.md` | already-corrected baseline plus principled retention |
| specs/ | `specs/formal/participant-semantics/`, `specs/formal/runtime-contracts/`, `specs/formal/realization/` | no-drift-found |
| contracts/ | `contracts/README.md`, `contracts/concept-authority/`, `contracts/schemas/` | no-drift-found |
| implementations/python/packages/raes/ | runtime models, parser, validator, and tests for runtime surfaces | aligned with corrected boundary |

## Findings

### D-001 Sections runtime summary has a wording-risk residue

**Surface:** `docs/explain/sdl/sections.md`

**Citation:** Before the fix, the runtime summary in
`docs/explain/sdl/sections.md` started with "observed compute/runtime facts
that are not authored deployable features or exposed network services". The
same section then documents these items correctly:
`runtime.network.published_ports`, `runtime.applications`,
`runtime.database_services`, `runtime.identity_authorities`, and the SSH and
runtime state.

**Suspect exclusion or scope language:** A reader can misread "not ... exposed
network services". The reader can think that it removes service exposure that
participants can use from the runtime state, because it looks like network or
deployment words.

**Boundary analysis:** The prose around it and the implemented models apply
the correct boundary:

- Bindings that the host publishes are facts about runtime and host exposure.
- HTTP route inventories are application state that participants can observe.
- Database listeners are observations of the database process.
- SSH server policy is daemon policy that participants can observe.

Thus the drift is a risk in the words. It is not drift in the schema or the
implementation.

**Disposition:** fixed-drift. `docs/explain/sdl/sections.md` now states that
`runtime` covers observed facts about realized compute nodes. This applies to
VM and container realizations. It includes the runtime state that
participants can observe and that analysis needs. The text also states
explicitly that some state is not excluded only because the evidence came
from Docker, Compose, a scanner, or a backend inspector. This state includes
bindings that the host publishes, application routes, daemon policy,
databases, identity authorities, and other state that participants can use.

### A-001 Precedents deliberate omissions baseline is corrected

**Surface:** `docs/explain/sdl/precedents.md`

**Citation:** `docs/explain/sdl/precedents.md:220` states that the current rule
is semantic and does not depend on syntax. The deliberate-omissions table now maps each of these items to its owning surface or to an omission on principle. The items are port mappings, volume mounts, Linux capabilities, and network realization. They also include HTTP application routes, local identity, image provenance, and directory and domain identity.

**Suspect exclusion or scope language:** The old rule was "looks like
Docker/Compose config, therefore backend implementation layer." That is the
source rule of issue #399. It is not the current text.

**Boundary analysis:** The current `precedents.md` does not exclude runtime
node state only because Docker or Compose showed it. It keeps raw backend
payloads and the local delivery mechanics of the host apart from typed
runtime observations and source provenance.

**Disposition:** already-corrected. This stays the baseline reference for the
fixed boundary. It is not an edit target of issue #400.

### A-002 Runtime network exposure was corrected into node runtime state

**Surface:** ADR-025 and the implemented SDL runtime network surface.

**Citation:** `docs/decisions/adrs/adr-025-container-network-realization-surface.md:40`
puts the facts of container network realization under `Node.runtime`.
`docs/decisions/adrs/adr-025-container-network-realization-surface.md:63`
keeps host publication apart from services and the exposed ports of images.
The implementation evidence is in
`implementations/python/packages/raes/runtime_network.py` and the validator
references near `implementations/python/packages/raes/validator/`.

**Suspect exclusion or scope language:** Host port bindings, aliases, endpoint IDs, and DNS names can look like Docker or Compose deployment fields. The driver and IPAM details of the backend can look the same.

**Boundary analysis:** The current ADR and code classify the observed facts of
endpoints and host publication as runtime and host exposure on the node. They
keep the classification of identifiers that the backend generates. They keep
raw inspect payloads outside the portable SDL model.

**Disposition:** already-corrected. The audit found no more drift in ADR-025,
the runtime model code, or the tests.

### A-003 Init, seccomp, and capability posture were corrected as runtime security state

**Surface:** ADR-027, ADR-028, ADR-030, and the related runtime models.

**Citation:** The decisions put these facts in the runtime surfaces:

- `docs/decisions/adrs/adr-027-container-init-reaper-runtime-surface.md:42`
  puts the init and PID-1 reaper facts that the backend injects under the
  runtime container configuration.
- `docs/decisions/adrs/adr-028-container-seccomp-security-options-surface.md:37`
  puts seccomp and the native security options of the backend under the
  runtime container configuration.
- `docs/decisions/adrs/adr-030-process-scoped-linux-capability-policy.md:35`
  keeps the Linux capability facts of each process under
  `Node.runtime.linux_capabilities`.

The implementation evidence is in
`implementations/python/packages/raes/runtime_container.py` and
`implementations/python/packages/raes/runtime_capabilities.py`.

**Suspect exclusion or scope language:** `init: true`, `security_opt`, and
`cap_add`/`cap_drop` are terms that look like backend configuration.

**Boundary analysis:** The current decisions do not make the old
classification error. They model runtime facts that participants can observe,
or that are important for security, under typed runtime surfaces. They exclude raw Docker and Compose inspect payloads as delivery or evidence concerns. They also exclude the provisioning behavior of the backend and argv that has secrets.

**Disposition:** already-corrected. The audit found no current drift in the
alignment of ADRs, code, and tests.

### A-004 SSH server policy was corrected as participant-observable daemon state

**Surface:** ADR-031 and the implemented SSH runtime surface.

**Citation:** `docs/decisions/adrs/adr-031-ssh-server-configuration-surface.md:31`
puts the SSH server configuration under the node runtime. The lines near
`docs/decisions/adrs/adr-031-ssh-server-configuration-surface.md:47` identify
`AcceptEnv`, `ForceCommand`, and `Match` rules as sshd policy that
participants can observe. The implementation evidence is in
`implementations/python/packages/raes/runtime_ssh_server.py` and
`implementations/python/packages/raes/validator/`.

**Suspect exclusion or scope language:** `sshd_config`, wrapper commands, and
accepted environment names can look like details of the backend or the
process implementation.

**Boundary analysis:** The corrected classification is explicit. These items
do not own the SSH daemon policy: transport service bindings, account
resources, environment values, process evidence, and HTTP applications. The
daemon policy itself is a runtime configuration fact of the node. It changes
the login surface of the participant.

**Disposition:** already-corrected. No schema or text drift stays in this
surface.

### A-005 Database and identity-authority inventories were corrected as runtime logical state

**Surface:** ADR-029, ADR-032, `sections.md`, schemas, and runtime models.

**Citation:** `docs/decisions/adrs/adr-029-database-logical-state-runtime-surface.md:40`
puts the observations of database logical state under `Node.runtime`.
`docs/decisions/adrs/adr-032-directory-domain-identity-runtime-surface.md:63`
does the same for directory and domain identity observations. The generated
schema descriptions in `contracts/schemas/sdl/sdl-authoring-input-v1.json`
and `contracts/schemas/sdl/instantiated-scenario-v1.json` carry these
surfaces. The model evidence is in
`implementations/python/packages/raes/runtime_database.py` and
`implementations/python/packages/raes/runtime_directory_identity.py`.

**Suspect exclusion or scope language:** Database catalogs, database roles, and provider identifiers can look like backend payloads of one product. Authority facts of LDAP, AD, SCIM, OIDC, SAML, and IAM can look the same.

**Boundary analysis:** The current decisions keep the identifiers of vendors
and providers as data. They keep neutral, stable OpenRAE IDs. They keep the
runtime logical state apart from these items:

- Top-level authored accounts.
- `Node.services`.
- Local identity.
- Application routes.
- Raw catalog dumps.
- Downstream schemas for attack graphs or telemetry.

**Disposition:** already-corrected. The audit found no drift that needs
remediation.

### A-006 Service-manager unit state was corrected as participant-observable lifecycle state

**Surface:** ADR-035 and the implemented runtime surface for service-manager
units.

**Citation:** `docs/decisions/adrs/adr-035-service-manager-unit-state-runtime-surface.md:54`
puts the state of service-manager units under
`Node.runtime.service_manager_units`. The lines near
`docs/decisions/adrs/adr-035-service-manager-unit-state-runtime-surface.md:62`
list the fields that participants can observe:

- The manager kind and the native unit name.
- The load, enable, active, and sub state.
- The result and the exit code.
- The main PID and the unit-file path.
- The `ExecStart`, which can be redacted.
- An optional reference to a service on the same node.

The implementation evidence is in
`implementations/python/packages/raes/runtime_service_units.py` and the new
validator hook in `implementations/python/packages/raes/validator/`.

**Suspect exclusion or scope language:** `systemctl` output, unit-file text, and journal excerpts can make this look like a delivery concern of the backend only. Nearness to the Docker or container-host configuration can do the same.

**Boundary analysis:** The corrected classification is explicit. Some units
are failed, disabled, static, enabled but not running, or active and exited.
These are lifecycle facts that participants can observe.

The current surfaces cannot own their meaning. These surfaces are `Node.services`, `conditions`,
`runtime.processes`, `runtime.container`, `runtime.operational_policy`,
`runtime.ssh_servers`, packages, software components, content, and the
filesystem inventory. The surface keeps raw `systemctl`, `journalctl`, and
unit-file output out of the portable schema. `ExecStart` values that have
secrets use the redacted shape.

**Disposition:** already-corrected. This surface needs no more drift
remediation.

### R-001 Image build provenance remains source-artifact state, not runtime node state

**Surface:** ADR-023 and `precedents.md`

**Citation:** `docs/decisions/adrs/adr-023-container-image-build-provenance-surface.md:40`
puts build provenance on the boundary of the source artifact. The lines near
`docs/decisions/adrs/adr-023-container-image-build-provenance-surface.md:51`
keep image defaults apart from the effective runtime state.
`docs/explain/sdl/precedents.md:245` keeps the Dockerfile and the build run as
delivery and packaging. It keeps the observable provenance of the image and
the source on `Source.build`.

**Suspect exclusion or scope language:** Dockerfile instructions, build
arguments, layers, image labels, and mappings from source to runtime look
like Docker or OCI.

**Boundary analysis:** This is not the old error again. The runtime fact that
participants can use is the realized node state. Build provenance is the
provenance of a file. ADR-023 keeps the image defaults and the build inputs.
It does not make the mechanics of the build run into runtime node state. It
does not take Dockerfile syntax as SDL authority.

**Disposition:** principled-retention. This surface needs no drift
remediation, because the current boundary is the provenance of the source
artifact. It is not runtime node state.

### R-002 HTTP-only application inventory is narrow but principled

**Surface:** ADR-026 and `sections.md`

**Citation:** `docs/decisions/adrs/adr-026-application-http-surface-inventory.md:40`
limits the first application surface to the inventory of HTTP routes, APIs,
and UIs under the node runtime.
`docs/decisions/adrs/adr-026-application-http-surface-inventory.md:140` names
future variations. Examples are virtual hosts, GraphQL, WebSocket, and
gRPC-over-HTTP. `docs/explain/sdl/sections.md:472` documents
`runtime.applications` as HTTP application state that participants can
observe.

**Suspect exclusion or scope language:** A narrow `runtime.applications` scope
could become drift. This would occur if it excluded daemon or application
state that participants can use, only because the state is not a web route.

**Boundary analysis:** The current ADR-026 does not make that error. It limits
this surface to HTTP for two reasons. First, the issue required HTTP parity.

Second, nearby concepts already own transport, host publication, source
files, content, vulnerabilities, and participant visibility. Separate runtime
surfaces handle the SSH and database examples. This shows separation on
principle. It does not show exclusion because of delivery.

**Disposition:** principled-retention. This surface needs no drift
remediation. Semantic ownership is the reason for the current HTTP scope.
The nearby daemon and database state that participants can use already has
separate runtime owners.

### R-003 Compose profiles and backend execution mechanics remain delivery concerns

**Surface:** `docs/explain/sdl/precedents.md`, ADR-033, contracts, and specs.

**Citation:** `docs/explain/sdl/precedents.md:243` keeps Docker Compose
profiles in the backend implementation layer. This changes only if an OpenRAE
surface for scenario or profile composition takes them.
`docs/decisions/adrs/adr-033-scenario-delivery-boundary-for-runtime-node-state.md:77`
defines the delivery machinery. It is the orchestrators, host kernels,
container runtimes, backend adapters, control planes, build executors, and
the local operator state of the host. `contracts/README.md` keeps the
declaration surfaces for backends and participant implementations as
contracts that do not depend on one language.

**Suspect exclusion or scope language:** Compose `profiles`, the selection of
the service lifecycle, and backend execution plans look close to scenario
composition.

**Boundary analysis:** The SDL does not take Compose profile labels. This does
not lose range-node state that participants can use. SDL nodes and runtime
observations already show the realized set of nodes. The machinery for
backend packaging and selection stays delivery. Only a future OpenRAE
composition surface, designed explicitly, could change this.

**Disposition:** principled-retention. The audit found no current drift.

### R-004 Runtime software component inventory keeps evidence vocabulary bounded

**Surface:** ADR-034, `sections.md`, `precedents.md`, and runtime software
models.

**Citation:** `docs/decisions/adrs/adr-034-runtime-software-component-inventory.md:24`
adds `Node.runtime.software_components` for runtime inventory facts of a node.
The lines near
`docs/decisions/adrs/adr-034-runtime-software-component-inventory.md:38` keep
raw CycloneDX, SPDX, package-manager, and scanner output as evidence and
provenance input. This output is not SDL authority.
`docs/explain/sdl/sections.md:453` keeps package-manager rows apart from the
identity of software components. `docs/explain/sdl/precedents.md:247`
classifies the identity of software components as state that the runtime
observes.

**Suspect exclusion or scope language:** Package rows, SBOM identifiers, and scanner provenance can look like the words of a backend, scanner, or evidence bundle. Manifest paths and installed paths can look the same. They can seem not to be
scenario or runtime semantics.

**Boundary analysis:** ADR-034 keeps the corrected boundary. Observed software
identity on a realized node is runtime state. But raw SBOM documents and scanner reports do not become normative SDL schemas. The output of package-manager commands and the native inspect payloads of the backend also do not.
Thus the current model includes the runtime fact that participants and
analysis need. It does not take in delivery or evidence machinery.

**Disposition:** principled-retention. The audit found no current drift in the
ADR, the docs, the runtime model, or the tests.

### R-005 Specs and contracts preserve apparatus/runtime separation

**Surface:** `specs/`, `contracts/`, and generated schemas.

**Citation:** These files keep the separation:

- `specs/formal/participant-semantics/README.md:243` explicitly warns against
  a mistake. The mistake is to think that the deployment topology is the
  experiment semantics.
- `specs/formal/runtime-contracts/README.md:20` puts the runtime support
  claims for participants in the apparatus capabilities of the backend. It
  does not put them in authored participant assignments.
- `contracts/concept-authority/concept-families-v1.json` keeps three families
  separate: scenario authoring, apparatus declarations, and evidence and
  provenance.

**Suspect exclusion or scope language:** A reader could misread backend capability declarations, runtime support for participants, and runtime snapshot contracts. The reader could think that they show that state that participants can use belongs outside the SDL.

**Boundary analysis:** The checked specs and contracts do the opposite. They
keep these items separate: authored scenario meaning, backend capability
support, runtime evidence of participants, and provenance. That separation
supports ADR-033. It does not repeat the old error with Docker and Compose
words.

**Disposition:** no-drift-found.

### R-006 Lineage and general SDL explanations preserve the corrected boundary

**Surface:** `lineage.md`, `validation.md`, `limitations.md`, and
`runtime-architecture.md`.

**Citation:** These files keep the corrected boundary:

- `docs/explain/sdl/lineage.md:14` says that OpenRAE keeps the logical
  scenario surface apart from backend realization.
- `docs/explain/sdl/lineage.md:200` keeps these items separate: authored
  scenario meaning, processor and runtime contracts, backend realization,
  participant implementations, live state, and evidence and provenance.
- `docs/explain/sdl/limitations.md:11` uses ADR-033 to keep authored
  deployment intent apart from observed runtime facts.
- `docs/explain/sdl/runtime-architecture.md:13` lists these items as separate
  surfaces: authored scenario meaning, the processor, the backend,
  participant implementations, live runtime state, and archived records.
- `docs/explain/sdl/validation.md:128` keeps wider concerns about participants
  and evidence capture out of the validator. This stays true until their
  authored or external contract surfaces exist.

**Suspect exclusion or scope language:** General explanation documents
frequently use wide words such as backend, deployment, runtime, and
validation. These words could hide the old error if they excluded state that
participants can use.

**Boundary analysis:** The checked explanation docs do not use backend or
deployment words as the test for exclusion. They always keep these items
separate: authored intent, observed runtime facts, backend realization,
participant apparatus, validation domains, and evidence and provenance.
`limitations.md` explicitly records these items as observed runtime facts:
bindings that the host publishes, runtime network realization, application
route state, database logical state, and identity-authority state. It does so
although the words of their evidence are close to Docker and the backend.

**Disposition:** no-drift-found.

### R-007 Actual code matches the corrected typed-surface boundary

**Surface:** `implementations/python/packages/raes/`

**Citation:** `implementations/python/packages/raes/runtime_configuration.py`
owns `mounts`, `filesystem_inventory`, `container`, `network`,
`linux_capabilities`, `local_identity`, `identity_authorities`,
`applications`, `database_services`, `ssh_servers`, and
`software_components`. `implementations/python/packages/raes/validator/` adds
cross-checks for runtime applications, databases, identity authorities, SSH,
networks, and capabilities. Tests in
`implementations/python/tests/test_sdl_models.py`, `test_runtime_models.py`,
`test_sdl_parser.py`, `test_sdl_validator.py`, and
`test_runtime_ssh_server.py` cover these surfaces.

**Suspect exclusion or scope language:** The implementation could have kept
the old rule in three ways. It could accept raw backend dictionaries. It
could omit runtime node state. It could hide facts that participants can
observe in `Node.services` or `infrastructure.properties`.

**Boundary analysis:** The code does not show that pattern. It uses closed,
typed models and validators for runtime node state. It keeps raw backend
payloads out of the portable model. It keeps nearby meanings in separate
surfaces.

**Disposition:** no-drift-found.

## Summary

The audit found one live residue of a risk in the words in `sections.md`, and
fixed it. A phrase in the runtime summary could make a reader think that facts
about exposed network services were excluded. But the rest of the document,
the ADRs, the schemas, and the implementation applied the corrected boundary.
After the recent fixes, the wider ADR, spec, contract, and code surfaces agree
with ADR-033. This includes the runtime software identity surface of ADR-034.
Some surfaces stay narrow.

Examples are HTTP applications, image provenance,
runtime software identity, and the omission of Compose profiles. Their scope
has a valid reason: semantic owner, provenance, and what participants can use.
The reason is not that their words look like backend words.
