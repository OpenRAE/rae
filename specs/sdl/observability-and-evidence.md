<!-- vale RAES.HeadingCase = NO -->
# Catalog 5 - observability and evidence planes

This catalog states SDL authoring rules for ADR-066. The implemented
`evidence_requirements` top-level section carries authored capture intent;
scenario-native observability remains expressed through the relevant node
runtime families. A future field still has to update `sections.md`,
`references.md`, the published SDL schemas, the reference implementation,
fixtures, and tests.

<!-- vale RAES.HeadingCase = YES -->

[`augmentation_scope`](augmentation-scope.md) separately controls permission
for in-world additions needed by capture or other apparatus. **Omission means
open.** Authors must explicitly forbid additions: a closed default would impose
a large, unexpected burden by requiring them to anticipate every backend's
implementation details. Closed scope cannot be bypassed by silently installing
instrumentation or omitting required evidence while claiming success.

## Plane rule

An SDL authoring construct that makes an observability or evidence claim MUST
have a primary plane:

- scenario-native observability;
- authored evidence requirement;
- processor/backend operational observability;
- captured evidence; or
- derived analysis.

The carrier decides the plane. A string such as `log`, `trace`, `telemetry`,
`observation`, or `evidence` does not decide meaning on its own.

## Scenario-native observability

A scenario-native observability system is an in-world resource. It may be a runtime service, sensor, detection engine, monitoring manager, telemetry collector, tracing backend, metrics store, dashboard, or forwarding agent.
It may also be a comparable scenario element.
In each case, the scenario makes that system part of the environment.

Scenario-native observability systems:

- MUST have stable SDL identity when they are targetable;
- MUST use the runtime-family model under `nodes.<node>.runtime.*` when the
  system is node-scoped logical service state;
- MAY use existing runtime families such as `network_sensors`,
  `network_detection_engines`, `security_monitoring_managers`,
  `forwarding_agents`, `service_listeners`, `platform_applications`, or
  `datastore_services` when those families carry the intended meaning;
- MUST NOT be represented as a generic top-level observability bag; and
- MUST NOT satisfy an authored evidence requirement merely by existing.

A new runtime family requires a distinct product-neutral logical service identity, collection name, primary id, and child-ref tree. It also requires an owning ADR, schema, validation, and tests.

## Authored evidence requirements

An authored evidence requirement says what data, evidence, or output must be
captured. It is an authoring obligation, not proof of capture.

SDL carries authored evidence requirements in the map-keyed
`evidence_requirements` section. Each entry is a portable capture-intent
declaration. It may cite a scenario-native observability runtime-family ref as one source. That source remains an in-world system and does not satisfy the requirement merely by existing.

An authored evidence requirement MUST declare:

- the source refs or source class;
- the scope refs or scope;
- the capture window, trigger ref, boundary ref, or comparable boundary kind;
- the channel, channel refs, modality, or boundary kind;
- expected artifact role or media kind when applicable;
- sensitivity and redaction expectation;
- integrity or chain-of-custody expectation when applicable; and
- loss-disclosure expectation.

Requirements intended for executable admission also declare an exact
`output_contract`. Structured contracts require one or more RFC 6901 `field_selectors`.
The [whole-file contract](required-file-capture.md) requires an empty selector list.
These terms distinguish required structured content from required retained bytes.

Authored evidence requirements:

- MAY reference a scenario-native observability system as a source;
- MAY map to `experiment-capture-spec-v1` concepts when executable capture
  contracts are generated;
- MUST remain independent of participant `objectives`;
- MUST NOT be objective targets or implied by objective success criteria;
- MUST remain distinct from `experiment-evidence-record-v1` raw evidence; and
- MUST remain distinct from `experiment-derived-measure-v1` interpreted
  outputs.

### Scoped observation demand

An evidence requirement may carry one `observation_demand` rule from the
versioned `observation-demand-v1` normal form. The rule independently states:

- purpose: experimental, realization description, or operational;
- mode: inherit, none, operational-only, selected, or exhaustive within a
  named finite coverage profile;
- a semantic-scope selector over fields, streams, or artifacts; and
- collection, retention, export, prohibition, redaction, integrity, and
  requested reporting basis.

An absent demand never means capture everything. At the root it means no
experimental data is requested, while separately owned operational checks may
still execute without becoming study evidence. Selected demand reaches only
its resolved selectors. Exhaustive demand is finite within its named coverage
profile. Experimental retention and export are disabled unless explicitly
required.

The nearest authored declaration resolves each axis independently. Normalization
preserves a separate homogeneous obligation for each selector and authority;
requiredness or retention for one stream MUST NOT apply to an unrelated stream.
Selectorless policies govern their scope. Explicit prohibitions accumulate,
required rules from independent authorities compose, and conflicting uses of
overlapping selected data fail before collection. An omitted lifecycle axis is
not an explicit prohibition or disabling constraint on another authority.
Realization
precision, closure, image identity, filesystem detail, or backend capability
MUST NOT imply observation, retention, or export.

