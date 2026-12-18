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
P0 does not provide durability. It does not provide restart recovery.
It does not retain deduplication across process loss.

For P0/P1 SDK use, the host application owns authentication for callers at its participant-facing interface.
It also owns entitlement and result release there.
Direct Python methods have no P2 transport authentication.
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
P2 is the only profile that authenticates callers at the transport boundary.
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

- TESTS → TEST `implementations/python/tests/test_issue_972_runtime_mapping.py` (Rejects v2 callback output while keeping the caller safe and the diagnostic durable.)
- TESTS → TEST `implementations/python/tests/test_issue_301_participant_tool_profiles.py` (Keeps refusal for bound action constraints and uses the fixed safe v2 diagnostic.)
- IMPLEMENTS → GITHUB_ISSUE `972` (Rejects v2 callback output safely while mapping runtime crossings.)

- TESTS → TEST `implementations/python/tests/test_issue_1372_review_regressions.py` (C1/C2: Keeps original mixed absence authority. Establishes quiescence for linked resolution and isolates timeouts on optional reads.)

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/mixed_backend_invocation.py` (C1/C2: Keeps original mixed invocation authority. Bounds calls. Retains facts read back.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/mixed_backend_action.py` (C1/C2: Checks native and residual state. Checks replay and the owning history CAS.)
- TESTS → TEST `implementations/python/tests/test_issue_1372_mixed_execution.py` (Keeps supervision responsive. Bounds callbacks. Retains stages durably without replaying effects.)

- IMPLEMENTS → CODE_FILE `.github/workflows/canonical-verification.yml` (`API-404-C2`: Covers execution backed by a service and its ledger in the canonical verification graph.)

