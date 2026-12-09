# Guest wall clock design

[Issue #2093](https://github.com/OpenRAE/rae/issues/2093) lets a scenario select the wall clock for a guest.
A guest that boots from a captured disk can use a clock with a declared offset from real time.
The [acceptance proof](https://github.com/OpenRAE/rae/issues/2093#issuecomment-7542768111) ends at the published plan and backend admission.

[RAES](../../README.md) defines portable scenario intent and checks it before an external backend acts.
[ADR-090](adrs/adr-090-shared-time-domain-clock-and-progression-authority.md) defines time authority.
[ADR-091](adrs/adr-091-portable-time-capability-control-and-provenance-contracts.md) requires explicit time capability admission.
[ADR-115](adrs/adr-115-concrete-backends-owned-outside-raes.md) assigns realization to external backends.

## Authored interface

Add an optional `guest_wall_clock` block to a compute node.
Its required `clock_ref` names a declaration in `clocks`.
Its optional `mapping_ref` names a declaration in `time_domain_mappings`.
An author supplies this reference to select an offset from real time.
A switch cannot have the block.

```yaml
name: guest-clock-example
variables:
  guest_offset:
    type: integer
    default: -120
nodes:
  workstation:
    type: compute
    resources: {ram: 1 GiB, cpu: 1}
    guest_wall_clock:
      clock_ref: guest
      mapping_ref: real-to-guest
time_domains:
  real:
    kind: wall_clock
    tick_period_seconds: {numerator: 1, denominator: 1}
    epoch: unix
    visibility: runtime_only
    description: Real time in Unix seconds
  guest:
    kind: wall_clock
    tick_period_seconds: {numerator: 1, denominator: 1}
    epoch: unix
    visibility: participant_visible
    description: Guest time in Unix seconds
clocks:
  guest:
    time_domain_ref: guest
    authority_kind: backend
    authority_ref: apparatus.guest-clock
    monotonicity: non_decreasing
    description: Clock that the guest follows
time_domain_mappings:
  real-to-guest:
    source_domain_ref: real
    target_domain_ref: guest
    mapping_kind: affine_rational
    scale: {numerator: 1, denominator: 1}
    offset_ticks: "${guest_offset}"
    description: Boot offset in guest ticks
```

The binding applies to each guest instance of the node.
A guest must follow the selected clock from boot.
The clock's domain must have a Unix epoch so its ticks specify calendar time.
Without a mapping, the backend uses the declared clock authority.
No offset from real time is implied in that case.

A selected mapping must run from a Unix `wall_clock` domain to the selected clock's domain.
The provisioner reads real time as Unix ticks at the source domain's declared resolution.
Use the declared scale and signed `offset_ticks` in the [affine formula](../../specs/formal/time-model/README.md#domains-and-coordinates).
A positive offset adds target ticks.

For an offset alone, set the scale to the source tick period divided by the target tick period.
The offset in seconds equals `offset_ticks` times the target tick period.
In the example, the guest starts 120 seconds behind real time.
The resulting date depends on when the provisioner samples real time for boot.

The provisioner uses the mapping once to set the clock's initial coordinate before the first bound guest boots.
A mapped clock requires `backend` authority so the provisioner can establish that coordinate.
Guests on the same clock follow the same authority.
All nodes bound to one clock must select the same mapping or all omit a mapping.
SDL validation rejects a conflict before planning.

The provisioner reuses the established clock when it retries or adds another guest in the same run.
After initialization, the declared authority and any progression policy govern this clock.
The mapping supplies only the initial coordinate.

If a later request changes the anchor for that clock in the same run, the provisioner refuses it.
A new run can use the changed anchor.

For mapped requests, the provisioner identifies the clock within the target and an authorized run or environment.
Use the canonical clock address within that scope.
When the caller supplies `PlanScope.run_id`, the planner already copies it to the published provisioning plan.
The provisioner uses that run identity when present.

For an unscoped plan, the provisioner can use an existing authorized environment identity that distinguishes its runs and stays stable through retries.
If the provisioner cannot establish that scope, it fails before boot.
Changing a plan digest or offset within a scope does not create a second clock.

A changed run ID alone leaves the resource reconciliation action unchanged.
An existing guest can be reused only when its boot and current clock already satisfy the request in the new scope.
Otherwise the provisioner refuses reuse.
RAES does not schedule a restart from a change of run ID.

The CLI plan command supports inspection without a run ID.
`Interaction.plan` accepts optional `run_scope` and uses the selected target.
Trial realization supplies its assigned run identity.

Keep the existing `PlanScope`, planning, and apply interfaces.
The planner does not choose a run identity or take a real-time sample.

The current run driver provisions guests before it initializes runtime time control.
Reject a `runtime` authority at an authored boot binding.
Other authorities must be available to the provisioner before boot.
The provisioner refuses realization if the authority is unavailable or cannot accept the exact coordinate or progression policy.
The admitted time runtime must be able to report the established coordinate in the portable time model.
Its initialization observes the established clock without setting a new boot coordinate.

An author can set the mapping's `offset_ticks` with a signed integer or a whole-field variable reference such as `${guest_offset}`.
Use `WholeFieldVariableReference` from `raes_contracts.variable_references` with the existing integer branch in `raes.time_model.TimeDomainMapping`.
Keep existing literal parsing.
When a token resolves, `raes.instantiate` checks the substituted value before model validation can coerce it.
Accept an integer and reject a boolean, string, or float.
The resolved value must fit the portable JSON integer range used by the plan digest.

The existing partial binder preserves imported parameter variation tokens until final instantiation.

Check identity mapping scale during parsing and check its resolved offset after substitution.
An identity mapping has scale one and offset zero.
The existing concrete-phase schema projection removes the marked variable branch.
Concrete SDL and the request carry only the resolved integer.

The validator reports a missing reference at the node field and names the reference.
It reports a wrong mapping direction or epoch at the binding.

Use the closed `Node` model in `raes.nodes` and extend its existing switch check.
Omit the absent field from serialized nodes.
Use `raes.validator._time_model._verify_time_model` for reference, authority, and shared-clock checks.

Declare both paths in `raes._language_metadata`.
Scope completion and navigation to the `guest_wall_clock` block.
Use `raes.composition._sections._rewrite_node` and the existing time symbol tables to rewrite the references.
The composition pass already rewrites variable tokens, including a token on a mapping in an imported module.

## Provisioning interface

The existing node operation carries the resolved request at `payload.guest_wall_clock`.
A node without a binding omits the member.
Keep the authored block in `payload.spec.node` for typed node comparison and materialized SDL round trips.
The provisioner uses the resolved member for realization.

| Field | Provisioning value |
| --- | --- |
| `clock` | Portable clock declaration with a canonical clock address. |
| `domain` | Portable target domain declaration with its tick period and epoch. |
| `progression_policy` | Portable progression policy for the clock, when SDL declares one. |
| `mapping` | Optional portable mapping declaration with canonical addresses, exact scale, and resolved integer `offset_ticks`. |
| `source_domain` | Portable source domain declaration. Present exactly when `mapping` is present. |

Reuse the declaration models in `raes_contracts.contracts.time_model`.
Validate the clock and domain address families, the Unix target epoch, and the boot authority rules on relayed requests.
The clock domain address must equal the target domain address, and the policy must reference the same clock.
Check reset and replay against clock reset support.
Both mapping endpoints must match their respective domain addresses and must be distinct.
The source must be a Unix wall clock domain.

Identity mappings require matching tick periods and epochs, unit scale, and zero offset.
Reuse the local mapping and policy rules from `TimeModelDeclarationModel`.
The full time model continues to own graph-wide validity.

The request has no variable token, guest time sample, or provider-specific setting.
The backend uses the admitted clock and its exact mapping to realize the boot binding.

Compile the existing time model once in `compiler/pipeline.py`.
Reuse `compiler/time_model.py` for the canonical `time.clock.*`, `time.domain.*`, `time.mapping.*`, and `time.policy.*` addresses and portable declarations.
Build the lookup from the portable declaration once for bound nodes.
`compiler/provisioning.py` selects the declared clock, its domain, its policy, and the optional mapping and source.

Store the request on `ClockBoundNodeRuntime` in `models/resources.py`.
Nodes without a binding use `NodeRuntime` and keep their compiled fingerprint.
Emit the request through `models/runtime_model.py`'s `resource_payload`.
Inventory admission rebuilds the matching node record from its portable payload.

The planner can detect a change to the mapping offset through its existing payload comparison.
The existing `provisioning_plan_model` projection and `raes_runtime.control_plane_api_models._provisioning_plan` carry the operation payload in both directions.
The provisioning plan digest and the domain-tagged runtime plan digest cover the request and existing plan scope.
The backend reads desired state from non-delete operations through `planned_provisioning_resources`.
Its operation-free fallback supports inspection.

Use a closed Pydantic request model and apply its shape to the reserved payload member in the provisioning plan schema.
Use the plan-specific schema projection in `raes_contracts.contracts.schema_constraints`.
Keep the rest of the operation payload open as it is today.
`ProvisioningPlanModel` admits the request only on a node operation.
On a live node operation, both forms must be present together or absent together.
Check the authored references against the resolved clock and mapping addresses with `render_compiled_address`.

Across non-delete operations, require the same complete request for each clock address.
This includes the source domain and its tick period.
Each shared time declaration address keeps the same definition across those requests.
Check this invariant when admitting the whole plan so provisioning order cannot select an anchor.
A delete can retain historical payload for cleanup without granting clock authority.

The existing residual payload check in `planner/realization_preparation.py` preserves both members on an originally planned node.
Keep the binding outside backend realization selections.
In `planner/prepared_node_admission.py`, reject either member on a backend-added node.
This check also covers reported descendants admitted through the same inventory validator.

Reuse `planner/materialization_admission.py` for typed `spec.node` comparison and for comparison of the resolved member.
Recompiling a changed materialized time declaration must still match the admitted snapshot request.
The prepared-node validator reconstructs only a partial scenario.
It uses typed node shape and does not resolve authored time references through that partial scenario.

Require a retained node snapshot to preserve both fields from its admitted operation.
If an apply stops partway, a retained node can also keep both fields from its previous snapshot.
Use the existing result gate in `raes_runtime.backend_apply_results` and its operation context.
Reuse `snapshot_values_equal` for exact comparison of the two portable fields.
Return the existing backend contract error for a missing, changed, or added binding.

This check protects the payload used by future reconciliation.
The retained fields describe the request and do not provide clock readback.
Use the existing partial-inventory rules for cleanup after a failed apply.

## Manifest admission

Add optional strict boolean `capabilities.provisioner.supports_guest_wall_clock` to `ProvisionerCapabilitiesModel` in `raes_contracts.contracts.capabilities`.
Append the default-false field to `raes_backend_protocols.provisioner_capabilities.ProvisionerCapabilities` to preserve positional callers.
Use `provisioner_from_model` and `provisioner_capability_payload` in `raes_backend_protocols.provisioner_manifest` for manifest loading and serialization.

Only explicit `true` admits a bound node.
Absence and `false` each produce a provisioning error at the compiled node address.
Use `provisioner.guest-wall-clock-unsupported` and name the required capability in the message.
The planner checks for the binding before it builds operations.
A direct provisioning submission checks the same capability against the installed target manifest.
A node without a binding needs no such declaration.

Planning can still build operations for inspection when it reports this error.
The execution plan is invalid, and the CLI returns a failing status after publishing the plan.
The existing apply precondition prevents deployment of an invalid execution plan.

Serialize the field only when it is `true`.
Omission and explicit `false` have the same canonical representation.
An existing manifest keeps its digest.

The existing shared time checks still apply to declared time models.
A manifest with guest wall clock support must also satisfy the existing checks for the scenario's time terms.
The capability flag establishes admission only.
A live backend must still implement the clock behavior it declares.

## Ownership and data flow

```mermaid
flowchart LR
    A["SDL and variable values"] --> V["SDL admission and instantiation"]
    V --> C["Runtime compiler"]
    C --> P["Planner"]
    M["Backend manifest"] --> P
    P --> O["Digest-bound provisioning operations"]
    subgraph B["External backend"]
        R["Provisioner"] --> G["Guest wall clock"]
    end
    O --> R
```

| Owner | Public interface |
| --- | --- |
| `raes` | `parse_sdl` and `instantiate_scenario` admit authored and concrete bindings. |
| `raes_processor` | `compile_scenario_runtime_model` lowers bindings. `plan` checks capability through `planner/manifest_validation.py` before it builds operations. |
| `raes_contracts` | `ProvisioningPlanModel` admits the request. `provisioning_plan_model` publishes it. `planned_provisioning_resources` supplies it to the provisioner. |
| `raes_backend_protocols` | `BackendManifest`, `backend_manifest_payload`, and the v2 manifest loaders carry the capability. |
| `raes_runtime` | The existing apply entry points enforce the admitted binding when they accept a node snapshot. |

The existing import rules in `tools/policy/import_contracts.toml` cover these dependencies.
The design uses the existing module boundaries.
Check them with `tools/check_repo_policy.py --check-set structural` after implementation.
The [runtime run driver](../../implementations/python/packages/raes_runtime/runtime_run_driver.py)
defines the phase order.

## Trust boundaries

Authored values and manifest claims enter through different inputs.
Validate both before the planner creates an executable request.
The closed request shape and address checks prevent a backend from having to choose a clock by name.
Use the existing authenticated plan channel and its digest check for submitted plans.
The control plane accepts mutable plans only when their digest matches a registered planner result.

Keep the binding scoped to guest time.
Host clocks, RAES service clocks, and audit timestamps retain their existing authorities.

A backend can claim support and still fail to set the guest clock.
An accepted plan gives no evidence that boot occurred or that the guest followed the clock.
A backend with insufficient precision must reject realization instead of silently rounding.
Guest services can emit timestamps that differ from RAES audit timestamps.

## Verification

Use the authored YAML path and a fully admitted manifest fixture.
Compile with two distinct integer parameter values via the public compiler API.
Plan both alternatives with the same scope and snapshot.
Serialize each plan with `provisioning_plan_model`.
Validate the JSON against `provisioning-plan-v1` and recover the same request through `planned_provisioning_resources`.
Check the node and clock addresses, mapping direction, and both resolved offsets.

| Case | Expected result |
| --- | --- |
| Undeclared clock | SDL error names `nodes.<node>.guest_wall_clock.clock_ref` and the supplied reference. |
| Two variable values | Both plans retain the binding. Each carries its own integer offset. |
| Imported parameter variation | Partial binding retains the token. Final instantiation resolves and checks it. |
| Manifest support set to true | Planning emits a backend request. |
| Manifest support omitted or set to false | Each plan reports the capability error and cannot execute. |
| Existing unbound scenario with support omitted | Planning succeeds. |
| Switch, wrong mapping direction, or unresolved offset | SDL admission fails. |
| Mapped clock with non-backend authority, or any runtime-authority boot binding | SDL admission fails at the binding. |
| Two nodes select different mappings or mix mapped and unmapped bindings for one clock | SDL admission fails before planning. |
| Relayed operations disagree on the initial anchor for one clock | Whole-plan admission fails before provisioning. |
| Mapped request without a run ID | Inspection planning succeeds. Apply requires a provisioner that can establish the authorized clock scope. |
| Relayed plan with wrong endpoint, invalid authority, or nonzero identity offset | Contract admission fails. |
| Prepared inventory retains a bound planned node | It keeps the request and passes typed node checks. |
| Backend adds a node with either form of the binding | Prepared and reported inventory admission each fail. |
| Successful apply changes or drops either form | The existing result gate refuses the altered snapshot. |

Use an unbound fixture with the same shared time model to isolate the new capability check.
Check composition and concrete scenario round trips.
Check that a changed offset changes the reconciliation result and published digest.
Verify that scoped planning preserves the supplied run ID through publication and wire conversion.
Retry and new-run anchor behavior belongs to the external provisioner's tests.
During implementation, verify that targeted tests fail if a mutation drops the offset, swaps the endpoints, or admits missing support.

Use the published schemas as authority under [ADR-009](adrs/adr-009-normative-artifact-authority-and-repository-structure.md).
Keep the authored and concrete SDL schemas, `provisioning-plan-v1`, and `backend-manifest-v2` aligned with their models.
Apply the same changes to schema bundles that embed these models.
Check schema bundle parity with `tools/check_generated_schemas.py`.
Use valid and invalid fixtures to prove the new fields and preserve omission.
