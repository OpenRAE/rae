# Architecture preflight for issue 1731

Reviewed checkout `83458f149a` against the requirement-free issue contract.
Share code where callers have the same contract. Keep validation, authority, and
error handling with their current owners. Preserve public calls and command
output, including help, exit codes, streams, ordering, and empty results.
That checkout had 80 Python files in scope that directly changed `sys.path`.
The issue's counts describe an older revision.

## Current branch

Commit `c93beee5a5` on `origin/dev` landed the shared owners in
[ADR-123](adrs/adr-123-shared-repository-tool-infrastructure.md).

Commit `477f9d31d6` on the follow-up branch uses the public
`raes_contracts.behavioral_relation_profiles.MULTI_INPUT_CLASSES` in both
multi-operation models. This name exposes the existing tuple from its owner.
Keep its values and order. It describes the admitted input domain.

Each model still owns its transitions. Its AST import check permits the
public profile module, and the private-import test checks the boundary.

The follow-up removes a second, identical `_source_tactics` definition from
the ATT&CK checker. Keep the common flow in `vocabulary_snapshots`.

## Entry points and policy

- Resolve project imports at the launch boundary from the executing checkout
  or the existing frozen project installation. Keep the checkout that supplies
  the code separate from a `--repo-root` argument that selects data to check.
  Give source launches one shared way to select trusted import roots. Preserve
  direct script and `-m` calls, including supported calls outside the checkout.
  Avoid ambient `PYTHONPATH` and working-directory search as trust inputs.
  Keep `noxfile.py` as the session registry and retain the graph, runner, and
  `SessionReporter` in `tools/nox_support`. Keep the two frozen uv environments.
- The base image runs `/usr/bin/python3 -m tools.devcontainer_setup` before the
  project is installed. `tooling_policy_gate` also starts a validator with the
  current interpreter during setup. Keep that import closure on Python 3.12
  with the base image's dependencies. The Ruff target table in the Python
  project and `test_issue_1238_development_container.py` must agree exactly.
  The original review counted 37 entries, with 32 under `tools/`.
  Preserve the closed lifecycle, mount, and environment shapes checked by
  `tooling_artifact_policy_devcontainer.py`. Keep import roots out of the child
  validator's environment. The policy import graph's root selection serves a
  separate purpose and verifies module origins for the graph under review.
- The bootstrap qualification workflow's path filters cover each file that its
  pull-request job runs, and each repository file that those files import.
  This includes the scripts and modules that its Nox lanes launch, the Hatch
  build hook, the root files that the source distribution includes, and the
  root marker that the smoke helpers use.
  The filters cover `contracts/fixtures/**` whole, because the smoke helpers
  read fixtures from this tree. The test fails on a job command that it cannot
  parse. Static import analysis also includes helpers that the smoke imports
  only on branches it does not take; the maintainer accepted these triggers.
  The filters do not cover the installed package content: package sources and
  the packaged contract corpus. Normal CI runs the same installed smoke on Linux
  x86-64. The maintainer decided that a change to that content does not start
  the other platforms. The policy validator also reads repository-wide data,
  such as the dev-container files and other workflows. Canonical CI runs that
  validator on every pull request, so those files do not trigger this job.
  `test_issue_1731_bootstrap_trigger.py` checks this coverage.
- The real-curl qualification tests and their helpers live in
  `test_maintained_curl_qualification.py`. The job runs that whole module, so
  the guard accounts for the module and all of its imports. The guard reports a
  job command that selects part of a test module.
- Keep the base-owned PR guards independent of the project environment. The
  body guard runs with `python -I -S` and has a two-file migration bundle with
  exact blob and SHA-256 pins. Keep that bundle intact unless a reviewed
  replacement binds its entire import closure. Preserve read-only permissions,
  disabled checkout credentials, queue event checks, and file-based PR input.
  `GitHubIssueLookup` supplies the token in the HTTPS request header. Keep it
  out of process arguments, reports, and logs. Workflow edits must pass the
  closed YAML reader in `action_policy_yaml.py` and the action-policy checks.

## Shared checker code

- Build the common `argparse` flow on `tools.policy.common`. Reuse
  `PolicyFailure`, `load_exceptions`, `apply_exceptions`, and `failures_to_json`.
  Let each caller supply its evaluator, existing option text, and expected error
  handling. Some callers catch waiver-load failures only. Others also catch
  evaluation failures. Preserve non-waivable failures and each waiver policy.
  Keep special commands, including related-work publication rendering and PR
  policy, on their own boundaries. Use the existing `run_application` once
  where it already owns unexpected failures. Keep expected diagnostics on their
  current streams and keep raw payloads, environments, and child output out of logs.
- Use `raes_contracts.digests` for SHA-256. Share admitted-file hashing where
  read semantics match. Keep bounded reads and inode checks with admission.
  Preserve byte framing, hex and prefixed forms, and JSON encoding options.
  Use `json_serialization` for matching legacy encodings and `canonical` for
  RFC 8785. Keep the shard key, tree identities, and NIST category digest domains.
