# Realization envelopes and observation provenance

This page explains how OpenRAE states two facts for each backend configuration.
The first fact is **which scenario concerns it can realize**. The second fact
is **where the proof for each concern comes from**. This page is a
non-normative explanation.

The governing decision is [ADR-070](../../decisions/adrs/adr-070-realization-envelope-semantics.md). The
formal semantics are in
{download}`specs/formal/realization/envelope-semantics.md <../../../specs/formal/realization/envelope-semantics.md>`.
This page is the backend companion to
[Explicitness and Realization Semantics](explicitness-realization-semantics.md).
That page covers how exact the author declarations are (SEM-218).

## The problem

"The backend realized the scenario" is not one claim. A backend can make a
named object at the hypervisor and report success. But the guest can fail to
boot.

The guest can get the wrong address. The guest can lack the file that the
scenario asked for. Honest portability needs each backend to disclose two facts
for each concern: *what* it realizes, and *how independently* an observer sees
that realization. The backend must also be unable to claim more than it can
show.

## Observation provenance

Each governed concern has an **observation source**. The released wire field
and enum keep the legacy name `observation_strength`. But the values are
different kinds of provenance. They are not in a total order. The vocabulary is
closed (`raes_contracts.vocabulary.ObservationStrength`):

| Source | Meaning |
| --- | --- |
| `none` | Not observed (the concern is `unsupported` for this configuration). |
| `driver-reported` | The driver asserts it; no independent readback. |
| `daemon-observed` | Read back from the hypervisor/daemon (e.g. libvirt domain/network XML), ownership-checked. Proves the object exists and is configured at the daemon boundary. |
| `guest-observed` | Read from **inside the realized guest** (its own `/proc`, `/sys`, `/etc`, link/file/account/service state). Proves the running system *is* what was requested, not only that an object exists. |

The **disposition** of a concern tells if and how the backend realizes it. The
values are `realized`, `transformed`, `descriptor-only`, and `unsupported`. The
source tells how the backend proves it. What is sufficient depends on the
claim. These items are important on their own, apart from the source:

- The coverage scope.
- The value binding and the execution binding.
- Freshness.
- The declared capability.
- Each explicit boundary or independence constraint.

An author can leave the source unconstrained. Then daemon-native or
guest-native readback can corroborate the claim, if it meets those other
conditions. `driver-reported` self-attestation alone is not authoritative
corroboration. An `unsupported` concern must claim `none`. A configuration
cannot disclose observation for a concern that it does not realize.

Source provenance is separate from visibility and from the effect of
collection. A closed realization scope allows native readback that changes
nothing. But it does not authorize a probe or sidecar in the world.

If the backend cannot prove a claim in a different way, OpenRAE rejects the claim. An
open scope permits only the sufficient method that has the least effect on the
environment and the participants. The backend must disclose each added
apparatus as part of the realized form. It discloses it through the current
augmentation carrier.

## Concerns

The concern taxonomy is closed (`RealizationConcern`): `topology`,
`architecture`, `image`, `resource-allocation`, `network`, `content-placement`,
`account-placement`, `feature-binding`, `service`, `acl`. A realization envelope
discloses a source and a disposition for **each** concern. Thus gaps are
explicit. They are not implied.

## Configuration-bound identity

A realization envelope is bound to one **material configuration**. It is not
bound to a backend in general. The configuration identity has no secrets. It
has these parts:

- The architecture.
- The image or appliance policy.
- The network policy.
- The set of supported concerns.
- The guest-observation transport and the version of the probe policy.
- The augmentation mechanism.

OpenRAE hashes this identity into a `configuration_digest`. It hashes the full
envelope into an `envelope_digest`. To change the claimed source of a concern,
you need a *new* configuration and envelope. You cannot give one provenance
the label of a different one. The published envelopes are under
`contracts/realization-envelopes/`. OpenRAE validates them when it loads them.

## The published libvirt-qemu configurations

The `contracts/realization-envelopes/libvirt-qemu/` envelopes describe three
material configurations. OpenRAE 7.0.0 was the last release to bundle the libvirt
backend that produced them. Issue #967 removed that backend
([ADR-115](../../decisions/adrs/adr-115-concrete-backends-owned-outside-raes.md)).
The envelopes stay as published contract data. A backend that claims one of
them must supply its own realization and evidence.

- **`generic`**: a qcow2/cloud-init driver. Its concerns are `driver-reported`.
- **`techvault-appliance`**: a generated BusyBox initramfs appliance. It reads
  topology, architecture, image, resources, and network back at
  `daemon-observed` provenance. Guest concerns are `unsupported`.
- **`guest-certified-appliance`**: a guest-observing appliance that certifies
  concerns from **inside** the guest.

The guest-certified envelope discloses the values in the table. The table
agrees with
`contracts/realization-envelopes/libvirt-qemu/guest-certified-appliance-v1.json`.

| Concern | Disposition | Source |
| --- | --- | --- |
| topology | realized | daemon-observed |
| architecture | realized | guest-observed |
| image | realized | daemon-observed |
| resource-allocation | realized | guest-observed |
| network | realized | guest-observed |
| content-placement | realized | guest-observed |
| account-placement | realized | guest-observed |
| feature-binding | unsupported | none |
| service | realized | guest-observed |
| acl | unsupported | none |

The honesty goes in two directions. The appliance certifies content,
accounts, resources, network, and a service from inside the guest. It also
discloses `feature-binding` and `acl` as `unsupported`. It does not fake them.
OpenRAE does not claim that one canonical guest proves each image, OS, or ACL
mechanism.

## Keeping claims honest

The envelope, the observer, the falsification tests, and the evidence file
change together. Thus an envelope cannot slowly start to claim too much:

- A guest-certified claim must come from the production apply path. This path
  is `RuntimeManager.plan`, then `RuntimeControlPlane.submit_provisioning`,
  then the provisioner of the backend. A direct driver call, a spec made by
  hand, or a fake connection can test a leaf. It cannot certify a concern.
- Each guest observation becomes a `RealizationObservation` at
  `guest-observed` provenance. The backend compares it to the requested
  realization. A later stage never repairs an earlier one.
- **Native-proof boundary.** A file certifies only when the production driver
  and transport made it. An injected fake driver does not certify. Thus OpenRAE
  can never publish a simulation as a real proof.
- **Falsification-first** ([ADR-021](../../decisions/adrs/adr-021-falsification-first-claim-evidence-gate.md)):
  tests give wrong addresses, changed digests, dead services, old or
  duplicate facts, and incomplete cleanup. They check that each one fails.
- Guest facts are captured evidence. They stay in the validated file. They are
  not in the runtime snapshot. This follows the separation of the
  observability plane and the evidence plane
  ([ADR-066](../../decisions/adrs/adr-066-observability-evidence-plane-separation.md)).

The backend distribution owns the producer, the native proof run, and its
evidence. The old libvirt proof records stay in the issue preflights and the
research captures. They are not current installation instructions.

## Limits

One canonical guest-certified appliance proves a limited set of concerns on
one appliance. It does not prove all images, operating systems, service kinds,
or ACL mechanisms. The envelope discloses these as `unsupported`. It does not
approximate them. The backend distribution that claims the envelope owns any
wider coverage.
