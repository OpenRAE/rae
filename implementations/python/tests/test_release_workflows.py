"""Policy tests for the exact-SHA release verification graph (#1125, GOV-928)."""

from __future__ import annotations

import json
import os
import re
import shutil
import subprocess
from pathlib import Path
from typing import Any

import pytest
import yaml

REPO_ROOT = Path(__file__).resolve().parents[3]
WORKFLOWS = REPO_ROOT / ".github" / "workflows"
CANONICAL_PATH = WORKFLOWS / "canonical-verification.yml"
CI_PATH = WORKFLOWS / "ci.yml"
RELEASE_PATH = WORKFLOWS / "release-please.yml"
RELEASE_CONFIG_PATH = REPO_ROOT / "release-please-config.json"
RACE_MODES = """${{ fromJSON(inputs.race-tests && '["race", "coverage"]' || '["coverage"]') }}"""

LOCAL_CANONICAL_WORKFLOW = "./.github/workflows/canonical-verification.yml"

# The `gh` calls a fresh attachment makes. Each distribution is probed for an
# existing asset, uploaded only when absent, and read back (#1227); the
# evidence set is then uploaded once and each document read back (#1226).
_FRESH_ATTACHMENT_CALLS = [
    "upload",  # wheel
    "download",  # wheel readback
    "upload",  # sdist
    "download",  # sdist readback
    "upload",  # build-inventory.json
    "download",
    "upload",  # release-evidence-index.json
    "download",
]
FULL_SHA_USE = re.compile(r"^[^@]+@[0-9a-f]{40}$")
DIGEST_IMAGE_USE = re.compile(r"^docker://[^\s@]+@sha256:[0-9a-f]{64}$")
DRAFT_RELEASE_STATE = re.compile(r"(?:\bisDraft\b|\.(?:isDraft|draft)\b|-F\s+draft=)")


def _load(path: Path) -> dict[str, Any]:
    payload = yaml.safe_load(path.read_text(encoding="utf-8"))
    assert isinstance(payload, dict)
    # PyYAML follows YAML 1.1 and treats the top-level GitHub key ``on`` as the
    # boolean True. Normalize only that known key after using the safe loader.
    if True in payload and "on" not in payload:
        payload["on"] = payload.pop(True)
    return payload


def _named_step(job: dict[str, Any], name: str) -> dict[str, Any]:
    matches = [step for step in job["steps"] if step.get("name") == name]
    assert len(matches) == 1, f"expected one step named {name!r}, found {len(matches)}"
    return matches[0]


def _uses(workflow: dict[str, Any]) -> list[str]:
    refs: list[str] = []
    for job in workflow["jobs"].values():
        if "uses" in job:
            refs.append(job["uses"])
        refs.extend(step["uses"] for step in job.get("steps", []) if "uses" in step)
    return refs


def _run_pypi_identity_revalidation(
    tmp_path: Path,
    *,
    release_json: str,
    ref_json: str,
    tag_json: str = "",
) -> subprocess.CompletedProcess[str]:
    if shutil.which("bash") is None or shutil.which("jq") is None:
        pytest.skip("the release identity shell policy requires bash and jq")
    script = _named_step(
        _load(RELEASE_PATH)["jobs"]["publish-pypi"],
        "Revalidate release identity immediately before PyPI",
    )["run"]
    gh_stub = tmp_path / "gh"
    gh_stub.write_text(
        """#!/bin/sh
set -eu
case "$1" in
  release)
    printf '%s\n' "$RELEASE_JSON"
    ;;
  api)
    case "$*" in
      */git/ref/tags/*) printf '%s\n' "$REF_JSON" ;;
      */git/tags/*) printf '%s\n' "$TAG_JSON" ;;
      *) echo "unexpected gh api request: $*" >&2; exit 64 ;;
    esac
    ;;
  *) echo "unexpected gh request: $*" >&2; exit 64 ;;
esac
""",
        encoding="utf-8",
    )
    gh_stub.chmod(0o700)
    environment = {
        **os.environ,
        "PATH": f"{tmp_path}{os.pathsep}{os.environ['PATH']}",
        "GH_TOKEN": "test-token",
        "GITHUB_REPOSITORY": "OpenRAE/rae",
        "EXPECTED_SHA": "a" * 40,
        "EXPECTED_TAG": "v3.4.5",
        "EXPECTED_RELEASE_ID": "1234",
        "EXPECTED_DRAFT": "true",
        "RELEASE_JSON": release_json,
        "REF_JSON": ref_json,
        "TAG_JSON": tag_json,
    }
    return subprocess.run(
        ["bash", "-c", script],
        check=False,
        capture_output=True,
        text=True,
        env=environment,
    )


def _run_github_finalization(
    tmp_path: Path,
    *,
    release_states: list[str],
    mismatched_download: bool = False,
    tampered_evidence_readback: bool = False,
    moved_tag: bool = False,
    published_assets: bool = False,
    published_evidence: bool = False,
    conflicting_evidence: bool = False,
    asset_list_fails: bool = False,
    finalization_json: str = '{"id":1234,"tag_name":"v3.4.5","draft":false}',
) -> subprocess.CompletedProcess[str]:
    if shutil.which("bash") is None or shutil.which("jq") is None:
        pytest.skip("the release finalization shell policy requires bash and jq")

    script = _named_step(
        _load(RELEASE_PATH)["jobs"]["publish-github"],
        "Revalidate, attach, and publish the GitHub Release",
    )["run"]
    dist = tmp_path / "dist"
    dist.mkdir()
    (dist / "raes-3.4.5-py3-none-any.whl").write_bytes(b"tested wheel")
    (dist / "raes-3.4.5.tar.gz").write_bytes(b"tested sdist")
    # The finalization step also attaches the release evidence to the durable
    # Release and digest-compares it on readback (#1226).
    evidence = tmp_path / "evidence"
    evidence.mkdir()
    (evidence / "release-evidence-index.json").write_bytes(b'{"schema_version":"raes-release-evidence/v1"}')
    (evidence / "build-inventory.json").write_bytes(b'{"schema_version":"raes-build-inventory/v1"}')

    # The assets the GitHub Release already holds. Uploads land here and
    # downloads are served from here, so "already attached" and "not yet
    # attached" are distinguishable the way they are against the real API.
    release_store = tmp_path / "release-assets"
    release_store.mkdir()
    if published_assets:
        for already in dist.iterdir():
            shutil.copy(already, release_store / already.name)
    if published_evidence or conflicting_evidence:
        for already in evidence.iterdir():
            if conflicting_evidence:
                (release_store / already.name).write_bytes(b"divergent evidence")
            else:
                shutil.copy(already, release_store / already.name)

    state_file = tmp_path / "release-states.jsonl"
    state_file.write_text("\n".join(release_states) + "\n", encoding="utf-8")
    state_counter = tmp_path / "release-state-counter"
    state_counter.write_text("0\n", encoding="utf-8")
    call_log = tmp_path / "gh-calls.log"
    # Created up front so a run that makes no asset call is still readable.
    call_log.write_text("", encoding="utf-8")

    gh_stub = tmp_path / "gh"
    gh_stub.write_text(
        """#!/bin/sh
set -eu
# Like real gh, a repository-scoped call that names no repository falls back
# to the local git checkout, which this job does not have (#1414).
case "${1-}" in
  api) ;;
  *)
    case " $* " in
      *" --repo "*|*" --repo="*|*" -R "*) ;;
      *) git rev-parse --show-toplevel ;;
    esac
    ;;
esac
case "${1-}:${2-}" in
  release:view)
    case "$*" in
      *"--json assets"*)
        if [ "$ASSET_LIST_FAILS" = "1" ]; then
          echo "gh: could not list release assets" >&2
          exit 1
        fi
        ls -1 "$RELEASE_STORE" 2>/dev/null | jq -R . | jq -s '{assets: [.[] | {name: .}]}'
        ;;
      *)
        index="$(cat "$STATE_COUNTER")"
        index=$((index + 1))
        printf '%s\n' "$index" > "$STATE_COUNTER"
        sed -n "${index}p" "$STATE_FILE"
        ;;
    esac
    ;;
  release:upload)
    printf '%s\n' upload >> "$CALL_LOG"
    shift 3
    for uploaded in "$@"; do
      case "$uploaded" in
        --*) ;;
        *)
          if [ -f "$uploaded" ]; then
            cp "$uploaded" "$RELEASE_STORE"/
          fi
          ;;
      esac
    done
    ;;
  release:download)
    printf '%s\n' download >> "$CALL_LOG"
    shift 2
    destination=""
    patterns=""
    while [ "$#" -gt 0 ]; do
      case "$1" in
        --dir) destination="$2"; shift 2 ;;
        --pattern) patterns="$patterns $2"; shift 2 ;;
        *) shift ;;
      esac
    done
    test -n "$destination"
    mkdir -p "$destination"
    # Serve only what the Release actually holds, so a pre-upload existence
    # probe reports absence rather than handing back the local copy.
    served=0
    for pattern in $patterns; do
      if [ -f "$RELEASE_STORE/$pattern" ]; then
        cp "$RELEASE_STORE/$pattern" "$destination"/
        served=1
      fi
    done
    if [ "$served" = "0" ]; then
      echo "release asset not found" >&2
      exit 1
    fi
    if [ "$MISMATCH_DOWNLOAD" = "1" ] && [ -f "$destination/raes-3.4.5-py3-none-any.whl" ]; then
      printf '%s\n' tampered > "$destination/raes-3.4.5-py3-none-any.whl"
    fi
    if [ "$TAMPER_EVIDENCE_READBACK" = "1" ]; then
      # An unmatched glob must not leak a non-zero status out of the stub.
      for served_file in "$destination"/*.json; do
        if [ -f "$served_file" ]; then
          printf '%s\n' tampered > "$served_file"
        fi
      done
    fi
    ;;
  api:*)
    case "$*" in
      */git/ref/tags/*) printf '%s\n' "$REF_JSON" ;;
      */git/tags/*) printf '%s\n' "$TAG_JSON" ;;
      *)
        printf '%s\n' patch >> "$CALL_LOG"
        printf '%s\n' "$FINALIZATION_JSON"
        ;;
    esac
    ;;
  *)
    echo "unexpected gh request: $*" >&2
    exit 64
    ;;
esac
""",
        encoding="utf-8",
    )
    gh_stub.chmod(0o700)

    # The finalization job holds `contents: write` and checks out nothing, so
    # it must not shell out to git at all (#1227). A stub that always fails
    # turns any reintroduced git call into a test failure.
    git_stub = tmp_path / "git"
    git_stub.write_text(
        """#!/bin/sh
echo "the credentialed publisher must not invoke git: $*" >&2
exit 64
""",
        encoding="utf-8",
    )
    git_stub.chmod(0o700)

    environment = {
        **os.environ,
        "PATH": f"{tmp_path}{os.pathsep}{os.environ['PATH']}",
        "GH_TOKEN": "test-token",
        "GITHUB_REPOSITORY": "OpenRAE/rae",
        "RUNNER_TEMP": str(tmp_path),
        "EXPECTED_SHA": "a" * 40,
        "EXPECTED_TAG": "v3.4.5",
        "EXPECTED_RELEASE_ID": "1234",
        "EXPECTED_DRAFT": "true",
        "WHEEL_NAME": "raes-3.4.5-py3-none-any.whl",
        "SDIST_NAME": "raes-3.4.5.tar.gz",
        # The tag now resolves over the API rather than from a working tree.
        "REF_JSON": json.dumps(
            {
                "ref": "refs/tags/v3.4.5",
                "object": {"type": "commit", "sha": ("c" if moved_tag else "a") * 40},
            }
        ),
        "TAG_JSON": "",
        "STATE_FILE": str(state_file),
        "STATE_COUNTER": str(state_counter),
        "CALL_LOG": str(call_log),
        "TEST_DIST_SOURCE": str(dist),
        "TEST_EVIDENCE_SOURCE": str(evidence),
        "RELEASE_STORE": str(release_store),
        "ASSET_LIST_FAILS": "1" if asset_list_fails else "0",
        "MISMATCH_DOWNLOAD": "1" if mismatched_download else "0",
        "TAMPER_EVIDENCE_READBACK": "1" if tampered_evidence_readback else "0",
        "FINALIZATION_JSON": finalization_json,
    }
    return subprocess.run(
        ["bash", "-c", script],
        check=False,
        capture_output=True,
        text=True,
        cwd=tmp_path,
        env=environment,
    )


def test_canonical_verifier_requires_and_checks_out_an_exact_commit_sha() -> None:
    workflow = _load(CANONICAL_PATH)
    inputs = workflow["on"]["workflow_call"]["inputs"]
    assert inputs["ref"]["required"] is True
    assert inputs["ref"]["type"] == "string"
    assert workflow["permissions"] == {"contents": "read"}

    job = workflow["jobs"]["checks"]
    checkout = job["steps"][0]
    assert checkout["with"]["fetch-depth"] == 0
    assert checkout["with"]["ref"] == "${{ inputs.ref }}"

    binding = _named_step(job, "Bind verification to the exact commit and resolve policy base")
    script = binding["run"]
    assert "^[0-9a-f]{40}$" in script
    assert 'actual_sha="$(git rev-parse HEAD)"' in script
    assert '"${actual_sha}" != "${EXPECTED_SHA}"' in script
    assert 'git cat-file -e "${base_sha}^{commit}"' in script
    assert 'git rev-parse "${EXPECTED_SHA}^"' in script


