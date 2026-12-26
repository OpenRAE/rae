---
id: DSL-117
title: "Participant Tool And Affordance Modeling"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
created_at: 2026-04-05T01:24:06.514527Z
updated_at: 2026-10-31T00:00:00Z
---

# DSL-117 — Participant Tool And Affordance Modeling

## Statement

The language shall support declaration of participant-visible tools, affordances, interfaces, and interaction channels together with any relevant scope or availability constraints.

## Rationale

Primary-source refresh shows that tool-using participants require an explicit authoring surface for what interaction affordances are available, rather than leaving that surface implicit in one benchmark or agent harness.

## Clause verification

- Participant-visible tools: a tool is a scenario `content` identity that a
  tool affordance names through its optional `tool_ref`. Declared content alone
  makes no tool available to any participant. Parser: `implementations/go/internal/sdl/authoring/authoring.go` builds
  `ParticipantToolAffordance` (`implementations/go/contract/admission/sdl_models.go`).
  Schema: `$defs.ParticipantToolAffordance` in
  `contracts/schemas/sdl/sdl-authoring-input-v1.json` is closed. Validator:
  `implementations/go/internal/sdl/authoring/semantic_affordances.go` resolves `tool_ref` through
  the declaration index and requires exactly one content declaration.
  Composition: `implementations/go/internal/sdl/authoring/rewrite.go` rewrites a bare unit
  content name through the import's content symbols and any other spelling,
  such as `content.<name>`, through its named symbols.
  `implementations/go/internal/sdl/authoring/rewrite.go` applies it to each affordance. Before that
  rewrite,
  `implementations/go/internal/sdl/authoring/imports.go` rejects a unit `tool_ref` that the unit's own
  declaration index finds ambiguous, with the standalone diagnostic. Authored
  private tool references and relations fail before expansion or parameter
  binding; generated private references remain valid. Compiler:
  `implementations/go/processor/participant_behaviors.go` emits the resolved
  `provision.content.<name>` address.
- Affordances: `behavior_specifications.<spec>.tool_affordances.<id>` binds
  non-empty action-contract and observation-boundary sets of its owning
  behavior specification, and each referenced observation boundary must
  classify the affordance ref explicitly. Parser: the same model. Schema: both
  relations are required. Validator:
  `implementations/go/internal/sdl/authoring/semantic_affordances.go` rejects relations
  that widen the specification, fall outside a selected participant's actions
  or boundaries, duplicate another relation, or lack a view classification.
  Composition: `implementations/go/internal/sdl/authoring/rewrite.go` rewrites the relations
  into the import's namespace, and `implementations/go/internal/sdl/authoring/rewrite.go` maps each
  affordance ref to its namespaced form.
  `implementations/go/internal/sdl/authoring/combine.go` applies that map to the boundary's refs,
  view rules and view transitions, so the classification follows the
  affordance. Compiler: one
  `participant.behavior-specification.<spec>.tool-affordance.<id>` record per
  affordance.
- Interfaces: the access interface is
  `agents.<name>.interactive_access.<id>`, which names a compute-node
  `target_ref` and an optional `account_ref` in the participant's
  `starting_accounts`. The invocation interface is the bound action contract's
  `arguments`. The compiled affordance holds only action addresses; each one
  resolves to a compiled action contract whose `argument_shape_ref` starts with
  that address, and the affordance copies no argument data (issue-294
  compilation boundary; ACT-622). Parser: `implementations/go/internal/sdl/authoring/authoring.go` builds
  `ParticipantInteractiveAccess` (`implementations/go/contract/admission/sdl_models.go`). Schema:
  `$defs.ParticipantInteractiveAccess` is closed. Validator: the
  interactive-access analyzer `implementations/go/internal/sdl/authoring/semantic_access.go`,
  run from `implementations/go/internal/sdl/authoring/semantic_behavior_specs.go`, rejects non-compute
  targets, accounts on another node or outside `starting_accounts`, and
  duplicate endpoints per participant. Composition:
  `implementations/go/internal/sdl/authoring/rewrite.go` namespaces targets and accounts. Compiler:
  `implementations/go/processor/participant_behaviors.go` carries each entry on the
  compiled participant behavior.
- Interaction channels: `channel` is `ssh`, `rdp` or a typed domain-profile
  binding. Any other string, in a root document or an imported unit, causes
  a parse error with the file and the
  `/agents/<name>/interactive_access/<id>/channel` pointer. A typed channel
  must be owned by its own field
  ([ADR-120](../../decisions/adrs/adr-120-owned-and-admitted-typed-descriptor-profiles.md)).
  Validator: `implementations/go/internal/sdl/authoring/semantic_descriptors.go` holds the host table and rejects
  any other owner, and composition renames the owner with the participant.
  Compiler: the channel stays on the compiled access and enters
  the descriptor profile bindings of the compiled model. Planner:
  `implementations/go/processor/planning/profiles.go` refuses the plan unless the
  target's committed profile context admits the exact profile semantics.
  A conformant runtime repeats the check at plan admission. Endpoint
  uniqueness compares a typed channel by its profile coordinate.
- Scope and availability constraints: an affordance is available only to the
  participants that its behavior specification selects by `participant_refs` or
  `participant_role_refs`, within its `authority_scope_refs`, and each of them
  must already hold the bound actions and boundaries. Action-contract
  preconditions and argument domains bound each invocation. Absence means no
  availability. Validator: `implementations/go/internal/sdl/authoring/semantic_affordances.go` selects the
  participants. Composition: role refs select across the composed scenario, so
  a role-scoped affordance must hold for every participant with that role in
  every import. Compiler: the specification's `participant_addresses` record
  the selection.
  Before rewriting, composition rejects ambiguous unit authority scopes using
  the same reference purpose and diagnostic as standalone validation.
