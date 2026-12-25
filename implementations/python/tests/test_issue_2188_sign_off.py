"""The `sign-off` check requires a Signed-off-by line on each new commit (#2188)."""

from __future__ import annotations

import os
import subprocess
from pathlib import Path

import pytest
import yaml

REPO_ROOT = Path(__file__).resolve().parents[3]
SIGNED = "fix: x\n\nSigned-off-by: A Person <a@example.com>"


def _environment() -> dict[str, str]:
    return {key: value for key, value in os.environ.items() if not key.startswith("GIT_")}


def _git(repo: Path, *args: str) -> str:
    identity = ("-c", "user.name=A Person", "-c", "user.email=a@example.com")
    return subprocess.run(
        ["git", *identity, *args],  # noqa: S607 - the workflow step uses the git on PATH
        cwd=repo,
        env={**_environment(), "GIT_CONFIG_GLOBAL": os.devnull},
        check=True,
        capture_output=True,
        text=True,
    ).stdout.strip()


def _commit(repo: Path, message: str) -> str:
    _git(repo, "commit", "--allow-empty", "-m", message)
    return _git(repo, "rev-parse", "HEAD")


def _check(repo: Path) -> subprocess.CompletedProcess[str]:
    workflow = yaml.safe_load((REPO_ROOT / ".github/workflows/sign-off.yml").read_text(encoding="utf-8"))
    script = workflow["jobs"]["sign-off"]["steps"][-1]["run"]
    return subprocess.run(
        ["bash", "-c", script],  # noqa: S607 - the workflow step is a bash script
        cwd=repo,
        env=_environment(),
        check=False,
        capture_output=True,
        text=True,
    )


@pytest.fixture
def repo(tmp_path: Path) -> Path:
    """Return a checkout with an unsigned commit that is already on `dev`."""

    _git(tmp_path, "init", "-b", "work")
    _commit(tmp_path, "chore: earlier commit")
    _git(tmp_path, "update-ref", "refs/remotes/origin/dev", "HEAD")
    return tmp_path


def test_signed_commits_pass(repo: Path) -> None:
    _commit(repo, SIGNED)
    completed = _check(repo)
    assert completed.returncode == 0, completed.stderr


def test_commits_on_an_integration_branch_are_not_new(repo: Path) -> None:
    assert _check(repo).returncode == 0


@pytest.mark.parametrize(
    "message",
    [
        "fix: x",
        "fix: x\n\nSigned-off-by:",
        "fix: x\n\nSigned-off-by: A Person",
        "fix: x\n\nIt has no Signed-off-by: A Person <a@example.com>",
    ],
)
def test_each_unsigned_commit_is_reported(repo: Path, message: str) -> None:
    unsigned = _commit(repo, message)
    signed = _commit(repo, SIGNED)
    completed = _check(repo)
    assert completed.returncode == 1
    assert unsigned in completed.stderr
    assert signed not in completed.stderr


def test_merge_commits_are_exempt_but_merged_commits_are_not(repo: Path) -> None:
    _git(repo, "switch", "-c", "side")
    _commit(repo, SIGNED)
    _git(repo, "switch", "work")
    _git(repo, "merge", "--no-ff", "--no-edit", "side")
    assert _check(repo).returncode == 0

    _git(repo, "switch", "side")
    unsigned = _commit(repo, "fix: x")
    _git(repo, "switch", "work")
    _git(repo, "merge", "--no-ff", "--no-edit", "side")
    completed = _check(repo)
    assert completed.returncode == 1
    assert unsigned in completed.stderr


def test_the_check_fails_when_git_fails(tmp_path: Path) -> None:
    assert _check(tmp_path).returncode != 0
