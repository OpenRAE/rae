# Kali OpenRAE inventory preflight

This is an old APTL TechVault validation note. OpenRAE keeps it as a reference
example. It is not the authority for the method. The canonical OpenRAE method
is in `docs/raes/inventory/asset-inventory-methodology.md`.

This note is the architecture preflight for SCN-010 / issue #339. It is a
binding guardrail for the inventory of Kali in a steady state. It does not
replace downstream APTL ADR-035, OpenRAE ADR-033, OpenRAE ADR-029, or the
OpenRAE asset inventory method.

## Architecture decisions

- The completion file is an OpenRAE inventory bundle under
  `docs/raes/inventory/kali/`. It uses the current `mapping-ledger.yaml`
  schema and `aptl raes-inventory validate`. It uses the same evidence and
  checksum shape as `shuffle-backend` and `webapp`.
- The inventory describes the realized `aptl-kali` container at one snapshot.
  The snapshot is in a steady state after `aptl lab start`. The capture can
  come from a lab that was not destroyed and reset first. In that case, record
  this boundary explicitly. Do not claim that a clean lab can reproduce it. Do
  not claim that a rebuild gives identical bytes.
- `scenarios/techvault.sdl.yaml` stays an OpenRAE SDL document. The OpenRAE
  parser and runtime compiler in the sibling repository are its authority. Do
  not validate Kali additions through `aptl.core.sdl`, `aptl.core.scenarios`,
  or a local copy of the OpenRAE models.
- Keep three concepts separate:
  - The OpenRAE node and agent surface for the red side.
  - The APTL Docker Compose realization.
  - The ADR-033 experimental capture and run-store data.
- Capture and map the Kali facts that participants can see. ADR-033,
  `LocalRunStore`, and the common MCP capture boundary own the run archive and
  the harvest mechanics.
- Kali is not a target host for declared scenario weaknesses. Scanner CVEs and
  patch state go in the runtime and package inventory evidence. A more specific
  OpenRAE weakness surface for hosts that are not targets would change this.
- If OpenRAE cannot express a fact, record this as an upstream OpenRAE blocker.
  Gaps in how the APTL backend uses facts are not a reason to keep an
  observable fact as evidence only for this inventory issue.

## Cross-cutting concerns to reuse

- Inventory method and ledger validation:
  `docs/raes/inventory/asset-inventory-methodology.md`,
  `src/aptl/core/raes_inventory.py`, `src/aptl/cli/raes_inventory.py`, and
  `tests/test_raes_inventory_methodology.py`.
- Prior asset patterns:
  `docs/raes/inventory/shuffle-backend/`,
  `docs/raes/inventory/webapp/`,
  `docs/raes/inventory/webapp-preflight.md`, and
  `tests/test_webapp_inventory.py`.
- OpenRAE adoption and parity routing:
  downstream APTL ADR-035, `docs/raes/parity-inventory.yaml`,
  `docs/raes/parity-inventory.md`, and `tests/test_parity_inventory.py`.
- Kali realization owners:
  `docker-compose.yml` service `kali`, `containers/kali/Dockerfile`,
  `containers/kali/entrypoint.sh`, `containers/kali/healthcheck.sh`,
  `containers/kali/scripts/aptl-wrap-shell.sh`,
  `containers/kali/audit/aptl.rules`, and
  `docs/components/kali-redteam.md`.
- Runtime/control-plane owners:
  `AptlConfig`, `ContainerSettings.enabled_profiles()`, `EnvVars`,
  `_LAB_START_STEPS`, `DeploymentBackend`, `LabResult`,
  `StartupDiagnostic`, `RangeSnapshot.to_dict()`, `LocalRunStore`, and the
  MCP run/capture helpers mirrored under `mcp/aptl-mcp-common`.
- Shared safety helpers and policies: OpenRAE ADR-028, OpenRAE ADR-029, OpenRAE
  ADR-033, downstream APTL ADR-036, downstream APTL ADR-037, and
  `aptl.utils.redaction.redact`. Also use `aptl.utils.curl_safe` when a command
  would otherwise put credentials in the process argv.

## Security and validation layers

- **OpenRAE SDL shape:** Kali SDL additions must parse with
  `raes.parse_sdl_file`. They must compile through the OpenRAE runtime
  compiler. Do not add local structural validators for OpenRAE fields.
- **Inventory ledger:** Each captured fact needs a current `RaesSurface`
  mapping, a caveat, or a linked OpenRAE issue in `mapping-ledger.yaml`. No
  `needs_gap_triage` rows should stay at review.
