---
id: DSL-142
title: "Participant-Directed Inject Binding And Delivery"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 3
created_at: 2026-07-15T05:45:06.862070Z
updated_at: 2026-10-23T00:00:00Z
---

<a id="dsl-142--participant-directed-inject-binding-and-delivery"></a>

# DSL-142 participant-directed inject binding and delivery

## Statement

The language shall model inject bindings and delivery policies directed at a participant.
It shall keep them distinct from injects directed at the environment.
It shall keep the following facts and meanings intact:

- The identity of the orchestration and the participant named as the recipient.
- What disclosure is based on and what observation is based on.
- What the time and order mean.
- The meaning of an intervention when one applies.
- The evidence that is required for delivery.

If a declaration of direction or intervention can be reused, it shall constrain a permitted control-policy edge.
Each time a delivery is actually applied, it shall bind to these exact facts:

- The identity and revision of the accepted control occurrence.
- Which participant and which episode are bound.
- The typed target and the source controller that acts.
- The scope of authority, the validity that has been evaluated, and the evidence.

Each delivery policy shall have its own identity and revision.
Each control policy shall also have its own identity and revision.
At its own cut, delivery shall check disclosure, time, and flow conditions again.

Each pair of occurrence and binding shall authorize at most one logical delivery.
Retries shall be idempotent.
Repeating an application shall not imply repeated effects in the narrative or environment.
Repeating it shall not imply renewed authority or proof of delivery or observation.

These shall not, by themselves, become participant controllers:

- General injects.
- Bindings that only disclose information.
- Principals that have been authenticated.
The meaning of legacy bindings stays the same.

If participant delivery is composed with a world effect from an external trigger, it shall join the exact occurrence and produced result.
This join shall remain independent of world admission and execution evidence.
Reserving delivery or retrying it shall not re-execute the effect.
No observation shall be inferred from either.
If a world effect was applied, it shall stay applied even if delivery fails.
When delivery is required, composed success and dependent progress shall be withheld until delivery is independently evidenced.

An external occurrence with no schedule shall require a versioned delivery join that is explicitly supported.
That join shall not invent legacy narrative anchors or relax those that already exist.

## Rationale

DSL-111 models orchestration injects and timelines.
It does not define which participant is addressed, governed disclosure, or receipts for delivery.
It does not define the boundary between environment effects and participant input.

Issue #1351 keeps a permission that can be reused distinct from each time it is applied.
It resolves the joins for controller, policy revision, time, and evidence.
It does not make general orchestration a form of participant control.

## Semantic amendment and evidence boundary

[ADR-110](../../decisions/adrs/adr-110-reusable-mixed-control-policies-and-occurrences.md)
and [MC-01–MC-09](../../../specs/formal/participant-semantics/reusable-mixed-control.md)
define the #1351 amendment.
ACTIVE records the accepted contract.
It does not prove that every amended clause has been implemented in code.
The linked code and schemas give evidence for the legacy form with fixed coordinates.
The new tests give evidence for a projection of the design, within stated bounds.

Code that adopts the contract must meet the
[migration contract](../../migration/reusable-mixed-control.md).
Historical readers must meet that contract too.

Issue #1363 adds the rev1 nested `control` binding.
It checks that binding and compiles it.
Issue #1368 adds world/result composition that is explicitly installed and has a schedule.
It has exact joins to reusable control.
It keeps capture independent and local delivery governed.

The supported reader refuses control composition that has no schedule or uses the legacy flat form.
It does not invent anchors or change from one lineage to another.
A local delivery receipt does not prove external acknowledgement.
Nor does it prove observation.
API-424 and planning still refuse unless the exact context of their owner is installed.

