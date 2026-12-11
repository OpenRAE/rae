# Go participant semantics design

The Go runtime must preserve the participant decisions, history, and evidence of the Python reference.
Published contracts supply the wire forms. The staged Go packages follow the runtime split ownership plan.

## Owners

| Package | Owns | Existing boundary |
| --- | --- | --- |
| `contract/admission` | Portable validation and exact reference joins for versioned control, crossing, decision surfaces, information state, and flow relations. | `Validator.Validate`, the typed validation contexts, and admitted fragments. |
| `processor` | Derivation of participant decision surfaces and exposure from compiler authority, participant context, and witnessed state. | The compiled runtime model and the participant context and action types. |
| `runtime/control` | Live control evaluation, crossing decisions, governed carrier validation, durable evidence, effect dispatch, and recovery. | The participant methods on `ControlPlane`, the installed control and crossing resolvers, and the final-sink resolver. |
| `runtime/result` | Readmission of backend results with live participant context and the exact predecessor snapshot. | `Context`, `AdmitResult`, and `AdmitApplyResult`. |
| `processor/analysis` | Finite opacity analysis and its evidence. | `AnalyzeContext` with the admitted analysis request. |

Use the existing generated bindings for each wire version.
Share checks for participant, episode, scope, revision, and predecessor coordinates across versions.
Keep the v2 stage, commitment, and declared state rules at the version boundary.
`admission.DeriveControlComposition` uses the same outcome, blocker, and contribution rules that validate each wire version.
The runtime supplies the inputs and independently validates the evaluation and live context before it commits a decision.

## Public interfaces

The crossing resolver returns the authorized result subject and transformation evidence.
An installed crossing resolver can also implement `CrossingActionTransformer`, `CrossingControlTransformer`, or `CrossingViewTransformer`.
These interfaces use the existing bounded callback path.
`CrossingView` carries exactly one view in its published type.
The runtime checks and copies each returned carrier before it checks the final sink or publishes the carrier.

`ParticipantServiceFor` binds `ParticipantService` to the runtime owner and the host's decision resolver.
Its read methods return the published status, context, or history carrier and the source revision.
Live retrieval checks participant scope before it derives a view from a snapshot.
The host supplies a participant grant for a read without a crossing resolver.
A read with a crossing resolver checks its participant and audience binding.

A caller-supplied directed view keeps its source revision in the original request commitment.
The runtime uses the exact view content to identify a new subject in crossing history.
A runtime-derived view can normalize its generated revision when it identifies reproducible content.
Each generated context reference that the runtime normalizes must name the view's source revision.

`AdmitSelection` binds the delivered v2 surface, exact selection, and native action request.
Live selection checks the delivered view digest and the current epoch and cut before it admits the action.
Governed selection requires the crossing audience to match the delivered surface's assurance audience.
The service gives #1797 the domain interfaces for the HTTP adapter.
The current `ControlPlane` and `CrossingResolver` signatures remain valid.

`RecordParticipantControls` admits a group of one to 256 explicit applications.
Each `ParticipantControlSubmission` carries a sealed intent and retry key.
The runtime checks episode scope and rejects duplicate effective orders before it writes a record.
It serializes control submissions during the group and evaluates each item in ascending effective order.
The order preserves the item's original expected revision and history head.

Each item uses the current committed cut and the same atomic write and audit path as a single submission.
An error ends the group and returns the receipts committed before that error.
Snapshot comparisons and the existing stop and authority checks continue to apply between items.

`admission.MaxParticipantControlOccurrences` defines the semantic occurrence count limit at one million.
The occurrence reader and application check share that limit.
Snapshot node, value, and byte budgets still constrain the retained document.
SQLite verifies the retained shape and refuses invalid rows without writing a replacement.

`processor.ProjectParticipantDecisionSurfaceV1` and `ProjectParticipantDecisionSurfaceV2` project an authored form at a snapshot cut.
They derive visibility, tool affordances, and action shape from the compiled model.
`ParticipantDecisionAnchorOrder` shares the v2 anchor check with selection admission.
`DecisionExposureResolver` supplies the exact apparatus, policy, and per-item authorization.
The processor checks those sources against the view and validates the result with the published contract.

