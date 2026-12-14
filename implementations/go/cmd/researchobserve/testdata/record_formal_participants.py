"""Freeze reference input fixtures for the seven bounded participant obligations."""

from __future__ import annotations

import ast
import dataclasses
import enum
import hashlib
import importlib.util
import json
from pathlib import Path
import sys

ROOT = Path(__file__).resolve().parents[5]
sys.path[:0] = [
    str(ROOT),
    str(ROOT / "implementations/python/packages"),
    str(ROOT / "implementations/python/tests"),
]


def load(name: str):
    path = ROOT / "implementations/python/tests" / name
    spec = importlib.util.spec_from_file_location(name[:-3], path)
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


def input_assignment(module, test: str):
    path = Path(module.__file__)
    tree = ast.parse(path.read_text())
    function = next(
        x for x in tree.body if isinstance(x, ast.FunctionDef) and x.name == test
    )
    assignment = next(x for x in function.body if isinstance(x, ast.Assign))
    return eval(
        compile(ast.Expression(assignment.value), str(path), "eval"), vars(module)
    )


def encode(value):
    if isinstance(value, enum.Enum):
        return value.value
    if dataclasses.is_dataclass(value):
        return dataclasses.asdict(value)
    raise TypeError(type(value))


def main():
    hidden = load("test_sem_208_participant_behavior.py")
    action = load("test_sem_211_participant_action_semantics.py")
    shared = load("test_run_308_concurrent_participant_execution.py")
    attribution = load("test_sem_212_participant_attribution_semantics.py")
    outcome = load("test_sem_215_participant_outcome_interpretation.py")
    honesty = load("test_realization_honesty_conformance.py")
    protocol = json.loads(
        (ROOT / "docs/research/formal-semantic-validation/protocol-v2.json").read_text()
    )
    rows = {
        r["obligation_id"]: {
            k: r[k] for k in ("positive_test_ref", "negative_test_ref")
        }
        for r in protocol["participant_obligations"]
    }
    rows["hidden-vs-visible-projection"].update(
        positive_sdl=input_assignment(
            hidden,
            "test_hidden_truth_disclosure_is_separate_from_observable_projection",
        ),
        negative_sdl=input_assignment(
            hidden,
            "test_hidden_truth_cannot_be_observed_without_explicit_disclosure_rule",
        ),
    )
    valid_action = attribution._action_result().to_payload()
    invalid_action = json.loads(json.dumps(valid_action, default=encode))
    invalid_action["preconditions"][0]["status"] = "unresolved"
    invalid_action["preconditions"][0]["diagnostics"] = [
        "backend runtime did not declare realization support"
    ]
    rows["fail-closed-action-applicability"].update(
        positive_sdl=action._scenario_yaml(), negative_result=invalid_action
    )
    rows["shared-state-effects"].update(
        positive_snapshot=shared._snapshot_payload(),
        negative_joint=shared._joint_action(
            access_sets=[
                {
                    "member_event_ref": "scan-red-0001",
                    "shared_state_write_refs": [shared.STATE_ADDRESS],
                },
                {
                    "member_event_ref": "scan-blue-0001",
                    "shared_state_write_refs": [shared.STATE_ADDRESS],
                },
            ],
            conflict_class="none",
            conflict_policy="none",
            isolation_guarantee="none",
            realized_order=[],
            exact_concurrency_claim=True,
        ),
    )
    rows["evidence-labeled-attribution"].update(
        positive_event=attribution._observation_event().to_payload(),
        strong_support_classes=[
            x.value for x in attribution.ALL_STRONG_SUPPORT_CLASSES
        ],
    )
    history = outcome._history_payloads(
        status=outcome.ParticipantActionResultStatus.SUCCEEDED
    )
    history[2]["outcome_interpretations"] = []
    rows["participant-local-outcome-separation"].update(
        positive_sdl=outcome._scenario_yaml(), history_without_interpretation=history
    )
    rows["realization-profile-honesty"].update(
        positive_sdl=honesty._SCENARIO,
        realization_envelope=honesty._constructive_envelope().model_dump(mode="json"),
        backend_manifest=__import__(
            "raes_backend_protocols.manifest", fromlist=["backend_manifest_payload"]
        ).backend_manifest_payload(honesty._target().manifest),
    )
    sources = {}
    for row in rows.values():
        for field in ("positive_test_ref", "negative_test_ref"):
            path = row[field].partition("::")[0]
            sources[path] = hashlib.sha256((ROOT / path).read_bytes()).hexdigest()
    payload = {"version": 1, "sources": sources, "obligations": rows}
    (
        ROOT / "implementations/go/cmd/researchobserve/formal_participant_inputs.json"
    ).write_text(json.dumps(payload, indent=2, sort_keys=True, default=encode) + "\n")


if __name__ == "__main__":
    main()
