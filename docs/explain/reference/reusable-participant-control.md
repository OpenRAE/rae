# Reusable participant control

Issue #1364 adds a RUN-310 control path for `mixed-control-policy-occurrence/rev1`.
The host must install it explicitly. It makes API-409 v2 occurrences. Old
policies and v1 occurrence bytes keep their original meaning.
The [normative relation](../../../specs/formal/participant-semantics/reusable-mixed-control.md)
and [ADR-110](../../decisions/adrs/adr-110-reusable-mixed-control-policies-and-occurrences.md)
stay the semantic authorities.

## Installation and live authority

Create the binding with `control.NewMixedControlBinding`. Give it the compiled
model and your cut resolver. Supply the binding as `control.Options.MixedControl`
with the same compiled model. The model must keep its instantiated compiler
context. The compiler finds the canonical controller, grant and scope
identities. A raw policy document is not sufficient.

Your resolver implements `ResolveCut` and returns a `control.LiveCut`. It holds:

- the request identity;
- the effective order, which was admitted separately;
- the active authority bases;
- the authorized scopes;
- the resolved evidence references.

A request without an intent asks for the initial authority of an episode. The
resolver must get these facts from its admitted order, grant and evidence
authorities. A copy of the caller input gives no authority.

An order belongs to one participant, episode and policy. It is not a host
timestamp or a shared-time tick. If two orders in a group are equal or unclear,
neither one wins.

The runtime calls the resolver on its control lane, outside the state writer.
Each input is a separate copy. A call back into the runtime cannot change its
state. If the snapshot changes, the evaluation is not valid. The source and
destination authority, the scope, the time windows and the completion evidence
must all hold.

The episode lifecycle checks the initial authority before it calls the episode
owner. It keeps the original policy projection and the evidence with its atomic
operation record. When the store opens again, it builds the state from those
records and the shared API-409 rules. Missing or conflicting history is an
error. The initial authority, state revision zero and the start of the episode
are not control occurrences.

## Applications, groups and retries

Each caller intent has an `application` object. It holds the semantic pin,
`policy_ref`, `prior_state_ref`, `expected_history_head`, `effective_order` and
an optional `script_step_ref`. The `expected_state_revision`, the proposal or
target coordinates and the evidence of the intent still apply.

Counts are exact integers with a limit. The runtime refuses booleans, floats and
numeric strings. HTTP also refuses duplicate members, too much depth, numbers
that are not finite and bodies that are too large.

`ControlPlane.RecordParticipantControl` adds one application. For a competing
group, call `control.RecordParticipantControls`. Give it the participant and a
list of `control.ParticipantControlSubmission` values. Each value has an `Intent`
and an `IdempotencyKey`. A group has at most 256 requests.

The function first checks for different orders and one common episode. It then
applies the group in the admitted order. Each request meets the state that the
previous one committed. Old input is refused and is not moved to the new state.
If an operation cannot complete, the receipts show the part that was committed.

An accepted change to the same state and a denial each advance the state
revision once. A rejected attempt keeps its coordinates and the observed cut. It
advances the append position only. It does not advance the state, the order or
the script.

A finite script uses the same relation and stops at its end. Each handoff needs
new completion evidence. A new cycle uses new proposal, decision, occurrence and
operation identities.

The runtime checks the current access before it looks for a receipt. An
identical retry gets its receipt. The runtime does not evaluate the current
episode, grants or crossing policy again for it. A changed request with the same
principal, operation kind and client key is a conflict.

A process restart keeps the episode. An episode reset or restart follows the
normal lifecycle. It admits a new pin, revision zero and script position, and it
deletes no old fact.

A selection can be linked to a control proposal. Such an action needs a check of
the live approval. This runtime installs no live proposal authorizer. When a
mixed-control binding is installed, it therefore refuses each action that has a
validated selection.

A reusable policy or a control history gives no permission
for the action. An action contract that matches gives none either. A proposal
from an ended episode is always refused.

## Cancellation acceptance and work outcome

A successful control operation records an accepted cancellation. The v2
occurrence makes no claim about its effect. The atomic operation record keeps the
exact target, the invocation binding and a fixed backend control identity. A
target that is an admitted action or an attempt must join its real execution
owner. The presence of some operation provider is not sufficient.

Then call `POST /operations/{id}/participant-cancellation/dispatch`. Delivery
uses the recorded authority of the original principal. It authorizes the
supervised parent separately. The caller that starts delivery adds no authority.

`GET /operations/{id}/participant-cancellation` gives the control result, the
backend result and the evidenced effect as separate facts. This read needs
current access to the operation and the participant. HTTP responses are not
cached.

| Effect | Necessary evidence from the owner |
| --- | --- |
| `prevented` | A durable refusal before admission, with no work in progress. Or an unused invocation, cancelled before dispatch. Or checked proof of no effects and of a full stop. |
| `partial-limitation` | A checked residual scope and native state, a proven stop or limit, and the release commitment of the target. |
| `too-late` | Checked completion, or complete effects, when the exact target settled. |
| No established effect | A missing, refused or unsupported acknowledgement, an unclear native interrupt, unchecked effects, or no proof of a stop. |

The runtime keeps the prevention of a proposal or decision with the cancellation
in one atomic record. It binds the exact target and occurrence. Later work cannot
remove that evidence. If the proof is missing at that cut, the outcome stays
unknown.

A backend acknowledgement accepts the cancellation. It does not prove that the
work stopped. The one-use delivery claims and the native terminal records stay
the authority.

If no one claimed a delivery, it can continue in its remaining
time. A used delivery identity is never sent again to find its outcome. If the
clock is expired or cannot be checked, no new time is given. A later check uses
its own authorized control.

Cancellation facts use the supervisory writer and the HTTP control lane. They
are recorded while effects stall or while the admission of effects is stopped.
This exception covers only cancellation records that have no effect and no
invocation grant. New effects stay excluded.

A late native result cannot remove a control fact. Old knowledge of an effect
becomes indeterminate and must be resolved. A native participant batch without an
exact supervised invocation gives no guarantee of an interrupt.

## Adoption boundary

This installation enables the configured control owner. It is not a general
backend capability. These parts still refuse until their full path supports the
semantic pin:

- the ordinary planner and manager;
- directed-delivery joins without support;
- the consumer versions of API-423 and API-424;
- the capability lists.

API-409 occurrence v2 and API-424 evaluation v2 are separate version lines. The
snapshot keeps both occurrence versions. A full rebuild still needs the original
context of each episode. For an archive with old and new records, supply the old
declarations as the `legacy` argument of `control.NewMixedControlBinding`.

Reusable directed delivery needs three items: a matching compiled
`control.InjectDeliveryBinding`, a crossing-policy owner and `ResolveDeliveryCut`.
The [inject guide](../../public/guides/external-injects.md#compose-an-explicit-participant-delivery)
describes the exact join of control and result, and its local delivery boundary.
If an item is missing, the runtime refuses to start.

You cannot install reusable control and a mixed runtime together. The
[support table](revised-control-semantics.md#supported-arrangements) keeps these
arrangements separate.

The tests show control and cancellation behavior within these limits. They do not
show a general rollback, a remote stop from a local fence, or external effects
that occur exactly once. The
[backend supervision reference](backend-operation-supervision.md) describes
operation evidence, exclusion of indeterminate work and reconciliation.
