"""Structural checks for public-project security and enrollment metadata."""

from __future__ import annotations

import json
import re
import subprocess
import tomllib
from pathlib import Path

import pytest
import yaml

REPO_ROOT = Path(__file__).resolve().parents[3]


def test_scorecard_workflow_is_pinned_least_privilege_and_publishes_sarif() -> None:
    workflow_path = REPO_ROOT / ".github" / "workflows" / "scorecard.yml"
    source = workflow_path.read_text(encoding="utf-8")
    workflow = yaml.safe_load(source)
    triggers = workflow.get("on", workflow.get(True))

    assert workflow["permissions"] == {}
    assert "pull_request_target" not in triggers
    assert "workflow_dispatch" not in triggers
    assert triggers["schedule"] == [{"cron": "17 3 * * 1"}]
    # A release commit only touches Release Please-managed files (#1266); the set
    # is kept identical across workflows by test_release_workflows.py.
    assert triggers["push"] == {
        "branches": ["main"],
        "paths-ignore": [
            "CHANGELOG.md",
            ".release-please-manifest.json",
            "implementations/python/packages/raes/_version.py",
            "implementations/go/internal/base/release/release.go",
        ],
    }
    assert triggers["branch_protection_rule"] is None
    analysis = workflow["jobs"]["analysis"]
    assert analysis["runs-on"] == "ubuntu-24.04"
    assert analysis["permissions"] == {
        "contents": "read",
        "security-events": "write",
        "id-token": "write",
    }
    scorecard_step = next(
        step for step in analysis["steps"] if step.get("uses", "").startswith("ossf/scorecard-action@")
    )
    assert scorecard_step["uses"] == ("ossf/scorecard-action@fa7117db83c52d787ae5a89f350999701505d78e")
    assert scorecard_step["with"] == {
        "results_file": "results.sarif",
        "results_format": "sarif",
        "publish_results": "true",
    }
    harden_step = next(
        step for step in analysis["steps"] if step.get("uses", "").startswith("step-security/harden-runner@")
    )
    assert harden_step["with"] == {"egress-policy": "audit"}
    artifact_step = next(
        step for step in analysis["steps"] if step.get("uses", "").startswith("actions/upload-artifact@")
    )
    assert artifact_step["if"] == "${{ always() }}"
    assert artifact_step["with"]["retention-days"] == 5
    sarif_step = next(
        step for step in analysis["steps"] if step.get("uses", "").startswith("github/codeql-action/upload-sarif@")
    )
    assert sarif_step["if"] == "${{ always() }}"
    assert "SCORECARD_TOKEN" not in source
    for match in re.finditer(r"^\s*uses:\s*([^#\s]+)", source, re.MULTILINE):
        assert re.fullmatch(r"[^@]+@[0-9a-f]{40}", match.group(1))


def test_scorecard_badge_is_backed_by_recorded_live_evidence() -> None:
    readme = (REPO_ROOT / "README.md").read_text(encoding="utf-8")
    evidence = (REPO_ROOT / "docs" / "decisions" / "issue-839-scorecard-evidence.md").read_text(encoding="utf-8")

    badge = "https://api.securityscorecards.dev/projects/github.com/OpenRAE/rae/badge"
    assert badge in readme
    assert "https://github.com/OpenRAE/rae/actions/runs/34099892356" in evidence
    assert "056fe65c57d1489489cff978019011f284106ba9" in evidence
    assert "HTTP 200 with SVG media type" in evidence


def test_best_practices_proposal_is_factual_about_single_maintainer_limits() -> None:
    proposal = json.loads((REPO_ROOT / ".bestpractices.json").read_text(encoding="utf-8"))

    assert proposal["repo_url"] == "https://github.com/OpenRAE/rae"
    assert proposal["license"] == "MIT"
    assert proposal["bus_factor_status"] == "Unmet"
    assert proposal["two_person_review_status"] == "Unmet"
    assert "one maintainer" in proposal["bus_factor_justification"].casefold()
    assert "badge" not in proposal


def test_live_repository_identity_uses_openrae_owner() -> None:
    ground_control = yaml.safe_load((REPO_ROOT / ".ground-control.yaml").read_text(encoding="utf-8"))
    mcp = json.loads((REPO_ROOT / ".mcp.json").read_text(encoding="utf-8"))
    previous_owner = "RAE" + "System"

    assert ground_control["github_repo"] == "OpenRAE/rae"
    assert mcp["mcpServers"]["ground-control"]["env"]["GH_REPO"] == "OpenRAE/rae"

    for relative_path in (
        ".bestpractices.json",
        ".github/ISSUE_TEMPLATE/config.yml",
        "CONTRIBUTING.md",
        "README.md",
    ):
        source = (REPO_ROOT / relative_path).read_text(encoding="utf-8")
        assert f"github.com/{previous_owner}" not in source, relative_path
        assert f"{previous_owner}/rae" not in source, relative_path


