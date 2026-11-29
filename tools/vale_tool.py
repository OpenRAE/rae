from __future__ import annotations

from pathlib import Path

from tools import REPO_ROOT
from tools import verified_tool_installation as installation
from tools.maintained_client_acquisition import acquire_locked_bytes
from tools.tool_versions import VALE_VERSION


def vale_binary_path(repo_root: Path = REPO_ROOT, *, version: str = VALE_VERSION) -> Path:
    return installation.legacy_binary_path(repo_root, "vale", version)


def ensure_vale(
    repo_root: Path = REPO_ROOT,
    *,
    version: str = VALE_VERSION,
    local_input: Path | None = None,
    installation_root: Path | None = None,
) -> Path:
    return installation.ensure_locked_tool(
        repo_root,
        artifact_id="vale",
        label="Vale",
        version=version,
        acquire=acquire_locked_bytes,
        materialize=installation.materialize_tar_gz,
        legacy_path=vale_binary_path(repo_root, version=version),
        local_input=local_input,
        installation_root=installation_root,
    )
