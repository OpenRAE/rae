"""Record the artifact-transformation suite result of the incumbent runner.

Run from the repository root:
implementations/python/.venv/bin/python -I implementations/go/internal/conformance/testdata/reference_transformations.py
"""

import json
import sys
from pathlib import Path

ROOT = Path.cwd()
sys.path.insert(0, str(ROOT / "implementations/python/packages"))

from raes_conformance.artifact_transformations import (  # noqa: E402
    run_artifact_transformation_fixture_suite,
)

report = run_artifact_transformation_fixture_suite()
payload = {
    "profile": report.profile,
    "passed": report.passed,
    "cases": [
        {
            "case_id": case.case_id,
            "passed": case.passed,
            "status": case.status.value if case.status else None,
            "report_digest": case.report_digest,
        }
        for case in report.cases
    ],
}
Path(__file__).with_name("transformation-report.json").write_text(
    json.dumps(payload, indent=1) + "\n", encoding="utf-8"
)
print(json.dumps(payload, indent=1))
