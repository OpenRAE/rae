# Shared repository tool infrastructure

Issue: #1731. The issue has no requirement UID. The issue body is the contract.
[ADR-123](adrs/adr-123-shared-repository-tool-infrastructure.md) records the decision.
[The preflight note](issue-1731-tooling-preflight.md) gives the binding guardrails.

This design changes no tool behavior. The exporter manifests record new source
digests, and the maintainer approved this change.

## Existing owners

| Path | Use |
| --- | --- |
| `raes_contracts/digests.py` | SHA-256 owner (ADR-118). |
| `raes_contracts/json_serialization.py` | Sorted `json.dumps` text owner (ADR-118). |
| `raes_contracts/json_pointer.py`, `raes_contracts/timestamps.py` | JSON Pointer token and wall-clock owners (ADR-118). |
| `raes_contracts/operational_logging.py` | `run_application` owns unexpected failures (ADR-116). |
| `tools/policy/common.py` | `PolicyFailure`, waivers, `failures_to_json` and bounded JSON objects. |
| `tools/tooling_policy_gate.py` | Lock selection for each artifact, platform and profile. |
| `tools/maintained_client_acquisition.py` | URL pins, transfer limits and locked byte checks. |
| `tools/verified_tool_installation.py` | Archive limits, manifests, locks and atomic cache publication. |
| `implementations/formal/participant_crossing/graph.py`, `aut.py`, `ingress.py` | Graph type, AUT text and bounded reads. |

Package paths start at `implementations/python/packages/`.

## Architecture

### Components

| Module | Responsibility | Public interface |
| --- | --- | --- |
| `tools/__init__.py` | Puts the RAES package root first on `sys.path` once. | `REPO_ROOT`, `RAES_PACKAGES_ROOT` |
| `tools/direct_launch.py` | Puts the repository root first, then imports `tools`. | Import side effect only. |
| `tools/policy/checker_cli.py` | Options `--repo-root` and `--json`, the waiver step and the failure report. | `add_repo_root_option`, `add_json_option`, `parse`, `apply_repository_waivers`, `report_failures`, `run_failure_check` |
| `tools/policy/record_shape.py` | Exact keys, bounded lists, record IDs, identifiers, text, membership and string lists. | Public functions; the checks append `PolicyFailure` |
| `tools/policy/common.py` | Adds bounded JSON decoding, file digests and tolerant text reads to its repository helpers. | `bounded_integer_parser`, `decode_bounded_json`, `sha256_file`, `read_text_or_none` |
| `tools/verified_tool_installation.py` | Adds the locked single-binary install flow and the installation policy identity. | `ensure_locked_tool`, `legacy_binary_path`, `installation_policy_identity` |
| `tools/vocabulary_snapshots.py` | Snapshot load, metadata and catalog compares, lock selection, URL pins, locked acquisition and the CLI. | `load_source_json`, `field_failures`, `citation_failures`, `closed_catalog_failures`, `tactic_term_failures`, `select_snapshot`, `pinned_url_failure`, `verify_snapshot`, `require_verify_remote`, `run_snapshot_checker` |
| `tools/related_work_comparison/` | Protocol, evidence, analysis and publication modules of the related-work checker. | Imported by `tools/check_related_work_comparison.py` |
| `tools/assurance_policy/` | Levels, classification, fulfillment and document modules of the assurance-policy checker. | Imported by `tools/check_assurance_policy.py` |
| `tools/authority_boundary/` | Manifest, tree and drift modules of the authority-boundary checker. | Imported by `tools/check_authority_boundary.py` |
| `tools/<package>/__init__.py` | The public interface of each split support package for its `check_*.py` module. | Names in `__all__` |
| `participant_crossing/model_export.py` | Profile admission, source identity, independence, graph validation, catalog lookup and common manifest fields. | `admit_profile`, `read_sources`, `check_independence`, `validate_graph`, `profile_catalog`, `profile_manifest_fields`, `executing_source_digests`, `json_line`, `digest` |

