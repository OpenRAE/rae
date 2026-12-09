"""Make the checkout importable for a tool launched by its file path (ADR-123).

``python tools/<tool>.py`` puts only the ``tools`` directory on ``sys.path``.
A tool imports this module only when Python runs it by path, which leaves ``__spec__`` unset::

    if __spec__ is None:
        import direct_launch  # noqa: F401

This module puts the repository root of this file first on ``sys.path`` and imports
the ``tools`` package, which adds the RAES package root. ``noxfile.py`` runs
this file with ``runpy.run_path`` for the same effect.

This module uses only the standard library and keeps Python 3.12 syntax.
"""

from __future__ import annotations

import sys
from pathlib import Path

_REPO_ROOT = str(Path(__file__).resolve().parents[1])
if sys.path[:1] != [_REPO_ROOT]:
    # A copy later on the path, for example from PYTHONPATH, must not decide the import order.
    while _REPO_ROOT in sys.path:
        sys.path.remove(_REPO_ROOT)
    sys.path.insert(0, _REPO_ROOT)

import tools  # noqa: E402,F401
