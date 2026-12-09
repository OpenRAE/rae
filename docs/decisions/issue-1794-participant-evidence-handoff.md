# Go participant semantics evidence targets

This reference maps the Python-dependent claims in [issue #1794](https://github.com/OpenRAE/rae/issues/1794) to Go checks for [issue #1798](https://github.com/OpenRAE/rae/issues/1798).
The mapping starts from `go-cutover` at `6bffe0b622cbf48cc0f7c2ba06b92600da9c28a1`.
Each row names a verification target. A target requires a new run before it can support a Go claim.

## Claim sources and Go targets

Go package paths in this reference are relative to `implementations/go`.
Use the [semantic coverage matrix](../../specs/formal/participant-semantics/semantic-coverage.md) to resolve each claim to its contract, Python test, and assurance class.

| Claim source | Behavior to observe | Go target |
| --- | --- | --- |
| [SEM-219 A–G](../../specs/formal/participant-semantics/README.md) | Tool identity and affordance meaning stay distinct. Authority, visibility, invocation, support, effects, and observation each have their own checks. | `processor` tool and action relations, `contract/admission.Validator.Validate`, and `runtime/control` governed action submission. |
| [SEM-220 A–F](../../specs/formal/participant-semantics/README.md) | A v2 decision binds the epoch, state cut, visible digest, and delivery facts. Selection and action admission each check their own evidence. | `contract/admission` decision surface admission and `processor` participant context and action resolution. Exercise the delivery and action boundaries in `runtime/control`. |
| [SEM-226 A–F](../../specs/formal/participant-semantics/README.md) | Exposure binds each source and projection to its participant, audience, policy version, authority, and exact cut. Delivery requires separate evidence. | `contract/admission` decision and information context checks, `processor` context projection, and `runtime/control.DeliverParticipantDirectedView`. |
| [SEM-230](../../specs/formal/participant-semantics/information-flow-control.md) | Policy, markings, authorization, subject derivation, information reconstruction, and participant-visible projection retain the exact cut and scope. | `contract/admission` crossing, information-state, and flow contexts. Observe governed ingress, egress, and restored history in `runtime/control`. |
| [SEM-231](../../specs/formal/participant-semantics/participant-predicate-opacity.md) | The finite supported runtime profile gives the same visible refusal across the admitted secret states. Restart verifies the compact binding against trusted support. | `processor/analysis` provides the finite analysis checker. Exercise the runtime profile and its independent admission and restart checks at the `runtime/control` crossing boundary. |
| [SEM-232 and API-404](../../specs/formal/participant-semantics/participant-crossing-runtime-mapping.md) | Public runtime calls produce observed requests, decisions, refusals, effects, and durable history for the selected finite carrier. | Observe calls, store state, and provider invocations at the Go boundaries in the crossing case table below. |
| [SEM-233 and ASR-536](../../specs/formal/participant-semantics/adversarial-flow-control.md) | Independent confidentiality and integrity obligations reach the final sink. A downgrade, release, or missing fact cannot silently authorize a sink. | `contract/admission` flow profiles, model fragments, and sink checks. Observe effect and disclosure decisions through `runtime/control.FlowSinkResolver` and its runtime caller. |
| [SEM-234 and ASR-537](../../specs/formal/participant-semantics/cross-backend-participant-control.md) | A mixed composition binds its acting controller, authority, and exact live cut. A handoff needs completion evidence. | `contract/admission` mixed-composition checks and the `runtime/control` installed mixed binding, control transitions, and episode replay. |
| [SEM-235 and API-424](../../specs/formal/participant-semantics/modular-participant-control.md) | An installed selection binds applicable obligations, provider versions, admissible state, and the intended effect. Effect dispatch needs independent permission. | `contract/admission` control selection, evaluation, and occurrence contexts, `backend` provider interfaces, and `runtime/control` installed control and effect dispatch. |
| [MPC-01 through MPC-04](../../specs/formal/participant-semantics/modular-participant-control.md#mpc-01--selection-and-identity) | Installed identity, exact evaluation context, and typed answers bind a provider to the right obligation. | `runtime/control` installation and live provider evaluation, and `contract/admission` selection, request, and result checks. |
| [MPC-05 through MPC-08](../../specs/formal/participant-semantics/modular-participant-control.md#mpc-05--dependency-and-conjunction-relation) | Dependencies, failure and advice, effect compatibility, and visibility determine the parent outcome. | `runtime/control` stage evaluation and governed projection. Compare the parent disposition and each result with `contract/admission` composition. |
| [MPC-09 through MPC-12](../../specs/formal/participant-semantics/modular-participant-control.md#mpc-09--typed-effects-and-existing-owners) | The existing owner realizes a typed effect after its prerequisites. Claims preserve phase, receipt, and causal bounds across a retry or recovery. | `runtime/control` effect dispatch, cancellation, and continuation. Observe the runtime entry point, store claim, and the effect owner's call. |
| [MPC-13 through MPC-15](../../specs/formal/participant-semantics/modular-participant-control.md#mpc-13--evidence-and-claim-boundary) | Evidence distinguishes declared world state, backend support, and observed operation results. The claims apply to the bounded witness. | `contract/admission` verifies evidence and support. Bind the runtime observations and published carriers to the chosen finite witness. |
| [CA-01 through CA-09](../../specs/formal/participant-semantics/control-applicability-and-evaluation.md) | v2 binds stage inputs and predecessors to each exact evaluation. Required failures close the parent path. An admitted consequence needs its declared prerequisite. | `contract/admission` v2 evaluation checks and `runtime/control` stage execution, evaluation history, and effect drain. |
| [IFC-01 through IFC-07](../../specs/formal/participant-semantics/ifc-profile-variability.md) | Owner-qualified obligations retain distinct authority. Each owner release and the independent final sink need matching evidence. | `contract/admission` owner flow and release checks, flow sink resolution, and `runtime/control` final sink calls. |
| [MC-01 through MC-09](../../specs/formal/participant-semantics/reusable-mixed-control.md) | Repeated handoff, target selection, retry, episode replay, and directed inject delivery retain their original policy and occurrence identities. | `contract/admission` control occurrence and mixed-composition contexts and `runtime/control` control recording, transition, inject delivery, and restart. |

## Crossing runtime cases

The three published manifests for `participant-crossing-dpbb-finite-v1@rev2` index the same 25 case IDs.
Use each manifest and its cases as the historical Python source for the named profile.
Each manifest reports eight matches, fifteen incompatibilities, and two observation gaps.
The Go observation must bind the native caller, running episode, policy cut, prior heads, operation status, and audit prefix.

| Historical case IDs | Python entry and classifications in case order | Go boundary and observed facts |
| --- | --- | --- |
| `egress/deny`, `egress/permit` | `get_participant_status_view`. Incompatible, observation gap. | Participant-scoped status retrieval and `DeliverParticipantDirectedView`. Observe the return, policy decision, delivery records, and store state. Observe delivery and participant observation separately. |
| `ingress/backend-failure`, `ingress/plain/p0`, `ingress/plain/p1` | `admit_participant_action`. Incompatible in all three cases. | `Submit` with `GovernedParticipantActionCommand`. Observe backend calls, committed crossing evidence, and the operation result. |
| `ingress/declassify/p0`, `ingress/declassify/p1`, `ingress/transform/p0`, `ingress/transform/p1` | `admit_participant_action`. Match, then incompatible in the final three cases. | Governed action submission and the exact transformation predecessor and result. Observe renewed admission of the actual governed carrier. |
| `ingress/forbidden/p0`, `ingress/forbidden/p1`, `ingress/unsupported/p0`, `ingress/unsupported/p1` | `admit_participant_action`. Match in all four cases. | Governed action submission. Observe independent gates, support, committed refusal, and zero backend effects. |
| `provider/owner` | `dispatch_participant_control_effects`. Incompatible. | `DispatchParticipantControlEffects`. Observe the installed provider, effect owner, and independent effect grant. |
| `provider/parent` | `admit_participant_action`. Incompatible. | Governed action submission with an installed control provider. Observe the parent outcome and the effect that depends on it. |
| `replay/changed-input/initial`, `replay/changed-input/retry`, `replay/later-cut/initial`, `replay/later-cut/retry`, `replay/same-cut/initial`, `replay/same-cut/retry` | `admit_participant_action`. Match for each initial case. Incompatible for each retry case. | Repeat the original Go call against the same runtime and store. Compare the incoming commitment and cut with the retained record. Count logical commits and backend effects. |
| `v2/missing-identity`, `v2/stale-epoch`, `v2/valid`, `v2/wrong-participant` | `admit_participant_decision_surface_selection_v2`. Incompatible, observation gap, incompatible, incompatible. | v2 participant action admission. Observe participant identity, epoch, cut, delivered digest, and the admission result. |

Use the capture's witness taxonomy for a missing event or an incompatible event.
Record an extra operation or decision at its observed point.
Preserve the proof profile's exclusions for concurrency, time, probability, identity reuse, and controller handoff.
The formal relation, runtime mapping, opacity, and backend conformance have separate assurance limits.

Use a new source-bound capture for Go evidence when #1798 runs the observer.
Bind the capture to the Go commit, the observed entry points, the contract and profile versions, and the independent model.

## Local checks and remaining evidence

| Test | Local evidence |
| --- | --- |
| `runtime/control.TestRuntimeParticipantEpisodeReferenceTrace` | A loopback test server runs all eight recorded requests through the Go runtime. The test compares receipts, participant views, the context refusal, and the final snapshot with the Python capture. It also checks HTTP status codes and recorded headers. |
| `runtime/control` transformed action, transformed status, and opacity tests | Fresh permit and deny decisions, status view replay, and refusal replay after restart. A participant reset keeps the opacity history. Different provider visibility answers give the same recorded gates and withhold the view. A retry rejects a changed opacity binding even when both bindings remain available to the policy. |
| `runtime/control` participant selection tests | Live selection against the delivered v2 Python fixture. Refusals cover a missing resolver, a stale observation, malformed arguments, and an unavailable snapshot. |
| `runtime/control.TestParticipantViewsRefuseInvalidScopeAtTheirPublicBoundary` and `TestParticipantContextCannotNormalizeForeignSourceCoordinates` | The runtime withholds views when scope or readback is incomplete. Context evidence cannot bind to a different source. |
| `runtime/control.TestParticipantViewsRequireTheParticipantGrantWithoutCrossing` | Status, history, and context refuse a read without the matching participant grant. |
| `runtime/control.TestRuntimeDirectedProjectionCommitsBeforeReplay` | An old directed-view commitment replays its exact source revision. A different source revision conflicts with the original claim. |
| `runtime/control.TestParticipantContextTransformationKeepsGeneratedReferencesAtTheSourceCut` | A transformed context cannot move a generated observation to an older revision. |
| `contract/admission.TestCrossingOpacityRequiresAnExactBoundedInventory` | The admitted runtime inventory matches the reference profile. Unsupported profiles, invalid inventories, and input beyond the record limit are refused. |
| `processor.TestParticipantDecisionSurfaceV1UsesEffectiveExposure` and `TestParticipantDecisionSurfaceProjectionBindsReferenceCut` | V1 exposure with a valid authorization and a missing authorization. V2 projection for the reference cut and rejection of a different cut. |
| `runtime/control` live v1 evaluation tests | One recorded refusal across a retry and a retained eligible evaluation before view release. |
| `runtime/control.TestRuntimeParticipantControlStagesRespectReferenceDependencies` | Live v2 admits three stages in dependency order. A withheld middle stage prevents the dependent call. Admission rejects a stage result with missing evidence. |
| `runtime/control.TestRuntimeParticipantEffectRecoversTheWorldOwnerOnce` and `TestRuntimeParticipantEffectClaimBindsOriginAndCommitsOnce` | The world owner runs once, under the retained actor. The effect claim rejects changed content. A later cut can use the exact outcome. A different causal root cannot use it. |
| `runtime/control.TestRuntimeParticipantControlEffectSupervisesActiveCancellation` | The admitted cancellation reaches supervision while the target invocation remains active. Settlement and replay preserve the outcome evidence. A durable stop prevents a new claim. |
| `runtime/control.TestParticipantServiceCommitsChangedViewsWithStablePublicIDs` and `TestRuntimeParticipantControlRejectsOrphanedBudgetHistory` | Changed views retain their public ID. View replay preserves the admitted result. An orphaned evaluation cannot change restored or live control state. |
| `runtime/control.TestRuntimeControlContinuationSchedulesAfterExactPredecessors` and `contract/admission.TestControlContinuationRequiresTheExactCommittedSource` | Predecessor and parent outcome rules, and validation of the immutable continuation source. |
| `runtime/control.TestRuntimeControlContinuationBindsTheRealizedPredecessor` | A committed continuation uses the world operation's retained outcome. Replay checks its exact claim and reuses the result. |
| `runtime/control.TestRuntimeControlContinuationRequiresReadableStorageAndExactSource` | Missing storage and invalid source evidence prevent the runtime from committing or dispatching a continuation. |
| `runtime/control.TestRuntimeControlContinuationRecoversAnInterruptedProductionClaim` | SQLite retains the claim through interruption and reopen. A fresh continuation commits once after operator resolution. |
| `runtime/control.TestRuntimeControlParentApplicationRequiresItsReleasedOutcome` and `TestRuntimeControlWorldDeliveryRecoversAfterWorldRelease` | A parent needs an accepted backend release before it can enable an applied-parent effect. A combined world and delivery effect resumes the pending delivery from the retained world release. |
| `runtime/control.TestRuntimeControlLosesOptionalAdviceWithoutDisplacingMandatoryResults` | Optional failures fit the published v2 evaluation schema and preserve required results. |
| `runtime/control.TestRuntimeCrossingRequiresAnExactAuthorizedSupportDowngrade` | An explicit policy can admit a declared weaker support level. Missing or mismatched authorization closes the crossing. The admitted decision carries the downgrade evidence. |
| `runtime/control.TestRuntimeCrossingExtensionPreservesTheCommittedPrefix` | The runtime checks the exact request and its evidence before extending the crossing history. A refused extension leaves the committed prefix intact. |
| `runtime/control.TestRuntimeControlIncompleteEvaluationsConsumeOnlyTheirAttempt` | A prepared or rejected evaluation spends its attempt. It gives no authority to dispatch an effect. |
| `runtime/control.TestRuntimeControlDrainKeepsRetainedAndPendingOutcomesInRequestOrder` | The drain preserves request order across settled and unresolved effects. A pending cancellation retains priority. |
| `runtime/control.TestRuntimeControlDrainUsesOperationChangesOnReplay` | A repeated drain reads the retained operation changes and succeeds when the store rejects a full operation read. |
| `runtime/control.TestRuntimeControlDrainReadsAProductionOperationJournal` | A SQLite-backed drain reads a settled effect and replays it with full operation and snapshot reads disabled. A caller without the participant grant receives no result. A snapshot-only write and an operation-only write each require fresh verification. |
| `runtime/store.TestStoreOperationChangesIncludeOperationOnlyCommits` | Memory, SQLite, and PostgreSQL advance the record cursor even when an operation leaves the snapshot at the same revision. A duplicate commit adds no change. |
| `runtime/store.TestStoreTerminalTransactionRollsBackAfterEachWriteFailure` | A failed write leaves the snapshot, operation record, audit, and record cursor at the prior committed cut. |
| `runtime/store.TestStoreOperationChangeWindowReturnsOnlyConfirmedChanges` | An expired cursor rebuilds the view. A damaged cursor, journal entry, record reference, or claim cannot supply a delta. |
| `runtime/control.TestRuntimeControlEffectRefusesAProviderResponseFromAnEarlierCut` | A snapshot change during effect resolution prevents a new claim and dispatch. A fresh response can dispatch the effect once. |
| `runtime/control.TestRuntimeProjectionClaimRaceKeepsTheIncumbentRefusal` | A stored refusal prevails over a competing prepared permit. The runtime keeps the original receipt and releases no participant view. |
| `runtime/control.TestRuntimeFinalSinkBindsTheTrustedDecisionAndHistory` and `TestRuntimeProjectionRequiresFinalSinkBeforeReleasingContent` | An admitted final sink supplies the decision and relation references for the audit. An unresolved sink leaves the references empty and withholds content. |
| `runtime/control.TestRuntimeControlEvaluationHistoryStopsAtItsRecordLimit` and `contract/admission.TestControlContinuationBudgetUsesCurrentClaimsAndLimits` | The runtime bounds retained evaluations. Continuations apply the current trigger's claim and spending limits before publication. |
| `runtime/control.TestRuntimeControlEvaluationHistoryStopsAtItsRowByteLimit` and `TestRuntimeControlV1EffectChecksRealizationSizeBeforeClaim` | Linked rows follow the readback limit. An oversized realization prevents the effect claim. |
| `runtime/control.TestRuntimeControlV1OrdersIdenticalEffectRequestsOnce` | Identical v1 result payloads produce one effect. Conflicting payloads with the same effect identity fail. |
| `processor.TestParticipantDecisionExposureAuthenticatesHistoricalDelivery` and `TestParticipantDecisionAnchorRequiresTheActiveObservation` | Historical delivery uses the policy effective at delivery. An active decision with behavior history needs the exact current observation and its predecessors. |
| `contract/admission.TestControlModelRulesCheckPublishedEvaluations` | Derived composition for seven published v1 and v2 fixtures. |

## Python regression sources

| Python tests | Go rerun targets |
| --- | --- |
| [Opacity runtime tests from #964](../../implementations/python/tests/test_issue_964_participant_opacity_runtime.py) | `TestRuntimeCrossingContainsExactOpacityProfile`, `TestRuntimeDirectedProjectionCommitsBeforeReplay`, `TestRuntimeStartupRefusesUnverifiedOpacityBinding`, and `TestCrossingOpacityRequiresAnExactBoundedInventory`. |
| [Final sink tests from #1003](../../implementations/python/tests/test_issue_1003_final_sink_flow_enforcement.py) | `TestRuntimeFinalSinkBindsTheTrustedDecisionAndHistory`, `TestRuntimeProjectionRequiresFinalSinkBeforeReleasingContent`, `TestRuntimeProjectionClaimRaceKeepsTheIncumbentRefusal`, and `TestRuntimeGovernedAuthorizationUsesProductionStore`. The latter test rejects an old request after another crossing advances its history. |
| [Provider evaluation tests from #1069](../../implementations/python/tests/test_issue_1069_provider_evaluation_v2.py) | `TestRuntimeParticipantControlStagesRespectReferenceDependencies`, `TestRuntimeControlStageUsesTentativeStateOnlyFromItsDeclaredPredecessor`, `TestRuntimeControlLosesOptionalAdviceWithoutDisplacingMandatoryResults`, and `TestRuntimeControlProviderStateFollowsSharingScope`. |
| [Occurrence context tests from #1363](../../implementations/python/tests/test_issue_1363_occurrence_v2_context.py) | Occurrence admission corpus, `TestRuntimeControlScriptUsesTheNextStepAndIntersectionOfAuthorityWindows`, `TestRuntimeControlApplicationChecksLiveAuthorityAndEvidence`, and `TestRuntimeInjectDeliveryControlPinsTheAcceptedOccurrence`. |
| [Effect recovery](../../implementations/python/tests/test_issue_1369_effect_recovery.py), [continuation](../../implementations/python/tests/test_issue_1369_effect_continuations.py), and [cancellation](../../implementations/python/tests/test_issue_1369_cancellation_effects.py) tests from #1369 | `TestRuntimeParticipantEffectRecoversTheWorldOwnerOnce`, `TestRuntimeControlContinuationBindsTheRealizedPredecessor`, `TestRuntimeControlEffectRefusesAProviderResponseFromAnEarlierCut`, and `TestRuntimeParticipantControlEffectSupervisesActiveCancellation`. |
| [Repeated drain](../../implementations/python/tests/test_issue_1373_effect_work.py), [operation changes](../../implementations/python/tests/test_issue_1373_operation_changes.py), and [crossing prefix](../../implementations/python/tests/test_issue_1373_crossing_prefix.py) tests from #1373 | `TestRuntimeControlDrainReadsAProductionOperationJournal`, `TestRuntimeControlDrainKeepsRetainedAndPendingOutcomesInRequestOrder`, `TestStoreOperationChangesIncludeOperationOnlyCommits`, and `TestRuntimeCrossingExtensionPreservesTheCommittedPrefix`. |

The observer still needs full v2 crossing and effect traces for the formal recapture.
The tests above cover the runtime entry points used by the loopback episode replay.
The production HTTP adapter from #1797 has its own verification.
