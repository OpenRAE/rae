"""Native release trust boundaries and executed provenance payload (#1802)."""

from __future__ import annotations

import json
import os
import re
import subprocess
from pathlib import Path
from typing import Any

import pytest
import yaml

ROOT = Path(__file__).resolve().parents[3]
ACTIVE = ROOT / ".github/workflows/go-release.yml"
PREPARED = ROOT / "implementations/tooling/release"


def load(path: Path) -> dict[str, Any]:
    value = yaml.safe_load(path.read_text(encoding="utf-8"))
    assert isinstance(value, dict)
    if True in value:
        value["on"] = value.pop(True)
    return value


@pytest.mark.parametrize("path", [ACTIVE, PREPARED / "go-release.yml"])
def test_native_release_preserves_protected_code_and_complete_dependencies(path: Path) -> None:
    workflow = load(path)
    assert workflow["permissions"] == {"contents": "read"}
    jobs = workflow["jobs"]
    assert "refs/heads/main" in jobs["resolve"]["if"]
    assert jobs["verify-source"]["uses"] == "./.github/workflows/canonical-verification.yml"
    assert jobs["verify-source"]["with"]["ref"] == "${{ needs.resolve.outputs.source_sha }}"
    for name in ("build", "attest", "admit"):
        job = jobs[name]
        assert "always()" in job["if"]
        for dependency in job["needs"]:
            assert f"needs.{dependency}.result == 'success'" in job["if"]
        assert not job.get("continue-on-error")
        assert all(not step.get("continue-on-error") for step in job["steps"])
    assert jobs["attest"]["permissions"] == {"contents": "read", "attestations": "write", "id-token": "write"}
    assert all("checkout" not in step.get("uses", "") for step in jobs["attest"]["steps"])
    for name in ("build", "admit"):
        job = jobs[name]
        assert job["permissions"] == {"contents": "read"}
        sandbox = next(step for step in job["steps"] if step.get("name") == "Require the candidate execution sandbox")
        assert "bubblewrap util-linux apparmor-profiles" in sandbox["run"]
        assert "/usr/bin/bwrap --unshare-all --unshare-user --disable-userns" in sandbox["run"]
        assert job["env"] == {"GOENV": "off", "GOWORK": "off", "GOTOOLCHAIN": "local", "GOFLAGS": "-mod=readonly"}
        checkout = next(step for step in job["steps"] if step.get("uses", "").startswith("actions/checkout@"))
        assert checkout["with"]["ref"] == "${{ github.workflow_sha }}"
        assert checkout["with"]["persist-credentials"] is False
        # build-sdl and verify-sdl read Git history from both checkouts.
        assert checkout["with"]["fetch-depth"] == 0
        candidate = [step for step in job["steps"] if step.get("with", {}).get("path") == "candidate"]
        assert len(candidate) == 1
        assert candidate[0]["with"] == {
            "ref": "${{ needs.resolve.outputs.source_sha }}",
            "fetch-depth": 0,
            "path": "candidate",
            "persist-credentials": False,
        }
    admission = next(
        step
        for step in jobs["admit"]["steps"]
        if step.get("id") == "admit" or step.get("name") == "Admit with protected code and policy"
    )
    assert '--repo-root "${GITHUB_WORKSPACE}"' in admission["run"]
    assert "--candidate-root" not in admission["run"]
    assert "--emit-subjects" in admission["run"]


def test_active_release_prepares_sdl_inputs_without_activation() -> None:
    jobs = load(ACTIVE)["jobs"]
    sandboxes = []
    for name, command in (("build", "build"), ("admit", "verify")):
        steps = jobs[name]["steps"]
        sandboxes.append(next(step for step in steps if step.get("name") == "Require the candidate execution sandbox"))
        script = next(
            step["run"] for step in steps if '"${RUNNER_TEMP}/releaseevidence" ' + command in step.get("run", "")
        )
        assert f'"${{RUNNER_TEMP}}/releaseevidence" {command} --repo-root' in script
        assert "build-sdl" not in script
        assert "verify-sdl" not in script
    assert sandboxes[0] == sandboxes[1]
    activation = (ROOT / "docs/migration/go-cutover.md").read_text(encoding="utf-8")
    assert 'Add `--candidate-root "${GITHUB_WORKSPACE}/candidate"` to `verify-sdl`.' in activation
    # The active dry run cannot publish, so it must precede the prepared publisher.
    assert activation.index("### Run the protected dry run") < activation.index("### Install the publisher")
    assert "Replace `.github/workflows/go-release.yml`" in activation[activation.index("### Install the publisher") :]


