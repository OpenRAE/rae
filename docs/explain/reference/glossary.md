# Glossary

This glossary is a reference aid. The normative definitions stay in `specs/`,
the published schemas, the source code, and the ADRs.

## System and environments

**OpenRAE**
: Open Reproducible Agentic Environments. It is the full system in this
  repository. The system has specifications, contracts, reference
  implementations, examples, and assurance material. OpenRAE is more than its
  SDL. It is also more than one backend or one application domain.

**Agentic environment**
: A declared and realized setting for one or more participants. The
  participants get observations and take actions. They use resources and work
  with other participants.

They are evaluated under stated controls. A
  participant can be a software agent, a policy, a script, or a human-control
  proxy. This term is only an explanation. It does not add a new schema or
  runtime guarantee.

**Reproducibility support**
: OpenRAE keeps and links the records that a bounded attempt to reproduce a
  run needs. The records are authored intent, deterministic or governed variation, realization inputs, and participant behavior and observations. They also include apparatus identity, provenance, evidence, replay boundaries, and conformance results. With these records, you can make the attempt and
  assess it. OpenRAE does not guarantee deterministic runtime behavior or equal
  outcomes. It does not guarantee exact replay, scientific validity, or
  reproducibility.

**Realized environment**
: The concrete environment that OpenRAE makes from an authored scenario. The
  selected processor, backend, participant implementations, configuration, and
  runtime choices make it. It is not the same as the authored scenario. Some
  choices are not fully specified. These choices need a disclosure of the
  realized form and the apparatus, where the applicable contracts supply one.

## Authoring and SDL

