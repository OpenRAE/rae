# Modular participant-control contracts

API-424 publishes portable records and a provider protocol for
[sem-235/rev1](../../../specs/formal/participant-semantics/modular-participant-control.md).
The architectural authority is ADR-108 at
`ebb70a34b8e7d1cc8964c443841ae57e12ed1014`. #1070 published the semantics, and it
merged at `65ca8e41`. These contracts do not install a provider and do not start
an effect. RUN-320 owns the orchestration.

## Applicability and dependency amendment (#1352)

[ADR-111](../../decisions/adrs/adr-111-control-applicability-and-effect-decisions.md)
and [CA-01–CA-09](../../../specs/formal/participant-semantics/control-applicability-and-evaluation.md)
define the revised meaning of coverage, predecessor inputs, state and effects.
The v1 runtime path does not implement this amendment. It has these limits:

- It checks the selection as a whole. It cannot express different sink subsets
  of one apparatus.
- The presence of a profile does not prove that the necessary slots are covered.
- `provider/v1` carries no new predecessor results.
- An optional failure can block the composition.

Old v1 evaluation records can keep claims that depend on a phase. A new v1
denial or withhold of a parent is applied before execution, as described below.
The v1 verification map stays limited legacy evidence. The explicit v2 path
below implements the revised relation.

The amendment keeps the full admitted apparatus and records the coverage at each
cut. It evaluates typed dependencies of slots and stages. An optional failure
stays isolated. A parent decision is separate from an effect that has its own
authority.

The [worked cases](../../research/control-applicability/cases.md) and the
[migration contract](../../migration/control-applicability-and-evaluation.md)
define the meaning and the adoption checks. The v1 schemas, `provider/v1` and the
retained history keep their original meaning. Issue #1365 publishes a separate
v2 form.

## IFC variability amendment (#1354)

[ADR-114](../../decisions/adrs/adr-114-ifc-profile-variability-and-publication.md)
and [IFC-01–IFC-07](../../../specs/formal/participant-semantics/ifc-profile-variability.md)
apply to information-flow control (IFC). They separate the authored, profile and
backend parts. They also define release by the owner of each obligation, and
support that is relative to a requirement.

The present support table names three facts. The security vocabulary is fixed.
The set of profiles and facts is closed. Support that is not exact is refused.
This amendment registers no profile and does not change those consumers. Follow
the [migration contract](../../migration/ifc-profile-variability.md) before you
claim owner-aware meaning or the revised support.

## Published boundaries

| Contract | Meaning |
| --- | --- |
| `participant-control-selection-v1` | Exact apparatus/profile/mechanism bindings, typed slots, applicability, acyclic dependencies and finite bounds |
| `participant-control-evaluation-v1` | Immutable admitted context, all typed contributions, declared/effective support, composition and separate realization receipts |
| `participant-control-teaching-profile-v1` | Closed wire projection of teaching-influence/rev1; two tokens, union propagation, retained memory and no release |
| `participant-control-selection-v2` | Complete admitted apparatus and profile obligations with per-slot support pins under `participant-control-applicability/rev1` |
| `participant-control-evaluation-v2` | Exact-cut coverage and applicable subset, slot/stage predecessor and state inputs, required support, unscheduled parent decisions, typed effect prerequisites and expected-head commit boundary |

The normative schemas are in `contracts/schemas/participant-runtime/`. Each
contract has a publication record and fixtures. The Go module embeds all five
schemas in the `implementations/go/contract` corpus. This is a profile for
participant control. It is not an SDL extension, an interoperability profile or
a backend-allocation profile.

`ParticipantControlProvider` is in `implementations/go/backend`. Its `Resolve`
method returns typed results and has no effect on the world. The operator makes
the provider.

Scenario content cannot name an import, an executable or a
configuration expression. The presence of a method is not evidence of a
capability. All requests and results are sealed, separate copies. A proposed
provider state is not a committed state.

`backend.ParticipantControlProviderV2.ResolveStage` is negotiated separately.
Each call names these items:

- one finite slot or stage;
- a set of typed predecessors, bound to their content;
- an exact context digest;
- the admitted state scope and version;
- the disclosure projection.

