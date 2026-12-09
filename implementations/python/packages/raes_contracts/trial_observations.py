"""Portable trial observations shared by local and assigned execution."""

from __future__ import annotations

from typing import Literal

from pydantic import Field, StrictBool

from ._base import FrozenContractModel
from .contracts import (
    CleanupObligationResultModel,
    ExperimentEvidenceRecordModel,
    ParticipantConfigurationResultModel,
    TrialCleanupReceiptModel,
)


class TrialConfigurationObservation(FrozenContractModel):
    kind: Literal["configuration"] = "configuration"
    configurations: tuple[ParticipantConfigurationResultModel, ...] = Field(max_length=4096)
    evidence: tuple[ExperimentEvidenceRecordModel, ...] = Field(max_length=4096)


class TrialExecutionObservation(FrozenContractModel):
    kind: Literal["execution"] = "execution"
    state: Literal["running", "succeeded", "failed", "cancelled", "timed-out", "aborted"]
    ceased: StrictBool
    effects_absent: StrictBool = False
    evidence: tuple[ExperimentEvidenceRecordModel, ...] = Field(max_length=4096)


class TrialCaptureObservation(FrozenContractModel):
    kind: Literal["capture"] = "capture"
    complete: StrictBool
    evidence: tuple[ExperimentEvidenceRecordModel, ...] = Field(max_length=4096)


class TrialCleanupObservation(FrozenContractModel):
    kind: Literal["cleanup"] = "cleanup"
    receipt: TrialCleanupReceiptModel
    evidence: tuple[ExperimentEvidenceRecordModel, ...] = Field(max_length=4096)
    idempotent_effects: StrictBool = False
    verified_compensations: tuple[str, ...] = Field(default=(), max_length=4096)


class TrialRetryObservation(FrozenContractModel):
    """Nonterminal retry obligations are separate from the terminal cleanup receipt."""

    kind: Literal["retry"] = "retry"
    ready: StrictBool
    obligation_results: dict[str, CleanupObligationResultModel] = Field(default_factory=dict, max_length=4096)
    verified_compensations: tuple[str, ...] = Field(default=(), max_length=4096)
    evidence: tuple[ExperimentEvidenceRecordModel, ...] = Field(max_length=4096)


TrialObservation = (
    TrialConfigurationObservation
    | TrialExecutionObservation
    | TrialCaptureObservation
    | TrialCleanupObservation
    | TrialRetryObservation
)
