"""Publication-boundary rules adopted from env-packs (issue 954).

The public docs build fails when a page reads a file from outside ``docs/public``.
The public docs checker rejects internal records under ``docs/public``, Markdown
links and file-reading directives that resolve outside it, and published
downloads or images that are not copies of a public file. The checker tests run
without a docs build.
"""

from __future__ import annotations

import json
import os
import re
import subprocess
import sys
from pathlib import Path

import pytest
import raes
import yaml
from sphinx.cmd.build import build_main
from tools import public_docs_guard, public_docs_markup
from tools.check_public_docs import (
    INTERNAL_RECORD_DIRECTORIES,
    MAX_SOURCE_BYTES,
    REQUIRED_PUBLIC_PAGES,
    REQUIRED_PUBLIC_REDIRECTS,
    evaluate_public_boundary,
    evaluate_public_sources,
    evaluate_published_assets,
)
from tools.policy.common import PolicyFailure
from tools.public_docs_markup import markdown_link_targets

REPO_ROOT = Path(__file__).resolve().parents[3]
DOCS_LANE_RUN = "nox -f noxfile.py -s docs-local"
TOOL_LINK = "[Tool](../../tools/internal_tool.py)"
GRID_CELL = ".. include:: ../development/record.md"
GRID_BORDER = "+" + "-" * (len(GRID_CELL) + 2) + "+"
# Pages that read a file outside the source directory. Most use forms the source scan does not parse.
OUTSIDE_READS = {
    "list-include.md": "- ```{include} ../development/record.md\n  :literal:\n  ```",
    "blockquote-include.md": "> ```{include} ../development/record.md\n> ```",
    "ordered-colon-include.md": "1. :::{include} ../development/record.md\n   :::",
    "eval-rst-include.md": "```{eval-rst}\n.. include:: ../development/record.md\n```",
    "blockquote-raw-file.md": "> ```{raw} html\n> :file: ../development/record.md\n> ```",
    "yaml-folded-file.md": "```{raw} html\n---\nfile: >-\n  ../development/record.md\n---\n```",
    "yaml-next-line-file.md": "```{raw} html\n---\nfile:\n  ../development/record.md\n---\n```",
    "blockquote-diff.md": "> ```{literalinclude} quickstart.md\n> :diff: ../development/record.md\n> ```",
    "list-literalinclude-py.md": "- ```{literalinclude} ../../tools/internal_tool.py\n  ```",
    "link-to-file.md": "[Data](../development/data.csv)",
    "image.md": "![Data](../development/data.csv)",
    "rst-list-include.rst": "- .. include:: ../development/record.md",
    "rst-field-next-line.rst": ".. raw:: html\n   :file:\n      ../development/record.md",
    "rst-grid-include.rst": f"{GRID_BORDER}\n| {GRID_CELL} |\n{GRID_BORDER}",
    "rst-download.rst": ":download:`Data <../development/data.csv>`",
    # pytest puts the repository root on sys.path, but a tools module is not a documented package.
    "rst-automodule-tool.rst": ".. automodule:: tools.public_docs_markup",
}
FILE_URL_READS = {
    "blockquote-raw-url.md": "> ```{raw} html\n> :url: file://ROOT/docs/development/record.md\n> ```",
    "csv-table-url.md": "```{csv-table} Data\n:url: file://ROOT/docs/development/data.csv\n```",
    "rst-split-url.rst": ".. raw:: html\n   :url: fi le://ROOT/docs/development/record.md",
}
INSIDE_READS = {
    "inside-literalinclude.md": "- ```{literalinclude} quickstart.md\n  :diff: index.md\n  ```",
    "inline-csv-table.md": "```{csv-table} Data\na,b\n```",
    # autodoc records the source of each module it documents, outside the source directory.
    "autodoc.rst": ".. automodule:: raes._version",
}
# Directives that import a repository module by name. They fail on import when the repository
# root is not on sys.path. autosummary records no dependency, so the guard never sees its table.
REPOSITORY_IMPORTS = {
    "automodule-tool": ".. automodule:: tools.check_public_docs",
    "autosummary-tool": ".. autosummary::\n\n   tools.check_public_docs.evaluate_public_sources",
    "automodule-namespace": ".. automodule:: tools",
    "automodule-guard": ".. automodule:: public_docs_guard",
    "autosummary-guard": ".. autosummary::\n\n   public_docs_guard.files_outside",
}
BUILD_WARNING = re.compile(r"/docs/public/(?P<page>[^/:\s]+)(?::\d+)?: WARNING: (?P<message>.+)")
OUTSIDE_WARNING = "which is outside the documentation source directory"
FILE_URL_WARNING = "must not read a local file through a file: URL"


