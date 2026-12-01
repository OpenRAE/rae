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


def semantic_base(name):
    """Return a recorded semantic-phase snapshot by name."""

    semantic = (
        Path(__file__).parents[3] / "conformance/testdata/semantic-vectors.json.gz"
    )
    return copy.deepcopy(
        next(
            item["payload"]
            for item in json.loads(gzip.decompress(semantic.read_bytes()))
            if item["name"] == name
        )
    )


def family_vectors():
    """One-rule mutations of the concurrency, shared-state, information and closure rules."""

    base = semantic_base("family/764200e62262871e")
    joint = ["joint_action_records", "joint-red-blue-0001"]
    context = ["time_management_contexts", "tm-red-blue-0001"]
    base["time_management_contexts"]["tm-red-blue-0001"]["context_id"] = (
        "tm-red-blue-0001"
    )
    rollback = ["scan-red-0001"]
    joint_changes = {
        "set-id-blank": [(joint + ["joint_action_set_id"], "")],
        "set-id-mismatch": [(joint + ["joint_action_set_id"], "joint-other")],
        "members-empty": [(joint + ["member_event_refs"], [])],
        "members-blank": [(joint + ["member_event_refs"], ["", "scan-blue-0001"])],
        "members-duplicate": [
            (joint + ["member_event_refs"], ["scan-red-0001", "scan-red-0001"])
        ],
        "members-unknown": [
            (joint + ["member_event_refs"], ["scan-red-0001", "scan-unknown"])
        ],
        "access-empty": [(joint + ["access_sets"], [])],
        "access-blank-member": [
            (
                joint + ["access_sets"],
                [{"member_event_ref": "", "shared_state_read_refs": []}],
            )
        ],
        "access-unknown-state": [
            (joint + ["access_sets", 1, "shared_state_read_refs"], ["unknown.state"])
        ],
        "access-blank-state": [
            (joint + ["access_sets", 1, "shared_state_read_refs"], [""])
        ],
        "access-cover": [
            (
                joint + ["access_sets"],
                [
                    {
                        "member_event_ref": "scan-red-0001",
                        "shared_state_write_refs": ["hosts.web01.service.http"],
                    }
                ],
            )
        ],
        "access-write-write": [
            (
                joint + ["access_sets", 1],
                {
                    "member_event_ref": "scan-blue-0001",
                    "shared_state_write_refs": ["hosts.web01.service.http"],
                },
            )
        ],
        "access-resource": [
            (
                joint + ["access_sets"],
                [
                    {
                        "member_event_ref": "scan-red-0001",
                        "exclusive_resource_refs": ["lock"],
                    },
                    {
                        "member_event_ref": "scan-blue-0001",
                        "exclusive_resource_refs": ["lock"],
                    },
                ],
            )
        ],
        "order-not-permutation": [
            (joint + ["realized_order"], ["scan-red-0001", "scan-other"])
        ],
        "order-empty-serializable": [(joint + ["realized_order"], [])],
        "class-none": [(joint + ["conflict_class"], "none")],
        "class-mismatch": [(joint + ["conflict_class"], "write_write")],
        "policy-unsupported": [(joint + ["conflict_policy"], "unsupported")],
        "policy-unsupported-disclosed": [
            (joint + ["conflict_policy"], "unsupported"),
            (joint + ["unsupported_disclosure"], True),
        ],
        "unsupported-exact": [
            (joint + ["unsupported_disclosure"], True),
            (joint + ["exact_concurrency_claim"], True),
        ],
        "policy-retry": [(joint + ["conflict_policy"], "retry")],
        "policy-retry-complete": [
            (joint + ["conflict_policy"], "retry"),
            (joint + ["retry_limit"], 3),
            (joint + ["rollback_event_refs"], rollback),
        ],
        "policy-none": [(joint + ["conflict_policy"], "none")],
        "multi-object": [
            (joint + ["atomicity_scope"], "multi_object"),
            (joint + ["realized_order"], []),
            (joint + ["isolation_guarantee"], "read_committed"),
        ],
        "context-missing": [(joint + ["time_management_context_ref"], DELETE)],
        "context-missing-exact": [
            (joint + ["time_management_context_ref"], DELETE),
            (joint + ["exact_concurrency_claim"], True),
        ],
        "context-unknown": [(joint + ["time_management_context_ref"], "tm-unknown")],
        "exact-without-clock": [
            (joint + ["exact_concurrency_claim"], True),
            (context + ["clock_ref"], DELETE),
        ],
    }
    context_changes = {
        "context-id-blank": [(context + ["context_id"], "")],
        "context-id-mismatch": [(context + ["context_id"], "tm-other")],
        "context-unsupported-exact": [
            (context + ["unsupported_disclosure"], True),
            (context + ["claim_strength"], "exact"),
        ],
        "context-wall-clock": [(context + ["basis"], "wall_clock_only")],
        "context-no-clock": [(context + ["clock_ref"], DELETE)],
        "context-serialized-basis": [(context + ["basis"], "logical_clock")],
        "context-lookahead": [(context + ["mode"], "lookahead")],
        "context-lookahead-set": [
            (context + ["mode"], "lookahead"),
            (context + ["lookahead"], 5),
        ],
        "context-pacing": [(context + ["mode"], "pacing")],
        "context-rollback-empty": [(context + ["mode"], "rollback")],
        "context-rollback-unknown": [
            (context + ["mode"], "rollback"),
            (context + ["rollback_event_refs"], ["unknown-event"]),
        ],
        "context-rollback-known": [
            (context + ["mode"], "rollback"),
            (context + ["rollback_event_refs"], rollback),
        ],
        "context-devs-wall": [
            (context + ["mode"], "devs"),
            (context + ["basis"], "wall_clock_only"),
        ],
        "context-unsupported-mode": [(context + ["mode"], "unsupported")],
        "context-key-blank": [
            (
                ["time_management_contexts", ""],
                copy.deepcopy(base["time_management_contexts"]["tm-red-blue-0001"]),
            )
        ],
        "joint-key-blank": [
            (
                ["joint_action_records", ""],
                copy.deepcopy(base["joint_action_records"]["joint-red-blue-0001"]),
            )
        ],
    }
    shared = ["shared_state_records", "hosts.web01.service.http"]
    address = "hosts.web01.service.http"
    shared_changes = {
        "metadata-reserved": [(["metadata", "shared_state_records"], {})],
        "shared-missing-field": [(shared + ["state_scope"], DELETE)],
        "shared-address-mismatch": [(shared + ["state_address"], "hosts.other")],
        "shared-no-revision": [
            (shared + ["revision"], DELETE),
            (shared + ["digest"], DELETE),
        ],
        "shared-accesses-not-list": [(shared + ["accesses"], "x")],
        "shared-access-not-mapping": [(shared + ["accesses"], ["x"])],
        "shared-access-blank-address": [
            (
                shared + ["accesses"],
                [{"state_address": "", "access_kind": "read", "read_revision": "r1"}],
            )
        ],
        "shared-access-mismatch": [
            (
                shared + ["accesses"],
                [
                    {
                        "state_address": "hosts.other",
                        "access_kind": "read",
                        "read_revision": "r1",
                    }
                ],
            )
        ],
        "shared-access-kind": [
            (
                shared + ["accesses"],
                [{"state_address": address, "access_kind": "delete"}],
            )
        ],
        "shared-access-read": [
            (shared + ["accesses"], [{"state_address": address, "access_kind": "read"}])
        ],
        "shared-access-write": [
            (
                shared + ["accesses"],
                [{"state_address": address, "access_kind": "write"}],
            )
        ],
        "shared-access-read-write": [
            (
                shared + ["accesses"],
                [
                    {
                        "state_address": address,
                        "access_kind": "read_write",
                        "read_digest": "d",
                        "write_digest": "d",
                    }
                ],
            )
        ],
        "shared-key-blank": [
            (
                ["shared_state_records", ""],
                copy.deepcopy(base["shared_state_records"][address]),
            )
        ],
        "shared-history-key-blank": [(["shared_state_history", ""], [])],
        "behavior-unknown-state": [
            (
                [
                    "participant_behavior_history",
                    "participants.red.llm",
                    0,
                    "shared_state_refs",
                ],
                ["unknown.state"],
            )
        ],
    }
    vectors = []
    for group in (joint_changes, context_changes, shared_changes):
        for name, changes in group.items():
            vectors.append(
                record("runtime-snapshot-v1", "family/" + name, mutate(base, *changes))
            )
    information = semantic_base("capture/0ed31dd9b3e7cd00")
    history = ["information_state_history", "participants.blue.rl"]
    first = information["information_state_history"]["participants.blue.rl"][0]
    information_changes = {
        "information-key-blank": [
            (["information_state_history", ""], [copy.deepcopy(first)])
        ],
        "information-participant": [
            (history + [0, "participant_address"], "participants.other")
        ],
        "information-duplicate": [
            (history, [copy.deepcopy(first), copy.deepcopy(first)])
        ],
        "information-predecessor": [
            (history + [0, "predecessor_information_state_refs"], ["unknown-state"])
        ],
        "information-supersedes": [
            (history + [0, "supersedes_information_state_ref"], "unknown-state")
        ],
        "information-malformed": [(history, ["not-a-record"])],
    }
    for name, changes in information_changes.items():
        vectors.append(
            record(
                "runtime-snapshot-v1", "family/" + name, mutate(information, *changes)
            )
        )
    closure = semantic_base("capture/12b084f89e408114")
    records = ["participant_episode_closure_records", "scenario/participant/agent-0"]
    closure_changes = {
        "closure-key-blank": [(["participant_episode_closure_records", ""], [])],
        "closure-not-mapping": [(records, ["x"])],
        "closure-missing-field": [(records + [0, "derived_at"], DELETE)],
        "closure-negative-sequence": [(records + [0, "sequence_number"], -1)],
        "closure-evidence-empty": [(records + [0, "evidence_refs"], [])],
        "closure-evidence-blank": [(records + [0, "evidence_refs"], [""])],
        "closure-signal-unknown": [(records + [0, "source_signal"], "rl_unknown")],
        "closure-reason-signal": [
            (records + [0, "mapped_terminal_reason"], "completed")
        ],
        "closure-blank-authority": [(records + [0, "deriving_authority"], "")],
        "closure-key-mismatch": [
            (records + [0, "participant_address"], "scenario/participant/agent-1")
        ],
        "closure-no-terminal": [(records + [0, "episode_id"], "episode-9")],
        "closure-reason-mismatch": [
            (records + [0, "mapped_terminal_reason"], "timed_out")
        ],
    }
    for name, changes in closure_changes.items():
        vectors.append(
            record("runtime-snapshot-v1", "family/" + name, mutate(closure, *changes))
        )
    return vectors


