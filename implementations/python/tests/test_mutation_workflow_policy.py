"""Hosted mutation tests belong only to open dev-to-main pull requests."""

from __future__ import annotations

import re
from pathlib import Path
from typing import Any

import pytest
import yaml

WORKFLOWS = Path(__file__).resolve().parents[3] / ".github" / "workflows"
PROMOTION = """${{ github.event_name == 'pull_request'
    && github.event.pull_request.state == 'open'
    && github.head_ref == 'dev' && github.base_ref == 'main'
    && github.event.pull_request.head.repo.full_name == github.repository }}"""
MUTATION_COMMAND = re.compile(r"\b(?:gremlins\s+unleash|mutmut\s+run|goverify\s+mutation)\b")


def _assert_mutation_policy(workflow: dict[str, Any]) -> None:
    events = workflow.get("on", workflow.get(True, {}))
    if isinstance(events, dict):
        for event in ("workflow_dispatch", "workflow_call"):
            inputs = (events.get(event) or {}).get("inputs", {})
            assert not any("mutat" in name.lower() for name in inputs), "Mutation inputs are forbidden"
    jobs = workflow.get("jobs", {})
    for job in jobs.values():
        for step in job.get("steps", []):
            if not MUTATION_COMMAND.search(step.get("run", "")):
                continue
            assert step.get("if") == "${{ needs.trust-ref.outputs.mutation-tests == 'true' }}"
            assert "trust-ref" in job.get("needs", [])
            gate = jobs.get("trust-ref", {}).get("outputs", {}).get("mutation-tests", "")
            assert "".join(gate.split()) == "".join(PROMOTION.split()), "Only promotion PRs permit mutations"


def test_hosted_mutation_workflows_follow_promotion_policy() -> None:
    for path in sorted([*WORKFLOWS.glob("*.yml"), *WORKFLOWS.glob("*.yaml")]):
        _assert_mutation_policy(yaml.safe_load(path.read_text(encoding="utf-8")))


@pytest.mark.parametrize("change", ["approved", "manual-input", "reusable-input", "unguarded", "manual-event"])
def test_mutation_policy_rejects_dispatch_and_execution_bypasses(change: str) -> None:
    candidate = {
        "on": {},
        "jobs": {
            "trust-ref": {"outputs": {"mutation-tests": PROMOTION}},
            "go": {
                "needs": ["trust-ref"],
                "steps": [
                    {
                        "run": "gremlins unleash --workers 2",
                        "if": "${{ needs.trust-ref.outputs.mutation-tests == 'true' }}",
                    }
                ],
            },
        },
    }
    if change == "manual-input":
        candidate["on"]["workflow_dispatch"] = {"inputs": {"mutation-base": {"type": "string"}}}
    elif change == "reusable-input":
        candidate["on"]["workflow_call"] = {"inputs": {"exhaustive-mutations": {"type": "boolean"}}}
    elif change == "unguarded":
        del candidate["jobs"]["go"]["steps"][0]["if"]
    elif change == "manual-event":
        candidate["jobs"]["trust-ref"]["outputs"]["mutation-tests"] = PROMOTION.replace(
            "pull_request", "workflow_dispatch"
        )
    if change == "approved":
        _assert_mutation_policy(candidate)
    else:
        with pytest.raises(AssertionError):
            _assert_mutation_policy(candidate)