`admission.ParticipantControlEffectRequest` and `ParticipantControlEffectRequestV2` seal the current published effect request types.
Effect dispatch still checks the retained origin, the logical effect key, and the authority of the effect owner.

A v2 continuation carries the same admitted request, stage results, and effect graph as its committed source.
The runtime resolves the source and owner receipts from the run store and supplies current causal consumption to contract admission.
The continuation grants only newly ready effects that the current budget and trusted authority still permit.
An interrupted claim remains in the ledger. A replacement claim binds that claim and passes the unresolved-operation barrier.

After an installation changes version, the runtime validates each retained evaluation against its original contract and operation origin.
If the resolver for its version is absent, the active resolver can supply the historical validation context.
The history still counts towards shared causal budgets. Validation alone gives no authority to dispatch its effects.
An unavailable or incomplete historical context prevents the store from reopening.

The evaluation reader and writer apply the same row size limit.
Before a v1 effect claims work, the runtime checks space for the result in evaluation history.
Identical requests from v1 result slots give one dispatch. Different requests with the same effect identity remain invalid.

### Participant effect ledger reads

`runtime/provider.OperationChangeReader` supplies changed operation records, a cursor, and the optional snapshot revision from one store transaction.
The cursor includes operation-only commits that leave the snapshot revision unchanged.
The store returns a full reset when the caller has no cursor or the previous cut is unavailable.

The runtime checks each changed record's identity and scope before it publishes a new read view.
It reuses the operation view when the cursor is current. The view gives no new effect authority.
Snapshot, origin, provider, and effect proofs still pass through the existing admission checks.

After a drain, the runtime can retain settled results for one participant when the verified history accounts for every logical effect in that drain.
The next caller still needs the participant grant. The store must confirm both the operation cursor and snapshot revision before the runtime can return the settled results.
An unresolved effect, an unavailable revision, or a changed cut takes the regular admission path. A settled result cannot authorize new work.

The snapshot-bearing store operations keep their current contracts. A store can add the change reader without changing its existing methods.
The runtime keeps one current operation view per owner. The next valid read repairs an invalidated view.

`runtime/store` writes the cursor and a bounded journal entry in the operation write transaction.
The journal keeps one record reference for each recent change. Memory, SQLite, and PostgreSQL use the same journal code.
A repeat read at the current cursor visits no operation records. A delta reads the changed records and checks their claim bindings.

A cursor outside the retained range requests a new complete view. Cursors are valid within one admitted store session.
The ledger uses a separate metadata cell. Existing ledgers require no snapshot or operation record migration.

## Data flows and trust boundaries

```mermaid
flowchart LR
  H[Trusted host] -->|Actor and scope| R[Runtime control]
  C[Caller] -->|Request and retry key| R
  M[Processor model] -->|Candidate and exposure facts| R
  R -->|Detached request and exact state cut| P[Installed policy and control providers]
  P -->|Decision and supporting evidence| R
  R -->|Typed contract and trusted references| A[Contract admission]
  A -->|Admitted content or refusal| R
  R -->|Exact governed subject and history heads| F[Final-sink resolver]
  F -->|Bound flow relation| R
  R -->|Atomic decision, history, and audit| S[(Runtime store)]
  S -->|Retained record and revision| R
  R -->|Admitted effect| B[Backend]
  R -->|Receipt or admitted view| C
```

The host supplies the identity. The runtime binds the participant, episode, audience, and controller to that identity.
Provider output crosses an admission boundary. The runtime admits each response before it uses the response to change state or disclose data.
The runtime verifies the stored history at startup before it accepts a restored state.

### Decision and effect order

1. Admit the caller and bind the original request to its retry key.
2. Resolve the decision and applicable controls against the live cut.
3. Validate any governed result against its subject and required predecessors.
4. Require the exact final-sink permit for the governed content.
5. Commit the required authorization evidence before dispatch or disclosure.
6. Record the observed outcome through its owning interface.

The decided, transformed, delivered, and observed stages remain distinct.
An ambiguous result stops the affected effect path. A retry resolves the retained operation and its protected state.

## Security claims to verify

