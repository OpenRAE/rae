# Participant scheduling and mixed runtime

This design covers issue #1795 on `go-cutover`.
The user approved the additive embedding API in the issue workflow.
The [preflight](issue-1795-runtime-scheduling-preflight.md) records the binding guards and source cases.
The Python implementation remains the behavior reference. Published contracts retain authority.

## Owners and interfaces

`runtime/control` keeps one admission and commit owner for each target and run.
Five private owners divide scheduling, native execution, resource accounting, injects, and mixed progress.
They share typed state and use the existing operation ledger.
They have no separate stores or grants.

`NewSchedulingBinding` admits the compiled model.
`Options.Scheduling` binds it to the runtime target.
`SchedulingServiceFor` returns the optional service on that runtime.

`ApplyScheduling` accepts `initialize`, `run-due`, or `reset-clock` and an idempotency key.
The reset request names a compiled clock. Other requests reject a clock argument.
Each call checks actor, target, run, admission state, and the exact installed model.
The service returns the existing operation receipt. Snapshot reads remain actor-bound.

`NewMixedRuntimeBinding` checks the admitted trial entry and its exact composition profile.
`Options.MixedRuntime` installs frozen component targets, native services, and phase evaluator maps.
`MixedRuntimeServiceFor` returns its optional service.
`ApplyMixedRuntime` accepts `activate` or `advance` and an idempotency key.
Only `advance` accepts a transition identifier.

`MixedBackendInstallation` binds one exact mixed backend declaration to its provider.
It also binds the shared-time runtime, order coordinator, and independent stage readers.
The reader map uses the service references in the declaration.
The setup checks service pins and rechecks the exact binding before each invocation.
It retains each accepted stage in the existing operation record before dependent effects.

An edge or handoff target cannot supply its own independent readback authority.
Phase evaluators receive detached state and return bounded facts. They grant no dispatch authority.

The existing backend ports run native work.
The resource owner reserves complete vectors against canonical physical pools.
It applies fairness and settlement as typed snapshot changes.
The inject owner keeps its current trigger, occurrence, delivery, capture, and readback operations.
Invocation tools use the existing parent-bound port and operation claims.
All these paths retain one interaction-conflict rule and one snapshot ownership map.

`ControlPlane.InvokeParticipantDelivery` runs one retained successful delivery once in its participant runtime.
The runtime requires a claim for `participant-invocation-tool-actions/v2` and an `InvocationCutResolver`.
The call checks read access, the participant, a running episode, and the delivery time window.
It claims one `composition-phase` operation with the key `delivery-invocation:` and the delivery operation ID.

Each tool admission and each dispatch get a new live cut and pass a `participant-crossing` crossing.
A controlled delivery checks its originating control against the live cut of the tool action.
A dispatch commits its crossing and the running child record together.
A child claim with a lost acknowledgement is kept only when the store holds the exact claim.

Each settlement appends three behavior events with a version 2 tool context and temporal assessments.
A missing outcome or an unresolved tool effect makes the invocation `indeterminate`.
At startup, recovery withholds an admitted child and makes a dispatched child `indeterminate`.
A hosted tool child always names a running `composition-phase` parent.

## Trust boundaries and data flow

```mermaid
flowchart LR
    Host[Trusted embedding host] -->|compiled model and exact component bindings| Setup[Typed binding admission]
    Host -->|monotonic pacer for the clock driver| Core
    Caller[Authenticated caller] -->|identity and bounded request| Core[Existing runtime control owner]
    Setup -->|checked frozen installation| Core
    Store[(Scoped atomic store)] -->|revision history and generation| Core
    Core -->|admitted policies and current state| Schedule[Scheduling and resource owners]
    Core -->|admitted profile and current phase| Mixed[Mixed coordination owner]
    Schedule -->|reservation and proposed dispatch| Core
    Mixed -->|phase cut and proposed dispatch| Core
    Core -->|committed claim and bounded request| Backend[Installed native backend]
    Backend -->|untrusted result and measurements| Admission[Existing result admission]
    Admission -->|checked result| Core
    Core -->|atomic records state history and audit| Store
    Core -->|scoped receipt and readback| Caller
```

The host retains credentials and native resources.
Core uses existing ingress bounds, schema checks, contextual admission, and error categories.
Foreign failures yield fixed errors. They cannot expose payloads or credentials.

Each runtime entry point returns a runtime fault or a context error. Any other error becomes a fixed fault that keeps it only as its cause.
An evaluation that releases a waiting participant needs participant-action authority before its scheduler pass.
Portable contract checks do not prove live actor authority, capacity, or delivery.

Claims precede effects. Failed claims and failed pre-effect commits invoke no component.
Results must match the request, episode, generation, revision, and history cut.
Unknown effects retain their reservations and block dependent progress.
Cancellation acknowledgements do not prove physical cessation.
Reset preserves persistent resource owners and fences stale completions.

Mixed phase history remains append-only. Required stage evidence precedes dependent dispatch.
Each mixed state read and write checks the full composition event chain and its state fold.

## Compatibility and verification

The public declarations record exact additions. Existing signatures remain unchanged.
No published schema, Python source, formal model, or historical capture changes here.
The removed scheduler proof contract stays removed under #1940.
Participant isolation remains required. Trial parallelism is a separate rule.

Tests cover deterministic scheduling, complete-vector accounting, fairness, and isolation.
They also cover hosted claims, inject authority, mixed stages, and recovery.
The regression map names each relevant Python defect case and its Go test.

Golden runners compare the exposed surfaces. Missing runners cannot count as passed parity.
Local checks use selected cases. CI owns full tests, mutation tests, and fuzz tests.