Authored component references are validated against SDL declarations and then
compiled to their unique canonical runtime addresses. Runtime demand matching
uses those addresses. When a more-specific descendant policy applies, it
partitions the broader selector; a positive ancestor rule MUST NOT bypass a
descendant prohibition or no-data rule.

The normalized broad selector MUST carry the excluded descendant scopes. Collection remains permitted over its unexcluded sibling remainder. Inherited selectors are clipped to each child partition, including mandatory selectors. Fully inherited selector regions
have one effective scope owner; a broader
rule scope MUST NOT cause duplicate collection of the same inherited selector.
Collection-member identities and authored exclusions MUST resolve uniquely
through the shared semantic address
resolver.

Backend runtime support MUST be registered as a stable selector-family pattern. It MUST resolve each scenario-specific selector to one unambiguous most-specific capability before any side effect.

All phase plans carry the normalized demand so each is meaningful when
submitted independently. Composite execution MUST designate exactly one phase
as the observation owner: the last actionable backend phase, or provisioning
when no later phase is actionable. Only that phase executes the shared demand
during composite apply.

Protected values explicitly selected for retention MUST be committed atomically
with terminal operation state. This store transaction is not a transaction over backend resources. The current runtime has no compensating execution owner. It MUST reject mandatory observation demand combined with actionable backend operations before mutation. Required read-only demand and supported optional
demand can execute through registered adapters. Export demand MUST be rejected
until a governed delivery owner exists; staging an outbox is not delivery.

Realization-description values selected for reporting are projected to the
canonical experiment realized-form disclosure contract. Backend-selected
compute-substrate descriptions use already-bound apparatus metadata without
probing. A nonretained description is available only in the immediate manager
result, not control-plane lookup, recovery, or a lifetime cache.

Only explicit
retention permits storing its protected body. Native backend readback used for
operational validation travels as transient apply-result data, not persisted
snapshot observations. Demand selects optional native probes before the driver
observe call; required ownership, readiness, and security checks remain active.

If native readback fails after successful resource mutation, the operation MUST
fail while preserving the changed, contract-valid inventory for recovery and
cleanup. Missing data, malformed results, and readback exceptions MUST NOT
restore an obsolete snapshot or create new successful observation claims.

The task, run-plan, and capture-specification carriers declare policy; they do
not implement live capture or export. Those execution integrations remain with
#1112 and #1209. Unsupported mandatory selectors fail admission, and the current
runtime rejects requested export regardless of optionality.

### Forwarding agents used as measurement apparatus

A forwarding agent whose `ownership_role` is `measurement_apparatus` MUST be
named by at least one inbound apparatus-class evidence requirement through
`source_refs`. An apparatus-class requirement MUST NOT target a forwarding
agent whose role is `system_under_test`. The forwarding agent remains the
source inventory; the evidence requirement owns channel, artifact role,
sensitivity, redaction, integrity, retention, loss, and abstract destination
semantics.

The agent MUST NOT duplicate that relation with evidence refs and MUST NOT
carry an evidence path, pack URI, storage credential, or capture payload.
Environment-visible or comparability-relevant apparatus additionally maps to
the existing run-level augmentation disclosure. Neither ownership role nor a
configured ship target proves delivery or captured evidence.

## Processor/Backend operational observability

Processor/backend operational observability includes apparatus logs,
diagnostics, audit records, health checks, traces, setup evidence, measurement
channels, and capability declarations. These facts are not scenario meaning
unless an SDL or runtime contract explicitly projects them.

Mandatory internal inputs for readiness, reconciliation, and execution remain
under their existing owners. Native compute-substrate observation is a distinct readback action and occurs only when explicit effective collection demand selects it. Realization posture or backend capability alone does not create that demand.

SDL authoring MUST NOT use backend-private object ids, raw trace payloads, operator secrets, process argv, or environment dumps as portable evidence or participant-visible state. Full stack traces and diagnostic text MUST NOT serve those purposes either.

## Captured evidence and derived analysis

Captured evidence belongs to evidence records or artifact references. Derived
analysis belongs to derived measures, result summaries, outcome
interpretations, studies, reports, exports, or claims.

SDL authoring MAY name the requirement or source that later evidence must satisfy.
It MUST NOT treat a captured artifact, backend log, result summary, metric value, or analysis output as the authored requirement itself.

Derived analysis MUST cite source evidence before it supports a claim. Hidden truth, hidden answer keys, evaluator state, private traces, prompts, secrets, and adjudication assets require an explicit marking, redaction, and authorization boundary. Without that boundary, they MUST NOT become participant-visible or public analysis content.

