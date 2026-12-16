"""Capture the independent mixed catalog and report metadata.

Run from the repository root with implementations/python/.venv/bin/python -I.
No Go implementation or output supplies these reference values.
"""

from dataclasses import asdict
import json
from pathlib import Path
import sys

ROOT = Path.cwd()
sys.path[:0] = [str(ROOT / "implementations/python/packages")]
from raes_conformance.conformance import mixed_backend_cases as cases
from raes_conformance.conformance import mixed_backend_execution as execution


def main():
    catalog = [{**asdict(case), "digest": cases.probe_digest(case)} for case in cases.MIXED_BACKEND_CASES]
    Path(__file__).with_name("mixed-catalog-vectors.json").write_text(json.dumps(catalog, indent=2) + "\n")
    execution._raes_version = lambda: "12.0.0"
    metadata = {"version": "12.0.0", "tool_digest": execution.tool_digest(), "probe_set_digest": cases.probe_set_digest(cases.MIXED_BACKEND_CASES)}
    Path(__file__).with_name("mixed-metadata-vectors.json").write_text(json.dumps(metadata, indent=2) + "\n")


if __name__ == "__main__":
    main()
