"""Pure builders shared by tests and installed consumer qualification."""

from __future__ import annotations

from issue_1666_factorial_compilation_fixture import _with_design


def replacement_request(request):
    payload = request.experiment.model_dump(mode="json")
    payload["run_plan"]["replacement_policy"] = {"max_replacements": 1, "replace_on": ["failed"]}
    return _with_design(request, payload)