Each `tools/check_*.py` module stays the command line and the public surface.
Nox sessions, hooks and workflows keep their current command lines.
A test changes only where it used a private name that this work removed.
The split modules hold cohesive check families. They do not exist only to meet a line count.

### Launch sequence

```mermaid
sequenceDiagram
    participant Caller as nox, CI, hook or test
    participant Script as tools/check_x.py
    participant Launch as tools/direct_launch.py
    participant Pkg as tools/__init__.py
    participant RAES as raes_contracts
    Caller->>Script: python tools/check_x.py
    Script->>Launch: import (__spec__ is None)
    Launch->>Launch: put repository root first
    Launch->>Pkg: import tools
    Pkg->>Pkg: put RAES package root first
    Script->>RAES: import project code
    Caller->>Pkg: python -m tools.x or import tools.x
    Pkg->>Pkg: put RAES package root first
```

### Failure behavior

A shared owner raises the same exception types as the code that it replaces.
Each caller keeps its own expected-error tuple and message prefix.
`run_application` still handles every unexpected failure.
A missing `tools/policy/exceptions.yaml` keeps its current effect for each checker.

## Systems security engineering

| Asset | Protection need |
| --- | --- |
| Import roots | Code loads only from the executing checkout. |
| Locked tool binaries | Bytes match the reviewed lock before use. |
| Vocabulary snapshots | Remote bytes come only from pinned HTTPS sources. |
| Pinned evidence | Digests bind the reviewed sources. |
| PR-body guard | The base-owned bundle runs alone under `python -I -S`. |

| Threat | Control | Boundary | Verification |
| --- | --- | --- | --- |
| A planted module on `PYTHONPATH` or in the working directory replaces project code. | Roots come from `__file__` of the executing file. | Host process | Launch tests by path and by `-m`. |
| A shared installer skips a lock or archive check. | `ensure_locked_tool` calls the existing selection, acquisition and installation owners. | Network to cache | Existing installer and acquisition tests. |
| A shared vocabulary check accepts an unpinned URL or a local input with network fallback. | Each source keeps its URL rule. Acquisition keeps local-input refusal. | Network to checker | Existing vocabulary acquisition tests. |
| A changed tool source keeps an old digest. | Re-record each live capture. Keep historical captures unchanged. | Evidence store | Evidence pin checks in CI. |
| A change to the PR-body guard breaks its pinned bundle. | `check_pr_body.py` and `pr_body_issue_scope.py` do not change. | CI workflow | Workflow digest checks. |
| A shared exporter step weakens model independence. | `check_independence` keeps the allowed imports and messages of each exporter. | Model sources | Existing exporter tests. |
| A selection identity that starts with `-` names a validator option. | The gate passes each identity in `--option=value` form. | Gate to validator process | Shared helper test. |
| A path from repository content or the command line reaches the filesystem unconfined. | `safe_repo_path` confines the path lexically before it resolves links. Operator paths are made absolute without following links. | Host process | Shared helper test; existing installer tests. |

Residual risk: `tools/__init__.py` changes `sys.path` at import time. Any
importer of `tools` receives the RAES package root. This is the current
behavior of the 80 copies.

## Data flows

```mermaid
flowchart LR
    subgraph Host[Host process boundary]
        Launch[P1 Launch and import roots]
        Check[P2 Checker evaluation]
        Install[P3 Locked tool install]
        Vocab[P4 Vocabulary snapshot check]
        Export[P5 Crossing model export]
    end
    Checkout[(D1 Executing checkout)]
    Repo[(D2 Repository data under --repo-root)]
    Lock[(D3 Tooling lock and selectors)]
    Cache[(D4 Verified tool cache)]
    Evidence[(D5 Evidence captures and pins)]
    Net[E1 Pinned HTTPS sources]
    Dev[E2 Developer, nox, CI]
    Dev -- command line --> Launch
    Checkout -- tool and package sources --> Launch
    Launch -- imported modules --> Check
    Repo -- policy, contracts, documents --> Check
    Check -- failures, exit code --> Dev
    Lock -- selection --> Install
    Net -- locked bytes --> Install
    Install -- verified binary --> Cache
    Lock -- source selection --> Vocab
    Net -- snapshot bytes --> Vocab
    Vocab -- failures --> Dev
    Checkout -- model sources and profile --> Export
    Export -- bundle and manifest --> Evidence
```