**OpenRAE SDL**
: The scenario description language in this repository. It uses YAML. It
  starts from the Open Cyber Range SDL surface. It adds sections and semantics
  that are specific to OpenRAE. See [Open Cyber Range SDL](https://documentation.opencyberrange.ee/docs/sdl/).

**SDL document**
: A YAML document. It must have a `name`. It can have composition fields and
  up to 21 named SDL sections.

**Authored scenario meaning**
: The scenario and experiment intent that the SDL records. It is the intent
  before the processor instantiates, compiles, or plans it. It is also the
  intent before a backend realizes it.

**Scenario**
: The content of an SDL document. It has the authored topology, services,
  accounts, content, and relationships. It also has the participants,
  objectives, workflows, and evaluation material.

**Experiment**
: The evaluation context around a scenario. It has objectives, workflows,
  observations, results, evidence, and provenance.

**Section**
: A top-level SDL mapping. Examples are `nodes`, `infrastructure`,
  `features`, `conditions`, `relationships`, `agents`, `objectives`,
  `workflows`, and `variables`.

**Module**
: An SDL unit that you can publish. It has an `id` and a `version`. It can
  have parameters, exports, and a description.

**Import**
: A reference from one SDL module to the source of a different module. The
  current source classes are `local:`, `oci:`, and `locked:`.

**Environment pack**
: A downstream unit for packaging and distribution. It can hold SDL scenarios
  and other assets that you can use again. It is not a different name for a
  scenario. It is not an SDL document phase or model, and it is not a realized
  environment.

The [env-packs repository](https://github.com/OpenRAE/env-packs)
  owns the pack structure and the pack tools. This repository stays the
  authority for the meanings that a pack uses. These are the meanings of the
  SDL, of the concepts, and of the trust policy for reusable assets. See
  [Scenario And Environment-Pack Vocabulary](../../migration/raes-rename.md#scenario-and-environment-pack-vocabulary).

**Variable**
: A declared placeholder for an attribute value. It applies to SDL objects
  that are already declared. Variables do not make or rename mapping keys. The
  lineage of variables includes CACAO playbook variables. See [CACAO Security Playbooks v2.0](https://docs.oasis-open.org/cacao/security-playbooks/v2.0/security-playbooks-v2.0.pdf).

**Relationship**
: A typed, directed edge between named scenario elements. The section comes
  from STIX relationship objects, with changes. See [STIX 2.1](https://docs.oasis-open.org/cti/stix/v2.1/stix-v2.1.html).

**Agent**
: The declaration of an autonomous scenario participant. It has action,
  knowledge, and scope fields. The CybORG scenario material for agents
  informed this section. See [CybORG](https://arxiv.org/abs/2108.09118).

**Objective**
: A declarative experiment task. It binds actors, targets, timing, and
  success criteria.

**Workflow**
: A control graph over objectives and workflow steps. This repository owns
  the OpenRAE workflow semantics. CACAO is prior art for the workflow structure
  of playbooks. See [CACAO Security Playbooks v2.0](https://docs.oasis-open.org/cacao/security-playbooks/v2.0/security-playbooks-v2.0.pdf).

## Processing and contracts

**Processor**
: The layer that instantiates SDL and compiles runtime models. It also plans
  changes and validates apparatus capabilities. It controls the live
  operations of the control plane.

**Instantiation**
: A pass that the repository owns. It applies explicit parameter values and
  SDL variable defaults. It rejects placeholders that it cannot resolve. Its
  output is a concrete scenario.

**Runtime model**
: The typed, compiled form of a scenario. The processor uses it after
  validation and instantiation.

**Execution plan**
: The processor output that compares a runtime model with a backend manifest
  and a runtime snapshot, and resolves the differences.

**Provisioning plan**
: The part of the execution plan for resources and bindings that a backend
  can deploy.

**Orchestration plan**
: The part of the execution plan for events, scripts, stories, workflows, and
  inject state.

**Evaluation plan**
: The part of the execution plan for condition bindings and objectives.

**Runtime snapshot**
: The typed state model of the current runtime. The planner and the manager
  use it to show the resources, dependencies, and status values.

**Backend**
: An apparatus surface that realizes scenario targets. It can use
  infrastructure, emulation, simulation, or stubs. This repository has backend
  contracts, stubs, and conformance checks. It does not have a production
  cyber-range backend.

**Manifest**
: A declaration that a machine can read. It gives the identity of an
  apparatus surface. It also gives its compatibility, realization support,
  limits, and capabilities.

**Portable contract**
: A contract that does not depend on one language. It keeps the same meaning
  across processors, backends, participants, and live execution surfaces.

**Control plane**
: The live execution surface of the current processor layer. It handles the
  operations that the processor manages. It also gives status values, workflow
  results, evaluation results, and history streams.

**Participant implementation**
: An agent, policy, script, or human-control proxy that uses participant
  contracts during a run. The current repository describes this surface only
  in its architecture. Published schemas do not fully cover it yet.

**Reference implementation**
: The Go implementation under `implementations/go/`. It does parsing,
  validation, instantiation, compilation, and planning. It also has the contract
  bindings and conformance checks. The `OpenRAE/runtime` repository owns the
  reference control plane.

## Evidence, authority, and reference material

**Live runtime state**
: The operational state that planning, control, observation, or execution
  uses.

**Evidence artifact**
: A recorded observation, result, history event, or related output. You use
  it to evaluate or compare runs.

**Provenance**
: Metadata about where something came from. It records the source,
  transformation, runtime, apparatus, or evidence origin. You need it to
  interpret a scenario or a run result.

**Authority boundary**
: The repository policy that tells which roots have normative authority. It
  also tells which roots hold implementation, explanation, or support
  material.

**Normative spec**
: A document under `specs/` that defines repository semantics. The semantics
  do not depend on one implementation.

**ADR**
: An architecture decision record under `docs/decisions/adrs/`.

**Formal artifact**
: A specification, invariant set, or model under `specs/formal/`. You use it
  to reason about semantics or about subsystems that keep state.

**Concept authority**
: The repository layer that binds concepts to explicit authority records.
  It binds concept families that occur again, controlled vocabularies,
  reference models, and semantic profiles.

**Backend conformance**
: The contract and fixture rules for backends. They check that backend
  declarations and results agree with the published OpenRAE contracts.

**Surface**
: A named and bounded scope of an OpenRAE artifact or apparatus. It has a
  contract. Governed vocabularies and concept bindings apply to it. The
  normative definition is in `specs/concept-authority/concept-authority.md`.
  That file also has the rule that tells if you have one surface or two.

**Apparatus**
: The surfaces around an authored scenario. They are the processor, backend,
  participant, live execution, evidence, and provenance surfaces.

## Primary references

- [Open Cyber Range SDL](https://documentation.opencyberrange.ee/docs/sdl/)
- [CACAO Security Playbooks v2.0](https://docs.oasis-open.org/cacao/security-playbooks/v2.0/security-playbooks-v2.0.pdf)
- [STIX 2.1](https://docs.oasis-open.org/cti/stix/v2.1/stix-v2.1.html)
- [OCSF](https://ocsf.io/)
- [CybORG](https://arxiv.org/abs/2108.09118)
- [IEEE HLA 1516 family](https://standards.ieee.org/ieee/1516/3744/)
- [SISO Cyber DEM](https://cdn.ymaws.com/www.sisostandards.org/resource/resmgr/standards_products/siso-std-025-2023_cyberdem.pdf)
