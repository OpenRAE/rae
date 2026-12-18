# Shared concept model

This note gives design guidance to developers for `GOV-917`. It also covers
the related concept-model requirements. These requirements are about extension
discipline, concept binding across files, reference models, and controlled
vocabularies.

This note is deliberately not an implementation plan. Its purpose is to keep
the next implementation pass on the correct architecture model.

## Goal

Make shared meaning real across OpenRAE files. Do not make the ontology into
the SDL, the manifests, or the layout of the contract schemas.

The main problem is semantic drift:

- The SDL says one thing.
- Processor manifests say something almost the same.
- Backend manifests say something almost the same.
- Provenance and reports use the same words again.

But none of these surfaces is bound to the same authoritative concept.

## Layer model

The shared-concept model has three layers.

### 1. Concept authority layer

This layer defines what the related cyber-domain concepts mean.

For now, UCO is the main candidate for the semantic spine. It covers concept
families such as these:

- Assets.
- Identities.
- Relationships.
- Observables.
- Actions or events.
- Tools or artifacts.

This layer is about semantic authority. It is not about authoring syntax.

### 2. OpenRAE concept layer

This layer defines the concepts that OpenRAE needs and that the cyber-domain
authority does not cover. These include:

- Scenarios.
- Tasks, runs, and studies.
- Declaration surfaces of processors, backends, and participants.
- Realization and disclosure.
- Provenance and evidence requirements.
- Time, clocks, and apparatus concerns.

These are native OpenRAE concepts, also when they relate to cyber-domain
concepts.

### 3. Artifact binding layer

In this layer, the SDL, manifests, contracts, provenance, and reports bind
their declared meaning to canonical concepts.

The binding layer stops local strings in one file from becoming the semantics
in practice.

## Guardrails

These constraints should guide each `GOV-917` implementation.

### UCO is not the SDL

Authors should not have to write UCO directly.

OpenRAE stays the authoring and ecosystem layer. The shared concept authority
is behind the authoring surface. It does not replace it.

### Ontology structure is not contract structure

Contracts, manifests, and reports do not have to copy the ontology layout.

Concept authority answers "what does this declared thing mean?" It does not
require each file to have the same shape as the ontology.

### OpenRAE-native concepts must be explicit

OpenRAE can need concepts outside the selected cyber-domain authority. Declare
these concepts explicitly as native OpenRAE extensions.

Do not make hidden local forks of imported concepts. Do not add new portable
labels unless you say which one of these they are:

- Adopted from the shared authority.
- Adapted from the shared authority.
- Native to OpenRAE.

### Bind concepts, not only labels

The implementation target is shared concept binding. The same words alone are
not sufficient.

Two files can use the same word for different meanings. Then the system still
drifts.

### Start with a narrow representative slice

The first concept-model slice should cover these cyber-domain concept
families. They are the most likely to occur in more than one family of files:

- Assets.
- Identities.
- Relationships.
- Observables.
- Actions or events.
- Tools or artifacts.

This is sufficient to see if the method works across the SDL, manifests,
provenance, and reports. It does not force the full ecosystem into one large
ontology task.

## What the first GOV-917 slice should make possible

The first slice should let the repository say more than "different files use
almost the same words."

It should let OpenRAE files state these facts:

- This SDL construct refers to a canonical concept.
- This manifest capability or declaration refers to the same concept.
- This provenance or report surface refers to that same concept.

The canonical family identifier is the key of the authoritative concept-family
catalog. Thus the concept identifier has authority at one boundary. It is not
copied into a local field in each file, where it can drift. Each family of
files can still keep the shape that fits its purpose.

## Cross-artifact concept binding (GOV-918)

`GOV-918` implements the artifact binding layer for apparatus manifests.

The `v2` backend manifests and the `v2` processor manifests must have a
`concept_bindings` section. Each entry maps a field path to a concept family
identifier from the authoritative catalog. The field path is the scope. It uses
dots between its parts.