def test_native_dry_run_and_prepared_publisher_have_separate_authority() -> None:
    active = load(ACTIVE)
    assert set(active["on"]) == {"workflow_dispatch", "push"}
    assert set(active["jobs"]) == {"resolve", "verify-source", "build", "attest", "admit"}
    assert "refs/heads/go-cutover" in active["jobs"]["resolve"]["if"]
    production = load(PREPARED / "go-release.yml")["jobs"]
    authorized = production["publication-authorized"]
    assert "inputs.publish" in authorized["if"]
    assert "github.ref == 'refs/heads/main'" in authorized["if"]
    for name in authorized["needs"]:
        assert f"needs.{name}.result == 'success'" in authorized["if"]
    assert production["publish"]["uses"] == "./.github/workflows/go-publish.yml"
    assert "needs.publication-authorized.result == 'success'" in production["publish"]["if"]
    publisher = load(PREPARED / "go-publish.yml")["jobs"]["publish-github"]
    assert publisher["permissions"] == {"contents": "write"}
    assert all("checkout" not in step.get("uses", "") for step in publisher["steps"])
    script = next(step["run"] for step in publisher["steps"] if "run" in step)
    assert "--clobber" not in script
    assert "go build" not in script
    assert "git checkout" not in script
    assert "repos/${GITHUB_REPOSITORY}/releases/" in script
    for path in (ACTIVE, PREPARED / "go-release.yml", PREPARED / "go-publish.yml", PREPARED / "release-please.yml"):
        for job in load(path)["jobs"].values():
            for reference in [job.get("uses", ""), *(step.get("uses", "") for step in job.get("steps", []))]:
                assert (
                    not reference
                    or reference.startswith("./.github/workflows/")
                    or re.fullmatch(r"[^@]+@[0-9a-f]{40}", reference)
                )


@pytest.mark.parametrize("path", [ACTIVE, PREPARED / "go-release.yml"])
def test_native_provenance_script_binds_candidate_and_run(tmp_path: Path, path: Path) -> None:
    attester = load(path)["jobs"]["attest"]
    script = next(step["run"] for step in attester["steps"] if "run" in step)
    action = next(step for step in attester["steps"] if step.get("uses", "").startswith("actions/attest"))
    assert action["with"]["predicate-type"] == "https://slsa.dev/provenance/v1"
    assert action["with"]["predicate-path"] == "${{ runner.temp }}/provenance.json"
    assert action["with"]["subject-path"].split() == ["dist/*", "evidence/*"]
    names = {
        "dist": ["rae-0.1.0-source.tar.gz", "raes-mcp-0.1.0-linux-amd64.tar.gz"],
        "evidence": [
            "build-inventory.json",
            "release-evidence-index.json",
            "rae-0.1.0-source.tar.gz.cdx.json",
            "raes-mcp-0.1.0-linux-amd64.tar.gz.cdx.json",
        ],
    }
    for directory, files in names.items():
        (tmp_path / directory).mkdir()
        for filename in files:
            (tmp_path / directory / filename).write_bytes(b"transported subject")
    env = {
        **os.environ,
        "RUNNER_TEMP": str(tmp_path),
        "SOURCE_SHA": "a" * 40,
        "RELEASE_TAG": "implementations/go/v0.1.0",
        "GITHUB_REPOSITORY": "OpenRAE/rae",
        "GITHUB_WORKFLOW_REF": "OpenRAE/rae/.github/workflows/go-release.yml@refs/heads/main",
        "GITHUB_WORKFLOW_SHA": "b" * 40,
        "GITHUB_SERVER_URL": "https://github.com",
        "GITHUB_RUN_ID": "42",
        "GITHUB_RUN_ATTEMPT": "2",
    }
    result = subprocess.run(["bash", "-c", script], cwd=tmp_path, env=env, capture_output=True, check=False)
    assert result.returncode == 0, result.stderr
    predicate = json.loads((tmp_path / "provenance.json").read_text())
    assert predicate["buildDefinition"]["resolvedDependencies"] == [
        {"uri": "git+https://github.com/OpenRAE/rae", "digest": {"gitCommit": "a" * 40}}
    ]
    # GitHub refuses an attestation when the branch, repository and path are not separate.
    assert predicate["buildDefinition"]["externalParameters"] == {
        "workflow": {
            "ref": "refs/heads/main",
            "repository": "https://github.com/OpenRAE/rae",
            "path": ".github/workflows/go-release.yml",
        }
    }
    assert predicate["buildDefinition"]["internalParameters"] == {"workflow_sha": "b" * 40}
    assert (
        predicate["runDetails"]["metadata"]["invocationId"]
        == "https://github.com/OpenRAE/rae/actions/runs/42/attempts/2"
    )
    (tmp_path / "evidence/release-evidence-index.json").unlink()
    result = subprocess.run(["bash", "-c", script], cwd=tmp_path, env=env, capture_output=True, check=False)
    assert result.returncode != 0


