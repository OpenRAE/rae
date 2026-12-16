# Issue 1796 provisioning-only planning API proposal

Status: accepted. The user approved this addition on 14 December 2026.

## Problem

Review finding `core-F2` found that a provisioning-only backend cannot run the default target probe.
The source scenario also has orchestration and evaluation declarations.
The Python runner retains the full compiled model, but replaces those two phases with empty plans and excludes their diagnostics.

The Go planner seals its execution plan and records all phase diagnostics.
The runtime accepts only an owner-issued, valid plan.
No current declared planning API can select this source-defined projection.
Changing the source scenario or bypassing plan admission would break those boundaries.

The [public API contract](issue-1825-public-go-api.md) says:
“The port issues must follow those contracts.
They record matching actual API snapshots; they do not design replacement consumer APIs.”

## Proposed addition

Add one function to `processor/planning`:

```go
func ProvisioningOnly(plan ExecutionPlan) (Result, error)
```

The planning owner checks that the input is its native plan.
It returns an independent owner-issued copy with the same model, manifest, scope, context and provisioning phase.
The orchestration and evaluation phases are empty.
Their diagnostics and resource counts are excluded. Other diagnostics remain.

The input plan is unchanged. No caller can supply replacement phases or diagnostics.

The conformance target runner calls this function only for the provisioning-only profile.
Default planning and other profiles keep all three phases.
No Python or published schema changes are proposed.

## Verification

Add a target regression with no supplied reference source.
Require a real provisioning call and changed snapshot entries.
Also check owner identity, input immutability, retained provisioning errors and exclusion of other phases.
Update the declaration, API snapshot, design marker and architecture view before implementation.