The typed result binds the digest of the full call. The provider gets no
credential, executable selector, private state body or general authority. A
backend of the operator resolves the references under its installed binding. A
type that matches the protocol never shows support.

For v2, the admission of `participant-control-evaluation-v2` checks the structure
and also needs an `admission.ControlResolutionContext`. Its resolver pins these
facts:

- the admitted coverage and the installed bindings;
- the exact results;
- the effective API-407 support;
- the references that are safe to disclose;
- the authorized effects.

Without the resolver, conformance reports `structural-context-required`. The v2
models separate an eligible evaluation from a committed intent and from the
realization by the owner. A prepared or rejected commit starts nothing.

The resolver also binds each state proposal and its commit time to a separate
write permission. Each realized effect needs these items:

- a retained claim with the full payload;
- an earlier committed evaluation at the original cut that could start it;
- effect authority for that cut;
- the applied receipt of the owner.

The original plan proves the phase, parent and predecessor conditions.

A lifecycle operation must come after the effects on the same live target. The
published fixtures show separate sinks, A → B → A, an optional failure, missing
coverage and a denial with its own audit. This structural evidence does not show
RUN-320 adoption or a backend realization. The
[migration contract](../../migration/control-applicability-and-evaluation.md)
defines the negotiation of readers and protocols, and the use of retained
history.

## Reference runtime v2 evaluation

`control.ControlInstallation` selects the retained v1 protocol or v2. A v2
installation pins the two published contract digests in `ContractDigests` and the
full `participant-control-selection-v2` record in `Selection`. Its `Stages` map
has one `control.ControlStageBinding` for each admitted slot:

- `UnavailableProjection` is the safe text for an unavailable result.
- `CommitOn` is the permitted commit condition: `evaluation`, `parent-release` or
  no write.
- `StatePredecessorSlotID` names a predecessor with uncommitted state in the same
  instance. The slot must also declare it as a dependency.

`control.NewParticipantControlBinding` checks the installation.
`control.ControlResolverV2` finds the full coverage and the support at the exact
cut. It then authorizes the projection of each stage. Its `Projection` method
gets the request, the slot and the predecessors. It checks the predecessor facts
and the disclosure authority.

It puts these exact inputs behind a reference that
is bound to their content. The provider reads that reference with its own content
resolver. A shared lookup is not an input. `ValidationContext` supplies the
API-424 v2 owner facts, which include the permission and the time of a state
write.

The runtime follows the graph of admitted slots, including A → B → A. Each input
binds the identities and digests of its predecessor results. It also binds the
committed state or the declared uncommitted state.

All necessary work is complete before optional work starts. Thus an optional
result cannot take an identity that later necessary work needs. An optional
identity that conflicts becomes a safe loss record with its own identity. A
record for blocked work shows missing work. It does not show that a provider ran.

A call uses the normal execution adapter and supervision limits. It runs in a
lane with one slot. After a timeout, the lane stays occupied, but effects,
control and storage keep their capacity. A late result cannot commit. A shutdown
still waits for the work to stop. This is not a sandbox or a forced cancellation.

A callback cannot call back into the runtime. After external work, the runtime
checks the snapshot revision, the owner generation and the stop state again. All
shared state is in one snapshot.

Thus one compare-and-swap covers the run, the
participant and the episode. Writers that compete need an explicit order. An
optional writer that competes is dropped with a loss record. A refused parent
keeps only the state changes that have their own permission.

These items join one atomic participant transition:

- the v2 evaluation, which cannot change;
- the accepted state proposals and the coverage;
- the digests of the results and intents;
- the use of the causal budget;
- the operation and the audit.

A provider supplies the commit status `prepared`. The transaction seals only the
new v2 records as `committed`. Before publication, it binds the operation
receipt, the admitted intents and the effects that can start. A readback from the
store shows durable acceptance. An old prepared record never changes. A failed
or uncertain commit permits no effect and no disclosure.

A history reader uses the recorded v1 or v2 marker. The store keeps the bytes,
claims and budgets of old records. A valid retained evaluation uses an attempt,
also after a change of interpretation. A shared v2 causal root includes all
participant histories of the store. It includes later v1 work after a change of
binding.

An executable v2 effect needs an installed owner at admission. At dispatch it
needs a new, limited read of the owner inputs. A necessary combination without
support blocks the parent.

