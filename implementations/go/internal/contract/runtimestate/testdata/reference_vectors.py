"""Record runtime-state vectors from the incumbent Python rules.

Run from the repository root:
implementations/python/.venv/bin/python -I implementations/go/internal/contract/runtimestate/testdata/reference_vectors.py

Each vector is a schema-valid document and the codes and addresses of the
diagnostics that the reference returns. The script reads no expected Go
output. Mutations target one rule each.
"""

import copy
import gzip
import json
import sys
from pathlib import Path

ROOT = Path.cwd()
sys.path.insert(0, str(ROOT / "implementations/python/packages"))

from raes_conformance.conformance.semantics import _semantic_diagnostics  # noqa: E402
from raes_conformance.conformance.validators import _validate_payload  # noqa: E402

FIXTURES = ROOT / "contracts/fixtures"
OUTPUT = Path(__file__).with_name("vectors.json.gz")


def load(relative):
    return json.loads((FIXTURES / relative).read_text(encoding="utf-8"))


def record(contract, name, payload):
    """Return one vector, or None when the payload fails its schema gate."""

    if _validate_payload(contract, payload):
        return None
    diagnostics = _semantic_diagnostics(contract, payload)
    return {
        "contract": contract,
        "name": name,
        "payload": payload,
        "diagnostics": [[item.code, item.address] for item in diagnostics],
    }


def mutate(base, *changes):
    """Apply (path, value) changes; a value of DELETE removes the member."""

    result = copy.deepcopy(base)
    for path, value in changes:
        target = result
        for key in path[:-1]:
            target = target[key]
        if value is DELETE:
            target.pop(path[-1], None)
        else:
            target[path[-1]] = value
    return result


DELETE = object()


