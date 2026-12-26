# Observability and evidence plane formal design

This cross-domain formal design artifact supports ADR-066 and issue #127 for:

- `SEM-224` - Observability Plane Separation Semantics
- `SEM-225` - Realization Augmentation And Environment-Visibility Semantics
- `DSL-123` - Scenario-Native Observability And Telemetry Systems
- `DSL-124` - Authored Data And Evidence Requirements
- `RUN-316` / `API-419` / `ASR-525` / `EXP-731` / `EXP-732` -
  Operational apparatus observability and run-level augmentation/evidence
  conformance

It is design coverage. It defines the invariant set and source-to-contract-to-test matrix.
The spawned implementation issues must realize them in SDL models, semantic helpers, contract fields, fixtures, validators, and tests.

<!-- vale RAES.HeadingCase = NO -->
## FM classification

Classification: FM2, Semantic Graph / Constraint.

<!-- vale RAES.HeadingCase = YES -->

Rationale:

- The design defines cross-artifact relationships between SDL authoring,
  participant-runtime visibility, experiment-core capture/evidence contracts,
  processor/backend apparatus telemetry, and derived analysis outputs.
- The key obligations are type separation, reference ownership, visibility
  projection, provenance links, loss/redaction disclosure, and comparability
  claims across artifacts.
- This artifact does not define a live state machine or runtime protocol.

## Plane definitions

### Scenario-native observability

In-world observability systems authored as part of the scenario. They are
targetable only when represented by an SDL section, runtime family, or typed
relationship endpoint. Examples include network sensors, detection engines, security monitoring managers, and forwarding agents.
Other examples are telemetry collectors, tracing services, dashboards, or metrics stores when the scenario makes them part of
the environment.

### Authored evidence requirement

An authoring obligation that names the data, evidence, output, source, scope,
window, channel, or boundary that must be captured. It may compile to or bind
with `experiment-capture-spec-v1`, but it is not captured evidence and is not a
participant objective.

### Processor/Backend operational observability

Apparatus data used to operate, audit, or diagnose processors and backends:
logs, traces, diagnostics, audit records, health checks, setup evidence,
measurement-channel facts, and capability declarations. These facts are not
scenario meaning unless explicitly projected into an SDL or runtime contract.

### Captured evidence

Concrete evidence artifacts or `experiment-evidence-record-v1` records. They cite the capture specification or authored requirement they satisfy.
They carry source, capture time/window, raw content reference or bounded summary,
sensitivity, redaction state, provenance, and integrity metadata.

### Derived analysis

Interpreted outputs over evidence: derived measures, result summaries, outcome
interpretations, studies, reports, exports, and claims. They must cite source
evidence and must not stand in for raw evidence.

## Augmentation classification

An augmentation is processor/backend-added apparatus behavior or
instrumentation used to satisfy evidence, evaluation, operational, or
comparability needs. The classification set is additive:

| Classification | Meaning | Required carrier |
| --- | --- | --- |
| `apparatus_only` | Visible only to processor/backend/operator/control apparatus. | Diagnostic, manifest, apparatus context, audit, setup evidence, or other apparatus carrier. |
| `environment_visible` | Changes or adds realized environment behavior. | Runtime/evidence/provenance carrier plus realized-form or equivalent disclosure. |
| `participant_visible` | Can affect participant-visible information. | Participant visibility projection, observation envelope, marking, and redaction carrier. |
| `comparability_relevant` | Can affect run/backend/participant/condition comparison. | Run provenance, validity note, realized-form disclosure, or derived-analysis support record. |

## Invariants