An optional one becomes lost advice. V1 records keep
their original meaning. A new v1 denial or withhold of a parent applies before
execution, for each phase label. No v2 effect becomes a v1 request.

### Governed v2 effect execution (#1369)

`ControlPlane.DispatchParticipantControlEffects` uses the principal of the
original operation, claims in the scope of that actor and the normal operation
store. It supports these targets:

| Target | Owner and observed outcome |
| --- | --- |
| `handoff` | The exact compiled transition and both controller identities, through `ControlPlane.RecordParticipantControl`. |
| `inject` | The target pins the complete typed `world_request` (plan, bindings, input, placement/slot, head, request and occurrence identities). `ControlPlane.SubmitInject` submits that exact request, and missing v2 pins refuse admission. Applied requires the world's validated outcome and evidence. An optional delivery application uses `ControlPlane.DeliverParticipantInject` separately; a disclosure failure cannot undo or repeat the world effect. |
| `interrupt` / `cancel` / `execution` | An exact revisioned attempt through an installed cancellation policy, `ControlPlane.RecordParticipantControl` and `ControlPlane.DispatchParticipantCancellation`. Prevention is applied; completion wins as too late; missing cessation proof remains indeterminate. |

Old inject evidence without a `world_request` stays without it, so its digest
does not change. A new v2 producer or consumer must negotiate the updated schema
pins. Before any world effect, the delivery inputs also bind the participant, the
episode, the delivery address and the digest.

A resolver input cannot install a missing owner. Other combinations are refused
when a necessary slot is admitted. The call to an owner still checks the current
authority, the exact transition, the target scope, the policy, the evidence and
the time. The caller that starts the drain adds no authority.

A committed cancellation gets its own limited supervisory pass. It does not wait
for ordinary or old work. Ordinary effects keep their normal claim rule and wait
for the next ordinary pass. Each drain tries that pass after supervision, also
when a cancellation is unsupported or indeterminate. The mutation and recovery
barriers still apply.

A necessary predecessor leaves its original parent refused. Its exact applied
receipt can satisfy a new evaluation of the same subject, episode and causal
root. The admission of a parent and the application of an effect are different
facts from the owner.

A new admission record keeps both receipts. A rejected
control transition gives no admission receipt. An accepted cancellation gives
only admission. Application needs evidence from the cancellation owner that the
work was prevented. The success of an operation is not sufficient.

An optional typed `continuation` pins the original evaluation, its commit receipt
and the exact realized claims. With it, a dependent effect can start after its
predecessor applies, also after a restart. The original request, provider
results, keys and budgets do not change. Each new admission checks the effect
authority and the owner context again.

Before it admits new keys, the runtime also counts the current use of the shared
root. This includes evaluations that came between. It checks the limits for
effects and for each rule. A replay costs nothing.

Each pending call to an owner
checks the current approval again. This applies to an unchanged plan, a retained
continuation and a fallback after a refusal. A stored admission is history, not
a permission to execute.

A normal evaluation check refuses a continuation without its exact committed
source. Old records without the field keep their form. A consumer negotiates the
updated v2 schema pin. An effect with its own authority can remain after a
complete denial or withhold of the parent. Missing mandatory coverage or support
grants no effect.

The trigger commit, the effect claim, the owner operation and the realization
receipt are separate durable records. The owner operation names its claim as
parent. The runtime checks the realization binding when it makes a claim and when
it opens the store again. The outcome and its audit are published in one atomic
transition.

A failed effect uses its budget. If a dispatch is unknown, the runtime reads the
ledger of its owner and never repeats the effect. A second call by an owner must
keep the causal root and increase the depth. An exact replay keeps the original
identities and receipts after a restart.

After an interrupt, an accepted cancellation continues through the ledger of its
owner. The same identity and the one-use rule prevent a second cancellation at
the backend. Acceptance alone is still no evidence of application.

