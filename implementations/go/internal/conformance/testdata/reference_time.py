"""Record time-model conformance vectors from the targeted incumbent test.

Run from the repository root:
implementations/python/.venv/bin/python -I implementations/go/internal/conformance/testdata/reference_time.py
"""

import json
import sys
from pathlib import Path

ROOT = Path.cwd()
sys.path.insert(0, str(ROOT / "implementations/python/packages"))
sys.path.insert(0, str(ROOT / "implementations/python/tests"))

import pytest  # noqa: E402
from raes_backend_protocols.manifest import backend_manifest_payload  # noqa: E402
from raes_conformance import time_semantics  # noqa: E402

RECORDS = []
ORIGINAL = time_semantics.time_model_conformance_diagnostics


def wrapped(manifest, declaration, *, runtime_state, provenance, run_id=None):
    diagnostics = record(manifest, declaration, runtime_state, provenance, run_id)
    if not VARIED:
        VARIED.append(True)
        vary(manifest, declaration, runtime_state, provenance, run_id)
    return diagnostics


VARIED = []


def vary(manifest, declaration, runtime_state, provenance, run_id):
    import dataclasses

    record(manifest, declaration, None, provenance, run_id)
    record(manifest, declaration, runtime_state, None, run_id)
    record(manifest, declaration, None, None, None)
    if provenance is not None:
        record(manifest, declaration, runtime_state, provenance, "another-run")
        record(
            manifest,
            declaration,
            runtime_state,
            provenance.model_copy(update={"declaration_digest": "sha256:" + "0" * 64}),
            run_id,
        )
    if runtime_state is not None:
        record(
            manifest,
            declaration,
            runtime_state.model_copy(
                update={"declaration_digest": "sha256:" + "0" * 64}
            ),
            provenance,
            run_id,
        )
    try:
        without_time = dataclasses.replace(manifest, time=None)
    except (TypeError, ValueError):
        without_time = None
    if without_time is not None:
        record(without_time, declaration, runtime_state, provenance, run_id)
    if manifest.time is not None:
        try:
            time = dataclasses.replace(
                manifest.time,
                supported_domain_kinds=frozenset(),
                supports_pause=False,
                supports_jump=False,
                supports_append_only_history=False,
                max_clocks=1,
            )
            record(
                dataclasses.replace(manifest, time=time),
                declaration,
                runtime_state,
                provenance,
                run_id,
            )
        except (TypeError, ValueError):
            pass
        try:
            reduced = frozenset(manifest.supported_contract_versions) - {
                "time-runtime-state-v1"
            }
            record(
                dataclasses.replace(manifest, supported_contract_versions=reduced),
                declaration,
                runtime_state,
                provenance,
                run_id,
            )
        except (TypeError, ValueError):
            pass


def record(manifest, declaration, runtime_state, provenance, run_id):
    try:
        return capture(manifest, declaration, runtime_state, provenance, run_id)
    except (TypeError, ValueError):
        # A variant that its own contract model refuses is not a valid input.
        return ()


def capture(manifest, declaration, runtime_state, provenance, run_id):
    for model in (declaration, runtime_state, provenance):
        if model is not None:
            type(model).model_validate(model.model_dump(mode="json"))
    diagnostics = ORIGINAL(
        manifest,
        declaration,
        runtime_state=runtime_state,
        provenance=provenance,
        run_id=run_id,
    )
    RECORDS.append(
        {
            "manifest": backend_manifest_payload(manifest),
            "declaration": declaration.model_dump(mode="json"),
            "runtime_state": None
            if runtime_state is None
            else runtime_state.model_dump(mode="json"),
            "provenance": None
            if provenance is None
            else provenance.model_dump(mode="json"),
            "run_id": run_id,
            "diagnostics": [[item.code, item.address] for item in diagnostics],
        }
    )
    return diagnostics


time_semantics.time_model_conformance_diagnostics = wrapped


def main():
    code = pytest.main(
        [
            "-q",
            "-p",
            "no:cacheprovider",
            "-n",
            "0",
            "implementations/python/tests/test_api_421_time_contracts.py",
        ]
    )
    Path(__file__).with_name("time-vectors.json").write_text(
        json.dumps(RECORDS, indent=1) + "\n", encoding="utf-8"
    )
    print(f"pytest exit {code}; recorded {len(RECORDS)} vectors")


if __name__ == "__main__":
    main()