- Reuse `tools.policy.common` for bounded repository objects and `json_ingress`
  for contract bytes where their behavior matches. Share the copied vocabulary
  loader. SDL lineage also checks containment and names the repository path in
  errors. The JSON artifact router translates decoding failures at its boundary.
  Keep each caller's duplicate-key, root-type, UTF-8, depth, size, and error rules.
  Share exact-key, list-limit, and ID collection operations that emit
  `PolicyFailure`. Preserve each ID check's record type and diagnostic order.
  Keep schema keys, evidence joins, locator rules, and limits with their owners.
- Use source configuration for the ATT&CK, ATLAS, and NIST check flow. Each
  source supplies its published model, reviewed selector and URL constraint,
  extraction and comparison rules, and diagnostics. Keep the STIX, safe YAML,
  and XLSX with defused XML paths. ATT&CK and ATLAS compare upstream bytes.
  NIST compares a digest of extracted categories after raw workbook admission.
  Retain offline defaults and require `--verify-remote` with `--local-input`.
  A refused local input has no network fallback.
- Split large tools at changes in responsibility. Related-work evidence and
  analysis can be separate from publication rendering. Assurance-level and
  document checks can be separate from classification and fulfillment ledgers.
  Authority manifest checks can be separate from tree and documentation checks.
  Keep public evaluator interfaces and result order. The current ADR-015 cap
  is 1,000 lines in `implementations/python/packages`, outside these tools.

## Acquisition, execution, and storage

Share the install flow for Vale, Gitleaks, OSV-Scanner, and Conftest. The caller
supplies artifact ID, version, materializer, legacy path, and selection error
text. Keep OSV's direct file carrier and the other tools' tar.gz carriers.
Keep scanner exit classification and Conftest result validation with their callers.

Reuse `tool_versions`, `tooling_policy_gate` and `check_tooling_artifact_policy`.
They bind the reviewed platform and profile through the artifact lock, admission
policy, selector bindings, development profiles, and schemas under
`implementations/tooling`. Preserve the closed selection reply and cardinality
checks. Keep the validator's fixed arguments and filtered environment. Use
`maintained_client_acquisition` for URL and transfer limits, HTTPS redirects,
private staging, and locked size and byte checks. Keep credentials out of argv.

Use `verified_tool_installation` for archive limits, manifest checks, ownership,
locks, atomic publication, and cache reuse with revalidation. Keep the separate
verified tree and proof sandbox used by Isabelle. Retain `bounded_tool_process`
for native process limits, private diagnostics, and descendant cleanup. The
Temporal CI installer has its own output and caller contract. Preserve it.

## Formal exports and evidence

Reuse `Graph`, `aut`, `ingress`, published profile models, and catalog revision
resolution. Share profile admission and inert export mechanics where the
contracts match. Keep the current projection, label sets, and output limits.
Keep the separate manifest formats, entry points, and single and multi output
layouts. Preserve bounded reads, path and link checks, graph closure validation,
state ordinals, edge order, byte framing, and claim limits.

Keep the abstract
and concrete transition authorities independent. The exporters check their
function identities and AST dependencies. Keep model-specific transitions in
each model and preserve the existing independence checks and diagnostics.
Any shared worklist code must preserve each model's state cap and refusal.

ADR-123 records the maintainer's approval for exporter source digest changes.
The single exporter checks its full source list for drift and publishes
digests for its subject sources. The multi exporter publishes digests for its
full list, including the models, exporter, and public profile module changed
by the follow-up. Its `source_digests` and `source_revision` reflect those
bytes. The single exporter already checks the public profile module for
drift.

The approved difference concerns source identity. Preserve every graph
artifact and its digest. Refer any other observable difference to the maintainer.

Never reuse old hashes for new bytes. Add any approved shared source to the
applicable stability checks and follow its use through the counterexample and
machine-check manifests. Keep historical captures and evidence immutable.

Update live pins according to what they bind. The PR-body workflow's migration
hashes bind immutable historical blobs. The current Isabelle proof evidence
enforces an ordered list of tool source paths, plus exact prover archive
identity and execution posture. Keep its source list in step with the gate's
`PROOF_TOOL_SOURCE_PATHS` and `VALIDATION_SOURCE_PATHS` if the closure changes.

## Scope and verification

Use public imports and keep dependencies acyclic. Preserve package boundaries
and the shrink-only structural ratchet in `tools/policy`. Reuse published schema
models and `raes_schemas.schema_bundle()`. Keep `check_generated_schemas.py`
comparing the same bundle with the authority under `contracts/schemas/`.
Schema, CLI, MCP, HTTP, and runtime behavior changes are outside scope. Avoid a
universal parser, installer class hierarchy, plugin registry, new workflow
authority, or package release changes.

Use existing targeted tests through the public tool, checker, and exporter
interfaces. Change a test only to replace a removed private dependency with
the same behavior check. Compare exact outputs and bytes, and exercise failure
paths and limits. Keep the ADR-014 nox graph and the existing hook and CI gates.
Keep wheel and sdist checks isolated from checkout imports. Full verification
stays in CI.