def test_canonical_verifier_preserves_proof_install_and_full_verify_graph() -> None:
    workflow = _load(CANONICAL_PATH)
    # The monolithic verify job is now distributed across deterministic shards and
    # parallel lanes (#935); the reusable graph remains the single full-gate owner.
    assert set(workflow["jobs"]) == {
        "trust-ref",
        "proof-archive",
        "go-proof-build",
        "generic-tool-local-inputs",
        "test-shard",
        "integration",
        "checks",
        "proof",
        "model-check",
        "go-model-check",
        "go-proof",
        "coverage-reduce",
        "go-test",
        "go",
        "go-regression",
        "go-architecture",
        "native-graph",
        "sdl-candidate",
        "governance-parity",
        "native-research-capture",
        "parity-corpus",
        "parity-inputs",
        "sonar",
        "gate",
    }

    # Deterministic concurrent shards of the default-marker suite.
    shard = workflow["jobs"]["test-shard"]
    assert shard["strategy"]["matrix"]["shard"] == list(range(int(workflow["env"]["RAES_CI_SHARD_COUNT"])))
    assert workflow["env"]["RAES_CI_SHARD_COUNT"] == "8"
    assert shard["strategy"]["fail-fast"] is False
    shard_run = _named_step(shard, "Run deterministic test shard")
    assert "nox -f noxfile.py -s verify-shard" in shard_run["run"]
    assert shard_run["env"]["RAES_SHARD_INDEX"] == "${{ matrix.shard }}"
    assert shard_run["env"]["RAES_SHARD_COUNT"] == "${{ env.RAES_CI_SHARD_COUNT }}"

    # The proof-bearing lane stays on Ubuntu 22.04 with the Bubblewrap sandbox.
    proof = workflow["jobs"]["proof"]
    assert proof["needs"] == "generic-tool-local-inputs"
    assert proof["runs-on"] == "ubuntu-22.04"
    step_names = [step.get("name") for step in proof["steps"]]
    assert "Install proof sandbox" in step_names
    assert "Admit the carried Isabelle archive with egress denied" in step_names
    assert step_names.index("Install proof sandbox") < step_names.index(
        "Admit the carried Isabelle archive with egress denied"
    )
    assert not any(str(step.get("uses", "")).startswith("actions/cache/") for step in proof["steps"])

    # Only the proof-archive job writes the Actions cache. It checks out the
    # triggering commit, never a caller-selected ref, so code under verification
    # cannot write the cache (#1836).
    archive = workflow["jobs"]["proof-archive"]
    checkout = next(step for step in archive["steps"] if str(step.get("uses", "")).startswith("actions/checkout@"))
    assert "ref" not in checkout.get("with", {})
    cache_writers = {
        name
        for name, job in workflow["jobs"].items()
        for step in job.get("steps", [])
        if str(step.get("uses", "")).startswith(("actions/cache@", "actions/cache/save@"))
    }
    assert cache_writers == {"proof-archive"}
    assert workflow["jobs"]["generic-tool-local-inputs"]["needs"] == "proof-archive"

    carrier = _named_step(
        workflow["jobs"]["generic-tool-local-inputs"], "Fetch the locked proof archive with the qualified client"
    )
    assert "fetch-inputs" in carrier["run"]
    assert "proof-ubuntu-22.04-x86_64 .canonical-tool-inputs --artifact-id isabelle" in carrier["run"]
    assert "--locator-ref official-isabelle-release" in carrier["run"]
    assert "official-isabelle-cambridge-mirror" not in carrier["run"]
    acquire = _named_step(proof, "Admit the carried Isabelle archive with egress denied")["run"]
    assert acquire.startswith("bwrap --dev-bind / / --unshare-net --die-with-parent ")
    assert "implementations/tooling/python/.venv/bin/python -m tools.isabelle_tool acquire" in acquire
    assert "--local-input .canonical-tool-inputs/archives/isabelle/Isabelle2025-2_linux.tar.gz" in acquire
    replay = _named_step(proof, "Replay the pinned participant-opacity proof")["run"]
    assert "nox -f noxfile.py -s participant-opacity-proof" in replay
    harness = _named_step(proof, "Qualify proof-input installation slices")["run"]
    assert "nox -f noxfile.py -s proof-input-qualification -- --real-installation" in harness
    assert "--output proof-input-qualification.json" in harness
    assert step_names.index("Qualify proof-input installation slices") < step_names.index(
        "Retain proof-input installation results"
    )
    evidence = _named_step(proof, "Retain proof-input installation results")
    assert evidence["with"]["path"] == "proof-input-qualification.json"
    assert evidence["with"]["if-no-files-found"] == "error"
    sandbox = _named_step(proof, "Install proof sandbox")["run"]
    assert "bubblewrap fontconfig fonts-dejavu-core" in sandbox
    assert "fc-list" in sandbox
    assert "test -d /etc/fonts" in sandbox
    assert "test -d /usr/share/fonts" in sandbox

    go_proof = workflow["jobs"]["go-proof"]
    reference = _named_step(go_proof, "Install the frozen Python capture reference environment")
    assert reference["run"] == "uv sync --project implementations/python --frozen --no-default-groups"
    go_replay = _named_step(go_proof, "Replay the locked Isabelle proof and qualify Go proof input")
    assert go_replay["env"]["RAES_CAPTURE_REFERENCE_PYTHON"] == (
        "${{ github.workspace }}/implementations/python/.venv/bin/python"
    )
    assert 'test -x "${RAES_CAPTURE_REFERENCE_PYTHON}"' in go_replay["run"]
    assert "RAES_REQUIRE_GO_CAPTURE_REPLAY=1" in go_replay["run"]

    # Coverage is combined once after shard completeness and real recorder execution.
    reduce = workflow["jobs"]["coverage-reduce"]
    assert reduce["needs"] == ["test-shard", "integration", "parity-corpus"]
    assert "needs.test-shard.result == 'success'" in reduce["if"]
    assert "needs.integration.result == 'success'" in reduce["if"]
    recorder_coverage = _named_step(reduce, "Receive recorder coverage data")
    assert recorder_coverage["with"]["name"] == "coverage-parity-${{ inputs.ref }}"
    reduce_run = _named_step(reduce, "Prove completeness and combine coverage")["run"]
    assert "nox -f noxfile.py -s verify-coverage-reduce" in reduce_run
    coverage = _named_step(reduce, "Upload combined coverage report")
    assert coverage["if"] == "always()"
    assert coverage["with"]["path"].splitlines() == [
        "implementations/python/coverage.xml",
        "implementations/python/coverage.json",
    ]

    # The full gate is an explicit fail-closed aggregate that distinguishes skips.
    gate = workflow["jobs"]["gate"]
    assert gate["if"] == "always()"
    assert set(gate["needs"]) == {
        "test-shard",
        "integration",
        "checks",
        "proof",
        "model-check",
        "go-proof",
        "go-model-check",
        "coverage-reduce",
        "go-test",
        "go",
        "go-regression",
        "go-architecture",
        "native-graph",
        "sdl-candidate",
        "governance-parity",
        "native-research-capture",
        "parity-corpus",
    }


def test_go_model_check_prepares_the_frozen_python_reference() -> None:
    job = _load(CANONICAL_PATH)["jobs"]["go-model-check"]
    prepare = _named_step(job, "Prepare the locked Python verification environment")
    compare = _named_step(job, "Compare Go and Python model-tool decisions")
    assert job["steps"].index(prepare) < job["steps"].index(compare)
    assert "uv sync --project implementations/tooling/python --frozen --no-default-groups" in prepare["run"]
    assert "uv sync --project implementations/python --frozen --all-extras" in prepare["run"]
    assert 'mcrl2 acquire --local-input "${archive}"' in compare["run"]
    assert "uv run --offline --no-sync --project implementations/python --frozen python -" in compare["run"]


def test_go_research_capture_action_uploads_a_replayed_candidate() -> None:
    action_dir = REPO_ROOT / ".github" / "actions" / "research-capture"
    action = _load(action_dir / "action.yml")
    assert action["runs"]["using"] == "composite"
    capture, upload = action["runs"]["steps"]
    assert capture["run"] == 'bash "${GITHUB_ACTION_PATH}/candidate.sh"'
    script = (action_dir / "candidate.sh").read_text(encoding="utf-8")
    assert "rev-parse --verify HEAD" in script
    assert '"${CAPTURE_TOOL_SHA256}"' in script
    assert 'candidate "${FAMILY}"' in script
    assert "capture-inventory.json" in script
    assert upload["with"]["path"] == "${{ steps.capture.outputs.directory }}"
    assert upload["with"]["if-no-files-found"] == "error"
    assert action["outputs"]["artifact-digest"]["value"] == "${{ steps.upload.outputs.artifact-digest }}"
    assert action["outputs"]["inventory-sha256"]["value"] == "${{ steps.capture.outputs.inventory-sha256 }}"

    job = _load(CANONICAL_PATH)["jobs"]["go-proof"]
    stage_fixture = _named_step(job, "Replay and stage a fixture with the research capture action script")
    upload_fixture = _named_step(job, "Upload the replayed research capture fixture")
    assert stage_fixture["run"] == "bash .github/actions/research-capture/candidate.sh"
    # The version 1 fixture omits the optional version 2 tool and data handoff.
    optional_replay_inputs = {
        "OBSERVER",
        "OBSERVER_SHA256",
        "SOLVER",
        "SOLVER_SHA256",
        "REPLAY_INPUTS",
        "REPLAY_INPUTS_SHA256",
    }
    assert set(stage_fixture["env"]) == set(capture["env"]) - optional_replay_inputs
    assert upload_fixture["uses"] == upload["uses"]
    assert upload_fixture["with"]["path"] == "${{ steps.stage-capture-fixture.outputs.directory }}"


def test_ci_uses_the_same_canonical_verifier_for_github_sha() -> None:
    workflow = _load(CI_PATH)
    assert workflow["permissions"] == {"contents": "read"}
    assert workflow["on"]["push"]["branches"] == ["main", "dev", "go-cutover"]
    assert workflow["on"]["pull_request"]["branches"] == ["main", "dev", "go-cutover"]
    assert "continue-on-error" not in workflow["jobs"]["supply-chain"]
    canonical = workflow["jobs"]["canonical"]
    assert canonical["uses"] == LOCAL_CANONICAL_WORKFLOW
    assert canonical["with"]["ref"] == "${{ github.sha }}"
    assert "github.event.pull_request.base.sha" in canonical["with"]["base-rev"]
    assert canonical["with"]["requirement-branch"] == (
        "${{ needs.queued-pull-request.outputs.head-ref || github.head_ref || github.ref_name }}"
    )
    assert canonical["with"]["sonar-enabled"] is True
    assert canonical["secrets"]["sonar_token"] == "${{ secrets.SONAR_TOKEN }}"  # noqa: S105

    # dev/main branch protection requires the `verify` and `sonar` contexts. Both
    # are now decoupled joins over the reusable graph's outcomes (#935).
    verify = workflow["jobs"]["verify"]
    assert verify["needs"] == ["canonical", "runtime-supervision"]
    assert verify["if"] == "always()"
    verify_join = _named_step(verify, "Preserve the required canonical verification status")
    assert verify_join["env"]["GATE_OUTCOME"] == "${{ needs.canonical.outputs.gate-outcome }}"
    assert '"${GATE_OUTCOME}" != "success"' in verify_join["run"]

    sonar = workflow["jobs"]["sonar"]
    assert sonar["needs"] == "canonical"
    assert sonar["if"] == "always()"
    sonar_join = _named_step(sonar, "Preserve the required SonarCloud quality-gate status")
    assert sonar_join["env"]["SONAR_OUTCOME"] == "${{ needs.canonical.outputs.sonar-outcome }}"

    # The quality gate itself runs inside the reusable graph, trust-gated there so
    # the token is never exposed to fork or Dependabot contexts.
    reusable_sonar = _load(CANONICAL_PATH)["jobs"]["sonar"]
    assert "inputs.sonar-enabled" in reusable_sonar["if"]
    assert "github.event.pull_request.head.repo.full_name == github.repository" in reusable_sonar["if"]
    assert "github.actor != 'dependabot[bot]'" in reusable_sonar["if"]
    assert reusable_sonar["needs"] == ["coverage-reduce", "go"]

    # CPython 3.14 is the only supported interpreter. The canonical graph runs the
    # full suite on it, so this job only checks the runtime and the clean
    # distribution (#1672).
    distribution = workflow["jobs"]["distribution"]
    assert distribution["name"] == "CPython 3.14 compatibility"
    assert "strategy" not in distribution
    assert distribution["env"] == {
        "UV_PYTHON": "3.14.7",
        "RAES_EXPECTED_PYTHON": "3.14",
        "RAES_PYTHON_CLOSURE_PROFILE": "public-linux-x86_64-cp314-all-extras",
        "RAES_PYTHON_COMPATIBILITY_SMOKE_ONLY": "1",
    }
    compatibility = _named_step(distribution, "Test exact interpreter and clean distribution")
    assert "nox -f noxfile.py -s python-compatibility" in compatibility["run"]


@pytest.mark.integration
@pytest.mark.parametrize(
    ("required", "outcome", "exit_code"),
    [
        ("true", "success", 0),
        ("true", "", 1),  # required but no verdict: scanner setup failed -> fail closed
        ("true", "failure", 1),  # quality gate red
        ("false", "", 0),  # fork / Dependabot: intentionally skipped
        ("false", "failure", 1),  # defensive: a recorded failure still fails
    ],
)
def test_sonar_join_requires_a_verdict_when_analysis_is_required(
    tmp_path: Path,
    required: str,
    outcome: str,
    exit_code: int,
) -> None:
    if shutil.which("bash") is None:
        pytest.skip("the sonar join gate requires bash")
    step = _named_step(_load(CI_PATH)["jobs"]["sonar"], "Preserve the required SonarCloud quality-gate status")
    completed = subprocess.run(
        ["bash", "-c", step["run"]],
        check=False,
        capture_output=True,
        text=True,
        env={**os.environ, "SONAR_REQUIRED": required, "SONAR_OUTCOME": outcome},
    )
    assert completed.returncode == exit_code, completed.stderr


@pytest.mark.integration
@pytest.mark.parametrize("producer", [None, "GATE_OUTCOME", "EXECUTION_OUTCOME"])
@pytest.mark.parametrize("outcome", ["failure", "cancelled", "skipped", ""])
def test_verify_join_requires_every_producer(producer: str | None, outcome: str) -> None:
    if shutil.which("bash") is None:
        pytest.skip("the verify join requires bash")
    step = _named_step(_load(CI_PATH)["jobs"]["verify"], "Preserve the required canonical verification status")
    outcomes = dict.fromkeys(step["env"], "success")
    if producer is not None:
        outcomes[producer] = outcome
    completed = subprocess.run(["bash", "-c", step["run"]], check=False, env={**os.environ, **outcomes})
    assert completed.returncode == (0 if producer is None else 1)


def test_release_resolves_and_verifies_one_immutable_release_commit() -> None:
    workflow = _load(RELEASE_PATH)
    jobs = workflow["jobs"]
    release_config = _load(RELEASE_CONFIG_PATH)
    assert release_config["draft"] is True
    assert release_config["force-tag-creation"] is True
    assert jobs["release-please"]["outputs"]["sha"] == "${{ steps.rp.outputs.sha }}"

    resolve = jobs["resolve-release"]
    assert resolve["needs"] == "release-please"
    assert "github.event_name == 'push'" in resolve["if"]
    assert "github.event_name == 'workflow_dispatch'" in resolve["if"]
    assert "github.ref == 'refs/heads/main'" in resolve["if"]
    assert "needs.release-please.result == 'success'" in resolve["if"]
    assert "needs.release-please.outputs.release_created == 'true'" in resolve["if"]
    assert resolve["permissions"] == {"contents": "write"}
    resolution = _named_step(resolve, "Resolve and bind the immutable release commit")["run"]
    assert 'if [ "${EVENT_NAME}" = "workflow_dispatch" ]' in resolution
    assert 'tag="${INPUT_TAG}"' in resolution
    assert 'expected_sha="${RELEASE_PLEASE_SHA}"' in resolution
    assert 'tag_sha="$(git rev-parse --verify "${tag}^{commit}")"' in resolution
    assert '"${tag_sha}" != "${expected_sha}"' in resolution
    assert 'git merge-base --is-ancestor "${tag_sha}" origin/main' in resolution
    assert '"${release_is_draft}" != "true"' in resolution
    assert "release_sha=${tag_sha}" in resolution
    assert "release_id=${release_id}" in resolution
    assert "release_is_draft=${release_is_draft}" in resolution

    verify = jobs["verify-release"]
    assert verify["needs"] == "resolve-release"
    assert verify["uses"] == LOCAL_CANONICAL_WORKFLOW
    assert verify["with"]["ref"] == "${{ needs.resolve-release.outputs.release_sha }}"
    assert verify["with"]["base-rev"] == "${{ needs.resolve-release.outputs.base_sha }}"


