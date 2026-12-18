"""Run the prepared Go command for retained documentation acceptance tests."""

from __future__ import annotations

import atexit
import functools
import os
import subprocess
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


@functools.cache
def native_cli() -> Path:
    directory = tempfile.TemporaryDirectory(prefix="raes-public-go-")
    atexit.register(directory.cleanup)
    binary = Path(directory.name) / "raes"
    subprocess.run(
        ["go", "-C", str(ROOT / "implementations/go"), "build", "-mod=readonly", "-o", str(binary), "./cmd/raes"],
        cwd=ROOT,
        check=True,
        capture_output=True,
        text=True,
        timeout=120,
        env={**os.environ, "GOENV": "off", "GOWORK": "off"},
    )
    return binary


def invoke(*arguments: str, input_text: str | None = None, cwd: Path | None = None):
    result = subprocess.run(
        [str(native_cli()), *arguments],
        input=input_text,
        cwd=cwd,
        capture_output=True,
        text=True,
        check=False,
        timeout=120,
    )
    return NativeResult(result.returncode, result.stdout, result.stderr)


class NativeResult:
    """Keep the existing acceptance assertions' stdout and exit-code vocabulary."""

    def __init__(self, exit_code: int, stdout: str, stderr: str) -> None:
        self.exit_code, self.stdout, self.stderr = exit_code, stdout, stderr

    @property
    def output(self) -> str:
        return self.stdout + self.stderr