The public
[runtime control tests](https://github.com/OpenRAE/runtime/tree/dev/implementations/go/runtime/control)
cover these subjects:

- separate ingress and egress with an unchanged apparatus;
- A → B → A that depends on the content;
- the loss of a necessary dependency or of support;
- optional failures and timeouts;
- ordered and conflicting state;
- old callbacks and failed commits;
- the replay of mixed durable records.

The tests use synthetic owners and providers. They show runtime behavior only.
They do not show distributed atomic commits, external effects that occur exactly
once, or conformance of a production provider.

## Validation and authority

```go
package example

import (
    "github.com/OpenRAE/rae/implementations/go/base/ingress"
    "github.com/OpenRAE/rae/implementations/go/contract/admission"
    "github.com/OpenRAE/rae/implementations/go/contract/validation"
)

// received returns a validated record, not permission to execute an effect.
func received(validator *admission.Validator, encoded []byte, trusted admission.ControlResolutionContext) (validation.Value, error) {
    limits := ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}

    return validator.Validate("participant-control-evaluation-v1", encoded, limits, trusted)
}
```

The reader refuses duplicate members, numbers that are not finite, too many bytes
and too much depth. It also refuses unknown fields, a wrong domain or revision
and results of the wrong type. A public parser or resolver error contains no
rejected value. A direct validator error is an internal diagnostic. Do not
return it to a participant.

The trusted resolver makes the `admission.ControlResolutionContext` from the
admitted state of the operator. It never uses an index that the provider
supplied. The context gives these facts:

- the exact request and the artifacts that are safe to disclose;
- the installed bindings and the effective support;
- the resolved results and the effect permissions;
- the evidence of the normal gates and the owner receipts.

A hash of the evidence proves none of these facts. The API-409 and API-423
validators and the SEM-233 relation check keep their owners. An inject request
also joins the `participant-inject-delivery-v1` artifact and its visibility
basis. The owner of each other effect must authorize it before it enters
`authorized_effects`. That map binds the full intent digest to K.

For a backend manifest that was resolved separately, the support callback uses
`admission.ParticipantFeatureSupportGaps`. It checks the manifest content with
the API-407 rules for evidence and strength. The `participant_modular_control`
feature needs the selection contract and the evaluation contract. It does not
advertise support in any backend.

Declaration, installation, effective support and realization stay separate. In
revision 1, support that is not exact stays weakened or blocked. An authority
reference never makes it stronger and never removes another obligation.

Without a `ControlResolutionContext`, the fixture check returns
`conformance.semantic-context-required`. A schema check is not a trusted result
about meaning. The checks of the selection and the teaching profile cover the
structure only. These records belong to the processor and backend plane. They are
not history that a participant can see. Each disclosure still needs the normal
projection, authority, audience and final-sink checks.

## Identity and composition

K is the full key of an evaluation. It includes these coordinates:

- the admitted run, the apparatus, the participant and the episode;
- the subject, the crossing and its direction;
- the sink, the audience and the destination;
- the controller, the authority and the policy;
- the state cut, the expected heads, the inputs and the provider states;
- the memory, the clock, the order and the phase;
- the trigger, its predecessors and the causal counters.

A missing coordinate never matches everything. A changed selection needs a new
admitted request and cut. Old records do not change. Trusted state confirms each
change of selection.

The digest of a new record uses RFC 8785 JCS and SHA-256 over the full JSON
model. It includes explicit null and default fields. Arrays keep their order.

Contributor ids are ordered by `(instance_id, slot_id)`. Blockers and teaching
tokens are sorted and have no duplicates. The digest of the teaching profile
covers its full closed artifact. The SEM-233 profile keeps its own digest rule.

The digest of a crossing artifact covers the original form and adds no unset
optional field. The digests of an inject delivery and of a manifest cover their
full normalized model. A digest is not a credential or an execution identity.

Each selected slot has a result or an explicit record of absence. Mandatory facts
must resolve, and mandatory decisions must permit. All dependencies must be
satisfied. Negative advice is not a veto. Each contributor stays in the record
after a conflict, a failure or missing support.

An empty optional selection keeps the normal gates. Effects that interact and have
no order are a conflict. Different names do not show that they are independent.
Delay windows use one clock, and their common part applies. Transformations,
routes, handoffs or lifecycle requests that do not agree are a conflict. The
order of arrival selects no winner.

An order does not make two targets compatible. A pause, an interrupt, a
cancellation or a shutdown cannot come first when the target must stay live. This
rule protects an inject, a handoff, a permit, a delay and a transformation. The
runtime compares participant, episode and run scopes by their typed coordinates.

A target does not state its workflow or execution. Such targets therefore count
as the same target until their owner can express a compatible contract. The other
order, first the operation and then the shutdown, is a different case. Records of
an audit, a review or a denial do not need a live target.

A requested effect uses one of the closed MPC-09 forms. A review binds its
withheld parent, the obligation, the supervisor and the approval or denial. It
also binds the expiry or the point where work continues. A delay binds a clock
and a window. A lifecycle effect binds a scope, an operation and an authority.

Transformation and inject results keep a new identity. A necessary predecessor
withholds the parent until a new evaluation. Subsequent effects have separate
outcomes. The logical key is `(run, trigger root, rule id/revision, slot, firing
epoch)`.

It excludes the retry, the cut and the transport identity. The history
of each rule and the budget of each root are part of K. They must come from
trusted retained state. Conflicting content can be recorded, but no order selects
it.

K also carries `prior_effect_claims`, with a limit on their number. Each claim has
its key, its effect id and the digest of the full intent. The claims must match
the admitted run, the root and the retained epochs. The total count includes them
and can include other old claims. Only a key without a claim uses the budget for
effects, fan-out or depth.

An unchanged replay with no budget left can be recorded. It is not permission to
start the effect again. The same key with changed content is a conflict, also
when no budget is left. Duplicate identities keep each blocker and each
dependency. The first one to arrive does not win.

An owner receipt says applied, failed, indeterminate, unsupported or withheld.
Validation does not show any of these properties:

- atomic commits, recovery after a crash or execution exactly once;
- a current permission to start an effect;
- protection by the provider or a learning result;
- equivalence of backends or noninterference.

## Runtime orchestration (RUN-320)

The reference runtime uses these contracts and does not extend them.
`control.NewParticipantControlBinding` binds one admitted selection to the exact
providers of the operator and to one trusted resolver. It is in
`OpenRAE/runtime/implementations/go/runtime/control`. The operator passes the
providers as finished objects. No scenario field, import path, URL, environment
value or method check selects code. The backend must declare
`participant_modular_control`, or the binding is refused.

### Evaluation at a sink

There are three governed sinks: action ingress, control ingress and egress. At
each one, the runtime resolves the admitted request for the exact cut. It checks
the request against the live crossing:

- the participant, the episode and the direction;
- the audience and the controller;
- the subject, the event identity and the digest of the crossing record;
- the policy revision and each expected history head.

It then calls `ParticipantControlProvider.Resolve` of each selected provider one
time. The provider cannot call back into the runtime. The runtime makes a new copy
of each result. An error, a wrong result or an absent slot becomes an explicit
`failed` or `missing` result. No contributor is dropped, and a failure never
permits.

API-424 decides once what a composition *admits*. A proposal can be rejected for
a conflict, an old cut, weak or missing support, or a denial. No other part of
the runtime can turn such a proposal into a claim or a receipt.

The runtime uses `admission.DeriveControlComposition` of the contract owner. It
has no copy of a rule for blockers, conflicts or dispositions. The checked
evaluation is a `participant_control_evaluation_history` record. It joins the
atomic commit of the crossing before any backend call or disclosure. If the
composition is not eligible, the commit records its refusal. The audit then has
`control_evaluation_id`, `control_selection_id` and `control_disposition`.

The admitted context must also state what its causal root already used. The
runtime reads the committed history of that run and root. It refuses a context
that declares less than the history proves. This applies to claims, epochs,
effects and attempts.

The count of used effects is the highest value that a
committed context declared or admitted. Thus a root cannot use a budget twice,
admit a claimed key again or get new attempts without a limit. An evaluation uses
an attempt, also when it resolves no effect.

### Dispatch of effects

`ControlPlane.DispatchParticipantControlEffects` starts the admitted effects
after the parent committed. An eligible composition starts its subsequent
effects. If only necessary predecessors block a composition, it starts exactly
those. The parent then waits for a new evaluation at a new cut.

In a phase, the `predecessor_effect_ids` graph gives the execution order. The
order of the records does not. If a predecessor did not apply, its dependent
effect is withheld. Each effect is a new operation of the owner of its target
kind. An inject uses the governed delivery crossing. A handoff uses the RUN-310
controller transition.

The owner input must be the effect that the request names. An effect in the same
scope is not sufficient. Before the call, the runtime binds these items:

- for an inject: the result identity, the cut and the disclosure;
- for a handoff: the declaration, the expected revision and the completion
  obligation;
- for each owner: its crossing evidence, bound to the audience of the cut.

The resolver supplies these inputs. The caller that starts the drain supplies
nothing that an owner sees. If the resolver cannot supply an owner, or its input
does not bind, the effect is `unsupported` and nothing starts.

### Principal of an effect

An effect acts for the principal of the operation that admitted it. That
operation is the record whose transition added the evaluation. The ADR-104 store
names it as the head of the result history.

The runtime authorizes the caller of a drain before it reads committed state. The
caller needs an identity, a role that permits changes, and a binding to the
target and the participant. The caller can ask for execution but does not become
the principal. The runtime submits each effect as the original principal, with
only the bindings for this participant. Thus a principal cannot cause an effect
that it could not do itself. The refusal of an owner depends on that origin and
not on the caller.

The scopes of the principal are those of the time when its operation was
admitted. The runtime has no list of principals to check again. If you revoke a
principal later, an effect that it already caused is not withdrawn. The policy
check of the owner at the current cut still applies.

### Claims and outcomes

Before it calls an owner, the runtime records a durable claim. The claim keeps
the original actor, the scope, the target and the run. It names the original
operation as parent. Its key is the logical effect key above, under the original
actor. Each drain finds the same claim, so no drain can run an effect twice.

PC-11 gives an identity once for each key. A later evaluation that asks for the
same key reports the first outcome. It never claims the key for another origin.
The store also binds the claim to the content of the effect. A different record
under that key is refused. One held mutation covers the full drain: the scan, the
claims, the calls and the records.

The runtime reads an outcome from the owner operation of the claim. It reads in
the scope of that owner, so the record of another actor never answers. An accepted
receipt is admission and not application. A refused owner operation is `failed`.

If there is no owner record, only a refusal by the owner is an outcome. Any other
error is returned, and the claim stays open. Each owner writes its claim before
it acts. Thus an open claim without an owner record is the PC-11 proof that
nothing started. A later drain continues it. Work that possibly started is never
repeated.

A known outcome is recorded in the commit that closes the claim. The record is a
realization transition with an identity from its content. It never changes the
committed evaluation.

An uncertain outcome is not recorded, and its claim stays open. At startup, the
normal recovery classifies it. A later drain reads the owner record and does not
repeat the action. An uncertain predecessor permits no dependent effect.

A claim that recovery closed cannot change. When its owner proves the outcome, a
new record is added with a link to that claim. The store accepts it only after an
operator resolved the claim in the normal recovery. A drain never reports an
outcome as recorded before that.

A withheld effect and an unsupported owner are computed again on each drain. They
are not recorded, because they can depend on the caller. The runtime owns the
history. A backend result can carry it forward but cannot add, remove or change a
record. The store checks its format version when it opens. An older build refuses
a newer store, so it cannot write the store without the retained claims.

The old SEM-233 path for the final sink stays, but you must select it.
`Options.EnforceFinalSinkFlowControl` selects that adapter once, when the runtime
starts. The runtime does not search for a resolver method at each sink.

## Verification map

All paths are relative to the repository. The tests are limited evidence for the
contracts. They do not claim delivery by the runtime.

- [x] API-424: closed, versioned portable selection and public provider protocol → `implementations/go/backend`.
- [x] API-424: exact profile, mechanism, implementation, configuration, authority and evidence → `implementations/go/contract/admission`.
- [x] API-424: exact apparatus, participant, crossing, policy/cut, history, provider state and causality → `implementations/go/contract/admission/control_models.go`.
- [x] API-424: typed results, all contributors and explicit resolution/composition/realization dispositions → `implementations/go/contract/admission/control_composition.go`.
- [x] API-424: reuse incumbent carriers, distinguish declaration/installation/effects → `implementations/go/contract/admission`.
- [x] API-407: unambiguous participant feature support distinct from general realization → `implementations/go/backend`.
- [x] API-409: external proposal, approval/denial, direction, intervention, handoff, override and cancellation retain incumbent controller/order/policy/provenance/disposition → `implementations/go/contract/admission`.
- [x] API-423: plain-data ingress/egress, transformation, disclosure, intervention and inject with bounded provenance, without duplicate transport → `implementations/go/contract/admission`.
- [x] SEM-235: revisioned composition, closed domains, joins, source/propagation/memory/release and world-boundary semantics retain their existing publication → `specs/formal/participant-semantics/modular-participant-control.md:16`.
- [x] SEM-235: finite selections, mandatory/advisory roles, acyclic dependencies and absence/failure behavior → `implementations/go/contract/admission/control_composition.go`.
- [x] SEM-235: typed effects, fresh identity, exact causal scope and finite budgets → `implementations/go/contract/admission/control_effects.go`.
- [x] SEM-235: SEM-233 historical meaning retained through its owning validator → `implementations/go/contract/admission/control_models_test.go`.
- [x] issue: closed schemas, matching publication and valid/invalid portable fixtures → `implementations/go/conformance/contract_test.go`.
- [x] issue: independently installed backend consumer imports/resources → `OpenRAE/runtime/implementations/go/runtime/command`.
- [x] issue: no open taint/label/policy/effect/plugin/context/metadata authority or executable selector/private payload → `implementations/go/contract/admission`.
- [x] issue: method presence, importability or manifest term do not prove installed support → `implementations/go/processor/manifest_test.go`.
- [x] issue: multiple mechanisms, IFC-triggered inject and conflict without arrival-order winner → `implementations/go/contract/admission/control_models_test.go`.
- [x] issue: downgrade remains disclosed and non-eligible → `implementations/go/contract/admission`.
- [x] issue: stale cuts and dishonest capability contextual fixtures → `implementations/go/conformance/contract_test.go`.
- [x] issue: finite JSON ingress, including exponent-overflow rejection → `implementations/go/base/ingress/ingress.go`.
- [x] RUN-320: admitted selection bound to exact operator-created providers, never discovered code → `OpenRAE/runtime/implementations/go/runtime/control`.
- [x] RUN-320: exact-cut resolution, protocol invocation, composition and commit before any effect → `OpenRAE/runtime/implementations/go/runtime/control`.
- [x] RUN-320: append-only evaluation history in the ADR-104 store, across both supported stores → `implementations/go/contract/admission/control_composition_projection.go`.
- [x] RUN-320: schema 6 records the evaluation carrier; an older build refuses the store → `OpenRAE/runtime/implementations/go/runtime/store`.
- [x] RUN-320: governed effect dispatch through incumbent owners, idempotent on the logical key → `OpenRAE/runtime/implementations/go/runtime/control`.
- [x] RUN-320: the owner input is bound to the complete typed target before submission → `OpenRAE/runtime/implementations/go/runtime/control`.
- [x] RUN-320: durable per-root attempt consumption, not a per-request bound → `OpenRAE/runtime/implementations/go/runtime/control`.
- [x] RUN-320: the drain caller is authorized before any committed state is read → `OpenRAE/runtime/implementations/go/runtime/provider`.
- [x] RUN-320: an effect acts for, and is claimed under, the operation that admitted it → `OpenRAE/runtime/implementations/go/runtime/provider`.
- [x] RUN-320: the effect is submitted to its owner as the originating principal → `OpenRAE/runtime/implementations/go/runtime/provider`.
- [x] RUN-320: one held mutation spans the drain's scan, claims, submissions and records → `OpenRAE/runtime/implementations/go/runtime/control`.
- [x] RUN-320: a known outcome closes its claim and appends its realization in one commit → `OpenRAE/runtime/implementations/go/runtime/control`.
- [x] SEM-235: one definition of what a composition admits serves every consumer → `implementations/go/contract/admission/control_composition.go`.
- [x] RUN-320: the implicit SEM-233 resolver hook is replaced by an explicitly selected adapter → `OpenRAE/runtime/implementations/go/runtime/conformance`.

## Finite owner-qualified IFC profiles

Issue #1370 publishes a separate, exact two-owner profile and provider/v2
IFC facts with profile-owned obligations and admitted support promises. See
[owner-qualified IFC](owner-qualified-ifc.md) for token meanings, trusted source/sink
and per-obligation release resolution, negotiation, migration and exact limits.
The original security profile is unchanged. Publication does not install a
provider or imply external release realization.
