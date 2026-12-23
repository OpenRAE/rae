# SDL synchronization with dev for issue 1804

This design covers the first delivery to `go-cutover` at `10a439b212`.
The reference is `dev` at `66669f19b9`.
The common content ends at `c1093ef180`.
Python supplies the expected results.
The [repository boundary](issue-1891-runtime-repository-boundary.md) keeps the SDL independent of runtime services.

## Data flow and authority

```mermaid
flowchart LR
  A[Author or MCP client] -->|Source files and parameters| P
  B[Backend supplier] -->|Manifest and proposed operations| V
  U[Trial caller] -->|Plan and family| T
  subgraph SDL[SDL process]
    P(Parse and validate) -->|Scenario| I(Instantiate)
    T(Admit batch) -->|Selected entry and family| I
    I -->|Concrete scenario| C(Compile)
    C -->|Resources and time declarations| L(Plan)
    V(Admit contracts) -->|Capabilities| L
    L -->|Proposed plan| V
    S[(Embedded contracts)] -->|Schemas| V
    S -->|Model fields| P
    I -->|Scenario and digest| E(Create snapshot and evidence)
  end
  V -->|Portable plan or refusal| D[Consumer]
  E -->|Versioned documents| D
  P -->|Diagnostics and reference data| A
  R[Python reference] -->|Public test results| F[(Parity corpus)]
  F -->|Inputs and expected results| G(Go comparison)
  D -->|Test results| G
```

All external inputs require admission.
The corpus supplies test data only.
The [Go component view](../develop/go-architecture.md) still gives the package dependencies.
The [time authority](adrs/adr-090-shared-time-domain-clock-and-progression-authority.md) and
[capability rules](adrs/adr-091-portable-time-capability-control-and-provenance-contracts.md) still apply.
No service, storage system, dependency layer or deployment changes.

The release policy digest includes the license policy, inventory, their schemas and the Blue Oak list.
A change to one authority invalidates the previous result.
Python still checks the installed Python software.
The Go release check uses the same policy inputs.

## Guest time

A compute node can select one declared clock and an optional mapping.
A switch cannot select a clock.
Only the two fields below `nodes.<name>.guest_wall_clock` identify these references.
Composition qualifies both names.
A parameter identity contains all namespace parts except the private marker.
A partial selection keeps an unresolved offset and its parameter information.

A final offset is an integer from −9007199254740991 through 9007199254740991.
An identity mapping has a unit scale and zero offset.
The selected domain uses the Unix epoch.

Runtime authority is unavailable at boot.
A mapping requires backend authority and a Unix wall clock source.
Its target is the selected domain.
All nodes that use the same clock select the same mapping, including absence.

The compiler indexes the time declarations once.
It keeps the original references in `payload.spec.node.guest_wall_clock`.
It puts the clock, domain and applicable progression policy in `payload.guest_wall_clock`.
A mapping and its source domain occur together.
The request contains no host time.
Absent bindings leave existing bytes unchanged.

The contract validator checks both forms on every live node operation.
It compares canonical addresses and all shared declarations across the plan.
Explicit null cannot replace either form.
Deletion keeps historical data.

A node collection cannot grant a binding.
A backend addition or a reported descendant cannot grant a binding.
Only Boolean true for `supports_guest_wall_clock` permits a bound node.
Absence means false.
The manifest writer omits false.

The planner reports `provisioner.guest-wall-clock-unsupported` in the provisioning domain at the node address.
A changed offset changes the plan digest and the reconciliation result.
A new run identifier alone does not change the clock request.
Admission gives no evidence that a guest booted or that a backend set its clock.
Host time and audit time retain their authorities.

The [schema rules](adrs/adr-009-normative-artifact-authority-and-repository-structure.md) apply to the existing contracts.
Both snapshot versions and both satisfiability evidence versions keep the same node fields.
Each reader checks its own version and digest.
Current satisfiability replay accepts evidence v2 only.
The binding supplies no new solver rule.

## Trial and client interfaces

The trial processor admits a complete plan and its exact expanded family once per batch.
`trial.NewBatchInstantiator` returns the scenario selector.
`trial.NewBatchRealizer` also binds the backend, options and authoring checks.
`planning.CopyTarget` checks and copies the scope and artifact availability with the limits of the planner.

Each returned function accepts only an entry identifier.
It reads an independent copy of the inputs.
Each call produces an independent result with the original provenance.
Single calls use the same checks.
Each call selects and checks the apparatus, authority and cleanup of its own entry.
No caller can supply a flag to bypass validation.

The [MCP adapter](issue-2083-mcp-sdl-commands-design.md) owns its stdio session and keeps the existing tool names.
The MCP Go SDK is only a test client.
The reference defines the registration order, argument schemas, errors and result shapes.

The input limit is 1000000 bytes per line, including the line ending.
The adapter rejects undeclared arguments.
Only a complete initialization permits tool calls.
The protocol identity is separate from the product release version.

The [architecture model](adrs/adr-126-go-architecture-model.md) binds the generated transport types and trial interfaces.
These changes need no new architecture decision or policy check.
The accepted `dev` records keep the numbers ADR-123 and ADR-124. The Go records move to ADR-125, ADR-126 and ADR-127.

## Protection and verification

Each row names a refusal test and a success test.
The tests use real inputs at the specified boundary.

| Boundary and threat | Control and negative test | Success test and effect |
| --- | --- | --- |
| Source or import changes another symbol | The `guest-clock` refusal cases in `TestInstantiationReference` | Its import cases keep qualified references and resolve the offset. |
| A caller changes a trial after admission | Plan and family checks in `TestBatchRefusals` | `TestBatchOwnsItsInputs` and `TestBatchMatchesTheReferenceForEveryEntry` reproduce each entry. |
| A supplier changes a request or adds authority | Contract checks in `TestClockForgery` | `TestClockWire` preserves the request and historical deletes. |
| A backend adds or reports a node with a clock | `TestClockMaterialization` and `TestClockPreparedNodeCannotGrantABinding` | The same tests accept the unchanged authored node and an unbound addition. |
| A manifest lacks support | `TestClockUnsupportedNeedsAnExplicitGrant` checks the node error. | `TestClockPlanCarriesTheResolvedRequest` accepts explicit support. |
| A consumer receives altered evidence | `TestChangedSnapshotFailsTheOwningCheck` and `TestClockReplayAndStale` | `TestEmittedSnapshotReadback` and `TestClockReplayAndStale` read the unchanged records. |
| A client exceeds a limit or exposes credentials | `TestSessionFrameLimit` checks the refusal and the closed session. | `TestSessionReference` compares each response with the released server. |
| A path or flag changes the selected source | `TestSDLFixtureRecordRefusals` and `TestSDLStageRefusesFlagInjection` | `TestSDLSourceSelection` accepts the declared files. |
| An interrupted write leaves a partial artifact | `TestSDLStageInterruptionPermitsRetry` checks cancellation. | The same test checks a clean retry. |
| A supplier changes a license record | `TestToolingPolicyDigestBindsEachAuthority` detects each changed input. | The same test accepts a change of white space. |
| A transfer changes an unapproved file | `TestSDLTransferDeltaRefusesDrift` | `TestSDLTransferDelta` verifies the permitted changes. |

The retained Python and Go jobs compare the same public inputs.
A local process test verifies MCP readiness.
Live runtime readiness does not apply because this delivery calls no runtime service.
