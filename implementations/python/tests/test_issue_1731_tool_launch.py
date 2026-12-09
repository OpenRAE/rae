"""One owner of the import roots for the repository tools (issue #1731, ADR-123 §1)."""

from __future__ import annotations

import ast
import importlib.util
import os
import subprocess
import sys
from pathlib import Path

import pytest

REPO_ROOT = Path(__file__).resolve().parents[3]
PACKAGES_ROOT = REPO_ROOT / "implementations" / "python" / "packages"
TOOL = "tools/check_project_positioning.py"

# ADR-123 I1: only these files change sys.path.
SYS_PATH_OWNERS = {
    "tools/__init__.py",
    "tools/direct_launch.py",
    "tools/check_pr_body.py",
    "tools/policy/import_graph.py",
}


def _scope() -> list[Path]:
    files = sorted((REPO_ROOT / "tools").rglob("*.py"))
    files += sorted((REPO_ROOT / "implementations" / "formal").rglob("*.py"))
    files += sorted((REPO_ROOT / "implementations" / "tooling").glob("*.py"))
    files.append(REPO_ROOT / "noxfile.py")
    return [path for path in files if "__pycache__" not in path.parts]


def _is_sys_path(node: ast.AST) -> bool:
    return (
        isinstance(node, ast.Attribute)
        and node.attr == "path"
        and isinstance(node.value, ast.Name)
        and node.value.id == "sys"
    )


def _changes_sys_path(tree: ast.AST) -> bool:
    for node in ast.walk(tree):
        if isinstance(node, ast.Call) and isinstance(node.func, ast.Attribute) and _is_sys_path(node.func.value):
            return True
        if isinstance(node, ast.Assign | ast.AugAssign):
            targets = node.targets if isinstance(node, ast.Assign) else [node.target]
            for target in targets:
                base = target.value if isinstance(target, ast.Subscript) else target
                if _is_sys_path(base):
                    return True
    return False


def _run(args: list[str], *, cwd: Path, env: dict[str, str] | None = None) -> subprocess.CompletedProcess[str]:
    return subprocess.run(  # noqa: S603  # fixed interpreter and repository paths
        [sys.executable, *args], cwd=cwd, env=env, capture_output=True, text=True, check=False, timeout=120
    )


def test_tools_is_a_regular_package_that_owns_the_package_root() -> None:
    import tools

    assert Path(tools.__file__).resolve() == REPO_ROOT / "tools" / "__init__.py"
    assert tools.REPO_ROOT == REPO_ROOT
    assert tools.RAES_PACKAGES_ROOT == PACKAGES_ROOT
    assert str(PACKAGES_ROOT) in sys.path


def test_only_the_import_root_owners_change_sys_path() -> None:
    changers = {
        path.relative_to(REPO_ROOT).as_posix()
        for path in _scope()
        if _changes_sys_path(ast.parse(path.read_text(encoding="utf-8")))
    }

    assert changers == SYS_PATH_OWNERS


def test_launch_owners_use_only_the_standard_library_and_python_3_12_syntax() -> None:
    for relative in ("tools/__init__.py", "tools/direct_launch.py"):
        source = (REPO_ROOT / relative).read_text(encoding="utf-8")
        tree = ast.parse(source, relative, feature_version=(3, 12))
        imported = {
            alias.name.split(".")[0] for node in ast.walk(tree) if isinstance(node, ast.Import) for alias in node.names
        } | {node.module.split(".")[0] for node in ast.walk(tree) if isinstance(node, ast.ImportFrom) and node.module}
        assert imported <= {"__future__", "sys", "pathlib", "tools"}, relative


def test_a_tool_launched_by_path_from_another_directory_imports_the_checkout(tmp_path: Path) -> None:
    result = _run([str(REPO_ROOT / TOOL), "--help"], cwd=tmp_path)

    assert result.returncode == 0, result.stderr
    assert "--json" in result.stdout


def test_a_tool_loaded_from_its_file_location_does_not_take_the_path_launch_branch() -> None:
    # A spec loaded by file location has an empty __package__ but a set __spec__.
    spec = importlib.util.spec_from_file_location("check_project_positioning", REPO_ROOT / TOOL)
    assert spec is not None
    assert spec.loader is not None
    module = importlib.util.module_from_spec(spec)

    spec.loader.exec_module(module)

    assert module.__package__ == ""
    assert callable(module.main)


def test_a_tool_launched_as_a_module_imports_the_checkout() -> None:
    result = _run(["-m", "tools.check_project_positioning", "--help"], cwd=REPO_ROOT)

    assert result.returncode == 0, result.stderr


@pytest.mark.parametrize("launch", ["path", "module"])
def test_a_planted_module_on_pythonpath_does_not_replace_project_code(tmp_path: Path, launch: str) -> None:
    planted = tmp_path / "planted"
    for name in ("raes_contracts", "tools"):
        (planted / name).mkdir(parents=True)
        (planted / name / "__init__.py").write_text("raise SystemExit('planted module ran')\n", encoding="utf-8")
    env = {key: value for key, value in os.environ.items() if key != "PYTHONPATH"}
    env["PYTHONPATH"] = str(planted)
    args = [str(REPO_ROOT / TOOL)] if launch == "path" else ["-m", "tools.check_project_positioning"]
    cwd = tmp_path if launch == "path" else REPO_ROOT

    result = _run([*args, "--help"], cwd=cwd, env=env)

    assert result.returncode == 0, result.stderr
    assert "planted module ran" not in result.stderr