def workflow_vectors():
    snapshot = load("snapshots/runtime-snapshot-v1/invalid/workflow-extra-step.json")
    address = "orchestration.workflow.response"
    del snapshot["orchestration_results"][address]["steps"]["extra"]
    result = ["orchestration_results", address]
    entry = ["entries", address, "payload"]
    history = ["orchestration_history", address]
    started = snapshot["orchestration_history"][address][0]

    def event(event_type, **fields):
        value = {
            "event_type": event_type,
            "timestamp": "2026-04-02T22:00:01Z",
            "step_name": None,
            "branch_name": None,
            "join_step": None,
            "outcome": None,
            "details": {},
        }
        value.update(fields)
        return value

    terminal = [
        (result + ["workflow_status"], "failed"),
        (result + ["terminal_reason"], "failed"),
    ]
    completed = (
        result + ["steps", "run"],
        {"lifecycle": "completed", "outcome": "succeeded", "attempts": 1},
    )
    compensation = (entry + ["execution_contract", "compensation_mode"], "automatic")
    triggers = (entry + ["execution_contract", "compensation_triggers"], ["failed"])
    targets = (
        entry + ["execution_contract", "compensation_targets"],
        {"run": "orchestration.workflow.undo"},
    )
    cases = {
        "reference": [],
        "extra-step": [
            (
                result + ["steps", "extra"],
                {"lifecycle": "pending", "outcome": None, "attempts": 0},
            )
        ],
        "entry-missing": [(["entries", address], DELETE)],
        "entry-domain": [(["entries", address, "domain"], "evaluation")],
        "result-contract-missing": [(entry + ["result_contract"], DELETE)],
        "execution-contract-missing": [(entry + ["execution_contract"], DELETE)],
        "result-contract-steps-list": [
            (entry + ["result_contract", "observable_steps"], [])
        ],
        "result-contract-unobservable": [
            (
                entry
                + ["result_contract", "observable_steps", "run", "state_observable"],
                False,
            )
        ],
        "result-contract-outcomes-number": [
            (
                entry
                + ["result_contract", "observable_steps", "run", "observable_outcomes"],
                5,
            )
        ],
        "result-contract-outcomes-text": [
            (
                entry
                + ["result_contract", "observable_steps", "run", "observable_outcomes"],
                "succeeded",
            )
        ],
        "result-contract-fixed-text": [
            (
                entry
                + ["result_contract", "observable_steps", "run", "fixed_attempts"],
                "x",
            )
        ],
        "result-contract-fixed-numeric-text": [
            (
                entry
                + ["result_contract", "observable_steps", "run", "fixed_attempts"],
                " 1 ",
            )
        ],
        "result-contract-fixed-float": [
            (
                entry
                + ["result_contract", "observable_steps", "run", "fixed_attempts"],
                1.9,
            )
        ],
        "result-contract-schema-empty": [
            (entry + ["result_contract", "state_schema_version"], "")
        ],
        "result-contract-schema-other": [
            (entry + ["result_contract", "state_schema_version"], "other/v1")
        ],
        "result-contract-schema-null": [
            (entry + ["result_contract", "state_schema_version"], None)
        ],
        "execution-timeout-zero": [
            (entry + ["execution_contract", "timeout_seconds"], 0)
        ],
        "execution-timeout-text": [
            (entry + ["execution_contract", "timeout_seconds"], "30")
        ],
        "execution-steps-list": [(entry + ["execution_contract", "steps"], [])],
        "execution-step-types-list": [
            (entry + ["execution_contract", "step_types"], [])
        ],
        "execution-edges-list": [(entry + ["execution_contract", "control_edges"], [])],
        "execution-triggers-number": [
            (entry + ["execution_contract", "compensation_triggers"], 3)
        ],
        "execution-observable-number": [
            (entry + ["execution_contract", "observable_steps"], 3)
        ],
        "execution-schema-other": [
            (entry + ["execution_contract", "state_schema_version"], "other/v1")
        ],
        "execution-step-missing": [(entry + ["execution_contract", "steps"], {})],
        "state-status-unknown": [(result + ["workflow_status"], "paused")],
        "state-terminal-without-reason": [(result + ["workflow_status"], "failed")],
        "state-running-with-reason": [(result + ["terminal_reason"], "stopped")],
        "state-step-lifecycle-unknown": [
            (result + ["steps", "run", "lifecycle"], "waiting")
        ],
        "state-step-pending-outcome": [
            (result + ["steps", "run", "outcome"], "succeeded")
        ],
        "state-step-pending-attempts": [(result + ["steps", "run", "attempts"], 1)],
        "state-step-negative-attempts": [(result + ["steps", "run", "attempts"], -1)],
        "state-step-outcome-unknown": [
            (
                result + ["steps", "run"],
                {"lifecycle": "completed", "outcome": "skipped", "attempts": 1},
            )
        ],
        "state-compensation-unknown": [(result + ["compensation_status"], "maybe")],
        "state-compensation-running-nonterminal": [
            (result + ["compensation_status"], "running")
        ],
        "state-compensation-timestamp": [
            (result + ["compensation_started_at"], "2026-04-02T22:00:00Z")
        ],
        "state-compensation-failures": terminal
        + [(result + ["compensation_failures"], [{"step": "run"}])],
        "state-compensation-running-unstarted": terminal
        + [(result + ["compensation_status"], "running")],
        "state-provenance-excess": [
            (
                result + ["steps", "run"],
                {
                    "lifecycle": "running",
                    "outcome": None,
                    "attempts": 1,
                    "attempt_provenance": [
                        {
                            "step_name": "run",
                            "execution_mode": "scripted",
                            "attempt_id": "a1",
                        },
                        {
                            "step_name": "run",
                            "execution_mode": "scripted",
                            "attempt_id": "a2",
                        },
                    ],
                },
            )
        ],
        "state-provenance-duplicate": [
            (
                result + ["steps", "run"],
                {
                    "lifecycle": "running",
                    "outcome": None,
                    "attempts": 2,
                    "attempt_provenance": [
                        {
                            "step_name": "run",
                            "execution_mode": "scripted",
                            "attempt_id": "a1",
                        },
                        {
                            "step_name": "run",
                            "execution_mode": "scripted",
                            "attempt_id": "a1",
                        },
                    ],
                },
            )
        ],
        "state-provenance-valid": [
            (
                result + ["steps", "run"],
                {
                    "lifecycle": "running",
                    "outcome": None,
                    "attempts": 1,
                    "attempt_provenance": [
                        {
                            "step_name": "run",
                            "execution_mode": "objective",
                            "attempt_id": "a1",
                            "outcome": "failed",
                        }
                    ],
                },
            )
        ],
        "history-event-unknown": [(history, [started, event("step_paused")])],
        "history-outcome-unknown": [
            (
                history,
                [started, event("step_completed", step_name="run", outcome="skipped")],
            )
        ],
        "history-timestamp-invalid": [
            (
                history,
                [
                    started,
                    event("step_started", step_name="run", timestamp="yesterday"),
                ],
            )
        ],
        "history-timestamp-reverse": [
            (
                history,
                [
                    started,
                    event(
                        "step_started",
                        step_name="run",
                        timestamp="2026-04-01T00:00:00Z",
                    ),
                ],
            )
        ],
        "history-timestamp-naive": [
            (
                history,
                [
                    started,
                    event(
                        "step_started", step_name="run", timestamp="2026-04-02T22:00:01"
                    ),
                ],
            )
        ],
        "history-invocation-current": [
            (
                history,
                [
                    dict(started, invocation_id="workflow-run"),
                    event(
                        "step_started", step_name="run", invocation_id="workflow-run"
                    ),
                ],
            )
        ],
        "history-invocation-stale": [
            (history, [dict(started, invocation_id="old-run")])
        ],
        "history-start-missing": [(history, [event("step_started", step_name="run")])],
        "history-step-unknown": [
            (history, [started, event("step_started", step_name="ghost")])
        ],
        "history-switch-not-switch": [
            (history, [started, event("switch_case_selected", step_name="run")])
        ],
        "history-switch-step": [
            (entry + ["execution_contract", "step_types"], {"run": "switch"}),
            (history, [started, event("switch_case_selected", step_name="run")]),
        ],
        "history-call-not-call": [
            (history, [started, event("call_started", step_name="run")])
        ],
        "history-call-target": [
            (entry + ["execution_contract", "step_types"], {"run": "call"}),
            (
                entry + ["execution_contract", "call_steps"],
                {"run": "orchestration.workflow.child"},
            ),
            (
                history,
                [
                    started,
                    event(
                        "call_completed",
                        step_name="run",
                        details={"workflow_address": "orchestration.workflow.other"},
                    ),
                ],
            ),
        ],
        "history-call-target-match": [
            (entry + ["execution_contract", "step_types"], {"run": "call"}),
            (
                entry + ["execution_contract", "call_steps"],
                {"run": "orchestration.workflow.child"},
            ),
            (
                history,
                [
                    started,
                    event(
                        "call_started",
                        step_name="run",
                        details={"workflow_address": "orchestration.workflow.child"},
                    ),
                ],
            ),
        ],
        "history-call-target-number": [
            (entry + ["execution_contract", "step_types"], {"run": "call"}),
            (entry + ["execution_contract", "call_steps"], {"run": 7}),
            (
                history,
                [
                    started,
                    event(
                        "call_started", step_name="run", details={"workflow_address": 7}
                    ),
                ],
            ),
        ],
        "history-branch-unknown": [
            (history, [started, event("branch_converged", join_step="join")])
        ],
        "history-branch-known": [
            (entry + ["execution_contract", "join_owners"], {"join": "fork"}),
            (history, [started, event("branch_converged", join_step="join")]),
        ],
        "history-registration-unknown": [
            (history, [started, event("compensation_registered", step_name="run")])
        ],
        "history-compensation-target": terminal
        + [
            compensation,
            triggers,
            targets,
            completed,
            (result + ["compensation_status"], "succeeded"),
            (
                history,
                [
                    started,
                    event("workflow_failed"),
                    event("compensation_started"),
                    event(
                        "compensation_workflow_started",
                        step_name="run",
                        details={"workflow_address": "orchestration.workflow.other"},
                    ),
                    event("compensation_completed"),
                ],
            ),
        ],
        "history-compensation-unregistered": [
            (
                history,
                [started, event("compensation_workflow_failed", step_name="ghost")],
            )
        ],
        "history-terminal-missing": terminal,
        "history-compensation-before-terminal": terminal
        + [
            (result + ["compensation_status"], "succeeded"),
            (
                history,
                [
                    started,
                    event("compensation_started"),
                    event("workflow_failed"),
                    event("compensation_completed"),
                ],
            ),
        ],
        "history-running-terminal": [(history, [started, event("workflow_completed")])],
        "history-compensation-not-required": terminal
        + [
            (
                history,
                [started, event("workflow_failed"), event("compensation_started")],
            )
        ],
        "history-compensation-final": terminal
        + [
            (result + ["compensation_status"], "failed"),
            (
                history,
                [
                    started,
                    event("workflow_failed"),
                    event("compensation_started"),
                    event("compensation_completed"),
                ],
            ),
        ],
        "history-compensation-running": terminal
        + [
            (result + ["compensation_status"], "running"),
            (result + ["compensation_started_at"], "2026-04-02T22:00:02Z"),
            (
                history,
                [
                    started,
                    event("workflow_failed"),
                    event("compensation_registered", step_name="run"),
                ],
            ),
        ],
        "compensation-required": terminal
        + [
            compensation,
            triggers,
            targets,
            completed,
            (history, [started, event("workflow_failed")]),
        ],
        "compensation-target-empty": terminal
        + [
            compensation,
            triggers,
            (entry + ["execution_contract", "compensation_targets"], {"run": ""}),
            completed,
            (history, [started, event("workflow_failed")]),
        ],
        "compensation-target-null": terminal
        + [
            compensation,
            triggers,
            (entry + ["execution_contract", "compensation_targets"], {"run": None}),
            completed,
            (history, [started, event("workflow_failed")]),
        ],
        "step-running-without-attempt": [
            (
                result + ["steps", "run"],
                {"lifecycle": "running", "outcome": None, "attempts": 0},
            )
        ],
        "step-completed-without-outcome": [
            (
                result + ["steps", "run"],
                {"lifecycle": "completed", "outcome": None, "attempts": 1},
            )
        ],
        "step-completed-wrong-outcome": [
            (
                result + ["steps", "run"],
                {"lifecycle": "completed", "outcome": "exhausted", "attempts": 1},
            )
        ],
        "step-completed-attempts": [
            (
                result + ["steps", "run"],
                {"lifecycle": "completed", "outcome": "succeeded", "attempts": 2},
            )
        ],
        "step-running-attempts": [
            (
                result + ["steps", "run"],
                {"lifecycle": "running", "outcome": None, "attempts": 3},
            )
        ],
        "step-execution-domain": [
            (
                entry + ["execution_contract", "steps", "run", "observable_outcomes"],
                ["failed"],
            ),
            completed,
        ],
        "step-missing-observable": [(result + ["steps"], {})],
    }
    for name, changes in cases.items():
        yield record(
            "runtime-snapshot-v1", "workflow/" + name, mutate(snapshot, *changes)
        )


