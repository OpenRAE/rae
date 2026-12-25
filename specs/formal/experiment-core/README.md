# Experiment core formal specification

This reference defines the EXP-701 through EXP-705 experiment-core contract boundary.
It also defines these extensions and interpretations:

- EXP-706: trial/replication interpretation.
- EXP-707, EXP-708, EXP-709, and EXP-715: evidence/measure extension.
- EXP-710, EXP-720, and EXP-722: run provenance extension.
- EXP-712: reproducibility/replay claim support.

The contract set includes:

- `experiment-task-v1`
- `experiment-apparatus-context-v1`
- `experiment-run-v1`
- `experiment-study-v1`
- `experiment-capture-spec-v1`
- `experiment-evidence-record-v1`
- `experiment-derived-measure-v1`
- `experiment-authoring-input-v1` (pre-run authoring input; ADR-074)
- optional `backend-manifest-v2` `capabilities.observation`
- canonical run traceability and realized-form disclosures inside
  `experiment-run-v1`

The contracts describe cyber range experiment artifacts. They do not implement
execution, storage, scheduling, APIs, or analysis engines.

`experiment-authoring-input-v1` (ADR-074) is the one input contract in this
domain: the pre-run experiment *specification* that binds a task to a run plan
before execution. It is the authoring counterpart to the archival run, study,
and apparatus-context outputs, analogous to how `sdl-authoring-input-v1` is the
authored counterpart to `instantiated-scenario-v1`.

<!-- vale RAES.HeadingCase = NO -->
## FM classification

Classification: FM2, Semantic Graph / Constraint.

<!-- vale RAES.HeadingCase = YES -->

Rationale:

- The design is not only local schema shape. It defines cross-artifact
  relationships between scenarios, tasks, apparatus contexts, runs, results, and
  studies.
- The required properties include type separation, provenance links,
  uniqueness, validity framing, apparatus/run distinction, and study membership
  constraints.
- The implementation evidence for this design is closed-world contract models,
  generated JSON Schemas, fixtures, and unit tests. It does not introduce an
  FM3 runtime state machine.

## Authoritative artifacts

- Normative prose: this directory.
- Architecture decisions:
  `docs/decisions/adrs/adr-055-experiment-core-contract-boundary.md` and
  `docs/decisions/adrs/adr-064-experiment-evidence-and-measure-contract-boundary.md`,
  and
  `docs/decisions/adrs/adr-065-experiment-run-provenance-contract-boundary.md`,
  and
  `docs/decisions/adrs/adr-068-experiment-trials-replication-and-replay-claims.md`,
  and
  `docs/decisions/adrs/adr-074-experiment-authoring-input-contract-boundary.md`.
- Machine-readable schemas: `contracts/schemas/experiment-core/`.
- Contract source: `implementations/go/contract/admission`.
- Schema generation: `implementations/tooling/go/cmd/contractgen/main.go`.
- Fixture corpus: `contracts/fixtures/experiment-core/`.

Published JSON Schemas are the portable structural contract.
They explicitly declare draft 2020-12 identity.
The OpenRAE semantic-invariant profile declares graph constraints that standard JSON Schema cannot portably enforce.
It uses `x-raes-semantic-profile` and `x-raes-invariants` metadata.
Each invariant records a stable id, severity, validator, and input contract/path set.
The `raes-semantic-invariants-v1` schema publishes the annotation shape, which schema generation validates.

Examples include metric key equality, task/run protocol binding, run time ordering, and result-evidence reference resolution.
Other examples are capture-requirement key resolution, raw evidence content disclosure, and derived-measure source evidence requirements.
They also include run provenance traceability, realized-form disclosure, study metric grounding, and manifest-selection and manifest-payload consistency.

## Definitions

### Scenario

An SDL scenario is the authored cyber range environment and behavior meaning.
It may include nodes, infrastructure, content, scoring, objectives, workflows,
participants, runtime declarations, and other scenario-local semantics.

A scenario is not an EXP task, run, apparatus context, or study.

### Task

An experiment task is the evaluation problem over a scenario or scenario
snapshot. It binds:

- a scenario reference;
- an evaluation protocol;
- task intent and intended use;
- metric definitions keyed by metric id, with the same metric id and a metric
  version embedded in each definition;
- population or construct;
- split/leakage controls or risk disclosures;
- apparatus constraints or explicit apparatus disclosure notes;
- at least one validity note and at least one supporting artifact reference.

One scenario may be used by many tasks. One task may be executed by many runs.

Tasks may carry `observation_demands` using the shared
`observation-demand-v1` contract. This is demand policy, not captured evidence
and not a realization constraint.

### Apparatus context

Execution apparatus context is the instrument setup for a run. It captures or
references:

- a canonical `processor` component with processor identity and manifest;
- a canonical `backend` component with backend identity and manifest;
- participant implementation identity and manifest refs where relevant;
- compatibility declarations;
- selected manifests and profiles;
- configuration parameters;
- stochastic controls;
- clock context;
- measurement channels;
- observed setup evidence;
- known limitations.

Apparatus context belongs with run provenance. It is not authored scenario
meaning and is not a result value.

Apparatus components are keyed by component id so duplicate component keys
cannot be represented in conforming JSON records. Component identity remains an
explicit field. Claim-bearing apparatus records reserve the `processor` and
`backend` component keys for the primary processor and backend used to
interpret the run.

### Run

An experiment run is an archival record of a specific execution of a declared
task. It binds:

- task reference;
- scenario snapshot reference;
- apparatus context;
- participant implementation provenance when participant implementation
  apparatus is present;
- parameter set;
- stochastic controls;
- start/end and clock context;
- run status and outcome status;
- evidence artifacts;
- result summaries keyed by result id;
- deviations and invalidation details;
- lineage references.

A run may reference live observation artifacts captured at a seal point. It
must not be reconstructed from mutable live control-plane state.