| Asset and threat | Required control | Test boundary |
| --- | --- | --- |
| Participant state and view exposed to another scope | Actor, participant, audience, controller, and episode match at admission and delivery. | Wrong audience, wrong actor, stale epoch, and unavailable exposure authority. |
| Payload redirected after admission | The runtime validates the actual governed content against the authorized subject. | Transformation with the wrong result digest, markings, participant, or predecessor. |
| Counts, timestamps, or evidence reveal an opacity predicate | Only the exact supported profile enables enforcement. Its approved channels produce the contained observation. | Compare paired runs and restored bindings. Remove one trusted support coordinate or channel. |
| Confidentiality or integrity bypass at the final sink | Validate every independent obligation and the current history and sink coordinates. | Missing permits, another owner's release, expired evidence, and a moved history head. |
| Backend effect repeats after retry or restart | Retain original request commitment, atomic history cut, and effect identity. Revalidate each durable reference. | Repeat a request and inject conflicting revisions or an uncertain backend outcome. |
| Provider can re-enter mutation or change trusted input | Detach input and use the existing bounded callback and mutation fence. | Timeout, callback failure, mutation attempt, and invalid callback output. |

The finite opacity profile limits the verified observation channels.
The crossing case map carries the same assurance limits as its source capture.

A governed crossing retry checks its retained opacity bindings before it returns the result.
It follows the request and decision pairs between the operation's original and committed crossing heads.
Ingress readmission adds another pair after a transformation.
The runtime checks each binding against the current trusted support for the participant.
New or withdrawn support cannot release a result from an earlier binding.

## Golden corpus boundary

The Go `internal/parity` package owns the replay of 180 standalone participant HTTP cases.
The route adapters share the fresh in-memory stub fixture and the reference clock.
The replay uses archived requests and trusted test identities with the public Go control APIs.
It compares status codes, selected headers, and receipt content after validating the generated operation identifier.

Delivery submission uses the published application contract after strict ingress.
Cancellation dispatch requires the operator role. The cancellation adapter withholds the existence of an operation when the runtime denies access.

The Go runtime test also replays the eight-request episode trace over loopback.
That trace compares changes across requests with the Python capture.
The production HTTP adapter in #1797 supplies its own route, authentication, and response evidence.

The `runtime/control` tests observe the ingress revision while a policy callback runs.
A concurrent snapshot change must prevent the action claim and backend call without advancing the policy cut.
The directed delivery test observes a later governed tool action in the same episode and the settled action after an interrupted caller.
That observation uses the existing delivery and action APIs. The scoped invocation tool port from #1829 remains a Python runtime owner.
These checks use existing packages and add no exported Go identifiers.

## Architecture and policy evidence

The architecture model owns Go packages, dependencies, and typed interfaces.
The package graph must preserve the runtime extraction boundary.
The Go design check must pass for the changed model before source implementation begins.
The current admission policy comes from the published contracts and the cited decisions.

For PBM-13, refuse any scoped tool affordance in a v1 behavior profile, even when the selector includes the current participant.
In v2, apply the tool selector after checking the action and observation boundary.
A missing selector match leaves the action available under its own checks and omits the tool.
For both forms, keep one surface reference per tool in first-use order and retain the reference on each applicable action.

See [ADR-083](adrs/adr-083-participant-tool-decision-surface-and-exposure-semantics.md), [ADR-095](adrs/adr-095-participant-decision-epoch-state-cut-and-delivery-semantics.md), and the [formal evidence targets](issue-1794-participant-evidence-handoff.md).

## Reference basis

- [Go 1.27.3 context](https://pkg.go.dev/context@go1.27.3), overview. Pass cancellation and time limits into resolver calls.
- [Go 1.27.3 encoding/json](https://pkg.go.dev/encoding/json@go1.27.3), `RawMessage` and `Decoder.UseNumber`. Preserve exact numbers and typed wire evidence at admission.
- [NIST SP 800-160 Volume 1 Revision 1](https://doi.org/10.6028/NIST.SP.800-160v1r1), Appendix E. Apply least privilege, mediated access, and fail-safe behavior to the actor, provider, and store boundaries.

<!-- go-api implementations/go/runtime/control 714e1bd4c45f6e950e57f3cd6432013f6f475a5bec31fd215b19375fba6d2b9a -->
