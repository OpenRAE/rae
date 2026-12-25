# Shared semantic integrity

This note is the implementation-facing architecture preflight for `SEM-200`.
The guardrails below are guidance, not an implementation plan.

[ADR-016](../../decisions/adrs/adr-016-semantic-layer-scope-and-coverage-model.md)
fixes the *model* for `SEM-200` — the seven canonical lifecycle phases, the
construct-family concept, the status vocabulary, and `SEM-200`'s definition of
done.
ADR-016 is immutable once accepted.
The *live* coverage table is the
[`## Coverage model`](#coverage-model) section at the end of this note, which
ADR-016 governs.
Every `SEM-2xx` implementation PR moves its construct family's row toward `active` there.
The structural gate `researchcheck -tool semantic-coverage`
validates that table on every policy run.

Per-change FM classifications for semantic and runtime-surface ADRs are
recorded in the sibling
[`fm-classification-ledger.yaml`](fm-classification-ledger.yaml) file. The
assurance-policy gate validates that ledger against
`specs/formal/assurance-policy.yaml`, including the ADR-023 through ADR-058
runtime-surface backfill.

`SEM-200` is broader than concept authority alone. It covers whether scenario
constructs keep the same meaning across authoring, validation, instantiation,
compilation, planning, execution, live observation, and post-run experiment
interpretation. The implementation should extend the existing semantic
authority stack rather than introduce another one.

## Lifecycle boundary

The current canonical lifecycle is:

1. authored SDL YAML is parsed into closed SDL models
2. `SemanticValidator` enforces static SDL semantics and collects all authoring
   errors
3. `instantiate_scenario()` applies parameters/defaults, rejects unresolved
   placeholders, rebuilds the closed `InstantiatedScenario` with portable
   derivation evidence, and reruns semantic validation.
   Direct/deserialized artifacts pass `admit_instantiated_scenario()` before compilation.
4. `compile_runtime_model()` emits canonical runtime addresses, typed runtime
   resources, and compiled result/execution contracts
5. `plan()` validates backend capability semantics and derives typed
   provisioning, orchestration, and evaluation plans
6. `RuntimeManager` and `RuntimeControlPlane` accept only plan/result/snapshot
   data that passes the published contract and compiled semantic gates
7. live observation and interpretation consume runtime snapshot, result,
   history, participant-episode, evidence, provenance, and profile surfaces
   rather than backend-native objects

Each phase may add structure, but it must not reinterpret an upstream
construct by local convention.

## Canonical incumbents

Use these existing surfaces before adding anything new:

- SDL shape and local parsing: `implementations/go/internal/sdl/authoring`, `sdl-yaml/v1` source-profile
  enforcement, explicit migration, variable-key rejection, and `SDLParseError`
- static SDL validation: `SemanticValidator` and `SDLValidationError`
- instantiation/admission: `instantiate_scenario()`,
  `admit_instantiated_scenario()`, `SDLInstantiationError`, and the published
  instantiated artifact/snapshot schemas
- shared SDL semantics: `implementations/go/processor` and
  `implementations/go/internal/contract/runtimestate`
- runtime graph semantics: `implementations/go/processor/planning`
- runtime diagnostics: `diagnostic.Diagnostic`
- contract boundaries: `implementations/go/contract/admission`,
  `contractgen.Generate`, generated `contracts/schemas/`, and fixture validation
- concept authority: `contracts/concept-authority/`,
  `specs/concept-authority/`, `implementations/go/contract/concept`,
  `manifest_authority`, `controlled_vocabularies`, `reference_models`, and
  `semantic_profiles`
- backend and processor declarations: shared `v2` apparatus manifests with
  required `concept_bindings`, controlled vocabulary checks, supported contract
  authority checks, and realization-support disclosures
- live control plane: `control_plane_security`, `control_plane_api`,
  `RuntimeControlPlane`, and `ControlPlaneStore`
- formal-methods policy: ADR-007, the coding standards, and the existing
  `specs/formal/<domain>/` artifacts

## Cross-cutting gates

A SEM-200 implementation must pass every gate it touches:

- SDL parser gate: user-defined symbol keys stay concrete; `${var}` may only
  substitute values, not create or rename semantic identities.
- SDL model gate: Pydantic models remain closed where the repo already uses
  `extra="forbid"`; new construct shape belongs in owning SDL models, not
  untyped `dict` side channels.
- semantic validation gate: fail closed on missing, ambiguous, cyclic, or
  out-of-scope references; collect errors through the existing validation
  exception instead of adding a new hierarchy.
- instantiation gate: concrete scenarios must rerun semantic validation after
  parameter/default substitution; direct artifacts must have the closed phase
  shape, portable provenance, and the same semantic admission.
- contract gate: external payloads use `ContractModel`, published schema
  generation, fixtures, and `policycheck -tool json-artifacts`; do not edit
  `contracts/schemas/` directly.
- manifest/profile gate: supported contract versions, SDL versions, concept
  families, binding scopes, controlled vocabulary terms, and semantic profile
  phases must resolve through the existing authority helpers.
- compiler/planner gate: canonical addresses, objective-window semantics,
  workflow state contracts, and planner dependency semantics must come from the
  shared helpers, not copied local algorithms.
- backend boundary gate: backend exceptions and invalid payloads become
  structured `Diagnostic` values; live results are validated against compiled
  contracts before they enter snapshots.
- HTTP/control-plane gate: request bodies are size-limited, authenticated,
  authorized by role, audited, idempotency-fingerprinted, and returned through
  published response models; internal errors stay redacted.
- persistence gate: snapshots, operation records, and audit events are
  plain-data envelopes. Do not store bearer tokens, secrets, raw credentials,
  or backend-private objects in metadata, details, diagnostics, or evidence
  references.
- host/OS exposure gate: secrets and bearer tokens must not be passed in
  command-line arguments, tracebacks, logs, audit `details`, semantic profile
  artifacts, or scenario text. Runtime adapters should receive them through
  headers or process-local configuration that is not echoed into diagnostics.

## Extension point

The primary extension point is the governed semantic surface, not a new
parallel model:

- add a pure shared helper when the same rule must be consumed by validation,
  compilation, planning, runtime validation, or tests
- add concept families only when meaning must be shared across artifacts
- add reference models only for recurrent shared structure
- add controlled vocabularies only when portable value comparison matters
- add semantic profile declarations when existing concept, contract, binding,
  and behavior assumptions must be composed for an interoperable stack
- add new profile phases or governed binding scopes only at the profile/schema
  authority layer, not as hard-coded one-off checks in a caller

Live observation and experiment interpretation should extend from runtime
snapshot/result/history, participant-episode, evidence, provenance, and
semantic-profile contracts. They should not overload evaluator `detail`,
backend manifest strings, or profile selectors as hidden authority surfaces.

## Guardrails

- Keep concept authority, reference structure, controlled vocabulary values,
  semantic profiles, SDL syntax, runtime contracts, and backend capability
  profiles separate.
- Treat `scenario-instantiation-request-v1.profile` as a selector until a
  governed semantic profile contract gives it stronger meaning.
- Preserve canonical identity semantics through composition/import expansion;
  downstream phases should see resolved identities, not source-file layout.
- Keep authoring, processing, execution, live observation, and interpretation
  meanings aligned through tests that compare the same construct across stages.
- Use the smallest adequate formal-methods artifact for the changed surface.
  FM2/FM3 changes need explicit invariants and typed IR/contract coverage.

## Anti-patterns

Avoid:

- a second semantic registry beside concept authority and semantic profiles
- direct edits to generated schemas under `contracts/schemas/`
- duplicating SDL validation logic inside compiler, planner, conformance, or
  backend adapters
- raw string parsing where an existing structured model or helper exists
- treating backend-native payloads as the portable observation contract
- treating semantic profiles as backend capability profiles
- treating controlled vocabularies as concept definitions
- treating UCO or another ontology as the authoring syntax
- adding SEM-200-specific exception, logging, audit, persistence, or schema
  stacks
- writing raw secrets, tokens, credentials, or full backend tracebacks into
  diagnostics, audit records, snapshots, or JSON fixtures
- solving the requirement by creating one universal scenario super-model

## Non-goals

The preflight guardrails above do not implement the missing `SEM-200` coverage,
add new schemas, add new construct-specific tests, or transition the requirement
status. They only fix the architectural guardrails for the implementation that
follows. The Coverage model below is the inventory and tracker; closing each
`planned`/`partial` row is its own `/implement <child-UID>` run.

<!-- This heading is a fixed input to the semantic coverage check. -->
<!-- vale RAES.HeadingCase = NO -->
## Coverage Model
<!-- vale RAES.HeadingCase = YES -->

This is the live, ADR-016-governed coverage table for `SEM-200`. It is mutable
— each `SEM-2xx` implementation PR updates the affected row — and validated by
the structural gate `researchcheck -tool semantic-coverage`.

Lifecycle phases (canonical, fixed, per ADR-016): `authoring`, `validation`,
`instantiation`, `compilation`, `planning`, `execution`, `observation`.

Status is one of:

- `active` — the owning requirement is `ACTIVE` in Ground Control; the
  construct's semantics are realized in a shared helper/spec; named tests cover
  it. The structural gate enforces that the row names at least one lifecycle
  phase and at least one *existing* non-test repository artifact.
  The row must also name at least one *existing* Go test below `implementations/`.

  The gate checks integration.
  When a row names realizing Go packages, at least one named test must be in or **import** one of them.
  An import of a parent package does not count.
  Every test function in the row's named test files must be able to report a failure, directly or through a package helper.
  Zero-assertion stub tests are invalid.

  Ground Control and requirement review verify whether the owning requirement is `ACTIVE`.
  They also verify whether tests exercise each claimed module.
  The gate does not check those facts.
  `researchcheck -tool semantic-coverage -report` surfaces per-row package-coverage
  counts so thin rows are visible.
- `partial` — some realization exists (a spec, a helper) but the owning
  requirement is still `DRAFT` or the coverage is incomplete. The gate enforces
  at least one phase and at least one existing non-test repository artifact.
- `planned` — no realization yet; owned by a `DRAFT` requirement.
  Phases and artifacts are left as `—`; the gate enforces that they stay empty.
  For a `planned` row, the construct family's lifecycle scope, artifact
  expectations, and wave are defined by the owning requirement's record in Ground
  Control (its statement and `wave` field).
  This table tracks realization status, not the requirement database, and deliberately carries no wave column.

The [`OpenRAE/runtime`](https://github.com/OpenRAE/runtime) repository holds the live execution and control-plane implementation.
The rows for those families name the contracts in this repository.

A construct family appears here only if its cross-stage *meaning* can drift.
A `SEM-2xx` child of `SEM-200` must account for it.
For a foundational or peer concern, an owning peer requirement that is already `ACTIVE` can account for it.
This exception includes the concept-authority meta-layer and the runtime/contract layers.

Pure SDL
data-modeling constructs (topology, features, content, exercise timeline, …) get
their cross-stage integrity from fail-closed validation (`SEM-201`), canonical
identities (`SEM-205`), and the compiled representation (`RUN-302`).
These constructs have no row of their own.
A row requires an identified construct-specific semantic gap and a `SEM-*` requirement opened for it.
Higher-level capabilities that *consume*
the semantic layer (cross-run comparability, semantic diff, federation/standards
profiles, …) are downstream of `SEM-200`.
They are not construct families of it.
Their own requirements track them.

| Construct family | Owning requirement(s) | Phases covered | Realizing artifacts | Status |
| --- | --- | --- | --- | --- |
| Fail-closed semantic validation (cross-cutting gate) | SEM-201 | validation, instantiation | `implementations/go/internal/sdl/authoring/instantiate.go`, `implementations/go/internal/sdl/authoring/semantic_corpus_test.go` | active |
| Stable identifiers, parameterized values, and qualified references | DSL-101, DSL-102, SEM-205 | authoring, validation, instantiation, compilation, planning, execution, observation | `docs/decisions/adrs/adr-076-portable-sdl-identifiers-and-canonical-addresses.md`, `specs/sdl/document-model.md`, `specs/sdl/references.md`, `implementations/go/internal/sdl/authoring/instantiate_test.go` | active |
| Deterministic module composition and canonical-identity stability across expansion | DSL-103, SEM-205 | authoring, validation, compilation | `specs/formal/composition-readiness.md`, `implementations/go/internal/sdl/authoring/imports.go`, `implementations/go/internal/sdl/authoring/combine.go`, `implementations/go/internal/sdl/authoring/rewrite.go`, `implementations/go/sdl/module/verify.go`, `implementations/go/internal/sdl/authoring/imports_test.go`, `implementations/go/internal/sdl/authoring/semantic_imports_test.go`, `implementations/go/sdl/module/verify_test.go` | active |
| Instantiation, closed portable phase contracts, and revalidation of concrete scenarios | RUN-301 | instantiation, validation | `docs/decisions/adrs/adr-078-closed-sdl-phase-contracts-and-portable-derivation-evidence.md`, `specs/formal/sdl-phases/README.md`, `contracts/schemas/sdl/instantiated-scenario-v1.json`, `contracts/schemas/sdl/instantiated-scenario-snapshot-v1.json`, `implementations/go/contract/admission/source_provenance.go`, `implementations/go/internal/sdl/authoring/headers.go`, `implementations/go/internal/sdl/authoring/instantiate.go`, `implementations/go/contract/admission/source_provenance_test.go`, `implementations/go/internal/sdl/authoring/review_operations_test.go`, `implementations/go/internal/sdl/authoring/semantic_corpus_test.go` | active |
| Objective windows, referenced scopes, reachability, and refresh | SEM-202 | validation, compilation, planning | `specs/formal/objectives/README.md`, `specs/formal/objectives/window-consistency.md`, `implementations/go/internal/sdl/authoring/semantic_objective_window.go`, `implementations/go/processor/objectives.go`, `implementations/go/internal/sdl/authoring/semantic_corpus_test.go` | active |
| Declarative objective actor binding, target resolution, success interpretation, and dependency ordering | DSL-112, SEM-207 | authoring, validation, instantiation, compilation, planning | `implementations/go/internal/sdl/authoring/semantic_objectives.go`, `implementations/go/internal/sdl/authoring/semantic_objective_window.go`, `specs/formal/objectives/README.md`, `specs/formal/objectives/declarative-objective-semantics.md`, `implementations/go/internal/sdl/authoring/semantic_corpus_test.go` | active |
| Workflow control semantics (branching, joins, calling, retry, completion, history) | DSL-113, SEM-203 | authoring, validation, compilation, planning, execution, observation | `specs/formal/workflows/README.md`, `specs/formal/workflows/state-machine.md`, `implementations/go/internal/sdl/authoring/semantic_workflows.go`, `implementations/go/processor/workflows.go`, `implementations/go/internal/contract/runtimestate/workflow_contract.go`, `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`, `implementations/go/processor/workflows_test.go`, `implementations/go/internal/contract/runtimestate/workflow_contract_test.go` | active |
| Workflow compensation semantics (registration, triggering, ordering, observation) | SEM-204 | validation, compilation, execution, observation | `implementations/go/internal/contract/runtimestate/workflow_contract.go`, `specs/formal/workflows/compensation.md`, `implementations/go/internal/sdl/authoring/semantic_corpus_test.go`, `implementations/go/backend/stub/evaluation_test.go` | partial |
| Backend-neutral proposition truth and assertion-composed objective success (probe conditions remain separate implementation bindings; SDL scoring pipeline removed per ADR-073) | DSL-110, SEM-206 | authoring, validation, compilation, planning, execution, observation | `implementations/go/contract/admission/sdl_propositions.go`, `implementations/go/internal/sdl/authoring/semantic_objectives.go`, `implementations/go/internal/sdl/authoring/semantic_objective_window.go`, `specs/formal/objectives/proposition-and-assertion-semantics.md`, `implementations/go/contract/admission/sdl_models_test.go` | active |
| Runtime compiled representation and canonical addresses | RUN-302 | compilation | `implementations/go/processor/compile.go`, `implementations/go/processor/compiled.go`, `implementations/go/processor/compile_test.go` | active |
| Planner dependency, ordering, refresh, and applicability semantics | RUN-303 | planning | `implementations/go/processor/planning/ordering.go`, `specs/formal/planner/README.md`, `specs/formal/planner/dependency-ordering.md`, `implementations/go/processor/planning/planning_test.go`, `implementations/go/processor/planning/capability_refusals_test.go` | active |
| Live execution state and lifecycle (snapshots, results, history) | RUN-304, API-402 | execution, observation | `implementations/go/contract/admission/snapshot_models.go`, `implementations/go/internal/contract/runtimestate/workflow_result.go`, `implementations/go/internal/contract/runtimestate/vectors_test.go`, `implementations/go/contract/admission/prepared_snapshot_test.go` | active |
| Runtime result and evaluator-result contracts | ASR-503, API-402 | execution, observation | `specs/formal/runtime-contracts/README.md`, `specs/formal/runtime-contracts/workflow-results.md`, `specs/formal/runtime-contracts/evaluator-results.md`, `implementations/go/contract/admission/whole_file_evidence_test.go`, `implementations/go/contract/admission/evidence_binding_boundaries_test.go`, `implementations/go/processor/participant_history_replay_test.go`, `implementations/go/internal/contract/runtimestate/vectors_test.go` | active |
| Control-plane semantics (auth, durable state, idempotency, audit) | API-403, API-404 | execution, observation | `specs/formal/runtime-control-plane/README.md`, `docs/decisions/issue-1092-local-control-plane-durability-preflight.md`, `docs/decisions/issue-1183-store-ownership-lease-preflight.md`, `implementations/go/contract/runtime/recovery.go`, `implementations/go/contract/admission/control_transaction.go`, `implementations/go/contract/admission/control_transaction_test.go` | active |
| Backend and processor identity, capability, and compatibility manifests | API-401, API-412 | planning, execution | `implementations/go/processor/manifest.go`, `implementations/go/contract/admission/manifest_capability_joins.go`, `implementations/go/contract/admission/capability_authority.go`, `implementations/go/contract/admission/capability_models_test.go`, `implementations/go/backend/stub/manifest_test.go`, `implementations/go/contract/concept/concept_test.go` | active |
| Concept authority, controlled vocabularies, reference models, and semantic profiles (meta-layer) | GOV-920 | authoring, validation, compilation, planning, execution | `specs/concept-authority/concept-authority.md`, `specs/concept-authority/semantic-profiles.md`, `docs/explain/reference/shared-concept-model.md`, `implementations/go/contract/concept/concept.go`, `implementations/go/contract/concept/vocabulary.go`, `implementations/go/contract/admission/semantic_profile.go`, `implementations/go/contract/concept/concept_test.go`, `implementations/tooling/go/governance/concept_authority_test.go` | active |
| Participant episode lifecycle boundaries and authored episode structure (initialization, reset, completion, timeout, truncation, interruption) | RUN-311, SEM-222, DSL-120, ACT-623 | authoring, validation, execution, observation | `docs/decisions/adrs/adr-013-participant-episode-lifecycle-boundaries.md`, `docs/decisions/adrs/adr-054-participant-runtime-observable-lifecycle.md`, `specs/formal/participant-episode-model/README.md`, `docs/decisions/issue-122-sem-222-episode-budget-model-preflight.md`, `implementations/go/internal/contract/runtimestate/closure.go`, `implementations/go/processor/participant_history_replay_test.go`, `implementations/go/internal/contract/runtimestate/vectors_test.go` | partial |
| Declarative participant framing (identity, role, starting conditions, authority anchors, operating scope) | ACT-601 | authoring, validation | `implementations/go/internal/sdl/authoring/references.go`, `docs/decisions/adrs/adr-020-declarative-participant-framing-boundaries.md`, `implementations/go/internal/sdl/authoring/semantic_corpus_test.go` | active |
| Participant behavior semantics (actions, observations, state transitions) | ACT-602, SEM-208 | authoring, validation, compilation, planning, execution, observation | `specs/formal/participant-semantics/README.md`, `docs/decisions/adrs/adr-022-participant-behavior-and-interaction-semantics.md`, `implementations/go/internal/sdl/authoring/instantiate_test.go` | partial |
| Multi-participant interaction and participant-local histories | SEM-209 | authoring, validation, compilation, planning, execution, observation | `specs/formal/participant-semantics/README.md`, `docs/decisions/adrs/adr-022-participant-behavior-and-interaction-semantics.md`, `implementations/go/processor/participant_history_resources.go`, `implementations/go/internal/sdl/authoring/instantiate_test.go`, `implementations/go/conformance/fixtures_test.go`, `implementations/go/conformance/contract_test.go` | partial |
| Visibility and information-boundary semantics | SEM-210 | authoring, validation, compilation, planning, execution, observation | `specs/formal/participant-semantics/README.md`, `docs/decisions/adrs/adr-022-participant-behavior-and-interaction-semantics.md`, `implementations/go/internal/sdl/authoring/instantiate_test.go` | active |
| Participant information-flow policy, finite predicate-opacity runtime enforcement, and observed runtime-mediated opacity probes | SEM-230, SEM-231, RUN-319, API-407, ASR-535 | validation, execution, observation | `specs/formal/participant-semantics/information-flow-control.md`, `specs/formal/participant-semantics/participant-predicate-opacity.md`, `docs/decisions/adrs/adr-085-participant-information-flow-and-control.md`, `docs/decisions/adrs/adr-099-participant-relative-predicate-opacity.md`, `contracts/profiles/behavioral-relation/participant-opacity-runtime-reference-v1.json`, `contracts/schemas/participant-runtime/participant-crossing-occurrence-v1.json`, `implementations/go/contract/admission/crossing_opacity.go`, `implementations/go/contract/admission/fragment_ports.go`, `implementations/go/contract/admission/crossing_opacity_boundary_test.go` | partial |
| Participant preconditions, effects, failure, causality, and attribution semantics | SEM-211, SEM-212 | authoring, validation, compilation, planning, execution, observation | `specs/formal/participant-semantics/README.md`, `docs/decisions/adrs/adr-022-participant-behavior-and-interaction-semantics.md`, `implementations/go/cmd/researchobserve/formal_participants.go`, `implementations/go/processor/participant_history_types.go`, `implementations/go/processor/participant_history_resources.go`, `implementations/go/processor/participant_decision_surface_test.go`, `implementations/go/processor/participant_decision_exposure_test.go`, `implementations/go/conformance/fixtures_test.go`, `implementations/go/conformance/contract_test.go` | partial |
| Participant temporal semantics | SEM-213 | authoring, validation, compilation, planning, execution, observation | `specs/formal/participant-semantics/README.md`, `docs/decisions/adrs/adr-022-participant-behavior-and-interaction-semantics.md`, `implementations/go/contract/admission/temporal.go`, `implementations/go/processor/participant_temporal.go`, `implementations/go/contract/admission/temporal_test.go`, `implementations/go/processor/participant_temporal_test.go` | partial |
| Participant tool/affordance, decision-surface, exact-cut exposure, delivery, and visibility-boundary semantics | SEM-219, SEM-220, SEM-226 | authoring, validation, compilation, planning, execution, observation | `specs/formal/participant-semantics/README.md`, `specs/formal/participant-semantics/information-flow-control.md`, `docs/decisions/adrs/adr-083-participant-tool-decision-surface-and-exposure-semantics.md`, `docs/decisions/adrs/adr-095-participant-decision-epoch-state-cut-and-delivery-semantics.md`, `docs/decisions/issue-119-sem-219-220-226-participant-decision-surface-preflight.md`, `docs/decisions/issue-294-sem-219-participant-tool-affordance-preflight.md`, `contracts/schemas/control-plane/participant-decision-surface-v1.json`, `contracts/schemas/control-plane/participant-decision-surface-v2.json`, `implementations/go/contract/admission/sdl_propositions.go`, `implementations/go/contract/admission/sdl_models.go`, `implementations/go/contract/admission/decision.go`, `implementations/go/contract/admission/decision_v2.go`, `implementations/go/processor/participant_tools.go`, `implementations/go/processor/participant_behaviors.go`, `implementations/go/processor/participant_decision_surface.go`, `implementations/go/processor/participant_decision_anchor.go`, `implementations/go/processor/participant_decision_exposure.go`, `implementations/go/internal/sdl/authoring/instantiate_test.go`, `implementations/go/processor/participant_decision_surface_test.go`, `implementations/go/contract/admission/control_context_test.go`, `implementations/go/processor/participant_decision_anchor_test.go`, `implementations/go/contract/admission/decision_test.go` | partial |
| Participant reference trajectories and demonstrations | SEM-221 | — | — | planned |
| Participant budget, quota, consumption, and exhaustion semantics; authored interaction budgets | SEM-223, DSL-121, ACT-624 | authoring, validation, planning, execution, observation | `specs/formal/participant-episode-model/README.md`, `docs/decisions/adrs/adr-097-scoped-participant-resource-budgets-and-shared-service-fairness.md`, `specs/formal/participant-semantics/autonomous-execution.md`, `docs/decisions/issue-306-sem-223-participant-resource-budget-preflight.md` | partial |
| Participant outcome interpretation | SEM-215 | authoring, validation, compilation, planning, execution, observation | `specs/formal/participant-semantics/README.md`, `docs/decisions/adrs/adr-022-participant-behavior-and-interaction-semantics.md`, `implementations/go/contract/admission/outcome_interpretation_model.go`, `implementations/go/contract/runtime/participant_outcome.go`, `implementations/go/contract/runtime/participant_outcome_test.go` | active |
| Derived operational context views (portable meaning and comparability) | SEM-214 | execution, observation | `specs/formal/participant-semantics/README.md`, `specs/formal/runtime-contracts/participant-backend-contracts.md`, `contracts/schemas/control-plane/participant-context-view-v1.json`, `implementations/go/contract/admission/capability_models_test.go`, `implementations/go/backend/stub/manifest_test.go`, `implementations/go/processor/participant_decision_surface_test.go` | partial |
| Boundary semantics for runtime-observable state, captured evidence, derived evaluations, analysis outputs, and audience-specific views | SEM-216 | execution, observation | `specs/formal/participant-semantics/README.md`, `docs/decisions/issue-248-sem-216-boundary-semantics-preflight.md`, `contracts/schemas/control-plane/participant-context-view-v1.json`, `contracts/schemas/experiment-core/experiment-evidence-record-v1.json`, `implementations/go/contract/admission/participant_local_test.go`, `implementations/go/contract/admission/capability_models_test.go`, `implementations/go/backend/stub/manifest_test.go`, `implementations/go/contract/admission/whole_file_evidence_test.go`, `implementations/go/contract/admission/evidence_binding_boundaries_test.go` | active |
| Evidence, evaluation, view-boundary, and observability-plane semantics | SEM-224, SEM-225, DSL-123, DSL-124 | authoring, validation, execution, observation | `docs/decisions/adrs/adr-066-observability-evidence-plane-separation.md`, `specs/formal/observability-evidence-plane.md`, `specs/sdl/observability-and-evidence.md`, `implementations/go/contract/admission/evidence_relation.go`, `implementations/go/processor/evidence.go`, `implementations/go/contract/admission/evidence_relation_test.go`, `implementations/go/processor/evidence_test.go` | partial |
| External knowledge bindings semantics | SEM-217 | validation, execution | `specs/formal/participant-semantics/README.md`, `docs/explain/reference/shared-concept-model.md`, `implementations/go/contract/admission/external.go`, `implementations/go/contract/admission/external_test.go` | active |
| Explicitness and realization semantics (binding declarations vs processor/backend realization) | SEM-218 | authoring, validation, instantiation, compilation, planning, execution, observation | `specs/formal/realization/explicitness-and-realization.md`, `specs/formal/realization/README.md`, `docs/explain/reference/explicitness-realization-semantics.md`, `implementations/go/internal/sdl/authoring/semantic_explicitness.go`, `implementations/go/sdl/metadata.go`, `implementations/go/contract/admission/source_provenance.go`, `implementations/go/internal/sdl/authoring/headers.go`, `implementations/go/internal/sdl/authoring/instantiate.go`, `implementations/go/processor/manifest.go`, `implementations/go/contract/admission/fragment_ports.go`, `implementations/go/internal/contract/runtimestate/shared.go`, `implementations/go/contract/admission/participant_runtime_capabilities.go`, `implementations/go/contract/admission/backend_manifest_projection.go`, `implementations/go/processor/realization/envelope_diagnostics.go`, `implementations/go/processor/realization/evaluation.go`, `implementations/go/processor/manifest_test.go`, `implementations/go/processor/realization/os_evidence_binding_test.go`, `implementations/go/backend/stub/observations_test.go`, `implementations/go/contract/admission/realization_observation_test.go`, `implementations/go/processor/planning/capability_refusals_test.go`, `implementations/go/contract/admission/capability_models_test.go`, `implementations/go/backend/stub/manifest_test.go`, `implementations/go/contract/concept/concept_test.go`, `implementations/go/contract/admission/whole_file_evidence_test.go`, `implementations/go/contract/admission/evidence_binding_boundaries_test.go` | active |
| Clock, time-domain, advancement/pacing/synchronization, and temporal ordering/causality semantics | SEM-227, SEM-228, SEM-229, API-421, ASR-528, EXP-734 | authoring, validation, compilation, planning, execution, observation | `specs/formal/time-model/README.md`, `docs/decisions/adrs/adr-090-shared-time-domain-clock-and-progression-authority.md`, `docs/decisions/adrs/adr-091-portable-time-capability-control-and-provenance-contracts.md`, `implementations/go/backend/stub/time_manifest.go`, `implementations/go/contract/admission/capability_authority.go`, `implementations/go/processor/participant_support_autonomous.go`, `implementations/go/conformance/time.go`, `implementations/go/conformance/coverage_conformance_time_test.go` | active |
| Deterministic benign participant execution under shared time | DSL-437 | authoring, validation, compilation, planning, execution, observation | `specs/formal/participant-semantics/autonomous-execution.md`, `docs/decisions/adrs/adr-092-autonomous-benign-participants-under-shared-time.md`, `contracts/schemas/participant-runtime/participant-execution-binding-v1.json`, `contracts/schemas/participant-runtime/participant-execution-control-v1.json`, `contracts/schemas/participant-runtime/participant-execution-service-state-v1.json`, `implementations/go/contract/admission/sdl_execution.go`, `implementations/go/processor/participant_support_autonomous.go`, `implementations/go/backend/stub/participant_action.go`, `implementations/go/backend/stub/participant.go`, `implementations/go/internal/contract/runtimestate/autonomous.go`, `implementations/go/contract/admission/temporal_assessment_test.go`, `implementations/go/processor/participant_history_replay_test.go` | partial |
| Modular participant-control profiles, extensible dynamic IFC and governed effect composition (published semantics; executable realization separate) | SEM-235 | validation, execution, observation | `specs/formal/participant-semantics/modular-participant-control.md`, `implementations/go/contract/admission/control_composition.go`, `implementations/go/contract/admission/control_effects.go`, `implementations/go/contract/admission/control_resolution_test.go`, `implementations/go/contract/admission/control_fold_test.go` | partial |