The pre-run `run_plan.observation_demands` carrier refines requested
collection, retention, export, and reporting basis independently. It does not
turn operational control data into archival run evidence.
Task, run-plan, and capture-specification demand carriers remain declarative;
their presence is not a live capture/export executor. Those integrations are
owned by #1112/#1209. The current control plane rejects requested export and
mandatory observation combined with backend mutation without a compensating
owner. Nonretained backend-selected descriptions are immediate manager results,
not archival evidence or recoverable control-plane bodies.

Task, prospective run-plan, archival run, and study carriers may declare
`evidence_requirement_relations`. Each relation is a typed `refine` or `extend` link from an exact task/run/study authority and immutable scenario snapshot.
The link goes to a canonical `evidence_requirements.<qualified-symbol>` declaration and an exact
capture-specification requirement. The relationship preserves both obligations;
it never serializes an overwritten effective requirement.

Cross-artifact
validation resolves only caller-supplied scenarios and capture specifications.
Refinements fail closed unless every named dimension preserves the authored
value and at least one has a governed monotone strengthening. Extensions and
refinements therefore add independent capture demands to admission.

Omitted relations add no capture detail and leave permitted realization choices to the backend. The authoritative trial compiler combines task and prospective run-plan relations and validates them against the immutable expanded scenario.
It admits their capture specifications together with each selected scenario's
base demands. Trial realization repeats that relation-aware compilation from
the plan's digest-bound task, authoring input, scenario family, and capture
specifications before processor planning. Authoritative archival run validation
resolves task and run relations from the supplied evidence scenarios and capture specifications.

Authoritative study validation similarly resolves its
own relations from explicit caller-supplied scenario and capture artifacts.
The current comparison profile uses relation-aware task, run, and study owner
projections so changing only an evidence obligation is a structural and
semantic change.

For EXP-706, one trial is one archival run record. Repeated runs of the same
task are represented by multiple run records with distinct `run_id` values, a
shared `task_ref`, and a compatible `scenario_snapshot_ref`. A repeated run
MUST NOT be represented by mutating one run record, by a tag, or by a backend
operation/workflow/episode identifier.

Complete archival run records require a completed time interval, clock context, at least one evidence artifact, and at least one result summary.
Each result summary must identify the metric, carry a value, and link to evidence.
Each result-summary evidence reference must resolve to an artifact id in the same run's `evidence_artifacts` set.

Cross-artifact task/run validation checks these relations:

- Run apparatus satisfies task apparatus constraints.
- The task evaluation protocol declares the run result metric ids.
- Task and metric evidence requirements resolve through capture requirements and evidence records to emitted artifact bytes.

Artifact ids and `satisfies_refs` entries alone do not prove satisfaction.
If a task or metric evidence requirement carries digest or path metadata, the validated binding MUST satisfy those fields.
It uses its concrete checksum and URI/path to satisfy them.

### Complete accounting of started work

Every started admitted entry MUST remain represented under its allocated `run_id`.
Authored retries MUST retain distinct attempt IDs within that run.
Transport redelivery MUST NOT create a new run or attempt.
A fresh replacement MUST retain its separate run ID and predecessor lineage.

`record_state` defaults to `archival` for existing records.
An explicit `partial` record MUST include `execution_accounting`.
Partial records MAY lack an end time, apparatus context, evidence artifacts, or traceability.
They MUST NOT invent missing facts or claim a successful scientific outcome.

Each attempt records its known execution, capture, and cleanup state.
An absent cleanup receipt MUST NOT imply successful cleanup.
Unknown or running execution MUST NOT establish an end time.
A run's start MUST match its first attempt start.
Complete accounting MUST include each attempt's cleanup receipt.

Archival execution accounting MUST include trial provenance.
It MUST agree on plan and entry identities, attempt membership, operation references, cleanup references, and terminal attempt.
Both record states MUST preserve admitted participant configurations, attempt limits, and exact cleanup receipt contents.
Deterministic plans MAY have no stochastic controls.
No control or parameter is invented to fill a field.
Legacy records without typed accounting retain their non-empty parameter and control requirements.

A missing or withheld result MAY have no evidence reference.
A reported result MUST carry evidence references and pass the existing evidence checks.
Partial records MUST NOT mint `ValidatedRunEvidence`.

Evidence history above the scientific proof limit MUST remain retained through exact versioned references and protected source records.
History retention MUST NOT enlarge the scientific proof limit.
A valid measured result and a cleanup failure MAY coexist.

Scientific outcome MUST come from the evaluation owner rather than execution status or measurement presence.
Absent evaluation MUST remain `not-evaluated`.
Successful execution MAY have a failed or inconclusive scientific outcome.
Neither record storage nor evidence acceptance grants retry or resource-reuse permission.

Study snapshots MAY pin an authored `definition_ref` with its original version and digest.
That reference MUST identify the same study.
Inherited study evidence relations keep the authored definition as their scope authority.
Authoritative consumers MUST resolve that exact definition and verify unchanged inherited policy and evidence relations.

Generated membership MUST reference exact stored run versions.
The study MUST preserve intended target counts and disclose failed evidence checks or shortfalls.
Accounting MUST distinguish runs, attempts, retries, replacements, and unresolved work.

Metrics MUST state their observed and missing populations.
Missing values MUST NOT become implicit zeroes.
Metric eligibility and study membership MUST use the same replacement-aware population.
Replaced parents MUST remain in complete accounting but MUST NOT enter the eligible analysis population.
Enabled replacement policies MUST use replacement-aware validation even when replacement history is empty.

All archive paths MUST respect retained artifact version ownership and reject changed bytes before publication.
Each writer MUST retain its exact candidate before external archive I/O and resume those bytes after an uncertain write.

Additional accounting versions MAY pin an original run through `derived_from_refs` when scientific facts and prior lineage match exactly.
Scientific checks and study evaluation membership MUST remain bound to the original exact artifact version.

Original scientific versions MUST be resolvable from either runtime archive path.
Additional accounting versions MUST NOT create ambiguous competing originals.
Accounting lineage MUST NOT transfer scientific proof to a new version or authorize changed scientific facts.
Archive publication MUST retain referenced scientific versions and replacement history alongside additional accounting versions.

