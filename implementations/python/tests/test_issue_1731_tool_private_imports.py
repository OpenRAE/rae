"""The repository tools import no private name of another module (issue #1731, ADR-123 §3).

The ADR-117 private-import analyzer scans the ``tools`` package. A plain AST scan
covers ``noxfile.py``, ``implementations/tooling/*.py`` and the formal package.
The listed package internals stay until the package chunk that owns them makes
them public; the maintainer decided this on issue #1731.
"""

from __future__ import annotations

import ast
from pathlib import Path

from tools.policy.private_imports import collect_private_imports, is_private_name
from tools.policy.source_index import build_source_index

REPO_ROOT = Path(__file__).resolve().parents[3]
FORMAL_PACKAGE = "implementations.formal.participant_crossing"

# Importer and imported package internal, with the package chunk that owns the internal.
PACKAGE_INTERNALS = {
    ("tools.sdl_catalog_parity._checks", "raes._language_metadata.REFERENCE_COMPLETION_TARGETS"): "#1715",
    ("tools.sdl_catalog_parity._checks", "raes._module_symbols.HASHMAP_SECTIONS"): "#1718",
    ("tools.example_library_checks", "raes_contracts.experiment_spec._load_yaml"): "#1713",
    (
        f"{FORMAL_PACKAGE}.runtime_mapping_integrity",
        "raes_runtime.control_plane_store._require_operation_audit_binding",
    ): "#1725",
    (
        f"{FORMAL_PACKAGE}.runtime_mapping_integrity",
        "raes_runtime.control_plane_store._require_operation_record_transition",
    ): "#1725",
    (f"{FORMAL_PACKAGE}.runtime_mapping_integrity", "raes_runtime.control_plane_store._snapshot_payload"): "#1725",
    (
        f"{FORMAL_PACKAGE}.runtime_mapping_integrity",
        "raes_runtime.control_plane_store_records._record_from_payload",
    ): "#1725",
    (
        f"{FORMAL_PACKAGE}.runtime_mapping_integrity",
        "raes_runtime.control_plane_store_records._record_payload",
    ): "#1725",
    (f"{FORMAL_PACKAGE}.multi_abstract", "raes_contracts._participant_crossing_multi_profile.INPUTS"): "#1713",
    (f"{FORMAL_PACKAGE}.multi_concrete", "raes_contracts._participant_crossing_multi_profile.INPUTS"): "#1713",
}


def _module_name(path: Path) -> str:
    parts = list(path.relative_to(REPO_ROOT).with_suffix("").parts)
    return ".".join(parts[:-1] if parts[-1] == "__init__" else parts)


def _absolute_source(importer: str, path: Path, node: ast.ImportFrom) -> str:
    if node.level == 0:
        return node.module or ""
    package = importer if path.name == "__init__.py" else importer.rpartition(".")[0]
    for _ in range(node.level - 1):
        package = package.rpartition(".")[0]
    return f"{package}.{node.module}" if node.module else package


def _private_target(importer: str, target: str) -> bool:
    """A private name, or a module path with a private part outside the importer's package."""

    parts = target.split(".")
    if is_private_name(parts[-1]):
        return True
    for index, part in enumerate(parts[:-1]):
        if is_private_name(part) and not importer.startswith(".".join(parts[:index]) + "."):
            return True
    return False


def _scripts_and_formal_findings() -> set[tuple[str, str]]:
    paths = [REPO_ROOT / "noxfile.py", *sorted((REPO_ROOT / "implementations" / "tooling").glob("*.py"))]
    paths += sorted(path for path in (REPO_ROOT / "implementations" / "formal").rglob("*.py"))
    findings: set[tuple[str, str]] = set()
    for path in paths:
        if "__pycache__" in path.parts:
            continue
        importer = _module_name(path)
        for node in ast.walk(ast.parse(path.read_text(encoding="utf-8"))):
            if isinstance(node, ast.ImportFrom):
                source = _absolute_source(importer, path, node)
                for alias in node.names:
                    target = f"{source}.{alias.name}"
                    if _private_target(importer, target):
                        findings.add((importer, target))
            elif isinstance(node, ast.Import):
                for alias in node.names:
                    if _private_target(importer, alias.name):
                        findings.add((importer, alias.name))
    return findings


def test_tools_import_no_private_name_of_another_module() -> None:
    tools_findings = {
        (finding.importer, finding.target) for finding in collect_private_imports(build_source_index(REPO_ROOT, ["."]))
    }

    assert tools_findings | _scripts_and_formal_findings() == set(PACKAGE_INTERNALS)


def test_the_scan_recognizes_a_private_name_and_a_private_module_path() -> None:
    assert _private_target("tools.check_x", "tools.x._shape.exact_keys")
    assert _private_target("tools.check_x", "tools.x.shape._exact_keys")
    assert not _private_target("tools.x.analysis", "tools.x._shape.exact_keys")
    assert not _private_target("tools.check_x", "tools.x.exact_keys")
