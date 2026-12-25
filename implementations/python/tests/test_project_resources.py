from __future__ import annotations

from pathlib import Path

import pytest
from raes_contracts import project_resources
from raes_contracts.project_resources import ProjectResourceUnavailableError, read_project_resource

_DOCUMENT = "docs/explain/sdl/sections.md"


def _write(path: Path, text: str) -> Path:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text, encoding="utf-8")
    return path


def _installed_below(checkout: Path, monkeypatch: pytest.MonkeyPatch) -> Path:
    """Put the module in a virtual environment below ``checkout``."""
    package = checkout / ".venv/lib/python3.14/site-packages/raes_contracts"
    module = _write(package / "project_resources.py", "")
    monkeypatch.setattr(project_resources, "__file__", str(module))
    monkeypatch.setattr(project_resources, "_BUNDLED_ROOT", package / "_resources")
    return package


def test_source_checkout_reads_its_own_document() -> None:
    assert "## Nodes" in read_project_resource(_DOCUMENT)


def test_checkout_above_an_installation_is_not_a_source(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    # The checkout has the repository markers and a source tree of another revision.
    (tmp_path / ".git").mkdir()
    _write(tmp_path / ".ground-control.yaml", "")
    _write(tmp_path / "implementations/python/packages/raes_contracts/project_resources.py", "")
    _write(tmp_path / _DOCUMENT, "another revision")
    package = _installed_below(tmp_path, monkeypatch)

    with pytest.raises(ProjectResourceUnavailableError):
        read_project_resource(_DOCUMENT)

    _write(package / "_resources" / _DOCUMENT, "installed revision")
    assert read_project_resource(_DOCUMENT) == "installed revision"