def test_python_release_notes_do_not_make_docs_or_maintenance_releasable() -> None:
    """Python's default visible ``docs`` section can propose a patch release.

    Release Please skips a release PR when the generated notes contain no
    visible section. Keep release-bearing types visible and hide repository-only
    types explicitly. The action pin binds this policy to the engine version
    exercised by the issue-684 behavior probe; changing engines requires a new
    eligibility check, not just a configuration-shape check.
    """

    release_job = _load(RELEASE_PATH)["jobs"]["release-please"]
    assert next(step for step in release_job["steps"] if step.get("id") == "rp")["uses"] == (
        "googleapis/release-please-action@45996ed1f6d02564a971a2fa1b5860e934307cf7"
    )
    package = _load(RELEASE_CONFIG_PATH)["packages"]["."]
    assert package["release-type"] == "python"
    sections = package["changelog-sections"]
    visibility = {section["type"]: section.get("hidden", False) for section in sections}
    assert len(visibility) == len(sections)
    assert visibility == {
        "feat": False,
        "fix": False,
        "perf": False,
        "deps": False,
        "revert": False,
        "docs": True,
        "style": True,
        "chore": True,
        "refactor": True,
        "test": True,
        "build": True,
        "ci": True,
    }


def test_release_pr_uses_tested_ancestry_adapter_and_matching_engine() -> None:
    workflow = _load(RELEASE_PATH)
    jobs = workflow["jobs"]
    release_job = jobs["release-please"]
    assert release_job["needs"] == "release-classification"
    assert release_job["if"] == "github.event_name == 'push'"
    action = next(step for step in release_job["steps"] if step.get("id") == "rp")
    assert action["with"]["skip-github-pull-request"] is True
    adapter = _named_step(release_job, "Maintain release PR from the complete ancestry range")
    assert adapter["if"] == "steps.rp.outputs.release_created != 'true'"
    assert adapter["run"] == "node implementations/tooling/release-please/run.cjs"
    assert jobs["release-classification"]["uses"] == "./.github/workflows/release-classification.yml"
    classification = _load(WORKFLOWS / "release-classification.yml")
    assert classification["permissions"] == {"contents": "read"}
    assert "pull_request" in classification["on"]
    assert "pull_request" not in workflow["on"]
    checks = classification["jobs"]["release-classification"]
    assert workflow["permissions"] == {"contents": "read"}
    assert "permissions" not in checks
    assert checks["steps"][-1]["run"] == "npm test --prefix implementations/tooling/release-please"
    for job in (checks, release_job):
        assert any("npm ci" in step.get("run", "") and "--ignore-scripts" in step["run"] for step in job["steps"])
    tooling = REPO_ROOT / "implementations/tooling/release-please"
    package = json.loads((tooling / "package.json").read_text())
    lock = json.loads((tooling / "package-lock.json").read_text())
    assert package["dependencies"] == {"release-please": "17.6.0"}
    assert lock["packages"]["node_modules/release-please"]["version"] == "17.6.0"


def test_every_shell_draft_release_inspection_has_push_capable_token() -> None:
    workflow = _load(RELEASE_PATH)
    assert workflow["permissions"] == {"contents": "read"}

    draft_inspection_jobs = {
        name
        for name, job in workflow["jobs"].items()
        if any(DRAFT_RELEASE_STATE.search(step.get("run", "")) for step in job.get("steps", []))
    }
    assert draft_inspection_jobs
    insufficient_permissions = {
        name
        for name in draft_inspection_jobs
        if workflow["jobs"][name].get("permissions", {}).get("contents") != "write"
    }
    assert not insufficient_permissions, (
        f"draft GitHub Releases require push-capable contents permission: {sorted(insufficient_permissions)}"
    )

    for name, job in workflow["jobs"].items():
        if job.get("permissions", {}).get("contents") != "write":
            continue
        for step in job.get("steps", []):
            if step.get("uses", "").startswith("actions/checkout@"):
                assert step.get("with", {}).get("persist-credentials") is False, (
                    f"{name} must not persist its write-scoped checkout credential"
                )


def test_release_builds_and_smokes_the_verified_sha_before_publish() -> None:
    workflow = _load(RELEASE_PATH)
    jobs = workflow["jobs"]
    build = jobs["build-release"]
    assert set(build["needs"]) == {"resolve-release", "verify-release"}
    assert "needs.verify-release.result == 'success'" in build["if"]
    assert build["permissions"] == {"contents": "read"}

    checkout = build["steps"][0]
    assert checkout["with"]["ref"] == "${{ needs.resolve-release.outputs.release_sha }}"
    binding = _named_step(build, "Reconfirm the exact verified release checkout")["run"]
    assert 'actual_sha="$(git rev-parse HEAD)"' in binding
    assert '"${actual_sha}" != "${EXPECTED_SHA}"' in binding

    names = [step.get("name") for step in build["steps"]]
    corpus_index = names.index("Verify the contract corpus is bundled in both distributions (#537)")
    wheel_smoke_index = names.index("Smoke-test the installed release wheel (#537)")
    sdist_smoke_index = names.index("Smoke-test the installed release sdist (#537)")
    upload_index = names.index("Upload the tested release distributions")
    assert corpus_index < wheel_smoke_index < sdist_smoke_index < upload_index

    corpus = build["steps"][corpus_index]["run"]
    assert "tarfile.open(sdists[0]" in corpus
    assert "sdist is missing corpus payload" in corpus

    build_script = _named_step(build, "Build constrained release distributions")["run"]
    assert "tools.python_closure build" in build_script
    assert "--profile public-linux-x86_64-cp314-all-extras" in build_script
    assert "uv build" not in build_script

    for smoke_index, distribution in ((wheel_smoke_index, "wheel"), (sdist_smoke_index, "sdist")):
        smoke = build["steps"][smoke_index]["run"]
        assert "tools.python_closure smoke" in smoke
        assert "--wheelhouse" in smoke
        assert "--offline" in smoke
        assert "uv pip install" not in smoke
        assert (
            'source "${GITHUB_WORKSPACE}/trusted-release/implementations/tooling/release-please/python-smoke-sandbox.sh"'
            in smoke
        )
        assert 'run_release_python_smoke "${SMOKE_VENV}/bin/raes"' in smoke
        assert 'run_release_python_smoke "${SMOKE_VENV}/bin/python"' in smoke
        assert "conformance backend --profile provisioning-only" in smoke
        assert 'installed_version = version("raes")' in smoke
        assert 'installed_version != os.environ["EXPECTED_VERSION"]' in smoke
        assert 'report.get("passed") is not True' in smoke
        assert 'not report.get("cases")' in smoke
        assert f"installed release {distribution}" in smoke


def test_publication_is_split_retry_safe_and_finalizes_the_same_release() -> None:
    workflow = _load(RELEASE_PATH)
    jobs = workflow["jobs"]
    publish_pypi = jobs["publish-pypi"]
    assert set(publish_pypi["needs"]) == {
        "resolve-release",
        "verify-release",
        "build-release",
        # Absent or rejected evidence must block the handoff, so admission is a
        # predecessor of publication rather than an optional report (#1226).
        "admit-release",
    }
    assert "needs.verify-release.result == 'success'" in publish_pypi["if"]
    assert "needs.build-release.result == 'success'" in publish_pypi["if"]
    assert "github.ref == 'refs/heads/main'" in publish_pypi["if"]
    assert publish_pypi["environment"] == "pypi"
    assert publish_pypi["permissions"] == {"contents": "write", "id-token": "write"}

    # OIDC is held by exactly two reviewed boundaries: the publisher, and the
    # signer. They are separate jobs so an attestation credential never carries
    # publication capability, and vice versa (#1226).
    oidc_jobs = {name for name, job in jobs.items() if job.get("permissions", {}).get("id-token") == "write"}
    assert oidc_jobs == {"publish-pypi", "attest-release"}

    for name, job in jobs.items():
        if name == "publish-pypi":
            continue
        assert job.get("environment") != "pypi"

    attest = jobs["attest-release"]
    assert attest["permissions"] == {
        "contents": "read",
        "id-token": "write",
        "attestations": "write",
    }
    assert attest.get("environment") is None
    # A protected script launched inside a candidate checkout can still import
    # or execute candidate code, so the signer checks out nothing.
    assert all(not step.get("uses", "").startswith("actions/checkout@") for step in attest["steps"])
    # Only the signer may write attestations.
    assert {name for name, job in jobs.items() if job.get("permissions", {}).get("attestations") == "write"} == {
        "attest-release"
    }

    upload = _named_step(jobs["build-release"], "Upload the tested release distributions")
    pypi_download = _named_step(publish_pypi, "Download the tested release distributions")
    assert upload["with"]["name"] == pypi_download["with"]["name"]
    assert pypi_download["with"]["path"] == "dist/"
    pypi_names = [step.get("name") for step in publish_pypi["steps"]]
    revalidate_index = pypi_names.index("Revalidate release identity immediately before PyPI")
    publish_index = pypi_names.index("Publish to PyPI (OIDC trusted publishing)")
    # Nothing but the read-only destination reconciliation may sit between
    # identity revalidation and the upload, so no unvetted work can intervene
    # once the release identity has been proven (#1227).
    assert pypi_names[revalidate_index + 1 : publish_index] == ["Reconcile the PyPI destination"]
    assert all(not step.get("uses", "").startswith("actions/checkout@") for step in publish_pypi["steps"])
    revalidation = publish_pypi["steps"][revalidate_index]
    assert revalidation["env"] == {
        "GH_TOKEN": "${{ github.token }}",
        "EXPECTED_SHA": "${{ needs.resolve-release.outputs.release_sha }}",
        "EXPECTED_TAG": "${{ needs.resolve-release.outputs.tag }}",
        "EXPECTED_RELEASE_ID": "${{ needs.resolve-release.outputs.release_id }}",
        "EXPECTED_DRAFT": "${{ needs.resolve-release.outputs.release_is_draft }}",
    }
    revalidation_script = revalidation["run"]
    assert 'gh release view "${EXPECTED_TAG}"' in revalidation_script
    assert '"${current_release_id}" != "${EXPECTED_RELEASE_ID}"' in revalidation_script
    assert '"${current_draft}" != "${EXPECTED_DRAFT}"' in revalidation_script
    assert '"${current_ref}" != "refs/tags/${EXPECTED_TAG}"' in revalidation_script
    assert 'while [ "${current_type}" = "tag" ]' in revalidation_script
    assert '"${current_sha}" != "${EXPECTED_SHA}"' in revalidation_script

    publish_github = jobs["publish-github"]
    assert set(publish_github["needs"]) == {
        "resolve-release",
        "verify-release",
        "build-release",
        "admit-release",
        "publish-pypi",
    }
    assert "needs.publish-pypi.result == 'success'" in publish_github["if"]
    assert "github.ref == 'refs/heads/main'" in publish_github["if"]
    assert publish_github["permissions"] == {"contents": "write"}
    github_download = _named_step(publish_github, "Download the tested release distributions")
    assert github_download["with"]["name"] == upload["with"]["name"]
    finalization = _named_step(publish_github, "Revalidate, attach, and publish the GitHub Release")["run"]
    assert '"${current_release_id}" != "${EXPECTED_RELEASE_ID}"' in finalization
    assert '"${current_tag_sha}" != "${EXPECTED_SHA}"' in finalization
    assert finalization.index("gh release upload") < finalization.index("prepublish_json")
    assert finalization.index("prepublish_json") < finalization.index("--method PATCH")
    assert '"repos/${GITHUB_REPOSITORY}/releases/${EXPECTED_RELEASE_ID}"' in finalization
    assert "-F draft=false" in finalization
    assert "Already-public Release assets do not match the tested distributions" in finalization
    assert 'gh release download "${EXPECTED_TAG}"' in finalization
    # The retry proves the already-public assets against the admitted names,
    # not against whatever a glob selected from the artifact (#1227).
    assert 'cmp -s "${wheel}" "${retry_dir}/${WHEEL_NAME}"' in finalization
    assert 'cmp -s "${sdist}" "${retry_dir}/${SDIST_NAME}"' in finalization

    sync = jobs["sync-dev"]
    assert set(sync["needs"]) == {"release-please", "publish-github"}
    assert "needs.publish-github.result == 'success'" in sync["if"]
    assert "github.ref == 'refs/heads/main'" in sync["if"]


@pytest.mark.integration
def test_pre_pypi_identity_revalidation_dereferences_annotated_tag(tmp_path: Path) -> None:
    result = _run_pypi_identity_revalidation(
        tmp_path,
        release_json='{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}',
        ref_json='{"ref":"refs/tags/v3.4.5","object":{"type":"tag","sha":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}}',
        tag_json='{"object":{"type":"commit","sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}',
    )

    assert result.returncode == 0, result.stderr
    assert "Revalidated Release 1234, v3.4.5" in result.stdout


@pytest.mark.integration
def test_pre_pypi_identity_revalidation_rejects_replaced_release(tmp_path: Path) -> None:
    result = _run_pypi_identity_revalidation(
        tmp_path,
        release_json='{"databaseId":9999,"isDraft":true,"tagName":"v3.4.5"}',
        ref_json='{"ref":"refs/tags/v3.4.5","object":{"type":"commit","sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}',
    )

    assert result.returncode != 0
    assert "Release object changed: expected id 1234, got 9999" in result.stderr


@pytest.mark.integration
def test_pre_pypi_identity_revalidation_rejects_moved_tag(tmp_path: Path) -> None:
    result = _run_pypi_identity_revalidation(
        tmp_path,
        release_json='{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}',
        ref_json='{"ref":"refs/tags/v3.4.5","object":{"type":"commit","sha":"cccccccccccccccccccccccccccccccccccccccc"}}',
    )

    assert result.returncode != 0
    assert f"Release tag moved: expected {'a' * 40}, got {'c' * 40}" in result.stderr


@pytest.mark.integration
def test_github_finalization_revalidates_release_object_after_attachment(tmp_path: Path) -> None:
    result = _run_github_finalization(
        tmp_path,
        release_states=[
            '{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}',
            '{"databaseId":9999,"isDraft":true,"tagName":"v3.4.5"}',
        ],
    )

    assert result.returncode != 0
    assert "Release identity changed during attachment; refusing public finalization" in result.stderr
    # Attachment and evidence retention complete, then the re-read of the
    # Release object rejects the identity change before public finalization.
    assert (tmp_path / "gh-calls.log").read_text(encoding="utf-8").splitlines() == _FRESH_ATTACHMENT_CALLS


@pytest.mark.integration
def test_github_finalization_rejects_moved_tag_before_attachment(tmp_path: Path) -> None:
    result = _run_github_finalization(
        tmp_path,
        release_states=['{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}'],
        moved_tag=True,
    )

    assert result.returncode != 0
    assert f"Release tag moved: expected {'a' * 40}, got {'c' * 40}" in result.stderr
    assert (tmp_path / "gh-calls.log").read_text(encoding="utf-8") == ""


