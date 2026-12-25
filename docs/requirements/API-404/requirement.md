---
id: API-404
title: "Secure, Durable, And Idempotent Control-Plane Semantics"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 1
created_at: 2026-04-03T05:55:58.825305Z
updated_at: 2026-10-21T00:00:00Z
---

<a id="api-404--secure-durable-and-idempotent-control-plane-semantics"></a>

# API-404 secure, durable, and idempotent control-plane semantics

## Statement

The runtime control plane shall expose only explicitly selected operating profiles.
It shall meet the applicable stable clauses below.
A profile makes no guarantee outside its matrix row.

## Contract clauses

<a id="api-404-c1--common-in-process-control"></a>

### API-404-C1 common in-process control

P0, P1, and P2 shall do all of these:

- Preserve typed actor provenance.
- Authorize every mutation and disclosure.
- Isolate one target and run.
- Scope idempotency to the actor and operation context.
- Validate admitted state.
- Compare revisions before snapshot writes.
- Route mutations through one authority.
- Commit terminal operation state and its operational audit atomically.

The runtime guarantee identifiers are `in-process-safety`, `actor-scoped-idempotency`,
`target-run-isolation`, `revision-cas`, and `atomic-audit`.

P0 receives its actor identity from the trusted embedder.
P0 process loss discards operation state, idempotency records, and audit evidence held by the composition.
P0 does not provide durability, restart recovery, or retained deduplication across process loss.

For P0/P1 SDK use, the host application owns authentication for callers at its participant-facing interface.
It also owns entitlement and result release there.
Direct method calls have no P2 transport authentication.
`get_snapshot()` returns the full snapshot without a caller identity.
Participant retrieval accepts optional identity context.

The host keeps the control-plane object and store private.
It binds a participant request to target/run, participant, exact episode, audience, and operation.
It releases only a permitted governed projection after a configured API-423/RUN-319 crossing.
The current legacy no-resolver retrieval path can return a view without that crossing.
The host must reject that path when serving participants.
Local hosts need no organizational account model.

<a id="api-404-c2--durable-local-control"></a>

### API-404-C2 durable local control

P1 and P2 shall add all of these:

- Crash-consistent authoritative state.
- Retained idempotency claims.
- Exclusive owner-lease admission.
- Strict persisted carriers.
- Startup classification without automatic effect replay.

The runtime guarantee identifiers are `durable-state`, `retained-idempotency`,
`lease-admission`, and `startup-reconciliation`.

Durability and a retained idempotency claim shall not authorize another invocation, continuation, termination, or new trial.
Admitted authored requirements and the existing workflow, time, and trial authorities still govern these choices.
An unsupported or refused required guarantee shall not be weakened.

<a id="api-404-c3--served-transport-control"></a>

### API-404-C3 served transport control

P2 shall use an explicitly selected P1 core.
It shall add all of these:

- Bounded authenticated HTTP admission.
- Actor-bound disclosure.
- Owner-serialized mutation.
- Revision-bearing reads.

The runtime guarantee identifiers are `authenticated-transport`, `actor-bound-disclosure`,
`owner-serialized-mutation`, and `revision-carrying-reads`.
Only P2 authenticates transport callers.
P0 and P1 rely on their trusted embedders.

Every served P2 route shall declare exactly one transport authority:

- A value-free GET-only public probe.
- A GET-only administrative read.
- An administrative mutation or operator resolution that uses a state-changing method.

P2 composition shall fail when any other route is registered.
A served app shall refuse startup and every request if its routes differ from the composed set.
It shall also refuse if its middleware, exception handlers, or dependency overrides differ from that set.
Every P2 response shall carry `Cache-Control: no-store`.
This includes errors and idempotent readback.

Transport-admission refusals shall not reveal why admission failed.
No refusal shall tell a caller whether an operation exists outside that caller's authority.

P2 identities are deployment-configured bearer tokens or verified proxy identities.
They are not RAES-issued participant credentials.
A host may use one as a service identity.
Read-role admission to an API-408 participant projection also permits full snapshot and operational reads.
The participant/audience binding for governed projection is not a route-wide read restriction.

The host keeps its P2 identity private.
It binds its participant-facing caller to target/run, participant, exact episode, audience, and permitted operation.
It checks the returned view before release.
P2 checks the configured identity's target and role.
With a resolver, it also checks the governed crossing.