def _write(path: Path, content: str) -> Path:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(content, encoding="utf-8")
    return path


def _findings(failures: list[PolicyFailure]) -> list[tuple[str, str | None]]:
    return [(failure.rule_id, failure.path) for failure in failures]


def _warned_pages(warnings: str, message: str = "") -> set[str]:
    return {match["page"] for match in BUILD_WARNING.finditer(warnings) if message in match["message"]}


def _legacy_sphinx_config(guard: Path) -> str:
    """Keep the original Sphinx guard under test independently of the site build."""
    return f"""
import importlib.util
from sphinx.extension import Extension

extensions = ["myst_parser", "sphinx.ext.autodoc", "sphinx.ext.autosummary"]
myst_enable_extensions = ["colon_fence", "deflist", "fieldlist", "tasklist"]

def setup(app):
    spec = importlib.util.spec_from_file_location("public_docs_guard", {str(guard)!r})
    guard = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(guard)
    app.extensions[spec.name] = Extension(spec.name, guard, **guard.setup(app))
"""


@pytest.fixture(scope="module")
def guarded_builds(tmp_path_factory: pytest.TempPathFactory) -> list[tuple[int, str]]:
    """Build the pages with the original Sphinx guard, then rebuild without changes."""

    root = tmp_path_factory.mktemp("guarded-docs")
    public = root / "docs" / "public"
    _write(root / "docs" / "development" / "record.md", "Development record.\n")
    _write(root / "docs" / "development" / "data.csv", "a,b\n1,2\n")
    _write(root / "tools" / "internal_tool.py", "print('internal')\n")
    _write(public / "conf.py", _legacy_sphinx_config(Path(public_docs_guard.__file__)))
    _write(public / "index.md", "# Index\n\n```{toctree}\n:glob:\n\n*\n```\n")
    _write(public / "quickstart.md", "# Quickstart\n")
    for page, markup in {**OUTSIDE_READS, **FILE_URL_READS, **INSIDE_READS}.items():
        heading = "# Page\n\n" if page.endswith(".md") else "Page\n====\n\n"
        _write(public / page, heading + markup.replace("ROOT", root.as_posix()) + "\n")
    builds = []
    for run in (1, 2):
        warning_file = root / f"warnings-{run}.txt"
        arguments = ["-W", "--keep-going", "-q", "-b", "html", "-w", str(warning_file)]
        status = build_main([*arguments, str(public), str(root / "html")])
        builds.append((status, warning_file.read_text(encoding="utf-8")))
    return builds


@pytest.mark.integration
@pytest.mark.parametrize("page", sorted(OUTSIDE_READS))
def test_build_fails_when_a_page_reads_a_file_outside_the_source(
    guarded_builds: list[tuple[int, str]], page: str
) -> None:
    # The second build reads nothing new; the failing page is read again and fails again.
    assert [(status, page in _warned_pages(warnings, OUTSIDE_WARNING)) for status, warnings in guarded_builds] == [
        (1, True),
        (1, True),
    ]


@pytest.mark.integration
@pytest.mark.parametrize("page", sorted(FILE_URL_READS))
def test_build_fails_when_a_directive_reads_a_file_url(guarded_builds: list[tuple[int, str]], page: str) -> None:
    assert [(status, page in _warned_pages(warnings, FILE_URL_WARNING)) for status, warnings in guarded_builds] == [
        (1, True),
        (1, True),
    ]


@pytest.mark.integration
@pytest.mark.parametrize("page", sorted(INSIDE_READS))
def test_build_accepts_files_inside_the_source_and_documented_modules(
    guarded_builds: list[tuple[int, str]], page: str
) -> None:
    # Only the first build reads these pages. The second rereads only the pages that failed.
    _status, warnings = guarded_builds[0]

    assert page not in _warned_pages(warnings)


@pytest.mark.integration
@pytest.mark.parametrize("markup", list(REPOSITORY_IMPORTS.values()), ids=list(REPOSITORY_IMPORTS))
def test_build_cannot_import_repository_modules(tmp_path: Path, markup: str) -> None:
    public = tmp_path / "docs" / "public"
    _write(public / "conf.py", _legacy_sphinx_config(Path(public_docs_guard.__file__)))
    _write(public / "index.rst", f"Index\n=====\n\n{markup}\n")
    warning_file = tmp_path / "warnings.txt"
    arguments = ["-W", "--keep-going", "-q", "-b", "html", "-w", str(warning_file)]
    # -I reproduces the legacy publication build's isolated import path.
    command = [sys.executable, "-I", "-m", "sphinx", *arguments, str(public), str(tmp_path / "html")]
    status = subprocess.run(command, capture_output=True, check=False).returncode

    warnings = warning_file.read_text(encoding="utf-8").casefold()
    assert (status, f"failed to import {markup.split()[-1]}." in warnings) == (1, True)