- **Secret classification:** ADR-057 is canonical for scenario-target values.
  ADR-029 still governs how the operator and the control plane handle secrets.
  Keep these target items that participants can find as source evidence:
  credentials, keys, tokens, generated service configuration, and hashes. Hold
  back only these items:
  - Operator secrets.
  - Private SSH keys of the host.
  - Bearer tokens of the control plane.
  - Cookies.
  - Transcripts of earlier runs that are not facts of the Kali target.

  Record the boundary in `capture-limits.txt`.
- **Kali capture data:** ADR-033 capture surfaces can have the full argv,
  hidden PTY input, raw pcap bytes, and data from earlier experiments. A
  `kali_captures` volume that is not empty is evidence that you must account
  for. But it is not safe to commit all of it. Use a capture from a new volume
  for this inventory, if possible. If not, record the contamination. Redact the
  sensitive content, or record only its checksum.
- **Configuration and environment binding:** Durable toggles stay in the
  strict `AptlConfig`. `.env` parsing and placeholder rejection stay in
  `EnvVars` / `find_placeholder_env_values`. Do not add environment parsing
  for Kali that is specific to OpenRAE. The Compose `VICTIM_IP` and the SSH
  `APTL_*` session variables are different surfaces. Do not merge them.
- **OS and process exposure:** Inventory capture commands must not put these
  items in argv, logs, or exception text: private keys, passwords, hashes,
  tokens, or IDs that someone can replay. This applies to items of the operator
  and items outside the scenario. Store the provenance of commands. Do not
  store command lines that have operator secrets.
- **Runtime isolation:** Keep the ADR-033 rule of no contamination. Kali
  evidence and future fixes must not have a Wazuh agent, rsyslog forwarding,
  or a pipe from the red side to the SIEM. Only a later ADR that explicitly
  overrides ADR-033 can change this.
- **Container security shape:** Encode each of these items separately:
  - The Compose `cap_add`.
  - `seccomp:unconfined`.
  - The Docker `init: true`.
  - The `capsh --drop=cap_audit_control` behavior of the entrypoint.
  - The healthcheck report of degraded subsystems.

  Do not merge them into one generic privilege flag.
- **Error envelopes and observability:** Each new CLI or test helper must
  report narrow diagnostics. It must use the current redaction. Raw exception
  payloads from Docker, scanners, SSH, or OpenRAE must not cross these
  boundaries without a filter: CLI, log, API, snapshot, or run store.

## Extensibility seam

The seam is the versioned inventory ledger and the OpenRAE runtime fields. The
fields are for one asset ID, source class, and Compose service. A future asset
on the red side, or a custom build, should use the same schema and test fixture
pattern again. Change the asset parameters for it. Do not add branches for Kali
to the validator.

In the SDL, put parameters in the native OpenRAE fields for nodes, sources,
runtime, agents, relationships, content, and accounts. The backend realization
stays behind the OpenRAE backend profile and the current APTL owners.

## Gotchas and anti-patterns

- Do not quietly use a filesystem claim of "representative paths only" again.
  This issue asks for steady-state facts that participants and agents can
  observe. These include logs, caches, generated state, and volume contents.
  If you do not list everything, record the exact boundary of the claim. Then
  encode the other facts later, or mark them as blocked by OpenRAE
  expressivity.
- Do not encode old assumptions about a public SSH port. The current Compose
  file declares no host port for `kali`. The control plane gets to it by the
  container IP.
- Do not think that `kalilinux/kali-last-release:latest` cannot change. Record
  the base tag and the local image tag, which can change. Record them with the
  observed digests, layers, package manifests, and scanner versions.
- Do not mix up scanner findings with authored vulnerabilities on a target
  host.
- Do not model auditd/procacct as fully available, unless the readiness marker
  and health log show those subsystems as `ok`. A healthy Kali can still have
  degraded capture.
- Do not hide missing OpenRAE expressivity in `metadata`, `x-aptl-*`,
  comments, ledgers that are only evidence, or dispatch by the TechVault name.
- Do not make a second scenario schema, inventory validator, secret taxonomy,
  or readiness taxonomy. Do not make a new exception hierarchy.
- In this issue, do not repair Kali inventory findings through changes to
  Docker Compose, container startup, capture plumbing, or red/blue visibility.

## Non-goals

- From this preflight, do not implement the inventory or capture evidence. Do
  not edit the TechVault SDL or add tests.
- Do not run `aptl lab stop -v && aptl lab start`, unless the user explicitly
  lets you destroy the current lab state.
- Do not implement the OpenRAE backend interpreter or the change of the default
  scenario. Do not delete the legacy SDL, move the scenario archive, or do the
  Phase B cutover.
- Do not change the design of ADR-033 capture ownership. Do not close the
  follow-up about Kali tamper resistance. Do not change the design of run
  archives. Do not add a path from the red side to the SIEM.
- Gaps in how the APTL runtime uses facts do not replace OpenRAE SDL
  expression. They also do not replace OpenRAE expressivity blockers.
