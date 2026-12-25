# Author participant control context

The optional `control_context_assets` section names existing ACT-620 descriptors.
Existing documents need no changes.
An empty section keeps the earlier serialization and canonical identity.

Use `agents.<name>.control_context` for a direct choice.
Use `behavior_specifications.<name>.control_context` for a choice that several participants share.
Each slot contains `declaration_ref`, an exact `asset_ref` and an optional `disposition`.
Use `ControlContextAssetReference` to get the identity, version and digest of the descriptor.
Do not guess the asset pin from its content checksum or locator.

## Replace instruction strings

Some documents hold informal instructions in metadata.
Replace each one with a reference to a descriptor that you acquired and that cannot change.
Keep private bytes in the storage that the consumer approves.
No tool converts old metadata or delivery evidence for you.

## Import descriptors

Keep the complete external descriptor.
Its applicability must match the final address of the participant or its authored role.
Export the local asset symbol when an importer needs it.
Do not write private `__private` references or substitution tokens into a descriptor.
A variable can select a declaration reference.
The normal pin and scope checks run again after substitution.

## Vary the context in an experiment

For an ADR-094 participant factor, declare a literal string target.
Give it a typed `control_context` domain.
The domain names the slot and pins each declaration reference that is allowed.
Install a trusted owner validator through the complete-configuration hook.
Admission fails when that validator is absent.
Direct, shared and factor choices cannot use the same slot of one participant.

Read the typed `control_context_selection` from the admitted configuration.
Keep it through serialization and give it to the run producer.
Do not look up its string in a newer catalog, and do not use current defaults.
A selection states intent only.
It does not prove that a participant saw, could use or received the content.
Before release, use the ACT-620 checks for lifecycle, authority, content and exposure.

See the [examples](../../../examples/scenarios/participant-control-context/README.md)
and the [normative contract](../../../specs/sdl/participant-control-context.md).
