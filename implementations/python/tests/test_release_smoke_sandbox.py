"""Execute release smoke isolation against a private installed-Python fixture."""

from __future__ import annotations

import os
import subprocess
import sys
from pathlib import Path

import pytest
import yaml

ROOT = Path(__file__).resolve().parents[3]
HELPER = ROOT / "implementations/tooling/release-please/python-smoke-sandbox.sh"


@pytest.fixture(autouse=True)
def require_smoke_sandbox() -> None:
    try:
        result = subprocess.run(
            [
                "/usr/bin/bwrap",
                "--unshare-all",
                "--unshare-user",
                "--disable-userns",
                "--die-with-parent",
                "--new-session",
                "--clearenv",
                "--ro-bind",
                "/usr",
                "/usr",
                "--ro-bind-try",
                "/lib",
                "/lib",
                "--ro-bind-try",
                "/lib64",
                "/lib64",
                "/usr/bin/true",
            ],
            capture_output=True,
            check=False,
        )
        available = result.returncode == 0
    except OSError:
        available = False
    if not available:
        if os.environ.get("RAES_REQUIRE_RELEASE_SANDBOX") == "1":
            pytest.fail("the required release sandbox is unavailable")
        pytest.skip("requires the qualified Linux namespace sandbox")


def test_python_smoke_cannot_change_host_artifacts_and_reaps_children(tmp_path: Path) -> None:
    environment = tmp_path / "venv"
    subprocess.run([sys.executable, "-m", "venv", "--without-pip", str(environment)], check=True)
    sentinel = tmp_path / "artifact"
    sentinel.write_text("original")
    report = tmp_path / "conformance.json"
    report.write_text('{"passed":true,"cases":["fixture"]}')
    script = f'source "{HELPER}"\nrun_release_python_smoke "${{SMOKE_VENV}}/bin/python" -\n'
    candidate = f"""import json,os,subprocess,sys
from pathlib import Path
assert not Path({str(sentinel)!r}).exists()
try:
 Path({str(sentinel)!r}).write_text("changed")
except OSError:
 pass
assert "RELEASE_PRIVATE_SENTINEL" not in os.environ
assert json.loads(Path(os.environ["REPORT_PATH"]).read_text())["passed"]
assert os.environ["EXPECTED_VERSION"]=="12.0.0"
subprocess.Popen([sys.executable,"-c","import time;time.sleep(10)"],stdout=sys.stdout,stderr=sys.stderr)
print("installed candidate passed")
"""
    result = subprocess.run(
        ["/bin/bash", "-c", script],
        input=candidate,
        env={
            **os.environ,
            "SMOKE_VENV": str(environment),
            "RELEASE_SMOKE_PYTHON_PREFIX": str(Path(sys._base_executable).parent.parent),
            "EXPECTED_TAG": "v12.0.0",
            "RELEASE_SMOKE_REPORT": str(report),
            "RELEASE_PRIVATE_SENTINEL": "fixture-private-value",
        },
        capture_output=True,
        text=True,
        timeout=3,
        check=False,
    )
    assert result.returncode == 0, result.stderr
    assert result.stdout == "installed candidate passed\n"
    assert sentinel.read_text() == "original"


def test_python_smoke_refuses_a_program_outside_the_installed_environment(tmp_path: Path) -> None:
    script = f'source "{HELPER}"\nrun_release_python_smoke /usr/bin/true\n'
    result = subprocess.run(
        ["/bin/bash", "-c", script],
        env={
            **os.environ,
            "SMOKE_VENV": str(tmp_path),
            "EXPECTED_TAG": "v12.0.0",
            "RELEASE_SMOKE_REPORT": str(tmp_path / "absent"),
        },
        capture_output=True,
        text=True,
        check=False,
    )
    assert result.returncode != 0


def test_active_python_release_smokes_use_the_sandbox_before_upload() -> None:
    workflow = yaml.safe_load((ROOT / ".github/workflows/release-please.yml").read_text())
    steps = workflow["jobs"]["build-release"]["steps"]
    policy = next(step for step in steps if step.get("name") == "Read protected smoke policy")
    assert policy["with"]["ref"] == "${{ github.workflow_sha }}"
    assert policy["with"]["path"] == "trusted-release"
    assert policy["with"]["persist-credentials"] is False
    for name in ("wheel", "sdist"):
        smoke = next(step for step in steps if step.get("name") == f"Smoke-test the installed release {name} (#537)")[
            "run"
        ]
        assert (
            'source "${GITHUB_WORKSPACE}/trusted-release/implementations/tooling/release-please/python-smoke-sandbox.sh"'
            in smoke
        )
        assert smoke.index("RELEASE_SMOKE_PYTHON_PREFIX=") < smoke.index("-m tools.python_closure smoke")
        assert "sys._base_executable" in smoke
        assert 'run_release_python_smoke "${SMOKE_VENV}/bin/raes"' in smoke
        assert 'run_release_python_smoke "${SMOKE_VENV}/bin/python"' in smoke
        assert 'installed_version != os.environ["EXPECTED_VERSION"]' in smoke
        assert 'report.get("passed") is not True' in smoke
        assert 'not report.get("cases")' in smoke