- Declaring or displaying a tool authorizes no invocation and proves no
  execution. Runtime admission checks
  the compiled participant's own action set and requires an
  implementation-bound request. A participant whose observation boundary shows
  the tool, but who does not declare the bound action, is refused. A tool
  affordance address is not an action. Refused attempts record no operation and
  no behavior history. Declared, visible, supported, eligible, admitted and
  realized remain separate SEM-219 predicates.

`examples/scenarios/participant-tools/` holds a reusable tool unit and a
scenario that imports it twice. Its README maps each concern to its authored
field.

## Fulfillment boundary

ACTIVE. #298 verified the #294 and #805 surfaces through parsing, semantic
validation, composition, declaration rename, compilation and runtime admission.
It fixes imported tool identities and authority-scope ambiguity, and rejects
authored private tool references before composition and parameter binding. The
[tool authoring decision](../../decisions/issue-298-tool-authoring.md) records
the semantics and the migration.

- A section-qualified `tool_ref` such as `content.scanner-package` was not
  rewritten. In composition, the imported affordance bound the importing
  scenario's content of the same name, or failed when there was none. In
  the declaration rename (`implementations/go/internal/sdl/authoring/transformation.go`), which shares the
  rewrite, renaming that content was refused with
  `artifact-transformation.target-invalid`. The ref now binds the unit's own
  content and is renamed with it. A `tool_ref` that names a non-content
  declaration of the unit gets the standalone diagnostic.
- A bare `tool_ref` that names two of the unit's declarations, such as content
  and a relationship, or content and a content item, failed in the unit alone
  but composed silently to the content. Composition now fails with the
  standalone ambiguity diagnostic, anchored at the unit file.
- Since #1278, a typed channel was accepted with any owner, context and value,
  and no component admitted it. It now needs the owner of its own field.
  Planning and runtime plan admission refuse it unless the target admits its
  exact profile semantics (ADR-120; SEM-218 owns the same gate for the other
  descriptor fields).

Settled boundaries, not gaps:

- An importing scenario cannot add a tool affordance for an imported
  participant: ADR-053 rejects overlay patches, and the issue-294 preflight
  requires the participant's own observation boundary to classify the
  affordance. The unit exports the affordance, or the importer declares its own
  participant over imported actions and tools.
- `participant_role_refs` in an imported declaration select every participant
  with that role in the composed scenario. The
  [issue-297 decision](../../decisions/issue-297-behavior-authoring.md) settles
  this; reusable tool bindings use explicit `participant_refs`.
- An invalid imported `channel` raises `SDLParseError`, as #1426 delivered.
- Decision-time exposure belongs to #300, reusable tool profiles to #301, and
  capability declarations to #304.

Adjacent defects outside DSL-117 are tracked separately:

- #1573: rename of nested node-service and content-item refs.
- #1574: reference-typed action argument values across imports.
- #1575 retains other reference families; this delivery rejects ambiguous
  behavior `authority_scope_refs` before import rewriting, as it does tool refs.
- #1498 retains agent-field authoring checks; this delivery rejects authored
  `__private` tool identities and tool action/observation relations before
  composition or parameter binding, while preserving generated private refs.

## Traceability

- TESTS → TEST `implementations/go/internal/sdl/authoring/editor_complete_test.go`
- IMPLEMENTS → PULL_REQUEST `807` (feat(sdl): add participant interactive access)
- IMPLEMENTS → GITHUB_ISSUE `294` (Participant Tool And Affordance Semantics (SEM-219))
- IMPLEMENTS → GITHUB_ISSUE `805` (SDL: authored participant interactive-access (SSH/RDP) declarations)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_propositions.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/rewrite.go`
- IMPLEMENTS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json` (Published authoring schema for tool affordances and interactive access)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/sdl_views.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history_resources.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_behavior_specs.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_tools.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_behaviors.go`
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/sections.md` (Tool affordance and interactive-access authoring reference)
- DOCUMENTS → SPEC `specs/formal/participant-semantics/README.md` (SEM-219 predicates and the DSL-117 interactive-access specialization)
- IMPLEMENTS → GITHUB_ISSUE `298` (Verify participant tool authoring across composition and compilation)
- VERIFIES → SPEC `examples/scenarios/participant-tools/tool-kit.sdl.yaml` (Reusable tool unit that is also a valid standalone scenario)
- VERIFIES → SPEC `examples/scenarios/participant-tools/twice-imported.sdl.yaml` (Two namespaced imports of one tool unit and a local tool affordance)
- DOCUMENTS → DOCUMENTATION `examples/scenarios/participant-tools/README.md` (Concern-to-field mapping, import rules and limits)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-298-tool-authoring.md` (Tool composition decision, settled boundaries and migration)
- TESTS → TEST `implementations/go/internal/sdl/authoring/instantiate_test.go`
- TESTS → TEST `implementations/go/processor/participant_decision_surface_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_descriptors.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/planning/profiles.go`
- DOCUMENTS → ADR `docs/decisions/adrs/adr-120-owned-and-admitted-typed-descriptor-profiles.md` (Owned and admitted typed descriptor profiles)
