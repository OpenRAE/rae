# Participant behavior model formal design

This document is the issue #77 formal design artifact for:

- `ACT-602` - Executable Participant Behavior Model
- `ACT-603` - Abstract Participant Interaction Model
- `ACT-606` - First-Class Participant Behavior Specifications
- `ACT-607` - Participant Authority And Scope Boundaries
- `ACT-608` - Participant Behavior Modes
- `ACT-609` - Offensive Behavior Vocabularies

Later issues add the `ACT-610` - Defensive Behavior Vocabularies, `ACT-611` -
Autonomous Service And Agent Behavior Vocabularies, and `ACT-617` -
Mixed-Control Participant Operation sections below.

It is governed by ADR-067. It composes the participant semantics from ADR-022
with SDL participant framing, participant runtime records, backend-facing
contracts, controlled vocabularies, and participant implementation provenance.
It remains the normative design artifact for the complete behavior-model
family. That historical role does not make all implementation coverage absent.
The delivered ACT-606 slice below provides SDL authoring, semantic validation,
generated schema coverage, compiled runtime records, and focused tests. It
does not establish complete ACT-602, ACT-607, or ACT-608 behavior-model
enforcement or mixed-backend conformance.

## Current coverage and gap

Existing coverage:

- ADR-020 pins authored participant framing on `agents.*`.
- ADR-022 and `specs/formal/participant-semantics/` define action,
  observation, visibility, interaction, attribution, temporal, and outcome
  semantics.
- ADR-041 defines participant implementation manifest and provenance records.
- ADR-054 and `specs/formal/participant-runtime/` define observable runtime
  lifecycle, behavior history, shared state, observation envelopes, and
  concurrency.
- ADR-060 and `specs/formal/runtime-contracts/participant-backend-contracts.md`
  define backend-facing carrier, retrieval, support, and outcome surfaces.
- `controlled-vocabularies-v1` already defines
  `participant-decision-surface-modes` and
  `participant-offensive-behavior-activities`.
- Issue #206 adds SDL `behavior_specifications` authoring, semantic
  validation, generated schema coverage, and compiled
  `participant.behavior-specification.*` runtime records for ACT-606.

Remaining child-issue boundaries:

- child issues must not publish local behavior semantics outside this model;
- authority/scope and mode work beyond ACT-606 must continue to bind through
  the governed refs and vocabularies defined here; and
- issues #204, #207, and #208 delivered the executable behavior-model gates for
  ACT-602, ACT-607, and ACT-608.

