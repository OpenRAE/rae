from __future__ import annotations

import subprocess
from enum import StrEnum
from pathlib import Path

from tools import REPO_ROOT
from tools import verified_tool_installation as installation
from tools.maintained_client_acquisition import acquire_locked_bytes
from tools.tool_versions import OSV_SCANNER_VERSION

# Exit codes osv-scanner uses for scan results. Any other code (for example,
# 127 for a general error or 128 when no packages were found) is a scanner or
# setup failure, not a vulnerability result.
# See https://google.github.io/osv-scanner/output/#return-codes
OSV_CLEAN_EXIT_CODE = 0
OSV_FINDINGS_EXIT_CODE = 1


class OSVScanOutcome(StrEnum):
    CLEAN = "clean"
    FINDINGS = "findings"
    SCANNER_ERROR = "scanner-error"


def classify_osv_exit_code(exit_code: int) -> OSVScanOutcome:
    """Classify a scanner result without conflating findings with tool errors."""
    if exit_code == OSV_CLEAN_EXIT_CODE:
        return OSVScanOutcome.CLEAN
    if exit_code == OSV_FINDINGS_EXIT_CODE:
        return OSVScanOutcome.FINDINGS
    return OSVScanOutcome.SCANNER_ERROR


def osv_scanner_binary_path(repo_root: Path = REPO_ROOT, *, version: str = OSV_SCANNER_VERSION) -> Path:
    return installation.legacy_binary_path(repo_root, "osv-scanner", version)


def ensure_osv_scanner(
    repo_root: Path = REPO_ROOT,
    *,
    version: str = OSV_SCANNER_VERSION,
    local_input: Path | None = None,
    installation_root: Path | None = None,
) -> Path:
    return installation.ensure_locked_tool(
        repo_root,
        artifact_id="osv-scanner",
        label="osv-scanner",
        version=version,
        acquire=acquire_locked_bytes,
        materialize=installation.materialize_direct,
        legacy_path=osv_scanner_binary_path(repo_root, version=version),
        local_input=local_input,
        installation_root=installation_root,
    )


def run_osv_scanner(lockfile: Path, report_path: Path, *, binary: Path) -> int:
    """Scan a single lockfile and write the JSON report, returning the exit code.

    OSV-Scanner writes the machine-readable report to stdout under
    ``--format json`` and progress/logging to stderr, so redirecting stdout to
    ``report_path`` captures a clean JSON document. The caller classifies the
    result with :func:`classify_osv_exit_code` and applies repository policy.
    """
    # The frozen tooling environment does not install RAES; importing the verified
    # installation module above put the shared exception module on the import path.
    from raes_contracts.errors import OperationalError

    try:
        report_path.parent.mkdir(parents=True, exist_ok=True)
        report_file = report_path.open("wb")
    except OSError as exc:
        raise OperationalError("osv-scanner report could not be written") from exc
    # The scanner writes the report through the open descriptor, so a failure here is the
    # scanner start or the report close.
    try:
        with report_file:
            completed = subprocess.run(  # noqa: S603  # trusted, checksum-verified binary; fixed argv
                [
                    str(binary),
                    "scan",
                    "source",
                    "--lockfile",
                    str(lockfile),
                    "--format",
                    "json",
                ],
                stdout=report_file,
                check=False,
            )
    except OSError as exc:
        raise OperationalError("osv-scanner could not run or finish its report") from exc
    return completed.returncode