- DOCUMENTS → GITHUB_ISSUE `1362` (Runs supervised execution outside state admission.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1362-supervised-execution-preflight.md` (Records the accepted architecture and rules for its implementation.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_supervised_execution.py` (`API-404-C1`/`API-404-C2`: Keeps state cuts short. Confirms native dispatch for one use. Fences atomic settlement.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/operation_invocation_ledger.py` (`API-404-C1`/`API-404-C2`: Keeps invocation and control facts immutable. Does the same for response and exclusion facts.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/operation_transcript_policy.py` (`API-404-C1`/`API-404-C2`: Polls automatically within the budget. Keeps finite history and reserves capacity for operator recovery.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/operation_execution_adapter.py` (`API-404-C1`/`API-404-C3`: Bounds effect, control, and store capacity independently. Drains physical work.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/operation_command_commitment.py` (`API-404-C1`/`API-404-C2`: Keeps exact native command identity private to its owner. Does not persist a credential verifier.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/operation_result_finalization.py` (`API-404-C1`/`API-404-C2`: Finalizes native results and observations within bounds, with prepared atomic payloads.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_supervision.py` (`API-404-C1`/`API-404-C3`: Authorizes stop and controls independently. Binds them to the actor.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/operation_reconciliation.py` (`API-404-C1`/`API-404-C2`: Verifies linked absence resolution without rewriting the parent outcome.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/operation_worker_authority.py` (`API-404-C1`/`API-404-C2`: Checks current worker authority. Grants one use without renewal and fences late responses.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api/_supervision_routes.py` (`API-404-C3`: Seals supervision and worker RPCs. Authenticates them.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_local_invocations.py` (`API-404-C2`: Keeps control/audit cuts, stop, and owner generation durable.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_postgresql.py` (`API-404-C1`/`API-404-C2`: Scopes the ledger to one owner. Keeps database configuration independent.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/operation_temporal.py` (`API-404-C2`: Keeps engine delivery opaque. Keeps it stable. Bounds control delivery separately.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/operation_temporal_worker.py` (`API-404-C1`/`API-404-C2`: Checks current grants. Keeps effect/control activity capacity independent.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/runtime_resource_ownership.py` (`API-404-C1`: Keeps component ownership across stores and direct manager composition.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_resource_ownership.py` (`API-404-C1` active callbacks retain component ownership. Close and reuse remain refused until the callback returns.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/manager_lifecycle.py` (`API-404-C1`: Drains direct managers. Guards component handoff.)
- DOCUMENTS → DOCUMENTATION `docs/public/guides/supervised-execution.md` (`API-404-C4`: States supported compositions, policy limits, and nonclaims explicitly.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_state_authority.py` (`API-404-C1`: Keeps supervision responsive. Retains exclusion and guards callbacks with copied context.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_runtime_supervision.py` (`API-404-C1`/`API-404-C3`: Tests real blocked native calls and stop, cancel, and timeout. Fences late results and retains unresolved drain state.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_bounded_execution.py` (`API-404-C1`: Bounds physical workers and hands off interruptions. Keeps independent control and drain intact.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_invocation_ledger.py` (`API-404-C1`/`API-404-C2`: Reopens strictly. Keeps atomic control facts bound to one use and to the actor.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_provider_execution.py` (`API-404-C1`: Checks exact admission. Checks native outcomes. Covers refusal, controls within scope, and replay.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_reconciliation.py` (`API-404-C1`/`API-404-C2`: Accepting an administrative snapshot cannot discharge unknown effects. Verified linked absence can discharge them.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_distributed_authority.py` (`API-404-C1`/`API-404-C2`: Refuses invocation by foreign or stale workers and duplicate grants.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_supervision_http.py` (`API-404-C3`: Authenticates grants. Binds them to the target. Permits one use. Supports operator stop and marks replies with no-store.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_http_capacity.py` (`API-404-C3`: Keeps ownership of active mutation after caller disconnect. Worker interruptions retain independent control capacity and redact failures.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_lost_ack.py` (`API-404-C2`: An uncertain grant or terminal acknowledgement never grants replay. It does not renew the readback budget.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_commit_authority.py` (`API-404-C1`: Requires the current state writer for terminal publication.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_temporal_worker.py` (`API-404-C1`/`API-404-C2`: Tests a real SDK sandbox and duplicate effect activity. Sanitizes provider failures.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_runtime_imports.py` (`API-404-C1`: Keeps lazy public runtime exports valid in a fresh process. Does not initialize a backend implicitly.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_review_regressions.py` (`API-404-C1`/`API-404-C2`/`API-404-C3`: Tests writer handoff and independent deadline/store capacity. Bounds transient context. Keeps supervision available when admission is blocked.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_control_budget.py` (`API-404-C1`/`API-404-C2`: Keeps the original control allowance across commit, grant delivery, and restart. Expired controls cannot dispatch.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_review_round_two.py` (`API-404-C1`/`API-404-C2`/`API-404-C3`: Capacity refusal settles acceptance. Outer admission keeps one allowance. Blocked archive work stays physically reserved. Observations join protocol settlement.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_command_privacy.py` (`API-404-C1`/`API-404-C2`: Keeps exact command commitments private. Protects native and provider persistence. Refuses changed credentials.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_observation_retention.py` (`API-404-C1`/`API-404-C2`: Polls automatically across local execution and durable reopening. Keeps cancellation, verified reconciliation, and later admission intact. Does not discard consumed authority.)
- TESTS → TEST `implementations/python/tests/test_issue_1362_distributed_integration.py` (`API-404-C2`: Never reissues a consumed grant after process loss of the hosted PostgreSQL ledger.)

- DOCUMENTS → GITHUB_ISSUE `1359` (Enforces the accepted trust boundary of the runtime API.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1359-runtime-api-trust-boundary-preflight.md` (Defines P2 enforcement for administrators only and the route authority matrix.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_security.py` (Defines route transport-authority roles and HTTP methods. Binds subjects without ambiguity. Checks principals, credentials, trust flags, and limits, and fails closed.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api/_auth.py` (Declares one transport authority bound to a method for each served route. Fails closed on route inventory. Seals app composition and hides refusal details.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api/__init__.py` (Enforces the route-authority inventory and composition seal when building the app and middleware stack. Exposes them to the embedder.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api_guards.py` (Applies `Cache-Control: no-store` across the app. Refuses each request if the sealed composition has changed.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api/_operation_routes.py` (Installs no-store and the seal. Redacts the 500 envelope and marks it as not for caching. Checks admission before request errors. Hides resolution refusal as an unknown operation.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api_participant_retrieval.py` (Admits participant views through the shared authority for administrative reads.)
- DOCUMENTS → DOCUMENTATION `docs/public/guides/control-plane.md` (Explains P2 deployment and the duties of its host.)
- TESTS → TEST `implementations/python/tests/test_issue_1359_runtime_api_trust_boundary.py` (Tests route inventory, method binding, and composition sealing at the ASGI boundary. Checks each route, refusal disclosure, governed and legacy views, replay scope, no-store, and configuration.)
- TESTS → TEST `implementations/python/tests/test_issue_1179_startup_reconciliation.py` (Makes HTTP resolution refusal look the same as an unknown operation.)

- DOCUMENTS → GITHUB_ISSUE `1356` (Defines the trust boundary for control-plane and participant access.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1356-control-plane-participant-access-preflight.md` (Records the accepted exposure model and route authority matrix. Sets deployment and crossing rules.)

- DOCUMENTS → GITHUB_ISSUE `1350` (Selects the execution architecture. Makes no new executable profile claim.)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-113-reusable-execution-machinery.md` (Reuses machinery and retains RAE authority and deployment boundaries.)
- DOCUMENTS → DOCUMENTATION `docs/research/execution-architecture/execution-protocol.md` (Designs ledger/engine reconciliation and worker authorization within scope. Recovers ownership conservatively.)
- DOCUMENTS → DOCUMENTATION `docs/research/execution-architecture/authored-retry-policy.md` (Defines contextual author failure/retry policy and defaults within scope. Keeps fresh trials distinct. Public support requires implementation.)
- DOCUMENTS → DOCUMENTATION `docs/research/execution-architecture/experiment-report.md` (Records bounded observations of the mechanism. Does not establish distributed conformance.)
- TESTS → TEST `implementations/python/tests/test_issue_1350_fixture_secret_scan.py` (Checks design-evidence publication by matching retained experiment source hashes to their record. The exact synthetic fixture exception keeps the real scanner detecting other values, paths, and rules in integration. Makes no runtime conformance claim.)

- DOCUMENTS → GITHUB_ISSUE `1348` (Records the operation supervision decision. Makes no new executable profile claim.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1348-operation-lifecycle-preflight.md` (Sets rules for the supervision architecture.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1348-operation-lifecycle.md` (Records the decision, how it treats requirements, and implementation boundaries.)
- IMPLEMENTS → SPEC `specs/formal/runtime-control-plane/supervision.md` (Explains the design of operation supervision and authored recovery choices.)
- TESTS → TEST `implementations/python/tests/operation_supervision_model.py` (Provides a finite abstract model. Does not claim runtime conformance.)
- TESTS → TEST `implementations/python/tests/test_issue_1348_operation_supervision.py` (Shows bounded counterexamples for supervision and recovery.)

- DOCUMENTS → GITHUB_ISSUE `8` (API-404: Secure, Durable, And Idempotent Control-Plane Semantics)
- DOCUMENTS → GITHUB_ISSUE `1151` (design(runtime): define the runtime control-plane architecture)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-104-runtime-control-plane-architecture.md` (ADR-104: Runtime Control-Plane Architecture)
- DOCUMENTS → DOCUMENTATION `docs/research/runtime-control-plane/index.md` (Defines the design set for the runtime control-plane architecture.)
- DOCUMENTS → SPEC `specs/formal/runtime-control-plane/README.md` (Defines the FM3 abstract operation model and invariants for ADR-104.)
- TESTS → TEST `implementations/python/tests/test_issue_1151_runtime_control_plane_design.py` (Checks whether the design set meets the required structure.)
- DOCUMENTS → GITHUB_ISSUE `1182` (CP-1: Defines the contract for the lifecycle of an operation.)
- DOCUMENTS → GITHUB_ISSUE `1181` (CP-2: Commits control-plane mutations through one shared path.)
- DOCUMENTS → GITHUB_ISSUE `1179` (CP-3: Reconciles state when the runtime starts.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1179-startup-reconciliation-preflight.md` (CP-3: Defines startup reconciliation classes and the boundaries for observation, authorization, and recovery.)
- IMPLEMENTS → SPEC `contracts/schemas/backend-manifest/backend-manifest-v2.json` (Declares optional recovery-observation capability and supported operation kinds without choosing a backend.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_backend_protocols/recovery_observation.py` (Defines closed requests and results for recovery classification without values.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_backend_protocols/backend_manifest.py` (Provides access to recovery-observation capability on composed backend manifests.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_backend_protocols/capabilities.py` (Checks recovery-observation capability declarations strictly.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_backend_protocols/manifest.py` (Serializes recovery-observation manifests. Parses them.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/__init__.py` (Exports the recovery capability contract for public use.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/_exports.py` (Lists governed exports for recovery capability.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/manifests.py` (Defines a strict model for the recovery-observation manifest contract.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/runtime_state.py` (Reuses public changed-address checks for recovery observations.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/registry.py` (Checks exact recovery manifest/component presence and signatures.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/registry_target_validation.py` (Checks optional components and recovery-observer targets.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/interaction_dispatch.py` (Composes recovery observers through registered runtime targets.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_recovery.py` (The runtime classifies startup. Makes terminal state atomic. Quarantines work. Links resolution.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api/_auth.py` (Authorizes HTTP resolution for operators only.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api/_operation_routes.py` (Serves linked resolution through an HTTP endpoint with redaction.)
- TESTS → TEST `implementations/python/tests/test_issue_1179_startup_reconciliation.py` (Tests classification and no replay. Checks observers, separate manifests, quarantine, linkage, idempotency, authorization, and redaction.)
- TESTS → TEST `implementations/python/tests/test_issue_989_versioned_evidence.py` (Selects current versioned evidence after recovery contract changes.)
- TESTS → TEST `implementations/python/tests/test_specification_coverage.py` (Checks the integrity of the current specification-coverage bundle after contract changes.)
- TESTS → TEST `implementations/python/tests/test_formal_semantic_validation.py` (Checks the integrity of the current formal-semantic retest bundle after runtime changes.)
- IMPLEMENTS → CODE_FILE `tools/formal_semantic_validation/_baseline.py` (Selects the versioned baseline for formal evidence.)
- IMPLEMENTS → CODE_FILE `tools/formal_semantic_validation/_loading.py` (Loads the full formal-evidence release. Selects the current one.)
- IMPLEMENTS → CODE_FILE `tools/formal_semantic_validation/_releases.py` (Checks historical and current formal-evidence releases.)
- IMPLEMENTS → CODE_FILE `tools/formal_semantic_validation/_retest.py` (Checks replay of the current retained corpus.)
- IMPLEMENTS → CODE_FILE `tools/check_specification_coverage.py` (Loads the full specification-coverage release. Selects the current one.)
- DOCUMENTS → GITHUB_ISSUE `1180` (CP-4: Uses compare-and-swap to write snapshot revisions.)
- DOCUMENTS → GITHUB_ISSUE `1183` (CP-5: Admits access to the store through a lease.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1183-store-ownership-lease-preflight.md` (CP-5: Keeps scope immutable. Keeps ownership exclusive. Defines startup boundaries. Defines shutdown boundaries.)
- DOCUMENTS → GITHUB_ISSUE `1092` (CP-6: Uses transactions for the local store.)
- DOCUMENTS → GITHUB_ISSUE `1184` (CP-7: Claims idempotency atomically. Removes authority from the cache.)
- DOCUMENTS → GITHUB_ISSUE `1188` (CP-8: Keeps the served profile aligned with its contract.)
- DOCUMENTS → GITHUB_ISSUE `1187` (CP-9: Tests conformance for crashes and operating profiles.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1187-control-plane-conformance-preflight.md` (CP-9: States the boundaries for profiles, fault evidence, and security.)
- DOCUMENTS → DOCUMENTATION `docs/research/runtime-control-plane/conformance.md` (Runs the suite through one invocation. Maps finite evidence and API-404 checks from clauses to profiles. States profile nonclaims explicitly.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/backend_result_diagnostics.py` (Reports backend failures without values or provider type names.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/observation_execution.py` (Reports observation-adapter failures without provider exception names or text.)
- TESTS → TEST `implementations/python/tests/test_issue_1212_observation_demand.py` (Keeps terminal state after observation failure. Redacts exception details from operation carriers.)
- TESTS → TEST `implementations/python/tests/test_issue_1187_control_plane_profiles.py` (Shares tests of retry, isolation, concurrency, coherence, ownership, and restore across P0/P1/P2.)
- TESTS → TEST `implementations/python/tests/test_issue_1187_control_plane_process_loss.py` (Supervises abrupt loss at claim, invocation, terminal commit, and recovery. Uses independent witnesses of effects.)
- TESTS → TEST `implementations/python/tests/test_issue_1187_control_plane_lifecycle_properties.py` (Tests an independent lifecycle matrix and generated sequences. Covers audits by operation kind and detects mutations in enforcement.)
- TESTS → TEST `implementations/python/tests/test_issue_1187_control_plane_durable_carriers.py` (Checks durable carriers for mutation on reopen. Checks for corruption too. Fails closed.)
- TESTS → TEST `implementations/python/tests/test_issue_1187_control_plane_security_conformance.py` (Tests configuration admission and provider error redaction. Keeps denial responses intact.)
- TESTS → TEST `implementations/python/tests/control_plane_conformance_fixtures.py` (Defines shared reference compositions with an independent witness of backend effects.)
- TESTS → TEST `implementations/python/tests/control_plane_crash_fixtures.py` (Supervises process termination at real transaction boundaries. Requires acknowledgement of that boundary first.)
- DOCUMENTS → DOCUMENTATION `docs/research/formal-semantic-validation/bundles/retest-v34.json` (Records a replay of retained formal and participant cases against bound CP-9 source. Adds no claim classes.)
- DOCUMENTS → DOCUMENTATION `docs/research/specification-coverage/bundles/raes-standardized-specification-coverage-issue-1187-v34.json` (Records a replay of retained language coverage against bound CP-9 source. Does not claim crash conformance.)
- TESTS → TEST `implementations/python/tests/test_run_319_participant_flow_policy.py` (Tests participant authorization bound to operations in the conformance suite. Keeps crossing history atomic and replay idempotent.)
- DOCUMENTS → GITHUB_ISSUE `1189` (CP-10: Declares profiles and lets callers discover their capabilities.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_profiles.py` (Defines canonical typed P0-P3 declarations. Qualifies capability admission for each layer.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/__init__.py` (Exports profile and capability declarations for public use.)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/runtime-architecture.md` (States profile guarantees and nonclaims. Explains selection and deployment duties.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1189-control-plane-profile-declaration-preflight.md` (CP-10: Defines the composition and capability boundary.)
- TESTS → TEST `implementations/python/tests/test_issue_1189_control_plane_profile_declarations.py` (Tests the profile matrix and construction that fails closed. Checks identity across surfaces and drift in the docs.)
- DOCUMENTS → DOCUMENTATION `docs/research/formal-semantic-validation/bundles/retest-v35.json` (Records a replay of retained formal and participant cases against bound CP-10 source. Adds no profile claims.)
- DOCUMENTS → DOCUMENTATION `docs/research/specification-coverage/bundles/raes-standardized-specification-coverage-issue-1189-v35.json` (Records a replay of retained language coverage against bound CP-10 source. Makes no profile-composition claim.)
- DOCUMENTS → GITHUB_ISSUE `1185` (CP-11: Updates the requirement defined by API-404.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1185-api-404-profile-alignment-preflight.md` (CP-11: Defines profile and evidence boundaries.)
- TESTS → TEST `implementations/python/tests/test_issue_1185_api_404_profile_alignment.py` (Checks the clause matrix, profile catalog, nonclaims, public docs, and drift in local evidence.)
- DOCUMENTS → GITHUB_ISSUE `1435` (Maps API-404 clauses to profile evidence. Binds runs on every profile.)
- TESTS → TEST `implementations/python/tests/test_issue_1435_profile_clause_verification.py` (P0, P1, and P2 refuse evaluation plans for another run without a record, evaluator effect, or revision change. There is no audit unless P2's planner-authorization check first refuses an unregistered plan with operations. P0 refuses run rebinding. With the PostgreSQL ledger, selected P1 refuses another scope and a second owner. Ledger claims stay with their actor. Checks clause-map profiles against profile declarations. Checks clause-tagged traces, citations, and links for drift.)
- DOCUMENTS → GITHUB_ISSUE `1186` (CP-12: Gives operators a runbook and tools for recovery.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1186-control-plane-recovery-operations-preflight.md` (CP-12: Defines the boundaries for recovery, maintenance, health, and disclosure.)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/control-plane-operations.md` (Guides operators through recovery, health checks, shutdown, backup, restore, and upgrades.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_cli/runtime.py` (Provides a stable local store maintenance CLI without values in output.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api/_health_routes.py` (Provides public liveness and readiness probes without values in output.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_audit.py` (Checks audit carriers. Applies the stated bounds.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_health.py` (Projects closed lifecycle, lease, poison, and recovery readiness state.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_maintenance.py` (Admits local integrity checks, SQLite backups, migration, and restore operations under a lease.)
- TESTS → TEST `implementations/python/tests/test_issue_1186_control_plane_recovery_operations.py` (CP-12: Tests acceptance for health, maintenance, migration, recovery, redaction, and failure paths.)
- DOCUMENTS → GITHUB_ISSUE `1090` (Authenticates bearer tokens. Binds the target. Fails closed.)
- DOCUMENTS → GITHUB_ISSUE `1091` (Bounds HTTP request admission. Does this before routing.)
- DOCUMENTS → GITHUB_ISSUE `1093` (Offloads HTTP work in process. Keeps a separate rejection-audit slice.)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/operation-receipt-v1.json` (Defines the JSON Schema for operation receipts that acknowledge submission.)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/operation-status-v1.json` (Defines the JSON Schema for durable operation state.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/operation_lifecycle.py` (Defines closed operation states and transitions. Keeps terminal diagnostics stable and admission context immutable.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/operation_carriers.py` (Defines closed transport carriers. Sets canonical constraints on terminal diagnostics.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_operation_context.py` (Commits the canonical request without values. Binds the authenticated actor.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_configuration.py` (Composes trusted immutable run scope.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_plan_authorization.py` (Checks observed base-snapshot admission. Authorizes planner artifacts.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_admission.py` (Audits denials centrally, bound to the actor. Checks exact ownership of idempotency.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_record_migration.py` (Migrates legacy operation records by version and supports a denial-only disposition.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api/_auth.py` (Authenticates bearer and verified-proxy identities. Fails closed.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api/_offload.py` (Bounds worker offload. Bounds mutation admission.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api/__init__.py` (Admits one worker. Shuts down the runtime through its lifespan owner.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api_guards.py` (Bounds request-size admission and fails closed. Offloads rejection audits.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_security.py` (Limits HTTP admission and pending work.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1093-control-plane-offload-preflight.md` (Offloads ASGI work in process. Defines rejection semantics.)
- TESTS → TEST `implementations/python/tests/test_runtime_control_plane.py` (Runs unit tests for the core control plane.)
- TESTS → TEST `implementations/python/tests/test_runtime_control_plane_api.py` (Tests the HTTP/JSON control plane API for auth, idempotency, durability, and audit.)
- TESTS → TEST `implementations/python/tests/test_issue_1182_operation_lifecycle_contract.py` (Tests the closed transition matrix and malformed carriers. Checks immutability, denial, semantic idempotency, and schema governance.)
- TESTS → TEST `implementations/python/tests/test_issue_1093_request_rejection_offload.py` (Tests request rejection audits that do not block and are bounded at saturation. Fails closed.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api_guards.py` (Does not dispatch or respond if a request is abandoned before its body completes.)
- DOCUMENTS → DOCUMENTATION `docs/public/guides/control-plane.md` (Bounds routes and request size. Explains counting, buffering, disconnects, and server/proxy duties.)
- TESTS → TEST `implementations/python/tests/test_issue_1091_request_limit_boundary.py` (Tests body shapes with absent or misleading Content-Length. Does not dispatch abandoned requests. Delivers accepted bodies intact. Returns a stable 413 before any endpoint and marks it as not for caching. Audit failure grants no admission or disclosure.)
- DOCUMENTS → GITHUB_ISSUE `1092` (Makes the local control plane crash-consistent and limits it explicitly to one process.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_mutation.py` (Keeps logical mutation authority neutral across operation families. Guards extension callbacks at their boundary.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_execution.py` (Writes RUNNING claims ahead of work. Guards backend checks. Guards execution. Routes terminal commits.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_participant_apply.py` (Applies participant actions under the retained authority for effects.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/operation_ledger_transactions.py` (Makes supervision audit cuts atomic and binds them to the actor.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store.py` (Defines store contracts. Does not choose a provider. Checks transitions. Binds audit provenance to the actor.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_memory.py` (Commits terminal state atomically in memory, bound to the actor. Gives explicit revision outcomes.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_types.py` (Defines explicit portable modes for terminal commits with snapshots and for operation-only commits.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_durability.py` (Publishes commit outcomes to the cache atomically. Reconciles readback. Poisons state when the outcome is unknown.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_lifecycle.py` (Drains work on close. Checks nested-call admission. Checks the durability-poison boundary.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_lease.py` (Keeps local runtime ownership secure. Limits it to one process.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_snapshots.py` (Splits portable snapshot serialization while keeping compatibility intact.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_local.py` (Requires WAL at admission. Pins database identity. Keeps legacy backup copies durable. Makes transactions atomic.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_local_records.py` (Claims idempotency atomically in SQLite. Persists operation records.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_local_scope.py` (Keeps target/run bindings immutable. Admits legacy-store migration.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_records.py` (Decodes persisted operation and audit provenance strictly, without loss.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_legacy.py` (Reads legacy JSON imports within complexity bounds.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_paths.py` (Checks private directories through descriptors and synchronizes durability with refusal on failure. Checks SQLite paths using metadata only.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_compatibility.py` (Requires full atomic store capabilities at admission and fails closed.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_revision.py` (Defines logical revision state, checks, and conflict signals without choosing a provider.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_history.py` (Guards participant-history concurrency when commits carry snapshots.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_local_codec.py` (Provides SQLite transaction primitives and checks durable payload integrity.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_local_snapshot.py` (Reads paired snapshots in SQLite. Writes with transactional compare-and-swap.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane.py` (Unifies mutation admission. Binds authoritative reads to revisions. Coordinates cache rebuilds.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/participant_control.py` (Binds decision surfaces repeatably through the shared authority for participant mutation.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/participant_decision_surface_control_v2.py` (Admits v2 decision surfaces at an exact cut through the shared mutation authority.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api/_operation_routes.py` (Identifies the revision on snapshot and operational-summary reads.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api/_participant_routes.py` (Routes participant mutation and submits receipt audits synchronously within bounds.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api/_responses.py` (Converts receipt responses and submits denial audits synchronously within bounds.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api/_workflow_routes.py` (Routes workflow mutation and submits receipt audits synchronously within bounds.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api_participant_retrieval.py` (Identifies the revision on participant view reads.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/participant_retrieval_context.py` (The runtime owns the policy for participant context revision paths.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/participant_crossing_projection.py` (Keeps participant projection subjects stable across provider revisions.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/participant_control_mediation.py` (The control plane owns the fixed run scope for participant control operations.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/participant_crossing_mediation.py` (The control plane owns the fixed run scope for crossing operations.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/participant_crossing_records.py` (The control plane owns the fixed run scope for crossing record operations.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1092-local-control-plane-durability-preflight.md` (Defines crash recovery and the supported process topology.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1180-snapshot-revision-cas-preflight.md` (Defines architecture rules and compatibility boundaries for snapshot CAS.)
- TESTS → TEST `implementations/python/tests/test_issue_1092_control_plane_crash_consistency.py` (Tests atomic terminal rollback, WAL admission, and durable paths. Preserves uncertain commits. Covers multiprocess stress, retry, and runtime owners.)
- TESTS → TEST `implementations/python/tests/test_issue_1180_snapshot_revision_cas.py` (Tests stale writers interleaved with other work and cache rebuilds. Isolates provider metadata and tests SQLite revision migration.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1181-unified-control-plane-mutations-preflight.md` (CP-2: Defines mutation authority, write-ahead claims, atomic terminal cuts, and compatibility boundaries.)
- TESTS → TEST `implementations/python/tests/test_issue_1181_unified_control_plane_mutations.py` (CP-2: Tests acceptance for authority, claim order, the validation gate, atomicity, and audit provenance. Covers capability, recovery, and facade boundaries.)
- TESTS → TEST `implementations/python/tests/test_issue_1183_store_ownership_leases.py` (CP-5: Tests acceptance for admission, scope binding, process ownership, shutdown order, and worker posture.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1184-atomic-idempotency-claims-preflight.md` (CP-7: Defines boundaries for atomic claims, replay authorization, migration, and cache authority.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1188-served-control-plane-profile-preflight.md` (CP-8: Defines P2 boundaries for identity, authorization, audit, reads, error redaction, and one owner.)
- TESTS → TEST `implementations/python/tests/test_issue_1184_atomic_idempotency_claims.py` (CP-7: Tests atomic claims within scope, replay conflicts, migration, authorization, and authoritative reads.)
- TESTS → TEST `implementations/python/tests/test_dsl_437_snapshot_durability_conformance.py` (Tests snapshot durability after explicit admission to the local store.)
- TESTS → TEST `implementations/python/tests/test_realization_envelope_contract.py` (Tests persistence of realization envelopes after explicit admission to the local store.)
- TESTS → TEST `implementations/python/tests/test_run_310_supervisory_lifecycle.py` (Tests persistence of supervisory lifecycle state after explicit admission to the local store.)
- TESTS → TEST `implementations/python/tests/test_sem_211_participant_action_semantics.py` (Tests persistence of participant actions after explicit admission to the local store.)
- TESTS → TEST `implementations/python/tests/test_issue_1204_reference_profiles.py` (The API lifespan owner keeps durable predecessors of profile validation intact.)
- TESTS → TEST `implementations/python/tests/test_issue_1212_runtime_boundaries.py` (The API lifespan owner keeps predecessors of rejected evaluations intact.)
- TESTS → TEST `implementations/python/tests/test_issue_802_participant_control_migration.py` (Tests legacy snapshot migration after explicit admission to the local store.)
- TESTS → TEST `implementations/python/tests/test_issue_899_participant_resource_budgets.py` (Tests persistence of participant resource budgets after explicit admission to the local store.)
- TESTS → TEST `implementations/python/tests/test_issue_1241_materialization_durability.py` (Keeps materialization durable within its run scope. Defines restart behavior.)
- TESTS → TEST `implementations/python/tests/test_issue_1242_scope_durability.py` (Keeps augmentation durable within its run scope. Defines retry behavior.)
- DOCUMENTS → GITHUB_ISSUE `1069` (Commits composed control state through the store authority in ADR-104.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/participant_control_evaluation_history.py` (Keeps evaluation history append-only in the runtime snapshot.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_snapshots.py` (Persists state durably. Classifies absent carriers.)
- TESTS → TEST `implementations/python/tests/test_issue_1069_participant_control_durability.py` (States P0 nonclaims for process loss and tests P1 replay after restart.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/realization_plans.py` (Carries participant control evaluation history in the published snapshot envelope.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/backend_snapshot_contracts.py` (Gives the runtime ownership of the participant control evaluation carrier.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api_models.py` (Carries participant control evaluation history in the control plane projection.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/participant_action_validation.py` (The runtime owns the evaluation carrier and protects it from backend rewrite.)

- IMPLEMENTS → GITHUB_ISSUE `1367` (Executes external injects securely through the shared runtime.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_injects.py` (C1: Scopes admission to the actor. Authorizes occurrence readback independently.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/inject_claims.py` (C1/C2: Keeps occurrence pins immutable. Claims retries, slots, and the full order chain atomically.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/inject_execution.py` (C1: Resolves exact authorized plans and bindings. Refuses when required obligations cannot be met.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/inject_outcomes.py` (C1: Checks artifacts independently within bounds. Settles terminal state for the operation only.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_api/_inject_routes.py` (C3: Authenticates triggers strictly and bounds them. Scopes evidence reads to the actor.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_postgresql_schema.py` (C2: Migrates the PostgreSQL schema under one owner.)
- DOCUMENTS → DOCUMENTATION `docs/public/guides/external-injects.md` (C1–C4: Describes operating profiles and host duties. States limits on supported realization and recovery.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1367-external-inject-execution-preflight.md` (Records accepted owner boundaries and rules for their implementation.)
- TESTS → TEST `implementations/python/tests/test_issue_1367_inject_claims.py` (Tests competing claims atomically. Covers schedule slots, the full chain, and durable reopening.)
- TESTS → TEST `implementations/python/tests/test_issue_1367_inject_execution.py` (Uses an executing fixture to test actor isolation, original budget, refusal, and typed evidence. Does not establish concrete OCI evidence.)
- TESTS → TEST `implementations/python/tests/test_issue_1367_inject_http.py` (Tests actual HTTP authorization, strict bounded ingress, retry, and disclosure of retained artifacts.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/associated_artifacts.py` (C1: Checks bounded artifact content independently and validates admitted scenario references.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/associated_artifacts.py` (C1: Checks bounded artifact content independently and validates admitted scenario references.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/contracts/backend_operation_validation.py` (C1: Shares authored policy capability checks across native and inject commands.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_composition.py` (C1: Uses an explicitly installed trusted inject resolver.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_postgresql_mutations.py` (C2: Checks occurrence claims within the existing authoritative transaction.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/operation_provider_execution.py` (C1: Checks current provider willingness. Dispatches once. Settles injects with typed facts.)
- TESTS → TEST `implementations/python/tests/inject_execution_fixtures.py` (Uses an executing world-file witness for shared-runtime tests. Does not establish concrete backend evidence.)
- TESTS → TEST `implementations/python/tests/test_release_workflows.py` (Requires PR gates and release container gates bound to an exact SHA.)
- DOCUMENTS → DOCUMENTATION `docs/research/specification-coverage/captures/capture-5d274941b97b738f9f2b70d0efd0269f131e26694e1712bf4c807b96d5101b71/manifest.json` (Records a fresh bounded witness against bound source. Keeps the retained research claim limits.)
- DOCUMENTS → DOCUMENTATION `docs/research/formal-semantic-validation/captures/capture-a566be978d1c4991f1cba201477c741e49ef98cca9bb6298de1509873538c337/manifest.json` (Records a fresh bounded witness against bound source. Keeps the retained research claim limits.)
- DOCUMENTS → DOCUMENTATION `docs/research/specification-coverage/captures/capture-89feff1317c49aebbc096e7f8cb0a4e2235ea10ae386d15f47e33851b28a742e/manifest.json` (Records a fresh bounded witness after inject contract refactoring. Keeps the retained research claim limits.)
- DOCUMENTS → DOCUMENTATION `docs/research/formal-semantic-validation/captures/capture-7f7166d1912b9a05d105277585776c5e773b17446e0cd8b582a33c079d016eb7/manifest.json` (Records a fresh bounded witness after inject contract refactoring. Keeps the retained research claim limits.)
- TESTS → TEST `implementations/python/tests/test_issue_1660_runtime_lifetime.py` (Keeps one owner for the lifetime. Scopes retries to the actor. Reopens durably. Excludes uncertain effects.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_changes.py` (Records confirmed operation changes, separate from snapshot revisions.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_history_rows.py` (Stores private history rows for each provider. Keeps portable snapshot JSON complete.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_local_cache.py` (Caches SQLite snapshots within a lease and publishes them with transaction awareness.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_postgresql_projection.py` (Stores PostgreSQL history rows and confirmed operation changes under owner fencing.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_runtime/control_plane_store_sql_changes.py` (Updates SQLite change cursors after each confirmed operation-row mutation.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/immutable_history.py` (Defines immutable JSON histories with checked prefixes that share structure.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/snapshot_histories.py` (Defines the history fields of the runtime snapshot and the policy for each record.)
- TESTS → TEST `implementations/python/tests/test_issue_1373_history_prefixes.py`
- TESTS → TEST `implementations/python/tests/test_issue_1373_durable_history.py`
- TESTS → TEST `implementations/python/tests/test_issue_1373_operation_changes.py`
- TESTS → TEST `implementations/python/tests/test_issue_1373_postgresql_history.py`
- TESTS → TEST `implementations/python/tests/test_issue_1373_history_consumers.py` (Keeps stored records opaque. Retains runtime shape checks.)

- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_contracts/artifact_bytes.py` (Checks artifact size and checksum through bounded reads.)