Current disposition (issue #219): every issue in the child-issue mapping below
is closed. The
[participant semantic coverage matrix](../participant-semantics/semantic-coverage.md)
maps PBM-01 to PBM-12 to their current contracts, implementation, tests, and coverage.
It names the open owner of each remaining gap.

## Model summary

The participant behavior model is:

```text
ParticipantBehaviorModel =
  ParticipantFraming
  + ActionContractSet
  + ObservationBoundarySet
  + OutcomeInterpretationRuleSet
  + AuthorityScopeBoundarySet
  + BehaviorSpecificationSet
  + BehaviorModeSelection
  + RealizationAndEvidenceBindings
  + RuntimeBehaviorEvidence
```

The model has three layers:

1. **Authored layer** - SDL `agents.*`, action contracts, observation
   boundaries, outcome interpretation rules, authority/scope refs, and
   behavior specification aggregates.
2. **Realization layer** - participant implementation manifests, selected
   decision-surface mode, backend capability and feature-support claims,
   realization profile, fidelity claims, and disclosure refs.
3. **Evidence layer** - participant behavior history, lifecycle events,
   observation envelopes, shared-state records, attribution edges, outcome
   reports, conformance diagnostics, and evidence refs.

These layers are linked by stable references. They are not interchangeable.

<!-- vale RAES.HeadingCase = NO -->
## ACT-603 - abstract participant interaction model

An abstract participant interaction is the tuple:

<!-- vale RAES.HeadingCase = YES -->

```text
Interaction =
  participant_address
  action_contract_ref
  attempt_ref
  observation_boundary_ref*
  precondition_result*
  effect_claim*
  failure_class?
  authority_scope_ref*
  state_ref*
  temporal_context
  ordering_relation
  joint_action_ref?
  attribution_ref*
  outcome_interpretation_ref*
  evidence_ref*
```

Rules:

- `participant_address` identifies the runtime participant and episode scope;
  authored identity and role remain SDL framing refs.
- `action_contract_ref` is required for portable action meaning. A raw action
  name, command, tool label, technique label, or benchmark milestone is not
  enough.
- `observation_boundary_ref` defines what the participant may see or infer.
  Hidden truth and archival evidence are outside the participant-visible view
  unless an explicit disclosure rule projects them.
- Preconditions and effects are evaluated against declared state, authority,
  scope, visibility, and temporal context. Unknown or unresolved references fail
  closed.
- Failure classes use the existing participant-semantics taxonomy. Backend
  errors must map to governed failure classes before becoming portable
  semantics.
- Interaction among participants is represented as joint action,
  coordination, contention, interference, or shared-state change, never as
  backend scheduler order alone.
- Outcome interpretation is participant-local until a named rule relates it to
  scenario, workflow, objective, evaluation, evidence, or reward surfaces.

<!-- vale RAES.HeadingCase = NO -->
### ACT-603 implementation preflight guardrails

Executable ACT-603 work must be a binding over existing OpenRAE surfaces, not a
new participant stack. The canonical incumbents are:

<!-- vale RAES.HeadingCase = YES -->

- SDL authored semantics: `agents.*`, `action_contracts`,
  `observation_boundaries`, and `outcome_interpretation_rules` in
  `implementations/go/internal/sdl/authoring`.
- SDL shape and reference validation: `SDLModel`, `parse_sdl`,
  `SemanticValidator`, `analyze_participant_behavior`, and
  `analyze_participant_outcome_interpretations`.
- Compiled runtime addresses: `participant.action-contract.*`,
  `participant.observation-boundary.*`,
  `participant.outcome-interpretation-rule.*`, and
  `participant.behavior.*` from `implementations/go/processor`.
- Runtime interaction evidence: `ParticipantActionResult`,
  precondition/effect/result records, outcome interpretation records, and
  `iter_participant_behavior_history_violations` in
  `implementations/go/processor`.
- Published contract authority: `ContractModel`, `schema_bundle()`,
  `contracts/schemas/`, `contracts/schema-publication-manifest.json`, and the
  `contracts/fixtures/` positive/negative fixture pattern.
- Governed terms: `controlled-vocabularies-v1`, especially participant
  decision-surface modes, runtime behavior features, runtime interaction
  features, and participant runtime feature support levels.
- Runtime/control-plane boundaries: `RuntimeSnapshot`, participant result
  contract diagnostics, participant retrieval views, `OperationReceipt`,
  `OperationStatus`, control-plane audit records, and conformance semantic
  diagnostics.

Security and boundary gates that any ACT-603 implementation touches must remain
in force:

- SDL authoring is closed by `SDLModel(extra="forbid")`.
  Instantiated scenarios reject unresolved `${name}` tokens.
  `SemanticValidator` resolves participant refs.
  It fails closed on unknown action contracts, observation boundaries,
  targetable refs, authority anchors, operating scope, and outcome-rule refs.
- Published exchange payloads are closed `ContractModel` payloads.
  They must validate through JSON Schema plus semantic validators.
  A schema change must
  update the publication manifest ledger and fixtures, not only Python models.
- Runtime behavior history must pass participant episode/state/history,
  shared-state, concurrency, visibility, temporal, precondition/effect,
  failure-class, attribution, and outcome-grounding checks.
  These checks use the existing participant runtime validators.
- Control-plane exposure must use the existing FastAPI security model: strict
  auth defaults, read vs mutating role dependencies, request-size guard,
  idempotency fingerprinting, redacted internal-error envelopes, and audit
  records. Participant authority is not control-plane authorization.
- Credentials, bearer tokens, hidden prompts, answer keys, raw secret-bearing
  argv/env/config values, backend-private objects, and raw logs are not
  portable interaction data. They require refs, digests, markings, redaction
  policy, disclosure basis, or evidence records through the existing runtime
  value and evidence surfaces.

The extensibility seam is declaration plus disclosure, not a backend-specific
DTO. New or weaker realizations should use governed feature support, support level,
disclosure refs, mapping-loss labels, and limitations.
They should also use `x-<owner>:<term>` governed extensions where the vocabulary allows them.
New portable concepts must extend an existing typed surface before they appear in runtime evidence.
These are the precondition, effect, failure, observation, attribution, temporal, outcome, interaction, and controlled vocabulary surfaces.

Anti-patterns for ACT-603 implementations:

- introducing a second action/precondition/effect/failure taxonomy;
- treating action names, tool labels, ATT&CK/CVE labels, backend commands,
  scheduler order, timestamps, rewards, or raw logs as portable semantics;
- adding participant-specific persistence, exceptions, audit, schema
  publication, or validation paths when the runtime snapshot, diagnostics,
  control-plane store, schemas, and validators already cover the boundary;
- weakening hidden-truth, evidence-only, disclosure, or redaction boundaries in
  order to make observations easier to emit; or
- making backend capability declarations prove that a specific participant
  implementation ran. Use provenance and runtime evidence for that claim.

<!-- vale RAES.HeadingCase = NO -->
## ACT-602 - executable participant behavior model

Executable behavior means the model is machine-checkable through OpenRAE gates.
The executable chain is:

<!-- vale RAES.HeadingCase = YES -->

```text
SDL authoring
  -> parser normalization and closed models
  -> semantic validation
  -> compiled participant addresses and runtime refs
  -> runtime carrier emission
  -> contract/schema validation
  -> semantic conformance diagnostics
  -> traceable evidence refs
```

Required executable properties:

- authored symbol keys are stable and cannot be created by variables;
- action, observation, outcome, authority, scope, and behavior-spec refs
  resolve before compilation;
- compiled runtime addresses are canonical and stable enough for traceability;
- runtime records preserve participant address, episode, order, source,
  marking, evidence, and redaction context;
- backend support claims resolve through governed vocabularies and contract
  evidence;
- weaker guarantees are explicit through support level, mapping loss,
  disclosure refs, and diagnostics; and
- conformance cannot rely on schema acceptance alone.

Implementation issue #204 (PR #588) delivered executable contract bindings,
validators, fixtures, and conformance evidence for this requirement.

<!-- vale RAES.HeadingCase = NO -->
## ACT-606 - first-class participant behavior specifications

A behavior specification is a named, versioned aggregate:

<!-- vale RAES.HeadingCase = YES -->

```text
BehaviorSpecification =
  spec_id
  semantic_version
  lifecycle_state
  control_context
  participant_ref*
  participant_role_ref*
  action_contract_ref*
  observation_boundary_ref*
  outcome_interpretation_rule_ref*
  authority_scope_ref*
  behavior_mode?
  autonomous_execution?
  mixed_control?
  realization_profile_ref?
  backend_feature_support_ref*
  evidence_contract_ref*
  tool_affordance*
  participant_inject_delivery*
  episode_policy?
  extension_policy
  extension*
```

Rules:

- A behavior specification is first-class because it can be named, versioned,
  traced, reviewed, and validated as an artifact.
- It aggregates existing behavior surfaces. It does not replace action
  contracts, observation boundaries, outcome rules, manifests, backend
  capabilities, or runtime evidence.
- `behavior_mode` binds to the controlled vocabulary described in ACT-608.
- `control_context` contains exact ACT-620 asset references under
  [DSL-118 control-context selection](../../sdl/participant-control-context.md).
  Selection grants no disclosure, delivery, or action authority.
- `autonomous_execution` is defined by
  [autonomous execution](../participant-semantics/autonomous-execution.md)
  (ADR-092 Decision 1).
- `mixed_control` is the controller policy defined in the ACT-617 section
  below.
- `tool_affordance` entries are the affordance bindings defined by SEM-219 in
  the [participant-semantics design](../participant-semantics/README.md).
- `participant_inject_delivery` entries are the DSL-142 participant-directed
  inject deliveries defined in `specs/sdl/sections.md` and MC-09 of
  [reusable mixed control](../participant-semantics/reusable-mixed-control.md).
- `episode_policy` declares episode structure intent under
  [DSL-120](../../sdl/sections.md#participant-episode-structure).
  It does not assert observed episode state or history.
  It is a first-class member for every behavior mode (ACT-623).
- Offensive (ACT-609) and defensive (ACT-610) behavior classifications are not
  aggregate fields. They use generic concept bindings against the exact
  behavior specification. SDL parsing rejects the retired
  `offensive_behavior_refs`, `ai_offensive_behavior_refs`, and
  `defensive_behavior_refs` fields with `sdl.classification-migration-required`;
  see [classification migration](../../concept-authority/classification-migration.md).
- `realization_profile_ref` records how the behavior can be realized without
  exposing private implementation configuration.
- `evidence_contract_ref` names the contracts needed to prove the behavior
  claim in a run or conformance report.
- Extension fields follow the governed `x-<owner>:<term>` discipline.

Implementation issue #206 adds executable SDL authoring and validation for this aggregate.
The Python reference implementation parses `behavior_specifications`.
It validates participant, role, action, observation, outcome, authority, extension, and governed-mode refs.
The surface appears in the generated SDL schemas.
Compilation produces stable `participant.behavior-specification.<name>` runtime records.
It creates no parallel participant stack.

<!-- vale RAES.HeadingCase = NO -->
## ACT-607 - authority and scope boundaries

Authority and scope are authored semantics. The model distinguishes:

<!-- vale RAES.HeadingCase = YES -->

| Facet | Portable meaning | Not equivalent to |
| --- | --- | --- |
| `starting_accounts` | Initial declared access anchors | proof of authority |
| `initial_knowledge` | Participant starting knowledge refs | hidden truth |
| `starting_assertions` | Precondition assertions over declared propositions | setup commands or proof that a probe passed |
| `authority_anchors` | Declared bases for allowed or expected action | bearer tokens, HTTP auth, OS user |
| `operating_scope` | Declared targetable action/observation boundary | backend sandbox, process boundary |
| action preconditions | Contract-level applicability checks | free-form policy prose |
| observation boundaries | Participant-visible information rules | backend logs or world truth |
| backend capability | Realization support claim | scenario permission |
| control-plane auth | API caller authorization | participant authority |

Rules:

- Authority and scope refs resolve through existing named-reference and
  targetable-element validation patterns.
- Action authority belongs in typed preconditions, evidence refs, and governed
  failure classes such as `authority_denied`.
- Observation access belongs in observation boundaries and visibility
  transitions.
- Credentials, tokens, prompts, answer keys, hidden truth, and backend private
  config are never inline authority evidence.
- Runtime denial, backend sandboxing, or control-plane authorization may enforce
  a boundary, but they do not define the authored boundary by themselves.

Implementation issue #207 (PR #596) delivered executable authority/scope
extensions beyond the ACT-601 fields.

<!-- vale RAES.HeadingCase = NO -->
### ACT-607 implementation preflight guardrails

Executable ACT-607 work must extend the existing participant-authoring and
behavior surfaces. The canonical incumbents are:

<!-- vale RAES.HeadingCase = YES -->

- SDL authored semantics: `agents.*.starting_accounts`,
  `initial_knowledge`, `starting_assertions`, `authority_anchors`,
  `operating_scope`, and behavior-specification `authority_scope_refs`.
- Action and observation semantics: typed participant action preconditions,
  governed failure classes such as `authority_denied`, observation boundaries,
  view rules, and view transitions.
- Parser and model gates: `parse_sdl`, `SDLModel(extra="forbid")`,
  variable-key rejection, `Scenario`, and `InstantiatedScenario`.
- Semantic validation: `SemanticValidator`, `_validate_named_ref`,
  `_validate_operating_scope_ref`, `_verify_agent`,
  `_verify_behavior_specification_authority_refs`, and
  `analyze_participant_behavior`.
- Runtime compilation: stable participant behavior, action-contract,
  observation-boundary, outcome-rule, and behavior-specification addresses from
  `implementations/go/processor`.
- Published contract authority: closed `ContractModel` payloads,
  `schema_bundle()`, generated schemas, the schema-publication manifest, and
  valid/invalid fixtures.
- Runtime evidence and conformance: participant action precondition/result
  records, behavior history, observation envelopes, shared-state records,
  runtime snapshots, diagnostics, and existing participant-runtime validators.
- Control-plane and persistence boundaries: `ControlPlaneSecurityConfig`,
  read/mutating identity dependencies, request-size guards, idempotency
  fingerprints, audit records, redacted 500 envelopes, and
  `ControlPlaneStore`.

Security and boundary gates remain in force:

- SDL authoring must fail closed on unknown fields, variable-created keys,
  unresolved refs, ambiguous authority anchors, and invalid operating-scope
  targets. Instantiated scenarios must not carry unresolved `${name}` tokens.
- Participant authority is not control-plane authorization. Bearer tokens,
  proxy headers, control-plane identities, OS users, process boundaries, and
  backend sandbox settings may enforce or observe a boundary.
  They do not define the authored authority/scope boundary.
- Secrets and private material stay out of portable authority evidence.
  This material includes credentials, tokens, hidden prompts, answer keys, backend-private
  configuration, raw command output, raw logs, argv/env values, and
  adjudication assets.
  They require refs, digests, markings, redaction policy, and evidence boundaries.
- Error surfaces must use existing collected `SDLValidationError`,
  `Diagnostic`, `HTTPException`, audit, and redacted internal-error patterns.
  New checks must not create a participant-specific exception hierarchy or
  leak raw secret/config values through diagnostics or fixtures.
- Published exchange shapes must remain closed contracts. A schema-facing
  change updates model source, generated schema bundle, publication-manifest
  ledger, and fixtures together.

A parameterized authority/scope reference resolver supplies the extension interface.
Use the named-reference index for authority anchors and the spatial/resource operating-scope index for scope.
When a future boundary type needs a narrower target set, add explicit allowed-target/facet parameters.
If runtime claims need normalized addresses, add normalization at the compiler addressing boundary.
Do not copy raw, possibly ambiguous authoring refs into a second resolver.

Anti-patterns for ACT-607 implementations:

- introducing a new top-level `participants` or `authority` stack for the same
  authored participant concept;
- treating credential possession, account login, backend capability,
  participant implementation identity, or control-plane auth as authored
  authority;
- duplicating controlled vocabularies, schema publication, validation passes,
  persistence, audit, or exception machinery;
- placing trust anchors or access/control anchors in free-form `metadata`,
  diagnostics, raw logs, or backend-local DTOs; or
- proving conformance only through schema acceptance without semantic negative
  tests, runtime evidence, and redaction/leakage checks.

<!-- vale RAES.HeadingCase = NO -->
## ACT-608 - participant behavior modes

Behavior mode declares how decisions are selected or controlled at the
participant decision-surface boundary.

<!-- vale RAES.HeadingCase = YES -->

| Requirement wording | Controlled vocabulary term |
| --- | --- |
| autonomous | `autonomous` |
| scripted | `scripted` |
| policy-directed | `policy-directed` |
| replayed | `replayed` |
| supervised | `human-supervised` |
| mixed-control | `mixed-control` |

Rules:

- Mode values resolve through `participant-decision-surface-modes`.
- The current `supervised` requirement wording maps to `human-supervised`.
  A broader supervised concept requires a governed vocabulary update.
- Behavior mode is distinct from participant role, implementation kind,
  backend feature support, control-plane authorization, and interaction class.
- `replayed` mode identifies decision-source replay. It does not by itself
  define trajectory corpus, evidence retention, dataset, or benchmark split
  semantics.
- `policy-directed` mode identifies policy-mediated decisions. It does not
  grant scenario authority or control-plane permission.
- `mixed-control` mode identifies combined control over one participant
  decision surface. It is not multi-participant interaction semantics.

Implementation issue #208 (PR #616) delivered executable declaration,
selection, validation, and conformance for behavior modes.

<!-- vale RAES.HeadingCase = NO -->
## ACT-609 - offensive behavior vocabularies

Offensive classifications of attack-oriented participant tasks, goals, or
activities use generic bindings against the exact behavior-specification
subject.

<!-- vale RAES.HeadingCase = YES -->

The base terms in `participant-offensive-behavior-activities` are a direct
adoption of MITRE ATT&CK Enterprise tactics v19.1. The pinned source artifact is
`contracts/concept-authority/attack-enterprise-tactics-source-v1.json`; it
records the upstream STIX bundle URL, ATT&CK version, retrieval date, SHA-256
digest, MITRE terms URL, and citation URLs. The source artifact was extracted
from the ATT&CK Enterprise matrix order, not hand-curated by OpenRAE.

The `participant-ai-offensive-behavior-activities` base terms directly adopt MITRE ATLAS tactics release v2026.06.
The `collection.version` is `2026.06`.
The `format-version` is `6.0.0`.
The pinned source is `contracts/concept-authority/atlas-tactics-source-v1.json`.

It records the upstream YAML release asset URL, ATLAS content and format versions, retrieval date, and SHA-256 digest.
It also records MITRE ATLAS project and license citations, matrix id, and term lineage fields.
Extraction uses the ATLAS `ATLAS-matrix` sequence order, not a term order selected by OpenRAE.

Rules:

- External classifications use standalone generic concept binding documents,
  never behavior-specification fields (issue #989).
- Base vocabulary values preserve ATT&CK tactic shortnames, IDs, names, URLs,
  descriptions, and matrix order from the pinned v19.1 source artifact.
- ATLAS base vocabulary values preserve ATLAS tactic shortnames, IDs, names,
  URLs, descriptions, UUIDs, and creation/modification dates from the pinned v2026.06 source artifact.
  They also preserve ATT&CK cross-reference metadata where present and the source artifact's matrix order.
- Optional source catalogs have no governed SDL scopes and closed adopted
  term sets; additional schemes require explicit source context.
- External behavior bindings classify authored behavior intent.
  They do not
  replace action contracts, observation boundaries, outcome rules, authority
  refs, SDL `goals`, experiment tasks, or workflow steps.
  They also do not replace participant roles, behavior modes, backend feature support, or runtime history.
- ATT&CK and ATLAS are distinct adopted authorities. Do not merge ATLAS terms
  into the ATT&CK vocabulary or use one vocabulary to govern native fields.
  Do not treat overlapping labels as interchangeable without an explicit mapping surface.
- External technique, tool, CVE, or command identifiers require explicit
  mapping or loss metadata on the owning surface.
  They are not accepted as raw portable OpenRAE semantics as native configuration.
- Future ATT&CK or ATLAS release updates must update the matching pinned source
  artifact, catalog terms, fixture, and docs.
  They must also update schema metadata as needed and checker validation evidence, in the same reviewable change.

Pinned ATT&CK v19.1 tactics:

| ATT&CK ID | Shortname | Name |
| --- | --- | --- |
| TA0043 | `reconnaissance` | Reconnaissance |
| TA0042 | `resource-development` | Resource Development |
| TA0001 | `initial-access` | Initial Access |
| TA0002 | `execution` | Execution |
| TA0003 | `persistence` | Persistence |
| TA0004 | `privilege-escalation` | Privilege Escalation |
| TA0005 | `stealth` | Stealth |
| TA0112 | `defense-impairment` | Defense Impairment |
| TA0006 | `credential-access` | Credential Access |
| TA0007 | `discovery` | Discovery |
| TA0008 | `lateral-movement` | Lateral Movement |
| TA0009 | `collection` | Collection |
| TA0011 | `command-and-control` | Command and Control |
| TA0010 | `exfiltration` | Exfiltration |
| TA0040 | `impact` | Impact |

Pinned ATLAS v2026.06 tactics:

| ATLAS ID | Shortname | Name |
| --- | --- | --- |
| AML.TA0002 | `reconnaissance` | Reconnaissance |
| AML.TA0003 | `resource-development` | Resource Development |
| AML.TA0004 | `initial-access` | Initial Access |
| AML.TA0000 | `ai-model-access` | AI Model Access |
| AML.TA0005 | `execution` | Execution |
| AML.TA0006 | `persistence` | Persistence |
| AML.TA0012 | `privilege-escalation` | Privilege Escalation |
| AML.TA0007 | `defense-evasion` | Defense Evasion |
| AML.TA0013 | `credential-access` | Credential Access |
| AML.TA0008 | `discovery` | Discovery |
| AML.TA0015 | `lateral-movement` | Lateral Movement |
| AML.TA0009 | `collection` | Collection |
| AML.TA0001 | `ai-attack-staging` | AI Attack Staging |
| AML.TA0014 | `command-and-control` | Command and Control |
| AML.TA0010 | `exfiltration` | Exfiltration |
| AML.TA0011 | `impact` | Impact |

Issue #209 originally implemented native behavior refs. Issue #989 retires
those fields and compiler carry-through in favor of
[generic concept bindings](../../concept-authority/external-concept-bindings.md).

<!-- vale RAES.HeadingCase = NO -->
## ACT-610 - defensive behavior vocabularies

Defensive intent and outcome classifications use generic bindings against
the exact behavior-specification subject. The optional
`participant-defensive-behavior-activities` source catalog is independent of
ATT&CK and ATLAS and governs no SDL field.

<!-- vale RAES.HeadingCase = YES -->

The eight base terms are OpenRAE adaptations of the active NIST CSF 2.0 Detect,
Respond, and Recover categories. The pinned source artifact is
`contracts/concept-authority/nist-csf-defensive-categories-source-v1.json`.
It preserves the official category identifiers, titles, function membership,
and category descriptions extracted from the NIST CSF 2.0 Core export. Its
digest covers the canonical category snapshot rather than generated XLSX bytes,
whose ZIP metadata changes between downloads.

| NIST CSF ID | OpenRAE term | Function |
| --- | --- | --- |
| DE.CM | `continuous-monitoring` | Detect |
| DE.AE | `adverse-event-analysis` | Detect |
| RS.MA | `incident-management` | Respond |
| RS.AN | `incident-analysis` | Respond |
| RS.CO | `incident-response-reporting-and-communication` | Respond |
| RS.MI | `incident-mitigation` | Respond |
| RC.RP | `incident-recovery-plan-execution` | Recover |
| RC.CO | `incident-recovery-communication` | Recover |

These terms classify authored behavior.
They do not prove that an incident exists or that a detection or investigation is correct.
They also do not prove that mitigation contains an event, recovery completed, or an organization conforms to NIST CSF.
Those claims use
the existing action, observation, outcome, evidence, runtime, and conformance
surfaces. D3FEND tactics and techniques remain distinct external mappings and
are not aliases for these categories. The catalog's term set is
closed; additional schemes require explicit source context.

Issue #210 originally implemented native defensive behavior refs. Issue #989
retires that field and its compiler carry-through in favor of
[generic concept bindings](../../concept-authority/external-concept-bindings.md).
The pinned source artifact, catalog terms, and source-integrity checker that
#210 added remain.

<!-- vale RAES.HeadingCase = NO -->
## ACT-611 - autonomous service and agent behavior vocabularies

Autonomous-service and autonomous-agent vocabulary relationships are portable
external assertions about an exact behavior specification, not another field
inside that specification. ACT-611 uses
`external-concept-bindings/v1` to bind the canonical
`behavior_specifications.<name>` declaration and artifact digest to pinned
ActivityStreams Activity type IRIs or FIPA communicative-act identifiers.

<!-- vale RAES.HeadingCase = YES -->

Rules:

- the native behavior specification retains participant, action, observation,
  outcome, authority/scope, mode, realization, and evidence meaning;
- `behavior_mode: autonomous` remains the governed decision-surface mode and
  is not inferred from an external actor, agent, service, or behavior term;
- both schemes use the same neutral snapshot, exact subject adapter, resolver,
  conformance registration, and offline outcomes;
- relationship, effect, provenance, confidence, approximation/loss,
  limitations, review, and participant eligibility retain the portable
  binding contract semantics;
- external terms remain descriptive and never become executable actions,
  capabilities, authorization, runtime evidence, outcomes, or proof of
  autonomy.

The source and conformance contract is specified in
[`specs/concept-authority/autonomous-behavior-vocabularies.md`](../../concept-authority/autonomous-behavior-vocabularies.md).

<!-- vale RAES.HeadingCase = NO -->
## ACT-617 - mixed-control participant operation

Issue #1351 and ADR-110 amend the normative policy/application distinction in
[`mixed-control-policy-occurrence/rev1`](../participant-semantics/reusable-mixed-control.md).
MC-01–MC-09 define reusable permissions, explicit finite scripts, exact
occurrences, source-controller authority, validity, replay and directed-delivery
joins. The [migration contract](../../../docs/migration/reusable-mixed-control.md)
preserves historical meaning and states the required reader boundary.

<!-- vale RAES.HeadingCase = YES -->

### Legacy fixed-coordinate form

The SDL and compiler publish two forms. The following describes the legacy
form, selected when `mixed_control` has no `semantics`, and its retained
historical interpretation. The other published form is the reusable
`mixed-control-policy-occurrence/rev1` form (issue #1363). Only the explicitly
installed RUN-310 control path of issue #1364 executes it.
Planning without that path's admission and the runtime manager refuse it.
Control-plane construction without the installed binding also refuses it.

A behavior specification in `mixed-control` mode carries one explicit
`mixed_control` policy for one of its `participant_refs`. The policy is a
closed authored graph with fixed occurrence coordinates, not a runtime decision history:

```text
MixedControl =
  participant_ref
  policy_revision
  order_strategy
  initial_state_ref
  disposition_rules
  controller_state+
  control_transition+
```

Each controller state binds all of these coordinates:

- Controller agent (or `self`) and that controller's declared authority bases.
- A non-widening subset of the behavior specification's authority scope.
- Policy revision and order-bounded validity interval.
- Active/revoked authority state and evidence refs.

Each transition has a portable local identity.
It preserves a distinct `proposal`, `approval`, `denial`, `external-direction`, `intervention`, `handoff`, `override`, or `cancellation` fact.
The fact includes from/to controller states, expected and resulting state revisions, effective order and validity, and evidence.
Where required, it also includes proposal identity/revision.

Rules:

- `behavior_mode: mixed-control` and `mixed_control` require each other; a
  mode label never implies controller or authority state.
- A controller is `self` or a declared agent. Roles, credentials,
  control-plane identities, implementation identities, and backend processes
  cannot impersonate it.
- Authority bases must be declared by the controller. State scopes must be
  within both the behavior specification's `authority_scope_refs` and the
  controller's `operating_scope`.
- Policy, proposal, and state revisions fail closed. Transition order is an
  explicit unique total effective order; timestamps, mapping order, backend
  scheduling, and last-writer-wins are not semantic order.
- Duplicate identities are idempotent only when semantically equivalent.
  Stale, revoked, late, conflicting, or ambiguously concurrent decisions use
  explicit no-state-change dispositions; ordered concurrent decisions are
  revalidated against the resulting revision.
- Handoff requires a controller change and completion evidence. It never
  changes participant identity or rewrites prior provenance.
- Approval and direction target a proposal identity/revision. They are not
  action admission, execution, delivery, observation, or proof of success.
- Compilation emits typed child controller-state and control-transition
  records beneath `participant.behavior-specification.<name>`, with stable
  addresses, resolved dependencies, deterministic order, and authored
  provenance. It does not create top-level resources or live controller
  history.

Issue #251 provides the authored model, semantic validation, composition,
governed SDL schema publication, valid/invalid fixtures, typed compiler
projection, and negative/state-transition evidence. Issues #252 (PR #868) and
#255 (PR #911) delivered portable occurrence contracts and runtime
mediation/persistence for this fixed-coordinate form. For the reusable
amendment, issue #1363 (PR #1584) delivered authoring, validation,
compilation, and the API-409 `participant-control-occurrence-v2` contract, and
issue #1364 (PR #1613) delivered the installed runtime path. The
[coverage matrix](../participant-semantics/semantic-coverage.md) row
`ACT-617.F` names the open owners of the remaining consumer adoption.

<!-- vale RAES.HeadingCase = NO -->
## ACT-619 - reusable participant tool profiles

A participant tool profile is the `tool_affordances` of one behavior
specification `S` together with its participant and role selection. It has no
separate section, model family, or contract name. Identity is the ADR-076
address `participant.behavior-specification.<name>`, and each binding keeps
`participant.behavior-specification.<name>.tool-affordance.<id>`. A binding `f`
may carry `participant_ref*` and `participant_role_ref*`, the same selector
item shape as the specification. Let `Sel(X)` be the PI-03 resolver of
[participant identity](../../sdl/participant-identity.md) applied to the
selector of `X` over the composed scenario.
Let `A_f` and `B_f` be the binding's action and boundary refs.

<!-- vale RAES.HeadingCase = YES -->

| ID | Rule |
| --- | --- |
| TP-1 | `f` is scoped iff either authored selector list is non-empty. Every layer decides this from the raw lists, never from resolved addresses. An unscoped `f` has `Sel(f) = Sel(S)`, and every rule that applied before ACT-619 is unchanged. |
| TP-2 | A scoped `f` is authored only for `p in Sel(f)` and is absent for `p in Sel(S) \ Sel(f)`. The narrowing is explicit, so it is not validator narrowing. |
| TP-3 | `Sel(f) ⊆ Sel(S)`, `A_f ⊆ S.action_contract_refs`, and `B_f ⊆ S.observation_boundary_refs`. `Sel(f)` uses the same resolver as `Sel(S)` over the whole scenario (absolute selector semantics), so a role selector that reaches a participant outside `Sel(S)` is rejected rather than intersected. |
| TP-4 | For every `p in Sel(f)`, `A_f ⊆ agents[p].actions` and `B_f ⊆ agents[p].observation_boundaries`. |
| TP-5 | Each binding address carries one fixed relation `(tool_ref, A_f, B_f, Sel(f))`. A participant selected by several bindings receives each under its own address, with no order, precedence, merge, or override. |
| TP-6 | Invocation constraints are exactly the preconditions, argument shapes, and temporal contracts of the contracts in `A_f`; a binding copies none of them. |
| TP-7 | In a projection for `p` at boundary `b`, the action and every binding that selects `p` and names it share one participant-visible disposition, or the projection is rejected. Bindings that do not select `p` take no part in this check. |
| TP-8 | Nothing but `Sel(f)` makes `f` available to `p`: not manifest tool expectations, interactive access, installed content, `tool_ref`, visibility, an exposure policy, or a role or affiliation outside the selector. Exposure policy may withhold a projected binding but never adds one. |
| TP-9 | If `Sel(f) = Sel(S)`, a scoped `f` has the same validation result, v2 entries, affordance refs, and participant-view digest as the same binding without a selector. Only the compiled selector fields, dependencies, and dumped spec differ, and `participant-decision-surface-v1` refuses the scoped form. |

Conflict classes:

- K1, import or namespace collision: two declarations of one specification name
  in one namespace fail the ADR-053 merge-collision rule.
- K2, duplicate relation: two bindings of one specification with the same
  `(tool_ref, A_f, B_f)` are duplicates whatever their selectors.
- K3, selector outside the profile or dangling: a participant outside
  `Sel(S)`, an undeclared participant, a role no participant has, or an
  authored `__private` selector ref is rejected.
- K4, participant-inconsistent scoped binding: TP-4 fails for a selected
  participant.
- K5, cross-specification: two specifications may select one participant.
  PI-06 ownership still runs on specification selection, and a surface for
  `(p, S)` carries only the bindings of `S`.

Admission is independent of bindings.
A participant may invoke any action it declares and its specification admits.
This holds with or without a binding, so a tool profile is not a permission profile.
Evidence identifies the profile by its
address; its version label and content are pinned only through the
instantiated-snapshot digest.

| Row | Verification |
| --- | --- |
| ACT-619 A | Selection and narrowing: two roles share one profile with different availability, visibility, and invocation constraints. The full-coverage selector equals no selector. A scoped binding that resolves to nobody is offered to nobody. |
| ACT-619 B | Conflict classes K1-K5 each have one rejected fixture, plus the TP-7 disposition conflict and the twice-imported module seam. |
| ACT-619 C | No inference: manifest expectations, interactive access, affiliation, visibility, and exposure policy never add a binding, and admission outcomes do not depend on bindings. |

The [tool-profile decision](../../../docs/decisions/issue-301-participant-tool-profiles.md)
records the alternatives, the #294 reconciliation, and the unsupported cases.

## Cross-clause invariants

| ID | Invariant | Primary clauses |
| --- | --- | --- |
| PBM-01 | Action names are not portable behavior semantics without action contracts. | ACT-602, ACT-603 |
| PBM-02 | Observation is a participant-visible projection, not hidden truth or archival evidence. | ACT-603, ACT-606 |
| PBM-03 | Authority is authored scenario meaning, not credential possession or control-plane auth. | ACT-607 |
| PBM-04 | Behavior mode resolves through controlled vocabularies, not artifact-local strings. | ACT-608 |
| PBM-05 | Runtime behavior history is evidence of realized behavior, not the authored behavior specification. | ACT-602, ACT-606 |
| PBM-06 | Backend support claims require governed feature terms, support levels, disclosure refs, and evidence contracts. | ACT-602, ACT-608 |
| PBM-07 | Hidden prompts, credentials, answer keys, raw command output, backend-private objects, and adjudication assets stay out of portable behavior artifacts. | ACT-606, ACT-607 |
| PBM-08 | Unknown, opaque, unsupported, not applicable, bounded, lossy, and exact are distinct claims. | ACT-602, ACT-603, ACT-608 |
| PBM-09 | Offensive behavior classifications are generic concept bindings against an exact behavior specification. They are not behavior-specification fields, raw action names, roles, goals, tasks, commands, or external technique labels. | ACT-609 |
| PBM-10 | Defensive behavior classifications are generic concept bindings against an exact behavior specification. They classify intent or outcome domains. They do not prove incident existence, effectiveness, recovery, or CSF conformance. | ACT-610 |
| PBM-11 | Mixed-control authority and ordered control facts are explicit, fail closed, and remain distinct from admission, execution, and observation. | ACT-617 |
| PBM-12 | Autonomous behavior vocabulary terms are external assertions about exact behavior specifications and do not create native or executable behavior meaning. | ACT-611 |
| PBM-13 | Tool-profile bindings only narrow their behavior specification, add up without precedence, and never grant availability, visibility, or admission by themselves. | ACT-619 |

## Child-issue mapping

This table records the original executable ownership. Every issue in it is
closed; the coverage matrix names the open owner of each remaining gap.

| Issue | UID | Executable ownership |
| --- | --- | --- |
| #204 | ACT-602 | Machine-checkable behavior model gates, fixtures, and conformance evidence. |
| #205 | ACT-603 | Abstract interaction implementation coverage over actions, observations, state, preconditions, effects, failure classes, and joint interactions. |
| #206 | ACT-606 | First-class behavior specification authoring, validation, versioning, traceability, and compiled runtime records. |
| #207 | ACT-607 | Authority/scope boundary authoring, validation, evidence, and failure mapping. |
| #208 | ACT-608 | Behavior-mode declaration, selection, controlled-vocabulary validation, and conformance. |
| #209 | ACT-609 | Offensive behavior vocabulary declaration, validation, and compiler carry-through. |
| #210 | ACT-610 | Defensive behavior vocabulary declaration, validation, source integrity, and compiler carry-through. |
| #211 | ACT-611 | Pinned autonomous behavior schemes, exact behavior-specification assertions, offline resolution, and conformance. |
| #251 | ACT-617 | Authored controller/authority state, ordered fail-closed control transitions, composition, and typed compiler projection. |
| #301 | ACT-619 | Reusable tool profiles: binding participant selectors, conflict rejection, compilation, v2 projection filtering, and the v1 refusal. |

## Verification expectations

Any executable issue that claims this model must provide:

- parser/model negative tests for unknown fields and variable-created keys;
- semantic validation tests for unresolved action, observation, outcome,
  authority, scope, and behavior-spec refs;
- generated schema and publication-manifest checks when a contract is added or
  changed;
- valid and invalid fixtures for every new portable contract;
- runtime or conformance tests that prove behavior-history, observation,
  authority, mode, evidence, and redaction invariants; and
- Ground Control IMPLEMENTS/TESTS or DOCUMENTS traceability links appropriate
  to the artifact.

Issue #77 satisfies the design requirement by publishing ADR-067 and this
formal spec. Child issues #204 through #208 provided executable SDL syntax,
schema, fixture, runtime emission, and conformance implementation.
