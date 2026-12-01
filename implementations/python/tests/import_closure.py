"""Static import closures of repository modules for the policy tests."""

from __future__ import annotations

import ast
from pathlib import Path

__all__ = ["IMPORT_ROOTS", "import_closure", "imported_modules"]

REPO_ROOT = Path(__file__).resolve().parents[3]
# Repository tooling under `tools` and `implementations`, and the shared contract
# modules from the source tree (ADR-116).
IMPORT_ROOTS = {
    "tools": REPO_ROOT,
    "implementations": REPO_ROOT,
    "raes_contracts": REPO_ROOT / "implementations" / "python" / "packages",
}


def imported_modules(module: str, path: Path, roots: dict[str, Path]) -> list[str]:
    """Return the absolute names of the modules under ``roots`` that one module imports."""

    package = module if path.name == "__init__.py" else module.rpartition(".")[0]
    found: list[str] = []
    for node in ast.walk(ast.parse(path.read_text(encoding="utf-8"))):
        if isinstance(node, ast.ImportFrom):
            if node.level:
                # A relative import names a module in the package of the importer, up one package for each extra dot.
                base = package.rsplit(".", node.level - 1)[0]
                target = f"{base}.{node.module}" if node.module else base
            else:
                target = node.module or ""
            if target.split(".")[0] in roots:
                found.append(target)
                found.extend(f"{target}.{alias.name}" for alias in node.names)
        elif isinstance(node, ast.Import):
            found.extend(alias.name for alias in node.names if alias.name.split(".")[0] in roots)
    return found


def import_closure(entry_modules: tuple[str, ...], roots: dict[str, Path]) -> dict[str, Path]:
    """Follow absolute and relative imports from the entry modules across the import roots."""

    seen: dict[str, Path] = {}
    pending = list(entry_modules)
    while pending:
        module = pending.pop()
        root = roots[module.split(".")[0]]
        relative = module.replace(".", "/")
        candidates = (root / f"{relative}.py", root / relative / "__init__.py")
        path = next((candidate for candidate in candidates if candidate.is_file()), None)
        if module in seen or path is None:
            continue
        seen[module] = path
        parts = module.split(".")
        pending.extend(".".join(parts[:index]) for index in range(1, len(parts)))
        pending.extend(imported_modules(module, path, roots))
    return {path.relative_to(roots[module.split(".")[0]]).as_posix(): path for module, path in seen.items()}