[ADR-112](../../decisions/adrs/adr-112-external-inject-triggering-and-execution.md)
and [EI-05](../../../specs/sdl/external-injects.md#ei-05--optional-participant-composition)
add #1353's world-effect/delivery composition boundary.
They keep ADR-110's exact join to accepted control.
The policies stay independent.
The [external-inject compatibility contract](../../explain/sdl/external-inject-compatibility.md) governs how code adopts this change.
The witnesses have stated bounds.
Neither they nor the amendment certify that a live backend executed, delivered, or observed anything.

## Traceability

- IMPLEMENTS → SPEC `specs/sdl/external-injects.md` (Defines the exact delivery join for a world occurrence and result. Does not claim runtime conformance.)
- IMPLEMENTS → GITHUB_ISSUE `1353` (Defines the semantic boundary between external world effects and participant delivery.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/adrs/adr-112-external-inject-triggering-and-execution.md` (Records the execution decision accepted on merge.)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/external-inject-compatibility.md` (Defines versioned unscheduled joins and keeps historical meaning intact.)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/external-inject-cases.md` (Keeps effect, delivery, and observation outcomes independent.)
- TESTS → TEST `implementations/python/tests/test_issue_1353_external_inject_design.py` (Tests a bounded projection of delivery reservation and composition. Does not realize delivery.)
- TESTS → TEST `implementations/python/tests/test_issue_1313_workflow_policy.py` (Tests the permission boundary of the finalizer for merged delivery.)
- TESTS → TEST `implementations/python/tests/test_release_workflows.py` (Tests the job token scope and event classes for the merged delivery finalizer.)

- IMPLEMENTS → SPEC `specs/formal/participant-semantics/reusable-mixed-control.md` (Defines the exact control-application/delivery amendment. Does not claim runtime conformance.)
- IMPLEMENTS → GITHUB_ISSUE `1351` (Records the semantic decision and canonical requirement amendment.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/adrs/adr-110-reusable-mixed-control-policies-and-occurrences.md` (Records the policy/occurrence decision accepted on merge.)
- DOCUMENTS → DOCUMENTATION `docs/migration/reusable-mixed-control.md` (States rules for producers, readers, and historical meaning.)
- DOCUMENTS → DOCUMENTATION `docs/research/reusable-mixed-control/cases.md` (Shows worked cycles with bounded evidence claims.)
- TESTS → TEST `implementations/python/tests/test_issue_1351_mixed_control_design.py` (Tests a bounded exact control/delivery join projection. Does not realize delivery.)

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/composition/__init__.py` (Rewrites composition references for DSL-142.)
- DOCUMENTS → GITHUB_ISSUE `794` (Assesses and designs formal participant I/O control, with information-flow and bisimulation semantics.)
- DOCUMENTS → DOCUMENTATION `docs/research/participant-io-control/requirement-disposition.md` (Records how issue #794 treats participant information-flow/control requirements.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/participant_inject_delivery.py` (Defines the authoring model for participant inject delivery in DSL-142.)
- IMPLEMENTS → GITHUB_ISSUE `797` (DSL-142 — Participant-Directed Inject Binding And Delivery)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/participant_behavior_specification.py` (Defines the participant behavior delivery relation for DSL-142.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/compiler/participant_inject_deliveries.py` (Compiles typed participant delivery metadata for DSL-142.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/validator/_participant_inject_deliveries.py` (Checks semantic admission for DSL-142 and fails closed on invalid input.)
- IMPLEMENTS → SPEC `specs/sdl/sections.md` (Defines the normative SDL section contract for DSL-142.)
- IMPLEMENTS → SPEC `specs/sdl/references.md` (Defines the normative delivery reference semantics for DSL-142.)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json` (Defines the governed authoring schema for DSL-142.)
- TESTS → TEST `implementations/python/tests/test_dsl_142_participant_inject_delivery.py` (Tests participant inject delivery for DSL-142.)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/instantiated-scenario-v1.json` (Defines the governed instantiated scenario schema for DSL-142.)
- TESTS → TEST `implementations/python/tests/test_sdl_catalog_parity.py` (Checks SDL catalog parity for DSL-142.)

- IMPLEMENTS → GITHUB_ISSUE `1363` (Defines the rev1 directed-delivery control binding. Does not claim executable adoption.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/validator/_participant_inject_delivery_control.py` (Checks rev1 delivery bindings.)
- TESTS → TEST `implementations/python/tests/test_issue_1363_delivery_and_admission.py` (Tests rev1 delivery bindings and the cases that must be refused.)
- TESTS → TEST `implementations/python/tests/test_issue_1363_schema_parity.py` (Checks that published schemas agree on control-block exclusivity.)
- TESTS → TEST `implementations/python/tests/test_issue_1363_identity_integration.py` (Tests unknown control references, disclosure basis, required runtime projection, and nested editor references.)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/inject-occurrence-correlation-v1.json` (Publishes the schema for `inject-occurrence-correlation-v1`.)

- IMPLEMENTS → GITHUB_ISSUE `1368` (Installs the supported scheduled composition of world effects and participant delivery.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/participant_inject_application.py` (Composes participant delivery through the existing crossing transaction owner.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/participant_inject_control.py` (Joins the exact accepted control. Uses the API-409 fold owner and the owner of the live cut.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/participant_inject_delivery.py` (Projects trusted results for the DSL-142 and ADR-112 composition boundary.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/participant_inject_temporal.py` (Keeps delivery windows separate from logical control order.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/inject_capture.py` (Observes post-effect state through the existing lifecycle. Makes no rollback claim.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/inject_schedule.py` (Checks fixed-schedule admission with compiler identities and the shared clock.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/inject_claims.py` (Keeps occurrence identity and order invariants inside existing store transactions.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/participant_control_effects.py` (Dispatches governed effects through operation owners admitted separately.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/participant_crossing_egress.py` (Mediates how participant retrieval is serialized. Does this atomically under RUN-319.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/participant_inject_application.py` (Defines exact optional participant composition for an already settled world inject.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/participant_control_resolution.py` (Supplies trusted non-wire context for modular participant control checks.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/mixed_control_admission.py` (Requires explicit installed-owner admission for rev1 mixed-control planning.)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/participant-inject-application-v1.json` (Defines how a caller selects delivery. The runtime resolves and authorizes each join on its own.)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/participant-inject-delivery-v1.json` (Carries content projected by its owner with explicit encoding. Does not implicitly copy world evidence.)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/participant-inject-delivery-receipt-v1.json` (Carries the durable delivery operation identity and its governed local result.)
- TESTS → TEST `implementations/python/tests/test_issue_1368_inject_delivery.py` (Tests public directed-inject joins. Keeps world and control outcomes independent.)
- TESTS → TEST `implementations/python/tests/test_issue_1368_inject_delivery_http.py` (Tests strict authenticated ingress for optional participant inject composition.)
- TESTS → TEST `implementations/python/tests/test_issue_1368_delivery_contracts.py` (Tests shape and context checks on published application and delivery carriers.)
- TESTS → TEST `implementations/python/tests/test_issue_1368_control_inject_owner.py` (Tests that API-424 resolves the canonical coordinates on its own, without trusting claims from a provider.)
- DOCUMENTS → DOCUMENTATION `docs/public/guides/external-injects.md` (Explains how to execute an externally triggered inject and retain its checked world-effect result.)
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/inject-occurrence-contracts.md` (Explains the inject trigger, occurrence, and readback contracts and their claim limits.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1368-directed-inject-occurrence-preflight.md` (Records design guidance for issue #1368. Does not certify runtime conformance.)

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/associated_artifacts.py` (Binds each artifact in the set to its canonical identity and checks its bytes within bounds.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/_inject_occurrence_exports.py` (Exports claims about inject triggers, occurrences, and readback. It does not execute them.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/inject_occurrence_schema.py` (Publishes inject schemas and binds them to semantic checks.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/planner/core.py` (Compares the runtime model with a snapshot. Reconciles them in the planning pipeline.)
- TESTS → TEST `implementations/python/tests/participant_inject_runtime_fixtures.py` (Provides an executing world owner and an independent disclosure owner for tests.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/observation_lifecycle.py` (Keeps mandatory capture independent when an optional selector fails.)

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/observation_demand.py` (Defines scoped observation and reporting-demand contracts.)

- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-delivery-invocation-request-v1.json` (Composes participant delivery tools under runtime ownership for issue #1829.)
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-delivery-invocation-context-v1.json` (Composes participant delivery tools under runtime ownership for issue #1829.)
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-delivery-invocation-outcome-v1.json` (Composes participant delivery tools under runtime ownership for issue #1829.)

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/artifact_bytes.py` (Checks artifact size and checksum through bounded reads.)