| ID | Invariant | Enforcement target |
| --- | --- | --- |
| OE-01 | Every claim-bearing observability/evidence artifact has exactly one primary plane, even when it references artifacts in other planes. | Plane classifier over SDL, runtime, experiment, and apparatus carriers. |
| OE-02 | Scenario-native observability is targetable only through SDL authoring surfaces, runtime-family refs, or typed relationship endpoints. | SDL semantic validation and reference-resolution catalog. |
| OE-03 | Authored evidence requirements name source, scope, window or trigger, channel or boundary, sensitivity, integrity, and loss/redaction expectations before they can claim capture intent. | SDL evidence-requirement model and validator. |
| OE-04 | A capture requirement is not proof of capture. Satisfaction requires a captured evidence record or artifact with an explicit satisfaction link. | Experiment-core reference validation and traceability checks. |
| OE-05 | Captured evidence must not contain metric values, scores, evaluation decisions, or derived conclusions as raw evidence meaning. | Contract model validators and invalid fixtures. |
| OE-06 | Derived analysis must cite source evidence and must not reveal hidden adjudication assets without governed marking, redaction, and authorization. | Derived-measure/run/study validators and redaction checks. |
| OE-07 | Backend diagnostics, logs, traces, and audit records are apparatus operational observability until a governed projection maps them into another plane. | Runtime diagnostics and control-plane API gates. |
| OE-08 | Participant-visible observation claims must pass the ADR-022/ADR-054 visibility projection, marking, redaction, and information-guarantee rules. | Participant observation envelope and behavior-history validators. |
| OE-09 | Augmentation that is environment-visible, participant-visible, or comparability-relevant must have a first-class disclosure carrier. | Augmentation disclosure validator and provenance links. |
| OE-10 | Loss, redaction, latency, observer effects, weaker capability guarantees, and unsupported capture concerns are explicit when a claim depends on them. | SDL, experiment-core, and participant-runtime validators. |
| OE-11 | The same string value, such as `log`, `telemetry`, `observation`, or `evidence`, does not decide plane ownership by itself. | Concept/vocabulary binding plus carrier-type classifier. |
| OE-12 | No observability/evidence plane may use `binding.RuntimeSnapshotV1.metadata`, evaluator detail fields, audit blobs, raw backend DTOs, or free-form tags as its only portable carrier. | Policy, semantic validation, and review gates. |

## Source-to-contract-to-test matrix

