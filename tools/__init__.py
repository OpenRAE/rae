"""Repository tools. This package owns the import roots of every tool (ADR-123).

An import of any ``tools`` module runs this module first. It adds the RAES
package root of this checkout to ``sys.path`` once. The root comes from the
location of this file and goes first on the path, never from ``PYTHONPATH``, the working directory or a
``--repo-root`` argument. A tool launched by its file path imports
``tools/direct_launch.py``, which makes this package importable.

This module uses only the standard library and keeps Python 3.12 syntax: the
development container imports it with the base image interpreter.
"""

from __future__ import annotations

import sys
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[1]
RAES_PACKAGES_ROOT = REPO_ROOT / "implementations" / "python" / "packages"

if sys.path[:1] != [str(RAES_PACKAGES_ROOT)]:
    # A copy later on the path, for example from PYTHONPATH, must not decide the import order.
    while str(RAES_PACKAGES_ROOT) in sys.path:
        sys.path.remove(str(RAES_PACKAGES_ROOT))
    sys.path.insert(0, str(RAES_PACKAGES_ROOT))
