"""Pure builders shared by tests and installed consumer qualification."""

from __future__ import annotations

import json
from pathlib import Path

from raes_contracts.contracts.participant_control_context import ParticipantControlContextAssetModel
from raes_contracts.participant_control_context import control_context_asset_reference

ROOT = Path(__file__).resolve().parents[3]


def asset_payload(*, version: str = "one", roles: list[str] | None = None) -> dict:
    path = ROOT / "contracts/fixtures/participant-runtime/participant-control-context-asset-v1/valid/instruction.json"
    asset = json.loads(path.read_text())
    asset["asset_version"] = version
    asset["role_refs"] = roles if roles is not None else ["red", "blue"]
    return asset


def selection(asset: dict, reference: str = "shared", *, disposition: str = "selected") -> dict:
    pin = control_context_asset_reference(ParticipantControlContextAssetModel.model_validate(asset))
    return {"declaration_ref": reference, "asset_ref": pin.model_dump(mode="json"), "disposition": disposition}
