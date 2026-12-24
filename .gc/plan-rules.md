# OpenRAE SDL plan rules

Mandatory constraints the `/implement` skill applies during plan phase.
These encode the hard rules previously in `AGENTS.md` prose.

- Plans MUST follow `/implement`'s proportionate local verification rules:
  run targeted tests and checks for the changed behavior locally. CI owns
  repository-wide verification, completion, and policy suites. Preserve the
  mandatory pre-publish hook, review, CI, SonarCloud, and readiness gates.
- Local test and completion commands MUST remain targeted. Never select a full
  test, integration or fuzz suite locally, even on unknown changes, source edits,
  base synchronization or review repairs. Full verification is CI/CD only.
- Requirement-backed plans MUST set `RAES_REQUIREMENT_UID` when the branch name
  does not contain an in-scope UID such as `GOV-918`.
  Requirement-free plans MUST NOT invent a UID.
- Plans MUST NOT add new authority-bearing artifacts outside `specs/`,
  `contracts/`, `docs/`, and `implementations/`.
- Plans MUST name the module that owns each piece of new code. For Go code, the
  owner is a package that `implementations/architecture.json` declares. Plans
  MUST also name the public interface that other modules or packages use to
  reach that code (ADR-117, ADR-126).
- Before implementation starts, plans for Go code MUST declare their design in
  `implementations/architecture.json`. The design is each new or changed
  module, layer, package, import, and external entry. Plans MUST name the
  exported identifiers that each new or changed package adds or changes. The
  design check `archcheck -design` MUST pass on the changed model before
  implementation starts (ADR-126).
- Plans that add a published schema under `contracts/schemas/` (the
  hand-governed normative authority per ADR-009 §7) MUST add its record under
  `contracts/schema-publication/entries/`. A schema change does not edit its
  record. A plan that **removes** a published schema MUST add a tombstone
  record (schema path + summary) under `contracts/schema-publication/tombstones/`.
  Plans MUST keep the reference implementation
  (`schema_bundle()`) generating an identical bundle so
  `tools/check_generated_schemas.py` passes. The published schema is the
  authority; a generator/Python edit alone is NOT authorization for a schema
  change.
- Plans MUST keep concept-authority artifacts in the approved
  concept-authority surfaces.
- Plans MUST keep IMPLEMENTS and TESTS traceability in Ground Control
  aligned with changed code and tests.
- Plans MUST NOT edit `CHANGELOG.md` or add changelog fragments: release-please
  owns `CHANGELOG.md` and generates it from the Conventional Commit history on
  `main` (#684). There is no `changelog.d/`.
- Plans MUST NOT hand-edit the version
  (`implementations/python/packages/raes/_version.py`); release-please bumps it
  on release.
  Feature PRs squash-merge, so the PR title becomes the commit release-please
  reads: `feat:` → minor, `fix:`/`perf:` → patch, `feat!:` / a `BREAKING CHANGE:`
  footer → minor below 1.0.0 (`bump-minor-pre-major`), major from 1.0.0;
  `docs`/`chore`/`refactor`/`test`/`ci`/`build` do not release. Use `feat:`/`fix:` for consumer-visible changes so
  release-please actually cuts a release. The PR title MUST still pass the
  `title-guard` gate (`tools/check_pr_title.py`).

- Routine source edits do not require new research captures. Live behavioral
  checks remain required. When a task deliberately records source-bound formal
  or specification research evidence, it MUST use immutable,
  content-addressed branch captures via `python -m tools.research_capture record`.
  Feature branches MUST NOT allocate the next numbered research release, extend
  hard-coded revision lists, rewrite published history, or append a capture to
  shared narrative indexes. Preserve capture retention records and baseline pins.
  Numbered publication receipts are assigned only on a clean `dev` integration
  checkout via `python -m tools.research_capture publish`. See
  `docs/develop/research-captures.md` for collection and integration instructions.

- For Go cutover preparation, follow the #2084 capture design in
  `docs/decisions/issue-2084-go-proof-and-research-captures-design.md`.
  Keep Go candidates outside the active Python evidence index until #1804.
  Record new source-bound observations and replay them in CI before cutover.
  The same retention and clean `dev` publication rules apply.
