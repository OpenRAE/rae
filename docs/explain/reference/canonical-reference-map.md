# Canonical reference map

This page shows where the repository keeps the reference material for Open
Reproducible Agentic Environments (OpenRAE) and the OpenRAE SDL. OpenRAE is the
full system for agentic environments. SDL is the language that you write
scenarios in. This page is an index. It does not replace the linked files.

## How to use this map

- Scenario authors: Read the SDL guide first. Then read the section reference,
  the parser notes, the validation rules, and the limits.
- Users of agentic environments: Read the glossary and the getting-started
  guide first. Then read the runtime architecture, the realization semantics,
  and the conformance notes. These pages follow the path from a written
  scenario to a real environment and its evidence.
- Backend developers: Read the contract root first. Then read the schema list,
  the runtime architecture, and the backend conformance notes.
- Researchers: Read the lineage page first. Then read the design precedents,
  the formal specifications, the glossary, and the current state notes.
- Reviewers: Use the authority boundary, the ADRs, and the documentation style
  guide. They help you tell normative claims from explanatory text.

## OpenRAE lifecycle and boundaries

| Surface | Current reference |
|---------|-------------------|
| OpenRAE and agentic-environment terminology | [`glossary.md`](glossary.md) |
| Current system boundary and entrypoints | [`docs/public/index.md`](../../public/index.md) |
| Authored scenario language | [`docs/explain/sdl/index.md`](../sdl/index.md) |
| Instantiation, planning, and realization path | [`docs/explain/sdl/runtime-architecture.md`](../sdl/runtime-architecture.md) |
| Explicitness and realized-form semantics | [`explicitness-realization-semantics.md`](explicitness-realization-semantics.md), [`realization-envelopes.md`](realization-envelopes.md) |
| Variation and trial realization | [`scenario-variation-and-trial-realization.md`](scenario-variation-and-trial-realization.md) |
| Experiment binding contracts | [`experiment-binding-contracts.md`](experiment-binding-contracts.md), [ADR-094](../../decisions/adrs/adr-094-authoritative-cross-plane-experiment-bindings.md) |
| Backend conformance | [`backend-conformance.md`](backend-conformance.md) |
| Evidence-bounded claim guidance | [`docs/explain/sdl/agent-guidance.md`](../sdl/agent-guidance.md), [`docs/explain/sdl/scientific-scenario-completeness.md`](../sdl/scientific-scenario-completeness.md) |

## Repository authority

| Surface | Current reference |
|---------|-------------------|
| Authority boundary | [`specs/authority/authority-boundary.yaml`](../../../specs/authority/authority-boundary.yaml), [ADR-009](../../decisions/adrs/adr-009-normative-artifact-authority-and-repository-structure.md), [ADR-019](../../decisions/adrs/adr-019-normative-authority-boundary-manifest.md) |
| Normative prose | `specs/` |
| Architecture decisions | [`docs/decisions/adrs/`](../../decisions/adrs/README.md) |
| Reference notes | [`docs/explain/reference/`](README.md) |
| Coding policy | [`coding-standards.md`](coding-standards.md) |
| Documentation policy | [`documentation-style-guide.md`](documentation-style-guide.md) |

## SDL and experiments

| Surface | Current reference |
|---------|-------------------|
| Getting started | [`docs/public/quickstart.md`](../../public/quickstart.md) |
| Worked examples | `examples/README.md`, `examples/scenarios/*.sdl.yaml` |
| Template and pattern library | `examples/library/catalog.yaml`, `examples/library/templates/`, `examples/library/patterns/` |
| SDL guide | [`docs/explain/sdl/index.md`](../sdl/index.md) |
| SDL sections | [`docs/explain/sdl/sections.md`](../sdl/sections.md) |
| Parser behavior | [`docs/explain/sdl/parser.md`](../sdl/parser.md) |
| Semantic validation | [`docs/explain/sdl/validation.md`](../sdl/validation.md) |
| Current SDL limits | [`docs/explain/sdl/limitations.md`](../sdl/limitations.md) |
| Testing notes | [`docs/explain/sdl/testing.md`](../sdl/testing.md) |
| Design precedents | [`docs/explain/sdl/precedents.md`](../sdl/precedents.md) |
| Academic lineage | [`docs/explain/sdl/lineage.md`](../sdl/lineage.md) |
| Scenario variation and trial realization design | [`scenario-variation-and-trial-realization.md`](scenario-variation-and-trial-realization.md), [ADR-084](../../decisions/adrs/adr-084-scenario-variation-and-deterministic-trial-realization.md) |
| Cross-plane experiment binding and configuration | [`experiment-binding-contracts.md`](experiment-binding-contracts.md), [ADR-094](../../decisions/adrs/adr-094-authoritative-cross-plane-experiment-bindings.md) |

## Contracts and processing

| Surface | Current reference |
|---------|-------------------|
| Contract root | `contracts/README.md` |
| Published schemas | `contracts/schemas/README.md` |
| Schema inventory | [`contracts/schema-publication-manifest.json`](../../../contracts/schema-publication-manifest.json) |
| Processor API | [`docs/public/api/processor.rst`](../../public/api/processor.rst) |
| Processor semantics API | [`docs/public/api/processor-semantics.rst`](../../public/api/processor-semantics.rst) |
| Runtime API | [`docs/public/api/runtime.rst`](../../public/api/runtime.rst) |
| Runtime architecture | [`docs/explain/sdl/runtime-architecture.md`](../sdl/runtime-architecture.md) |
| Backend conformance | [`backend-conformance.md`](backend-conformance.md) |

## Formal and semantic material

| Surface | Current reference |
|---------|-------------------|
| Formal specs index | [`docs/specs/formal.md`](../../specs/formal.md), `specs/formal/README.md` |
| Objective semantics | `specs/formal/objectives/`, [`objective-semantics.md`](objective-semantics.md) |
| Workflow semantics | `specs/formal/workflows/` |
| Runtime contracts | `specs/formal/runtime-contracts/` |
| Assessment semantics | `specs/formal/assessment/`, [`assessment-semantics.md`](assessment-semantics.md) |
| Participant semantics | `specs/formal/participant-semantics/README.md` |
| Shared time model | `specs/formal/time-model/README.md`, ADR-090 |
| Realization semantics | `specs/formal/realization/`, [`explicitness-realization-semantics.md`](explicitness-realization-semantics.md) |
| Scenario variation and trial realization invariants | `specs/formal/scenario-variation-trial-realization/` |
| Whole-scenario finite-domain satisfiability | `specs/formal/scenario-satisfiability/`, ADR-086 |
| Planner semantics | `specs/formal/planner/` |

## Current materialization notes

- The repository has these parts: SDL authoring, parsing, validation,
  instantiation, compilation, and planning. It also has the runtime manager and
  control-plane APIs. It also has the published JSON schemas and a
  non-normative library of templates and patterns.
- The architecture describes manifests for the participant implementation. It
  also describes contracts for evidence capture and provenance. Published
  schemas do not fully cover these items yet.
- The old `v1` backend and processor manifest schemas stay in the repository.
  They are deprecated reference files. The current conformance material uses
  the shared `v2` apparatus manifest envelope.
