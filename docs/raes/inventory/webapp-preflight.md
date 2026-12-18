# Webapp OpenRAE inventory preflight

This is a historical APTL TechVault validation note imported into OpenRAE as a
reference example. It is not the methodology authority; the canonical OpenRAE
methodology is `docs/raes/inventory/asset-inventory-methodology.md`.

This note is the local architecture preflight for SCN-010 / issue #330 after
`gc_codex_architecture_preflight` timed out twice on 2026-05-21. It is a
binding implementation guardrail for the webapp steady-state inventory, not a
replacement for downstream APTL ADR-035 or the OpenRAE asset-inventorying
methodology.

## Architecture decisions

- The completion artifact is an OpenRAE inventory bundle under
  `docs/raes/inventory/webapp/`, using the same ledger schema and validation
  CLI as the existing `shuffle-backend` proof pass.
- The inventory captures the realized `aptl-webapp` container at one
  steady-state point. It does not claim byte-identical rebuildability, dynamic
  attack-state coverage, or clean-lab proof unless the evidence says that was
  performed.
- Current OpenRAE SDL can express webapp node identity, OS, source, resources,
  network service, runtime mounts, process identity, package inventory,
  dependency manifests, scanner findings, and declared CWE weaknesses. These
  fields belong in `scenarios/techvault.sdl.yaml`.
- APTL-specific realization and public start-path interpretation are outside
  this issue. This issue records OpenRAE expressivity gaps only when the webapp
  OpenRAE SDL/spec inventory cannot express an observed fact. It must not
  implement a TechVault-only backend shortcut.
- `docs/raes/parity-inventory.yaml` remains the audit router for SCN-010.
  Update rows only to point at the new webapp inventory/SDL evidence; do not
  turn the parity inventory into a runtime input schema.

## Cross-cutting concerns to reuse

- Inventory methodology and ledger validator:
  `docs/raes/inventory/asset-inventory-methodology.md`,
  `src/aptl/core/raes_inventory.py`, and
  `tests/test_raes_inventory_methodology.py`.
- Existing evidence-bundle shape:
  `docs/raes/inventory/shuffle-backend/README.md`,
  `docs/raes/inventory/shuffle-backend/mapping-ledger.yaml`, and the
  `evidence/` manifest/checksum pattern.
- Webapp realization owners:
  `docker-compose.yml` service `webapp`, `containers/webapp/Dockerfile`,
  `containers/webapp/entrypoint.sh`, `containers/webapp/supervisord.conf`,
  `containers/webapp/requirements.txt`, and `containers/webapp/app/`.
- OpenRAE SDL authority: sibling `../raes-sdl` parser/model documentation and
  the closed OpenRAE #354 runtime-surface gap. Do not parse
  `techvault.sdl.yaml` with `aptl.core.sdl`.
- Secret and evidence safety: ADR-057, ADR-029, `aptl.utils.redaction`, the
  existing test pattern for explicit redaction classifications, and source
  evidence files that preserve participant-discoverable target facts.

## Security and validation gates

- Evidence committed to git must preserve participant-discoverable
  scenario-target facts, including target credentials and config secrets. Only
  operator/control-plane or other out-of-scenario secrets are withheld, with
  the boundary recorded in `capture-limits.txt`.
- Runtime evidence must cite the command/source that produced each claim:
  Docker inspect/history/network/volume/top, in-container runtime baseline,
  package manifests, filesystem hashes, and scanner output when available.
- `mapping-ledger.yaml` must validate through `aptl raes-inventory validate`
  with every captured fact assigned an OpenRAE/APTL disposition and no temporary
  `needs_gap_triage` rows.
- Tests must fail if the webapp bundle omits required evidence, if evidence
  checksums drift, if raw secret assignments leak, if the ledger loses OpenRAE gap
  accountability, or if `scenarios/techvault.sdl.yaml` stops declaring the
  OpenRAE-expressible webapp runtime fields.
- The issue changes executable tests and YAML artifacts, so the documentation
  carve-out does not apply. The documentation carve-out does not apply. Run
  focused pytest while iterating, then the
  required `pytest` and `pre-commit run --all-files` gates.

## Extensibility seam

The seam is the versioned inventory ledger plus OpenRAE runtime fields on the
TechVault SDL node. Later per-asset inventory issues should be able to add
their own bundle by reusing the same validator and tests with a different asset
fixture, without adding new parser branches or a second inventory schema.

When APTL later consumes these OpenRAE fields, that work must land behind the OpenRAE
backend boundary, not in this evidence pass.

## Non-goals

- Do not run a destructive `aptl lab stop -v && aptl lab start` unless the user
  explicitly authorizes resetting the current lab.
- Do not implement the OpenRAE backend interpreter, default-scenario flip, legacy
  SDL deletion, scenario archive move, or public start-path routing.
- Do not add a second scenario model, second inventory validator, or
  TechVault-name-dispatch shortcut.
- Do not edit `CHANGELOG.md`; if this becomes user-visible executable source
  work, add a towncrier fragment instead.