| Requirement | Clause | Current design artifact | Future contract/helper | Lifecycle enforcement point | Positive fixture | Negative fixture | Owner |
| --- | --- | --- | --- | --- | --- | --- | --- |
| SEM-224 | Distinguish scenario-native observability systems. | ADR-066; this spec; SDL catalog. | Plane classifier plus SDL runtime-family target helper. | SDL semantic validation and compiler address emission. | In-world detection engine referenced by participant action and capture requirement source. | Backend-only log treated as a participant-visible observation. | #334 |
| SEM-224 | Distinguish authored evidence requirements. | ADR-066; this spec; SDL catalog. | Authored evidence-requirement model and capture-spec binding helper. | SDL validation, instantiation revalidation, experiment capture binding. | Requirement names source, scope, window, channel, sensitivity, integrity, and loss disclosure. | Raw capture record treated as authored requirement satisfaction with no requirement ref. | #334, #337 |
| SEM-224 | Distinguish processor/backend operational observability. | ADR-066; this spec. | Apparatus observability classifier over diagnostics, manifests, audit, setup evidence, and measurement channels. | Processor/backend manifest and control-plane diagnostic gates. | Backend health trace cited as setup evidence with sensitivity metadata. | Backend trace projected into scenario meaning by free-form metadata. | #334 |
| SEM-224 | Distinguish captured evidence. | ADR-066; this spec; ADR-064. | Evidence satisfaction validator over capture spec, evidence record, artifact refs, and provenance. | Experiment-core contract validation and run traceability. | Evidence record cites capture spec, requirement, source, window, raw content, redaction state, and checksum. | Evidence record carries a derived score as raw evidence meaning. | #334 |
| SEM-224 | Distinguish derived analysis outputs. | ADR-066; this spec; ADR-065. | Derived-analysis source-evidence validator. | Derived-measure, run, study, and report validation. | Derived measure cites source evidence and method. | Hidden adjudication asset leaks through analysis output without marking/redaction. | #334 |
| SEM-225 | Define augmentation used to satisfy evidence, evaluation, or operational requirements. | ADR-066; this spec. | Augmentation disclosure model with concern, carrier, classification, evidence refs, and markings. | Compiler/runtime provenance and experiment run validation. | Apparatus-only packet capture sidecar disclosed as measurement-channel augmentation. | Instrumentation modifies environment but appears only in backend logs. | #335 |
| SEM-225 | Include environment-visible augmentation. | ADR-066; this spec. | Environment-visible augmentation validator. | Runtime/provenance validation. | Added sensor service has realized-form disclosure and scenario/runtime refs. | Environment behavior changes without disclosure. | #335 |
| SEM-225 | Include participant-visible augmentation. | ADR-066; this spec; ADR-054. | Participant-visible augmentation validator. | Participant observation envelope and visibility projection. | Participant sees monitoring dashboard through explicit projection. | Hidden adjudication asset reaches visible observation history. | #335 |
| SEM-225 | Include comparability-relevant augmentation. | ADR-066; this spec; ADR-065. | Comparability disclosure support record. | Run/study validity and derived-analysis validation. | Augmentation names comparison impact and supporting evidence refs. | Observer effect omitted from a benchmark comparison claim. | #335 |
| DSL-123 | Support scenario-native observability, telemetry, logging, tracing, and monitoring as first-class scenario elements. | ADR-066; SDL catalog. | Runtime-family or section model for product-neutral in-world service identity. | SDL parser, schema, semantic validator, and reference resolver. | Telemetry collector has stable id and typed refs. | Generic top-level `observability` bag accepts unrelated vendor payloads. | #336 |
| DSL-123 | Allow those elements to be depended on, interacted with, or targeted. | ADR-066; SDL catalog. | Typed relationship/reference edges and target helper. | SDL references, typed relationship subtypes, and compiler addresses. | Objective/action targets an in-world observability service. | Bare ambiguous ref resolves by first match. | #336 |
| DSL-124 | Support authored requirements for data/evidence/output capture. | ADR-066; SDL catalog. | Evidence-requirement model and capture-spec binding. | SDL parser, schema, semantic validator, instantiation, compiler. | Requirement names source, scope, window, channel, role, sensitivity, and loss disclosure. | Capture requirement has no source or window. | #337 |
| DSL-124 | Requirements come from declared sources, scopes, windows, or comparable boundaries. | ADR-066; SDL catalog. | Qualified source/scope/window resolver. | SDL semantic validation and experiment binding. | Requirement references runtime sensor and run window. | Requirement references an unknown hidden backend object. | #337 |
| DSL-124 | Requirements are independent of participant objectives. | ADR-066; SDL catalog. | Cross-plane validation between objectives and evidence requirements. | SDL semantic validation and compiler. | Evidence requirement exists without an objective. | Objective success criterion is treated as capture requirement by implication. | #337 |
| DSL-124 | Requirements are distinct from scenario-native observability systems. | ADR-066; SDL catalog. | Plane classifier and source binding helper. | SDL semantic validation. | Requirement cites an observability system as source but remains a separate obligation. | Observability system declaration is treated as proof of capture. | #337 |
| RUN-316 / API-419 / ASR-525 / EXP-731 / EXP-732 | Backend observation capability declarations and run records must make operational augmentation support and realized evidence provenance portable. | ADR-066; this spec; experiment-core run contracts. | Backend manifest authority plus experiment-run conformance diagnostics. | Backend profile fixture conformance and run archive validation. | Run augmentation names portable carrier refs, affected refs, and traced evidence refs. | Run augmentation is traced but omits affected refs. | #128 |

## Negative probe set

The minimum adversarial fixture set for implementation is:

- backend logs treated as participant observations;
- raw capture treated as evidence-requirement satisfaction;
- hidden adjudication assets leaking through analysis;
- augmentation changing environment-visible behavior without disclosure;
- participant-visible augmentation without a visibility projection;
- comparability-relevant observer effects omitted from evidence claims;
- loss, redaction, or latency omitted from evidence claims;
- a generic observability bag accepting vendor payloads without typed refs;
- ambiguous evidence source refs accepted by first match; and
- derived measures accepted with no source evidence.

## Non-goals

- This design does not add SDL syntax, schemas, fixtures, runtime services,
  APIs, storage, capture scheduling, telemetry collection, packet parsing,
  analysis engines, or backend adapters.
- This design does not replace ADR-022, ADR-054, ADR-064, ADR-065, SEM-218, or
  existing control-plane security and diagnostics.