def record_ungated(contract, name, payload):
    """Return one state vector without the schema gate.

    The Go state checks accept direct callers, so they must give the
    reference state verdict for malformed payloads too.
    """

    diagnostics = _semantic_diagnostics(contract, payload)
    return {
        "contract": contract,
        "name": name,
        "payload": payload,
        "ungated": True,
        "diagnostics": [[item.code, item.address] for item in diagnostics],
    }


def ungated_vectors():
    """Malformed workflow, evaluation and episode state payloads."""

    workflow = load("control-plane/workflow-result-envelope-v1/valid/running.json")
    evaluation = load("control-plane/evaluation-result-envelope-v1/valid/ready.json")
    episode = load(
        "control-plane/participant-episode-state-envelope-v1/valid/initialized.json"
    )
    step = ["steps", "run"]
    attempt = {"step_name": "run", "execution_mode": "scripted", "attempt_id": "a-1"}
    cases = {
        "workflow-result-envelope-v1": (
            workflow,
            {
                "steps-not-object": [(["steps"], [])],
                "step-not-object": [(step, "pending")],
                "step-missing-attempts": [(step + ["attempts"], DELETE)],
                "attempts-text": [(step + ["attempts"], "1")],
                "attempts-negative": [(step + ["attempts"], -1)],
                "attempts-float": [(step + ["attempts"], 1.5)],
                "attempts-bool": [(step + ["attempts"], True)],
                "attempts-huge": [(step + ["attempts"], 2**70)],
                "lifecycle-unknown": [(step + ["lifecycle"], "paused")],
                "lifecycle-number": [(step + ["lifecycle"], 3)],
                "outcome-unknown": [
                    (step + ["lifecycle"], "completed"),
                    (step + ["outcome"], "maybe"),
                    (step + ["attempts"], 1),
                ],
                "provenance-not-list": [(step + ["attempt_provenance"], {})],
                "provenance-item-null": [
                    (step + ["attempt_provenance"], [None]),
                    (step + ["attempts"], 1),
                ],
                "provenance-blank-field": [
                    (step + ["attempt_provenance"], [dict(attempt, attempt_id=" ")]),
                    (step + ["attempts"], 1),
                ],
                "provenance-mode": [
                    (
                        step + ["attempt_provenance"],
                        [dict(attempt, execution_mode="manual")],
                    ),
                    (step + ["attempts"], 1),
                ],
                "provenance-outcome": [
                    (step + ["attempt_provenance"], [dict(attempt, outcome="maybe")]),
                    (step + ["attempts"], 1),
                ],
                "provenance-list-field": [
                    (step + ["attempt_provenance"], [dict(attempt, evidence_refs="x")]),
                    (step + ["attempts"], 1),
                ],
                "provenance-duplicate-list": [
                    (
                        step + ["attempt_provenance"],
                        [dict(attempt, evidence_refs=["e", "e"])],
                    ),
                    (step + ["attempts"], 1),
                ],
                "provenance-succeeded-bare": [
                    (
                        step + ["attempt_provenance"],
                        [dict(attempt, outcome="succeeded")],
                    ),
                    (step + ["attempts"], 1),
                ],
                "provenance-succeeded-complete": [
                    (
                        step + ["attempt_provenance"],
                        [
                            dict(
                                attempt,
                                outcome="succeeded",
                                evidence_refs=["e"],
                                assertion_truth_refs=["t"],
                            )
                        ],
                    ),
                    (step + ["attempts"], 1),
                ],
                "provenance-too-many": [
                    (
                        step + ["attempt_provenance"],
                        [attempt, dict(attempt, attempt_id="a-2")],
                    ),
                    (step + ["attempts"], 1),
                ],
                "provenance-duplicate-ids": [
                    (step + ["attempt_provenance"], [attempt, attempt]),
                    (step + ["attempts"], 2),
                ],
                "status-missing": [(["workflow_status"], DELETE)],
                "status-number": [(["workflow_status"], 1)],
                "run-id-number": [(["run_id"], 7)],
                "started-missing": [(["started_at"], DELETE)],
                "failures-not-list": [(["compensation_failures"], "x")],
                "schema-version-number": [(["state_schema_version"], 2)],
            },
        ),
        "evaluation-result-envelope-v1": (
            evaluation,
            {
                "status-number": [(["status"], 1)],
                "status-missing": [(["status"], DELETE)],
                "score-text": [(["score"], "1")],
                "score-bool": [(["score"], True)],
                "passed-text": [(["passed"], "yes")],
                "max-score-negative": [(["max_score"], -1)],
                "evidence-not-list": [(["evidence_refs"], "x")],
                "evidence-number-item": [(["evidence_refs"], [1])],
                "observed-missing": [(["observed_at"], DELETE)],
                "resource-number": [(["resource_type"], 3)],
            },
        ),
        "participant-episode-state-envelope-v1": (
            episode,
            {
                "sequence-text": [(["sequence_number"], "0")],
                "sequence-float": [(["sequence_number"], 0.5)],
                "sequence-negative": [(["sequence_number"], -1)],
                "status-unknown": [(["status"], "paused")],
                "action-unknown": [(["last_control_action"], "jump")],
                "reason-unknown": [
                    (["status"], "terminated"),
                    (["terminal_reason"], "bored"),
                    (["terminated_at"], "2026-04-11T10:00:01Z"),
                ],
                "address-blank": [(["participant_address"], "")],
                "previous-on-first": [(["previous_episode_id"], "ep-0000")],
                "later-without-previous": [
                    (["sequence_number"], 1),
                    (["last_control_action"], "reset"),
                ],
                "later-same-previous": [
                    (["sequence_number"], 1),
                    (["last_control_action"], "reset"),
                    (["previous_episode_id"], "ep-0001"),
                ],
                "missing-updated": [(["updated_at"], DELETE)],
                "not-object": None,
            },
        ),
    }
    vectors = []
    for contract, (base, changes) in cases.items():
        for name, change in changes.items():
            payload = ["not-an-object"] if change is None else mutate(base, *change)
            vectors.append(
                record_ungated(contract, "ungated/" + contract + "/" + name, payload)
            )
    return vectors


def main():
    vectors = [
        vector
        for source in (
            workflow_vectors,
            envelope_vectors,
            evaluation_vectors,
            episode_vectors,
            family_vectors,
            ungated_vectors,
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