@pytest.mark.integration
def test_github_finalization_rejects_tampered_finalization_response(tmp_path: Path) -> None:
    result = _run_github_finalization(
        tmp_path,
        release_states=[
            '{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}',
            '{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}',
        ],
        finalization_json='{"id":9999,"tag_name":"v3.4.5","draft":false}',
    )

    assert result.returncode != 0
    assert "GitHub Release finalization response changed the verified identity" in result.stderr
    assert (tmp_path / "gh-calls.log").read_text(encoding="utf-8").splitlines() == [
        *_FRESH_ATTACHMENT_CALLS,
        "patch",
    ]


@pytest.mark.integration
def test_github_finalization_uses_bound_id_and_accepts_verified_response(tmp_path: Path) -> None:
    result = _run_github_finalization(
        tmp_path,
        release_states=[
            '{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}',
            '{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}',
            '{"databaseId":1234,"isDraft":false,"tagName":"v3.4.5"}',
        ],
    )

    assert result.returncode == 0, result.stderr
    assert "Retained 2 evidence documents with verified readback digests" in result.stdout
    assert (tmp_path / "gh-calls.log").read_text(encoding="utf-8").splitlines() == [
        *_FRESH_ATTACHMENT_CALLS,
        "patch",
    ]


@pytest.mark.integration
def test_github_finalization_rejects_tampered_retained_evidence(tmp_path: Path) -> None:
    """Retention rests on observed stored bytes, not on a successful upload call."""

    result = _run_github_finalization(
        tmp_path,
        release_states=[
            '{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}',
            '{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}',
            '{"databaseId":1234,"isDraft":false,"tagName":"v3.4.5"}',
        ],
        tampered_evidence_readback=True,
    )

    assert result.returncode != 0
    assert "does not match the admitted bytes" in result.stderr
    # The Release is never finalized public when the retained bytes disagree.
    assert "patch" not in (tmp_path / "gh-calls.log").read_text(encoding="utf-8").splitlines()


@pytest.mark.integration
def test_github_finalization_accepts_matching_already_public_retry(tmp_path: Path) -> None:
    result = _run_github_finalization(
        tmp_path,
        release_states=[
            '{"databaseId":1234,"isDraft":false,"tagName":"v3.4.5"}',
            '{"databaseId":1234,"isDraft":false,"tagName":"v3.4.5"}',
        ],
        published_assets=True,
    )

    assert result.returncode == 0, result.stderr
    assert "was already public with the tested distributions" in result.stdout
    assert (tmp_path / "gh-calls.log").read_text(encoding="utf-8").splitlines() == ["download"]


@pytest.mark.integration
def test_github_finalization_rejects_mismatched_already_public_assets(tmp_path: Path) -> None:
    result = _run_github_finalization(
        tmp_path,
        release_states=['{"databaseId":1234,"isDraft":false,"tagName":"v3.4.5"}'],
        mismatched_download=True,
        published_assets=True,
    )

    assert result.returncode != 0
    assert "Already-public Release assets do not match the tested distributions" in result.stderr
    assert (tmp_path / "gh-calls.log").read_text(encoding="utf-8").splitlines() == ["download"]


def test_every_always_job_gates_on_each_dependency_result() -> None:
    """`needs:` membership alone gates nothing once a job uses `always()`.

    With `if: always() && ...` GitHub runs the job even when a dependency
    failed, so the only thing that actually blocks it is an explicit
    `needs.<job>.result` clause. A test that asserts `needs:` membership without
    that clause stays green while the real gate is deleted, which is how a
    failed evidence admission could stop blocking publication (#1226).
    """

    workflow = _load(RELEASE_PATH)
    ungated: dict[str, list[str]] = {}
    for name, job in workflow["jobs"].items():
        condition = str(job.get("if", ""))
        if "always()" not in condition:
            continue
        needs = job.get("needs") or []
        if isinstance(needs, str):
            needs = [needs]
        missing = [dependency for dependency in needs if f"needs.{dependency}.result" not in condition]
        if missing:
            ungated[name] = missing
    assert ungated == {}, f"always()-conditioned jobs ignore a dependency result: {ungated}"


def test_publication_requires_successful_evidence_admission() -> None:
    """Rejected release evidence must block both publishers (#1226)."""

    jobs = _load(RELEASE_PATH)["jobs"]
    for publisher in ("publish-pypi", "publish-github"):
        condition = str(jobs[publisher]["if"])
        assert "needs.admit-release.result == 'success'" in condition, publisher
    # And admission itself cannot run ahead of a successful signing boundary.
    assert "needs.attest-release.result == 'success'" in str(jobs["admit-release"]["if"])
    assert "needs.build-release.result == 'success'" in str(jobs["attest-release"]["if"])


def test_release_gate_does_not_poll_mutable_check_or_branch_status() -> None:
    release_text = RELEASE_PATH.read_text(encoding="utf-8").lower()
    forbidden = ("gh run list", "check-runs", "/statuses/", "workflow_run")
    assert all(token not in release_text for token in forbidden)


def _workflow_paths() -> list[Path]:
    paths = sorted([*WORKFLOWS.glob("*.yml"), *WORKFLOWS.glob("*.yaml")])
    assert {CANONICAL_PATH, CI_PATH, RELEASE_PATH} <= set(paths)
    return paths


def test_every_workflow_pins_every_third_party_action_to_a_full_sha() -> None:
    for path in _workflow_paths():
        for action_ref in _uses(_load(path)):
            if action_ref.startswith("./"):
                continue
            if action_ref.startswith("docker://"):
                assert DIGEST_IMAGE_USE.fullmatch(action_ref), f"{path.name}: unpinned image {action_ref!r}"
                continue
            assert FULL_SHA_USE.fullmatch(action_ref), f"{path.name}: unpinned action {action_ref!r}"


_EXPRESSION_TOKEN = re.compile(
    r"\s*(?:(?P<string>'(?:[^']|'')*')|(?P<name>[A-Za-z_][\w.-]*)|(?P<op>==|!=|&&|\|\||[()]))"
)


def _expression_tokens(expression: str) -> list[tuple[str, str]]:
    tokens: list[tuple[str, str]] = []
    position = 0
    while position < len(expression.rstrip()):
        match = _EXPRESSION_TOKEN.match(expression, position)
        assert match is not None, f"unsupported expression syntax at {expression[position:]!r}"
        kind = match.lastgroup
        assert kind is not None
        tokens.append((kind, match.group(kind)))
        position = match.end()
    return tokens


def _workflow_value(expression: str, context: dict[str, Any]) -> Any:
    """Evaluate the GitHub expression subset that the workflows use.

    The subset is string literals, context names, ==, !=, && and || with parentheses.
    String equality ignores case, and && and || return an operand, as in GitHub Actions.
    """
    tokens = _expression_tokens(expression.removeprefix("${{").removesuffix("}}").strip())
    position = 0

    def take(expected: str | None = None) -> tuple[str, str]:
        nonlocal position
        assert position < len(tokens), f"incomplete expression {expression!r}"
        token = tokens[position]
        assert expected is None or token[1] == expected, f"expected {expected!r} in {expression!r}"
        position += 1
        return token

    def peek() -> str | None:
        return tokens[position][1] if position < len(tokens) else None

    def primary() -> Any:
        kind, text = take()
        if text == "(":
            value = disjunction()
            take(")")
            return value
        if kind == "string":
            return text[1:-1].replace("''", "'")
        assert kind == "name", f"unexpected {text!r} in {expression!r}"
        if text in {"true", "false"}:
            return text == "true"
        assert text in context, f"unknown context {text!r} in {expression!r}"
        return context[text]

    def comparison() -> Any:
        value = primary()
        while peek() in {"==", "!="}:
            operator = take()[1]
            right = primary()
            assert isinstance(value, str), f"non-string comparison in {expression!r}"
            assert isinstance(right, str), f"non-string comparison in {expression!r}"
            value = (value.casefold() == right.casefold()) is (operator == "==")
        return value

    def conjunction() -> Any:
        value = comparison()
        while peek() == "&&":
            take()
            right = comparison()
            value = right if value not in ("", False) else value
        return value

    def disjunction() -> Any:
        value = conjunction()
        while peek() == "||":
            take()
            right = conjunction()
            value = value if value not in ("", False) else right
        return value

    value = disjunction()
    assert position == len(tokens), f"trailing tokens in {expression!r}"
    return value


def test_codeql_scans_every_language_on_every_target_branch() -> None:
    job = _load(WORKFLOWS / "codeql.yml")["jobs"]["analyze"]
    # Every target branch contains the release helper's CJS source.
    assert job["strategy"]["matrix"]["language"] == ["actions", "python", "javascript-typescript"]


def test_required_codeql_producer_cannot_be_disabled_by_a_rollout_variable() -> None:
    job = _load(WORKFLOWS / "codeql.yml")["jobs"]["analyze"]
    assert "if" not in job
    assert job["name"] == "Analyze (${{ matrix.language }})"


def test_codeql_events_and_credentials_preserve_scan_boundaries() -> None:
    workflow = _load(WORKFLOWS / "codeql.yml")
    assert set(workflow["on"]) == {"push", "pull_request", "merge_group", "schedule", "workflow_dispatch"}
    assert workflow["on"]["merge_group"] == {"types": ["checks_requested"]}
    for event in ("push", "pull_request"):
        assert set(workflow["on"][event]["branches"]) == {"main", "dev", "go-cutover"}
        assert not set(workflow["on"][event]) & {"paths", "paths-ignore"}
    assert workflow["on"]["schedule"]
    assert workflow["permissions"] == {"contents": "read"}
    job = workflow["jobs"]["analyze"]
    assert job["permissions"] == {"contents": "read", "security-events": "write"}
    assert job["strategy"]["fail-fast"] is False
    checkout, initialize, analyze = job["steps"]
    assert checkout["with"]["persist-credentials"] is False
    assert initialize["uses"].startswith("github/codeql-action/init@")
    assert initialize["with"] == {"languages": "${{ matrix.language }}", "build-mode": "none"}
    assert analyze["uses"].startswith("github/codeql-action/analyze@")
    assert analyze["with"] == {"category": "/language:${{ matrix.language }}"}
    assert all(not step.get("if") and not step.get("continue-on-error") for step in job["steps"])


# Every write-capable token grant is a reviewed publication, code-scanning,
# or release-bookkeeping boundary. Any other job or workflow stays read-only.
_REVIEWED_JOB_WRITE_SCOPES = {
    ("codeql.yml", "analyze"): {"security-events"},
    ("ground-control-phase-e.yml", "finalize"): {"issues"},
    ("merge-queue-removed.yml", "label"): {"pull-requests"},
    ("release-please.yml", "release-please"): {"contents", "pull-requests"},
    ("release-please.yml", "resolve-release"): {"contents"},
    # Signing holds an OIDC and attestation identity only. It has no `contents`
    # write and no PyPI environment, so an attestation credential cannot
    # authorize publication (#1226).
    ("release-please.yml", "attest-release"): {"attestations", "id-token"},
    ("go-release.yml", "attest"): {"attestations", "id-token"},
    ("release-please.yml", "publish-pypi"): {"contents", "id-token"},
    ("release-please.yml", "publish-github"): {"contents"},
    ("release-please.yml", "sync-dev"): {"pull-requests"},
    ("scorecard.yml", "analysis"): {"security-events", "id-token"},
}


def _write_scopes(permissions: object, location: str) -> set[str]:
    assert permissions is None or isinstance(permissions, dict), f"{location}: permissions must be an explicit mapping"
    scopes = permissions or {}
    assert set(scopes.values()) <= {"read", "write", "none"}, f"{location}: unknown permission level"
    return {scope for scope, level in scopes.items() if level == "write"}


def test_every_workflow_and_job_token_is_read_only_except_reviewed_write_boundaries() -> None:
    observed: dict[tuple[str, str], set[str]] = {}
    for path in _workflow_paths():
        workflow = _load(path)
        assert "permissions" in workflow, f"{path.name}: missing workflow-level token permissions"
        assert not _write_scopes(workflow["permissions"], path.name), f"{path.name}: workflow default grants write"
        for job_name, job in workflow["jobs"].items():
            scopes = _write_scopes(job.get("permissions"), f"{path.name}:{job_name}")
            if scopes:
                observed[(path.name, job_name)] = scopes
    assert observed == _REVIEWED_JOB_WRITE_SCOPES


def _release_managed_paths() -> list[str]:
    package = _load(RELEASE_CONFIG_PATH)["packages"]["."]
    (release_please,) = [
        step for step in _load(RELEASE_PATH)["jobs"]["release-please"]["steps"] if step.get("id") == "rp"
    ]
    manifest = release_please["with"]["manifest-file"]
    return sorted([package["changelog-path"], manifest, *(item["path"] for item in package["extra-files"])])


# Keep CodeQL's existing scan frequency; Release Please publishes and the Docs
# push redeploys the release version when only release-managed files change.
# The maintainer gate is a required check, so it runs on every pull request.
_RELEASE_BOOKKEEPING_RUNS = {
    ("release-please.yml", "push"),
    ("docs.yml", "push"),
    ("codeql.yml", "push"),
    ("codeql.yml", "pull_request"),
    ("maintainer-gate.yml", "pull_request"),
}


def test_release_bookkeeping_changes_do_not_retrigger_check_workflows() -> None:
    expected = _release_managed_paths()
    assert expected == [
        ".release-please-manifest.json",
        "CHANGELOG.md",
        "implementations/go/internal/base/release/release.go",
        "implementations/python/packages/raes/_version.py",
    ]

    filtered: set[tuple[str, str]] = set()
    unfiltered: set[tuple[str, str]] = set()
    for path in sorted(WORKFLOWS.glob("*.yml")):
        triggers = _load(path)["on"]
        if isinstance(triggers, str):
            triggers = {triggers: None}
        elif isinstance(triggers, list):
            triggers = dict.fromkeys(triggers)
        for event in ("push", "pull_request"):
            if event not in triggers:
                continue
            if path.name == "ground-control-phase-e.yml":
                assert event == "pull_request"
                assert triggers[event]["types"] == ["closed"]
                continue
            if path.name == "merge-queue-removed.yml":
                assert event == "pull_request"
                assert triggers[event]["types"] == ["enqueued", "dequeued", "closed"]
                continue
            config = triggers[event] or {}
            if path.name in {"bootstrap-qualification.yml", "go-release.yml"}:
                assert config.get("paths")
                assert "workflow_dispatch" in triggers
                if path.name == "go-release.yml":
                    assert event == "push"
                    assert config["branches"] == ["go-cutover"]
                    assert set(_load(path)["jobs"]) == {"resolve", "verify-source", "build", "attest", "admit"}
                continue
            assert "paths" not in config, f"{path.name} {event}: positive path filters would hide real changes"
            if "paths-ignore" in config:
                assert sorted(config["paths-ignore"]) == expected, f"{path.name} {event}: ignored paths drifted"
                assert len(config["paths-ignore"]) == len(set(config["paths-ignore"]))
                filtered.add((path.name, event))
            else:
                unfiltered.add((path.name, event))

    assert unfiltered == _RELEASE_BOOKKEEPING_RUNS
    assert filtered == {
        ("ci.yml", "pull_request"),
        ("ci.yml", "push"),
        ("docs.yml", "pull_request"),
        ("post-merge-closing-issue-audit.yml", "pull_request"),
        ("pr-body-policy.yml", "pull_request"),
        ("pr-title-lint.yml", "pull_request"),
        ("release-classification.yml", "pull_request"),
        ("scorecard.yml", "push"),
        ("secret-scan.yml", "pull_request"),
    }


