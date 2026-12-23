# Execute an externally triggered inject

Retain a checked world-effect result for one authored inject occurrence.

## Before you start

Use the tested Go checkout from the [quickstart](../quickstart.md) and an explicitly installed backend-owned provider.
Keep the original compiled plan, live snapshot, target/run scope, and private operation store.
Obtain the host's operator/backend authority and an exact execution permit.
You need permission to change the selected native nodes.
These steps can execute source code and change infrastructure state.
Verify the provider's readback, cessation, and cleanup procedures before submitting an occurrence.

An operator with the right role can trigger one authored inject against chosen
live nodes. Use `ControlPlane.SubmitInject(ctx, identity, request)` or
P2 `POST /injects/trigger`. The runtime uses its existing operation ledger,
supervision and store. A queued snapshot or accepted receipt proves no world
effect on its own.

## Configure an executing provider

OpenRAE ships no executing inject provider. The default stub target refuses
occurrence commands. A backend distribution supplies the provider. OpenRAE 7.0.0
was the last release to bundle the reference OCI provider. Read the
[concrete backends migration](https://github.com/OpenRAE/sdl/blob/main/docs/migration/concrete-backends.md).

Configure the provider through the existing control-plane seams:

1. Provision the selected nodes with the backend's own target. Keep their live
   snapshot and target/run scope.
2. Pass the backend's `control.InjectExecutionResolver` as `Options.InjectExecution` to the
   control plane. Pass its `result.EvidenceResolver` as
   `Options.Evidence`. Use the same retained snapshot and store.
3. Register the original execution plan through
   `ControlPlane.RegisterPlannerProducedPlan`.

The provider acts as the target's operation provider. It must refuse other
commands. The host checks who supplied the source, issues permits and keeps
scopes apart. Keep the store, provider setup and record reader private.

A provider must read each binding's target state before and after the source
runs. An applied effect needs the expected after state and proof that the
source stopped. A provider that cannot prove both facts must report an unknown
effect. It must not report success.

## Trigger and read back

Send a strict `inject-trigger-request-v1` body using the exact plan, inject,
bindings, target/run, placement, fresh occurrence and retry key. The trusted
permit binds that exact request and its predecessor/order position. The first
head is `inject-order:genesis`. The installed permit owner supplies later heads from the retained, defaulted occurrence chain.
The Go runtime checks that chain before it admits another claim.

Arrival order does not issue a
permit or repair a stale head. An exact retry returns the original receipt.
It grants no dispatch or new budget. A fresh repeat needs a fresh occurrence
and key. It also needs a new permit and a valid world precondition.

P2 authenticates before body decoding, counts at most 256 KiB, limits JSON depth
to 16 and rejects duplicate members, nonfinite values and unknown fields. An
optional `Idempotency-Key` header must equal the body's `request_key`. Mutation
requires target-bound operator/backend authority. All responses use
`Cache-Control: no-store`. Unknown and unauthorized operation reads both return
404. P0/P1 SDK hosts supply the trusted caller identity.

| Read | Meaning |
| --- | --- |
| `GET /operations/{id}` | Existing operation state and diagnostics. |
| `GET /operations/{id}/inject-occurrence` | The committed request, actor admission, source/plan/realization and ordering pins. |
| `GET /operations/{id}/inject-outcome` | Validated per-binding world-effect facts, independently of participant results. |
| `GET /operations/{id}/inject-result` | The retained checksummed associated-artifact manifest. |
| `GET /operations/{id}/inject-artifacts/{artifact_id}` | Retained approved evidence bytes as a binary attachment; the ID is never a filesystem path. |
| `GET /operations/{id}/inject-correlation` | The exact successful occurrence/outcome/result join, only after verified application and successful settlement. |

The corresponding SDK methods are `InjectOccurrence`, `InjectOutcome`,
`InjectResult`, `InjectArtifact`, and `InjectCorrelation` with
explicit context and trusted identity. They apply the existing actor/scope read policy.
The store commits evidence manifests and bytes with the outcome. Later target
changes and restart do not change that record. Keep evidence non-secret.
This realization does not accept secret inputs or store secret outputs.

## Failure, recovery and supported scope

Admission refusal creates no accepted occurrence or dispatch. A refusal after
the atomic claim cancels the operation and keeps that claim. An entrypoint that
exits with an error may still change the world. Such an operation fails and
yields no success correlation.

Unknown bindings, unproven cessation, readback
failure and crashes cannot become success. Unknown effects keep their invocation
reservation. They never restore consumed dispatch authority.

P0 holds process-lifetime state. P1 and served P2 retain claims, ordering,
evidence and startup state in the existing store. The Go ledger uses format version 1 with one owner.
It refuses Python-written stores.

Historical Python schema migrations do not make those stores readable by Go.
Records gain no invented occurrence or readback. Reopening never reruns an effect on its own.

Reconciliation can append checked, linked facts. It cannot rewrite an immutable
indeterminate outcome or grant another dispatch. An accepted control request or
local timeout does not prove that native effects stopped.

Each provider declares the bindings, placements and parameters it supports.
The portable contracts cover more cases than one provider can realize. The
store checks unique occurrences, schedule slots and the full order chain for
every admitted provider. History holds at
most 1024 claims. It is never truncated to admit more work. P3, multiple owners
and exactly-once backend effects are unavailable.

World execution needs no participant declaration. Correlation grants no
participant disclosure, delivery, observation or controller authority. Existing
consumers must authorize their exact join and final sink on their own.
Legacy plan-start receipts, authoring and participant anchors retain their
original meaning. See the [contract reference](https://github.com/OpenRAE/sdl/blob/dev/docs/explain/reference/inject-occurrence-contracts.md)
and [control-plane guide](control-plane.md) for the transport/host boundary.

## Evidence

The OpenRAE unit tests use substituted providers. They check runtime and binding
behavior, not concrete native support.
Concrete provider evidence belongs to the backend distribution's own release
gate. Full integration runs remain in CI/CD.

## Compose an explicit participant delivery

World execution and participant delivery use separate operations. Install
the binding from `control.NewInjectDeliveryBinding(compiledModel, resolver)` as the
control plane's `Options.InjectDelivery` option, alongside its crossing-policy owner
using the original compiled model.

The model must retain the original instantiated compiler context. The projection
owner implements `InjectDeliveryResolver.ResolveDelivery`
and returns `control.InjectResolution`: a governed content carrier, crossing
evidence and the trusted logical-order cut.

The carrier pins the declared result item, observation boundary and disclosure basis. It supports bounded UTF-8 or
base64 content with an explicit media type. The owner approves the entire carrier,
including correlation references; world read authorization alone grants no
participant disclosure.

After `SubmitInject` has settled, submit a
`binding.ParticipantInjectApplicationV1` through
`ControlPlane.DeliverParticipantInject(ctx, identity, application)` or
`POST /injects/deliver`. Pin the world operation, compiled delivery address and
original authored-binding digest, participant, episode and expected snapshot
revision. Disclosure carries no control reference and needs no controller
binding. The caller needs both world read authority and an authenticated audience
binding for the authored audience. The return value names the delivery operation
and its governed carrier. `GET /operations/{id}/inject-delivery` and
`InjectDelivery` read that retained carrier under current authorization.

External direction and intervention additionally pin the exact accepted API-409
v2 event ID, occurrence revision and digest. Install the matching
binding from `control.NewMixedControlBinding`; its owner implements `DeliveryCutResolver.ResolveDeliveryCut` using the same admitted logical order as the projection
owner. The runtime checks the original episode policy, exact edge/kind/controller,
state and target history, live grants, evidence and validity.

Audience authority and source-controller authority remain separate. Delivery and control policy
revisions can differ. To plan this opt-in composition, pass
the admission returned by `plane.MixedControlPlanningAdmission(ctx)` through `planning.Options.MixedControlAdmission`.
Plan registration independently checks the installed compiler context. Planning
without this explicit context retains its refusal of unsupported reusable paths.

The existing crossing, IFC and modular-control gates apply at delivery, including
after transformation. API-424 owner contexts supply `inject_applications` and
`inject_coordinates` alongside the original `inject_deliveries` binding; these
are trusted owner resolutions, never provider-supplied indexes. A generated inject
effect requires distinct authored source/result items and the exact compiled
coordinates. Its owner operation supplies `inject_application`. Required
predecessors continue to withhold their parent through the existing API-424
rules. A successful world operation does not satisfy that delivery obligation.

Each control-event/binding pair authorizes at most one logical delivery across
actors, world operations and retry keys. The existing stores claim that pair
before returning content. An exact authorized retry reads its original operation;
it cannot execute the world again.

An unsettled claim remains withheld after restart. Delivery failure preserves accepted control and the settled world
outcome. The recorded delivery boundary is the governed local return of the
carrier. It proves no external transport acknowledgement, consumption or
participant observation; no observed occurrence is synthesized for this path.

## Scheduled execution and capture

The runtime admits a fixed scheduled placement for a provider that declares
schedule support. The exact compiled event/script/story chain must resolve, no
assertion may remain unevaluated, and one shared clock must give an unambiguous
event cut. The supported mapping uses
a `scenario_start` epoch, unit script/story speed, the initial clock segment and the authored event time
inside its script window.

It revalidates before dispatch. Missing clocks,
ambiguous mappings, reset segments, changed membership and expired cuts refuse.
Existing schedule-slot claims still prevent replay. This support adds no scheduler
or automatic world repetition.

When a plan has authored observation demands, install a target observation runtime
with the required capture offers, selector capabilities, protection and retention
policies. The runtime admits required capture before dispatch and executes capture
through the existing observation lifecycle after world readback. It preserves authored mandatory and optional selectors.

World effects and capture are separate facts.
Required capture failure retains the actual world outcome and withholds dependent delivery.
Optional unavailability or failure does not veto execution
or delivery. `InjectCapture` or
`GET /operations/{world_id}/inject-capture` reads the retained capture result.
Capture, emission and participant observation have distinct evidence. This does
not relax the generic atomicity guard for native mutating plans.

The delivery reader in this version requires the original authored schedule
anchors. An independent world occurrence remains valid without participants, but
its participant join is explicitly refused. A future schedule-free authored join
needs its own discriminated contract and reader admission; no anchors are
fabricated. Legacy flat-control bindings retain their original interpretation
and are not silently converted to reusable occurrences. The Go ledger format is version 1; Python stores need a separate migration plan.

## Finish

Read the retained occurrence, outcome, result, and correlation independently.
A successful world operation does not prove participant delivery or observation.

Use the original key for a transport retry. A new effect needs separately admitted authority.
Preserve failed and unknown outcomes. Reconcile uncertain effects before native cleanup.
The backend distribution owns cleanup of its resources.

Native execution remains unverified without the exact provider release, OpenRAE pairing, installed capabilities, authorized invocation, readback, and cleanup evidence.
Read the [Go runtime API](../api/runtime.md)
and [inject contract explanation](https://github.com/OpenRAE/sdl/blob/main/docs/explain/reference/inject-occurrence-contracts.md).