## Required-capture admission

Every explicit SDL or experiment capture demand is conjunctive.
Before any effect, the selected backend must provide one coherent versioned capture offer.
That offer must cover the demand's output contract and fields together with all of these terms:

- Artifact, media, capture, source, and scope.
- Exact authored scope refs, channel, and window.
- Integrity, sensitivity, and loss/redaction.
- Exact redaction-policy identity, retention, and export.

Scope-ref offers name concrete targets.
Wildcard scope refs are not admission authority.
Support must not be synthesized from legacy capability lists or independent offers.

Scientific evidence admission MUST also require an implemented response verifier for the requested integrity mode.
The current shared content proof supports `checksum` and `sha256-digest`.
An authored `none` adds no integrity constraint to the backend offer and MUST NOT count as a stronger scoped requirement.

The returned artifact still satisfies its existing content and checksum contract.
Custody, signature, timestamp, and unknown modes MUST be refused before backend effects when that response verifier is absent.
A matching backend offer or wildcard MUST NOT substitute for a verifier or weaken custody to checksum.

Installed observation integrity providers keep their separate runtime interface and admission rules.
RAE owns execution or refusal of effective SDL semantics through the backend interface.
The experimentalist owns custody after the result handoff.

RAE does not add a signing-key policy, external archive assurance, or a universal custody rule for experiment claims.

An absent offer, or an offer marked unsupported, unavailable, lossy, redacted,
or withheld where the demand requires available complete full capture, fails
admission. Precise images, files, packages, and other installation detail do
not create capture demand by themselves.

An SDL requirement that names `capture_spec_ref` and
`capture_requirement_ref` must name both. It fails closed until the exact
capture-spec payload is available for resolution; a matching backend offer
cannot substitute for the referenced governed requirement.

After a run, satisfaction requires a task requirement that resolves through the admitted capture specification and evidence record to one emitted artifact.
Its supplied bytes, digest, media/role, integrity mode, and required fields must validate through the published schema and owning semantic model.
Evidence-based study conditions consume only those validated bindings, never run reference metadata.

The record timestamp must fall inside the resolved capture window.
For run/task windows, it must also fall inside the run bounds.
A redacted record must bind the exact governed policy.
It fails closed unless a content verifier for that policy is available.
Artifact `satisfies_refs`, URIs, summaries, and backend assertions are not content proof.

## Augmentation

When processor or backend augmentation is represented in SDL-adjacent
contracts, the augmentation classification is additive:

- `apparatus_only`;
- `environment_visible`;
- `participant_visible`; and
- `comparability_relevant`.

Participant-visible augmentation MUST route through visibility projection and
participant observation rules. Environment-visible and comparability-relevant
augmentation MUST have first-class provenance or evidence disclosure. They MUST
NOT be hidden in metadata, diagnostics, audit blobs, backend-native DTOs, or
raw logs.

Run-level processor/backend augmentation disclosures are carried by
`experiment-run-v1`. Negotiated backend materializations also carry full
[materialized SDL](materialization-attestation.md) in a protected archive,
referenced through `materialization_attestations`. The typed
`materialization-attestation` reference is a portable augmentation carrier,
not captured evidence or the original scenario snapshot. Existing visibility,
marking, evidence-reference and comparability obligations still apply.

The classification record itself remains
`experiment-run-v1` `augmentation_disclosures`. That carrier records the
augmentation purpose, realization layer, additive classifications, portable
carrier refs, disclosure policy, markings, observer/comparability effects, and
run-traced evidence refs. SDL authoring that depends on augmentation output must map to that run-provenance carrier. It must not rely on backend logs, free-form metadata, evaluator internals, or untyped diagnostic text.

## Reference and validation requirements

Future SDL fields for this catalog must satisfy the existing SDL gates:

- parser and model closure under the [document contract](document-model.md#4-structural-closure-fail-closed);
- concrete identifier keys, with no `${var}` placeholders in symbol-defining
  keys;
- fail-closed reference resolution through `references.md`;
- instantiation followed by full semantic revalidation;
- controlled vocabulary or concept-authority bindings for portable kinds;
- published schema parity with the reference implementation; and
- ADR-056/057 redaction for observed values and secret-bearing facts.

## Extension rule

To add a scenario-native observability or authored evidence-requirement
surface, update the canonical catalogs instead of adding parallel prose:

1. add or amend the owning ADR;
2. add a row to `sections.md` and reference edges to `references.md` when a new
   SDL field exists;
3. add a runtime-family row to `runtime-inventory.md` when the surface is a
   node-scoped logical service;
4. update published schemas and the schema publication manifest when the
   structural contract changes;
5. update semantic validation and fixtures; and
6. add positive and negative tests from
   `specs/formal/observability-evidence-plane.md`.
