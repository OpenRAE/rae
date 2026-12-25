# Typed domain profiles

Typed domain profiles let standard and private domain structure move through
OpenRAE contracts. They do this with no side effects:

- A domain does not become a core catalog.
- A backend choice does not become an authoring obligation.
- Profile data does not become executable.

The reference contract and the offline admission engine are in
`implementations/go/internal/contract/domainprofile`.

This is a neutral contract seam. It does not add an SDL field. It does not
migrate the legacy vocabulary of identity-domain profiles. It does not register
plugins, find files, get schemas, or call backends. It does not authorize
capture or retention.

## Contract roles

The implementation keeps four roles separate:

| Role | Meaning |
| --- | --- |
| Definition | An authority-qualified namespace and profile id at one exact revision and RFC 8785 digest, with a pinned schema, semantic-contract coordinate, and allowed host contexts. |
| Binding | Profile data attached to an explicit owning contract address, concept family, lifecycle phase, context, and use. Nested bindings use the same contract and are never silently dropped. |
| Resolution context | Immutable caller-supplied namespace admissions, locally admitted definitions with separate trust provenance, operation support, and resource limits. |
| Support declaration | Exact support for a profile coordinate and semantic-contract coordinate, split by structural validation, semantic validation, refinement, comparison, interpretation, execution, and typed reporting. |

Standard and private profiles use the same models. A private definition is
complete even when a public catalog does not have it. Namespace ownership comes
from `DomainProfileNamespaceAdmissionModel`. It does not come from a name that
the profile data gives for itself.

`seal_domain_profile_definition()` calculates the definition digest from its
semantic projection. The calculation does not refer to itself.
`DomainProfileSchemaModel` binds the embedded schema to its schema ID,
revision, and digest.

This is a separate step. Equal digests prove that the
content is the same. They do not prove trust or semantic equivalence. They do
not prove support, execution, or observation.

## Offline resolution and admission

`resolve_domain_profile_definition()` searches only the supplied
`DomainProfileResolutionContextModel`. It reports these problems:

- Namespace authorities that are not admitted or that collide.
- Missing definitions.
- Incompatible revisions.
- Digests that do not match.
- Collisions where the coordinate is the same but the digest is different.

It never searches the filesystem. It never uses environment variables, package
entry points, or the network. It never falls back to a different revision.

`admit_domain_profile_bindings()` resolves and negotiates the complete binding
tree. It does this before a caller changes anything. Constraint bindings need
support for structural and semantic validation. Typed reports need support for
structural validation and typed reports.

Callers can require more operations
through `DomainProfileAdmissionPolicyModel`. A support row has data only. It
cannot name a Python object, import path, command, callback, or package
installer. Semantic handlers and interpreters stay caller code that is
installed before the run. After admission, the exact semantic-contract
coordinate selects them.

Each binding admission keeps its exact resolution outcome. Thus callers can tell these problems apart. The problems are a definition that is not available, an incompatible revision, and a digest that does not match. They also include a namespace refusal and a coordinate collision. They can do this even when admission maps all of them
to the common `resolution-refused` safety outcome.

Structural validation is deliberately narrow and inert:

- JSON input has a byte limit. It rejects duplicate members and values that
  are not finite.
- Definitions use the pinned `jsonschema==4.26.0` Draft 2020-12 validator.
- The required schema vocabularies and the keywords in use must have explicit
  support.
- Only local JSON Pointer references with limits and no cycles are admitted.
  Remote references are refused before the validator runs.
- Keywords with regex, and unknown or custom keywords, are not in the first
  safe subset. Thus profile data cannot start custom format or keyword code.
- The host owns the limits for depth, nodes, scalar bytes, references,
  evaluation, bindings, definitions, and diagnostics.
- Diagnostics have stable codes and generic messages. They do not have private
  values, schemas, locators, or native exceptions.

## Unknown profiles and provenance

A missing definition can be kept only when all of these conditions are true:

1. The binding use is `opaque-exchange`.
2. The host explicitly turns on `allow_opaque_exchange`.
3. No validation, comparison, execution, reporting, or other semantic
   operation is required.
4. The value stays in the configured limits.

The result is the `opaque-preserved` outcome. This outcome is not structurally
valid. It is not semantically supported, comparable, executable, or observed.
Namespace collisions, incompatible revisions, and digest conflicts never become
opaque success.

The source and trust provenance of a definition is separate from the binding
provenance. Bindings have three bases: `author-supplied`, `backend-selected`,
and `observed`. Only an observed binding can carry observation evidence. An
observed binding must carry it. Thus a typed report that the backend selected
describes the choice of the backend. It does not show that an independent
scanner observed it.

## Backend-owned choices

A backend can make internal choices that the scenario does not mention. An
example is a private repository or a generator. Such a choice makes no profile
binding, registry entry, report, or provenance requirement. An author can
explicitly constrain that detail.

A caller can ask for it in a typed report.
In these cases, the detail uses the shared contract for coordinates, schemas,
context, provenance, and support. Then, if required meaning is missing, the
operation fails honestly. It fails before the backend or the store changes.

The current `capabilities.provisioner.supported_domain_profiles` field stays
the compatibility surface for authored identity-domain topology. It is not the
authority for this contract. OpenRAE does not automatically project it into
these support declarations for each operation.

Issue #1203 owns the recursive public authoring syntax. Issue #1204 owns the
carriage through compiler, planner, and runtime. It also owns the integration
with the mutation boundary. Later migrations for specific profiles can use this
seam again. They do not change its exact identity rules or offline resolution
rules. The [typed selection contract](../../../specs/sdl/profile-selections.md)
applies this seam to these areas: artifact generation, materialization of
services and accounts, identity and access descriptions, and participant
resource measures.
