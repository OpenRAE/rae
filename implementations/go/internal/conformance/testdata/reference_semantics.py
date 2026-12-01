"""Record runtime-snapshot semantic vectors from targeted incumbent tests.

Run from the repository root:
implementations/python/.venv/bin/python -I implementations/go/internal/conformance/testdata/reference_semantics.py

The script wraps the reference snapshot semantic check, runs a few targeted
test modules, and keeps each distinct schema-valid snapshot with the codes and
addresses that the reference returned. It reads no expected Go output.
"""

import hashlib
import gzip
import json
import sys
from pathlib import Path

ROOT = Path.cwd()
sys.path.insert(0, str(ROOT / "implementations/python/packages"))
sys.path.insert(0, str(ROOT / "implementations/python/tests"))

import pytest  # noqa: E402
from raes_conformance.conformance import semantics, snapshot_semantics  # noqa: E402
from raes_conformance.conformance.validators import _validate_payload  # noqa: E402

OUTPUT = Path(__file__).with_name("semantic-vectors.json.gz")
MODULES = [
    "implementations/python/tests/test_runtime_conformance.py",
    "implementations/python/tests/test_observability_evidence_conformance.py",
    "implementations/python/tests/test_run_311_participant_episode_lifecycle.py",
    "implementations/python/tests/test_run_307_shared_operational_state.py",
    "implementations/python/tests/test_run_308_concurrent_participant_execution.py",
    "implementations/python/tests/test_act_604_dynamic_information_state.py",
    "implementations/python/tests/test_issue_1678_contracts_policy.py",
    "implementations/python/tests/test_sem_222_episode_termination_semantics.py",
    "implementations/python/tests/test_sem_222_episode_termination_oracle.py",
    "implementations/python/tests/test_dsl_437_snapshot_durability_conformance.py",
    "implementations/python/tests/test_issue_2020_participant_release.py",
]
RECORDS = {}
ORIGINAL = snapshot_semantics._runtime_snapshot_semantic_diagnostics


def wrapped(payload, **kwargs):
    diagnostics = ORIGINAL(payload, **kwargs)
    if kwargs.get("information_state_context_resolver") is None and isinstance(
        payload, dict
    ):
        try:
            text = json.dumps(payload, allow_nan=False)
        except (TypeError, ValueError):
            return diagnostics
        if not _validate_payload("runtime-snapshot-v1", json.loads(text)):
            digest = hashlib.sha256(text.encode()).hexdigest()
            RECORDS[digest] = {
                "name": "capture/" + digest[:16],
                "payload": json.loads(text),
                "diagnostics": [[item.code, item.address] for item in diagnostics],
            }
    return diagnostics


snapshot_semantics._runtime_snapshot_semantic_diagnostics = wrapped
semantics._runtime_snapshot_semantic_diagnostics = wrapped
GENERAL = semantics._semantic_diagnostics


def general(contract_name, payload, **kwargs):
    """Record a schema-valid document of a contract other than the snapshot."""

    diagnostics = GENERAL(contract_name, payload, **kwargs)
    if (
        contract_name != "runtime-snapshot-v1"
        and kwargs.get("information_state_context_resolver") is None
    ):
        try:
            text = json.dumps(payload, allow_nan=False)
        except (TypeError, ValueError):
            return diagnostics
        if not _validate_payload(contract_name, json.loads(text)):
            digest = hashlib.sha256((contract_name + text).encode()).hexdigest()
            RECORDS[digest] = {
                "contract": contract_name,
                "name": "contract/" + digest[:16],
                "payload": json.loads(text),
                "diagnostics": [[item.code, item.address] for item in diagnostics],
            }
    return diagnostics


for module in list(sys.modules.values()):
    if getattr(module, "_semantic_diagnostics", None) is GENERAL:
        module._semantic_diagnostics = general

ACTIVE = []
BASE = ROOT / "contracts/fixtures/snapshots/runtime-snapshot-v1/valid/reference.json"


def plain(value):
    """Return the published JSON form of a family argument."""

    if hasattr(value, "to_payload"):
        return value.to_payload()
    if hasattr(value, "model_dump"):
        return value.model_dump(mode="json")
    if isinstance(value, dict):
        return {key: plain(item) for key, item in value.items()}
    if isinstance(value, (list, tuple)):
        return [plain(item) for item in value]
    return value


