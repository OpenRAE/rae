"""Verify the cutover documentation through its native build entry point."""

from __future__ import annotations

import html
import json
import os
import re
import shutil
import subprocess
from pathlib import Path

import pytest
from tools.check_public_docs import REQUIRED_PUBLIC_REDIRECTS

REPO_ROOT = Path(__file__).resolve().parents[3]

# The 31 public source routes at the last verified Python Pages deployment,
# a60375efead19f927a23450db669205beca8e0d8.
PUBLISHED_PYTHON_ROUTES = frozenset(
    [
        "api/cli.html",
        "api/contracts.html",
        "api/index.html",
        "api/processor-semantics.html",
        "api/processor.html",
        "api/runtime.html",
        "api/sdl-semantics.html",
        "api/sdl.html",
        "backends.html",
        "citation.html",
        "concepts.html",
        "contributing.html",
        "guides/assigned-trials.html",
        "guides/cli.html",
        "guides/control-plane.html",
        "guides/experiment-records.html",
        "guides/external-injects.html",
        "guides/invocation-tool-actions.html",
        "guides/python.html",
        "guides/supervised-execution.html",
        "index.html",
        "limitations.html",
        "participant-control-explanation.html",
        "participant-control.html",
        "quickstart.html",
        "research.html",
        "sdl/index.html",
        "sdl/validate-compile-plan.html",
        "semantic-cli-results.html",
        "support.html",
        "tutorials/first-scenario.html",
    ]
)
CUTOVER_REFERENCE_ROUTES = {"api/http.html", "api/mcp.html"}
INDEX_ROUTES = {"genindex.html", "py-modindex.html", "search.html"}
NATIVE_BUILD_TIMEOUT = 600


def _native_path(bin_dir: Path) -> str:
    """Expose the Go toolchain and native build utilities to the subprocess."""
    for program in (
        "awk",
        "basename",
        "bash",
        "cat",
        "chmod",
        "cmp",
        "comm",
        "cp",
        "curl",
        "cut",
        "dirname",
        "env",
        "find",
        "flock",
        "git",
        "go",
        "grep",
        "gzip",
        "head",
        "install",
        "jq",
        "ln",
        "make",
        "mkdir",
        "mktemp",
        "mv",
        "pwd",
        "readlink",
        "realpath",
        "rm",
        "rmdir",
        "sed",
        "sh",
        "sha256sum",
        "sort",
        "stat",
        "tail",
        "tar",
        "tee",
        "touch",
        "tr",
        "uname",
        "wc",
        "xargs",
    ):
        executable = shutil.which(program)
        if executable is not None:
            (bin_dir / program).symlink_to(Path(executable).resolve())
    return str(bin_dir)


@pytest.mark.integration
@pytest.mark.timeout(NATIVE_BUILD_TIMEOUT + 10)
def test_native_docs_build_preserves_routes_and_reads_go_comments(tmp_path: Path) -> None:
    go = shutil.which("go")
    if go is None:
        pytest.skip("The native documentation workflow supplies the locked Go toolchain")
    env = {**os.environ, "GOTOOLCHAIN": "local"}
    version = subprocess.run([go, "env", "GOVERSION"], check=True, text=True, capture_output=True, env=env).stdout
    version_match = re.match(r"go(\d+)\.(\d+)(?:\.(\d+))?", version)
    if version_match is None:
        pytest.skip("A released Go toolchain is required")
    installed = tuple(int(part or "0") for part in version_match.groups())
    go_mod = (REPO_ROOT / "implementations/tooling/go/go.mod").read_text(encoding="utf-8")
    directive = next(line.split()[1] for line in go_mod.splitlines() if line.startswith("go "))
    if installed < tuple(map(int, directive.split("."))):
        pytest.skip(f"The native documentation workflow supplies Go {directive}")

    env["PATH"] = _native_path(tmp_path)
    for program in ("python", "python3", "python3.14", "uv", "nox"):
        assert shutil.which(program, path=env["PATH"]) is None
    result = subprocess.run(
        ["make", "-C", "docs", "docs-local"],
        cwd=REPO_ROOT,
        env=env,
        capture_output=True,
        text=True,
        timeout=NATIVE_BUILD_TIMEOUT,
        check=False,
    )
    assert result.returncode == 0, result.stdout + result.stderr

    output = REPO_ROOT / "docs/_build/html"
    expected = PUBLISHED_PYTHON_ROUTES | CUTOVER_REFERENCE_ROUTES | INDEX_ROUTES
    expected |= {f"{source}.html" for source in REQUIRED_PUBLIC_REDIRECTS}
    actual = {page.relative_to(output).as_posix() for page in output.rglob("*.html")}
    assert expected <= actual, f"Missing legacy or cutover routes: {sorted(expected - actual)}"
    assert 'href="contributing.html"' in (output / "index.html").read_text(encoding="utf-8")
    assert (output / "searchindex.json").is_file()
    for route, target in REQUIRED_PUBLIC_REDIRECTS.items():
        redirect = output / f"{route}.html"
        content = html.unescape(redirect.read_text(encoding="utf-8"))
        assert 'http-equiv="refresh"' in content
        assert f"url={target}" in content
        assert (redirect.parent / target).is_file()

    source = (REPO_ROOT / "implementations/go/sdl/scenario.go").read_text(encoding="utf-8")
    go_comment = next(line.removeprefix("// ") for line in source.splitlines() if line.startswith("// ParseFile "))
    reference = html.unescape((output / "api/sdl.html").read_text(encoding="utf-8"))
    assert 'id="rae-sdl-ParseFile"' in reference
    assert go_comment in reference
    assert "github.com/OpenRAE/rae/implementations/go/sdl" in reference
    assert "func ParseFile(" in reference
    revision = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=REPO_ROOT, text=True).strip()
    manifest = json.loads((REPO_ROOT / ".release-please-manifest.json").read_text(encoding="utf-8"))
    assert f"Unpublished Go API reference for RAES {manifest['.']}" in reference
    assert f"<code>{revision}</code>" in reference
    assert "TestPublicScenarioSuppliedSourcesRemainContained" not in reference
    assert "func scenarioParser(" not in reference
    runtime = (output / "api/runtime.html").read_text(encoding="utf-8")
    assert "runtime/provider/providertest" not in runtime
    assert 'id="check-an-artifact-from-the-command-line"' in (output / "guides/cli.html").read_text(encoding="utf-8")
    assert 'id="continue-in-your-working-directory"' in (output / "tutorials/first-scenario.html").read_text(
        encoding="utf-8"
    )
