# External inject worked cases and evidence

These cases explain the meaning of [EI-01–EI-06](../../../specs/sdl/external-injects.md).
They do not propose SDL or JSON syntax. Each accepted row assumes that its
authority, binding, clock, payload and evidence were resolved separately.

## Environment and researcher input

An environment declares a compute node and service endpoint, an inject
`release`, and an event `gate` that names it. It declares no agents, behaviors,
scripts or stories. The parser and the compiler accept this shape. When the
assertions of `gate` hold, a researcher can request one occurrence of `release`.
The request names an admitted concrete binding.

The caller is an authenticated operator. It is not an invented participant or
controller. The realization can change an authored approval condition. That is
a change to the world. It is not an API-409 approval of a participant proposal.
A valid declaration is not sufficient: without an executable realization, no
trigger is possible.

## Identity, ordering and outcomes

| Request or event | Required result |
| --- | --- |
| `k1/o1`, exact admitted plan/source/input and `host:1`, current head, order 10 | Atomically claim the operation and occurrence; no effect is yet established. |
| Identical authorized retry of `k1` after its original window expires | Return the recorded operation/outcome without re-admission or dispatch. |
| `k1` with changed input, target, run, source or occurrence | Identity conflict; retain the first claim. |
| Another key for `o1`, including another actor | Refuse a second occurrence claim; reveal no other actor's receipt. |
| Fresh key and fresh permitted `o2`, current head, order 20 | May repeat the same authored inject; revalidate every current constraint. |
| External and scheduled contenders share an expected head | Apply trusted order; the later stale request is rejected without rebasing. An unresolved tie has no arrival-selected winner. |
| New occurrence/key reuses a consumed schedule slot | Refuse; fresh naming does not duplicate a scheduled firing. |
| Binding ambiguous after node expansion, unknown event assertion, invalid payload or unmapped clock | Deny before claim; no dispatch. |
| Authority expires, target changes or backend refuses while queued | Withdraw with retained claims and no invocation. |
| Backend proves no effect and cessation for every target | Record effect absence with its evidence; acceptance was not success. |
| Both targets prove application | Record effect-applied with each target's result and readback basis. |
| One applied, one proven absent with residual/cessation evidence | Record known-partial; no atomic fan-out or rollback claim. |
| One applied, one unreported or possibly still running | Record indeterminate aggregate and preserve the known applied result. |
| Effect happens; terminal commit fails or response is lost | Reconcile original attempt under retained claims; never blindly invoke again. |
| Late result names another generation, input or target | Cannot settle the current operation. Preserve uncertainty and investigate through the existing evidence owner. |

Order 10 is not clock tick 10. A time window uses its own admitted domain,
clock and segment. Script durations are still rounded to whole seconds. The
dependency order of the compiler is not an execution clock. A queue position is
not one either, and neither shows an effect.

## Participant composition

After `o1` produces result `r1`, a participant binding can disclose `r1` at its
own authorized delivery cut. The binding must keep the exact occurrence,
participant, episode, audience, policy, markings and evidence. The disclosure
of an existing item is not a world effect. An API-424 inject effect needs its
own fresh occurrence and result.

A direction under the reusable edge `direct` binds one accepted control
application, `c1@1`, and its typed authority. A later application `c2@2` of that
edge is different. Do not select the latest edge that matches. The disclosure
policy can be `d@7` while the control policy is `p@2`. Both sets of constraints
must hold, but the revisions do not have to be equal. A different audience needs
its own admitted binding.

Reserve `(c1@1, binding)` before you send. If the acknowledgement is lost, the
reservation stays. A changed client key cannot send again. A second delivery
attempt cannot run `o1` again. If delivery is refused, `o1` stays applied. If
delivery is necessary, the total result and the dependent progress wait.

An acknowledgement from a sink shows only the admitted delivery. To show that
the participant observed the item, you need other evidence. A participant status
view cannot turn a failed world result into a success.

## What the executable checks show

`TestCompileInjectsWithoutParticipantsOrSchedule` in
[`orchestration_events_test.go`](../../../implementations/go/processor/orchestration_events_test.go)
compiles the first case with no participant and no schedule.

The #1353 design study also used a small finite model of the claim and delivery
rules. The model supported the design decision and tested no product code. Its
source stays in the repository history with the Python implementation.

The runtime owns admission, scheduling, settlement and delivery. The
[adoption contract](external-inject-compatibility.md) names the tests that a
real consumer must have. This design does not certify a consumer.