_EXACT = "a" * 40
_PARENT = "b" * 40
_OTHER = "c" * 40
_GIT_STUB = """#!/bin/sh
set -eu
case "$*" in
  "rev-parse HEAD") printf '%s\\n' "$STUB_HEAD" ;;
  "rev-parse --verify "*) printf '%s\\n' "$STUB_TAG_SHA" ;;
  "rev-parse "*"^") printf '%s\\n' "$STUB_PARENT" ;;
  "cat-file -e "*) exit "${STUB_CAT_FILE_STATUS:-0}" ;;
  "fetch "*) exit 0 ;;
  "merge-base --is-ancestor "*) exit "${STUB_ANCESTOR_STATUS:-0}" ;;
  *) echo "unexpected git request: $*" >&2; exit 64 ;;
esac
"""
_GH_STUB = """#!/bin/sh
set -eu
case "${1-}:${2-}" in
  release:view) printf '%s\\n' "$STUB_RELEASE_JSON" ;;
  *) echo "unexpected gh request: $*" >&2; exit 64 ;;
esac
"""


def _run_exact_commit_gate(
    tmp_path: Path,
    workflow_path: Path,
    job_name: str,
    step_name: str,
    environment: dict[str, str],
) -> tuple[subprocess.CompletedProcess[str], str]:
    if shutil.which("bash") is None or shutil.which("jq") is None:
        pytest.skip("the exact-commit shell gates require bash and jq")
    script = _named_step(_load(workflow_path)["jobs"][job_name], step_name)["run"]
    for name, body in (("git", _GIT_STUB), ("gh", _GH_STUB)):
        stub = tmp_path / name
        stub.write_text(body, encoding="utf-8")
        stub.chmod(0o700)
    output = tmp_path / "github-output"
    output.write_text("", encoding="utf-8")
    completed = subprocess.run(
        ["bash", "-c", script],
        check=False,
        capture_output=True,
        text=True,
        env={
            **os.environ,
            "PATH": f"{tmp_path}{os.pathsep}{os.environ['PATH']}",
            "GITHUB_OUTPUT": str(output),
            "GITHUB_REPOSITORY": "OpenRAE/rae",
            "STUB_PARENT": _PARENT,
            **environment,
        },
    )
    return completed, output.read_text(encoding="utf-8")


@pytest.mark.integration
@pytest.mark.parametrize(
    ("head", "expected", "exit_code", "message"),
    [
        (_EXACT, _EXACT, 0, "Verified exact commit"),
        (_OTHER, _EXACT, 1, "Checkout mismatch"),
        (_EXACT, "A" * 40, 1, "full lowercase commit SHA"),
    ],
)
def test_canonical_exact_commit_gate_executes_and_rejects_a_different_checkout(
    tmp_path: Path,
    head: str,
    expected: str,
    exit_code: int,
    message: str,
) -> None:
    completed, output = _run_exact_commit_gate(
        tmp_path,
        CANONICAL_PATH,
        "checks",
        "Bind verification to the exact commit and resolve policy base",
        {"STUB_HEAD": head, "EXPECTED_SHA": expected, "REQUESTED_BASE_SHA": ""},
    )

    assert completed.returncode == exit_code, completed.stderr
    assert message in completed.stdout + completed.stderr
    assert ("base_rev=" + _PARENT in output) is (exit_code == 0)


@pytest.mark.integration
@pytest.mark.parametrize(
    ("job_name", "step_name", "mismatch_message"),
    [
        ("build-release", "Reconfirm the exact verified release checkout", "Publish checkout mismatch"),
    ],
)
@pytest.mark.parametrize("head", [_EXACT, _OTHER])
def test_release_checkout_gates_execute_and_reject_a_different_checkout(
    tmp_path: Path,
    job_name: str,
    step_name: str,
    mismatch_message: str,
    head: str,
) -> None:
    completed, _output = _run_exact_commit_gate(
        tmp_path,
        RELEASE_PATH,
        job_name,
        step_name,
        {"STUB_HEAD": head, "EXPECTED_SHA": _EXACT},
    )

    if head == _EXACT:
        assert completed.returncode == 0, completed.stderr
    else:
        assert completed.returncode == 1
        assert mismatch_message in completed.stderr


@pytest.mark.integration
@pytest.mark.parametrize(
    ("tag_sha", "ancestor_status", "exit_code", "message"),
    [
        (_EXACT, "0", 0, "Resolved v3.4.5 to immutable release commit"),
        (_OTHER, "0", 1, "Release Please SHA/tag mismatch"),
        (_EXACT, "1", 1, "is not reachable from origin/main"),
    ],
)
def test_release_resolution_executes_and_binds_the_exact_release_commit(
    tmp_path: Path,
    tag_sha: str,
    ancestor_status: str,
    exit_code: int,
    message: str,
) -> None:
    completed, output = _run_exact_commit_gate(
        tmp_path,
        RELEASE_PATH,
        "resolve-release",
        "Resolve and bind the immutable release commit",
        {
            "EVENT_NAME": "push",
            "INPUT_TAG": "",
            "RELEASE_PLEASE_TAG": "v3.4.5",
            "RELEASE_PLEASE_SHA": _EXACT,
            "STUB_RELEASE_JSON": '{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}',
            "STUB_TAG_SHA": tag_sha,
            "STUB_ANCESTOR_STATUS": ancestor_status,
        },
    )

    assert completed.returncode == exit_code, completed.stderr
    assert message in completed.stdout + completed.stderr
    assert (f"release_sha={_EXACT}" in output) is (exit_code == 0)


# --- #1227: the publication boundary consumes only the admitted tested bytes ---


def test_no_release_publication_step_overwrites_a_published_file() -> None:
    """A blind overwrite can replace the exact tested asset.

    `--clobber` makes a same-name upload succeed regardless of the bytes
    already stored, which defeats the tested-artifact guarantee the rest of
    this graph establishes.
    """

    source = RELEASE_PATH.read_text(encoding="utf-8")

    assert "--clobber" not in source


def test_credentialed_publishers_check_out_no_candidate_source() -> None:
    """Publication credentials never coexist with candidate code in a job.

    Both publishers hold a write credential, so a checked-out release tree
    would put candidate-controlled scripts in a job that can publish. The
    identity checks they need are available over the API.
    """

    jobs = _load(RELEASE_PATH)["jobs"]

    for name in ("publish-pypi", "publish-github"):
        steps = jobs[name]["steps"]
        assert all(not step.get("uses", "").startswith("actions/checkout@") for step in steps), (
            f"{name} must not check out candidate source"
        )


def test_admission_exports_the_validated_artifact_identity() -> None:
    """Admission is the trust bridge, so it publishes the scalars it validated."""

    jobs = _load(RELEASE_PATH)["jobs"]
    admit = jobs["admit-release"]

    assert set(admit["outputs"]) == {
        "wheel_name",
        "wheel_sha256",
        "sdist_name",
        "sdist_sha256",
    }
    for expression in admit["outputs"].values():
        assert expression.startswith("${{ steps.")
    # The scalars come out of the same command that performs admission, not a
    # separate scan that could disagree with it.
    admit_step = _named_step(admit, "Admit the release evidence")
    assert "--emit-subjects" in admit_step["run"]
    assert admit_step.get("id")


def test_both_publishers_require_the_admitted_artifact_identity() -> None:
    """Each destination operation is gated on the admitted names and digests."""

    jobs = _load(RELEASE_PATH)["jobs"]

    for name in ("publish-pypi", "publish-github"):
        job = jobs[name]
        assert "admit-release" in job["needs"], name
        verify = _named_step(job, "Verify the admitted release distributions")
        env = verify["env"]
        for scalar in ("WHEEL_NAME", "WHEEL_SHA256", "SDIST_NAME", "SDIST_SHA256"):
            assert env[scalar] == f"${{{{ needs.admit-release.outputs.{scalar.lower()} }}}}", (name, scalar)
        # The publisher recomputes the digest itself rather than trusting the
        # artifact channel that delivered the file.
        assert "sha256sum" in verify["run"]
        # Verification precedes the destination write in the job.
        names = [step.get("name") for step in job["steps"]]
        destination = (
            "Publish to PyPI (OIDC trusted publishing)"
            if name == "publish-pypi"
            else "Revalidate, attach, and publish the GitHub Release"
        )
        assert names.index("Verify the admitted release distributions") < names.index(destination), name


def test_pypi_publication_reconciles_the_destination_before_upload() -> None:
    """An already-published version is completed, not overwritten or assumed."""

    publish_pypi = _load(RELEASE_PATH)["jobs"]["publish-pypi"]
    names = [step.get("name") for step in publish_pypi["steps"]]
    reconcile_index = names.index("Reconcile the PyPI destination")
    publish_index = names.index("Publish to PyPI (OIDC trusted publishing)")

    assert reconcile_index < publish_index
    reconcile = publish_pypi["steps"][reconcile_index]
    assert reconcile.get("id")
    # A digest comparison, not an "already exists" response, decides the skip.
    assert "digests" in reconcile["run"]
    assert "sha256" in reconcile["run"]
    publish_step = publish_pypi["steps"][publish_index]
    assert publish_step["if"] == f"steps.{reconcile['id']}.outputs.pending == 'true'"


def test_github_attachment_reconciles_each_asset_before_upload() -> None:
    """Per-asset handling replaces the blind overwrite."""

    attach = _named_step(
        _load(RELEASE_PATH)["jobs"]["publish-github"],
        "Revalidate, attach, and publish the GitHub Release",
    )["run"]

    # GitHub exposes no server-side asset digest, so a byte comparison of the
    # downloaded asset is what distinguishes already-published from conflict.
    assert "gh release download" in attach
    assert "gh release upload" in attach
    assert "--clobber" not in attach


def _run_pypi_reconciliation(
    tmp_path: Path,
    *,
    status: str,
    body: str,
    curl_exit: int = 0,
    curl_error: str = "",
) -> subprocess.CompletedProcess[str]:
    """Execute the PyPI destination reconciliation against a stubbed registry.

    A non-zero ``curl_exit`` is a transport failure as real curl reports one:
    no body is written, ``--write-out`` still prints the status, the error goes
    to stderr and curl exits with its own code.
    """

    if shutil.which("bash") is None or shutil.which("jq") is None:
        pytest.skip("the PyPI reconciliation shell policy requires bash and jq")

    script = _named_step(
        _load(RELEASE_PATH)["jobs"]["publish-pypi"],
        "Reconcile the PyPI destination",
    )["run"]

    curl_stub = tmp_path / "curl"
    curl_stub.write_text(
        """#!/bin/sh
set -eu
destination=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --output) destination="$2"; shift 2 ;;
    *) shift ;;
  esac
done
test -n "$destination"
if [ "$PYPI_CURL_EXIT" -eq 0 ]; then
  printf '%s' "$PYPI_BODY" > "$destination"
else
  printf 'curl: (%s) %s\\n' "$PYPI_CURL_EXIT" "$PYPI_CURL_ERROR" >&2
fi
printf '%s' "$PYPI_STATUS"
exit "$PYPI_CURL_EXIT"
""",
        encoding="utf-8",
    )
    curl_stub.chmod(0o700)

    github_output = tmp_path / "github-output"
    github_output.write_text("", encoding="utf-8")
    completed = subprocess.run(
        ["bash", "-c", script],
        check=False,
        capture_output=True,
        text=True,
        cwd=tmp_path,
        env={
            **os.environ,
            "PATH": f"{tmp_path}{os.pathsep}{os.environ['PATH']}",
            "RUNNER_TEMP": str(tmp_path),
            "GITHUB_OUTPUT": str(github_output),
            "EXPECTED_TAG": "v3.4.5",
            "WHEEL_NAME": "raes-3.4.5-py3-none-any.whl",
            "WHEEL_SHA256": "1" * 64,
            "SDIST_NAME": "raes-3.4.5.tar.gz",
            "SDIST_SHA256": "2" * 64,
            "PYPI_STATUS": status,
            "PYPI_BODY": body,
            "PYPI_CURL_EXIT": str(curl_exit),
            "PYPI_CURL_ERROR": curl_error,
        },
    )
    return completed


def _pypi_outputs(tmp_path: Path) -> dict[str, str]:
    lines = (tmp_path / "github-output").read_text(encoding="utf-8").splitlines()
    return dict(line.split("=", 1) for line in lines if "=" in line)


def _pypi_body(*files: tuple[str, str]) -> str:
    return json.dumps({"urls": [{"filename": name, "digests": {"sha256": digest}} for name, digest in files]})


@pytest.mark.integration
def test_pypi_reconciliation_publishes_an_absent_version(tmp_path: Path) -> None:
    result = _run_pypi_reconciliation(tmp_path, status="404", body="{}")

    assert result.returncode == 0, result.stderr
    assert _pypi_outputs(tmp_path)["pending"] == "true"


@pytest.mark.integration
def test_pypi_reconciliation_skips_an_already_published_release(tmp_path: Path) -> None:
    """Matching destination digests are success, so a rerun completes GitHub."""

    result = _run_pypi_reconciliation(
        tmp_path,
        status="200",
        body=_pypi_body(("raes-3.4.5-py3-none-any.whl", "1" * 64), ("raes-3.4.5.tar.gz", "2" * 64)),
    )

    assert result.returncode == 0, result.stderr
    assert _pypi_outputs(tmp_path)["pending"] == "false"
    assert "already on PyPI" in result.stdout


@pytest.mark.integration
def test_pypi_reconciliation_completes_only_the_missing_distribution(tmp_path: Path) -> None:
    """A partial upload leaves the outstanding file pending, not the whole set."""

    result = _run_pypi_reconciliation(
        tmp_path,
        status="200",
        body=_pypi_body(("raes-3.4.5-py3-none-any.whl", "1" * 64)),
    )

    assert result.returncode == 0, result.stderr
    assert _pypi_outputs(tmp_path)["pending"] == "true"
    assert "does not yet carry raes-3.4.5.tar.gz" in result.stdout


@pytest.mark.integration
def test_pypi_reconciliation_refuses_a_same_name_digest_mismatch(tmp_path: Path) -> None:
    """A published file with different bytes is an incident, never an overwrite."""

    result = _run_pypi_reconciliation(
        tmp_path,
        status="200",
        body=_pypi_body(("raes-3.4.5-py3-none-any.whl", "9" * 64), ("raes-3.4.5.tar.gz", "2" * 64)),
    )

    assert result.returncode != 0
    assert "already stores raes-3.4.5-py3-none-any.whl with different bytes" in result.stderr
    assert "pending" not in _pypi_outputs(tmp_path)


@pytest.mark.integration
@pytest.mark.parametrize("status", ["403", "500"])
def test_pypi_reconciliation_refuses_an_uncertain_destination(tmp_path: Path, status: str) -> None:
    """An ambiguous destination answer is never read as "not published"."""

    result = _run_pypi_reconciliation(tmp_path, status=status, body="{}")

    assert result.returncode != 0
    assert f"HTTP {status}" in result.stderr
    assert "pending" not in _pypi_outputs(tmp_path)


