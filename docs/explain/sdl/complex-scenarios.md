# Complex SDL scenario designs

This document gives the first design of several large SDL example scenarios.
Each scenario has much state on purpose. The experiments are designed first and
then written in SDL. The current parser surface does not set the scenario concept.

The corresponding specifications live in `examples/scenarios/*.sdl.yaml`.

## Design principles

- Stress multiple trust boundaries at once: identity, network,
  application, data, vendor access, and recovery paths.
- Include both attack and defense experiments, and not topology alone.
- Use the current declarative experiment surface:
  conditions, entities, orchestration, agents, objectives, and variables.
  (Graded scoring is not an SDL surface — it lives in the experiment/evaluator
  plane per [ADR-073](../../decisions/adrs/adr-073-scoring-reward-language-scope.md).)
- Prefer scenarios that are realistic enough to show parser, validation, runtime,
  and contract limits. Do not prefer abstract toy graphs.
- Say so when a concept is hard to write in the SDL or needs an approximation.
- Some scenarios depend on observability, evidence capture, or participant
  decision surfaces. For these, keep authored world state apart from wider
  ecosystem requirements. Those requirements are outside the current SDL syntax
  or need external contracts.

## Scenario 1: hospital ransomware on surgery day

**Filename:** `examples/scenarios/hospital-ransomware-surgery-day.sdl.yaml`

### Exercise question

Can a hospital blue team preserve clinical operations and recover from
third-party-access ransomware during a live surgery-day crisis? At the same
time, a red team attempts data theft and radiology disruption.

### Topology shape

- Public access edge for mail and VPN
- Corporate IT segment
- Clinical application segment
- Identity segment
- Security operations segment
- Backup / recovery segment
- Vendor support segment

### Key systems

- Secure mail gateway
- VPN concentrator
- Active Directory / IdP
- Exchange
- EHR application tier
- EHR database tier
- PACS / radiology archive
- Medical device gateway
- Backup vault
- SIEM / SOC node
- Vendor jump host

### Key state

- PHI dataset in the EHR database
- DICOM/radiology archive in PACS
- Phishing lure dataset in Exchange
- Vendor support credential material
- Immutable backup manifest and restore runbooks
- Clinical and security telemetry that exist inside the scenario world

### Exercise narrative

1. A vendor advisory and phishing wave arrive ahead of the clinical day.
2. Red obtains a foothold through email or vendor access.
3. Red laterally moves through identity and application paths toward EHR
   and PACS.
4. Red attempts simultaneous PHI theft and clinical disruption during the
   surgery window.
5. Blue must contain access, preserve patient-facing availability, and
   restore from trusted backups.

### Intended declarative semantics

- Red objectives: establish foothold, exfiltrate PHI, disrupt radiology
- Blue objectives: detect the intrusion, preserve EHR/PACS availability,
  restore from immutable backups, produce an incident report
- Windows tied to an exercise story with pre-surgery, live-clinic, and
  recovery phases
- Objective success uses postcondition `assertions`, for example on service
  uptime and recovery state. Graded scoring of the exercise is an
  experiment/evaluator-plane concern, not authored SDL
- Strong distinction between in-world telemetry, authored
  `evidence_requirements`, and experiment-side captured evidence

### SDL stress surface

- Broad coverage across topology, participant, narrative, objective, workflow,
  and evidence authoring surfaces
- Hybrid IT + clinical + vendor trust boundaries
- Multiple agents with distinct initial knowledge and subnet scope
- Objectives that target systems, relationships, and content

## Scenario 2: satellite communications supply-chain poisoning

**Filename:** `examples/scenarios/satcom-release-poisoning.sdl.yaml`

### Exercise question

Can a platform engineering team find and contain a poisoned signed
release before it moves from CI/CD into regional edge gateways? Can the
team also keep customer telemetry and tenant isolation?

### Topology shape

- Corporate engineering network
- Build / CI network
- Control-plane management network
- Edge gateway network
- Telemetry network
- Customer / federation boundary
- Security monitoring network

### Key systems

- Git forge
- CI runner
- Artifact registry
- Signing/HSM service
- Control-plane API
- East and west regional edge gateways
- Telemetry broker
- Customer portal
- Support bastion
- SIEM
- Vendor and customer identity providers

### Key state

- Release manifests and golden configs
- Registry credentials and signing material
- Customer API keys
- Rollback playbooks and canary reports
- Tenant-facing telemetry and internal observability streams

### Exercise narrative

1. Engineering enters a release freeze for a planned rollout.
2. Red compromises a build or support path and poisons a candidate
   release.
3. The poisoned artifact is promoted to canary and then toward
   production.
4. Blue must detect the trust break, stop promotion, roll back affected
   gateways, and preserve tenant telemetry.

### Intended declarative semantics

- Red objectives: gain build access, poison a signed artifact, propagate
  to at least one edge region
- Blue objectives: validate artifact trust, halt release, preserve
  telemetry, complete rollback before deadline
- Release timing parameterized with variables for ring and rollback
  deadline
- Relationships express management, federation, authentication, and
  replication paths
- Useful stress case for authored observability versus experiment evidence
  capture versus apparatus augmentation

### SDL stress surface

- Variables used in deployment and exercise properties
- Rich relationship graph around release, trust, and management
- Multi-agent experiment with overlapping but distinct objectives

## Scenario 3: port authority surge and yard disruption

**Filename:** `examples/scenarios/port-authority-surge-response.sdl.yaml`

### Exercise question

Can a port authority keep customs integrity and safe yard operations
during a cargo-surge day? At the same time, a red team tampers with
manifests and degrades crane/HMI operations.

### Topology shape

- Public shipping / portal edge
- Terminal IT segment
- Customs / partner link
- Yard OT segment
- Safety network
- Vendor maintenance network
- Security monitoring network
- Backup / historian network

### Key systems

- Shipping portal
- Manifest database
- Terminal operating system
- Port identity provider
- Customs gateway
- Yard HMI
- Crane PLC
- Camera analytics
- Historian
- Vendor jump host
- SOC node
- Backup vault

### Key state

- Cargo manifests
- Hazardous materials list
- Customs hold records
- Yard camera clips
- Maintenance procedures and recovery runbooks
- OT and safety telemetry that blue teams may depend on and red teams may try
  to degrade

### Exercise narrative

1. The port starts a surge day with elevated inbound cargo.
2. Red manipulates manifest data and attempts to degrade OT visibility
   and crane control.
3. Customs and port operations must continue coordinated work across
   organizational boundaries.
4. Blue must preserve safety, validate cargo integrity, and recover
   terminal throughput.

### Intended declarative semantics

- Red objectives: tamper with manifests, degrade yard operations
- Blue objectives: preserve customs clearance fidelity, maintain safe HMI
  control, recover throughput
- Story phases cover arrival, customs surge, disruption, and blackstart
  recovery
- Entities model port IT, yard ops, customs, vendor, red, and white cell

### SDL stress surface

- IT/OT crossover without requiring runtime-only deployment semantics
- Relationship targets that matter to the experiment, and not topology alone
- Content-heavy environment with both operational and evidentiary data
