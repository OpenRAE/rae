---
id: DSL-120
title: "Participant Episode Structure And Termination Surface"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
created_at: 2026-04-05T01:39:32.895216Z
updated_at: 2026-04-05T01:39:32.895216Z
---

# `DSL-120` — Participant episode structure and termination surface

## Statement

The language shall support authored participant episode structure.
This structure includes initialization, turn or interaction structure, termination conditions, truncation conditions, and reset-related declarations where tasks or experiments require them.

## Rationale

Primary-source refresh shows that participant-supporting ecosystems frequently treat episodes, turns, reset behavior, and termination structure as first-class authored concerns rather than backend-local conventions.

## Traceability

- DOCUMENTS → SPEC `specs/formal/participant-episode-model/README.md` (Participant episode + budget model formal design (issue #122).)
- IMPLEMENTS → GITHUB_ISSUE `307` (DSL-120 — Participant Episode Structure And Termination Surface.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/participant_episode_policy.py` (DSL-120 authored participant episode policy model; rejects realized episode state.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/participant_behavior_specification.py` (DSL-120 behavior specification episode_policy member.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/validator/_participant_episode_policies.py` (DSL-120 fail-closed episode policy reference and role validation.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/composition/_behavior.py` (DSL-120 calls the episode-policy rewrite and the imported-unit reset-authority check.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/composition/_episode_policy.py` (DSL-120 module-composition episode policy reference rewriting; rejects a reset authority its imported unit finds ambiguous.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/_mapping_scopes.py` (DSL-120 literal-key terminal and truncation condition maps.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/_language_metadata.py` (DSL-120 episode_policy field and reference completions.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/validator/_content_objectives.py` (DSL-120 episode policy validation pass.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/compiler/participant_episode_policies.py` (DSL-120 participant.episode-policy compiled records.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/models/participant_episode_resources.py` (DSL-120 compiled episode policy and condition records.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/compiler/addresses.py` (DSL-120 public section-reference resolution for episode policy compilation.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes/composition/_references.py` (DSL-120 public reference-renaming interface shared by episode policy composition.)
- IMPLEMENTS → CODE_FILE `tools/formal_semantic_validation/_replay.py` (DSL-120 fingerprints omit absent policy metadata and retain authored policies.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/compiler/pipeline.py` (DSL-120 episode policy compilation stage.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/models/runtime_model.py` (DSL-120 RuntimeModel.participant_episode_policies.)
- IMPLEMENTS → CODE_FILE `implementations/python/packages/raes_processor/models/__init__.py` (DSL-120 compiled episode record exports.)
- IMPLEMENTS → SPEC `specs/sdl/sections.md` (DSL-120 normative participant episode structure contract.)
- IMPLEMENTS → SPEC `specs/sdl/references.md` (DSL-120 episode policy reference semantics.)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/sdl-authoring-input-v1.json` (DSL-120 governed authoring schema.)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/instantiated-scenario-v1.json` (DSL-120 governed instantiated scenario schema.)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/instantiated-scenario-snapshot-v1.json` (DSL-120 governed instantiated scenario snapshot schema.)
- IMPLEMENTS → SPEC `contracts/schemas/sdl/materialized-scenario-v1.json` (DSL-120 governed materialized scenario schema.)
- IMPLEMENTS → SPEC `contracts/schemas/satisfiability/scenario-satisfiability-evidence-v1.json` (DSL-120 governed satisfiability evidence schema.)
- DOCUMENTS → DOCUMENTATION `docs/explain/sdl/participant-episode-policies.md` (DSL-120 episode policy authoring guide.)
- TESTS → TEST `implementations/python/tests/test_issue_307_dsl_120_participant_episode_policy.py` (DSL-120 authoring, validation, composition, compilation, and schema tests; no episode execution.)
- TESTS → TEST `implementations/python/tests/test_issue_307_policy_ownership.py` (DSL-120 requirement-governance route and ownership bounds.)
- TESTS → TEST `implementations/python/tests/test_issue_1885_explicitness_work.py` (DSL-120 policy-free compilation retains its semantic fingerprints.)
- TESTS → TEST `implementations/python/tests/test_issue_989_versioned_evidence.py` (DSL-120 absent-policy normalization retains the complete capture dimension in compilation fingerprints.)
- TESTS → TEST `implementations/python/tests/test_sdl_diagnostic_boundary.py` (DSL-120 composed checks retain the validator's error and advisory boundary.)
- IMPLEMENTS → GITHUB_ISSUE `2118` (Reject closure aliases and define ties.)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/semantic_episode_policies.go` (Check assertion meaning in Go.)
- IMPLEMENTS → SPEC `specs/formal/participant-episode-model/README.md` (Define closure choices, time, and external interruption.)
- TESTS → TEST `implementations/python/tests/test_issue_2118_episode_closure.py` (Check aliases, polarity, order, evidence, imports, and binding.)
- TESTS → TEST `implementations/go/internal/sdl/authoring/episode_closure_test.go` (Check Go closure meaning and bound refs.)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/sdl/authoring/rewrite.go` (Keep module refs within their own namespace.)
