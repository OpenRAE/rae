"""Execute prepared Go CLI examples and retain legacy guide routes."""

from __future__ import annotations

import json
import re
import shlex
from pathlib import Path

import pytest
from public_go_examples import invoke

ROOT = Path(__file__).resolve().parents[3]
GUIDES = ROOT / "docs/public/guides"
SCENARIO = ROOT / "docs/public/_static/examples/first-scenario.sdl.yaml"
BLOCK = re.compile(r"^```(go|python|console|yaml|yml)\n(.*?)^```$", re.MULTILINE | re.DOTALL)


def test_python_guide_preserves_migration_routes() -> None:
    page = (GUIDES / "python.md").read_text(encoding="utf-8")
    assert "```python" not in page
    for heading in (
        "Read and validate a file",
        "Validate text already in memory",
        "Admit an import-free experiment family",
        "Transform an admitted artifact",
        "Finish",
    ):
        assert f"## {heading}" in page
    assert "go.md" in page


def test_cli_guide_samples(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    (tmp_path / "scenario.sdl.yaml").write_bytes(SCENARIO.read_bytes())
    fixture = ROOT / "contracts/fixtures/control-plane/operation-status-v1/valid/succeeded.json"
    (tmp_path / "operation-status.json").write_bytes(fixture.read_bytes())
    monkeypatch.chdir(tmp_path)
    page = (GUIDES / "cli.md").read_text(encoding="utf-8")
    # The native parity harness also checks the checkout build command.
    page, separator, _ = page.partition("## Check the Go port in a checkout\n")
    assert separator, "keep native guide execution coverage in TestPublicGuideGoCheckoutCommands"
    operations = []
    for language, body in BLOCK.findall(page):
        assert language == "console"
        for line in body.replace("\\\n", " ").splitlines():
            words = shlex.split(line)
            if not words:
                continue
            assert words[0] == "raes"
            arguments = words[1:]
            input_text = None
            if "<" in arguments:
                index = arguments.index("<")
                assert len(arguments[index:]) == 2
                input_text = (tmp_path / arguments[index + 1]).read_text(encoding="utf-8")
                arguments = arguments[:index]
            result = invoke(*arguments, input_text=input_text)
            assert result.exit_code == 0, result.output
            if "--output" in arguments and arguments[arguments.index("--output") + 1] == "json":
                report = json.loads(result.stdout)
                assert report["status"] == "success"
            operations.append(arguments[1])
    assert operations == ["--help", "parse", "validate", "normalize", "compile", "transform"]


@pytest.mark.parametrize("guide", sorted(GUIDES.glob("*.md")), ids=lambda path: path.stem)
def test_guide_sample_coverage(guide: Path) -> None:
    page = guide.read_text(encoding="utf-8")
    blocks = list(BLOCK.finditer(page))
    for block in blocks:
        if guide.name in {"go.md", "cli.md"}:
            expected_language = "go" if guide.name == "go.md" else "console"
            assert block.group(1) in ({"go", "console"} if guide.name == "go.md" else {expected_language}), (
                "add execution coverage for the new sample language"
            )
            continue
        if guide.name == "mcp.md":
            assert block.group(1) == "console"
            assert "go -C implementations/go build" in block.group(2)
            continue
        marker = re.search(r"<!-- example-skip: ([^\n]+) -->\s*$", page[: block.start()])
        assert marker is not None, f"{guide.name}: add execution coverage or explain the fragment's prerequisites"
        assert marker.group(1).strip()
    if blocks and guide.name not in {"go.md", "cli.md"}:
        pytest.skip("; ".join(re.findall(r"<!-- example-skip: ([^\n]+) -->", page)))