For example, a backend manifest binds its provisioner vocabulary:

```json
"concept_bindings": [
  {"scope": "capabilities.provisioner.supported_node_types", "family": "assets"},
  {"scope": "capabilities.provisioner.supported_os_families", "family": "assets"},
  {"scope": "capabilities.provisioner.supported_content_types", "family": "tools-and-artifacts"},
  {"scope": "capabilities.provisioner.supported_service_materialization_profiles", "family": "tools-and-artifacts"},
  {"scope": "capabilities.provisioner.supported_account_features", "family": "identities"},
  {"scope": "capabilities.provisioner.supported_domain_profiles", "family": "identities"},
  {"scope": "capabilities.orchestrator.supported_sections", "family": "actions-and-events"},
  {"scope": "capabilities.evaluator.supported_sections", "family": "observables"}
]
```

Downstream tools can then answer this question: "Which concept family does
this manifest field belong to?" They do not need field-name conventions or
documentation for this.

The binding is required. It is not optional. This prevents gaps in the
specification where a concept binding is quietly omitted. The model validates
family identifiers against the authoritative catalog. Each scope path must
resolve to a governed vocabulary surface of the manifest. The file must
declare that surface.

## External knowledge binding effects (SEM-217)

`SEM-217` sets what an external knowledge binding can do to native OpenRAE
meaning. The effect is explicit, and its surface owns it. OpenRAE never infers
the effect from a label or a URL. It never infers it because an external source
uses almost the same words.

The current effect vocabulary is closed:

- `annotates`: The external reference adds context or evidence that people can
  review. By itself, it does not change the native meaning for validation,
  planning, runtime, or conformance.
- `aligns`: The OpenRAE concept family is adopted from the external authority
  with the same meaning. In the current UCO slice, adopted families align. They
  have an empty list of differences.
- `refines`: The OpenRAE concept family is adapted from the external authority.
  It keeps a reviewed mapping. It is narrower or different, and a record states
  how.
- `constrains`: A governed profile, manifest, or vocabulary surface limits the
  family or term that a field can use. A constraint is validation behavior that
  OpenRAE enforces. It is not descriptive metadata.

Implementation guidance:

- Resolve effects from the current contract data. This data is the
  concept-family provenance, `uco-alignment-v1`, the semantic-profile
  `required_bindings`, the manifest `concept_bindings`, and the governed scopes
  of the controlled vocabulary.
- Do not get the ontology live. Do not add runtime calls for one authority. Do
  not put tokens in process arguments.
- UCO, ATT&CK, OCSF, CACAO, STIX, OpenC2, CVE, exploit modules, and benchmark
  milestones are not SDL syntax. The SDL does not get their schemas
  automatically.
- Do not make `ConceptBinding` into a general model for mapping external terms.
  It stays the surface that binds a manifest vocabulary to a family.

### Portable external concept assertions

The separate `external-concept-bindings/v1` contract covers a different case.
Here, an author or reviewer relates one exact OpenRAE subject to a concept in
any versioned external scheme. A digest pins the subject. ATT&CK Enterprise
and NIST CSF fixtures show the same shape and offline resolver for each
scheme. ACT-611 adds to this proof. It binds W3C ActivityStreams Activity types
and FIPA communicative acts to exact `behavior_specifications.<name>`
declarations. It does not add an `autonomous_behavior_refs` field or a native
agent ontology.

This assertion surface gives a separate type to each of these items:

- The relationship, the motivation, and the effect.
- The perspective and the provenance.
- The evidence references and the confidence.
- The approximation or loss.
- The limits.
- The participant eligibility.
- The review status.

Its locator is inert. Its semantic admission uses only explicit local subjects
and pinned snapshots. These conditions never cause a live lookup or a fallback
to the latest version: a missing concept, an old concept, an ambiguous concept,
a replaced concept, or an unknown concept.

