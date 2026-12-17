# Go crossing reference cases

This reference maps the Python cases for [issue #1798](https://github.com/OpenRAE/rae/issues/1798) to Go checks.
The [design](issue-1798-participant-crossing-design.md) defines the ownership boundaries.
The Python reference revision is `98e50ccc89f9aa38a9c9d2dbbc26adaa8e1f8429`.
The Go tests use reference inputs and expected results from that revision.
These test inputs are not current research evidence.

## Model and evidence checks

Unless a row names another owner, its tests are in `implementations/tooling/go/cmd/crossingcheck`.
The complete graph comparisons cover every reachable state and ordered edge, including all policy cuts and declared inputs.
They also cover the complete state and ledger shards of each two-operation model.

| Python reference cases | Go tests |
| --- | --- |
| #971 policy sequences, replay, closure, atomic refusal, hidden progress, exhaustion, successor ordering | `TestSingleReferenceArtifacts`, `TestSinglePolicyReplayAndAtomicProgress`, `TestSingleExhaustionAndUnknownSide`, `TestGraphTraversalDoesNotDependOnSuccessorOrder` |
| #971 exporter counts, readback, truncation, independent rules, invalid AUT, profile refusal, path refusal, private diagnostics | `TestBundleProfileAdmissionAndInventory`, `TestSemanticAuthoritiesHaveIndependentDependencies`, `TestAUTStrictReferenceGrammar`, `TestStageFileReadRejectsLinksAndSpecialFiles`, `TestCommandRejectsUnsafeInputWithoutDisclosure` |
| #971 and #1395 profile admission, complete domains, fixed binary relation and catalog revision | `TestBundleProfileAdmissionAndInventory`, `TestCatalogModelMatchesPython`, `TestPackagedCatalogMatchesCheckout`; existing `contract/profile` and `contract/admission` tests retain contract ownership |
| #1395 A/retry-A/B/retry-A, conflicting input, unresolved policy, lost replies, restart, duplicate-effect risk, all outcomes and repeated retries | `TestMultiReferenceClosureAndShards`, `TestMultiRetryPreservesResultsAndEffects` |
| #1395 complete export, deterministic shards, independent rules, truncation, unsafe profile/output | `TestMultiReferenceClosureAndShards`, `TestSemanticAuthoritiesHaveIndependentDependencies`, `TestStageFileReadRejectsLinksAndSpecialFiles`; CI compares fresh Python and Go exports |
| #973 five exact reversible faults, later-cut request preservation, empty/undeclared deltas, removed delivery, visible observations | `TestMutationExactReversibleReferenceDeltas`, `TestSinglePolicyReplayAndAtomicProgress`, `TestSemanticErrorsAndNativeTauCannotBeHidden` |
| #973 formulas, Boolean boxes, tau closure, canonicalization, ordered inputs, syntax and resource refusal | `TestWitnessIndependentModalSemantics`, `TestWitnessInputAndWorkLimits` |
| #973 reachable prefix, nonempty divergence cycle, unreachable cycle, opposing internal transitions | `TestDivergenceReachabilityAndNonemptyCycle` |
| #973 and #974 fixed controls, calibrations, missing cases, always-positive checker, unsigned evidence, complete input inventory | `TestMachineRejectsAlwaysPositiveAndIncompleteDecisions`, `TestMachineAdmitsCheckedWitnessFixturesAndClosedClaim` |
| #973 and #974 rebound sources, tooling validation drift, substituted stage output, missing approved build pins | `internal/researchcapture`: `TestCrossingBuildApprovalRefusesReboundAndUnpinnedSources`, `TestCrossingRefusesSubstitutedAndUnsafeOutputs`, `TestCrossingMappingReusesTheStagedObserver`; existing native source-inventory tests |
| #973 and #974 immutable evidence, cancellation, collisions, retained bytes | `internal/researchcapture`: `TestCrossingCandidateIsImmutableAndCancelledRunsPublishNothing`, `TestCrossingCompiledModuleSourcesUseTheirOwnBound`; existing candidate and capture lifecycle tests |
| #973 and #974 native tool absence, AUT input, Boolean protocol, unsupported modes, offline isolation, native failures and limits | Existing `cmd/prooftool` mCRL2 tests from #2084, including `TestAUTAdmission`, `TestMcrl2DecisionProtocol`, `TestMcrl2SandboxBoundary`; the hosted lane runs the pinned checker |
| Malformed profiles, incomplete closure, undeclared domains, formula limits, partial checker output and unsafe handoffs | `TestClosedModelDomainsRejectUndeclaredValues`, `TestModelClosureRejectsDuplicateMissingAndUnreachableStates`, `TestFormulaFailureBoundariesPreserveOrderedEvidence`, `TestProfileAndCountBindingsRejectSubstitution`, `TestDecisionInventoryRejectsPartialAndUnexpectedOutput`, `TestStageOutputAndCommandBoundariesRejectUnsafeHandoffs`, `TestStageOutputRequiresExclusiveFlatArtifacts`, `TestStageMetadataAndNestedOutputsRemainClosed` |
| Replay source substitution, incomplete build approvals, output collisions and failed metadata export | `internal/researchcapture`: `TestCrossingReplayInputsRequireExactApprovedBytes`, `TestCrossingBuildApprovalsRejectMalformedAndOversizedRecords`, `TestCrossingBuildApprovalFilesRequireCompleteRecords`, `TestCrossingStagesRejectIncompleteInventoriesAndCollidingOutputs`, `TestCrossingExportRejectsUnencodableAndOversizedMetadata` |

## Runtime observation checks

The native observer tests are in `implementations/go/internal/runtime/crossingobserve`.
The classifier tests remain in the tooling checker.
A native Go call has its own entry point and result; it is not a relabelled Python observation.
The fixed native recorder exercises denied and unsupported public status reads with the native memory store and local stub.
It records no internal phase that the public interfaces do not expose.

| Python #972 or #1373 defect class | Go checks |
| --- | --- |
| Missing phase evidence, incomplete execution, unknown initial cut, witnessed contradiction | `TestMappingKeepsGapsContradictionsAndSafetySeparate`, `TestMappingWitnessOrderAndFinalOutcomeRemainBinding` |
| Final outcome differs from an earlier permit; witness ordinals change | `TestMappingWitnessOrderAndFinalOutcomeRemainBinding` |
| Corrupt audit, operation, identity, retained history, receipt, snapshot or revision | `TestNativeObservationDetectsPreservationAndIdentityFaults`, `TestNativeObservationChecksRealAtomicCommit`, `TestNativeCommitHeadsRequireTheCompleteBoundParticipant` |
| Refusal changes protected state or executes a backend | `TestNativeObservationUsesCurrentStoreAndPreservesUnknowns`, `TestNativeProvenAuthorizationPreservesBackendFailureAndLostAcknowledgement` |
| Lost or replaced prior records and audit at commit/readback boundaries | `TestNativeRefusalPreservesRetainedRecordsAndAuditAtEveryBoundary` |
| Retry uses a late audit to certify its starting state | `TestNativeRetryStartingStateRequiresThePriorAudit` |
| Native public API observations retain their actual identities, support result, commit and operating profile | `TestRecordNativePublicStatusCuts` |
| Null scalars, unknown fields, incomplete policy-cut coordinates | `TestObservationWireRejectsNullScalarsAndUnknownFields` |
| Invalid command input, failed output, cancellation, corrupt carrier evidence and store read failures | `TestNativeCommandPreservesFailureProtocol`, `TestNativeCarrierAndCommitBoundariesRejectCorruption`, `TestNativeWireRequiresCompleteBindingsAndIntegerCoordinates`, `TestRecorderPublishesNoCommitEvidenceAfterStoreFailure` |
| Missing refusal context, changed cut bindings and unowned terminal authorization | `TestRetainedRefusalRequiresCompleteStartingEvidence`, `TestAuthorizationRequiresAnOwnedTerminalCommit` |
| Callback changes the store; authorization precedes backend execution; backend refusal follows authorization | Existing `runtime/control`: `TestRuntimeGovernedActionRejectsSnapshotChangedByIngressResolver`, `TestRuntimeGovernedActionStoresAuthorizationBeforeDispatch`, `TestRuntimeGovernedActionRetainsBackendRefusalAfterAuthorization` |
| Transformation and final-sink enforcement | Existing `runtime/control`: `TestRuntimeCrossingTransformsAndCommitsBeforeDisclosure`, `TestRuntimeGovernedActionRefusesWhenItsFinalSinkIsUnverified` |

The Go ports of the provider, store, contract and control checks retain their own tests.
This change reuses those owners; it adds no second implementation of their admission rules.
Python object caches, monkeypatch mechanisms and removed publication commands have no corresponding Go API.
Their security obligations remain source binding, complete inventories, immutable output and independent result checks.

## Hosted evidence

The `go-model-check` job runs the complete fixed comparison inventory with pinned mCRL2.
The job checks the expected positive finite baseline after independent admission.
It retains the immutable candidate and source/build identities for #1804.
It also retains native coverage for the tooling and product modules separately.
The existing Python gates and published research captures keep their exact bytes.

A candidate contains the original comparison outputs and native observation inputs.
The validation stage recomputes models and checks witnesses rather than trusting a producer verdict.
Replaying these retained inputs validates their finite interpretation.
It supplies no independent reproduction, signature, proof certificate or runtime-realization claim.

The Go producer binds `go.mod`, `go.sum`, module checksums and its approved build inputs.
The Python tooling lock remains an input to the incumbent Python producer.
The Go producer has no Python compiler or runtime dependency.
Historical formal references to Python remain valid until evidence selection changes in #1804.
This change preserves those references and their captures.
