"""The repository tools use the ADR-118 primitive owners (issue #1731, ADR-123 §3 I5).

``test_issue_1710_primitive_owners`` scans the packages. This scan applies the
same checks to ``tools/``, ``noxfile.py``, ``implementations/tooling/*.py`` and
``implementations/formal/``. A finding means a tool constructs a primitive that
an owner module in ``raes_contracts`` already provides.
"""

from __future__ import annotations

import ast
from pathlib import Path

import pytest
from test_issue_1710_primitive_owners import CHECKS

REPO_ROOT = Path(__file__).resolve().parents[3]


def _scope() -> list[Path]:
    files = sorted((REPO_ROOT / "tools").rglob("*.py"))
    files += sorted((REPO_ROOT / "implementations" / "formal").rglob("*.py"))
    files += sorted((REPO_ROOT / "implementations" / "tooling").glob("*.py"))
    files.append(REPO_ROOT / "noxfile.py")
    return [path for path in files if "__pycache__" not in path.parts]


@pytest.mark.parametrize("primitive", sorted(CHECKS))
def test_tools_construct_no_shared_primitive_outside_its_owner(primitive: str) -> None:
    check = CHECKS[primitive]
    copies = [
        f"{path.relative_to(REPO_ROOT).as_posix()}:{node.lineno}"
        for path in _scope()
        for node in ast.walk(ast.parse(path.read_text(encoding="utf-8"), filename=str(path)))
        if check(node)
    ]

    assert copies == [], f"{primitive} outside its raes_contracts owner: {copies}"