The network boundary is E1 to P3 and P4. The evidence boundary is P5 to D5.
D1 and D2 are separate: `--repo-root` selects data and never import roots.

## Policy and architecture as code

- Add `tools/__init__.py`, `tools/policy/checker_cli.py`, `raes_contracts/digests.py`
  and `raes_contracts/json_serialization.py` to the Python 3.12 Ruff target table.
  `test_issue_1238_development_container.py` derives that table from the import closure.
- Add `tools/__init__.py`, `tools/direct_launch.py` and `tools/policy/checker_cli.py`
  to `VALIDATION_SOURCE_PATHS`, because the tooling validator now imports them.
- Add a test that scans `tools/`, `noxfile.py`, `implementations/tooling/*.py`
  and `implementations/formal/` for local copies of the ADR-118 primitives.
- Add a test that finds no cross-module private-name import in the same scope.
  The test lists the package internals that the owning package chunks make public:
  #1713, #1715, #1718 and #1725. The maintainer decided this on issue #1731.
- The multi-operation models import their input classes from the public
  `raes_contracts.behavioral_relation_profiles` as `MULTI_INPUT_CLASSES`.
  The single-operation models use the same module for `INPUT_CLASSES`.
- The ADR-117 structural ratchet covers only the packages. Its baselines do not change.
- No action policy, import-linter contract, selector binding or lock changes.

## Evidence pins

| Evidence | Reason | Action |
| --- | --- | --- |
| Runtime-mapping, counterexample corpus and machine-check | Each check rebuilds its evidence from the live sources and commits nothing (#1929). | Run each check on the candidate tree. |
| Specification-coverage and formal captures | Bind the implementation digest of the packages. | No change; their checks pass on the candidate tree. |
| Opacity-proof tool sources | Lists the tool files that the proof replay reads, in order. | Add the new validation sources to the path list. |
| PR-body workflow | Binds historical blobs. | No change. |

## Findings disposition

| Finding | Outcome |
| --- | --- |
| `sys.path` changes in 80 files | ADR-123 §1. |
| Repeated `main` and `parse_args` | `checker_cli` for the failure-report checkers. Tools with their own modes keep their parsers. |
| SHA-256 helpers and `_load_json` copies | ADR-118 owners, `sha256_file`, `bounded_integer_parser` and `decode_bounded_json`. `check_json_artifacts.py` keeps one message for every decode failure. |
| Four installers | `ensure_locked_tool`. OSV keeps its direct carrier and exit classification. Conftest keeps its result validation. |
| Vocabulary checkers | `vocabulary_snapshots`. Each source keeps its extraction, comparison, URL rule and messages. |
| `_exact_keys`, `_record_ids`, `_bounded_list` | `record_shape`. Specification coverage keeps its list and ID checks, because their messages differ. |
| Three large tools | Split by responsibility into `related_work_comparison/`, `assurance_policy/` and `authority_boundary/`. |
| Private-name imports | Public names, and package `__init__` interfaces for the `check_*.py` modules. Eight imports of package internals stay; see the policy-as-code list. |
| Exporters | `model_export.py`. The model files keep their transitions (ADR-123 §4). |

## Verification

Run the targeted tests for each changed tool, checker and exporter.
Compare command output and bytes before and after on the same inputs.
CI runs the full suite, the policy lanes and the evidence pin checks.