def test_recorded_paths_are_resolved_and_only_documented_modules_are_exempt(tmp_path: Path) -> None:
    root = tmp_path / "docs" / "public"
    record = root / ".." / "development" / "record.md"
    # Sphinx before 9.0 records paths relative to the source directory, not the working directory.
    relative = ["guides/index.md", os.path.relpath(yaml.__file__, root)]
    # Imported modules are exempt under the standard library, site-packages and the package root only.
    documented = [Path(json.__file__), Path(raes.__file__)]
    tools_modules = [Path(public_docs_guard.__file__), Path(public_docs_markup.__file__)]
    recorded = [root / "guides" / ".." / "index.md", record, *relative, *documented, *tools_modules]

    assert public_docs_guard.files_outside(root, recorded) == sorted(
        path.resolve() for path in [record, *tools_modules]
    )


@pytest.fixture
def seeded_repo(tmp_path: Path) -> Path:
    public_root = tmp_path / "docs" / "public"
    for relative_path in REQUIRED_PUBLIC_PAGES:
        _write(public_root / relative_path, "# Page\n")
    _write(public_root / "redirects.json", json.dumps(REQUIRED_PUBLIC_REDIRECTS))
    return tmp_path


def test_pages_and_links_inside_the_public_root_pass(tmp_path: Path) -> None:
    public_root = tmp_path / "docs" / "public"
    _write(public_root / "quickstart.md", "# Quickstart\n")
    _write(public_root / "guides" / "development-setup.md", "# Set up\n")
    _write(
        public_root / "sdl" / "index.md",
        "[Start](../quickstart.md) [Set up](../guides/development-setup.md#install) "
        "[Site](https://example.test/docs) [Top](#top) [Mail](mailto:docs@example.test)\n\n"
        # MyST resolves a link that starts with "/" against the source directory.
        "[Root](/quickstart.md)\n\n"
        "[start]: ../quickstart.md\n[^note]: ../../a footnote, not a link\n",
    )

    assert evaluate_public_boundary(tmp_path) == []


@pytest.mark.parametrize(
    "markdown",
    [
        TOOL_LINK,
        "![Diagram](../decisions/diagram.png)",
        "[Tool](<../../tools/internal_tool.py>)",
        '[Tool](../../tools/internal_tool.py "Tool")',
        "[Tool][tool]\n\n[tool]: ../../tools/internal_tool.py",
        # A link that starts with "/" resolves against docs/public, and its ".." segments leave it.
        "[Tool](/../../tools/internal_tool.py)",
        # MyST parses directive and colon fence bodies as Markdown.
        f"```{{note}}\n{TOOL_LINK}\n```",
        f":::\n{TOOL_LINK}\n:::",
        f"```text\nexample\n```\n\n`code` {TOOL_LINK}",
        # A backtick run whose info string holds a backtick is a code span, not a fence.
        f"```py``` is code.\n\n{TOOL_LINK}",
    ],
)
def test_markdown_link_that_escapes_the_public_root_fails(tmp_path: Path, markdown: str) -> None:
    _write(tmp_path / "docs" / "public" / "index.md", f"# Index\n\n{markdown}\n")

    assert _findings(evaluate_public_boundary(tmp_path)) == [("public-docs-link-escape", "docs/public/index.md")]


@pytest.mark.parametrize(
    "markdown",
    [
        f"```text\n{TOOL_LINK}\n```",
        f"~~~~\n{TOOL_LINK}\n~~~~",
        f"Write `{TOOL_LINK}` or ``{TOOL_LINK}``.",
        f"````{{note}}\n```markdown\n{TOOL_LINK}\n```\n````",
        f"```{{code-block}} markdown\n{TOOL_LINK}\n```",
        f":::{{code-block}} markdown\n{TOOL_LINK}\n:::",
    ],
    ids=["backtick-fence", "tilde-fence", "code-span", "fence-inside-a-directive", "code-block", "colon-code-block"],
)
def test_link_shown_as_code_passes(tmp_path: Path, markdown: str) -> None:
    _write(tmp_path / "docs" / "public" / "index.md", f"# Index\n\n{markdown}\n")

    assert evaluate_public_boundary(tmp_path) == []


