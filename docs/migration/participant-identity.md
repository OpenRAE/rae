<a id="migrating-participant-identity-and-objective-assignment"></a>

# Migrate participant identity and objective assignment

## Versions and purpose

Source: `Pre-1338 authoring with Agent.entity and Objective.agent/entity`.
Target: `Current affiliations, owner, and assigned_participant fields`.

## Before you start

Use the Go package `github.com/OpenRAE/rae/implementations/go/sdl`.
Retain the exact legacy source bytes.
Inventory every organizational objective before creating its source-bound decisions.
Obtain the author's decision about ownership and assignment.
Affiliation cannot supply that decision.

Convert source modules separately. Imported and materialized artifacts are not supported inputs.
The helper returns a new in-memory artifact.
It does not change source files or runtime state.

Issue #1338 removes the ambiguous canonical fields `Agent.entity` and
`Objective.agent/entity`. The `agents` section remains; its map key is identity.
See the [current contract](../../specs/sdl/participant-identity.md) and
[ADR-109](../decisions/adrs/adr-109-participant-identity-and-objective-assignment.md).

## Choose meaning before rewriting

| Legacy source | New source | Required decision |
| --- | --- | --- |
| `agents.P.entity: E` | `agents.P.affiliations: [E]` | Deterministic; single-affiliation role fallback preserves the prior role. |
| `objectives.O.agent: P` | `objectives.O.assigned_participant: P` | Deterministic; no owner is invented. |
| `objectives.O.entity: E` | `objectives.O.owner: E` | Explicit owner-only decision, or add an explicitly selected `assigned_participant`. Never choose from affiliated participants automatically. |

Each action now names a declared action contract. When an objective has an
assigned participant, that participant must also have each action.
Do not create a dummy participant or action only to pass migration.
An invalid legacy label needs an authoring correction and a new source digest.

## Explicit migration

```go
package example

import (
    "encoding/json"

    "github.com/OpenRAE/rae/implementations/go/base/digest"
    "github.com/OpenRAE/rae/implementations/go/sdl"
)

// adoptIdentity takes the unchanged legacy YAML text. The map records the author decisions.
func adoptIdentity(source []byte) (sdl.Transformation, error) {
    request, err := json.Marshal(map[string]any{
        "operation_profile": "adopt-participant-identity/v1",
        "context": map[string]any{
            "source_digest": digest.SHA256(source),
            // Use a declared participant name instead of nil for explicit assignment.
            "entity_objectives": map[string]any{"/objectives/restore-service": nil},
        },
    })
    if err != nil {
        return sdl.Transformation{}, err
    }
    // Scenario is nil after a refusal. Report then has bounded codes and pointers.
    return sdl.Migrate(source, request, sdl.DefaultParseOptions())
}
```

Decision keys are JSON pointers.
Escape `~` as `~0` and `/` as `~1`. Every legacy
entity objective needs exactly one decision.

Deterministic-only sources need no context. The report binds source bytes and decision policy.
It also binds canonical target digests. Preserve that report with the new published artifact.
The function does not overwrite source files. Publish under a new artifact/version binding.

The following failures produce no partial output:

- Missing or stale decisions.
- Unknown or conflicting fields.
- Unresolved participant relation variables.
- Dangling references or invalid action constraints.

The function refuses imports and materialized artifacts.
Migrate each source module separately. Then update its version and digest bindings.

This function does not migrate linked artifacts.
Bind each linked external concept to the new source and target digests.
Use its existing admission workflow for that step.
Old compiled snapshots, episodes, action histories and stored evidence do not change.
They keep their schema identifiers and coordinates.

The explicit reader supports the pre-1338 sources and has no planned end date.
Only a separately reviewed deprecation notice can set a removal window.
The normal parser does not accept the old fields. The
[deprecation record](../../specs/evolution/deprecation-records.yaml) states
when a field can go and how long the reader stays.

## Author-task walkthrough and checks

Declare `agents: {harness: {}}` for one composite subject.
No organization or component inventory is required. Declare two keys with `affiliations: [team]`
to retain two identities. Add `role: blue` to override the single-affiliation
fallback; two affiliations without direct role yield no effective role.

An objective with `owner: team` and valid success assertions states what the
organization wants. Add `assigned_participant: harness` only when that subject
must pursue it. An action contract is necessary before assignment too.
Assignment adds the check of the participant's own actions. Relationship and
autonomous evaluation references follow this assignment, not `owner`.

These tests exercise the author tasks and their negative cases:

```shell
go -C implementations/go test ./sdl ./internal/sdl/authoring -run 'Migrat'
go -C implementations/go test ./processor -run 'Relation'
```

These checks cover declarations and compilation. They do not prove live effects.
Only a runtime action record identifies who actually acted.
An owner or assignee alone supplies no such evidence.

## Repository fixture disposition

Read the [issue 1338 fixture inventory](../explain/reference/participant-identity-migration-history.md).
It retains the delivery's counts, example decisions, and preserved historical fixtures.
Those decisions are not automatic conversion rules.

## Check the result and recover

Success returns a validated artifact and a report binding the source, decisions, and target digest.
On refusal, read the bounded diagnostic and pointer.
Correct the source or decisions.
Create a fresh context.

Keep the original source and linked evidence. Rebind sidecars through their owning admission workflow.
Save successful output under a new artifact/version binding.
No backend cleanup is needed for the helper.
Read [participant identity semantics](../../specs/sdl/participant-identity.md)
and [participant-control explanation](../public/participant-control-explanation.md).