- The design criteria above do not by themselves transition SEM-224, SEM-225,
  DSL-123, or DSL-124 to implementation coverage. The implementation coverage
  sections below record realized subsets as spawned issues land.

<!-- vale RAES.HeadingCase = NO -->
## Implementation coverage (#334 / SEM-224)

SEM-224 is realized as a carrier-oriented plane classifier plus portable plane
traceability over the existing carriers. The classifier
`implementations/go/contract/admission/observability_planes.go` is the single source of plane ownership.
It assigns exactly one primary plane by contract role or runtime
family identity and never by a free string (OE-01, OE-11). The three
claim-bearing experiment-core carriers publish their plane as an `x-raes-plane`
annotation sourced from that classifier. The plane *separation* each carrier
enforces was already realized by the EXP-707/708/709 contracts and SEM-216.
This issue adds the unifying classifier, the portable annotation, and the SEM-224
probe set.

<!-- vale RAES.HeadingCase = YES -->

| Invariant / matrix row | Go artifact | Go test |
| --- | --- | --- |
| OE-01 single primary plane | `ContractPlane`, `SinglePrimaryPlane` | `TestEachCarrierHasOnePrimaryPlane`, `TestSinglePrimaryPlaneRefusesZeroOrMultiple` |
| OE-11 carrier, not string, decides plane | `ContractPlane` refuses an unknown carrier | `TestTextNeverDecidesAPlane`, `TestEachCarrierHasOnePrimaryPlane` |
| Distinguish scenario-native observability | `RuntimeFamilyPlane`; SEM-216 B5 boundary | `TestEachCarrierHasOnePrimaryPlane`; `TestFullValidationGoldenCorpus` (fixture `sem216-backend-observability-as-observation.json`) |
| OE-04 capture requirement is not proof of capture | required `capture_requirement_ref` of `experiment-evidence-record-v1` | `TestFullValidationGoldenCorpus` (fixture `sem224-capture-record-without-requirement-ref.json`) |
| Distinguish processor/backend operational | `ContractPlane` (manifests, apparatus context) | `TestEachCarrierHasOnePrimaryPlane` |
| OE-05 captured evidence is not derived analysis | `experiment-evidence-record-v1` shape; SEM-216 B3 | `TestFullValidationGoldenCorpus` (fixture `sem216-analysis-output-as-evidence.json`) |
| OE-06 derived analysis must cite source evidence | `source_evidence_refs` of `experiment-derived-measure-v1` | `TestFullValidationGoldenCorpus` (fixture `missing-source-evidence.json`) |
| Plane traceability published portably | `x-raes-plane` on the three experiment-core schemas | `TestPublishedPlanesAgreeWithTheClassifier` |

<!-- vale RAES.HeadingCase = NO -->
## Implementation coverage (#335 / SEM-225)

SEM-225 is realized as run-level augmentation disclosure on
`experiment-run-v1`. Each `augmentation_disclosures` entry records the
augmentation purpose, the realization layer, the additive classifications and
the processor or backend authority. It also records the first-class carrier
refs, the disclosure policy and the markings. The last items are the
observer/comparability effects and the evidence-record refs. The run validator
keeps augmentation evidence refs tied to `traceability.evidence_record_refs` so
augmentation claims do not float free of captured evidence.

<!-- vale RAES.HeadingCase = YES -->

The model keeps the three SEM-225 axes separate:

- `environment_visible` requires an explicit environment effect and a portable
  carrier ref rather than a backend-log-only reference;
- `participant_visible` requires participant visibility text plus markings; and
- `comparability_relevant` requires both comparability impact and observer
  effect disclosure.

| Invariant / matrix row | Go artifact | Go test |
| --- | --- | --- |
| OE-09 first-class augmentation disclosure | `augmentation_disclosures` of `experiment-run-v1` | `TestFullValidationGoldenCorpus` (fixture `augmentation-classifications.json`) |
| Environment-visible augmentation is not backend-log-only | `augmentationClaims` in `run_joins.go` | `TestFullValidationGoldenCorpus` (fixture `augmentation-environment-without-effect.json`), `TestRunJoinRules` |
| Participant-visible augmentation carries visibility/marking context | `augmentationClaims` | `TestFullValidationGoldenCorpus` (fixture `augmentation-participant-without-markings.json`) |
| Comparability-relevant augmentation names observer effect | `augmentationClaims` | `TestFullValidationGoldenCorpus` (fixture `augmentation-comparability-without-observer-effect.json`) |
| Processor/backend authority boundary | `augmentation` in `run_joins.go` limits `augmented_by_ref` | `TestRunJoinRules` |
| Evidence provenance remains traced | run-level augmentation evidence refs checked against traceability | `TestRunJoinRules` |

