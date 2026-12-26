# Participant decision surface v2 migration

This guide tells you how to move to the v2 decision surface of ADR-095 (issue #909).
The normative meaning is in ADR-095 and the participant formal specification.

## Compatibility rule

`participant-decision-surface-v1` keeps its original meaning.
Its `observation_order` selects one occurrence in a behavior history that is indexed by time.
Do not read it as the number of a participant decision.

`participant-decision-surface-v2` is the surface for new actions.
The Go runtime admits v2 selections only.
A v1 selection binds no decision epoch, state cut, view digest or delivery reference.
It also needs no delivery occurrence.
Thus it is not the delivery-bound path of ADR-095.

You migrate with a new projection. You do not rename fields.
A v1 record stays valid historical evidence under its published schema.
A copy of `observation_order` in `decision_epoch` does not make a valid v2 surface.

## Producer migration

Do these steps for each choice of a participant:

1. Resolve the current episode of the participant. It must be running.
2. Resolve the state cut:
   - For epoch zero, use the current `episode_running` head and an empty behavior history.
   - For a later epoch, use the exact last `observation_emitted` occurrence.
     Use the complete behavior prefix of the current episode.
   - Use a typed causal frontier when the backend claims a partial order.
     Do not use the largest scalar order in its place.
3. Compute `decision_epoch` yourself. A caller does not write it.
4. Resolve the apparatus, the projection policy and each item authorization at that cut.
   Keep the exact references to those decisions.
5. Put only the material that the participant can have in `participant_view`.
6. Put the trusted anchor, policy, exposure, evidence and provenance in `assurance`.
   Add the view digest and the memory scope.
7. Emit the surface in the `projected` state.
8. Resolve the delivery occurrence for that exact view. Then change the state to `delivered`.
9. Accept a selection only when it binds all these items:
   - the surface ID
   - the decision epoch
   - the digest of the participant view
   - the delivery reference
10. At admission, resolve the anchor, the delivery record and the apparatus again.
    Check the action constraints before you write behavior.
    Give the authenticated identity of the caller to the runtime.
    Governed ingress also needs the crossing evidence of the caller.
    The selection and the delivery record supply neither of these.

The entry points are:

- `processor.ParticipantDecisionAnchorOrder`
- `processor.ProjectParticipantDecisionSurfaceV2`
- `control.ParticipantServiceFor`
- `AdmitSelection` of the returned `control.ParticipantService`

## Consumer and apparatus migration

An implementation that consumes v2 must declare `participant-decision-surface-v2` in its manifest.
The declaration is necessary in both `supported_contract_versions` and
`capabilities.supported_participant_contracts`.
The selected apparatus record must list it in `participant_contract_versions`.
Admission refuses a selection when the declaration is absent.

Send `participant_view` to the participant.
Do not send the assurance part as if the participant observed it.
Evidence or provenance can enter a participant view only through a separate exposure decision.

## Reset, restart, replay and memory

A reset or restart makes a new episode and starts at epoch zero.
A surface from the earlier episode is stale. You cannot use it again.
These operations do not show that anyone forgot an earlier delivery.
A person, agent, controller or shared memory can still hold it.

Each v2 assurance declares one memory scope:

- `persistent_across_episodes`, with no claim of reset authority
- `episode_local_reset`, with a `memory_reset_authority_ref`

The reset authority must cover each memory channel that the participant can see.

## Evidence boundary

The contract, the runtime path, the fixtures and the finite tests give bounded evidence.
They cover only the cases that they contain.
They do not prove universal trace inclusion, alternating refinement, bisimulation or
reactive noninterference.
Each of those claims needs its own relation, scope and proof evidence.

## Authored exposure migration

The control-context slots of SDL now limit the v2 projection.
You do not need to rename an SDL field or change a schema.
A v2 caller without authored assets keeps the same interface.

To show a compiled control-context asset, supply a `processor.AuthoredExposureResolver`.
It returns the ACT-620 disclosure record of each slot and a trusted validation context.
If the resolver does not have this method, the projection refuses each authored asset.
An admitted trial configuration can supply more selections through the same resolver.
The runtime model must keep its instantiated scenario for the owner check.

Call `processor.DeliverParticipantDecisionSurfaceV2` for delivery.
It resolves the delivered records again with current authority.
Permission to project does not give permission to deliver after a policy change.
The portable delivery record binds trusted facts.
It does not show that the asset is authorized now.

`processor.ResolveParticipantDecisionAnchor` gives the anchor of the first or a later decision.
It fills the default fields of each history event before it computes the event digest.
A host that computes these digests itself must use this function instead.

The executable example is `implementations/go/processor/participant_authored_exposure_test.go`.
It parses a declaration and compiles direct or shared intent.
It then projects the first decision and later decisions.
The example follows the descriptor digest through the transformation, the exposure and the delivery.
It also reads a sealed ADR-094 configuration through the same slot.
The tests check refusals for withheld or unknown assets, changed scope and revoked authority.