### Run traceability

Run traceability is the EXP-710 path from the run to the evidence and claims
that interpret it. The `experiment-run-v1` `traceability` block binds:

- capture specification refs;
- raw evidence-record refs;
- derived-measure refs;
- claim, result, report, or analysis refs;
- optional notes for human review.

Traceability belongs in the run because the run is the record that knows the
task, scenario snapshot, apparatus, evidence, result summaries, and generated
artifacts together. It is not a separate graph service and not an alternative
run schema.

For EXP-712, run traceability is the support surface for reproducibility and
replay claims. It records what capture specifications, raw evidence records,
derived measures, claim/report artifacts, disclosures, and lineage refs are
available for review. It does not guarantee executable replay, artifact
dereference, hidden backend-state reconstruction, or derived-result
recomputation.

### Evidence source and augmentation provenance

EXP-732 uses the existing run as the archival join point. Preserve the authored
SDL carrier at a pinned revision as well as the instantiated scenario snapshot.
Retain the capture specification and its requirement ids alongside the raw
evidence records. A reference to a mutable authoring file cannot reconstruct
historical intent. Capture-specification bindings remain explicit; unresolved
SDL capture references fail admission rather than implying a generated binding.

The portable chain has three distinct parts:

- Authored intent: the retained scenario source/snapshot and capture
  specification state what evidence was required. A record's
  `capture_spec_ref` and `capture_requirement_ref` identify that obligation.
- Realized sources: run `traceability.evidence_record_refs` identify the records
  whose `source_refs`, capture window, content reference, and redaction/loss
  disclosures describe capture. The admitted measurement channel must resolve
  in the run apparatus and agree with a record source. A supplied
  `apparatus_context_ref` must match that apparatus; omission remains valid
  because the run already embeds it.
- Augmentation: run `augmentation_disclosures` retain processor/backend
  identity, purpose, carriers, affected refs, visibility, and observer effects.
  The declared producer must resolve to a matching apparatus component.
  Operational-only augmentation remains disclosed even when its purpose and
  classifications do not require supporting captured evidence.

`validate_experiment_run_against_task()` uses content-backed evidence inputs to
check these execution and apparatus joins, together with the existing content
proof. Run/apparatus and augmentation-producer references may omit a version;
when supplied it must match. Digest/path qualifiers on those references cannot
be verified from the supplied in-memory identities and are rejected. The
separate content references retain checksums and locators for byte validation.
Consumers also run `observability_evidence_conformance_diagnostics()` for
portable affected-carrier and purpose-dependent evidence requirements.

These checks preserve and validate the declared provenance chain.
They do not collect evidence, retain external artifacts, resolve authored SDL into capture
specifications, or attest every additional source or augmentation side effect.
Archival callers must retain the referenced immutable artifacts. Unsupported,
partial, or withheld capture stays disclosed without claiming satisfaction.
The validator never dereferences locators or reads host paths.

### Realized form disclosure

Realized-form disclosure is the EXP-722 record of concrete forms chosen for
concerns left open by the authored scenario, task, or apparatus declaration.
Each disclosure binds:

- a stable concern id and concern kind;
- the realization basis, such as processor-realized or backend-realized;
- the processor, backend, operator, or observation reference that made or
  recorded the realization;
- the authored reference when one exists;
- either a realized reference or a realized value summary;
- disclosure prose and optional evidence-record refs.

Realized-form disclosures are part of run provenance. They are not authored
scenario meaning, are not raw evidence records, and are not derived measures or
results.

Runtime realization-description observations project into this canonical
disclosure model. The projection preserves the concern, truthful achieved
basis, backend identity, bounded value summary, integrity statement, and
evidence-record references. It does not expose an internal protected-value
carrier as a second public disclosure contract.

### Capture specification

Each capture requirement may carry the same scoped `observation_demand` rule.
The capture requirement still owns its source, window, channel, sensitivity,
redaction, integrity, retention, and loss disclosure.
The demand rule controls
whether and where that work is selected. A demand is never proof of capture.

An experiment capture specification is the declarative EXP-707 statement of
what evidence should be captured for an experiment scope. It binds:

- task, run, apparatus, or adjacent scope references;
- capture windows;
- capture requirements keyed by requirement id;
- measurement channel references;
- expected media types and artifact roles;
- sensitivity, redaction, integrity, retention, and loss-disclosure
  expectations;
- validity notes and supporting artifacts.

A capture specification is not proof that capture occurred. It is an intent and
review surface that raw evidence records can cite.

### Evidence record

An experiment evidence record is the raw EXP-708 evidence surface. It binds:

- a capture specification reference;
- a capture requirement reference;
- a run reference, plus optional task and apparatus context references;
- source references and evidence kind;
- capture timestamp and capture window reference;
- raw content as an artifact reference, content URI with checksum, or bounded
  payload summary;
- sensitivity, redaction state, loss disclosure when needed, and provenance.

Evidence records MUST NOT carry metric ids, computed values, scores, or
evaluation decisions. Those belong in derived measures or run summaries.

### Derived measure

An experiment derived measure is the EXP-709 interpreted output surface. It
binds:

- a metric or evaluation reference;
- derivation method id, version, parameters, and description;
- one or more source evidence-record references;
- generation timestamp;
- value status and value when reported;
- uncertainty, limitations, and provenance.

Derived measures MUST NOT stand in for raw observations. Their reviewability
depends on following `source_evidence_refs` back to evidence records.

### Backend observation capability

The optional EXP-715 `backend-manifest-v2` `capabilities.observation` block
declares whether a backend can support observation/evidence collection
surfaces. It binds supported capture kinds, source channel kinds, evidence
contracts, media types, sealing modes, redaction support, loss-disclosure
support, chain-of-custody support, and constraints.

Observation capability is not orchestrator, evaluator, or participant-runtime
capability. It is a backend apparatus claim that must be backed by published
experiment evidence contracts and governed concept bindings.
Runtime implementations refine that portable claim into stable selector-family
patterns (data kind, supported names, scope/component family, window, and
bounded coverage). Admission binds a compiled scenario selector to one
unambiguous most-specific pattern; adapter registration does not depend on a
scenario-specific serialized selector key.