def test_native_reference_inventory_names_every_reference_case_once() -> None:
    import ast
    from collections import Counter

    inventory = json.loads((PREPARED / "reference-cases.json").read_text())
    grouped: dict[str, list[str]] = {}
    for group in inventory["groups"]:
        grouped.setdefault(group["reference_file"], []).extend(group["cases"])
        assert group["reason"]
        assert group["disposition"] in {"native-equivalent", "python-only", "retained", "retained-and-native"}
    for filename, cases in grouped.items():
        tree = ast.parse((ROOT / filename).read_text())
        expected = [
            node.name for node in tree.body if isinstance(node, ast.FunctionDef) and node.name.startswith("test_")
        ]
        assert Counter(cases) == Counter(expected), filename


def test_native_reference_comparison_is_required_by_frozen_lane() -> None:
    workflow = load(ROOT / ".github/workflows/canonical-verification.yml")
    matches = [
        step
        for job in workflow["jobs"].values()
        for step in job.get("steps", [])
        if step.get("name") == "Compare the native release verifier with frozen Python"
    ]
    assert len(matches) == 1
    step = matches[0]
    assert step["if"] == "matrix.mode == 'reference'"
    assert (
        step["env"]["GOVERNANCE_REFERENCE_PYTHON"] == "${{ github.workspace }}/implementations/python/.venv/bin/python"
    )
    assert 'test -x "${GOVERNANCE_REFERENCE_PYTHON}"' in step["run"]
    assert "./internal/release" in step["run"]
    assert "-run '^TestNativeVerifierMatchesFrozenPythonReference$'" in step["run"]
    assert "-test.gocoverdir=" in step["run"]
    assert not step.get("continue-on-error")
    isolation = [
        step
        for job in workflow["jobs"].values()
        for step in job.get("steps", [])
        if step.get("name") == "Check active Python release smoke isolation"
    ]
    assert len(isolation) == 1
    assert isolation[0]["env"]["RAES_REQUIRE_RELEASE_SANDBOX"] == "1"
    assert "implementations/python/tests/test_release_smoke_sandbox.py" in isolation[0]["run"]
    assert not isolation[0].get("continue-on-error")


def test_native_dry_run_is_available_on_its_protected_integration_branch() -> None:
    workflow = load(ACTIVE)
    push = workflow["on"]["push"]
    assert push["branches"] == ["go-cutover"]
    assert ".github/workflows/go-release.yml" in push["paths"]
    resolve = next(step for step in workflow["jobs"]["resolve"]["steps"] if step.get("id") == "resolve")
    assert (
        resolve["env"]["INPUT_TAG"] == "${{ github.event_name == 'push' && 'implementations/go/v0.0.0' || inputs.tag }}"
    )


def test_candidate_go_gate_has_read_only_cache_capability() -> None:
    workflow = load(ROOT / ".github/workflows/canonical-verification.yml")
    gate = workflow["jobs"]["go"]
    assert "trust-ref" in gate["needs"]
    assert gate["cache-mode"] == "read"
    assert all(not step.get("uses", "").startswith("actions/cache/save@") for step in gate["steps"])