<!-- vale RAES.HeadingCase = NO -->
## Implementation coverage (#336 / DSL-123)

DSL-123 uses existing runtime families and targetable reference edges for SDL scenario-native observability.
It adds no generic top-level `observability`, `telemetry`, `logs`, or `traces` bag.
The implementation keeps SEM-224's carrier-oriented plane classifier and exposes a scenario-native observability reference collector.
Its tests establish that qualified runtime-family refs can serve as relationship endpoints, objective targets, and participant action interaction targets.

<!-- vale RAES.HeadingCase = YES -->

| Invariant / matrix row | Go artifact | Go test |
| --- | --- | --- |
| Scenario-native observability systems are first-class SDL elements | `RuntimeFamilyPlane` | `TestEachCarrierHasOnePrimaryPlane` |
| Observability target refs are explicit runtime-family refs | `ScenarioObservabilityRefs` | `TestScenarioObservabilityRefsMatchIndependentPython` |
| In-world observability systems can be depended on or targeted | SDL reference resolution for relationship endpoints, objective subjects, and action targets | `TestObservabilityTargetsNeedTheQualifiedRuntimeName` |
| Participant actions can interact with in-world observability systems | interaction `target` and `shared_state_refs` resolution | `TestObservabilityTargetsNeedTheQualifiedRuntimeName` |
| Bare runtime ids do not resolve by first match | reference resolution requires the qualified runtime-family path | `TestObservabilityTargetsNeedTheQualifiedRuntimeName` |

<!-- vale RAES.HeadingCase = NO -->
## Implementation coverage (#337 / DSL-124)

DSL-124 is realized as the SDL `evidence_requirements` section. It records
authored capture intent and remains separate from participant objectives,
scenario-native observability systems, raw evidence records, and derived
analysis. Concrete source, scope, channel, trigger, and boundary refs reuse the existing fail-closed targetable reference resolver.
Class-level requirements use
closed source/channel/redaction/integrity/retention/loss-disclosure
vocabularies instead of free-form observability bags.

<!-- vale RAES.HeadingCase = YES -->

| Invariant / matrix row | Go artifact | Go test |
| --- | --- | --- |
| Authored evidence requirements are first-class SDL authoring surfaces | `evidence_requirements` section of `sdl-authoring-input-v1` | `TestAuthoredEvidenceRequirementsStaySeparateFromObjectives` |
| Requirement records source/scope/window or comparable boundary plus channel and handling expectations | `evidenceRequirementModel` | `TestAuthoredEvidenceRequirementsStaySeparateFromObjectives`, `TestWholeFileAuthoredEvidenceRules` |
| Scenario-native observability can be a source without satisfying capture | `ScenarioObservabilityRefs` plus `source_refs` | `TestAuthoredEvidenceRequirementsStaySeparateFromObjectives` |
| Source refs fail closed and bare runtime ids do not first-match | SDL reference resolution for observation subjects | `TestAuthoredEvidenceRequirementsStaySeparateFromObjectives` |
| Evidence requirements are independent of participant objectives | `evidence_requirements` is not a targetable reference domain | `TestAuthoredEvidenceRequirementsStaySeparateFromObjectives` |
| SDL section plane ownership is carrier-based | `SDLSectionPlane` | `TestEachCarrierHasOnePrimaryPlane` |

<!-- vale RAES.HeadingCase = NO -->
## Implementation coverage (#128 / RUN-316, API-419, ASR-525, EXP-731, EXP-732)

Issue #128 connects the already-realized observability/evidence carriers to the
backend conformance runner. `experiment-run-v1` is now part of the governed backend observation evidence surface.
Thus backend profiles can require it and
manifest observation capability checks can detect a missing archival run
carrier.