The binding stays descriptive, and people can review it. It is not a native
manifest `ConceptBinding`. It is not a proposition, an outcome, a realization
instruction, or a capability. It is not an evidence record, a participant
disclosure, or a delivery receipt. The normative model and resolution table
are in
[`specs/concept-authority/external-concept-bindings.md`](../../../specs/concept-authority/external-concept-bindings.md).
The source decisions and examples for autonomous behavior are in
[`specs/concept-authority/autonomous-behavior-vocabularies.md`](../../../specs/concept-authority/autonomous-behavior-vocabularies.md).

## OpenRAE extension discipline (GOV-919)

`GOV-919` implements the OpenRAE concept layer. It makes the native extension
metadata normative in the concept-family catalog.

Each `native` concept family declares these items:

- `extension_scope`: The concern of OpenRAE that the family covers.
- `relation_rules`: How the native family can relate to adopted families,
  adapted families, or other native families.
- `non_ambiguity_constraints`: How the family does not hide shared
  cyber-domain concepts.

This is deliberately stricter than loose labels for native families. A field
can name a cyber-domain asset, identity, observable, relationship, action,
event, tool, or artifact directly. Then it should bind to the adopted or
adapted family. Native families are for OpenRAE concerns that the shared
authority does not cover. These concerns are experiments, runtime, apparatus,
provenance, and governance.

## Shared semantic profiles (GOV-920)

`GOV-920` implements the composition layer. This layer is above concept
families, bindings, reference models, and vocabularies. It does not define any
of these authority surfaces again.

A shared semantic profile is a named interoperability declaration. It tells
which current assumptions must be true together across authoring, exchange,
processing, and execution.

For this repository, this means the following:

- Semantic profiles are not backend capability profiles. The
  `contracts/profiles/backend/*.json` files in the repository stay apparatus
  capability declarations. They are about the required runtime contract
  surfaces. A semantic profile can refer to them or compose them. It must not
  copy or replace them.
- Semantic profiles are not concept families, reference models, or controlled
  vocabularies. These stay separate authority surfaces. A profile only
  selects, constrains, or composes them.
- Semantic profiles must resolve to current normative files. They must not
  state concept definitions, enum members, schema parts, or behavior rules
  again.
- Semantic profile files that a machine can read can be added. If so, they go
  under `contracts/profiles/` with the other normative profile declarations of
  the repository. They must not be constants in the implementation or
  informal docs.
- The current `scenario-instantiation-request-v1.profile` field is only a
  selector now. Do not let it become a second hidden authority surface with
  local behavior that is not documented.
- Validation should use the current pattern of the repository again.
  Closed-world contract models check the external shape. Then semantic
  validation that the repository owns checks the rules across files. Do not
  add a separate exception hierarchy, schema DSL, or validator stack for
  profiles.
- The family of files that owns a required binding scope governs it. In the
  first slice, semantic profiles can declare required bindings only for two
  surfaces. These are the processor `v2` processing surfaces and the backend
  `v2` execution surfaces. `authoring` and `exchange` have no bindings until
  the repository defines governed vocabulary surfaces for those phases.

The first profile that a machine can read is
`contracts/profiles/semantic/reference-stack-v1.json`. It declares these
assumptions:

- Authoring assumptions for SDL authoring and instantiation.
- Exchange assumptions for shared apparatus manifests and typed runtime
  envelopes.
- Processing assumptions for the reference processor contract and its binding
  surfaces.
- Execution assumptions for the backend protocol contract and its binding
  surfaces.

## Shared reference models (GOV-921)

`GOV-921` implements the authority layer for structure that you can use again.
It is for objects that occur many times and that are important for
federation.

For this repository, this means the following:

- Shared reference models are not concept families. Families still tell what a
  declared thing means. Reference models tell which published structure
  definitions are the shapes for objects that occur many times. The
  repository owns these shapes.
- Shared reference models are not semantic profiles. Profiles can select or
  compose reference models. They do not replace them.
- Shared reference models must point to current published schema definitions
  of contracts and to governed instance collections. They must not state the
  object fields again.