@pytest.mark.parametrize(
    "example",
    [
        f"    {TOOL_LINK}",
        f"\t{TOOL_LINK}",
        f"> ```markdown\n> {TOOL_LINK}\n> ```",
        f"> > ~~~markdown\n> > {TOOL_LINK}\n> > ~~~",
        f"- ```markdown\n  {TOOL_LINK}\n  ```",
        f">     {TOOL_LINK}",
        f"``example\n{TOOL_LINK}\nexample``",
        f"> :::{{code-block}} markdown\n> {TOOL_LINK}\n> :::",
    ],
    ids=[
        "indented",
        "tab",
        "blockquote",
        "nested-quote",
        "list",
        "quoted-indent",
        "multiline-span",
        "quoted-directive",
    ],
)
def test_code_examples_do_not_hide_following_live_links(example: str) -> None:
    assert markdown_link_targets(f"{example}\n\n[Start](quickstart.md)") == ["quickstart.md"]


@pytest.mark.parametrize(
    "markdown",
    [
        f"> {TOOL_LINK}",
        f"- {TOOL_LINK}",
        f"> ```{{note}}\n> {TOOL_LINK}\n> ```",
        f"- :::{{note}}\n  {TOOL_LINK}\n  :::",
        "> [tool]: ../../tools/internal_tool.py\n>\n> [Tool][tool]",
    ],
)
def test_live_links_inside_containers_are_checked(markdown: str) -> None:
    assert "../../tools/internal_tool.py" in markdown_link_targets(markdown)


@pytest.mark.integration
@pytest.mark.parametrize("initially_enabled", [False, True], ids=["enable-guard", "change-guard"])
def test_guard_changes_invalidate_cached_pages(tmp_path: Path, initially_enabled: bool) -> None:
    public = tmp_path / "docs" / "public"
    _write(public / "index.md", "# Index\n\nPublic documentation.\n")
    _write(public / "redirects.json", "{}\n")
    for directory in ("_static", "_templates"):
        (public / directory).mkdir()
    guard = _write(tmp_path / "tools" / "public_docs_guard.py", Path(public_docs_guard.__file__).read_text())
    legacy_config = _legacy_sphinx_config(guard)

    def configure(enabled: bool) -> None:
        _write(
            public / "conf.py",
            legacy_config + f"\n_public_setup = setup\ndef setup(app):\n"
            f"    if {enabled!r}:\n        _public_setup(app)\n"
            "    app.connect('doctree-read', lambda app, tree: print('guard-test-read:' + app.env.docname))\n",
        )

    def build() -> str:
        command = [
            sys.executable,
            "-I",
            "-m",
            "sphinx",
            "-W",
            "--keep-going",
            "-b",
            "html",
            str(public),
            str(tmp_path / "html"),
        ]
        result = subprocess.run(command, capture_output=True, text=True, check=False)
        assert result.returncode == 0, result.stdout + result.stderr
        return result.stdout

    configure(initially_enabled)
    assert "guard-test-read:index" in build()
    if initially_enabled:
        guard.write_text(guard.read_text() + "\n# Guard revision for the cache invalidation regression.\n")
    else:
        configure(True)
    assert "guard-test-read:index" in build()
    assert "guard-test-read:index" not in build()


@pytest.mark.parametrize(
    ("page", "directive"),
    [
        pytest.param("support.md", "```{raw} html\n:file: ../decisions/record.md\n```", id="myst-raw"),
        pytest.param("support.md", "```{csv-table} Data\n:file: ../development/data.csv\n```", id="myst-csv-table"),
        pytest.param("api/index.rst", ".. raw:: html\n   :file: ../../development/record.md", id="rst-raw"),
        pytest.param(
            "support.md", "```{raw} html\n---\nfile: ../decisions/record.md\n---\n```", id="myst-yaml-options"
        ),
        pytest.param(
            "support.md", '- Item\n\n  ```{raw} html\n  :"file" : ../decisions/record.md\n  ```', id="myst-quoted-key"
        ),
        pytest.param(
            "support.md", "```{literalinclude} quickstart.md\n:diff: ../development/record.md\n```", id="diff"
        ),
        pytest.param("support.md", "```{raw} html\n:url: file:///srv/docs/development/record.md\n```", id="file-url"),
        # Unlike a Markdown link, raw reads an absolute :file: path as given.
        pytest.param("support.md", "```{raw} html\n:file: /etc/hosts\n```", id="absolute-file"),
        pytest.param("support.md", ":::{include} ../development/record.md\n:::", id="colon-fence-include"),
        pytest.param("support.md", "~~~{include} ../development/record.md\n~~~", id="tilde-fence-include"),
        pytest.param("support.md", "```` {include} ../development/record.md\n````", id="long-fence-include"),
    ],
)
def test_directive_that_reads_a_file_outside_the_public_root_fails(
    seeded_repo: Path, page: str, directive: str
) -> None:
    _write(seeded_repo / "docs" / "public" / page, f"{directive}\n")

    assert _findings(evaluate_public_sources(seeded_repo)) == [("public-docs-source-escape", f"docs/public/{page}")]