<!-- vale RAES.HeadingCase = YES -->

The conformance runner registers `experiment-run-v1` and applies
`observabilityDiagnostics` after schema validation. The
diagnostics keep the declaration/reporting split explicit: manifests declare
support for the run/evidence carriers, while concrete runs disclose actual
augmentation and realized-form behavior.

| Invariant / matrix row | Go artifact | Go test |
| --- | --- | --- |
| RUN-316 operational apparatus observability has a portable run carrier | `observability-evidence` backend profile | `TestFixtureReportBindsProfileContractsAndProvenance`, `TestObservationCapabilityUsesPublishedScopeAndNonNoneEvidence` |
| API-419 augmentation reports name affected carriers | `augmentationDisclosure.diagnostics` in `conformance/observability.go` | `TestPortableBoundaryRefinementsRetainTheirOwnSourceAndEvidence`; fixture `augmentation-without-affected-refs.json` |
| ASR-525 conformance validates experiment-run semantics | `semanticDiagnostics` in `conformance` | `TestSemanticPhaseMatchesRecordedVectors` |
| EXP-731 partial realized-form regression guard | `observabilityDiagnostics` requires `authored_ref` for capture-window and measurement-channel disclosures but does not establish prospective refinement lineage | `TestPortableBoundaryRefinementsRetainTheirOwnSourceAndEvidence` |
| EXP-732 augmentation and refinements remain evidence-traced | `observabilityDiagnostics` evidence checks | `TestPortableBoundaryRefinementsRetainTheirOwnSourceAndEvidence` |

<!-- vale RAES.HeadingCase = NO -->
## conformance corpus (#340 / ASR-525)

The opt-in `contracts/profiles/backend/observability-evidence.json` selects
the existing manifest, capture-specification, evidence-record, derived-measure,
and run carriers through the fixture suite of `implementations/go/conformance`. Plane ownership comes from the
SEM-224 classifiers, not fixture labels or the word `telemetry`. The fixture
corpus test `TestFullValidationGoldenCorpus` and the conformance tests bind
these carriers to the following executable cases:

<!-- vale RAES.HeadingCase = YES -->

| Obligation | Positive control | Negative control |
| --- | --- | --- |
| Native observability and authored demand remain distinct | SDL `observability-native-no-demand.yaml` compiles with no demand; `observability-selected-demand.yaml` selects only listener events with retention/export disabled | Evidence-record fixture `sem224-capture-record-without-requirement-ref` rejects unsupported satisfaction linkage |
| Evidence and analysis remain distinct | Reference capture, evidence, and derived-measure fixtures pass their owning models | `sem216-analysis-output-as-evidence` and `missing-source-evidence` are rejected |
| Augmentation obligations are conditional and additive | `augmentation-classifications` includes operational apparatus-only disclosure without augmentation evidence, each visible/relevant classification, and all classifications together | Environment effect, participant markings, and comparability observer effect are individually removed in invalid fixtures |
| Claims preserve portable provenance | Valid disclosures name affected and portable carriers and trace their evidence to the run | Invalid fixtures omit affected refs, portable carriers, or purpose-required evidence; mutation tests reject changed evidence identity/version |
| Fixture reports enforce their stated boundary | Canonical profile passes with fixture-only execution basis and no native-conformance claim | Corrupting a valid disclosure's affected refs makes the report fail at that field |

Issue #1198's separation is preserved: scenario precision, native observability,
and delegated backend choices do not imply experimental collection, retention,
or export. The SDL pair exercises independent demand at its owning compiler
boundary. The legacy evidence-bearing run archive keeps its selected contract
requirements; its reference evidence is not a default for all executions.
This corpus checks declared artifacts, not undisclosed live instrumentation or
actual capture, task satisfaction, or participant visibility projection.

<!-- vale RAES.HeadingCase = NO -->
## Implementation coverage (#341 / evidence requirement refinement)

The evidence-requirement relation supplies the missing prospective
lineage for EXP-731. The existing task, run-plan, archival run, and study
carriers reuse the same closed relation shape. Each relation identifies an exact
scope authority, immutable scenario snapshot, canonical authored declaration,
and materialized capture-specification requirement. `refine` relations name only
dimensions with a governed monotone comparator; unknown or non-monotone changes
fail closed. `extend` relations keep the added obligation separately identified.

