# Mixed participant composition: worked semantic cases

The authority is
[`mixed-cross-backend-participant-control-v1@rev1`](../../../specs/formal/participant-semantics/cross-backend-participant-control.md)
(`sem-234/rev1`). Three items are separate:

- #1013 supplies finite test cases for the meaning.
- #1014 publishes the portable contract.
- #1016 adds a limited reference coordinator to the runtime.

The first two are not a runnable backend manifest. The third does not turn them
into backend evidence. The semantic oracle is
[`composition_model_test.go`](../../../implementations/tooling/go/internal/formalmodel/composition_model_test.go).
Its cases are in
[`mixed_local_test.go`](../../../implementations/go/contract/admission/mixed_local_test.go).

## Published portable profile

The normative record is
[`mixed-participant-composition-profile-v1`](../../../contracts/schemas/plans/mixed-participant-composition-profile-v1.json).
It seals one root with these parts:

- the component identities;
- the allocation of compiled targets;
- the directed edges;
- the bindings between clocks;
- the mapping loss;
- the evidence obligations;
- a finite phase schedule.

Its RFC 8785 digest excludes only the digest field. The profile holds no trial
or run identity, no current phase and no retry state. It holds no backend
command, HLA/FOM handle, credential, host path or open metadata map. Each
alternative realization has its own root and digest. The admitted trial plan
owns their separate entry and run identities.

Validation has three stages:

1. The JSON reader refuses input over the size, depth or node limit. It also
   refuses duplicate members, numbers that are not finite, unknown revisions
   and a root that is not an object.
2. The closed model checks the root on its own. Keys must match identities, and
   each apparatus identity must be unique. Each reference must be complete. A
   target has one provider in each phase. The edges, the phase order, the mode
   rules and the root digest must be correct.
3. The contextual check uses trusted inputs. They are the scenario snapshot, the
   compiled target kinds, the manifests and the realization envelopes. It
   checks the API-407 support of each provider and the API-423 subjects and
   policy cuts. It also checks the time mappings, the authority, routing and
   disclosure coordinates, the evidence and the nested profiles.

The third stage does no I/O, compilation, provider selection, repair or
dispatch. It changes nothing.

The root model is in
[`mixed_local.go`](../../../implementations/go/contract/admission/mixed_local.go).
The graph checks and the relation checks are in the same
[package](../../../implementations/go/contract/admission). The generated
bindings must match the published schema. The fixtures cover alternative,
simultaneous-mixed and staged roots.

Conformance reports a valid model as `structural-context-required`. A schema or
a valid context does not show any of these properties:

- a runtime realization, a backend capability or interoperability;
- transfer or equivalence;
- information-flow control (IFC), noninterference or bisimulation;
- effects that occur exactly once.

## Common interpretation

The fixtures keep `scenario:one` and `policy:one` fixed. In the compiled scope,
`participant.alice` and `action.alice.inspect` map to the same `act` effect.
`nodes.target` maps to `target`, `observations.status` to `observe` and
`crossings.status` to `cross`. These names are examples and not new public
syntax. Because two kinds share one effect, the oracle can find two competing
providers. A check of the keys only would miss them.

`apparatus:a` declares simulation. `apparatus:b` declares emulation/operation.
The names themselves have no meaning. Each apparatus has its own clock and
known support. The edge `a → b / crossings.status` binds eight typed pins, each
with an identity, a revision and a digest:

- adapter;
- authority;
- action or observation mapping;
- participant policy;
- release basis;
- clock mapping;
- failure behavior;
- observer profile.

The edge also binds the two clocks and the declared loss. The support and
conformance facts are trusted finite inputs. A reference in a real manifest is
not proof.

The common cut names Alice, one episode, the operator, the active authority and
the policy revision. It also names the capability revision, the state revision
and the history heads. The SEM-230 projection model finds the participant
audience. A provider does not become a controller and gets no permission to
disclose.