P2 does not authorize the host's end user.
It does not reject the legacy no-resolver path solely because the result will be participant-facing.
The host must not release raw control-plane outputs as participant views.
This covers snapshot, operation, history, event, error, and cached outputs.

An organizational host such as BigRAE keeps responsibility for organizational identity and policy.
This interpretation adds no P2 profile guarantee or SDL participant role.

<a id="api-404-c4--excluded-stronger-claims"></a>

### API-404-C4 excluded stronger claims

P0, P1, and P2 shall not imply any of these:

- High availability or multitenancy.
- Multi-owner coordination.
- Exactly-once backend effects.
- TLS or proxy deployment correctness.
- Universal recovery proof.

P3 is unavailable and satisfies no API-404 clause.
A future ADR and formal model are required for these concerns:

- Coordination and fencing.
- Scheduling and cache coherence.
- Partition behavior and tenant isolation.

## Profile-to-clause matrix

| Profile | Required clauses | Guarantee identifiers | Explicit boundaries |
| --- | --- | --- | --- |
| P0 | `API-404-C1` | `in-process-safety`, `actor-scoped-idempotency`, `target-run-isolation`, `revision-cas`, `atomic-audit` | Process-lifetime state only; no durability, restart recovery, retained deduplication after loss, or authenticated transport. |
| P1 | `API-404-C1`, `API-404-C2` | `in-process-safety`, `actor-scoped-idempotency`, `target-run-isolation`, `revision-cas`, `atomic-audit`, `durable-state`, `retained-idempotency`, `lease-admission`, `startup-reconciliation` | Trusted-embedder identity; no authenticated transport, multi-owner operation, or exactly-once backend effects. |
| P2 | `API-404-C1`, `API-404-C2`, `API-404-C3` | `in-process-safety`, `actor-scoped-idempotency`, `target-run-isolation`, `revision-cas`, `atomic-audit`, `durable-state`, `retained-idempotency`, `lease-admission`, `startup-reconciliation`, `authenticated-transport`, `actor-bound-disclosure`, `owner-serialized-mutation`, `revision-carrying-reads` | One P1 owner and one target/run scope; TLS, proxy correctness, high availability, and multitenancy remain deployment or future-profile duties. |
| P3 | none | none | Unavailable; no guarantee or implementation claim. |

## Rationale

The control-plane implementations provide cumulative operating profiles.
They do not provide one universal durability and transport contract.
Stable clause IDs keep requirement traceability aligned with the profile catalog owned by the runtime.
They distinguish identity from a trusted embedder, local control that persists across crashes, and served admission that authenticates callers.
ADR-104 and the FM3 model define the architecture.
Landed code and automated tests provide implementation evidence.

## Supervision interpretation and fulfillment boundary

The [ADR-104 supervision supplement](../../../specs/formal/runtime-control-plane/supervision.md)
defines the design interpretation adopted by issue #1348.
C1 gives one authority the job of serializing state mutation.
It does not require the supervision permit to be held through external execution.
These facts remain distinct:

- Cancellation request.
- Backend acceptance or refusal.
- Established cessation.
- Terminal operation outcome.
- Independent cleanup.

Atomic state publication and local CAS do not prove external fencing.
C2 classifies state at startup.
That classification does not permit replay or resumption on its own.
C3 also constrains the designed supervisory path through its bounded authenticated admission.
C4's nonclaims still apply, including unavailable P3.

The existing profile matrix is unchanged.
API-404 remains ACTIVE for those implemented clauses.
Issue #1362 installs these features:

- Bounded native phase execution.
- Retained invocation and control facts.
- Supervision admitted on its own.
- The selected adapter composition for Temporal/PostgreSQL, which is optional.

The supplement and finite model remain design evidence.
The installed tests cover the boundaries of the concrete runtime.
These changes do not certify backend interruption, general continuation, external fencing, or P3.
The [operator guide](../../public/guides/supervised-execution.md) states which policy choices are supported.
It describes recovery and the limits of each composition.

## Traceability

- TESTS → TEST `implementations/tooling/go/cmd/crossingcheck/mapping_test.go`
- IMPLEMENTS → GITHUB_ISSUE `972` (Rejects v2 callback output safely while mapping runtime crossings.)



