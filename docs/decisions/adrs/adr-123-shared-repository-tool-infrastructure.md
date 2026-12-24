# ADR-123: Shared Infrastructure for the Repository Tools

## Status

accepted

## Date

2026-11-29

## Classification

Classification: FM1
Required artifacts: ADR invariant list (Decision §5), unit tests (shared owners, direct and module launches, owner scan of `tools/` and `implementations/formal/`), existing tool, checker and exporter tests through public interfaces
Waivers: none

The decision moves repository tool code into shared modules.
It keeps every command line, message, exit code, digest and persisted byte.
The exporter manifests are the one exception in §4: they record new source digests, and the maintainer approved this.

## Context

ADR-117 and ADR-118 apply to `implementations/python/packages`.
The repository tools in `tools/`, `noxfile.py`, `implementations/tooling/*.py` and `implementations/formal/` have no such rules.
A review for issue #1731 found these problems:

- 80 files change `sys.path` before they import project code.
- Many checkers repeat the same `argparse` options and the same failure report.
- The tools contain 77 local copies of the ADR-118 primitives, for example SHA-256 and sorted `json.dumps`.
- The Vale, Gitleaks, OSV-Scanner and Conftest installers repeat one flow.
- The vocabulary checkers repeat one load, compare and remote-verification flow.
- The tools import private names across modules about 515 times.
- The single-operation and multi-operation exporters repeat profile admission, graph validation and source identity checks.

Most tools run as scripts, for example `python tools/check_repo_policy.py`.
Python then puts only the `tools/` directory on `sys.path`, so `import tools` fails without help.
Nox loads `noxfile.py` by path and puts only its own `bin` directory on `sys.path`.
The development container runs some tools with the base image's Python 3.12 before the project is installed.

## Decision

### 1. One owner of the import roots

`tools/__init__.py` makes `tools` a regular package.
It is the only module that adds the RAES package root to `sys.path`.
Any import of a `tools` module runs it first.

`tools/direct_launch.py` serves a launch by file path.
It puts the repository root first on `sys.path` and imports `tools`.
A script in `tools/` imports it only when Python runs it by path, which leaves `__spec__` unset:

```python
if __spec__ is None:
    import direct_launch  # noqa: F401
```

`noxfile.py` and `implementations/tooling/runtime_execution_ci.py` run `tools/direct_launch.py` with `runpy.run_path`.
`python -m` launches and tests import `tools` directly.
The roots come from the location of the executing file.
They never come from `PYTHONPATH`, the working directory or a `--repo-root` argument.

Two files keep their own path setup:

- `tools/check_pr_body.py` runs under `python -I -S` from a two-file bundle that the PR-body workflow pins by blob and SHA-256.
- `tools/policy/import_graph.py` adds the roots of the graph under review. This is analysis input, not a launch.

### 2. Shared owners in the tools

| Concept | Owner |
| --- | --- |
| Import roots | `tools/__init__.py`, `tools/direct_launch.py` |
| Checker options and failure report | `tools/policy/checker_cli.py` |
| Record shape checks that emit `PolicyFailure` | `tools/policy/record_shape.py` |
| Bounded JSON decoding, file digests and tolerant text reads | `tools/policy/common.py` |
| Locked tool installation and installation policy identity | `tools/verified_tool_installation.py` |
| Public interface of a split support package | `tools/<package>/__init__.py` |
| Vocabulary source snapshot checks | `tools/vocabulary_snapshots.py` |
| Crossing model export mechanics | `implementations/formal/participant_crossing/model_export.py` |

Each caller supplies its own help text, messages, expected errors and limits.
The owners keep each caller's output streams, failure order and exit codes.

### 3. The packages rules apply to the tools

The tools use the ADR-118 owners in `raes_contracts` for SHA-256, sorted JSON text, JSON Pointer tokens and the wall clock.
A test scans `tools/` and `implementations/formal/` for local copies.

A tool module does not import a private name from another module.
A private module, such as `tools/x/_y.py`, stays private to its package `tools/x`.
A `check_*.py` module reaches its support package through the package `__init__.py`.
Some tools read private names of the RAES packages.
The test lists each one with the package chunk that makes it public.

### 4. Crossing model exports

`model_export.py` owns profile admission, source identity, the model independence check, graph validation and the catalog lookup.
Both exporters add it to their source lists and to their subject sources.
Thus their manifests record new source digests.
The graphs, labels, states and edges do not change.

The model files `abstract.py`, `concrete.py`, `multi_abstract.py` and `multi_concrete.py` keep their own transitions.
The published behavioral-relation profile names each file as the source of its model.
The independence check limits the imports of each model file.

### 5. Invariants

- **I1** Only `tools/__init__.py`, `tools/direct_launch.py`, `tools/check_pr_body.py` and `tools/policy/import_graph.py` change `sys.path`.
- **I2** A tool launched by path, by `python -m` or by import resolves `tools` and `raes_contracts` from the executing checkout.
- **I3** `tools/__init__.py` and `tools/direct_launch.py` use only the standard library and keep Python 3.12 syntax.
- **I4** Each concept in §2 has one implementation. A caller does not copy it.
- **I5** No module in `tools/`, `noxfile.py`, `implementations/tooling/*.py` or `implementations/formal/` constructs an ADR-118 primitive outside its owner.
- **I6** Each tool keeps its command line, output, exit codes and checks.
- **I7** Each exporter graph and artifact is the same. Only the source digests in the manifests change.

## Alternatives Considered

- **Launch every tool with `python -m tools.x`.** This changes the documented command lines and the workflows that run base-owned guards by path.
- **Install the tools as a distribution with entry points.** The frozen tooling environment does not install RAES, and the Python 3.12 bootstrap runs before any installation.
- **A `.pth` file in each environment.** This puts the roots in environment state outside review, and the base image interpreter has no environment.
- **Share the model transitions.** The published profile binds each model to one source file, and the independence check forbids the shared import.

## Consequences

- A new tool imports `direct_launch` and no other path code.
- The live evidence checks rebuild from the new tool sources. The opacity-proof manifest lists the new validation sources.
- A tool that a test patches through a removed private name now has a public name for that test.

## Amendments

| Date | Ref | Summary |
| --- | --- | --- |
| 2026-12-23 | #1804 | On go-cutover, ADR-123 named the Go engineering standards, now ADR-125. The dev sync brought this accepted ADR; its decision is unchanged. |