## Reference runtime coordination

The runtime can install the bridge, coordinator and reader protocols with
`control.NewMixedRuntimeBinding`. The
[installation and execution model](../../migration/mixed-backend-execution.md#runtime-installation)
describes the evidence of each stage, the check of native results, supervision
and restart. The installation is trusted and local. A topology reference or an
old callback result is not evidence for it.

`control.ControlPlane` accepts a `control.MixedRuntimeBinding` only when these
items match exactly:

- the plan entry and the profile digest;
- the trusted context;
- the component manifests and realization envelopes;
- the runtime targets and the run scope;
- the transition evaluators.

An executable edge also binds a pinned bridge, the exact action subjects of the
source and the destination, and a time service. It also needs separate readers
for the destination and the audience.

Activation commits the first phase to `mixed_composition_states` and
`mixed_composition_history` in `runtime-snapshot-v1`. The history only grows. A
second activation is an exact replay or a refusal. It cannot replace the active
composition.

### Participant actions

A participant action still goes through the RUN-319/API-423 crossing and the
final-sink policy decision. In the same cut, the coordinator finds one active
participant allocation, one action allocation, the controller and the action
authority. If the providers differ, it also needs an executable binding for the
admitted edge.

The edge has a subject, an audience, a policy cut, a controller and a disclosure
authority. These and the final-sink decision must match the live crossing before
any bridge call. The binding keeps the compiled action address through the
action allocation of the destination. It compares the two clocks and the mapping
with the runtime readback. It gets an order grant and calls the provider one
time through the bridge.

The coordinator commits `decision` and `attempt` together before the call. It
then adds each result only with its own evidence:

- the backend result, from execution evidence;
- `delivery`, after the readback of the destination receipt;
- `observation`, after the readback of the participant and the audience;
- the declared mapping loss, when the bridge reports it.

A success flag, a mapping reference or a timestamp cannot make a later stage.
No component is called in these cases:

- a binding is missing or old;
- the time readback does not agree;
- the mapping is not clear;
- the subject changed without permission;
- the commit before the effect failed.

If execution is partial, an effect is unknown or a necessary delivery is not
proven, the operation is `INDETERMINATE`. It stays so until an explicit
reconciliation. A replay never repeats the bridge call.

When two mapped ticks are equal, the order check uses the microstep. The backend
gate can refuse a provider result. Such a result cannot publish success for
execution, delivery, observation or loss. A later readback failure keeps only the
stages that were already confirmed.

### Episodes, phases and restart

The initialize, reset, restart and terminate calls of an episode find the
allocation and the controller in the same way. They commit the decision and the
attempt before they call the component. Then they add the result, or a failure
fact after a refusal. The logical coordinator is never a fallback for them.

A phase change calls only the evaluator of the admitted `evaluator_ref`. It
applies the finite `progress_bound` and needs the stated evidence. If the active
components change, it also needs an executable native handoff.

The handoff gets a time grant and a clock readback. It calls the pinned transfer
service, and then it reads the native owner and the time state. Only a committed
transfer with the exact new owner commits the next phase and the `handoff` fact.
A failed or old transfer keeps the old phase. A pending or unknown transfer is
`INDETERMINATE` and blocks the work that depends on it.

The store puts the phase claims of a run and its mixed actions in one order
before any external call. Compare-and-swap on the history heads and the revision
protects the terminal commit.

After a restart, the exact component comes from the durable attempt. The logical
target is never a fallback. If a mixed edge was interrupted, a provider readback
alone cannot complete it, because its other stages are not proven. An interrupted
handoff keeps the old phase and an `INDETERMINATE` operation until its owner and
time are reconciled.

A partial crossing history stays in quarantine during a restart. An
administrator cannot accept it as a valid snapshot. The general acceptance of a
snapshot cannot clear an interrupted edge or handoff.

At startup, the runtime checks the other crossing histories and the part before
the interrupted crossing. The time and bridge callbacks get separate copies. If
a bridge changes its snapshot, the runtime refuses before the provider call.

### Limits and examples

This reference has one control plane. It makes no claim about these subjects:

- backend federation, agreement between controllers or leases;
- HLA ownership transfer or joint actions;
- IFC, noninterference or equivalence;
- external effects that occur exactly once;
- conformance of a production backend.

The executable examples are in
[`OpenRAE/runtime/implementations/go/runtime/control`](https://github.com/OpenRAE/runtime/tree/dev/implementations/go/runtime/control).
They install a bridge and a time service. They cover a complete mixed exchange,
separate delivery and observation, and missing bindings. They also cover an old
clock readback, a forbidden mapping change, partial and unknown results, replay,
and each handoff result. Run them in a checkout of the
[runtime repository](https://github.com/OpenRAE/runtime):

```shell
go -C implementations/go test ./runtime/control ./runtime/conformance -run '^TestMixed'
```

The receipts and the native owner are test services. They are not conformance
evidence for a deployed apparatus. The admitted-trial tests cover the identity
of linked trials. That identity is never a fallback inside one run.

## Published execution and readback contracts

Issue #1371 publishes a portable form of the trusted inputs above. A
[`mixed-backend-execution-binding-v1`](../../../contracts/schemas/control-plane/mixed-backend-execution-binding-v1.json)
record pins one edge bridge or one native transfer service.

It also pins its time
coordinator and its readers. The record belongs to one admitted edge or phase
change. Each role is a different service. An edge binding keeps the compiled
action address. It names the action allocation of the destination as the owner of
the effect.

A
[`mixed-backend-stage-report-v1`](../../../contracts/schemas/control-plane/mixed-backend-stage-report-v1.json)
record holds one fact. The fact is a time grant, an execution, a delivery, an
observation, a handoff or an owner readback. Each report belongs to one call of
the shared [backend operation protocol](backend-operation-supervision.md).

Pure validators join the bindings to the sealed profile and the requests to the
shared admission. They join the stage reports to the response and to the
committed time and composition readbacks. Each stage must name the service of its
role. A proposed success or known failure must equal the state that the published
model gives. That model applies to these records, not to the coordinator above.

The optional interfaces in `implementations/go/backend` describe bridges, time
coordinators and stage readers. A method or a contract declaration does not show
support. The coordinator above does not read these records. It uses its own
bindings, and this page claims no adoption by the runtime. The
[migration note](../../migration/mixed-backend-execution.md) gives the duties of
producers and readers, the stages, compatibility, examples and limits.

## Four worked realizations

| Case | Allocation and transition | Expected meaning and evidence boundary |
| --- | --- | --- |
| Alternative | One admitted plan assigns all required effects to `a`; another assigns them to `b`. Both hold scenario/policy fixed and have different entry/run identities. | Both satisfy the bounded allocation relation independently. Neither is runtime fallback for the other; no equivalence is inferred. |
| Simultaneous mixed | `a` realizes Alice's action; `b` realizes target state, status observation and the crossing. The directed `a → b` edge resolves its policy/release/time bindings. | One trial has simultaneous distinct forms. The oracle permits the symbolic exchange only after exact-cut admission and projection. |
| Linked inter-trial | The source uses `entry:one/run:one`; the target uses `entry:two/run:two`, with the same scenario/policy and explicit source tuple. | The link records separate trials. A changed scenario/policy cannot masquerade as an alternative of the same input. An emulation-derived simulator additionally needs MCB-029 dataset/model provenance; the link alone does not supply it. |
| Pre-admitted phase | Phase 0 uses `a` and `b`. Phase 1 allocates all four effects to `a`, with `b` inactive. The sealed `trigger:advance` rule commits only after outstanding work is empty. | The provider changes without changing plan, entry, run, controller or prior knowledge. Deactivation is not cleanup. A pinned inactive `b` cannot execute or receive an exchange in phase 1. |

The phase test first delivers `status` and then advances. The new state keeps
that knowledge and the full history. An old cut that is used again is refused. A
pending delivery blocks the change. If the store fails, the state does not
change. The trigger input of the oracle stands for a trusted evaluator result.

The oracle does not authenticate or evaluate a trigger.

## Progressive specification and independent data demand

The #1198 correction and accepted ADR-105 apply to composition:

- A selected abstract action model is complete at its own level. A realization
  does not have to build the operating system, packages, files or packets.
- An open scope permits a private choice inside the realization. An exact
  `inspect` constraint still applies. A candidate that changes the action to
  `attack` is refused. The private choice is not an authored entry or a new unit.
- The finite description relation selects one supported result. It does not show
  that all permitted results are supported. Composition adds the constraints of
  edges and authority. One result for each component is not sufficient if the
  results conflict.
- A choice report uses the requested projection and states `backend-selected`.
  It is not an observation and changes no authored constraint. The test puts a
  private route in the input and checks that the report omits it.
- If no experimental data is requested, no producer runs. If all actions are
  requested, the finite producer runs. It keeps data only on request and does not
  export it. An exact scenario constraint never requests data.

The test uses the current #1201 oracles for choice, choice reports and capture.
It adds no second engine. The larger #1201 cases stay in
[partial-description verification](../../research/partial-description/verification.md).
They cover two computers, three actions, Linux, Kali and separate demand.
Production preparation and observation keep their own contracts and limits. They
still refuse capture or export without support.

## Counterexamples and bounded outcomes

| Mutation | Oracle outcome | Preserved boundary |
| --- | --- | --- |
| Remove any edge pin or change its revision/digest | `edge-binding` | No identity or reference existence shortcut |
| Remove the required edge, reverse it, or swap endpoint clocks | `exchange-edge` or `clock-mapping` | Direction and time domains are explicit |
| Assign the overlapping participant/action scopes to different providers | `competing-providers` | Cross-kind scope coverage, not address spelling |
| Remove a required allocation or one provider's support/evidence | `incomplete-allocation`, `unsupported-effect` or `support-evidence` | Another provider's capability does not fill the gap |
| List another form without allocating any effect to it | `mixed-forms` | Membership alone does not realize a mixed composition |
| Add a late component or choose an inactive fallback | `unadmitted-member` or `inactive-provider` | Sealed possible membership differs from active authority |
| Change any expected controller, authority, policy, capability, state or history coordinate | `stale` | Recent timestamps cannot renew the old cut |
| Keep one controller identity but revoke its authority | `inactive-authority` | Identity is not permission |
| Emit secret membership alongside permitted status | `projection-widened` | Metadata is included before output; payload filtering alone is insufficient |
| Borrow another policy or authority with otherwise matching state | `policy-binding` or `authority-binding` | Reference resolution and actual cut binding are distinct |
| Omit the policy decision or use another revision/cut, even with no output | `policy-binding` | Empty projection is not exchange authorization |
| Supply incomparable events or cyclic order | `unresolved-order` or `invalid-order` | No timestamp or arrival-order tie-break |
| Declare coarsened timing without admitted loss | `unadmitted-loss` | Explicit weaker claims cannot satisfy stronger required comparisons |
| Fail commit | `commit-failed`, identical state | No symbolic effect or invented durable failure history |
| Commit an attempt with failed/unknown result | attempt recorded, knowledge unchanged | Commit/attempt is not delivery |
| Advance with outstanding work or an unknown trigger | `in-flight` or `unadmitted-trigger` | No hidden drain, cancellation or phase selection |
| Exceed the finite graph/order budget | `work-limit` | Whole refusal, never truncated admission |

The control-loop, world-assumption and membership axes have eight combinations.
Each valid combination is admitted. A closed loop still needs the admission of
its actions. A bounded open world does not supply an unknown mapping. Neither
axis sets the choice of materialization or the demand for data. The permutation
tests check that the list order does not change the schedule.

## Clause and assurance matrix

Each row is a definition in the normative specification. The tests can show that
the named relation is false. They do not show that production meets the full
invariant family.

| Clauses / owner | Definition and executable evidence | Limits |
| --- | --- | --- |
| SEM-234(1–2), MCB-001–009 | `admit`; alternative/mixed, all five scope kinds, support, overlap and permutation tests | Trusted compiled scopes/effective support; no trial compiler change |
| SEM-234(3), MCB-010–012 | Edge pin, endpoint, exchange and clock checks; mutation tests for every pin kind | Flat resolved graph only; no nested-profile resolver or artifact-content verification |
| SEM-234(4), MCB-013–022 | Exact cut, policy/authority joins, existing SEM-230 projection; metadata, revocation and single-controller tests | No provider handshake, new RUN-310 protocol or noninterference proof |
| SEM-234(5), MCB-027–034 | phase advance and trial links; changed provider, immutable identity, stale/pending/commit and history tests | Synthetic result and trigger facts; no cleanup or derived-model realization |
| SEM-234(6), MCB-035–037 | Cartesian axis cases and open-loop actuation refusal | Not description closure or a backend/product catalog |
| SEM-234(7–8), API-407, MCB-023–026, 038–041 | Directed partial-order closure, fresh cuts, explicit loss, refusal and commit tests plus `OpenRAE/runtime/implementations/go/runtime/control` | Trusted installed bridge and time services are required; the stub witnesses are not deployed backend conformance or a physical clock guarantee |
| MCB-042–045 / ASR-537 | Demonstration and separate-claim definitions; source/nonclaim policy checks | No executed apparatus demonstration, universal transfer, proof or backend conformance result |
| SEM-230 | Existing history-projection/crossing decisions plus `implementations/go/contract/admission/flow_models_test.go` | Retains admission, output projection, release, transformation, hidden/visible labels, policy change and quantified claim boundary |
| SCE-002 | `implementations/go/processor/trial/compiler_reference_test.go` and immutable phase-plan tests | Incumbent composition/parameterization/randomization are reused; mixed compilation is not claimed |
| API-423 | `implementations/go/contract/admission/crossing_context_test.go` plus edge policy/authority tests | Preserves typed ingress/egress, transformations, disclosure, intervention/inject stage lineage and out-of-line evidence; no generic transport |
| RUN-310 | `OpenRAE/runtime/implementations/go/runtime/control`, `implementations/go/contract/admission/control_fold_test.go`, `OpenRAE/runtime/implementations/go/runtime/control` | Incumbent lifecycle plus bounded admitted mixed-runtime phase handoff; no multi-controller consensus or leases |
| #1198 clarification | Existing description/lifecycle oracles composed by the new test | No mandatory internal recipe, universal capability or implied collection claim |

## Lineage and nonclaims

Use the [#813 source assessment](../../research/cross-backend-participant-control/prior-art-and-design-criteria.md)
and the [lineage mapping](../sdl/lineage.md#mixed-simulation-emulation-and-operational-composition).
Each source has a pinned edition:

- HLA gives earlier work on ownership and time services.
- NIST and co-simulation work gives explicit coupling and bridge limits.
- Cyber-range work gives the reason to separate transfer from equivalence.
- ADR-105 gives the correction for constraints, supported results and separate
  observation demand.

This page adopts no new API, product vocabulary or compatibility from a source.

The repository gates check that the publications agree. The reference coordinator
shows only its tested refusals at the control plane. The gates and the finite
oracle do not show these properties:

- backend conformance, interoperability or leases;
- control by two controllers at the same time;
- IFC, noninterference, equivalence or general transfer.

The definition of SEM-234 can be ACTIVE while the demonstration of ASR-537 stays
DRAFT.