### Study or collection

A study groups tasks, runs, results, evidence, reports, and analysis artifacts
for comparison, benchmarking, replication, or collection management. A
collection is represented by `study_kind: collection` in the same contract.

Studies carry accountable analysis context:

- owner;
- purpose and research questions;
- inclusion criteria;
- membership roles keyed by member id;
- factors and treatments keyed by factor id;
- structured run allocation plan;
- analysis plan with metric, primary metric, statistical-method,
  uncertainty-method, multiple-comparison, and missing-data policy records;
- validity notes;
- report and export artifact refs.

For EXP-706, replications, cohorts, benchmarks, comparisons, and controlled variation are study allocation semantics.
They use evaluation-run membership groupings, declared factors and levels, blocking factors, and condition assignments.
They also use `target_runs_per_condition`, `replication_policy`, `stopping_rule`, and the analysis plan.
Condition assignment evidence must be grounded in auditable run-level facts.
These include participant implementation provenance, processor/backend identity, apparatus context, selected manifests, and capability declarations.
They also include measurement channels, task/scenario snapshot identity, non-opaque parameters, and stochastic controls.

### Experiment authoring input

An experiment authoring input is the pre-run *specification* of an experiment,
distinct from the archival run/study/apparatus-context records it will later
produce. It binds:

- a `task_ref` to a separately authored `experiment-task-v1`, and optionally an
  `intended_scenario_ref` to a scenario snapshot;
- declared apparatus intent (the input-shaped apparatus constraints), distinct
  from the run-scoped observed apparatus context;
- a run plan: optional stochastic controls and an episode control (turn order, logical step count, termination).
  It has either a condition `allocation` plan or a scalar `target_run_count`, and a closed keyed selection-policy registry.
  It also has
  red-variant selections keyed by variant id, optional run-scoped evidence
  requirement relations, and an optional clock intent;
- study factors keyed by factor id;
- capture-specification references, validity notes, and supporting artifacts.

An authoring input is not a run, study, or apparatus-context record. It carries
no execution provenance, results, or observed evidence. It reuses the archival
family's input-shaped value models (apparatus constraints, run allocation,
stochastic controls, factors, clock context) by reference or embedding and does
not re-declare task, scenario, or capture-specification meaning. The reused run-allocation model annotates its semantic invariant against `experiment-study-v1` even when embedded here.
That annotation is descriptive only.
The OpenRAE model validator runs regardless of the embedding contract.

## Invariants

### Separation

1. A task reference to scenario material MUST use `scenario` or
   `scenario-snapshot` as the reference kind.
2. A run MUST reference exactly one task and one scenario snapshot. The task can reference a generic scenario rather than a snapshot.
   In that case, the run snapshot MUST still use the same scenario identity. Generic scenario references are id-only;
   version, digest, or path binding requires `scenario-snapshot`.
   For composed SDL scenarios, the `scenario-snapshot` digest identifies the
   expanded canonical scenario after import resolution, namespace rewriting, and
   full-scenario semantic validation. Module source paths, module ids/namespaces, lock records, and fragment digests are preserved as evidence/audit metadata.
   They are not alternate runtime identities.
3. A run MUST carry apparatus context; apparatus context MUST NOT be represented
   only by free-form metadata or backend-private logs.
4. A study MUST group typed artifact references.
   It MUST NOT redefine the task,
   run, apparatus, result, or evidence payloads it references.
5. SDL objectives MUST remain scenario-local objectives and MUST NOT be treated
   as EXP task records.
6. Some collections have uniqueness as a contract invariant.
   These are metric definitions, apparatus components, run result summaries, study memberships, and study factors.
   They MUST use object keys as their stable local identifiers. Metric definition keys
   MUST match their embedded `metric_id` values.
7. Manifest-specific fields, including required task manifests, component
   manifests, and selected apparatus manifests, MUST use `manifest` as their
   reference kind.
8. Processor and backend constraint fields MUST use processor- and
   backend-constrained references rather than generic artifact references.
   Processor/backend identity references MUST NOT carry digest or path qualifiers.
   Digest-bound apparatus evidence MUST use canonical processor/backend manifest references.
   It can also use evidence requirements that can be validated against concrete payloads.
9. Run task references and study task/run membership references MUST NOT carry digest or path qualifiers.
   A future validator can bind those fields to concrete task/run payload artifacts and remove this limit.
10. Study membership roles MUST constrain the referenced artifact kind: task roles reference tasks, and run roles reference runs.
    Result roles reference results, and evidence roles reference evidence.
    Analysis roles reference analysis artifacts.
11. Processor and backend identity constraints MUST resolve to required
    manifest references with matching identity ids and manifest schema
    versions. For processor/backend manifests, the manifest `ref_id` MUST match
    the `subject_ref.ref_id`. Manifest references for apparatus identity MUST carry a `subject_ref`.
    The `subject_ref` identifies the processor or backend identity and version described by the manifest. Manifest references MUST NOT carry path qualifiers.
    Digest-qualified manifest references MUST identify a processor
    or backend subject and the supported processor/backend manifest schema
    version.
12. Required task apparatus capabilities MUST resolve to capability references
    in the run apparatus compatibility declarations or component compatibility
    references.
13. Capture specifications, evidence records, and derived measures MUST use
    distinct reference kinds: `capture-spec`, `evidence-record`, and
    `derived-measure`.
14. Capture specification `capture_requirements` keys MUST match embedded
    `requirement_id` values, and requirement `window_refs` MUST resolve to
    declared capture windows.
15. Evidence records MUST cite a capture specification and requirement, and carry raw content.
    They MUST NOT include metric ids or derived values.
16. Derived measures MUST cite at least one evidence record and MUST NOT be
    treated as raw evidence.
17. Backends that declare `capabilities.observation` MUST declare the published
    experiment evidence contracts that make the observation claim inspectable.
