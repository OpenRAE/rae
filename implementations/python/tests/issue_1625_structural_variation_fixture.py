"""Pure builders shared by tests and installed consumer qualification."""

from __future__ import annotations

from raes.scenario import ExpandedScenario
from raes.validator import SemanticValidator


def _payload() -> dict:
    return {
        "name": "inventory-family",
        "nodes": {
            "host": {
                "type": "compute",
                "os": "linux",
                "resources": {"ram": "1 gib", "cpu": 1},
                "runtime": {
                    "scheduled_jobs": [
                        {"scheduled_job_id": "baseline", "name": "Baseline job"},
                        {"scheduled_job_id": "extra", "name": "Extra job"},
                    ]
                },
            }
        },
        "infrastructure": {"host": {"count": 1}},
        "variation_points": {
            "host-state": {
                "kind": "alternative",
                "target": {"kind": "structural", "owner": "host", "slot": "nodes.presence"},
                "alternatives": {
                    "absent": {"kind": "node-presence", "present": False},
                    "baseline": {
                        "kind": "node-presence",
                        "present": True,
                        "inventory": {"nodes.runtime.scheduled_jobs": ["nodes.host.runtime.scheduled_jobs.baseline"]},
                    },
                    "complete": {"kind": "node-presence", "present": True},
                },
            }
        },
    }


def _family(payload: dict | None = None) -> ExpandedScenario:
    family = ExpandedScenario.model_validate(_payload() if payload is None else payload)
    SemanticValidator(family).validate()
    family._set_semantic_validated(True)
    return family