@pytest.mark.integration
@pytest.mark.parametrize(
    ("curl_exit", "curl_error"),
    # The exit codes and message forms curl 8.7.1 printed for an unresolvable
    # host, a refused connection and a connect timeout; host, port and elapsed
    # time differ.
    [
        (6, "Could not resolve host: pypi.org"),
        (7, "Failed to connect to pypi.org port 443 after 0 ms: Couldn't connect to server"),
        (28, "Connection timed out after 60002 milliseconds"),
    ],
    ids=["resolve", "connect", "timeout"],
)
def test_pypi_reconciliation_stops_at_a_transport_failure(tmp_path: Path, curl_exit: int, curl_error: str) -> None:
    """``set -e`` ends the step on curl's exit, so its ``000`` never reaches the status check."""

    result = _run_pypi_reconciliation(tmp_path, status="000", body="", curl_exit=curl_exit, curl_error=curl_error)

    assert result.returncode == curl_exit
    assert f"curl: ({curl_exit}) {curl_error}" in result.stderr
    assert "HTTP 000" not in result.stderr
    assert "pending" not in _pypi_outputs(tmp_path)


@pytest.mark.integration
def test_github_attachment_accepts_an_already_attached_matching_asset(tmp_path: Path) -> None:
    """A draft carrying the admitted bytes is completed, not re-uploaded."""

    result = _run_github_finalization(
        tmp_path,
        release_states=[
            '{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}',
            '{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}',
            '{"databaseId":1234,"isDraft":false,"tagName":"v3.4.5"}',
        ],
        published_assets=True,
    )

    assert result.returncode == 0, result.stderr
    assert "is already attached with the admitted bytes" in result.stdout
    # Each distribution is compared and left in place; only the evidence that
    # is genuinely absent is written.
    assert (tmp_path / "gh-calls.log").read_text(encoding="utf-8").splitlines() == [
        "download",  # wheel compared
        "download",  # sdist compared
        "upload",
        "download",
        "upload",
        "download",
        "patch",
    ]


@pytest.mark.integration
def test_github_attachment_refuses_a_conflicting_existing_asset(tmp_path: Path) -> None:
    """A same-name asset with different bytes fails visibly (#1227)."""

    result = _run_github_finalization(
        tmp_path,
        release_states=[
            '{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}',
            '{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}',
        ],
        published_assets=True,
        mismatched_download=True,
    )

    assert result.returncode != 0
    assert "already stores raes-3.4.5-py3-none-any.whl with different bytes" in result.stderr
    assert "patch" not in (tmp_path / "gh-calls.log").read_text(encoding="utf-8").splitlines()


def test_publishers_consume_the_original_artifact_and_never_rebuild() -> None:
    """Recovery reuses the admitted bytes; an absent artifact halts the run.

    A publisher that could rebuild would silently replace a same-version
    release when the original artifact has aged out, which is the one outcome
    #1227 and ADR-107 both forbid. The download is therefore the only source
    of publishable bytes, and it is not permitted to fail soft.
    """

    jobs = _load(RELEASE_PATH)["jobs"]
    expected_artifact = "release-distributions-${{ needs.resolve-release.outputs.release_sha }}"

    for name in ("admit-release", "publish-pypi", "publish-github"):
        job = jobs[name]
        download = _named_step(job, "Download the tested release distributions")
        assert download["with"]["name"] == expected_artifact, name
        assert download.get("continue-on-error") is None, name
        # No publisher-side build, and no fallback that could substitute bytes.
        for step in job["steps"]:
            assert "python_closure build" not in step.get("run", ""), name
            assert step.get("continue-on-error") is None, name


@pytest.mark.integration
def test_github_attachment_fails_closed_on_an_uncertain_asset_listing(tmp_path: Path) -> None:
    """An unavailable asset listing is not "nothing is attached yet".

    Reading a failed query as absence would let a transient API error turn
    into an overwrite of an already-published asset.
    """

    result = _run_github_finalization(
        tmp_path,
        release_states=['{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}'],
        asset_list_fails=True,
    )

    assert result.returncode != 0
    assert "could not list release assets" in result.stderr
    assert "upload" not in (tmp_path / "gh-calls.log").read_text(encoding="utf-8").splitlines()


@pytest.mark.integration
def test_github_attachment_accepts_preexisting_matching_evidence(tmp_path: Path) -> None:
    """A retry after evidence was attached but before finalization completes.

    Retained evidence goes through the same reconciliation as a distribution,
    so matching bytes are accepted rather than failing on an existing asset.
    """

    result = _run_github_finalization(
        tmp_path,
        release_states=[
            '{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}',
            '{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}',
            '{"databaseId":1234,"isDraft":false,"tagName":"v3.4.5"}',
        ],
        published_assets=True,
        published_evidence=True,
    )

    assert result.returncode == 0, result.stderr
    assert "Retained 2 evidence documents with verified readback digests" in result.stdout
    # Everything is already attached with the admitted bytes, so the run only
    # compares and then finalizes.
    assert (tmp_path / "gh-calls.log").read_text(encoding="utf-8").splitlines() == [
        "download",
        "download",
        "download",
        "download",
        "patch",
    ]


@pytest.mark.integration
def test_github_attachment_refuses_preexisting_conflicting_evidence(tmp_path: Path) -> None:
    """Divergent retained evidence is an incident, not something to overwrite."""

    result = _run_github_finalization(
        tmp_path,
        release_states=[
            '{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}',
            '{"databaseId":1234,"isDraft":true,"tagName":"v3.4.5"}',
        ],
        published_assets=True,
        conflicting_evidence=True,
    )

    assert result.returncode != 0
    assert "with different bytes" in result.stderr
    assert "upload" not in (tmp_path / "gh-calls.log").read_text(encoding="utf-8").splitlines()
    assert "patch" not in (tmp_path / "gh-calls.log").read_text(encoding="utf-8").splitlines()


def test_go_lanes_enforce_each_go_engineering_standard() -> None:
    """The ADR-123 gates stay in the canonical graph for each Go module."""

    jobs = _load(CANONICAL_PATH)["jobs"]
    go = jobs["go"]
    tests = jobs["go-test"]
    regression = jobs["go-regression"]
    assert go["env"] == {"GOTOOLCHAIN": "local", "GOFLAGS": "-mod=readonly", "GOWORK": "off"}
    assert tests["env"] == {"GOTOOLCHAIN": "local", "GOFLAGS": "-mod=readonly", "GOWORK": "off"}
    assert [entry["path"] for entry in go["strategy"]["matrix"]["include"]] == [
        "implementations/go",
        "implementations/tooling/go",
    ]
    scripts = "\n".join(step.get("run", "") for job in (go, tests) for step in job["steps"])
    for command in (
        "install-go public-ubuntu-24.04-x86_64",
        "go mod tidy -diff",
        "go mod verify",
        'golangci-lint run --config "${GITHUB_WORKSPACE}/implementations/.golangci.yml" ./...',
        "go build ./...",
        'go vet -vettool="$(command -v raesvet)" ./...',
        "go test -v",
        "test_flags=(-race)",
        "test_flags=(-covermode=atomic -coverpkg=./... -coverprofile=cover.out)",
        '-p 1 -timeout "${test_timeout}"',
        "test_timeout=40m",
        "test_timeout=20m",
        "exit !(total >= 90)",
        "git grep -l '^func Fuzz' -- '*_test.go'",
        "go test -list '^Fuzz' \"${packages[@]}\"",
        '-fuzztime 20s "${package}" || exit 1',
        'gremlins unleash --workers 2 --config "${GITHUB_WORKSPACE}/implementations/.gremlins.yaml" --diff "${MERGE_BASE}"',
    ):
        assert command in scripts, command
    assert regression["needs"] == "trust-ref"
    assert regression["strategy"]["matrix"]["path"] == "${{ fromJSON(needs.trust-ref.outputs.go-modules) }}"
    replay = _named_step(regression, "Build the base verifier and replay the candidate tests")["run"]
    assert 'git worktree add --detach "${verifier_root}" "${merge_base}"' in replay
    assert '"${RUNNER_TEMP}/replay-bin/go" --probe' in replay
    assert '"${RUNNER_TEMP}/regressiontest" -base "${merge_base}"' in replay
    assert (
        '"go-regression:${GO_REGRESSION_RESULT}"' in _named_step(jobs["gate"], "Aggregate required job results")["run"]
    )
    mutation = next(step for step in go["steps"] if "gremlins unleash" in step.get("run", ""))
    sandbox = _named_step(go, "Prepare the pinned test sandbox for mutation coverage")
    assert sandbox["if"] == "${{ needs.trust-ref.outputs.mutation-tests == 'true' }}"
    assert sandbox["run"].strip() == 'docker pull --platform linux/amd64 "${RAES_GO_TEST_SANDBOX_IMAGE}"'
    assert go["steps"].index(sandbox) < go["steps"].index(mutation)
    assert mutation["env"]["RAES_TEST_SOURCE_ROOT"] == "${{ github.workspace }}"
    assert mutation["env"].get("GOFLAGS") == "-mod=readonly -p=1 -timeout=30m"
    assert mutation["env"]["GIT_CONFIG_KEY_0"] == "diff.relative"
    assert mutation["env"]["GIT_CONFIG_VALUE_0"] == "true"
    # The job runs pull request code, so it must not receive a secret.
    assert "secrets." not in json.dumps(go)
    assert "secrets." not in json.dumps(tests)
    assert "secrets." not in json.dumps(regression)
    prepare = _named_step(go, "Prepare pinned product dependencies for offline consumer API tests")
    assert prepare["if"] == "matrix.name == 'tooling'"
    assert prepare["run"] == "go -C implementations/go mod download"
    assert go["steps"].index(prepare) < go["steps"].index(
        _named_step(go, "Merge complete module coverage and enforce the floor")
    )
    # Gremlins ignores a threshold flag, so the thresholds are numbers in its configuration file.
    gremlins = yaml.safe_load((REPO_ROOT / "implementations" / ".gremlins.yaml").read_text(encoding="utf-8"))
    assert gremlins == {"unleash": {"threshold": {"efficacy": 99.99, "mutant-coverage": 99.99}}}


@pytest.mark.parametrize("failing", [None, "linux/amd64", "darwin/arm64", "windows/amd64"])
def test_go_architecture_job_builds_the_product_for_each_supported_system(tmp_path: Path, failing: str | None) -> None:
    """Run the workflow step with a recorded compiler, and fail it on each target."""

    step = _named_step(
        _load(CANONICAL_PATH)["jobs"]["go-architecture"], "Build the product module for each supported system"
    )
    assert "if" not in step
    assert not step.get("continue-on-error")
    compiler = tmp_path / "go"
    compiler.write_text(
        "#!/bin/bash\n"
        'echo "${GOOS}/${GOARCH} ${CGO_ENABLED} $*" >> "${CALLS}"\n'
        '[ "${GOOS}/${GOARCH}" != "${FAILING}" ]\n',
        encoding="utf-8",
    )
    compiler.chmod(0o700)
    calls = tmp_path / "calls.log"
    result = subprocess.run(
        ["bash", "-e", "-c", step["run"]],
        env={**step["env"], "PATH": f"{tmp_path}:/usr/bin:/bin", "CALLS": str(calls), "FAILING": failing or ""},
        capture_output=True,
        text=True,
        check=False,
    )
    targets = ["linux/amd64", "darwin/arm64", "windows/amd64"]
    reached = targets if failing is None else targets[: targets.index(failing) + 1]
    assert (result.returncode == 0) is (failing is None), result.stderr
    assert calls.read_text(encoding="utf-8").splitlines() == [
        f"{target} 0 -C implementations/go build ./... ./sdl ./processor/trial" for target in reached
    ]


@pytest.mark.parametrize(
    ("event", "head", "base", "state", "repository", "enabled"),
    [
        ("pull_request", "dev", "main", "open", "OpenRAE/rae", True),
        ("pull_request", "feature", "dev", "open", "OpenRAE/rae", False),
        ("pull_request", "feature", "main", "open", "OpenRAE/rae", False),
        ("pull_request", "dev", "go-cutover", "open", "OpenRAE/rae", False),
        ("pull_request", "main", "dev", "open", "OpenRAE/rae", False),
        ("pull_request", "dev", "main", "closed", "OpenRAE/rae", False),
        ("pull_request", "dev", "main", "open", "fork/rae", False),
        ("workflow_dispatch", "dev", "main", "open", "OpenRAE/rae", False),
        ("push", "dev", "main", "open", "OpenRAE/rae", False),
        ("merge_group", "dev", "main", "open", "OpenRAE/rae", False),
        ("release", "dev", "main", "open", "OpenRAE/rae", False),
        ("schedule", "dev", "main", "open", "OpenRAE/rae", False),
        ("workflow_call", "dev", "main", "open", "OpenRAE/rae", False),
        ("pull_request_target", "dev", "main", "open", "OpenRAE/rae", False),
    ],
)
def test_go_mutations_run_only_on_open_promotion_pull_requests(
    event: str, head: str, base: str, state: str, repository: str, enabled: bool
) -> None:
    expression = _load(CANONICAL_PATH)["jobs"]["trust-ref"]["outputs"]["mutation-tests"]
    context = {
        "github.event_name": event,
        "github.head_ref": head,
        "github.base_ref": base,
        "github.event.pull_request.state": state,
        "github.event.pull_request.head.repo.full_name": repository,
        "github.repository": "OpenRAE/rae",
    }
    assert _workflow_value(expression, context) is enabled


def test_go_mutations_have_no_manual_or_reusable_input_override() -> None:
    workflow = _load(CI_PATH)
    assert "mutation-base" not in workflow["on"]["workflow_dispatch"]["inputs"]
    canonical = workflow["jobs"]["canonical"]["with"]
    assert "exhaustive-mutations" not in canonical
    assert "mutation-base" not in canonical
    assert canonical["base-rev"] == "${{ github.event.pull_request.base.sha || github.event.before || github.sha }}"
    reusable = _load(CANONICAL_PATH)
    assert "exhaustive-mutations" not in reusable["on"]["workflow_call"]["inputs"]
    assert "mutation-base" not in reusable["on"]["workflow_call"]["inputs"]
    go = reusable["jobs"]["go"]
    for name in (
        "Prepare the pinned test sandbox for mutation coverage",
        "Build the locked mutation tool",
        "Test the mutations of the changed lines",
    ):
        assert _named_step(go, name)["if"] == "${{ needs.trust-ref.outputs.mutation-tests == 'true' }}"
    comparison = _named_step(go, "Resolve the comparison base")
    assert comparison["env"]["REQUESTED_BASE_SHA"] == (
        "${{ needs.trust-ref.outputs.mutation-tests == 'true' && github.event.pull_request.base.sha || inputs.base-rev }}"
    )