def test_requirement_issue_links_use_current_repository_identity() -> None:
    previous_repository = ("RAE" + "System") + "/rae"
    requirement_files = sorted((REPO_ROOT / "docs/requirements").glob("*/requirement.md"))

    assert requirement_files
    for requirement_file in requirement_files:
        source = requirement_file.read_text(encoding="utf-8")
        assert previous_repository not in source, requirement_file.relative_to(REPO_ROOT)


def test_docs_workflow_builds_the_native_site() -> None:
    workflow = yaml.safe_load((REPO_ROOT / ".github" / "workflows" / "docs.yml").read_text(encoding="utf-8"))
    triggers = workflow.get("on", workflow.get(True))
    steps = workflow["jobs"]["build"]["steps"]
    assert "go-cutover" in triggers["pull_request"]["branches"]
    provision = next(step["run"] for step in steps if step.get("name") == "Install the locked Go toolchain")
    assert "-m tools.bootstrap_profile fetch-inputs" in provision
    assert "-m tools.bootstrap_profile install-go" in provision
    assert any(step.get("run", "").strip() == "make -C docs docs" for step in steps)


def test_docs_workflow_cannot_publish_generated_go_pages() -> None:
    workflow = yaml.safe_load((REPO_ROOT / ".github" / "workflows" / "docs.yml").read_text(encoding="utf-8"))
    assert workflow["permissions"] == {"contents": "read"}
    for job in workflow["jobs"].values():
        assert job.get("permissions", workflow["permissions"]) == {"contents": "read"}
        assert "environment" not in job
        assert not any(
            step.get("uses", "").startswith(("actions/upload-pages-artifact@", "actions/deploy-pages@"))
            for step in job.get("steps", ())
        )


@pytest.mark.parametrize(("version_type", "version"), [("branch", "go-cutover"), ("external", "2082")])
def test_read_the_docs_cancels_pre_cutover_versions(version_type: str, version: str) -> None:
    rtd = yaml.safe_load((REPO_ROOT / ".readthedocs.yaml").read_text(encoding="utf-8"))
    commands = rtd["build"].get("jobs", {}).get("post_checkout", ())
    assert commands, "Read the Docs needs a cancellation step before it can build or upload Go pages"
    result = subprocess.run(
        ["bash", "-ec", "\n".join(commands)],
        cwd=REPO_ROOT,
        env={
            "PATH": "/usr/bin:/bin",
            "READTHEDOCS_VERSION_TYPE": version_type,
            "READTHEDOCS_GIT_IDENTIFIER": version,
            "READTHEDOCS_VERSION": version,
        },
        capture_output=True,
        text=True,
        timeout=30,
        check=False,
    )
    assert result.returncode == 183, result.stdout + result.stderr


def test_python_support_metadata_and_blocking_job_are_aligned() -> None:
    pyproject = tomllib.loads((REPO_ROOT / "implementations" / "python" / "pyproject.toml").read_text(encoding="utf-8"))
    project = pyproject["project"]
    supported = ["3.14"]

    assert project["requires-python"] == ">=3.14,<3.15"
    assert pyproject["tool"]["ruff"]["target-version"] == "py314"
    assert {
        classifier.removeprefix("Programming Language :: Python :: ")
        for classifier in project["classifiers"]
        if re.fullmatch(r"Programming Language :: Python :: 3\.\d+", classifier)
    } == set(supported)

    ci = yaml.safe_load((REPO_ROOT / ".github" / "workflows" / "ci.yml").read_text(encoding="utf-8"))
    distribution_job = ci["jobs"]["distribution"]
    assert distribution_job["name"] == "CPython 3.14 compatibility"
    assert distribution_job["env"] == {
        "UV_PYTHON": "3.14.7",
        "RAES_EXPECTED_PYTHON": "3.14",
        "RAES_PYTHON_CLOSURE_PROFILE": "public-linux-x86_64-cp314-all-extras",
        "RAES_PYTHON_COMPATIBILITY_SMOKE_ONLY": "1",
    }

    preview = yaml.safe_load(
        (REPO_ROOT / ".github" / "workflows" / "python-free-threaded-preview.yml").read_text(encoding="utf-8")
    )
    preview_job = preview["jobs"]["python-314t"]
    assert preview_job["continue-on-error"] is True
    assert preview_job["env"] == {
        "UV_PYTHON": "3.14.7t",
        "RAES_EXPECTED_PYTHON": "3.14",
        "RAES_EXPECT_FREE_THREADED": "1",
    }

    compatibility_lane = (REPO_ROOT / "tools" / "nox_support" / "compatibility_lanes.py").read_text(encoding="utf-8")
    assert 'assert is_gil_enabled() is False, "interpreter is not free-threaded"' in compatibility_lane
    assert 'assert is_gil_enabled() is True, "standard lane selected a free-threaded interpreter"' in compatibility_lane
