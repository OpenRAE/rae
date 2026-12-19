"""The distributed extra and the installed runtime use the permissively licensed pg8000 driver."""

from __future__ import annotations

import os
import re
import sys
from importlib import metadata
from pathlib import Path

import pytest

# Declared license values of the driver closure, normalized to SPDX identifiers.
_PERMISSIVE = {
    "BSD-3-Clause": "BSD-3-Clause",
    "BSD 3-Clause License": "BSD-3-Clause",
    "MIT": "MIT",
    "MIT-0": "MIT-0",
    "Apache-2.0": "Apache-2.0",
}


def _declared_license(distribution: str) -> str:
    fields = metadata.metadata(distribution)
    return fields.get("License-Expression") or fields.get("License") or ""


def _runtime_closure(root: str) -> set[str]:
    """Return the names of ``root`` and every unconditional runtime dependency it installs."""

    pending, seen = [root], set()
    while pending:
        name = pending.pop()
        if name in seen:
            continue
        seen.add(name)
        for requirement in metadata.requires(name) or ():
            if "extra ==" not in requirement:
                pending.append(re.split(r"[\s;<>=!~\[(]", requirement, maxsplit=1)[0].lower())
    return seen


def test_distributed_extra_requires_pg8000_and_never_psycopg():
    extra = [item for item in metadata.requires("openrae-sdl") or () if "extra == 'distributed'" in item]
    assert any(item.startswith("pg8000==1.31.8") for item in extra)
    assert not any(item.lower().startswith("psycopg") for item in extra)


def test_installed_environment_has_no_psycopg_and_a_permissive_driver_closure():
    for name in ("psycopg", "psycopg-binary"):
        with pytest.raises(metadata.PackageNotFoundError):
            metadata.distribution(name)
    assert metadata.version("pg8000") == "1.31.8"
    closure = _runtime_closure("pg8000")
    assert closure >= {"pg8000", "scramp", "asn1crypto", "python-dateutil"}
    assert all(_declared_license(name) in _PERMISSIVE for name in closure), {
        name: _declared_license(name) for name in closure
    }


def test_ledger_modules_come_from_the_installed_wheel():
    if os.environ.get("RAES_TEST_INSTALLED_DISTRIBUTION") != "1":
        pytest.skip("requires the installed-wheel composition")
    import raes_runtime.control_plane_store_postgresql_session as session

    location = Path(session.__file__).resolve()
    assert location.is_relative_to(Path(sys.prefix).resolve())
    assert not location.is_relative_to(Path(__file__).resolve().parents[1] / "packages")