def test_phase_e_uses_verified_release_and_scoped_tokens() -> None:
    job = _load(WORKFLOWS / "ground-control-phase-e.yml")["jobs"]["finalize"]
    download = _named_step(job, "Download grndctl")
    install = _named_step(job, "Verify and install grndctl")
    checkout = next(step for step in job["steps"] if step.get("uses", "").startswith("actions/checkout@"))
    finalize = _named_step(job, "Finalize the merged delivery")
    # v1.13.2 bypassed completion validation; v1.14.0 restores the full finalizer.
    assert "gh release download v1.14.0 " in download["run"]
    assert "--pattern grndctl-1.14.0.tgz" in download["run"]
    assert "?ref=f6314768a83882aadb14275df7b4b204b970c9f6" in download["run"]
    assert "3a32b181166192ebf72bad95f8fb118f844fb514506f22fd3a816ea7ef3bc154 grndctl-1.14.0.tgz" in install["run"]
    assert "e98badeca806598d9322e774393d3221bdf656dc7e3756953fb7ccf2373973c4 package-lock.json" in install["run"]
    assert install["run"].index("sha256sum --check --strict") < install["run"].index("tar -xzf grndctl-1.14.0.tgz")
    assert "npm ci --omit=dev --ignore-scripts --no-audit --no-fund" in install["run"]
    assert job["steps"].index(download) < job["steps"].index(install) < job["steps"].index(checkout)
    assert download["env"] == {"GH_TOKEN": "${{ secrets.GROUND_CONTROL_READ_TOKEN }}"}
    assert finalize["env"]["GH_TOKEN"] == "${{ github.token }}"
    assert 'finalize-merged-pr --pr "$PR"' in finalize["run"]


def test_go_test_groups_collect_and_merge_complete_module_execution() -> None:
    """Module coverage includes SDK calls, and missing or duplicate packages cannot pass."""

    jobs = _load(CANONICAL_PATH)["jobs"]
    tests = jobs["go-test"]
    go = jobs["go"]
    assert tests["needs"] == "trust-ref"
    assert "go-test" in go["needs"]
    assert tests["timeout-minutes"] == (
        "${{ matrix.mode == 'race' && (matrix.group == 'runtime' && 80 || 60) || "
        "(matrix.group == 'runtime' && 40 || 25) }}"
    )
    assert go["timeout-minutes"] == "${{ needs.trust-ref.outputs.mutation-tests == 'true' && 360 || 25 }}"
    temporal = _named_step(tests, "Fetch and verify the Temporal coverage fixture")
    run_group = _named_step(tests, "Run the package group")
    assert run_group["env"]["TEST_GROUP"] == "${{ matrix.group }}"
    assert 'if [ "${TEST_GROUP}" = runtime ]; then' in run_group["run"]
    assert "test_timeout=55m" in run_group["run"]
    assert temporal["if"] == "matrix.group == 'runtime' && matrix.mode == 'coverage'"
    assert "--artifact-id temporal-cli-runtime-test" in temporal["run"]
    assert "implementations.tooling.runtime_execution_ci" in temporal["run"]
    assert tests["steps"].index(temporal) < tests["steps"].index(run_group)
    assert "export RAES_GO_TEMPORAL_INTEGRATION=1 RAES_TEST_TEMPORAL_ADDRESS=127.0.0.1:7233" in run_group["run"]
    groups = tests["strategy"]["matrix"]["include"]
    assert tests["strategy"]["matrix"]["mode"] == RACE_MODES
    assert set(tests["strategy"]["matrix"]["group"]) == {group["group"] for group in groups}
    modules = go["strategy"]["matrix"]["include"]
    assert len({(group["module"], group["group"]) for group in groups}) == len(groups)
    for module in modules:
        selected = [group for group in groups if group["module"] == module["name"]]
        assert len(selected) == module["shards"]
        assert {group["path"] for group in selected} == {module["path"]}
        assert all(group["packages"].startswith("./") for group in selected)
    collection = _named_step(tests, "Run the package group")
    assert collection["env"]["TEST_MODE"] == "${{ matrix.mode }}"
    collector = collection["run"]
    assert "case" in collector
    assert "test_flags=(-race)" in collector
    assert '-p 1 -timeout "${test_timeout}"' in collector
    assert "test_flags=(-covermode=atomic -coverpkg=./... -coverprofile=cover.out)" in collector
    assert "-coverpkg=./..." in collector
    assert "-test.gocoverdir=" in collector
    assert 'go list "${test_packages[@]}"' in collector
    assert 'cp cover.out "${coverage_dir}/package-profile.out"' in collector
    carry = _named_step(tests, "Carry the complete package-group execution data")
    assert carry["if"] == "matrix.mode == 'coverage'"
    reducer = _named_step(go, "Merge complete module coverage and enforce the floor")["run"]
    for command in (
        "go list ./...",
        "diff -u",
        "go tool covdata merge",
        "go tool covdata textfmt",
        "exit !(total >= 90)",
    ):
        assert command in reducer
    assert "covmeta.*" in reducer
    assert "covcounters.*" in reducer
    assert "expected-go-statements.txt" in reducer
    assert "actual-go-statements.txt" in reducer
    assert "go-test" in jobs["gate"]["needs"]
    gate = _named_step(jobs["gate"], "Aggregate required job results")
    assert gate["env"]["GO_TEST_RESULT"] == "${{ needs.go-test.result }}"
    assert '"go-test:${GO_TEST_RESULT}"' in gate["run"]


def test_go_conformance_packages_have_one_execution_group() -> None:
    groups = _load(CANONICAL_PATH)["jobs"]["go-test"]["strategy"]["matrix"]["include"]
    product = [group for group in groups if group["module"] == "product"]

    def owners(package: str) -> list[str]:
        return [
            group["group"]
            for group in product
            if any(
                package == pattern.removesuffix("/...")
                or pattern.endswith("/...")
                and package.startswith(pattern.removesuffix("..."))
                for pattern in group["packages"].split()
            )
        ]

    for package in (
        "./conformance",
        "./conformance/realization",
        "./runtime/conformance",
        "./internal/conformance/evidence",
    ):
        assert owners(package) == ["conformance"], package
    runtime = REPO_ROOT / "implementations" / "go" / "runtime"
    for path in runtime.iterdir():
        if path.name != "conformance" and path.is_dir() and any(path.glob("*.go")):
            package = "./runtime/" + path.name
            assert owners(package) == ["runtime"], package
    assert owners("./internal/runtime/delivery") == ["runtime"]


def test_go_race_lanes_run_only_before_a_merge_into_main() -> None:
    """Race lanes run for main; other pull requests and pushes run coverage only."""

    race = _load(CANONICAL_PATH)["on"]["workflow_call"]["inputs"]["race-tests"]
    assert race == {
        "description": "Run the Go race test lanes in addition to the coverage lanes",
        "required": False,
        "default": True,
        "type": "boolean",
    }
    assert _load(CI_PATH)["jobs"]["canonical"]["with"]["race-tests"] == (
        "${{ (github.event_name == 'pull_request' && github.base_ref == 'main') "
        "|| (github.event_name == 'push' && (github.ref == 'refs/heads/main' "
        "|| startsWith(github.ref, 'refs/tags/'))) || github.event_name == 'workflow_dispatch' }}"
    )
    # Release verification keeps the default, so it runs the race lanes.
    release = _load(RELEASE_PATH)["jobs"]["verify-release"]["with"]
    assert "race-tests" not in release


def test_governance_race_partitions_cover_every_test_and_fuzz_seed_once(tmp_path: Path) -> None:
    job = _load(CANONICAL_PATH)["jobs"]["go-test"]
    matrix = job["strategy"]["matrix"]
    assert matrix["partition"] == ["core", "catalog"]
    assert all(not ({"mode", "partition"} & group.keys()) for group in matrix["include"])
    assert matrix["mode"] == RACE_MODES
    modes = ["race", "coverage"]
    combinations = [
        {"group": group, "mode": mode, "partition": partition}
        for group in matrix["group"]
        for mode in modes
        for partition in matrix["partition"]
    ]
    active = [
        row
        for row in combinations
        if not any(all(row[key] == value for key, value in excluded.items()) for excluded in matrix["exclude"])
    ]
    for group in matrix["group"]:
        for mode in modes:
            selected = [row for row in active if row["group"] == group and row["mode"] == mode]
            assert len(selected) == (2 if group == "governance" and mode == "race" else 1)
    diagnostic = _named_step(job, "Retain Go test diagnostics")
    assert "${{ matrix.partition }}" in diagnostic["with"]["name"]
    selector = _named_step(job, "Select the complete governance race partition")
    assert selector["if"] == "matrix.group == 'governance' && matrix.mode == 'race'"
    assert selector["env"] == {"PARTITION": "${{ matrix.partition }}"}
    runner = _named_step(job, "Run the package group")
    assert runner["env"]["TEST_SELECTOR"] == "${{ env.GO_TEST_SELECTOR }}"
    assert 'test_flags+=(-run "${TEST_SELECTOR}")' in runner["run"]
    names = {"TestCore", "TestSDLCatalogParityModel", "FuzzSeed", "FuzzSDLCatalogParity", "ExampleNamed"}
    (tmp_path / "names").write_text("\n".join(sorted(names)) + "\nok example/governance 0.1s\n", encoding="utf-8")
    binary = tmp_path / "bin"
    binary.mkdir()
    go = binary / "go"
    go.write_text('#!/bin/sh\ncat "$RUNNER_TEMP/names"\n', encoding="utf-8")
    go.chmod(0o700)
    selections = []
    for partition in ("core", "catalog", "unknown"):
        output = tmp_path / f"environment-{partition}"
        environment = dict(os.environ, RUNNER_TEMP=str(tmp_path), GITHUB_ENV=str(output), PARTITION=partition)
        environment["PATH"] = str(binary) + os.pathsep + environment["PATH"]
        result = subprocess.run(
            ["bash", "-c", selector["run"]], env=environment, capture_output=True, text=True, check=False
        )
        if partition == "unknown":
            assert result.returncode != 0
            assert not output.exists()
            continue
        assert result.returncode == 0, result.stderr
        pattern = output.read_text(encoding="utf-8").removeprefix("GO_TEST_SELECTOR=").strip()
        selections.append({name for name in names if re.fullmatch(pattern, name)})
    core, catalog = selections
    assert core == names - {"TestSDLCatalogParityModel"}
    assert catalog == {"TestSDLCatalogParityModel"}
    assert core.isdisjoint(catalog)
    assert core | catalog == names


@pytest.mark.parametrize("layout", ["single-root", "single-named", "multiple-named"])
@pytest.mark.parametrize(
    "defect",
    [
        "none",
        "extra-group",
        "duplicate-package",
        "missing-counters",
        "missing-statement",
        "below-floor",
        "missing-proof-metadata",
        "missing-mcrl2-counters",
        "missing-research-metadata",
        "missing-research-counters",
        "tooling-coverage",
        "product-coverage",
        "missing-product-metadata",
        "missing-product-counters",
    ],
)
def test_go_coverage_reducer_handles_download_layouts_and_refuses_incomplete_data(
    tmp_path: Path, layout: str, defect: str
) -> None:
    """Exercise the real reducer shell; the Go stub supplies fixed native-tool outputs."""

    reducer = _named_step(_load(CANONICAL_PATH)["jobs"]["go"], "Merge complete module coverage and enforce the floor")[
        "run"
    ]
    groups = 2 if layout == "multiple-named" else 1
    root = tmp_path / "go-shards"
    profiles = []
    packages = []
    for index in range(groups):
        directory = root if layout == "single-root" else root / f"group-{index}"
        data = directory / "data"
        data.mkdir(parents=True)
        (data / "covmeta.test").write_text("metadata", encoding="utf-8")
        if defect != "missing-counters":
            (data / "covcounters.test").write_text("counters", encoding="utf-8")
        package = f"example/package{index}"
        packages.append(package)
        inventory = [package, package] if defect == "duplicate-package" else [package]
        (directory / "packages.txt").write_text("\n".join(inventory) + "\n", encoding="utf-8")
        profile = f"{package}/source.go:1.1,2.2 1 1\n"
        profiles.append(profile)
        (directory / "package-profile.out").write_text("mode: atomic\n" + profile, encoding="utf-8")
    if defect == "extra-group":
        extra = root / "unexpected" / "data" if layout == "single-root" else root / "data"
        extra.mkdir(parents=True)
    supplemental = defect in {
        "missing-proof-metadata",
        "missing-mcrl2-counters",
        "missing-research-metadata",
        "missing-research-counters",
        "tooling-coverage",
    }
    for exercise in ("proof", "mcrl2", "research", "research-replay"):
        directory = tmp_path / "go-tool-execution" / f"go-tool-execution-coverage-{exercise}-admitted"
        directory.mkdir(parents=True)
        if defect != f"missing-{exercise}-metadata":
            (directory / "covmeta.test").write_text("metadata", encoding="utf-8")
        if defect != f"missing-{exercise}-counters":
            (directory / "covcounters.test").write_text("counters", encoding="utf-8")
    product = defect in {"product-coverage", "missing-product-metadata", "missing-product-counters"}
    directory = tmp_path / "go-product-execution"
    directory.mkdir()
    if defect != "missing-product-metadata":
        (directory / "covmeta.test").write_text("metadata", encoding="utf-8")
    if defect != "missing-product-counters":
        (directory / "covcounters.test").write_text("counters", encoding="utf-8")
    merged = profiles[:-1] if defect == "missing-statement" else profiles
    (tmp_path / "merged.out").write_text("mode: atomic\n" + "".join(merged), encoding="utf-8")
    (tmp_path / "packages.list").write_text("\n".join(packages) + "\n", encoding="utf-8")
    binary = tmp_path / "bin"
    binary.mkdir()
    go = binary / "go"
    go.write_text(
        '#!/bin/sh\nset -eu\ncase "$*" in\n'
        '"list ./...") cat "$RUNNER_TEMP/packages.list" ;;\n'
        '"tool covdata merge "*) printf "%s\\n" "$4" > "$RUNNER_TEMP/merge-inputs" ;;\n'
        '"tool covdata textfmt "*) cp "$RUNNER_TEMP/merged.out" cover.out ;;\n'
        '"tool cover -func=cover.out") printf "total: (statements) %s%%\\n" "$TEST_COVERAGE" ;;\n'
        "*) exit 99 ;;\nesac\n",
        encoding="utf-8",
    )
    go.chmod(0o700)
    environment = dict(
        os.environ,
        RUNNER_TEMP=str(tmp_path),
        EXPECTED_GROUPS=str(groups),
        TOOLING_COVERAGE="true" if supplemental else "false",
        PRODUCT_COVERAGE="true" if product else "false",
        COVERAGE_REF="admitted",
        TEST_COVERAGE="89.9" if defect == "below-floor" else "91.0",
    )
    environment["PATH"] = str(binary) + os.pathsep + environment["PATH"]
    result = subprocess.run(
        ["bash", "-c", reducer], cwd=tmp_path, env=environment, capture_output=True, text=True, check=False
    )
    assert (result.returncode == 0) == (defect in {"none", "tooling-coverage", "product-coverage"}), (
        result.stdout + result.stderr
    )
    if result.returncode == 0:
        assert "Go module statement coverage 91.0%" in result.stdout
        inputs = (tmp_path / "merge-inputs").read_text(encoding="utf-8")
        for exercise in ("proof", "mcrl2", "research", "research-replay"):
            assert (f"go-tool-execution-coverage-{exercise}-admitted" in inputs) == supplemental
        assert ("go-product-execution" in inputs) == product
    if defect in {"missing-product-metadata", "missing-product-counters"}:
        assert "Missing native crossing observation coverage" in result.stderr
    if defect in {
        "missing-proof-metadata",
        "missing-mcrl2-counters",
        "missing-research-metadata",
        "missing-research-counters",
    }:
        assert f"Missing native Go coverage data for {defect.split('-')[1]}" in result.stderr