<!-- vale RAES.HeadingCase = YES -->

`CheckEvidenceRequirementRelations` resolves the exact caller-supplied
artifacts without rewriting either input. The processor's
`CompileCaptureDemands` then concatenates the incumbent
SDL and capture-spec demand projections so admission evaluates every base and
scoped obligation independently.

Empty relation collections retain open scope.
They do not require an author to declare backend recipes, captured specimens, or retention/export policy.
They do not require other unmentioned implementation detail either.
The authoritative trial compiler supplies both task and run-plan relations to
that function against the immutable expanded scenario. Trial realization
revalidates the same relation set from the digest-bound authoring inputs before
processor planning.

Authoritative archival run and study validators also resolve every carried relation against exact caller-supplied scenario and
capture-specification artifacts. Version-2 task, run, and study owner
projections include the relation set.
Revision 1 retains its historical meaning and is not accepted for current relation-bearing carrier schemas.

| Invariant / matrix row | Go artifact | Go test |
| --- | --- | --- |
| EXP-731 relations cover task, run-plan/run, and study scopes | relation shape plus carrier ownership validation | `TestEvidenceRelationOwners` |
| Authored scenario meaning remains immutable and exactly identified | `CheckEvidenceRequirementRelations` scenario and declaration resolution | `TestEvidenceRelationResolvesExactOwnerArtifacts` |
| Refinements preserve named base dimensions and strengthen at least one | dimension-keyed fail-closed comparators | `TestEvidenceRefinementPreservesEverySelectedDimension` |
| Artifact-role alternatives cannot broaden accepted evidence | alternative-set comparator aligned with evidence satisfaction | `TestEvidenceRefinementPreservesEverySelectedDimension` |
| Extensions preserve open scope while composing obligations conjunctively | `CompileCaptureDemands` | `TestScopedCaptureRelationsMatchIndependentConjunctionReference` |
| Relation changes are visible to governed task, run, and study comparison | relation-aware version-2 owner projections | `TestEvidenceRelationChangesReachBothCurrentProjections` |
| Trial compilation and realization enforce authoritative relations | relation-aware compiler and processor-planning paths | `TestCompilerPreservesIndependentCaptureDiagnostics`, `TestCaptureCompileRetainsExplicitAuthoredRelationAuthority` |
| Archival run and study validation resolves relation lineage and monotonicity | `ValidateExperimentRun`, `ValidateTrialStudy` | `TestArchivalEvidenceRefinementRequiresItsExactScenarioAndCapture`, `TestTrialStudyMatchesIndependentEvidenceAndMembershipVerdicts` |

<!-- vale RAES.HeadingCase = NO -->
## Implementation coverage (#1212 / scoped observation demand)

Issue #1212 adds `observation-demand-v1` as the shared demand carrier without
adding another evidence plane. SDL evidence requirements, experiment task and capture policy, and run planning carry the same closed contract or its effective form.
Normalized runtime models and all three execution plans also carry it.

<!-- vale RAES.HeadingCase = YES -->

The normalizer resolves purpose, mode, selector, lifecycle stages,
prohibitions, redaction, integrity, basis, and authority origins independently,
preserving selector-local requiredness and lifecycle policies across authorities.
Absent demand selects no experimental collection. Required/prohibited and
unsupported-required work is rejected before a producer runs. Backend-known
selection can be reported with `backend-selected` basis; it is not promoted to
an observed or independently verified claim.

Realization concern descriptors no longer derive observation strength from
authored precision. Mandatory internal readiness and execution inputs remain
separately owned, while reference, stub, and libvirt native compute-substrate
readback occurs only under explicit effective collection demand. Native
readback is operational validation input and is not retained as study data.
Failed post-mutation readback leaves contract-valid resource inventory and
changed addresses available for recovery and cleanup, without new successful
observation claims. This applies to missing or malformed data and exceptions,
not diagnostic returns alone.