def test_directive_that_reads_a_public_file_passes(seeded_repo: Path) -> None:
    _write(
        seeded_repo / "docs" / "public" / "support.md",
        "```{csv-table} Data\n:file: _static/data.csv\n```\n\n:::{include} guides/python.md\n:::\n\n"
        "```{raw} html\n---\nurl: https://example.test/banner.html\n---\n```\n",
    )

    assert evaluate_public_sources(seeded_repo) == []


@pytest.mark.parametrize(
    "relative_path",
    ["decisions/adrs/adr-001-example.md", "adrs/README.md", "development/ci.md", "guides/ADR-042-moved.md"],
)
def test_internal_record_under_the_public_root_fails(tmp_path: Path, relative_path: str) -> None:
    _write(tmp_path / "docs" / "public" / relative_path, "# Internal record\n")

    assert _findings(evaluate_public_boundary(tmp_path)) == [
        ("public-docs-internal-record", f"docs/public/{relative_path}")
    ]


@pytest.mark.parametrize(
    "output_trees",
    [
        [("docs", "_build", "html")],
        [("docs", "public", "_build", "html")],
        # A stale build under docs/public is not a source, so its copies hide nothing.
        [("docs", "_build", "html"), ("docs", "public", "_build", "html")],
    ],
    ids=["outside-the-public-root", "inside-the-public-root", "beside-a-stale-public-build"],
)
def test_published_asset_must_copy_a_public_file(tmp_path: Path, output_trees: list[tuple[str, ...]]) -> None:
    example = _write(tmp_path / "docs" / "public" / "_static" / "first-scenario.sdl.yaml", "name: first-scenario\n")
    output_roots = [tmp_path.joinpath(*parts) for parts in output_trees]
    for output_root in output_roots:
        _write(output_root / "_downloads" / "a1" / example.name, example.read_text(encoding="utf-8"))
        _write(output_root / "_downloads" / "b2" / "internal_tool.py", "print('internal')\n")
        _write(output_root / "_images" / "diagram.png", "internal diagram\n")

    assert _findings(evaluate_published_assets(tmp_path, output_roots[0])) == [
        ("public-docs-output-asset", "_downloads/b2/internal_tool.py"),
        ("public-docs-output-asset", "_images/diagram.png"),
    ]


@pytest.mark.parametrize(
    "payload", [b"\xff[Tool](../../tools/internal_tool.py)\n", b"[Tool](../tool.py)" + b" " * MAX_SOURCE_BYTES]
)
def test_unreadable_or_oversized_page_is_left_to_the_source_check(tmp_path: Path, payload: bytes) -> None:
    page = tmp_path / "docs" / "public" / "index.md"
    page.parent.mkdir(parents=True)
    page.write_bytes(payload)

    assert evaluate_public_boundary(tmp_path) == []


def test_missing_public_root_is_left_to_the_source_check(tmp_path: Path) -> None:
    assert evaluate_public_boundary(tmp_path) == []
    assert evaluate_published_assets(tmp_path, tmp_path / "docs" / "_build" / "html") == []


def test_checked_in_public_docs_hold_the_boundary() -> None:
    assert evaluate_public_boundary(REPO_ROOT) == []


def test_developer_index_links_resolve_and_reach_every_internal_record_kind() -> None:
    docs_root = REPO_ROOT / "docs"
    index = (docs_root / "README.md").read_text(encoding="utf-8")
    targets = [docs_root / target.split("#", 1)[0] for target in markdown_link_targets(index) if "://" not in target]

    assert [target for target in targets if not target.exists()] == []
    reached = {part for target in targets for part in target.relative_to(docs_root).parts}
    assert sorted(INTERNAL_RECORD_DIRECTORIES - reached) == []


def test_required_gate_runs_the_docs_lane() -> None:
    # test_release_workflows pins that the fail-closed gate needs the checks job.
    workflow_path = REPO_ROOT / ".github" / "workflows" / "canonical-verification.yml"
    checks = yaml.safe_load(workflow_path.read_text(encoding="utf-8"))["jobs"]["checks"]

    assert any(DOCS_LANE_RUN in step.get("run", "") for step in checks["steps"])