`processor.ParticipantActivityInteger` supplies pure participant-profile draws.
It uses the shared random-stream engine behind the public processor boundary.
Runtime retains eligibility, occurrence, retry, and live dispatch state.

The next backend, meter, profile, or clock mapping enters through existing typed owners.
No new workflow engine, registry, policy language, service, or external dependency is needed.
The runtime split keeps live execution with runtime and portable contracts in `rae`.

`SchedulingService.DriveClocks` paces runtime-authority clocks in real time.
The user selected a caller-run driver. The host runs it on its own goroutine.
It blocks until the context ends or the driver fails.
`Pacer` supplies monotonic time. Tests inject a fake pacer.

Each step advances the clock to the next participant cadence or runs due work through the existing scheduler pass.
A wall deadline grants no right to execute. The scheduler checks the committed coordinate again.
A driver failure stops admission and commits one failed operation with the pacing-loss service state.

<!-- go-api implementations/go/runtime/control c739fe7eac1ff14756735e115cad673d950dfb237e969bf96a661076b14f49e6 -->

`MixedBackendService` carries one authenticated `MixedServiceIdentity`, declared contracts, and exactly one installed role.
The binding requires independent bridge, coordinator, and reader implementations.
`MixedBackendInstallation` also names trusted time readback and native evidence resolution.
Setup uses `admission.CheckMixedBackendBindings`. Each invocation checks current willingness separately.

`MixedRuntimeInstallation.Manifests` gives the admitted manifest for each component.
Setup checks its identity and digest against the profile reference.
Setup then compares the normalized contract form of that manifest with the component target manifest.

`provider.InvocationState` retains the mixed binding, the committed time and composition cut, and the post-effect time readback.
It also retains at most 64 stage reports. The reports are append-only, and the cut is immutable.
Each participant action, crossing, and lifecycle path checks the installed mixed runtime before its claim.

`ControlPlane.RecordParticipantOutcome` produces one local outcome report from the committed state cut.
`ParticipantOutcomeRequest` names the participant, episode, outcome, event, rule, and the expected revisions.
The identity must have participant control scope for the participant.
A behavior specification for the participant or its role must declare the rule.

The report commits through the participant outcome history head. A retry with the same event returns the retained receipt.
A changed retry, a stale snapshot revision, or a reused event identity causes a conflict.
Before the commit, the runtime replays each stored report against its recorded behavior cut.

`NewParticipantEpisodeBinding` admits the compiled model and one implementation for each participant that an episode policy governs.
Each selection must agree with its manifest, the manifest digest, and the two episode contracts.
`Options.ParticipantEpisodes` installs the binding.
The outcome, scheduling, episode, mixed control, and inject delivery bindings must use one compiled model.
The target must declare a participant runtime, the episode contracts, and a compatible runtime and backend.

The runtime refuses a reset, restart, or terminal reason that the policy does not admit. It refuses before the backend call.
The runtime does not admit returned or restored episode history that contradicts the policy.
A refused request or result reports `runtime.participant-control.admission-unverified`, as the reference does.

A scheduler pass checks each dispatched result and its own result against the policy.
A dispatched result that the policy does not admit stays indeterminate, and the pass fails.
A plan with episode policies needs the binding of its exact model.

Plan registration also refuses a plan that no installed driver can run, as the reference does.
`DriveClocks` does not drive an externally paced clock or a wall-paced clock that the runtime does not own.
A shared-time action needs an autonomous execution policy or the installed delivery tool driver.
That driver runs a relation for the exact model only when the relation reaches the delivery participant and matches one execution offer.

`ControlPlane.ParticipantExecutionState` reads one execution service at the committed cut.
It requires the backend readback to equal the committed state.
It refuses an unknown or invalid scope as not found. It audits the read.

`ControlPlane.ResolveBackendAbsence` records an operator resolution child for an indeterminate backend invocation.
The operator must have issued the cited reconciliation control with the same scopes.
The latest response to that control must report absence and established cessation.
The evidence owner of the original invocation verifies the response. A mixed invocation uses its original installation.

The child request commits to the control identity and to the evidence digest.
The internal `delivery.AbsenceResolutionCommitment` computes this commitment for the store claim check and for the runtime.
The parent record and its reservation do not change. A valid child releases the reservation for later admission.
A changed cut, a reused parent key, or unverified evidence causes a refusal.

Issue #1796 adds the approved optional `TargetOptions.Name` field.
The admitted target scope uses this configured name, or the manifest name when absent.
The backend manifest retains its original identity and commitment.
See the [target identity decision](issue-1796-target-identity-api.md).

## Extension diagnostic privacy

Backend result diagnostics use the [shared approved projection](issue-1796-extension-diagnostics-api.md) before operation status or returned apply results leave the runtime.
The existing schema and count limits still apply. Malformed results remain refused.
Codes and messages from extensions do not become public runtime diagnostics.
Runtime-owned terminal records and the fixed clock-driver failure record retain their existing safe diagnostics.

## Governed actions with mixed control

The maintainer approved the [#1798 admission extension](issue-1798-go-crossing-design.md#approved-runtime-admission-extension).
The installed model and retained control history determine whether an action needs linked approval.
Retained proposals, approvals, and denials cause refusal even without a supplied selection.
A reusable permission alone does not require every action to have a proposal.
Legacy declarations and finite-script approval transitions also keep their refusal.

Other unselected actions can proceed.
The existing crossing, final-sink, provider, claim, and owner checks still apply.
Selected actions with mixed control retain their refusal until the runtime can verify linked approval.
