# Scenario description language (SDL) reference

OpenRAE SDL is the language that you write scenarios in for Open Reproducible
Agentic Environments (OpenRAE). It uses YAML. It describes the declared intent
for agentic environments.

In these settings, participants get observations,
take actions, and work together. They are evaluated under stated controls. The
SDL does not depend on one domain. But its strongest current examples and its
lineage are in cyber.

The language starts from the
[Open Cyber Range SDL](https://github.com/Open-Cyber-Range/SDL-parser) surface. It keeps the coverage of the sections that come from OCR. It adds
content, accounts, relationships, agents, objectives, workflows, variables,
and other scenario concepts to that base. It is deliberately its own SDL. It
is not a close copy.

The SDL describes *what the scenario and experiment mean*. It is not a direct
recipe for deployment. Backend implementations use runtime contracts to make
SDL specifications into concrete agentic environments. The repository has
these SDL parts: instantiation, compilation, planning, contracts, backend
stubs, conformance checks, and a reference control-plane surface. It does not
have a production backend.

The SDL is part of a wider ecosystem architecture. This architecture has
different surfaces:

- The **authored scenario and experiment**, written in SDL.
- The **processor**. It instantiates, compiles, and plans. It also controls
  the live run.
- The **backend**. It realizes the scenario on infrastructure or simulation
  targets.
- **Participant implementations**, which are optional. Examples are agents,
  policies, scripts, and human-control proxies. They use participant contracts
  during a run.
- **Live runtime state**. It is for operational observation and control.
- **Archived files for runs, evidence, and provenance**. They are for
  comparison, replay, and experiment review.

These boundaries are important. The authored scenario meaning is separate from
the apparatus that realizes or evaluates it. The current portability claims
apply only to the schemas, contracts, stubs, examples, and tests of the
repository.

The raw YAML document is only the entry point. Layers above the syntax define
the semantic behavior of the SDL. These layers are the typed SDL models,
semantic validation, and the contracts of the runtime, compiler, and planner.
The repository policy that tells when to make these semantic layers formal is
in the
[coding standards](../reference/coding-standards.md).

Different SDL concerns come from different families of precedents:

- OCR is the main source for the sections.
- CACAO gives objectives, workflows, and variables.
- Mature control-flow systems make the workflow and runtime semantics stricter.
  Examples are Step Functions, Argo, and SCXML.
- Systems such as Kubernetes and Temporal give portable patterns for runtime
  boundaries.

The full map is in [Design Precedents](precedents.md).

The imported research also informs ecosystem concerns. The current SDL syntax
shows only part of these concerns. They include decision surfaces of
participants, hidden benchmark assets, trajectory collections, capture of
experiment evidence, and the apparatus of participant implementations.
Research on simulation and co-simulation across domains shows that the time
model is not a small runtime detail.

These items are part of the wider
apparatus: clock authority, time domains, pacing, synchronization, and
guarantees about the realized order. The current SDL syntax shows only a part
of this surface. It does this through timelines, timeouts, and controls like
budgets. The
primary references for this work on time and clocks are reviewed in the
[time-model research note](../../research/time-model/prior-art-and-design-criteria.md).

## Current use boundary

The current Python package supports these tasks:

- Parsing SDL.
- Semantic validation.
- Instantiation of variables.
- Compilation of the runtime model.
- Planning against backend manifests.
- Tests of the control-plane contracts.
- Backend conformance checks.

It does not deploy scenarios to a real range by itself. Some surfaces are only
partly done, or exist only in the architecture. These are the manifests for
participant implementations, the contracts for evidence capture and
provenance, and the full authoring model for time and clocks.

## Stable IDs, variable values

The SDL keeps its **symbol table** concrete when it parses. User-defined
identifiers are part of the language structure. They must be literal. Examples
are node keys, feature keys, account keys, relationship keys, entity keys, and
other named mapping keys.

Variables are for **attribute values** on things that are already declared.
Examples are counts, ports, CIDRs, paths, timings, and descriptions. Other
values that the runtime fills in are also in this group.

Thus:

- `nodes: {web: ...}`: `web` is a stable SDL identifier.
- `content.hostname-file.text: ${hostname}`: `${hostname}` is an attribute
  value that a variable sets.

A variable can set a hostname, IP, path, or display string. But you cannot use
`${...}` in a mapping key to make or rename a node.

Generic references across sections accept two forms. Examples are relationship
endpoints and objective targets. The forms are as follows:

- A bare name such as `webapp`, when the name is not ambiguous.
- A qualified reference such as `nodes.webapp`, `features.nginx`,
  `accounts.db-admin`, or `infrastructure.dmz-net`, when you must remove an
  ambiguity.

Named service bindings, named ACL rules, and workflow steps keep their current
qualified forms.

## Quick example

```yaml
name: simple-pentest-lab
description: Web app with SQL injection targeting a database

nodes:
  lab-net:
    type: Switch
  webapp:
    type: compute
    os: linux
    resources: {ram: 2 gib, cpu: 1}
    features: [flask-app]
    services: [{port: 8080, name: http}]
  database:
    type: compute
    os: linux
    resources: {ram: 1 gib, cpu: 1}
    features: [postgres]
    services: [{port: 5432, name: postgresql}]
    asset_value: {confidentiality: high}

infrastructure:
  lab-net: {count: 1, properties: {cidr: 10.0.0.0/24, gateway: 10.0.0.1}}
  webapp: {count: 1, links: [lab-net]}
  database: {count: 1, links: [lab-net]}

features:
  flask-app: {type: Service, source: vulnerable-flask-app}
  postgres: {type: Service, source: postgresql-16}

relationships:
  app-to-db:
    type: connects_to
    source: flask-app
    target: postgres

accounts:
  db-admin:
    username: admin
    node: database
    password_strength: weak
```

The example records no weakness classification. The SDL reader rejects the
old `vulnerabilities` fields with `sdl.classification-migration-required`.
Classifications are now in separate `external-concept-bindings/v1` documents.
See the
[external classification migration guide](../../migration/external-classifications.md)
for details.

## Documentation

- [SDL Sections Reference](sections.md) — Explanatory reference for the complete live authoring-section catalog
- [Parser Behavior](parser.md) — `sdl-yaml/v1`, explicit migration, typed normalization, and canonical identity
- [Scenario-Family Variation Points](variation-points.md) — Bounded domains, typed targets, constraints, and composition behavior
- [Supplied-Source Parsing](supplied-source-parsing.md) — Consumer parse of untrusted packs from supplied bytes, with pinned and locked local imports
- [Language-Service Tools](language-service.md) — Agent-facing completions, references, formatting, diagnostics, and structured edits
- [Agent Guidance Profile](agent-guidance.md) — Machine-readable scope boundaries, invariants, review priorities, and safe-operating expectations
- [Semantic Validation](validation.md) — Cross-reference checks and what the validator enforces
- [Account Credential Bindings](../../../specs/sdl/account-credential-bindings.md) — Normative fixture/operator binding, redaction, and disclosure semantics
- [Design Precedents](precedents.md) — Where each SDL element comes from
- [Academic Lineage](lineage.md) — Primary-source lineage for SDL semantics
- [Scenario/Delivery Drift Audit](scenario-delivery-drift-audit.md) — Audit and remediation record for classification drift after ADR-033
- [Limitations](limitations.md) — Current expressiveness and materialization gaps
- [Scientific-Scenario Completeness](scientific-scenario-completeness.md) — REV1 intended-use profiles and current blocking concerns
- [Testing](testing.md) — How to run unit tests, stress tests, and fuzz tests
- [Complex Scenario Designs](complex-scenarios.md) — Up-front design briefs for large example exercises
- [Runtime Architecture](runtime-architecture.md) — SDL-native compiler, composite plans, and runtime targets
- [Control-Plane Recovery Operations](control-plane-operations.md) — Health, shutdown, recovery classification, local backup/restore, and upgrade procedures

## Usage

```python
from raes import parse_sdl, parse_sdl_file

# From a string
scenario = parse_sdl(yaml_string)

# From a file
scenario = parse_sdl_file(Path("scenarios/my-scenario.yaml"))

# Skip semantic validation (structural only)
scenario = parse_sdl(yaml_string, skip_semantic_validation=True)

# Non-fatal authoring advisories
for advisory in scenario.advisories:
    print(advisory)
```

## Format boundary

This repository accepts only SDL documents. It does not support older
scenario formats that use metadata or modes. Migrate them before you parse
them.