def test_tooling_gate_collects_native_coverage_without_changing_proof_identity() -> None:
    jobs = _load(CANONICAL_PATH)["jobs"]
    go = jobs["go"]
    receive = _named_step(go, "Collect proof, capture and model-check coverage")
    assert receive["if"] == "matrix.name == 'tooling'"
    assert receive["with"]["pattern"] == "go-tool-execution-coverage-*-${{ inputs.ref }}"
    for job, artifact, step in (
        ("go-proof", "proof", "Retain the native Go proof and capture coverage"),
        ("go-model-check", "mcrl2", "Carry covered model-tool execution"),
    ):
        assert job in go["needs"]
        upload = _named_step(jobs[job], step)
        assert upload["with"]["name"] == f"go-tool-execution-coverage-{artifact}-" + "${{ inputs.ref }}"
        assert upload["with"]["if-no-files-found"] == "error"
    proof = _named_step(jobs["go-proof"], "Replay the locked Isabelle proof and qualify Go proof input")["run"]
    assert '"${proof}/prooftool" proof check --build-record' in proof
    assert '"${proof}/prooftool-coverage" isabelle verify' in proof
    assert 'jq -cS .result "${proof}/replay.json" | cmp' in proof


def test_go_architecture_check_runs_once_from_the_repository_root() -> None:
    """The ADR-124 check runs in the canonical graph, and the gate requires it."""

    workflow = _load(CANONICAL_PATH)
    job = workflow["jobs"]["go-architecture"]
    assert job["env"] == {"GOTOOLCHAIN": "local", "GOFLAGS": "-mod=readonly", "GOWORK": "off"}
    assert "strategy" not in job
    prepare = _named_step(job, "Prepare pinned dependencies for offline API inspection")
    assert "go -C implementations/go mod download" in prepare["run"]
    assert "go -C implementations/tooling/go mod download" in prepare["run"]
    assert job["steps"].index(prepare) < job["steps"].index(
        _named_step(job, "Check the Go code against the architecture model")
    )
    check = _named_step(job, "Check the Go code against the architecture model")
    assert "working-directory" not in check
    assert '"${RUNNER_TEMP}/go-tools/archcheck"' in check["run"]
    install = _named_step(job, "Install the locked Go toolchain")
    assert install["run"] == _named_step(workflow["jobs"]["go"], "Install the locked Go toolchain")["run"]
    assert "go-architecture" in workflow["jobs"]["gate"]["needs"]


def test_parity_corpus_check_runs_in_the_gate_and_uploads_a_fresh_corpus() -> None:
    """The Python implementation must reproduce the golden parity corpus (issue #1778)."""

    workflow = _load(CANONICAL_PATH)
    job = workflow["jobs"]["parity-corpus"]
    check = _named_step(job, "Check that the Python implementation reproduces the corpus")
    assert "python -m coverage run" in check["run"]
    assert "-m tools.parity_corpus check" in check["run"]
    assert '--data-file="${RUNNER_TEMP}/.coverage.parity"' in check["run"]
    coverage = _named_step(job, "Retain recorder coverage data")
    assert coverage["with"]["name"] == "coverage-parity-${{ inputs.ref }}"
    assert coverage["with"]["include-hidden-files"] is True
    assert coverage["with"]["if-no-files-found"] == "error"
    upload = _named_step(job, "Upload the recorded corpus")
    assert upload["if"] == "failure() && steps.scan.outcome == 'success'"
    assert check["continue-on-error"] is True
    assert "--require-complete" in check["run"]
    assert "--raw-input-dir" in check["run"]
    assert job["needs"] == "parity-inputs"
    inputs = workflow["jobs"]["parity-inputs"]
    assert inputs["strategy"]["matrix"]["shard"] == list(range(8))
    capture = _named_step(inputs, "Collect public inputs from the Python tests")
    assert "tools.pytest_shard_plugin" in capture["env"]["PYTEST_PLUGINS"]
    assert "--shard-count=8" in capture["run"]
    receive = _named_step(job, "Receive public regression inputs")
    assert receive["with"]["merge-multiple"] is True
    assert receive["with"]["pattern"] == "parity-inputs-*-${{ inputs.ref }}"
    scan = _named_step(job, "Scan decoded corpus inputs before retaining compressed data")
    assert "tools.parity_storage scan" in scan["run"]
    enforce = _named_step(job, "Enforce corpus reproduction")
    assert enforce["if"] == "steps.corpus.outcome != 'success'"
    assert enforce["run"] == "exit 1"
    assert "parity-corpus" in workflow["jobs"]["gate"]["needs"]


def test_phase_e_finalizes_go_integration_deliveries() -> None:
    workflow = _load(WORKFLOWS / "ground-control-phase-e.yml")
    assert "go-cutover" in workflow["on"]["pull_request"]["branches"]
    assert workflow["on"]["pull_request"]["types"] == ["closed"]
    assert "github.event.pull_request.merged == true" in workflow["jobs"]["finalize"]["if"]


def test_every_canonical_job_waits_for_the_trusted_ref_gate() -> None:
    """Each job that checks out inputs.ref runs only after trust-ref admits it (CWE-349)."""

    jobs = _load(CANONICAL_PATH)["jobs"]

    def needs(name: str) -> list[str]:
        value = jobs[name].get("needs") or []
        return [value] if isinstance(value, str) else list(value)

    def reaches_gate(name: str, seen: frozenset[str] = frozenset()) -> bool:
        return any(
            dependency == "trust-ref" or (dependency not in seen and reaches_gate(dependency, seen | {name}))
            for dependency in needs(name)
        )

    assert "ref" not in str(jobs["trust-ref"]["steps"][0].get("with", {}))
    assert "ref" not in jobs["go-proof"]["steps"][0]["with"]
    assert jobs["go-proof"]["steps"][1]["name"] == "Select the admitted proof commit"
    assert [name for name in jobs if name != "trust-ref" and not reaches_gate(name)] == []


def _git(repository: Path, *arguments: str) -> str:
    return subprocess.run(
        ["git", *arguments], cwd=repository, check=True, capture_output=True, text=True
    ).stdout.strip()


@pytest.mark.integration
@pytest.mark.parametrize("phase", ["trust-ref", "go-proof", "native-research-capture"])
@pytest.mark.parametrize(
    ("requested", "exit_code", "message"),
    [
        ("trigger", 0, "is the triggering commit"),
        ("ancestor", 0, "is in the history of"),
        ("sibling", 1, "Refusing"),
        ("absent", 1, "Refusing"),
        ("uppercase", 1, "full lowercase commit SHA"),
    ],
)
def test_trusted_ref_gate_admits_only_the_triggering_history(
    tmp_path: Path, requested: str, exit_code: int, message: str, phase: str
) -> None:
    if shutil.which("bash") is None or shutil.which("git") is None:
        pytest.skip("the trusted-ref gate requires bash and git")
    repository = tmp_path / "repository"
    repository.mkdir()
    environment = {
        **os.environ,
        "GIT_AUTHOR_NAME": "t",
        "GIT_AUTHOR_EMAIL": "t@example.com",
        "GIT_COMMITTER_NAME": "t",
        "GIT_COMMITTER_EMAIL": "t@example.com",
    }
    subprocess.run(["git", "init", "-q", "-b", "main"], cwd=repository, check=True, env=environment)
    for message_text in ("ancestor", "trigger"):
        subprocess.run(
            ["git", "commit", "-q", "--allow-empty", "--no-gpg-sign", "-m", message_text],
            cwd=repository,
            check=True,
            env=environment,
        )
    trigger, ancestor = _git(repository, "rev-parse", "HEAD"), _git(repository, "rev-parse", "HEAD^")
    subprocess.run(["git", "checkout", "-q", "-b", "other", ancestor], cwd=repository, check=True, env=environment)
    subprocess.run(
        ["git", "commit", "-q", "--allow-empty", "--no-gpg-sign", "-m", "sibling"],
        cwd=repository,
        check=True,
        env=environment,
    )
    sibling = _git(repository, "rev-parse", "HEAD")
    refs = {
        "trigger": trigger,
        "ancestor": ancestor,
        "sibling": sibling,
        "absent": "f" * 40,
        "uppercase": trigger.upper(),
    }
    job = _load(CANONICAL_PATH)["jobs"][phase]
    if phase in {"go-proof", "native-research-capture"}:
        _git(repository, "switch", "--detach", trigger)
        step_name = "Select the admitted proof commit" if phase == "go-proof" else "Select the admitted research commit"
    else:
        step_name = "Admit only the triggering commit or its history"
    script = _named_step(job, step_name)["run"]
    completed = subprocess.run(
        ["bash", "-c", script],
        cwd=repository,
        check=False,
        capture_output=True,
        text=True,
        env={**environment, "REQUESTED_REF": refs[requested], "TRIGGER_SHA": trigger, "GITHUB_SHA": trigger},
    )
    assert completed.returncode == exit_code, completed.stderr
    if phase in {"go-proof", "native-research-capture"}:
        assert _git(repository, "rev-parse", "HEAD") == (refs[requested] if exit_code == 0 else trigger)
        if exit_code != 0:
            assert message in completed.stderr
    else:
        assert message in completed.stdout + completed.stderr


@pytest.mark.integration
@pytest.mark.parametrize("reference_state", ["missing", "present", "invalid", "unavailable"])
def test_product_recorder_fetches_only_its_pinned_reference(tmp_path: Path, reference_state: str) -> None:
    if any(shutil.which(command) is None for command in ("bash", "git", "jq")):
        pytest.skip("the pinned-reference check requires bash, git and jq")
    origin = tmp_path / "origin"
    origin.mkdir()
    _git(origin, "init", "-q", "-b", "main")
    _git(origin, "config", "user.name", "t")
    _git(origin, "config", "user.email", "t@example.com")
    for message in ("base", "reference"):
        _git(origin, "commit", "-q", "--allow-empty", "--no-gpg-sign", "-m", message)
    reference = _git(origin, "rev-parse", "HEAD")
    _git(origin, "switch", "-c", "candidate", "HEAD^")
    _git(origin, "branch", "-D", "main")
    repository = tmp_path / "candidate"
    _git(tmp_path, "clone", "--no-local", "--single-branch", "--branch", "candidate", str(origin), str(repository))
    candidate = _git(repository, "rev-parse", "HEAD")
    assert subprocess.run(["git", "cat-file", "-e", reference], cwd=repository, capture_output=True).returncode != 0
    if reference_state == "present":
        _git(repository, "fetch", "--no-tags", "origin", reference)
        _git(repository, "remote", "set-url", "origin", str(tmp_path / "unavailable-origin"))
    elif reference_state == "invalid":
        reference = "HEAD"
    elif reference_state == "unavailable":
        reference = "f" * 40
    fixture = repository / "implementations/go/contract/admission/testdata/sdl-constructors.json"
    fixture.parent.mkdir(parents=True)
    fixture.write_text(json.dumps({"reference": reference}), encoding="utf-8")
    job = _load(CANONICAL_PATH)["jobs"]["go"]
    step = _named_step(job, "Fetch the pinned SDL constructor reference")
    assert step["if"] == "matrix.name == 'product'"
    assert job["steps"].index(step) < job["steps"].index(_named_step(job, "Record independent SDL formatter bytes"))
    completed = subprocess.run(["bash", "-c", step["run"]], cwd=repository, capture_output=True, text=True, check=False)
    assert (completed.returncode == 0) is (reference_state in {"missing", "present"}), completed.stderr
    assert _git(repository, "rev-parse", "HEAD") == candidate
    if completed.returncode == 0:
        assert _git(repository, "cat-file", "-t", reference) == "commit"


def test_native_research_capture_binds_the_trusted_build_and_required_gate() -> None:
    workflow = _load(CANONICAL_PATH)
    job = workflow["jobs"]["native-research-capture"]
    assert job["needs"] == "trust-ref"
    assert set(job["strategy"]["matrix"]["family"]) == {"formal-semantic-validation", "specification-coverage"}
    build = _named_step(job, "Build and independently pin the native producer inputs")
    collect = _named_step(job, "Collect native observations from the pinned build")
    replay = _named_step(job, "Replay and export the source-bound native candidate")
    assert job["steps"].index(build) < job["steps"].index(collect) < job["steps"].index(replay)
    assert "sha256sum" in build["run"]
    assert "SHA256SUMS" in build["run"]
    sandbox = _named_step(job, "Install and verify the research replay sandbox")
    assert job["steps"].index(sandbox) < job["steps"].index(collect)
    assert "bwrap --unshare-net --unshare-pid" in sandbox["run"]
    assert "apparmor-profiles" in sandbox["run"]
    assert "sudo apparmor_parser --replace /usr/share/apparmor/extra-profiles/bwrap-userns-restrict" in sandbox["run"]
    assert "sysctl" not in sandbox["run"]
    assert replay["run"] == 'bash "${GITHUB_WORKSPACE}/workflow-source/.github/actions/research-capture/candidate.sh"'
    assert job["defaults"]["run"]["working-directory"] == "candidate"
    candidate = _named_step(job, "Checkout the candidate research sources")
    launcher = _named_step(job, "Checkout the reviewed research launcher")
    assert candidate["with"]["ref"] == "${{ github.sha }}"
    assert candidate["with"]["path"] == "candidate"
    assert launcher["with"]["ref"] == "${{ github.workflow_sha }}"
    assert launcher["with"]["path"] == "workflow-source"
    assert replay["env"]["PRODUCER_CHECKOUT"] == "${{ github.workspace }}/candidate"
    assert replay["working-directory"] == "workflow-source"
    install = _named_step(job, "Install the locked Go toolchain and analysis solver")
    assert install["working-directory"] == "workflow-source"
    assert 'go -C "${GITHUB_WORKSPACE}/workflow-source/implementations/tooling/go" build' in build["run"]
    assert "workflow-revision.txt" in build["run"]
    upload = _named_step(job, "Upload the replayed native candidate")
    assert upload["with"]["path"] == "${{ steps.native-capture.outputs.directory }}"
    assert upload["with"]["if-no-files-found"] == "error"
    assert "go list" not in collect["run"]  # The collection step consumes the separately pinned build closure.
    for key in ("instrument", "observer", "solver", "source-inventory", "replay-inputs"):
        assert replay["env"][key.upper().replace("-", "_") + "_SHA256"].startswith("${{ steps.")
    for key in ("OBSERVER_CLOSURE_SHA256", "INSTRUMENT_CLOSURE_SHA256"):
        assert collect["env"][key].startswith("${{ steps.build.outputs.")
        assert key in collect["run"]
    gate = workflow["jobs"]["gate"]
    assert "native-research-capture" in gate["needs"]
    assert gate["steps"][0]["env"]["NATIVE_RESEARCH_RESULT"] == "${{ needs.native-research-capture.result }}"
