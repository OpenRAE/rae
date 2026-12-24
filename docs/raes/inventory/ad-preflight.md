# AD OpenRAE inventory preflight

This is an old APTL TechVault validation note. OpenRAE keeps it as a reference
example. It is not the authority for the method. The canonical OpenRAE method
is in `docs/raes/inventory/asset-inventory-methodology.md`.

This note records the local architecture preflight for SCN-010 / issue #332.
The Ground Control `gc_codex_architecture_preflight` call completed. It wrote
the issue phase marker. But the tool did not make a note file in the repo.

## Binding guardrails

- Keep this work as an update to the OpenRAE inventory and specification.
  These items are proof inputs only: evidence, Docker output, package
  manifests, scanner output, checksums, and ledgers. Put the catalogued facts
  that OpenRAE can express in `scenarios/techvault.sdl.yaml`.
- Do not make an APTL-local schema, parser, validator, Pydantic model, or
  runtime exception hierarchy for AD inventory facts.
- Use these again:
  - `docs/raes/inventory/asset-inventory-methodology.md`.
  - `src/aptl/core/raes_inventory.py`.
  - `src/aptl/cli/raes_inventory.py`.
  - The current webapp and db inventory bundles.
  - `docs/raes/parity-inventory.yaml`.
- Historical note: Issue #516 replaces the first rule, which redacted all
  secrets in source inventory bundles. Some secrets are scenario-target facts
  that a participant can find. Keep these: AD administrator credentials,
  generated flags, Kerberos/Samba secret material, Wazuh client keys, and
  private key contents. Hold back only operator material and material outside
  the scenario. Record that boundary in `capture-limits.txt`.
- Keep the legacy `aptl.core.sdl` and `scenarios/*.yaml` working until the
  downstream APTL ADR-035 cutover PR. This issue does not change backend
  runtime behavior. It does not change the default scenario selection.

## Applied scope

The implementation does these steps:

1. Run `uv run aptl lab stop -v -y && uv run aptl lab start --skip-seed`.
2. Capture the realized `aptl-ad` container.
3. Record the AD inventory under `docs/raes/inventory/ad/`.
4. Map each catalogued fact in `mapping-ledger.yaml`.
5. Encode the facts in `scenarios/techvault.sdl.yaml`. The facts are about the
   AD host, the Samba domain, the runtime, the network, services, identities,
   vulnerabilities, content, and relationships.
