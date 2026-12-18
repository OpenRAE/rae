# Webapp OpenRAE inventory preflight

This is an old APTL TechVault validation note. OpenRAE keeps it as a reference
example. It is not the authority for the method. The canonical OpenRAE method
is in `docs/raes/inventory/asset-inventory-methodology.md`.

This note is the local architecture preflight for SCN-010 / issue #330.
`gc_codex_architecture_preflight` timed out two times on 2026-05-21, so this
local note replaces it. It is a binding implementation guardrail for the
inventory of the webapp in a steady state. It does not replace downstream APTL
ADR-035 or the OpenRAE asset inventory method.

## Architecture decisions

- The completion file is an OpenRAE inventory bundle under
  `docs/raes/inventory/webapp/`. It uses the same ledger schema and validation
  CLI as the current `shuffle-backend` proof pass.
- The inventory captures the realized `aptl-webapp` container at one point in
  a steady state. It does not claim that a rebuild gives identical bytes. It
  does not claim coverage of dynamic attack state. It does not claim proof
  from a clean lab, unless the evidence shows that this was done.
- The current OpenRAE SDL can express these webapp facts: node identity, OS,
  source, resources, network service, runtime mounts, process identity,
  package inventory, dependency manifests, scanner findings, and declared CWE
  weaknesses. Put these fields in `scenarios/techvault.sdl.yaml`.
- This issue does not include the APTL realization or the interpretation of the
  public start path. This issue records an OpenRAE expressivity gap only when
  the webapp OpenRAE SDL and specification inventory cannot express an observed
  fact. It must not implement a backend shortcut that works only for
  TechVault.
- `docs/raes/parity-inventory.yaml` stays the audit router for SCN-010. Update
  rows only to point to the new webapp inventory and SDL evidence. Do not make
  the parity inventory into a runtime input schema.

## Cross-cutting concerns to reuse

- Inventory method and ledger validator:
  `docs/raes/inventory/asset-inventory-methodology.md`,
  `src/aptl/core/raes_inventory.py`, and
  `tests/test_raes_inventory_methodology.py`.
- Current shape of the evidence bundle:
  `docs/raes/inventory/shuffle-backend/README.md`,
  `docs/raes/inventory/shuffle-backend/mapping-ledger.yaml`, and the
  manifest and checksum pattern of `evidence/`.
- Owners of the webapp realization:
  `docker-compose.yml` service `webapp`, `containers/webapp/Dockerfile`,
  `containers/webapp/entrypoint.sh`, `containers/webapp/supervisord.conf`,
  `containers/webapp/requirements.txt`, and `containers/webapp/app/`.
- OpenRAE SDL authority: The parser and model documentation in the sibling
  `../raes-sdl`, and the closed OpenRAE #354 runtime-surface gap. Do not parse
  `techvault.sdl.yaml` with `aptl.core.sdl`.
- Safety of secrets and evidence: ADR-057, ADR-029, `aptl.utils.redaction`,
  and the current test pattern for explicit redaction classifications. Also
  the source evidence files that keep the target facts that participants can
  find.

## Security and validation gates

- Evidence in git must keep the scenario-target facts that participants can
  find. These include target credentials and configuration secrets. Hold back
  only secrets of the operator, of the control plane, or from outside the
  scenario. Record the boundary in `capture-limits.txt`.
- Runtime evidence must cite the command or source that made each claim. These
  are Docker inspect, history, network, volume, and top. They also include the
  runtime baseline in the container, package manifests, filesystem hashes, and
  scanner output when available.
- `mapping-ledger.yaml` must pass `aptl raes-inventory validate`. Each captured
  fact must have an OpenRAE or APTL disposition. No temporary
  `needs_gap_triage` rows can stay.
- Tests must fail in these cases:
  - The webapp bundle omits required evidence.
  - Evidence checksums change.
  - Raw secret assignments leak.
  - The ledger loses accountability for OpenRAE gaps.
  - `scenarios/techvault.sdl.yaml` stops declaring the webapp runtime fields
    that OpenRAE can express.
- The issue changes executable tests and YAML files. Thus the documentation
  exception does not apply. Run focused pytest while you work. Then run the
  required `pytest` and `pre-commit run --all-files` gates.

## Extensibility seam

The seam is the versioned inventory ledger and the OpenRAE runtime fields on
the TechVault SDL node. Later inventory issues for each asset should add their
own bundle. They should use the same validator and tests again with a different
asset fixture. They should not add new parser branches or a second inventory
schema.

APTL can use these OpenRAE fields later. That work must go behind the OpenRAE
backend boundary. It must not go in this evidence pass.

## Non-goals

- Do not run a destructive `aptl lab stop -v && aptl lab start`, unless the
  user explicitly lets you reset the current lab.
- Do not implement the OpenRAE backend interpreter or the change of the default
  scenario. Do not delete the legacy SDL, move the scenario archive, or route
  the public start path.
- Do not add a second scenario model or a second inventory validator. Do not
  add a shortcut that dispatches by the TechVault name.
- Do not edit `CHANGELOG.md`. If this becomes executable source work that users
  can see, add a towncrier fragment.