18. `experiment-run-v1` is the canonical run provenance record. OpenRAE MUST NOT publish a parallel run-provenance root schema for the same archival run facts.
    Only a later ADR that supersedes this boundary can change this.
19. Complete archival run traceability MUST link at least one capture specification
    and at least one evidence record. An explicit partial run MAY lack those facts.
    It MUST carry typed execution accounting and MUST NOT claim evidence satisfaction.
    Claim refs MUST be grounded by derived-measure refs.
20. Realized-form disclosures MUST carry a realized reference or a realized
    value summary. Processor-realized disclosures MUST be attributed to a
    processor reference, and backend-realized disclosures MUST be attributed to
    a backend reference.
21. `experiment-run-v1` is the trial record for the current model. OpenRAE MUST NOT publish a parallel trial root schema for the same task execution facts.
    Only a later ADR that supersedes this boundary can change this.
22. Repeated executions of the same task MUST use distinct run records with distinct `run_id` values.
    The records MUST have a shared `task_ref` and compatible
    scenario snapshot identity. Operation ids, workflow ids, runtime snapshot ids, and participant episode ids MUST NOT stand in for repeated-run identity.
    Backend-native execution ids, tags, and mutable run statuses MUST NOT stand in for it either.
23. Reproducibility and replay claims MUST use the run traceability chain.
    The chain goes from run context to capture specs, evidence records, derived measures, and
    claim/report refs. OpenRAE MUST NOT publish parallel replay-run, reproducibility-claim, replay-claim, or provenance-graph root schemas for the same facts.
    Only a later ADR that supersedes this boundary can change this.
24. An experiment authoring input MUST reference its task with a `task` reference.
    It MUST NOT embed or re-declare task, scenario, or capture-specification meaning.
    Scenario intent uses `scenario` or
    `scenario-snapshot` references and capture intent uses `capture-spec`
    references.
25. An experiment authoring input run plan MUST declare exactly one run-count
    source: either a condition `allocation` plan or a scalar `target_run_count`.
    Red-variant selection map keys MUST match their embedded `variant_id`, and
    declared allocation blocking factors MUST resolve to declared spec factors.
    Every condition factor and level MUST resolve to the containing spec's
    declarations, in both `descriptive` and `explicit-required` postures.
    Authors choose these declarations for each experiment; no exhaustive domain
    catalog is required. Conditions need not assign every declared factor.
    Membership alone grants no configuration authority and resolves no external
    ontology.
26. An experiment authoring input is an input artifact. It MUST NOT be treated
    as, or substituted for, an `experiment-run-v1`, `experiment-study-v1`, or
    `experiment-apparatus-context-v1` record. Its declared apparatus intent uses
    the input-shaped apparatus constraints, not the run-scoped observed
    apparatus context.
27. Selection-policy map keys MUST match their embedded `policy_id`. Every policy MUST declare one of the closed purposes `controlled-factor`, `nuisance-variation`, or `fixed-configuration`.
    Its policy kind MUST admit that purpose.
    Its `output_bound` MUST be positive, finite, and no greater than
    the declared run count.
28. Version 1 selection policy kinds are `fixed`, `enumerate`, `product`,
    `stratified`, and `sample`. Products MUST reference at least two declared
    policies, form an acyclic graph, and declare the exact checked product
    bound. Equal stratification MUST join every compared allocation condition
    to one declared factor level with the allocation's exact per-condition run
    count.
29. Deterministic selection policies MUST NOT require a synthetic seed.
    `sample` MUST use uniform sampling with replacement and declare a sample count equal to the run allocation.
    It MUST resolve exactly one executable sampling or randomization control.
    That control's accepted profile supplies bounded-integer
    transform version 1. Weighted, without-replacement, permutation, and t-way
    policies fail closed until their exact accepted transform semantics exist.
30. Policy point references and outcomes MUST be admitted against a trusted,
    semantically validated expanded scenario family. Fixed outcomes MUST be
    members of their declared scalar, governed-reference, alternative, subset,
    order, or logical-timing domain. Exhaustive and sampled populations MUST be
    finite and exactly bounded.

<!-- vale RAES.HeadingCase = NO -->
### Factorial condition generation (EXP-719)

`factorial_design` is an optional authoring child under
`experiment-authoring-input-v1`. The `factorial-bindings-v1` profile crosses
only its explicitly named `factor_ids`; each must resolve to a declared
factor with nonempty unique levels, and `level_bindings` must cover exactly
those levels. Templates reuse the binding contract's target, value, scalar
type, and owner shapes for scenario and participant implementation planes.
One level may bind multiple targets. Apparatus bindings retain their separate
authority. No target is inferred from a parameter name.

<!-- vale RAES.HeadingCase = YES -->

Before materialization, reject more than 16 dimensions, 64 levels per dimension, or 16 bindings per level.
Also reject more than the declared `condition_bound` (at most 10000), 10000 logical runs, or 10000 generated bindings.
Counts are strict integers. Empty, duplicate, unknown, conflicting, or
operationally indistinguishable conditions fail atomically. Owner admission
must also reject canonical/alias collisions and conditions that become
indistinguishable after target resolution.

Participant comparisons use complete effective values, including defaults,
and exclude default/override origin. Every selected participant referenced
anywhere in the design receives a complete configuration in each condition,
even when that condition supplies no override for it. Configuration identity
and manifest version must match the selected manifest authority.

Sort factor and level identities by code point and generate their complete
Cartesian product. A condition identity is `condition-` followed by the first
48 lowercase hexadecimal characters of the JCS/SHA-256 digest of its
factor-to-level map. A binding identity is `binding-` followed by the full
JCS/SHA-256 hexadecimal digest of `[condition_id, factor_id, target.canonical_key()]`.
Any identity collision fails the design.

Emit the existing allocation and
binding-descriptor children, sort conditions and descriptors by identity,
select `explicit-required`, and preserve generation intent. Supplied children
must equal the generated children; they cannot override them. Compact input
may omit these generated children. Serialization records the materialization.