Authored component selectors compile to canonical runtime addresses, and
more-specific policies partition broader selectors through explicit normalized
descendant exclusions. Runtime adapters publish stable selector-family patterns
and bind compiled selectors during admission. Although all phase plans carry
the demand for standalone submission, composite execution names one
last-actionable phase owner and executes the shared demand once. Inherited
selectors are clipped to each child partition. All executable API phase plans
require exact planner authorization even when a caller removes the demand.

Protected retention commits atomically with terminal operation state. This does
not roll back backend resources: mandatory demand accompanying mutation is
rejected before backend apply because no compensating owner exists. Export is
rejected because no governed delivery owner exists. Issue #1112 supplies
required-capture admission and content-backed evidence validation; it does not
turn an export outbox or archival carrier into live capture/export integration.
Issue #1209 retains that downstream execution work.

Selected realization descriptions project to canonical experiment realized-form
disclosures. Built-in backends can report bound compute-substrate selections
without a native probe. Nonretained descriptions are immediate manager results
only; durable operation lookup and recovery expose bodies only under explicit
retention. Native validation observations use a transient apply-result field,
never the persisted snapshot. The runtime repository owns the producer,
driver, backend-mutation, API, operation-record, and recovery behavior.

<!-- vale RAES.HeadingCase = NO -->
## Implementation coverage (#1112 / required-capture admission)

Issue #1112 makes OE-03, OE-04, and OE-10 operational. Explicit SDL and
experiment capture requirements compile to one normalized demand form. A pure
conjunctive matcher admits a demand only against one coherent backend offer;
legacy discovery lists cannot be cross-producted into support. Ordinary
planning, admitted-trial compilation, trial realization, runtime apply, and all
control-plane plan domains fail before effects when required capture is not
admitted. Trial compilation performs this check after selecting each concrete
scenario, so variable-backed capture terms are matched by their realized value.

<!-- vale RAES.HeadingCase = YES -->

Post-run validation follows the exact chain from task evidence reference to
capture requirement, evidence record, emitted artifact, supplied bytes, and
required JSON fields. Reference-only satisfaction assertions remain descriptive
metadata and cannot prove capture.

| Invariant / matrix row | Go artifact | Go test |
| --- | --- | --- |
| Coherent, versioned capture offer with exact authored scope targets | capture offers in `internal/contract/capture` | `TestCaptureAdmissionCannotCombineOffers` |
| Every explicit demand is checked conjunctively | `CaptureDemand`, `captureDiagnostics` | `TestCaptureAdmissionCannotCombineOffers`, `TestCaptureDiagnosticsRefuseUnsupportedChecksBeforeOffers` |
| Trial inputs pin exact capture-spec bytes | `capture_spec_refs` of `admitted-trial-plan-v1` | `TestCapturePinsAndBindingSetsCannotSubstituteDifferentPayloads` |
| All runtime plan domains retain the authorization boundary | `OpenRAE/runtime/implementations/go/runtime/control` | The runtime repository owns this test. |
| Emitted content, not an adapter assertion, proves satisfaction | `ValidateExperimentRun` | `TestExperimentEvidenceMatchesIndependentContentVerdicts`, `TestWholeFileCaptureProvesExactRetainedBytes` |
| Output-contract schema and owning semantic model, capture-window time, and exact redaction policy are bound to emitted evidence | `ValidateExperimentRun` | `TestEvidencePayloadRefusesUnknownContractsAndWrongRepresentations`, `TestEvidenceWindowsRequireKnownTimesWithinTheRun`, `TestEvidenceRecordPinsEveryExecutionAndCaptureAuthority` |
| Authoritative run/study/conformance validation requires content-backed evidence inputs | `ValidateExperimentRun`, `ValidateTrialStudy` | `TestExperimentEvidenceMatchesIndependentContentVerdicts`, `TestTrialStudyMatchesIndependentEvidenceAndMembershipVerdicts` |
| Evidence-based study conditions consume only content-proven bindings | `ValidateTrialStudy` | `TestTrialStudyMatchesIndependentEvidenceAndMembershipVerdicts` |
| Trial capture demand is evaluated after concrete family selection | `CompileCaptureDemands` in the trial compiler | `TestCompilerPreservesIndependentCaptureDiagnostics` |
