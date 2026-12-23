"""The module checksum exception must preserve credential detection."""

import json
import subprocess
from pathlib import Path

import pytest

SUM_DIRECTORY = "implementations/tooling/release/sdl"
SUM_PATH = f"{SUM_DIRECTORY}/sdl.sum"
OTHER_PATHS = ("other/sdl.sum", f"{SUM_PATH}.bak", f"{SUM_DIRECTORY}/runtime.sum")


@pytest.mark.integration
def test_module_checksum_exception_preserves_secret_detection(tmp_path: Path) -> None:
    repo = Path(__file__).resolve().parents[3]
    # Synthetic scanner canaries, never usable credentials. Construct them so
    # this regression source contains no credential-shaped literal.
    generic_canary = "Ab9x" + "Q7mR" + "4vN2" + "kL8p" + "W6zT"
    aws_canary = "AKIA" + "QW7R" + "TM3P" + "X5NH" + "Z2VS"
    canaries = f'api_key = "{generic_canary}"\naws = "{aws_canary}"\n'
    text = (repo / SUM_PATH).read_text(encoding="utf-8")
    for relative in (SUM_PATH, *OTHER_PATHS):
        path = tmp_path / "scan" / relative
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text + canaries, encoding="utf-8")
    installed = subprocess.run(
        [
            "uv",
            "run",
            "--project",
            str(repo / "implementations/tooling/python"),
            "--frozen",
            "--no-default-groups",
            "python",
            "-c",
            "from tools.gitleaks_tool import ensure_gitleaks; print(ensure_gitleaks())",
        ],
        cwd=repo,
        capture_output=True,
        text=True,
        check=True,
        timeout=90,
    )
    report = tmp_path / "report.json"
    result = subprocess.run(
        [
            installed.stdout.strip(),
            "dir",
            "--config",
            str(repo / ".gitleaks.toml"),
            "--no-banner",
            "--redact",
            "--log-level",
            "error",
            "--report-format",
            "json",
            "--report-path",
            str(report),
            str(tmp_path / "scan"),
        ],
        capture_output=True,
        check=False,
        timeout=30,
    )
    assert result.returncode == 1
    observed: dict[str, set[tuple[int, str]]] = {}
    for item in json.loads(report.read_text(encoding="utf-8")):
        relative = Path(item["File"]).relative_to(tmp_path / "scan").as_posix()
        observed.setdefault(relative, set()).add((item["StartLine"], item["RuleID"]))
    lines = len(text.splitlines())
    expected = {(lines + 1, "generic-api-key"), (lines + 2, "aws-access-token")}
    assert observed[SUM_PATH] == expected
    for relative in OTHER_PATHS:
        assert expected < observed[relative]