def evaluation_vectors():
    snapshot = load("snapshots/runtime-snapshot-v1/valid/reference.json")
    address = "evaluation.objective.validate"
    result = ["evaluation_results", address]
    entry = ["entries", address, "payload"]
    history = ["evaluation_history", address]
    started, ready = snapshot["evaluation_history"][address]

    def event(event_type, status, **fields):
        value = {
            "event_type": event_type,
            "timestamp": "2026-04-02T22:29:11Z",
            "status": status,
            "passed": None,
            "score": None,
            "max_score": None,
            "detail": None,
            "evidence_refs": [],
            "details": {},
        }
        value.update(fields)
        return value

    score = (entry + ["result_contract", "supports_score"], True)
    cases = {
        "reference": [],
        "result-missing": [(result, DELETE)],
        "result-unobservable": [(entry + ["execution_contract"], DELETE)],
        "result-contract-type-empty": [
            (entry + ["result_contract", "resource_type"], "")
        ],
        "result-contract-fixed-bool": [
            score,
            (entry + ["result_contract", "fixed_max_score"], True),
        ],
        "result-contract-fixed-float": [
            score,
            (entry + ["result_contract", "fixed_max_score"], 10.0),
        ],
        "result-contract-fixed-negative": [
            score,
            (entry + ["result_contract", "fixed_max_score"], -1),
        ],
        "result-contract-fixed-unscored": [
            (entry + ["result_contract", "fixed_max_score"], 10)
        ],
        "result-contract-supports-text": [
            (entry + ["result_contract", "supports_passed"], "no")
        ],
        "result-contract-supports-zero": [
            (entry + ["result_contract", "supports_passed"], 0)
        ],
        "execution-type-empty": [(entry + ["execution_contract", "resource_type"], "")],
        "execution-statuses-number": [
            (entry + ["execution_contract", "allowed_statuses"], 1)
        ],
        "execution-statuses-text": [
            (entry + ["execution_contract", "allowed_statuses"], "ready")
        ],
        "execution-statuses-narrow": [
            (entry + ["execution_contract", "allowed_statuses"], ["pending", "running"])
        ],
        "execution-events-narrow": [
            (
                entry + ["execution_contract", "history_event_types"],
                ["evaluation_started"],
            )
        ],
        "execution-no-start": [
            (entry + ["execution_contract", "requires_start_event"], False),
            (history, [ready]),
        ],
        "execution-start-required": [(history, [ready])],
        "state-status-unknown": [(result + ["status"], "done")],
        "state-pending-values": [(result + ["status"], "pending")],
        "state-ready-empty": [(result + ["passed"], None)],
        "state-max-without-score": [(result + ["max_score"], 10)],
        "state-score-over-max": [
            score,
            (result + ["score"], 11),
            (result + ["max_score"], 10),
        ],
        "state-score-float": [
            score,
            (result + ["score"], 2.5),
            (result + ["max_score"], 10),
        ],
        "state-max-float": [
            score,
            (result + ["score"], 2),
            (result + ["max_score"], 10.0),
        ],
        "state-type-mismatch": [(result + ["resource_type"], "assertion")],
        "state-passed-unsupported": [
            (entry + ["result_contract", "supports_passed"], False)
        ],
        "state-score-unsupported": [(result + ["score"], 1)],
        "state-score-required": [score],
        "state-fixed-max": [
            score,
            (entry + ["result_contract", "fixed_max_score"], 10),
            (result + ["score"], 2),
            (result + ["max_score"], 9),
        ],
        "history-missing": [(history, DELETE)],
        "history-empty": [(history, [])],
        "history-event-unknown": [
            (history, [started, event("evaluation_paused", "running"), ready])
        ],
        "history-status-unknown": [
            (history, [started, event("evaluation_updated", "paused"), ready])
        ],
        "history-values-running": [
            (
                history,
                [started, event("evaluation_updated", "running", passed=True), ready],
            )
        ],
        "history-timestamp-invalid": [
            (
                history,
                [
                    started,
                    event("evaluation_updated", "running", timestamp="later"),
                    ready,
                ],
            )
        ],
        "history-timestamp-reverse": [
            (
                history,
                [
                    started,
                    event(
                        "evaluation_updated",
                        "running",
                        timestamp="2026-04-01T00:00:00Z",
                    ),
                    ready,
                ],
            )
        ],
        "history-final-mismatch": [
            (history, [started, event("evaluation_updated", "running")])
        ],
        "history-running-terminal": [
            (result + ["status"], "running"),
            (result + ["passed"], None),
            (result + ["detail"], None),
        ],
        "history-failed-final": [
            (result + ["status"], "failed"),
            (result + ["passed"], None),
        ],
    }
    for name, changes in cases.items():
        yield record(
            "runtime-snapshot-v1", "evaluation/" + name, mutate(snapshot, *changes)
        )
    base = load(
        "control-plane/evaluation-result-envelope-v1/valid/"
        + sorted(
            (FIXTURES / "control-plane/evaluation-result-envelope-v1/valid").iterdir()
        )[0].name
    )
    envelope = {
        "reference": [],
        "missing-schema": [(["state_schema_version"], DELETE)],
        "missing-type": [(["resource_type"], DELETE)],
        "status-unknown": [(["status"], "done")],
        "max-float": [
            (["status"], "ready"),
            (["passed"], None),
            (["score"], 1),
            (["max_score"], 10.0),
        ],
        "score-over-max": [(["status"], "ready"), (["score"], 11), (["max_score"], 10)],
        "evidence-number": [(["evidence_refs"], [1])],
    }
    for name, changes in envelope.items():
        yield record(
            "evaluation-result-envelope-v1",
            "evaluation-envelope/" + name,
            mutate(base, *changes),
        )