def capture(fields):
    """Record the reference snapshot with the family fields that a test checks."""

    if ACTIVE:
        return
    ACTIVE.append(True)
    try:
        payload = json.loads(BASE.read_text(encoding="utf-8"))
        for key, value in fields.items():
            if value is not None:
                payload[key] = plain(value)
        payload = json.loads(json.dumps(payload, allow_nan=False))
        if _validate_payload("runtime-snapshot-v1", payload):
            return
        diagnostics = ORIGINAL(payload)
        digest = hashlib.sha256(json.dumps(payload).encode()).hexdigest()
        RECORDS[digest] = {
            "name": "family/" + digest[:16],
            "payload": payload,
            "diagnostics": [[item.code, item.address] for item in diagnostics],
        }
    except (TypeError, ValueError, KeyError, AttributeError):
        return
    finally:
        ACTIVE.pop()


def runtime_fields(snapshot):
    from raes_contracts.runtime_state import RuntimeSnapshot, RuntimeSnapshotEnvelope
    from raes_runtime.snapshot_contract import runtime_snapshot_contract_payload

    if not isinstance(snapshot, RuntimeSnapshot):
        return {}
    payload = runtime_snapshot_contract_payload(
        RuntimeSnapshotEnvelope(snapshot=snapshot)
    )
    return {
        key: payload.get(key)
        for key in (
            "participant_autonomous_execution_states",
            "time_model_state",
            "participant_episode_results",
            "participant_episode_history",
        )
    }


FAMILIES = {
    (
        "raes_contracts.participant_concurrency",
        "iter_participant_concurrency_snapshot_violations",
    ): lambda joint, contexts, participant_behavior_history=None, shared_state_records=None, shared_state_history=None: {
        "joint_action_records": joint,
        "time_management_contexts": contexts,
        "participant_behavior_history": participant_behavior_history,
        "shared_state_records": shared_state_records,
        "shared_state_history": shared_state_history,
    },
    (
        "raes_contracts.participant_shared_state",
        "iter_participant_shared_state_snapshot_violations",
    ): lambda records, history, participant_behavior_history=None, metadata=None: {
        "shared_state_records": records,
        "shared_state_history": history,
        "participant_behavior_history": participant_behavior_history,
        "metadata": metadata,
    },
    (
        "raes_contracts.participant_information_state_history",
        "iter_participant_information_state_snapshot_violations",
    ): lambda history, information_state_context_resolver=None, context_scope=None, trusted_history=None: (
        {"information_state_history": history}
        if information_state_context_resolver is None and trusted_history is None
        else None
    ),
    (
        "raes_contracts.participant_autonomous_state",
        "iter_participant_autonomous_state_snapshot_violations",
    ): lambda states: {"participant_autonomous_execution_states": states},
    (
        "raes_contracts.participant_autonomous_state",
        "iter_participant_autonomous_runtime_snapshot_violations",
    ): runtime_fields,
    (
        "raes_contracts.participant_episode_closure",
        "iter_participant_episode_closure_violations",
    ): lambda records, history: {
        "participant_episode_closure_records": records,
        "participant_episode_history": history,
    },
}


def wrap_family(module_name, name, fields):
    import importlib

    module = importlib.import_module(module_name)
    original = getattr(module, name)

    def family(*args, **kwargs):
        if not ACTIVE:
            try:
                selected = fields(*args, **kwargs)
            except TypeError:
                selected = None
            if selected:
                capture(selected)
        return original(*args, **kwargs)

    setattr(module, name, family)


for (module_name, name), fields in FAMILIES.items():
    wrap_family(module_name, name, fields)


def main():
    code = pytest.main(["-q", "-p", "no:cacheprovider", "-x", "-n", "0", *MODULES])
    vectors = sorted(RECORDS.values(), key=lambda item: item["name"])
    OUTPUT.write_bytes(
        gzip.compress((json.dumps(vectors, indent=1) + "\n").encode("utf-8"), mtime=0)
    )
    print(f"pytest exit {code}; recorded {len(vectors)} vectors")


if __name__ == "__main__":
    main()