Condition `required_bindings` are archival matching criteria. Their factor,
level, and condition joins must agree with the assignment. Matching requires
actual realized descriptor values and owners across both planes; source
factor/condition labels alone are insufficient. When owner admission resolves
aliases, archival study criteria use the canonical descriptors from admitted
entries. Plan-aware run validation requires every admitted binding, exact
participant configuration digest, selected implementation/manifest, and the
allocation control. Existing ref/parameter and difficulty criteria continue
to apply.

#### Typed factorial treatments (`factorial-treatments-v1`)

This profile adds typed scenario selections beside scalar bindings.
The `factorial-bindings-v1` profile retains its existing meanings and bytes.
The new profile replaces `level_bindings` with `level_effects`.
Each declared factor level contains `bindings`, `selections`, or both.

Bindings reuse the existing scalar template.
Each level MUST contribute between one and sixteen combined effects.
No factor, level, participant, node, model, prompt, or environment name has special meaning.

A selection template contains these fields:

| Field | Authority |
| --- | --- |
| `target` | Existing scenario target: family id, variation-point id, canonical owner target id, and `plane: scenario` |
| `scenario_family_digest` | Exact composed family SHA-256 commitment |
| `owner` | Existing contract and validator identity/version record |
| `outcome` | Existing discriminated literal, reference, member, subset, or order outcome |

An SDL alternative MUST use a `member` outcome with its declared member id.
A member id MUST NOT become a scalar string binding.
The family retains the member's typed payload.
Node presence with coupled runtime inventory therefore needs one member selection.

