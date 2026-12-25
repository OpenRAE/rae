"""Read-only access to the project documents that OpenRAE tools serve.

An installed distribution reads the copies that its own build put under
``raes_contracts/_resources`` (see ``hatch_build.py``). A source checkout reads
its own files. A checkout qualifies only if it contains this module at its
source path, so an unrelated repository above the installation, or a checkout of
a different revision, is never a source.
"""

from __future__ import annotations

from importlib.metadata import version
from pathlib import Path

from raes_contracts.errors import OperationalError

_BUNDLED_ROOT = Path(__file__).resolve().parent / "_resources"
_SOURCE_LOCATION = Path("implementations/python/packages/raes_contracts/project_resources.py")


class ProjectResourceUnavailableError(OperationalError):
    """A project document is absent. The message is safe to show to a client."""


def _source_checkout_root(module: Path) -> Path | None:
    return next((parent for parent in module.parents if parent / _SOURCE_LOCATION == module), None)


def read_project_resource(path: str) -> str:
    """Return the text of the document at the repository-relative ``path``.

    Callers pass constant paths, not client input.
    """
    for root in (_BUNDLED_ROOT, _source_checkout_root(Path(__file__).resolve())):
        if root is not None and (root / path).is_file():
            return (root / path).read_text(encoding="utf-8")
    release = version("openrae-sdl")
    raise ProjectResourceUnavailableError(
        f"{path} is not available in this OpenRAE {release} installation. "
        f"Read https://github.com/OpenRAE/sdl/blob/v{release}/{path}"
    )


__all__ = ["ProjectResourceUnavailableError", "read_project_resource"]