- IMPLEMENTS → CODE_FILE `.github/workflows/canonical-verification.yml` (API-404-C2: Covers execution backed by a service and its ledger in the canonical verification graph.)

- DOCUMENTS → GITHUB_ISSUE `1362` (Runs supervised execution outside state admission.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1362-supervised-execution-preflight.md` (Records the accepted architecture and rules for its implementation.)
- DOCUMENTS → DOCUMENTATION `docs/public/guides/supervised-execution.md` (API-404-C4: States supported compositions, policy limits, and nonclaims explicitly.)
- TESTS → TEST `implementations/go/contract/admission/account_projection_test.go`

- DOCUMENTS → GITHUB_ISSUE `1359` (Enforces the accepted trust boundary of the runtime API.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1359-runtime-api-trust-boundary-preflight.md` (Defines P2 enforcement for administrators only and the route authority matrix.)
- DOCUMENTS → DOCUMENTATION `docs/public/guides/control-plane.md` (Explains P2 deployment and the duties of its host.)

- DOCUMENTS → GITHUB_ISSUE `1356` (Defines the trust boundary for control-plane and participant access.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1356-control-plane-participant-access-preflight.md` (Records the accepted exposure model and route authority matrix. Sets deployment and crossing rules.)

- DOCUMENTS → GITHUB_ISSUE `1350` (Selects the execution architecture. Makes no new executable profile claim.)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-113-reusable-execution-machinery.md` (Reuses machinery and retains RAE authority and deployment boundaries.)
- DOCUMENTS → DOCUMENTATION `docs/research/execution-architecture/execution-protocol.md` (Designs ledger/engine reconciliation and worker authorization within scope. Recovers ownership conservatively.)
- DOCUMENTS → DOCUMENTATION `docs/research/execution-architecture/authored-retry-policy.md` (Defines contextual author failure/retry policy and defaults within scope. Keeps fresh trials distinct. Public support requires implementation.)
- DOCUMENTS → DOCUMENTATION `docs/research/execution-architecture/experiment-report.md` (Records bounded observations of the mechanism. Does not establish distributed conformance.)

- DOCUMENTS → GITHUB_ISSUE `1348` (Records the operation supervision decision. Makes no new executable profile claim.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1348-operation-lifecycle-preflight.md` (Sets rules for the supervision architecture.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1348-operation-lifecycle.md` (Records the decision, how it treats requirements, and implementation boundaries.)
- IMPLEMENTS → SPEC `specs/formal/runtime-control-plane/supervision.md` (Explains the design of operation supervision and authored recovery choices.)

- DOCUMENTS → GITHUB_ISSUE `8` (API-404: Secure, Durable, And Idempotent Control-Plane Semantics)
- DOCUMENTS → GITHUB_ISSUE `1151` (design(runtime): define the runtime control-plane architecture)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-104-runtime-control-plane-architecture.md` (ADR-104: Runtime Control-Plane Architecture)
- DOCUMENTS → DOCUMENTATION `docs/research/runtime-control-plane/index.md` (Defines the design set for the runtime control-plane architecture.)
- DOCUMENTS → SPEC `specs/formal/runtime-control-plane/README.md` (Defines the FM3 abstract operation model and invariants for ADR-104.)
- DOCUMENTS → GITHUB_ISSUE `1182` (CP-1: Defines the contract for the lifecycle of an operation.)
- DOCUMENTS → GITHUB_ISSUE `1181` (CP-2: Commits control-plane mutations through one shared path.)
- DOCUMENTS → GITHUB_ISSUE `1179` (CP-3: Reconciles state when the runtime starts.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1179-startup-reconciliation-preflight.md` (CP-3: Defines startup reconciliation classes and the boundaries for observation, authorization, and recovery.)
- IMPLEMENTS → SPEC `contracts/schemas/backend-manifest/backend-manifest-v2.json` (Declares optional recovery-observation capability and supported operation kinds without choosing a backend.)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/runtime/recovery.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/inject.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/manifest_capability_joins.go`
- IMPLEMENTS → CODE_FILE `implementations/go/backend/stub/manifest.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/manifest_models.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/participant_runtime_capabilities.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/backend_manifest_projection.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_support_autonomous.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/runtimestate/shared.go`
- TESTS → TEST `implementations/go/processor/analysis/exploit_test.go`
- TESTS → TEST `implementations/tooling/go/governance/specification_coverage_semantics_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_boundary_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_semantics_test.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/formal_validation_history.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/internal/researchcapture/inventory.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/formal_validation_archive.go`
- DOCUMENTS → GITHUB_ISSUE `1180` (CP-4: Uses compare-and-swap to write snapshot revisions.)
- DOCUMENTS → GITHUB_ISSUE `1183` (CP-5: Admits access to the store through a lease.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1183-store-ownership-lease-preflight.md` (CP-5: Keeps scope immutable. Keeps ownership exclusive. Defines startup boundaries. Defines shutdown boundaries.)
- DOCUMENTS → GITHUB_ISSUE `1092` (CP-6: Uses transactions for the local store.)
- DOCUMENTS → GITHUB_ISSUE `1184` (CP-7: Claims idempotency atomically. Removes authority from the cache.)
- DOCUMENTS → GITHUB_ISSUE `1188` (CP-8: Keeps the served profile aligned with its contract.)
- DOCUMENTS → GITHUB_ISSUE `1187` (CP-9: Tests conformance for crashes and operating profiles.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1187-control-plane-conformance-preflight.md` (CP-9: States the boundaries for profiles, fault evidence, and security.)
- DOCUMENTS → DOCUMENTATION `docs/research/runtime-control-plane/conformance.md` (Runs the suite through one invocation. Maps finite evidence and API-404 checks from clauses to profiles. States profile nonclaims explicitly.)
- TESTS → TEST `implementations/go/contract/admission/observation_normalization_test.go`
- TESTS → TEST `implementations/go/contract/admission/realization_observation_test.go`
- DOCUMENTS → DOCUMENTATION `docs/research/formal-semantic-validation/bundles/retest-v34.json` (Records a replay of retained formal and participant cases against bound CP-9 source. Adds no claim classes.)
- DOCUMENTS → DOCUMENTATION `docs/research/specification-coverage/bundles/raes-standardized-specification-coverage-issue-1187-v34.json` (Records a replay of retained language coverage against bound CP-9 source. Does not claim crash conformance.)
- TESTS → TEST `implementations/go/contract/admission/crossing_context_test.go`
- DOCUMENTS → GITHUB_ISSUE `1189` (CP-10: Declares profiles and lets callers discover their capabilities.)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/runtime-architecture.md` (States profile guarantees and nonclaims. Explains selection and deployment duties.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1189-control-plane-profile-declaration-preflight.md` (CP-10: Defines the composition and capability boundary.)
- DOCUMENTS → DOCUMENTATION `docs/research/formal-semantic-validation/bundles/retest-v35.json` (Records a replay of retained formal and participant cases against bound CP-10 source. Adds no profile claims.)
- DOCUMENTS → DOCUMENTATION `docs/research/specification-coverage/bundles/raes-standardized-specification-coverage-issue-1189-v35.json` (Records a replay of retained language coverage against bound CP-10 source. Makes no profile-composition claim.)
- DOCUMENTS → GITHUB_ISSUE `1185` (CP-11: Updates the requirement defined by API-404.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1185-api-404-profile-alignment-preflight.md` (CP-11: Defines profile and evidence boundaries.)
- TESTS → TEST `implementations/tooling/go/governance/requirement_http_test.go`
- DOCUMENTS → GITHUB_ISSUE `1435` (Maps API-404 clauses to profile evidence. Binds runs on every profile.)
- DOCUMENTS → GITHUB_ISSUE `1186` (CP-12: Gives operators a runbook and tools for recovery.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1186-control-plane-recovery-operations-preflight.md` (CP-12: Defines the boundaries for recovery, maintenance, health, and disclosure.)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/control-plane-operations.md` (Guides operators through recovery, health checks, shutdown, backup, restore, and upgrades.)
- DOCUMENTS → GITHUB_ISSUE `1090` (Authenticates bearer tokens. Binds the target. Fails closed.)
- DOCUMENTS → GITHUB_ISSUE `1091` (Bounds HTTP request admission. Does this before routing.)
- DOCUMENTS → GITHUB_ISSUE `1093` (Offloads HTTP work in process. Keeps a separate rejection-audit slice.)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/operation-receipt-v1.json` (Defines the JSON Schema for operation receipts that acknowledge submission.)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/operation-status-v1.json` (Defines the JSON Schema for durable operation state.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1093-control-plane-offload-preflight.md` (Offloads ASGI work in process. Defines rejection semantics.)
- TESTS → TEST `implementations/go/processor/participant_decision_surface_test.go`
- DOCUMENTS → DOCUMENTATION `docs/public/guides/control-plane.md` (Bounds routes and request size. Explains counting, buffering, disconnects, and server/proxy duties.)
- DOCUMENTS → GITHUB_ISSUE `1092` (Makes the local control plane crash-consistent and limits it explicitly to one process.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1092-local-control-plane-durability-preflight.md` (Defines crash recovery and the supported process topology.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1180-snapshot-revision-cas-preflight.md` (Defines architecture rules and compatibility boundaries for snapshot CAS.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1181-unified-control-plane-mutations-preflight.md` (CP-2: Defines mutation authority, write-ahead claims, atomic terminal cuts, and compatibility boundaries.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1184-atomic-idempotency-claims-preflight.md` (CP-7: Defines boundaries for atomic claims, replay authorization, migration, and cache authority.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1188-served-control-plane-profile-preflight.md` (CP-8: Defines P2 boundaries for identity, authorization, audit, reads, error redaction, and one owner.)
- TESTS → TEST `implementations/go/contract/admission/temporal_assessment_test.go`
- TESTS → TEST `implementations/go/processor/participant_history_replay_test.go`
- TESTS → TEST `implementations/go/processor/planning/prepared_selection_test.go`
- TESTS → TEST `implementations/go/processor/realization/observation_support_test.go`
- TESTS → TEST `implementations/go/processor/participant_decision_exposure_test.go`
- TESTS → TEST `implementations/go/processor/planning/profiles_test.go`
- TESTS → TEST `implementations/go/contract/admission/capability_models_test.go`
- TESTS → TEST `implementations/go/contract/admission/sdl_process_limits_test.go`
- DOCUMENTS → GITHUB_ISSUE `1069` (Commits composed control state through the store authority in ADR-104.)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/control_composition_projection.go`

- IMPLEMENTS → GITHUB_ISSUE `1367` (Executes external injects securely through the shared runtime.)
- DOCUMENTS → DOCUMENTATION `docs/public/guides/external-injects.md` (C1–C4: Describes operating profiles and host duties. States limits on supported realization and recovery.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1367-external-inject-execution-preflight.md` (Records accepted owner boundaries and rules for their implementation.)
- TESTS → TEST `implementations/go/processor/planning/descendants_test.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/associated.go`
- TESTS → TEST `implementations/go/contract/admission/associated_public_test.go`
- TESTS → TEST `implementations/go/contract/admission/associated_test.go`
- TESTS → TEST `implementations/tooling/go/internal/formalmodel/supervision_model_test.go` (Provides a finite abstract model. Does not claim runtime conformance.)
- TESTS → TEST `implementations/tooling/go/internal/formalmodel/supervision_test.go` (Shows bounded counterexamples for supervision and recovery.)
- DOCUMENTS → DOCUMENTATION `docs/research/specification-coverage/captures/capture-5d274941b97b738f9f2b70d0efd0269f131e26694e1712bf4c807b96d5101b71/manifest.json` (Records a fresh bounded witness against bound source. Keeps the retained research claim limits.)
- DOCUMENTS → DOCUMENTATION `docs/research/formal-semantic-validation/captures/capture-a566be978d1c4991f1cba201477c741e49ef98cca9bb6298de1509873538c337/manifest.json` (Records a fresh bounded witness against bound source. Keeps the retained research claim limits.)
- DOCUMENTS → DOCUMENTATION `docs/research/specification-coverage/captures/capture-89feff1317c49aebbc096e7f8cb0a4e2235ea10ae386d15f47e33851b28a742e/manifest.json` (Records a fresh bounded witness after inject contract refactoring. Keeps the retained research claim limits.)
- DOCUMENTS → DOCUMENTATION `docs/research/formal-semantic-validation/captures/capture-7f7166d1912b9a05d105277585776c5e773b17446e0cd8b582a33c079d016eb7/manifest.json` (Records a fresh bounded witness after inject contract refactoring. Keeps the retained research claim limits.)