- The first catalog goes with the concept-authority files under
  `contracts/concept-authority/`. The generated schema and the fixtures go
  under the matching concept-authority schema and fixture trees.

The first catalog that a machine can read is
`contracts/concept-authority/reference-models-v1.json`. It publishes the
current slice of SDL objects that occur many times. The slice covers assets,
identities, relationships, observables, actions-and-events, and
tools-and-artifacts.

## Controlled vocabularies and enumerations (GOV-922)

`GOV-922` implements the authority layer for portable terms. It is for fields
where a comparison across files needs stable shared values.

The
[issue #1206 architecture preflight](issue-1206-runtime-vocabulary-preflight.md)
governs the corrective runtime migration. The migration keeps exact private
identities and closed operational semantics. Under an open scope, a backend
choice that the scenario does not mention needs no product or profile
declaration. The note records integration guardrails. It does not record a
delivered migration.

For this repository, this means the following:

- A controlled vocabulary is not a concept family. Concept families govern what
  a field means. A controlled vocabulary governs which portable values can
  occur in that field.
- A controlled vocabulary is not a reference model. A reference model governs
  structure that you can use again. A controlled vocabulary governs which terms
  a field surface can have.
- Not each string field that occurs many times should become a portable
  controlled vocabulary. Only surfaces that need a stable comparison across
  files should become governed vocabularies.
- The authority surface should tell the difference between fully closed
  portable enumerations and vocabularies with governed extensions. Some terms
  are mature enough to close. Others need a controlled space for extensions.
  They should not be unconstrained local strings.
- Governed extensions must be explicit, and a machine must be able to check
  them. In the first slice, extension values use a namespaced `x-...:...`
  pattern. They do not use hidden, informal strings.
- The repository should keep portable identifiers that already have authority,
  unless there is a deliberate migration. GOV-922 is about the governance of
  portable terms. It is not about new names for appearance only, when the
  terms are already in published files.

The first catalog that a machine can read is
`contracts/concept-authority/controlled-vocabularies-v1.json`. It defines
these items:

- Closed portable enumerations for processor features, workflow features,
  workflow state-predicate features, realization support modes, and concept
  provenance categories.
- Vocabularies with governed extensions for the capability surfaces of
  apparatus manifests. These surfaces still need a controlled space for local
  extensions:
  `capabilities.provisioner.supported_node_types`,
  `capabilities.provisioner.supported_os_families`,
  `capabilities.provisioner.supported_content_types`,
  `capabilities.provisioner.supported_service_materialization_profiles`,
  `capabilities.provisioner.supported_account_features`,
  `capabilities.orchestrator.supported_sections`, and
  `capabilities.evaluator.supported_sections`

Validation uses that catalog as normative for two purposes. These are the
validation of contract models and the runtime capability declarations.

## Relationship to other requirements

`GOV-917` is the concept-authority decision surface.

The related requirements divide the rest of the problem:

- `GOV-918`
  Cross-artifact concept binding (implemented)
- `GOV-919`
  OpenRAE extension discipline over the shared authority (implemented)
- `GOV-920`
  shared semantic profiles (implemented)
- `GOV-921`
  shared reference models (implemented)
- `GOV-922`
  controlled vocabularies and enumerations (implemented)

The purpose is to not solve all of these in one implementation pass, where
the solutions would be hidden and not consistent.

## Non-goals for the first pass

The first pass should not try to do these things:

- Replace the SDL with ontology syntax.
- Give each contract the same structure as the ontology.
- Define one large model for each asset, identity, observable, action, event,
  relationship, and artifact in the ecosystem.
- Model all OpenRAE concepts at the same time.
- Make each group of fields that occurs again into a portable reference model.
  Do this only with evidence that families of files use it again.
- Solve all semantics for participants, provenance, evidence, time, and
  apparatus in one step.
- Make each local implementation detail into a standard portable vocabulary
  term.

A proposed change that does one of these things probably tries to solve too
much at the same time.
