<!-- vale RAES.HeadingCase = NO -->
# Participant Backend-facing contracts

This document is the issue #76 formal design artifact for the joint
backend-facing participant contract surface:

<!-- vale RAES.HeadingCase = YES -->

- `API-405` - Participant Capability Declaration (ACTIVE; ratified here)
- `API-406` - Backend-Facing Participant Plain-Data Contracts
- `API-407` - Participant Feature Support And Constraint Declaration
- `API-408` - Participant Observation And Retrieval Contracts
- `API-411` - Participant Outcome Reporting Contracts

It is governed by ADR-060. Field *meanings* are defined by
`specs/formal/participant-semantics/` (ADR-022) and
`specs/formal/participant-runtime/` (ADR-054); this document binds shapes,
requiredness, and vocabularies. The research basis is
`docs/research/participant-backend-contracts/`.

Scope: this design publishes contract shapes. Runtime emission, endpoint
wiring, semantic validation beyond shape and vocabulary, conformance
execution, and tests against live traces belong to the per-UID implementation
issues (#200-#203). A schema published here is a settled shape, not a claim
that any backend produces it.

## Shared base envelope

Every `participant-runtime` carrier embeds one shared base envelope, defined once with the ADR-054 `BaseEnvelope` fields:

- Identity: `event_id`, `schema_name`, `schema_version`, `event_type`, `extension_policy`.
- Optional classification and status: `event_classification`, `source_status`.
  They are nullable only under the participant-runtime `ClassificationClaim` rule.
- Scope: `participant_address`, `episode_id`, `sequence_number`.
  They are null only for run-scoped records.
- Distinct timestamps: `occurred_at`, `recorded_at`, `ingested_at`, with `clock_authority` and `temporal_context`.
- Ordering: `ordering_basis` from the closed `OrderingBasis` vocabulary, `logical_order_ref`, `predecessor_event_refs`.
- Actors and sources: `actor_ref`, `producer_ref`, `source_system_ref`, `source_record_ref`, `source_raw_ref`, `source_pipeline`, `raw_data_integrity`.
- Confidence, provenance, and evidence references.
- Marking: `marking_definition_refs`, `object_marking_refs`, `markings`, `granular_markings`, `redaction_policy_ref`, `authorization_scope`.

No carrier defines local identity, versioning, marking, or extension
semantics. All models are closed-world: unknown fields are rejected.

<!-- vale RAES.HeadingCase = NO -->
## API-406 - plain-data carriers

| Contract id | Carries | Spec basis |
| --- | --- | --- |
| `participant-lifecycle-event-v1` | Action attempts and lifecycle boundary records: phase, phase realization, admission disposition, action/contract/command refs, and actor provenance. Also action-validity basis, shared-state read/write refs, attribution-edge refs, outcome-interpretation refs, mapping loss (+ detail) | ADR-054 `LifecycleEnvelope`; SEM-208/211/212/215 |
| `participant-observation-envelope-v1` | Participant-visible observations: visibility projection, information guarantee, declared delivery point (`delivery_basis`, `delivery_point_ref`, `delivered_at`), evidence-scoped hidden/centralized state refs, loss descriptor, stochastic context, reconstruction refs | ADR-054 `ObservationEnvelope`; SEM-210 |
| `participant-shared-state-record-v1` | State-change reports: state address/scope/kind, revision, digest, predecessor revisions, conflict policy, visibility projection basis, provenance, value ref, embedded access records | ADR-054 `SharedStateRecord` + `SharedStateAccess`; RUN-307 |

<!-- vale RAES.HeadingCase = YES -->

State snapshots and histories are already carried by `runtime-snapshot-v1`,
`participant-episode-state-envelope-v1`, and the participant episode/behavior history event streams.
Those carriers are ratified as the `API-406` snapshot
and history surface and are unchanged by this design. Operation records, step
signals, interaction contexts, joint actions, and time-management contexts
remain ADR-054 surfaces owned by the `RUN-30x` implementation issues.
The carriers above reference them and do not absorb them.

All enumerated fields use the closed vocabularies of the participant-runtime
spec exactly: `LifecyclePhase`, `PhaseRealization`, `AdmissionDisposition`,
`InformationGuarantee`, `OrderingBasis`, `ConflictPolicy`, `MappingLoss`,
`DeliveryBasis`. Divergence between a schema enum and the spec vocabulary is
a defect (PRT-19).

Invariants the carriers must keep expressible — and whose violation must not
be expressible as valid data:

- hidden world truth, scoring state, and centralized-training state appear
  only as evidence-scoped references, never as participant-visible payload
  (I2, SEM-210);
- values travel by reference or digest; credentials, prompts, hidden answer
  keys, and raw command output never appear inline (runtime-spec marking
  rules);
- a below-`exact` claim path always exists: every vocabulary carries its
  `unknown`/`unsupported` downgrades.

<!-- vale RAES.HeadingCase = NO -->
## API-405 - capability declaration (ratified)

The `backend-manifest/v2` `capabilities.participant_runtime` block shipped by
PR #405 is the participant capability declaration surface.
It has governed participant roles, behavior features, and interaction features from `controlled-vocabularies-v1`.
It also has the `x-<owner>:<term>` governed extension rule,
and the term-level evidence criteria in
`raes_backend_protocols.capabilities.PARTICIPANT_RUNTIME_CAPABILITY_REQUIRED_CONTRACTS`.
This design ratifies that surface without amendment. See the API-405 section
of `specs/formal/runtime-contracts/README.md`.

<!-- vale RAES.HeadingCase = YES -->

### Portable autonomous execution services

Issue #898 extends only the `autonomous_execution` portion of the ratified
participant capability block. Autonomous support now includes relational
`execution_bindings`, the complete generation-fenced lifecycle action set,
bounded-concurrency support, and finite service/action capacity. The three
published carriers are:

| Contract id | Carries |
| --- | --- |
| `participant-execution-binding-v1` | Exact action contract, native target-service addresses, selected implementation, constraints/evidence, and finite execution policy |
| `participant-execution-control-v1` | Expected-generation `start`, `pause`, `resume`, bounded `drain`, `reset`, and `teardown` request |
| `participant-execution-service-state-v1` | Lifecycle, generation, health, readiness, admission/capacity, quiescence/resource release, shared-time provenance, pacing deviations, and evidence |

Control mutations reuse `operation-receipt-v1` and `operation-status-v1`; state
is embedded in `runtime-snapshot-v1.participant_execution_services`. These
carriers do not merge participant episode lifecycle, scheduler continuation,
or shared-clock state. Conditional live conformance is required because
schema-valid declarations cannot establish native action behavior. The shared
runtime does not manufacture lifecycle transitions.
A backend-owned control operation must coordinate those incumbent surfaces.
Changed typed
readback plus new evidence must validate each successful operation.

<!-- vale RAES.HeadingCase = NO -->
## API-407 - feature support and constraint declaration

`capabilities.participant_runtime.feature_support` is a list of per-feature
support declarations:

<!-- vale RAES.HeadingCase = YES -->

```text
ParticipantFeatureSupport =
  feature
  support_level
  constraint_refs
  limitation_refs
  disclosure_refs
  evidence_refs
```

Rules:

- `feature` resolves to a governed behavior or interaction feature term, or a
  governed `x-<owner>:<term>` extension.
- `support_level` uses the ADR-054 guarantee-strength scale —
  `unsupported < disclosed_weak < bounded < exact` — published as the
  `participant-runtime-feature-support-levels` controlled vocabulary. No
  second support vocabulary exists.
- Absence of an entry makes no strength claim; it neither implies `exact` nor
  counts as `not_applicable`. Consumers needing a strength claim require an
  entry.
- A feature listed in the API-405 supported lists must not be declared
  `unsupported`; the contradiction fails validation.
- Any `support_level` below `exact` requires at least one disclosure
  reference; `constraint_refs` carry the constraint statements for
  `constrained`/partial realizations.
- Feature-support declarations cover the participant feature surface only.
  SEM-218 explicitness/realization declarations cover cross-domain
  realization handling; the manifest carries both, and they are never merged
  or inferred from one another.
- Evidence-required features include the six participant-policy features,
  `participant_predicate_opacity`, and the five issue #1004 adversarial-control
  apparatus/backend terms below. A positive declaration requires evidence;
  bounded support also requires constraints, limitations, and disclosures plus
  every contract in that feature's required-contract map. Opacity and the five
  adversarial-control terms are not policy operations and are deliberately
  absent from `PARTICIPANT_RUNTIME_POLICY_FEATURES`: they carry the full
  evidence discipline without claiming runtime enforcement, which the RUN-319
  final-sink boundary owns.

### Effective mixed support (issue #1355)

For a mixed participant action or staged transfer, a manifest strength entry is a declaration.
Join it with admitted provider-local feature and time capabilities, the exact profile edge or transition, and current authority and final-sink policy.
Installed executable services are also required.
The bridge, mapper, time coordinator, and destination or participant readback must execute their named obligations under the owning operation.

A support entry, service method, mapping reference, timestamp, or backend success flag alone establishes no delivery, observation, governed order, or native handoff.
Missing bindings or contradictory pre-effect support cause refusal before an external effect.
Missing post-effect readback leaves the operation indeterminate, without a claim about the unconfirmed stage.

The existing four support levels and separate constraint, limitation,
disclosure, and evidence references retain their meanings. A weaker admitted
mapping records its authorized loss and evidence only after correlated execution.
Unknown or partial effects use the shared operation lifecycle,
not a new manifest support level. Shared time capabilities govern the named
clock mapping and comparison without requiring one physical clock or a
physical-OT timing guarantee. Installed bindings are trusted runtime inputs
against the sealed `sem-234/rev1` profile; this rule adds no manifest field,
support vocabulary term, or published carrier revision.

### Published mixed-backend execution contracts (issue #1371)

`mixed-backend-execution-binding-v1` is the closed plain-data form of one
installed binding for one admitted edge or component-changing transition.
`mixed-backend-stage-report-v1` carries one time-grant, execution, delivery,
observation, handoff, or owner-readback fact for one invocation of the
[backend operation protocol](backend-operation-supervision.md). Rules:

- A backend may list both contract IDs in `supported_contract_versions`. The
  listing is an opt-in declaration, not effective support. It adds no feature
  term or support level, and it does not replace the joins above.
- Exactly one binding exists for each edge active in an admitted phase and for
  each transition that replaces exactly one component with another. Missing,
  foreign, duplicate, or contradictory bindings refuse the whole set, as do an
  ungoverned edge order and any other component change.
- An edge binding uses operation kind `participant-crossing`. Its effect owner
  is the destination provider's action allocation for the bound address,
  active in at least one phase of the edge. Its `compiled-identity`
  transformation preserves the authorized action address. Its bridge
  reference equals the edge's routing reference, and its time coordinates,
  temporal coupling, mapping loss, participant, audience, and evidence
  references equal the admitted edge.
- A handoff binding uses operation kind `composition-phase`. It names the
  leaving and joining components and their native ownership references, and
  its clocks and mapping resolve in the trusted time model.
- Each role in one binding has its own service. No two of the bridge or
  transfer service, the coordinator, and the readers share a service reference or a digest.
  Thus a binding that pins one service to two roles is invalid.
- A shared request commits to one binding through its content-bound `command`,
  is addressed to the pinned bridge or transfer service, and uses the
  binding's operation kind. The binding reference digest and each stage-report
  citation digest are SHA-256 over RFC 8785 canonical JSON of the complete validated model.
  The model includes materialized defaults and null values.
- Stage reports repeat the invocation binding and request digest and report
  each stage at most once. A report's `sequence` is its stage's fixed chain
  position: time grant 1, execution or handoff 2, delivery or owner readback
  3, and observation 4. Reports are accepted in ascending `sequence`, and a
  stage needs its prerequisite stage. Each stage names its producer, which
  equals the binding's coordinator, bridge, delivery reader, observation
  reader, transfer service, or owner reader for that stage. Execution or
  native transfer needs an `ordered` grant and an accepted acknowledgement.
- The caller resolves the trusted time model under the binding's time-model
  reference and digest. A committed composition state belongs to the
  invocation's run and binding's profile: the request's `run_scope` equals
  `run:<composition_state.run_id>`. It still activates the bound edge, or holds the
  handoff's source component but not its destination component.
- Time-grant coordinates equal the caller's committed time readback for both
  bound clocks. A handoff names the committed composition history head and
  phase revision, and its owner readback is judged against that revision.
- A proposed success or known failure must equal the state that the stages
  and the caller's readbacks establish, and shared evidence cites only
  supplied reports. Success needs a post-invocation time readback in which
  neither bound clock moved backwards; so does a handoff failure. An
  `incomparable` grant with no invocation stage establishes a known failure.
  The [migration note](../../../docs/migration/mixed-backend-execution.md)
  states the complete stage and settlement model.

The validators are pure functions over trusted inputs resolved by the caller.
Passing them does not prove backend truth, installation, conformance, or
runtime adoption, and these rules do not describe the in-process coordinator.

### Adversarial-control apparatus and backend support (issue #1004)

The following governed `participant-runtime-behavior-features` terms let a
backend or experiment apparatus declare bounded adversarial-control posture on
the single existing API-407 `feature_support` surface. Each maps to the exact
backend-facing published contract that carries its realized evidence; SEM-233
relation/profile authoring ids are never smuggled into backend support lists.

| Feature term | Declares | Required contract(s) |
| --- | --- | --- |
| `participant_boundary_flow_resolution` | SEM-233 two-coordinate boundary flow-label resolution and conservative provenance-preserving propagation | `participant-flow-control-relation-v1`, `participant-crossing-occurrence-v1` |
| `participant_final_sink_mediation` | RUN-319 fail-closed exact-cut permit immediately before an OpenRAE-controlled external effect | `participant-flow-control-relation-v1`, `participant-crossing-occurrence-v1` |
| `participant_quarantined_processing` | bounded quarantine of unknown or untrusted source material | `participant-flow-control-relation-v1`, `participant-crossing-occurrence-v1` |
| `participant_processing_role_trust` | trusted/untrusted processing-role declaration bound to controller and authority state | `participant-control-occurrence-v1`, `participant-crossing-occurrence-v1` |
| `participant_monitor_topology` | monitor topology as bounded apparatus evidence | `experiment-evidence-record-v1` |

Each term requires the contract that *owns* its claimed realization.
For flow, final-sink, and quarantine terms, that contract is SEM-233 `participant-flow-control-relation-v1`.
The RUN-319 runtime resolves it at the final sink.
A generic occurrence carrier is insufficient.
Support for `participant-crossing-occurrence-v1` alone cannot establish an effective exact flow or sink claim.
The authored boundary-flow-policy profile stays out of backend support lists.

A declaration is never proof of realization, isolation, monitor independence,
non-collusion, flow propagation, or sink enforcement. Missing, contradictory,
or evidence-free declarations are deny-equivalent; a weakened claim never
retains the stronger effective level without an explicitly authorized downgrade
(policy plus provenance references). Distinct model or process identities are not independence evidence.
A quarantine, gateway, sanitizer, or monitor is never the sole enforcement point.
The RUN-319 final-sink boundary must still permit the exact effect. Backend realization of these terms remains
`not-established` in the ASR-536 evaluation program until conformance evidence
is bound to the exact `sem-233/rev1` profile.

<!-- vale RAES.HeadingCase = NO -->
## API-408 - retrieval projections

Retrieval contracts are read-shapes over recorded carriers — projections,
never a second source of truth. They live in the `control-plane` family:

<!-- vale RAES.HeadingCase = YES -->

| Contract id | Projects | Notes |
| --- | --- | --- |
| `participant-status-view-v1` | Episode state and lifecycle facts for one participant (+ open operation refs) | embeds the scope-projected episode-state shape |
| `participant-history-view-v1` | Episode and behavior history retrieval | carries `completeness` (`complete`/`truncated`/`filtered`) with a required basis when not complete |
| `participant-context-view-v1` | Derived operational context views | reference carrier plus SEM-214 meaning/comparability envelope; see below |

Views are one-participant projections.
`participant_address` and `episode_id` appear exactly once, at view level.
Embedded episode-state and history-event records are scope-projected variants of the recorded contracts, with those fields removed.
Closed-world validation rejects an embedded record that restates scope.
A nested record for another participant or episode is therefore unrepresentable in a valid view payload.

Projected record shapes must match their recorded source contracts field-for-field, apart from the removed scope fields.
A divergence is a defect (PRT-19).

The scope binding is recursive. Behavior events cite recorded semantic records: action results and their precondition results, attribution edges, and outcome interpretations.
These records legitimately carry their own
`participant_address`/`episode_id` because they are recorded contracts, not
view projections. A valid history view requires every such nested scope field
to equal the view scope.
A one-participant view cannot smuggle another
participant's or episode's records through nested semantic payloads. This is
a semantic-gate obligation (model-level validation with negative tests), not
a schema-shape rule.

Rules:

- every view names its `source_snapshot_ref`, `visibility_projection_ref`,
  and marking surface; visibility projection and marking/redaction
  enforcement run before publication (deny-first intersection per the
  participant-runtime spec);
- views carry no retrieval-only state: every field is derivable from recorded
  contracts;
- `participant-context-view-v1` carries the governed `view_ref`, the
  `derived_from_refs` provenance, an optional `payload_ref`, and the SEM-214
  meaning/comparability envelope. A context view must declare its `meaning_ref`, participant-local scope, audience scope, and observation point.
  It must also declare consumed source layers, transformation rule, evidence/provenance basis,
  semantic limitations, and comparability class/basis. Hidden/global source
  layers, future-state sources, participant-local state presented as
  audience-neutral, and weakened backend comparability claims without a
  disclosure are invalid;
- endpoint binding, authentication, role checks, request limits, audit
  recording, and error envelopes reuse the existing control-plane contract
  (API-403/404) and are implementation scope (#202).

<!-- vale RAES.HeadingCase = NO -->
## API-411 - outcome reports

`participant-outcome-report-v1` is a SEM-215 interpretation record:

<!-- vale RAES.HeadingCase = YES -->

```text
ParticipantOutcomeReport =
  BaseEnvelope
  outcome_id
  interpretation_rule_ref
  outcome_sources       # >= 1 of {source_kind: action_result |
                        #   episode_status | evidence, source_ref}
  state_relationships   # {relationship_kind: scenario_state |
                        #   workflow_state | objective_window |
                        #   evaluation_input, target_ref,
                        #   relationship_basis: declared | interpretation_rule}
```

Rules:

- every outcome grounds in its sources: an action result, a terminal
  participant-episode status, or evidence — matching the SEM-215 grounding
  discipline;
- the interpretation rule is named, always;
- relationships to scenario, workflow, objective, and evaluation state are
  explicit references with a declared basis; the report asserts the
  relationship, not the downstream result;
- the carrier has no score, reward, or objective-success field. Reward and
  return remain ADR-054 step signals; objective and evaluation results remain
  their own surfaces (I10).

## Publication, generation, and authority obligations

- Carriers are generated from contract models (`raes_contracts`) into
  `contracts/schemas/participant-runtime/` and
  `contracts/schemas/control-plane/`; generated output is never hand-edited.
- `implementations/tooling/go/cmd/contractgen/main.go` routes the family explicitly; no
  contract id reaches a directory by fallthrough.
- Every contract id is registered in `schema_bundle()`,
  `contracts/schema-publication-manifest.json`, and — where claimable by a
  backend — `BACKEND_SUPPORTED_CONTRACT_IDS`. Re-binding the API-405
  term-level evidence sets to the new carriers is #201 scope.
- Every contract id has at least one valid and one invalid fixture under
  `contracts/fixtures/`.
- New declarable terms enter through `controlled-vocabularies-v1` (ADR-012);
  this design adds `participant-runtime-feature-support-levels`.

<!-- vale RAES.HeadingCase = NO -->
## conformance obligations for #200-#203

For their requirement's carriers, the per-UID implementation issues must:

<!-- vale RAES.HeadingCase = YES -->

- Emit carriers at the ADR-054 boundary points.
- Apply semantic validation, not shape checks alone.
- Bind the API-405/407 evidence criteria to the carriers.
- Add negative fixtures for the PRT probe rows.
- Prove the I2/I10/marking invariants with leakage and separation tests.

This document stops at the shape boundary.