def envelope_vectors():
    base = load("control-plane/workflow-result-envelope-v1/valid/running.json")
    cases = {
        "reference": [],
        "fixture-pending-outcome": [
            (
                ["steps", "run"],
                {"lifecycle": "pending", "outcome": "succeeded", "attempts": 0},
            )
        ],
        "missing-steps": [(["steps"], DELETE)],
        "missing-failures": [(["compensation_failures"], DELETE)],
        "missing-schema": [(["state_schema_version"], DELETE)],
        "missing-step-outcome": [
            (["steps", "run"], {"lifecycle": "running", "attempts": 1})
        ],
        "status-unknown": [(["workflow_status"], "paused")],
        "terminal-without-reason": [(["workflow_status"], "succeeded")],
    }
    for name, changes in cases.items():
        yield record(
            "workflow-result-envelope-v1", "envelope/" + name, mutate(base, *changes)
        )


def episode_vectors():
    """Episode generations with sequence numbers beyond the 64-bit range."""

    semantic = (
        Path(__file__).parents[3] / "conformance/testdata/semantic-vectors.json.gz"
    )
    base = next(
        item["payload"]
        for item in json.loads(gzip.decompress(semantic.read_bytes()))
        if item["name"] == "capture/f23f8ce0a19d418f"
    )
    address = "participant.alice"
    large = 2**63

    def snapshot(name, event_sequences, result_sequence):
        payload = copy.deepcopy(base)
        initialized, running = payload["participant_episode_history"][address]
        events = [initialized, running]
        for sequence in event_sequences:
            events.append(
                dict(
                    initialized,
                    event_type="episode_reset",
                    episode_id="ep-0002",
                    sequence_number=sequence,
                    control_action="reset",
                )
            )
        payload["participant_episode_history"][address] = events
        result = payload["participant_episode_results"][address]
        result.update(
            episode_id="ep-0002",
            sequence_number=result_sequence,
            last_control_action="reset",
            previous_episode_id="ep-0001",
        )
        return record("runtime-snapshot-v1", "episode/" + name, payload)

    return [
        snapshot("large-consistent", [large + 1], large + 1),
        snapshot("large-head-mismatch", [large + 1], large + 2),
        snapshot("large-backward", [large + 2, large + 1], large + 1),
        snapshot("large-beyond-64-bits", [2**64 + 1], 1),
    ]


def main():
    vectors = [
        vector
        for source in (
            workflow_vectors,
            envelope_vectors,
            evaluation_vectors,
            episode_vectors,
        )
        for vector in source()
        if vector is not None
    ]
    OUTPUT.write_bytes(
        gzip.compress((json.dumps(vectors, indent=1) + "\n").encode("utf-8"), mtime=0)
    )
    print(f"recorded {len(vectors)} vectors")


if __name__ == "__main__":
    main()