The experiment does not copy node or inventory definitions.
Scalar node configuration uses declared SDL parameters.
Structural configuration uses only the reviewed slots in
[SDL variation points](../../sdl/variation-points.md#4-typed-target-slots).
Packages, environment entries, filesystem entries, and nested structural writes remain unsupported.
New slots require justification and admission at their owning SDL model.

Generated `required_selections` retain each selection template and add
`selection_id`, `source_factor_id`, `source_factor_level_id`, and `source_condition_id`.
All source joins MUST match the enclosing assignment and declared factors.
The selection id is `selection-` followed by the full JCS/SHA-256 hexadecimal digest of
`[condition_id, factor_id, target.canonical_key()]`.

The condition and scalar binding identity formulas remain unchanged.
Selection-only conditions retain `explicit-required` without dummy descriptors or parameters.
Supplied allocation and binding materializations MUST equal the generated result.
Serialization preserves both design intent and generated criteria.

Factor effects and invariant fixed policies MUST cover every family point exactly once in every condition.
Accompanying policies MUST have `kind: fixed`, `purpose: fixed-configuration`, and `output_bound: 1`.
They MUST NOT carry `binding_descriptor_refs` or invented factor provenance.

Other accompanying policy kinds fail closed.
Duplicate point selections fail even when their values agree.
This includes overlap between fixed policies, scalar scenario bindings, and typed selections.
Bindings also retain canonical target and alias collision checks.

Owner admission MUST check the exact family, point, canonical target, owner, and outcome domain together.
All choices apply against the unchanged composed family.
Different points retain SDL's existing write agreement rules.

Node absence conflicts with descendant writes.
Coupled and separate inventory writes may agree on the same collection.
Unequal writes fail.
Whole-scenario validation checks constraints, surviving references, participant applicability, and realization requirements.
One invalid Cartesian combination MUST reject the entire design.
No condition may be omitted, resampled, renamed, or relabelled.

The existing limits on dimensions, levels, conditions, and logical runs still apply.
Combined work across logical runs MUST NOT exceed 10000.
Each scalar binding costs one work unit.
Each selection costs one plus its subset or order member count.

Fixed selections contribute the same cost in every logical run.
The bound uses each factor's maximum level cost before Cartesian expansion.
Expanded authoring serialization MUST NOT exceed 8 MiB.
Producers check a conservative upper bound before condition construction.
The public authoring loader retains its 64 KiB input limit.
Compiler entry, domain, plan-byte, and diagnostic limits remain separate and binding.

Distinctness MUST compare effective scenario content and complete participant values after owner admission.
Participant defaults apply in every condition, including conditions without overrides.
Source labels, member labels, policy ids, and default/override provenance do not prove different effects.
Typed member identities remain in provenance even when effective effects compare equal.

Admitted selections embed the exact descriptor in `treatment`.
Their point and outcome MUST agree with that descriptor.
The plan records `profiles.treatment_profile: factorial-treatments-v1`.
The descriptor's family id and digest MUST match the plan's pinned family.

Its condition MUST match the entry coordinate.
Conflicting source levels for one factor fail.
Existing coordinate, entry, and archival run identity profiles retain their meanings.
The new field is absent from legacy serialization.

Archival runs carry exact descriptors in `realized_selections`.
Study matching requires every `required_selections` descriptor, including its complete source joins.
Plan-aware matching requires the exact admitted descriptor set.
Omission, substitution, and relabelling fail even when the selected member is equal.

These records state realized claims, not independent proof of execution.
Existing participant configuration preserves ACT-620 asset and content commitments.
Existing secret-reference bindings retain opaque references without secret resolution.
Resolved secrets MUST NOT enter these records, digests, diagnostics, or fixtures.

The reference compiler supports this profile through owner admission, complete scenario selection, sealing, and replay.
Manual authoring allocations with `required_selections` still require this factorial profile.
The public one-entry realizer verifies the supplied authoring selection sets.
Source-aware readmission recompiles separately trusted original inputs and compares the complete sealed plan.
Plan-only reload verifies internal consistency; it cannot authenticate unavailable original intent.
See the [public example](../../../docs/explain/reference/typed-factorial-example.md).

`run_plan.allocation_policy` names the executable randomized allocation
procedure and stochastic control. Descriptive `allocation_method` and
`blocking_factors` do not execute allocation. The exact plan-scope algorithm,
sealed record, replay rules, and dispatch/receipt joins are specified in
[trial realization](../scenario-variation-trial-realization/README.md#designed-compiler-and-allocation-profiles-exp-719).

### provenance

1. Experiment artifacts MUST have stable identifiers and schema versions.
2. Evidence-bearing artifact references MUST include media type, URI, checksum,
   byte size, creation time, source, and sensitivity metadata.
3. Experiment-core archival times MUST use RFC 3339 date-times.
   This includes the standard's lower-case `t`/`z` allowance and only known valid UTC leap-second instants.
4. Checksums and reference digests MUST identify their digest algorithm and use
   algorithm-appropriate hex digest lengths.
5. Run evidence and result summaries MUST be linkable back to the run that
   generated or recorded them. Run result `evidence_refs` are artifact-id links within the same run.
   They MUST NOT carry version, digest, or path qualifiers.
   Artifact `satisfies_refs` MAY carry evidence concept versions.
   They MUST NOT carry digest or path qualifiers, because concrete checksum/URI metadata belongs
   on the artifact record.
6. Invalidation MUST be explicit when a run is marked `invalidated`.
7. Apparatus context MUST identify selected manifests, compatibility declarations, configuration parameters, and stochastic controls.
   It MUST also identify clocks,
   measurement channels, observed setup evidence, and known limitations.
8. Completed run intervals MUST not end before they start.
9. Canonical apparatus processor and backend component manifests MUST appear in the same record's selected manifests.
   They MUST have matching reference identity and digest metadata.
   Their `subject_ref` values MUST match the component identities. Manifest path qualifiers are not part of the v1 apparatus
   contract. Selected manifests MUST NOT contain multiple refs for the same
   subject identity and manifest schema version. Digest-qualified selected
   manifests MUST be the canonical processor/backend component manifests.
   Compatibility declarations, component compatibility refs, and measurement channel refs MUST NOT carry digest or path qualifiers.
   This limit applies until a future
   validator binds those fields to concrete profile, capability, or measurement
   payload artifacts.
10. Study and benchmark records MUST carry research questions, run allocation, validity notes, and an analysis plan.
    The plan MUST have at least one metric and a primary metric.
    It MUST also have structured statistical, uncertainty, multiple-comparison, and
    missing-data policies.
11. OpenRAE semantic validation MUST be able to resolve canonical processor and backend manifest references to concrete manifest payloads.
    The payloads MUST have matching identities, schema versions, optional digest evidence, and mutual
    processor/backend compatibility declarations.
12. Study analysis metrics MUST be grounded in the metric definitions of the included task protocols.
    Result summaries in included evaluation runs MUST represent them, including explicit missing/withheld statuses.
    The study can support comparison claims only after these conditions hold.
13. Study run-allocation `compared_conditions` MUST have matching `condition_assignments`.
    These reference declared study factor levels and auditable run-level criteria.
    Examples of criteria are participant implementation, processor, backend, apparatus context, manifest, and capability.
    Other criteria are measurement channel, task/scenario snapshot identity, or non-opaque parameter values.
    Opaque catch-all references and `other` parameter kinds MUST NOT be used as
    condition-assignment evidence. Participant implementation condition
    references MUST resolve through run-level participant implementation
    provenance, not only through an apparatus component identity. Condition-assignment references MUST NOT carry digest or path qualifiers.
    Digest/path evidence binding belongs to task evidence requirements and canonical processor/backend
    manifest payload validation. Compared conditions MUST NOT share identical factor-level
    combinations or identical run-level criteria.
14. Included evaluation-run membership groupings MUST reference declared `compared_conditions`.
    A single run MUST NOT be counted in multiple conditions.
    Each included run MUST satisfy exactly one condition assignment.
    Invalidated/superseded/not-evaluated runs MUST NOT satisfy a declared run allocation.
    When run allocation is declared, every condition MUST meet the predeclared `target_runs_per_condition`.
    This MUST hold before the study can support analysis or comparison claims. Analysis-bearing
    collection/cohort records without
    `run_allocation` MUST still exclude invalidated, superseded, and
    not-evaluated evaluation runs.
15. Run-allocation `blocking_factors` MUST reference declared blocking,
    stratification, apparatus, or control study factors with declared levels.
16. Capture windows MUST declare a start, end, or trigger.
    An interval with
    both start and end MUST NOT end before it starts.
17. Evidence records MUST use valid RFC 3339 `captured_at` timestamps.
    Redacted or withheld evidence records MUST disclose the loss in
    `raw_content.loss_disclosure`.
18. Derived measures MUST use valid RFC 3339 `generated_at` timestamps.
    Reported measures MUST include a value; missing, withheld, and
    not-applicable measures MUST NOT include a value.
19. Observation capability terms MUST be validated through the governed
    concept-authority scopes for capture kinds, channel kinds, and sealing
    modes.
20. Realized-form disclosure evidence refs MUST be present in the containing
    run's traceability evidence-record refs.
21. Replication, cohort, benchmark, comparison, and controlled-variation claims
    MUST be grounded in study membership and run allocation. Tags, folders, evaluator detail, and runtime metadata MUST NOT replace study membership and allocation.
    Audit details, diagnostics, backend-private logs, and free-form notes MUST NOT replace them either.
22. The preserved run context, evidence availability, redaction, and loss disclosure MUST limit replay and reproducibility claim strength.
    Observer effects, unsupported runtime surfaces, external artifact availability, and apparatus limitations MUST also limit it.
    These limits are recorded in the relevant run, evidence, derived
    measure, disclosure, and study artifacts.

### Closed-world contracts

1. Published contracts MUST be closed-world Pydantic `ContractModel` shapes.
2. JSON Schemas MUST be generated through `schema_bundle()` and
   `implementations/tooling/go/cmd/contractgen/main.go`.
3. `contracts/schemas/` MUST NOT be edited by hand.
4. Valid fixtures MUST validate against their published schemas. Invalid
   fixtures for schema-expressible invariants MUST fail both the published JSON
   Schema and the Python contract model.
5. A consumer that uses only generic JSON Schema can validate the portable
   structure. It MUST NOT claim full OpenRAE experiment-core conformance until it
   applies the OpenRAE semantic validation of each invariant in
   `x-raes-invariants`.

### Security and redaction

1. Experiment-core records are not a credential, traceback, process-argument, or
   raw backend-inspect transport.
   Version 1 automated enforcement covers the closed-world field set and checked-in artifact secret scanning.
   It also covers artifact sensitivity metadata and redaction-aware parameter validators.
   It does not claim complete semantic detection of every sensitive string a producer could
   place in free-text fields.
2. Artifact references that point at restricted or redacted evidence MUST carry
   sensitivity metadata.
3. Structured experiment parameters marked `redacted` or `withheld` MUST NOT
   include concrete values.
4. Later API exposure MUST reuse existing control-plane identity, role,
   request-size, audit, idempotency, response-model, and redacted-error
   patterns.

## Literature-based criteria

The research notes in `docs/research/experiment-core/` provide the evidence
base. The most load-bearing criteria are:

- ML reproducibility: task protocols, metric definitions, data/split/leakage
  controls, repeated runs, stochastic controls, and uncertainty/analysis plans.
- Experiment databases: separable task, run, evaluation, and collection
  records.
- Provenance and FAIR packaging: stable identifiers, artifact roles, lineage,
  and exportable evidence bundles.
- Cyber range/testbed research: apparatus configuration, fidelity, host/VM
  context, and cross-testbed reproduction are part of result validity.
- Empirical software engineering and simulation V&V: validity threats,
  treatments, controls, replication, calibration, and uncertainty context.

## Non-goals

- Runtime execution.
- Run persistence.
- Study management services.
- Statistical analysis engines.
- HTTP APIs.
- New SDL authoring syntax.
- PROV, RO-Crate, OpenML, or MLflow as the internal OpenRAE schema.
- Runtime evidence capture, artifact storage, retention jobs, or capture
  schedulers.
- Backend-native packet/log/trace parsers.
- Processor logic that computes derived measures from evidence records.
- New trial, replay-run, reproducibility-claim, replay-claim, or provenance
  graph root schemas for facts already carried by experiment-core contracts.
- Runtime replay execution, replay scheduling, artifact dereference APIs,
  retention storage, or query services.
- Orchestration or execution of authored experiment specifications, or
  producing archival run/study records from an `experiment-authoring-input-v1`.

## Partial realization descriptions

`experiment-evidence-record-v1` and realized-form disclosures in
`experiment-run-v1` MAY carry `typed_description`. Its embedded
`realization-description/v1` revision describes facts; it is not a new capture
specification or authoring root. Omission preserves the existing contract.
Consumers that do not support the embedded revision MUST reject it rather than
silently replacing its meaning with a summary string.

The description MUST bind the original authored reference by identity, version
and digest. Each fact has an explicit semantic pointer, stable fact identity,
knowledge state, and optional recursive value. Source identity/version, time,
window and actual basis are inherited from description provenance unless the
fact overrides them. Operation, configuration and evidence references retain
their existing reference contracts. Backend selection is distinct from observed
or independently verified evidence; observed bases require evidence references.

Known values reuse the literal, record, keyed-collection and sequence structures
from recursive realization constraints. Their role is descriptive: every node
has an explicit backend or observation origin, neutral presence/cardinality,
and undefined author closure. No authoring or deployment defaults fill missing fields.

Known null, false, zero, empty text and empty collections remain values.
Not observed, known absent, withheld, contradictory and not applicable are
separate states without values. Keyed members MUST agree with their semantic
identity fields. Ordered sequences retain order and duplicates.

Coverage names its field or collection universe, profile, subject, subset of
fact identities, completeness and limitations. Recursive coverage is explicit.
Partial coverage does not close a collection, establish global machine
completeness, or prove absence outside its scope. Incompatible assertions retain
their individual identities and provenance. Equal subject/time/window and
execution/configuration bindings permit conflict detection; different windows
require explicit reconciliation and are not automatically contradictions.

Private detail reuses exact domain-profile coordinates and descriptive bindings.
Offline profile admission uses the existing namespace trust, local definitions,
operation support and explicit opaque-exchange policy. Opaque carriage is not
comparison or promotion support. Descriptive schema validity is not proof of
successful realization, required emitted capture, or independent verification.
The existing capture-offer and content-backed evidence validators remain binding.

Typed detail follows the same demand selectors, protection callbacks, retention
decision and terminal operation transaction as other descriptions. Producers
receive the selected scope before acquisition. Retention-disabled reports MUST
NOT enter durable results and recovery MUST NOT reacquire them. No experimental
demand creates no experimental collection, regardless of author detail. Export
and required observation with mutation remain unsupported where their existing
delivery or compensation owner is unavailable. RAE supplies these semantics and
conformance boundaries; concrete collection and realization remain backend work.

Profile bindings in a typed description MUST name their enclosing fact's
semantic subtree and the actual lifecycle carrier. Evidence-record bindings
use owner `experiment-evidence-record-v1` and phase `capture`; realized-form
bindings use owner `experiment-run-v1` and phase `realization-description`.
Nested bindings MUST retain the carrier and remain within their parent's scope.
Their provenance MUST agree with the fact's achieved basis. Observed profile
reference IDs MUST join the fact's evidence references and the evidence
reference accepted by the outer report verifier.

The reference reporting API's evidence identifier denotes an unqualified
`evidence-record` reference. Every effective retained fact and coverage
provenance MUST match that complete identity: kind and ID agree, and version,
digest and path are absent. Matching only the ID MUST NOT authorize additional
qualifiers or differently qualified references sharing that ID. Profile
provenance IDs resolve through the same boundary. A fact or coverage override
replaces the default provenance for that claim; the default participates in
verification only where a retained claim inherits it.

A protection callback MUST preserve the typed description carrier. The protected value is admitted and projected again before reporting or retention.

Complete coverage MUST match the requested scope, field/collection kind and coverage profile.
It MUST respect exclusions, and cover all requested facts with a compatible
window and basis. A required exhaustive description without this coverage fails;
an optional one emits no successful description. Partial descriptions remain
available for selected demand. A narrow report MUST NOT retain a complete claim
for a broader scope.
