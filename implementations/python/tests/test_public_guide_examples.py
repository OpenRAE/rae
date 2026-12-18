"""Check Go guide coverage and retained migration routes.

TestPublicCLIGuideSamples in cmd/raes executes the CLI examples.
"""

from __future__ import annotations

import re
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[3]
GUIDES = ROOT / "docs/public/guides"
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
