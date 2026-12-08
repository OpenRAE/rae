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

`AdmitSelection` binds the delivered v2 surface, exact selection, and native action request.
Live selection checks the delivered view digest and the current epoch and cut before it admits the action.
The service gives #1797 the domain interfaces for the HTTP adapter.
The current `ControlPlane` and `CrossingResolver` signatures remain valid.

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

## Golden corpus boundary

The participant status, context, episode history, and control occurrence routes have 27, 13, 16, and 20 captured cases, respectively.
The current Go corpus has no HTTP runner for these routes.
Core tests must exercise the same cases through participant-scoped entry points.
The HTTP adapter in #1797 supplies route and response evidence.
Verify the served results against the golden corpus once the adapter uses the Go participant services.

## Architecture and policy evidence

The architecture model owns Go packages, dependencies, and typed interfaces.
The package graph must preserve the runtime extraction boundary.
The Go design check must pass for the changed model before source implementation begins.
The current admission policy comes from the published contracts and the cited decisions.

See [ADR-083](adrs/adr-083-participant-tool-decision-surface-and-exposure-semantics.md), [ADR-095](adrs/adr-095-participant-decision-epoch-state-cut-and-delivery-semantics.md), and the [formal evidence targets](issue-1794-participant-evidence-handoff.md).

## Reference basis

- [Go 1.27.3 context](https://pkg.go.dev/context@go1.27.3), overview. Pass cancellation and time limits into resolver calls.
- [Go 1.27.3 encoding/json](https://pkg.go.dev/encoding/json@go1.27.3), `RawMessage` and `Decoder.UseNumber`. Preserve exact numbers and typed wire evidence at admission.
- [NIST SP 800-160 Volume 1 Revision 1](https://doi.org/10.6028/NIST.SP.800-160v1r1), Appendix E. Apply least privilege, mediated access, and fail-safe behavior to the actor, provider, and store boundaries.

<!-- go-api implementations/go/runtime/control 5f9f41b6b1c05efc06b29c097422167eaaf0c5470f2c47571367aa5e4517e963 -->
