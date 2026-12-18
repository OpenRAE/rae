"""Issue #613: keep the scenario plan guide executable.

``docs/public/sdl/validate-compile-plan.md`` builds the corpus example
``examples/scenarios/guided-web-probe.sdl.yaml`` one section at a time. The
corpus tests already admit the finished file. These checks pin the guide to it:
the guide's steps rebuild the file, and the Python diagnostic cross-check remains
until cutover. Native TestPublicPlanGuide tests execute every intermediate step,
output, diagnostic and plan projection through the Go command owner.
"""

from __future__ import annotations

import pytest
import yaml
from paths import EXAMPLES_DIR, REPO_ROOT
from raes.language_service import language_diagnostics

GUIDE = REPO_ROOT / "docs" / "public" / "sdl" / "validate-compile-plan.md"
SCENARIO = EXAMPLES_DIR / "guided-web-probe.sdl.yaml"
STEPS = (
    "topology",
    "condition",
    "condition-binding",
    "evidence",
    "attacker-behavior",
    "participants",
    "objectives",
)
MISSING_ASSERTION = ("        - web-down-at-end\n", "        - web-offline-at-end\n")


def _block(name: str) -> str:
    """Return the body of the fenced block between the guide's named markers."""
    text = GUIDE.read_text(encoding="utf-8")
    start = f"<!-- scenario-plan:{name}:start -->\n"
    end = f"<!-- scenario-plan:{name}:end -->"
    assert text.count(start) == 1, f"guide block {name!r} must appear exactly once"
    fenced = text.split(start, 1)[1].split(end, 1)[0]
    opening, body = fenced.split("\n", 1)
    assert opening.startswith("```"), name
    assert body.endswith("```\n"), name
    return body.removesuffix("```\n")


def _merge(document: dict, step: dict) -> None:
    """Add one guide step to the document; a step may extend mappings but never replace a value."""
    for key, value in step.items():
        if isinstance(value, dict) and isinstance(document.get(key), dict):
            _merge(document[key], value)
        else:
            assert key not in document, f"guide step replaces {key!r}"
            document[key] = value


def _document_after(step_count: int) -> dict:
    document: dict = {}
    for name in STEPS[:step_count]:
        _merge(document, yaml.safe_load(_block(name)))
    return document


def _edited_scenario(old: str, new: str) -> str:
    text = SCENARIO.read_text(encoding="utf-8")
    assert text.count(old) == 1, old
    return text.replace(old, new)


def _assert_failure_row(code: str, message: str) -> None:
    assert f"| `{code}` | `{message}` |" in GUIDE.read_text(encoding="utf-8")


def test_guide_steps_rebuild_the_corpus_example() -> None:
    assert _document_after(len(STEPS)) == yaml.safe_load(SCENARIO.read_text(encoding="utf-8"))


@pytest.mark.parametrize(
    ("old", "new", "code", "messages"),
    [
        pytest.param(
            "    scope_refs:\n      - nodes.web.services.http\n",
            "",
            "sdl.model.invalid",
            ["evidence requirement must declare scope_refs or scope"],
            id="missing-scope",
        ),
        pytest.param(
            "retention: run_lifetime",
            "retention: forever",
            "sdl.model.invalid",
            ["retention must be one of: not_retained, run_lifetime, study_lifetime, archival, policy_defined, other"],
            id="closed-value",
        ),
        pytest.param(
            "      web-alive: operator\n",
            "      web-alive-check: operator\n",
            "sdl.validation",
            ["Node 'web' references undefined condition 'web-alive-check'"],
            id="undefined-condition",
        ),
        pytest.param(
            "    actions:\n      - stop-web\n    initial_knowledge:",
            "    initial_knowledge:",
            "sdl.validation",
            ["Objective 'take-web-offline' action 'stop-web' is not declared by agent 'red-agent'"],
            id="undeclared-action",
        ),
        pytest.param(
            *MISSING_ASSERTION,
            "sdl.validation",
            [
                "Objective 'take-web-offline' references undefined assertion 'web-offline-at-end' in success criteria",
                "Objective 'take-web-offline' success assertion 'web-offline-at-end' not in assertions section",
            ],
            id="undefined-assertion",
        ),
    ],
)
def test_guide_common_failures_match_the_tools(old: str, new: str, code: str, messages: list[str]) -> None:
    text = _edited_scenario(old, new)

    assert [diagnostic["message"] for diagnostic in language_diagnostics(text)["diagnostics"]] == messages
    _assert_failure_row(code, messages[0])
