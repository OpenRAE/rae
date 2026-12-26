# Revised control semantics and current support

The runtime executes control through owners that the host installs, and it keeps the evidence.
This reference describes the support after #1018 and #1374.
The [examples](../../examples/revised-control.md) use the current paths with test providers.
The [migration guide](../../migration/revised-control.md) names the changes for producers and readers.

## Terms and authorities

| Term | Meaning | Authority |
| --- | --- | --- |
| Policy | Reusable permissions, states, authority constraints, and validity rules. An edge does not schedule itself. | [MC-01–MC-09](../../../specs/formal/participant-semantics/reusable-mixed-control.md) |
| Occurrence | One attempted application at an exact policy, episode, state, order, and evidence cut. | [API-409 v2 schema](../../../contracts/schemas/participant-runtime/participant-control-occurrence-v2.json) |
| Admitted apparatus | The complete pinned selection of profiles, mechanism instances, configurations, authorities, and support obligations. | [CA-01](../../../specs/formal/participant-semantics/control-applicability-and-evaluation.md) |
| Applicable slots | The relevant subset of that apparatus at one cut, including declared input dependencies. | [API-424 reference](modular-participant-control-contracts.md) |
| Required result | A result in the required-input closure of an applicable obligation or mandatory consumer. | [CA-02–CA-04](../../../specs/formal/participant-semantics/control-applicability-and-evaluation.md) |
| Optional contribution | Advice outside that closure. Invalid output becomes bounded lost-advice evidence without its payload, state proposal, or effects. | [Applicability migration](../../migration/control-applicability-and-evaluation.md) |

Coverage states the status of each necessary profile obligation.
It applies, it is proven not to apply, or it is not resolved.
A missing or empty result does not prove that an obligation does not apply.
An empty subset still needs full coverage and all normal gates.
Necessary advice must be available, but it is not a direct veto.
An admitted decision rule gives it a meaning.

Parent decisions are permit, deny, or withhold.
A complete denial is not a missing result.
An effect after a denial needs its own authority, and its conditions must be met.
A prepared evaluation starts nothing.
The atomic commit records the receipt and the effects that can start.

## Outcomes are separate facts

| Boundary | Evidence established there | What remains unproved |
| --- | --- | --- |
| Request | A valid, identified request naming exact inputs and expected state | Authorization, admission, or effects |
| Admission | Required authority, support, context, and a retained claim when accepted | Successful execution or cessation |
| Execution | Validated owner outcome and effect readback for the claimed invocation | Participant delivery or observation |
| Delivery | The exact recipient, audience, policy, result join, and admitted delivery boundary | External transport or consumption beyond that boundary |
| Observation | A separate authenticated observation under the selected observer profile | Broader participant knowledge or universal equivalence |

An accepted receipt can belong to an operation that failed or is indeterminate.
An inject can change the world and still fail.
A delivery failure does not undo that change.
A missing delivery or observation shows no success and no denial.
An accepted cancellation does not prove that the work stopped.
A backend acknowledgement does not prove it either.

The [inject contracts](inject-occurrence-contracts.md) define the readback of each binding and the total result.
An unknown effect stays indeterminate until its owner supplies more evidence.
Reconciliation keeps the linked facts. It does not change the first outcome or give back a used permission.

## Supported arrangements

These rows describe the configured runtime. They do not certify a backend.
A contract declaration does not install a row.

| Arrangement | Required installation and pins | Demonstrated behavior and limit |
| --- | --- | --- |
| Repeated control | Compiled rev1 policy, API-409 v2 reader, `control.MixedControlBinding`, trusted live-cut owner | Two edges support two cycles in one episode. Each application has fresh identities and evidence. Exact retry adds no occurrence. |
| Modular evaluation | API-424 v2 selection/evaluation content pins, provider/v2, complete coverage and authorized stage inputs | Required dependencies govern release. Optional malformed advice is isolated. Supported effects use separately installed owners. |
| Participant-free inject | Original plan, exact node bindings, `control.InjectExecutionResolver`, operation provider and evidence resolver | An authored world effect has its own occurrence and outcome. No participant is synthesized. |
| Directed delivery | Matching compiled inject/control bindings, crossing owner and `ResolveDeliveryCut` | Exact accepted control and successful world result can produce a governed local carrier. This establishes no participant observation. |
| Simultaneous mixed execution | `control.NewMixedRuntimeBinding`, exact composition/mapping/time pins and separate bridge, coordinator and readers | Two active component runtimes execute a mapped action. Delivery and observation have separate stage evidence. |
| Staged handoff | Admitted phase transition, installed transfer owner, time coordination and independent owner readback | The phase advances only after verified transfer. Stale or contradictory ownership cannot establish success. |
| Reusable control plus mixed runtime | No supported joint installation | Configuration refuses the combination. Separate passing rows do not establish joint support. |
| Distributed dispatcher plus portable mixed services | No installed remote mixed-worker authority | Configuration refuses the combination. Local portable mixed execution remains available. |

Directed delivery still needs its authored schedule points.
A world occurrence can run without them, but its join to a participant is refused.
The provider sets which bindings, places and inputs an inject can use.
The current runtime does not support a general resume or the allocation of a new trial.
It does not repeat a reset or a compensation.
The [authored recovery guide](execution-recovery-migration.md) separates what you can write from what can run.

## Architecture and evidence

The [runtime architecture](../sdl/runtime-architecture.md#control-and-effect-evidence-flow) shows the owners and stores.
The [mixed execution model](../../migration/mixed-backend-execution.md#runtime-installation) defines how a stage settles and how its result is read back.
The [demonstration](mixed-control-demonstration.md) pins its test apparatus and compares new processes.
Its mixed report keeps `passed: false`, because it includes combinations without support.
The demonstration succeeds when each result agrees with its stated expectation.
It does not change the verdict of the report.

The evidence shows limited behavior with test implementations.
It does not qualify a native backend or guarantee physical time.
It does not show general equivalence, or transfer from a simulation to operations.
A second process does not show that another party ran it.

The [opacity migration](../../migration/participant-opacity-observed-evidence.md) needs observations of the execution and a new backend readback.
Its reference profile covers behavior through the runtime, where each denial looks the same.
It does not show useful opacity for permitted actions, ownership by the backend or a complete bisimulation proof.

## Historical and requirement records

API-409 occurrence v2 and API-424 evaluation v2 are separate version lines.
The semantic revision, the wire version, the schema hash, the profile revision and the store version are separate pins.
Old v1 records keep their readers, policies, identities and limits.

An accepted ADR or a retained report describes the time when it was published or run.
For example, the reusable-control specification starts with a statement that the runtime refuses.
That statement was true when it was published.
The page on [reusable participant control](reusable-participant-control.md) describes the current path.
The new path does not change MC-01–MC-09.

[API-409](../../requirements/API-409/requirement.md), [API-424](../../requirements/API-424/requirement.md),
[RUN-310](../../requirements/RUN-310/requirement.md), and [RUN-320](../../requirements/RUN-320/requirement.md) keep their recorded scope and traceability.
The ACTIVE status does not certify each backend or composition.
[ASR-537](../../requirements/ASR-537/requirement.md) stays DRAFT for its larger protocol of realization and transfer.
The #1018 demonstration and this page do not change that status.
The migration and replay of identities keep their owners.
